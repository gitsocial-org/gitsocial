// serve_test.go - tests for gitsocial serve: its environment, its bucket and its exit
package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// lockedBuffer collects the output of a child across goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends under the lock.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String reads under the lock.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// serveChild is one running serve: the process, its output and the URL it serves.
type serveChild struct {
	cmd     *exec.Cmd
	stdout  *lockedBuffer
	stderr  *lockedBuffer
	url     string
	waited  chan error
	stopped bool
}

// serveRepo creates a workspace with an https origin and one post, and returns it with its cache directory.
func serveRepo(t *testing.T) (dir, cacheDir string) {
	t.Helper()
	dir, cacheDir = initCLITestRepo(t), t.TempDir()
	for _, args := range [][]string{{"social", "init"}, {"social", "post", "hello"}} {
		if _, stderr, code := runCLI(t, dir, cacheDir, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, stderr)
		}
	}
	return dir, cacheDir
}

// startServe runs serve on an ephemeral port with the extra arguments and returns after it prints the serving line.
func startServe(t *testing.T, dir, cacheDir string, extra ...string) *serveChild {
	t.Helper()
	c := &serveChild{stdout: &lockedBuffer{}, stderr: &lockedBuffer{}, waited: make(chan error, 1)}
	c.cmd = exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", cacheDir, "serve", "--addr", "127.0.0.1:0"}, extra...)...)
	c.cmd.Stdout, c.cmd.Stderr = c.stdout, c.stderr
	if err := c.cmd.Start(); err != nil {
		t.Fatalf("start serve: %v", err)
	}
	go func() { c.waited <- c.cmd.Wait() }()
	t.Cleanup(func() { stopServe(t, c) })
	waitFor(t, "the serving line", func() bool {
		select {
		case err := <-c.waited:
			c.waited <- err
			t.Fatalf("serve exited before serving: %v\n%s", err, c.stderr.String())
		default:
		}
		_, after, ok := strings.Cut(c.stdout.String(), "serving ")
		if ok {
			c.url = strings.TrimSpace(strings.SplitN(after, "\n", 2)[0])
		}
		return ok
	})
	return c
}

// stopServe interrupts serve as Ctrl-C does and waits for a clean exit; a second call does nothing.
func stopServe(t *testing.T, c *serveChild) {
	t.Helper()
	if c.stopped {
		return
	}
	c.stopped = true
	_ = c.cmd.Process.Signal(os.Interrupt)
	select {
	case err := <-c.waited:
		if err != nil {
			t.Errorf("serve exit: %v\n%s", err, c.stderr.String())
		}
	case <-time.After(2 * time.Minute):
		_ = c.cmd.Process.Kill()
		t.Errorf("serve did not stop on interrupt\n%s", c.stderr.String())
	}
}

// waitFor polls cond every 100 ms until it holds or two minutes pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// httpGet returns the status and the decoded body of one GET; the shell is stored brotli-compressed.
func httpGet(t *testing.T, target string) (int, string) {
	t.Helper()
	resp, err := http.Get(target)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", target, err)
	}
	if resp.Header.Get("Content-Encoding") == "br" {
		if body, err = objstore.BrotliDecompress(body); err != nil {
			t.Fatalf("decode %s: %v", target, err)
		}
	}
	return resp.StatusCode, string(body)
}

// gitOut runs git in dir and returns its output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git.ExecGit(dir, args)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out.Stdout
}

// serveBucketDir returns the directory the serve bucket keeps the workspace's keys under.
func serveBucketDir(t *testing.T, dir, cacheDir string) string {
	t.Helper()
	root, err := git.GetRootDir(dir)
	if err != nil {
		t.Fatalf("root of %s: %v", dir, err)
	}
	return filepath.Join(cacheDir, "serve", fetch.URLHash(protocol.RepoID(root)), serveBucket, filepath.Base(root))
}

// bucketRefs lists the refs the serve bucket advertises.
func bucketRefs(t *testing.T, c *serveChild) map[string]string {
	t.Helper()
	remote := "s3://" + strings.TrimSuffix(strings.TrimPrefix(c.url, "http://"), "/")
	refs, err := objstore.ListRemoteRefs(remote, objstore.HelperEnvFromOS())
	if err != nil {
		t.Fatalf("list %s: %v", remote, err)
	}
	return refs
}

// waitForTip waits until the serve bucket has the branch at its local tip.
func waitForTip(t *testing.T, c *serveChild, dir, branch string) {
	t.Helper()
	tip := strings.TrimSpace(gitOut(t, dir, "rev-parse", "refs/heads/"+branch))
	waitFor(t, branch+" at "+tip+" in the bucket", func() bool { return bucketRefs(t, c)["refs/heads/"+branch] == tip })
}

// TestServeEnv_AppendsConfig: the serve remote joins the GIT_CONFIG_* entries already in the environment, and both stay in effect.
func TestServeEnv_AppendsConfig(t *testing.T) {
	t.Parallel()
	dir := initCLITestRepo(t)
	base := append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=Existing Entry")
	env := git.AppendConfigEnv(base, serveConfigPairs("s3://127.0.0.1:1/gitsocial/repo")...)
	for key, want := range map[string]string{
		"user.name":                    "Existing Entry",
		"remote.gitsocial-serve.url":   "s3://127.0.0.1:1/gitsocial/repo",
		"remote.gitsocial-serve.fetch": "+refs/heads/*:refs/remotes/gitsocial-serve/*",
		"gitsocial.pushSite":           "true",
		"core.hooksPath":               os.DevNull,
	} {
		cmd := exec.Command("git", "-C", dir, "config", "--get", key)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git config --get %s: %v", key, err)
		}
		if got := strings.TrimSpace(string(out)); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

// TestServe_LoopbackDefault: the default address is loopback, an unspecified address answers on loopback, and the served URL is on 127.0.0.1.
func TestServe_LoopbackDefault(t *testing.T) {
	t.Parallel()
	host, _, err := net.SplitHostPort(newServeCmd().Flags().Lookup("addr").DefValue)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatalf("default --addr host = %q, want loopback", host)
	}
	if got := serveHost(&net.TCPAddr{IP: net.IPv4zero, Port: 9}); got != "127.0.0.1:9" {
		t.Errorf("serveHost(0.0.0.0:9) = %q, want 127.0.0.1:9", got)
	}
	dir, cacheDir := serveRepo(t)
	c := startServe(t, dir, cacheDir)
	u, err := url.Parse(c.url)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatalf("serving %q, want a 127.0.0.1 URL", c.url)
	}
	if status, body := httpGet(t, c.url); status != 200 || !strings.Contains(body, "<title>gitsocial</title>") {
		t.Errorf("GET %s = %d, want 200 with the app shell", c.url, status)
	}
}

// TestServe_urlFile: serve writes its pid and URL to the file the click target reads on start, and removes it on exit only while the entry is its own.
func TestServe_urlFile(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	root, err := git.GetRootDir(dir)
	if err != nil {
		t.Fatalf("root of %s: %v", dir, err)
	}
	path := client.ServeURLPath(cacheDir, root)
	c := startServe(t, dir, cacheDir)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != client.ServeURLEntry(c.cmd.Process.Pid, c.url) {
		t.Errorf("URL file = %q (%v), want the pid %d and %q", data, err, c.cmd.Process.Pid, c.url)
	}
	stopServe(t, c)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("URL file after exit: %v, want it removed", err)
	}
	other := filepath.Join(t.TempDir(), "url")
	remove, err := writeServeURL(other, "http://127.0.0.1:1/")
	if err != nil {
		t.Fatalf("writeServeURL: %v", err)
	}
	foreign := client.ServeURLEntry(os.Getpid()+1, "http://127.0.0.1:2/")
	if err := os.WriteFile(other, []byte(foreign), 0o644); err != nil {
		t.Fatalf("write a foreign entry: %v", err)
	}
	remove()
	if data, err := os.ReadFile(other); err != nil || string(data) != foreign {
		t.Errorf("URL file of a later serve = %q (%v), want it kept", data, err)
	}
}

// TestServe_NoConfigChange: a run leaves the git config, the remotes and the push resolution as they were.
func TestServe_NoConfigChange(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	configBefore := gitOut(t, dir, "config", "--local", "--list")
	remotesBefore, reasonBefore := git.ResolvePushRemotes(dir)
	c := startServe(t, dir, cacheDir)
	stopServe(t, c)
	if configAfter := gitOut(t, dir, "config", "--local", "--list"); configAfter != configBefore {
		t.Errorf("git config changed:\nbefore:\n%s\nafter:\n%s", configBefore, configAfter)
	}
	remotesAfter, reasonAfter := git.ResolvePushRemotes(dir)
	if strings.Join(remotesAfter, ",") != strings.Join(remotesBefore, ",") || reasonAfter != reasonBefore {
		t.Errorf("push resolution = %v (%s), want %v (%s)", remotesAfter, reasonAfter, remotesBefore, reasonBefore)
	}
	if len(remotesBefore) != 1 || remotesBefore[0] != "origin" || reasonBefore != git.PushOrigin {
		t.Errorf("push resolution = %v (%s), want origin by the heuristic", remotesBefore, reasonBefore)
	}
	if remotes := gitOut(t, dir, "remote"); strings.Contains(remotes, serveRemote) {
		t.Errorf("git remote lists %q:\n%s", serveRemote, remotes)
	}
}

// TestServe_NoPages: with pages and a url configured, the served site has the shell and no HTML page.
func TestServe_NoPages(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	for _, kv := range [][2]string{{"publish", "true"}, {"url", "https://example.org/"}, {"pages", "true"}} {
		if _, stderr, code := runCLI(t, dir, cacheDir, "config", "site", "set", kv[0], kv[1]); code != 0 {
			t.Fatalf("config site set %s: exit %d\n%s", kv[0], code, stderr)
		}
	}
	c := startServe(t, dir, cacheDir)
	status, body := httpGet(t, c.url)
	if status != 200 || !strings.Contains(body, "<title>gitsocial</title>") || strings.Contains(body, `id="gs-page"`) {
		t.Errorf("GET %s = %d, want the app shell and not a page", c.url, status)
	}
	bucket := serveBucketDir(t, dir, cacheDir)
	err := filepath.WalkDir(bucket, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, bucket+string(filepath.Separator)))
		if rel == "index.html" || strings.HasPrefix(rel, ".gitsocial/") {
			return nil
		}
		if strings.HasSuffix(rel, ".html") || strings.HasPrefix(rel, "i/") || strings.HasPrefix(rel, "sitemap") {
			t.Errorf("page %s is in the serve bucket", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", bucket, err)
	}
}

// TestServe_portInUse: a taken port ends serve with a message that names --addr.
func TestServe_portInUse(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	dir := initCLITestRepo(t)
	err = runServe(context.Background(), &Config{WorkDir: dir, CacheDir: t.TempDir()}, ln.Addr().String(), 0, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--addr") {
		t.Fatalf("runServe on a taken port = %v, want an error naming --addr", err)
	}
}

// TestServe_refusesADirectoryNameThatIsNoPrefix: a directory name that the bucket address cannot hold ends serve before it listens, and the rule accepts the names that work.
func TestServe_refusesADirectoryNameThatIsNoPrefix(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	for _, name := range []string{"a#b", "a%b", "a?b", "a\tb"} {
		dir := filepath.Join(t.TempDir(), name)
		runGit(t, filepath.Dir(dir), "init", "-b", "main", dir)
		err := runServe(context.Background(), &Config{WorkDir: dir, CacheDir: t.TempDir()}, ln.Addr().String(), 0, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "cannot be a bucket prefix: rename the directory") {
			t.Errorf("runServe in %q = %v, want the refusal of the directory name", name, err)
		}
	}
	for _, name := range []string{"a.b", "a+b", "a~b", "a@b", "my repo", "é"} {
		if !serveNameIsPrefix(name) {
			t.Errorf("serveNameIsPrefix(%q) = false, want true", name)
		}
	}
}

// TestServe_directoryNameWithASpace: serve in a directory with a space serves the site base and the ref list at the escaped path that a browser sends.
func TestServe_directoryNameWithASpace(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	moved := filepath.Join(t.TempDir(), "my repo")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatalf("rename the workspace: %v", err)
	}
	c := startServe(t, moved, cacheDir)
	base := strings.Replace(c.url, "my repo", "my%20repo", 1)
	if status, body := httpGet(t, base); status != 200 || !strings.Contains(body, "<title>gitsocial</title>") {
		t.Errorf("GET %s = %d, want 200 with the app shell", base, status)
	}
	if status, body := httpGet(t, base+".gitsocial/refs.json"); status != 200 || !strings.Contains(body, "refs/heads/main") {
		t.Errorf("GET %s.gitsocial/refs.json = %d %q, want 200 with the refs", base, status, body)
	}
}

// TestServeWatch_Coalesces: one push runs at a time, and changes during a push give one more push after it.
func TestServeWatch_Coalesces(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	state, pushes, inFlight := "a", 0, false
	snapshot := func() string {
		mu.Lock()
		defer mu.Unlock()
		return state
	}
	push := func() {
		mu.Lock()
		if inFlight {
			t.Error("a push started while another one ran")
		}
		inFlight = true
		pushes++
		first := pushes == 1
		if first {
			state = "b"
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		if first {
			state = "c"
		}
		inFlight = false
		mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	watchRefs(ctx, 5*time.Millisecond, "", snapshot, push)
	if pushes != 2 {
		t.Errorf("pushes = %d, want 2: the first for the change, one more for the changes during it", pushes)
	}
}

// TestServeFetch_loop: the loop fetches at once, then on each interval, and stops with the context.
func TestServeFetch_loop(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	runs := 0
	ctx, cancel := context.WithCancel(context.Background())
	fetch := func() {
		mu.Lock()
		defer mu.Unlock()
		runs++
		if runs == 3 {
			cancel()
		}
	}
	fetchLoop(ctx, 5*time.Millisecond, &atomic.Int64{}, fetch)
	mu.Lock()
	defer mu.Unlock()
	if runs != 3 {
		t.Errorf("runs = %d, want 3: one at once and one per interval until the context ends", runs)
	}
	if serveFetchInterval(false) != 0 {
		t.Error("a fetch that is off has an interval")
	}
}

// TestServe_RewrittenBranchReplacesBucket: an amend and a reset of the checked-out branch replace the branch of the bucket, for main and for a feature branch.
func TestServe_RewrittenBranchReplacesBucket(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	c := startServe(t, dir, cacheDir, "--fetch=false")
	gitOut(t, dir, "branch", "feature")
	for _, branch := range []string{"main", "feature"} {
		gitOut(t, dir, "checkout", branch)
		for _, step := range [][]string{
			{"commit", "--allow-empty", "-m", "next on " + branch},
			{"commit", "--amend", "--allow-empty", "-m", "amended on " + branch},
			{"reset", "--hard", "HEAD~1"},
		} {
			gitOut(t, dir, step...)
			waitForTip(t, c, dir, branch)
		}
	}
}

// TestServe_sendsTheCheckedOutBranch: the first push sends the checked-out branch, also with no commit that the default branch lacks, and no other local branch.
func TestServe_sendsTheCheckedOutBranch(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	gitOut(t, dir, "branch", "other")
	gitOut(t, dir, "checkout", "-b", "feature")
	c := startServe(t, dir, cacheDir, "--fetch=false")
	tip := strings.TrimSpace(gitOut(t, dir, "rev-parse", "feature"))
	refs := bucketRefs(t, c)
	if refs["refs/heads/feature"] != tip || refs["refs/heads/main"] != tip {
		t.Errorf("bucket refs = %v, want main and feature at %s", refs, tip)
	}
	if refs["refs/heads/other"] != "" {
		t.Errorf("bucket refs = %v, want no branch that is not checked out", refs)
	}
	if status, body := httpGet(t, c.url+".gitsocial/refs.json"); status != 200 || !strings.Contains(body, "refs/heads/feature") {
		t.Errorf("GET %s.gitsocial/refs.json = %d %q, want 200 with the checked-out branch", c.url, status, body)
	}
}

// TestServe_checkoutSendsTheNewBranch: a checkout with no ref change sends the branch.
func TestServe_checkoutSendsTheNewBranch(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	gitOut(t, dir, "branch", "feature")
	c := startServe(t, dir, cacheDir, "--fetch=false")
	gitOut(t, dir, "checkout", "feature")
	waitForTip(t, c, dir, "feature")
}

// TestServe_defaultBranchFollowsAFastForward: the default branch that moves to the tip of the served checked-out branch replaces the default branch of the bucket.
func TestServe_defaultBranchFollowsAFastForward(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	gitOut(t, dir, "checkout", "-b", "feature")
	gitOut(t, dir, "commit", "--allow-empty", "-m", "on feature")
	c := startServe(t, dir, cacheDir, "--fetch=false")
	waitForTip(t, c, dir, "feature")
	gitOut(t, dir, "branch", "-f", "main", "feature")
	waitForTip(t, c, dir, "main")
}

// TestServe_branchWithTheNameOfATag: a checked-out branch with the name of a tag is sent.
func TestServe_branchWithTheNameOfATag(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	gitOut(t, dir, "tag", "feature")
	gitOut(t, dir, "checkout", "-b", "feature")
	gitOut(t, dir, "commit", "--allow-empty", "-m", "on feature")
	c := startServe(t, dir, cacheDir, "--fetch=false")
	if refs, tip := bucketRefs(t, c), strings.TrimSpace(gitOut(t, dir, "rev-parse", "refs/heads/feature")); refs["refs/heads/feature"] != tip {
		t.Errorf("bucket refs = %v, want feature at %s\n%s", refs, tip, c.stderr.String())
	}
}

// TestServe_noRemote: serve in a repository with no remote sends the default branch and the checked-out branch.
func TestServe_noRemote(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	gitOut(t, dir, "remote", "remove", "origin")
	gitOut(t, dir, "checkout", "-b", "feature")
	c := startServe(t, dir, cacheDir, "--fetch=false")
	tip := strings.TrimSpace(gitOut(t, dir, "rev-parse", "feature"))
	if refs := bucketRefs(t, c); refs["refs/heads/main"] != tip || refs["refs/heads/feature"] != tip {
		t.Errorf("bucket refs = %v, want main and feature at %s", refs, tip)
	}
}

// TestServe_checkedOutExtensionBranchIsNoCodeBranch: a checked-out gitmsg/* branch and a detached head add no code branch to the default branch.
func TestServe_checkedOutExtensionBranchIsNoCodeBranch(t *testing.T) {
	dir := initCLITestRepo(t)
	for _, args := range [][]string{{"checkout", "-b", "gitmsg/social"}, {"checkout", "--detach"}} {
		gitOut(t, dir, args...)
		if got := strings.Join(serveBranches(dir), " "); got != "main" {
			t.Errorf("code branches after git %v = %q, want main", args, got)
		}
	}
}

// TestServeBranches_nameThatStartsWithHeads: a checked-out branch whose name starts with heads/ keeps its full name.
func TestServeBranches_nameThatStartsWithHeads(t *testing.T) {
	dir := initCLITestRepo(t)
	gitOut(t, dir, "checkout", "-b", "heads/feature")
	if got := strings.Join(serveBranches(dir), " "); got != "main heads/feature" {
		t.Errorf("code branches = %q, want main heads/feature", got)
	}
}

// TestServeSnapshot_detachKeepsTheBranch: a checkout of another branch moves the snapshot, and a detach with no ref change does not.
func TestServeSnapshot_detachKeepsTheBranch(t *testing.T) {
	dir := initCLITestRepo(t)
	gitOut(t, dir, "branch", "feature")
	var fetches atomic.Int64
	var branch string
	snapshot := func() string { return serveSnapshot(dir, &fetches, &branch) }
	onMain := snapshot()
	gitOut(t, dir, "checkout", "feature")
	onFeature := snapshot()
	if onFeature == onMain {
		t.Errorf("snapshot after a checkout = %q, want a change", onFeature)
	}
	gitOut(t, dir, "checkout", "--detach")
	if got := snapshot(); got != onFeature {
		t.Errorf("snapshot after a detach = %q, want %q", got, onFeature)
	}
}

// TestServe_PushFailureKeepsServing: a failed push leaves the last build served and prints the error, and the next change pushes again.
func TestServe_PushFailureKeepsServing(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	c := startServe(t, dir, cacheDir)
	served := strings.TrimSpace(gitOut(t, dir, "rev-parse", "main"))
	if refs := bucketRefs(t, c); refs["refs/heads/main"] != served {
		t.Fatalf("bucket main = %q, want %s after the first push", refs["refs/heads/main"], served)
	}
	gitOut(t, dir, "checkout", "--detach")
	gitOut(t, dir, "tag", "detached")
	waitFor(t, "the push error", func() bool { return strings.Contains(c.stderr.String(), "gitsocial: push:") })
	if status, body := httpGet(t, c.url); status != 200 || !strings.Contains(body, "<title>gitsocial</title>") {
		t.Errorf("GET %s = %d after a failed push, want the served build", c.url, status)
	}
	if refs := bucketRefs(t, c); refs["refs/heads/main"] != served {
		t.Errorf("bucket main = %q after a failed push, want %s", refs["refs/heads/main"], served)
	}
	gitOut(t, dir, "checkout", "main")
	gitOut(t, dir, "commit", "--allow-empty", "-m", "next")
	next := strings.TrimSpace(gitOut(t, dir, "rev-parse", "main"))
	waitFor(t, "the next push", func() bool { return bucketRefs(t, c)["refs/heads/main"] == next })
}

// TestServe_RebuildAfterDelete: a clean exit leaves no tracking ref, and a start after the bucket root is deleted serves the site again.
func TestServe_RebuildAfterDelete(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	c := startServe(t, dir, cacheDir)
	main := strings.TrimSpace(gitOut(t, dir, "rev-parse", "main"))
	stopServe(t, c)
	if refs := gitOut(t, dir, "for-each-ref", "refs/remotes/"+serveRemote, "refs/gitsocial/tracking/"+serveRemote); refs != "" {
		t.Errorf("tracking refs after a clean exit:\n%s", refs)
	}
	bucket := serveBucketDir(t, dir, cacheDir)
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(bucket))); err != nil {
		t.Fatalf("delete the bucket root: %v", err)
	}
	c = startServe(t, dir, cacheDir)
	if status, body := httpGet(t, c.url); status != 200 || !strings.Contains(body, "<title>gitsocial</title>") {
		t.Errorf("GET %s = %d after the root was deleted, want the app shell", c.url, status)
	}
	if refs := bucketRefs(t, c); refs["refs/heads/main"] != main || refs["refs/heads/gitmsg/social"] == "" {
		t.Errorf("bucket refs after the rebuild = %v, want main at %s and gitmsg/social", refs, main)
	}
	if _, err := os.Stat(filepath.Join(bucket, ".gitsocial", "site")); err != nil {
		t.Errorf("site artifacts after the rebuild: %v", err)
	}
}

// TestServe_avatars: serve publishes the store pictures of the workspace authors.
func TestServe_avatars(t *testing.T) {
	t.Parallel()
	dir, cacheDir := serveRepo(t)
	_, body := avatarTestPNG(t)
	key := site.AvatarKey("cli-test@test.com")
	storeDir := site.AvatarStoreDir(cacheDir, protocol.IdentityOf(gitmsg.ReadWorkspace(dir).Address))
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(storeDir, key), body, 0o600); err != nil {
		t.Fatal(err)
	}
	c := startServe(t, dir, cacheDir)
	if status, got := httpGet(t, c.url+site.AvatarsDir+key); status != 200 || got != string(body) {
		t.Errorf("GET the picture = %d, %d bytes, want 200 and the store bytes", status, len(got))
	}
	if status, got := httpGet(t, c.url+site.AvatarManifestKey); status != 200 || !strings.Contains(got, key) {
		t.Errorf("GET the manifest = %d %q, want the key", status, got)
	}
}

// TestServeFetchLine_withoutUserInformation: the line of a failed fetch of serve has no user information of a URL in its text, as PrintError gives it.
func TestServeFetchLine_withoutUserInformation(t *testing.T) {
	text := "fetch repository: git fetch https://user:secret@forge.example/o/r: exit status 128"
	want := "gitsocial: fetch: fetch repository: git fetch https://forge.example/o/r: exit status 128\n"
	if got := serveFetchLine(text); got != want || strings.Contains(got, "secret") {
		t.Errorf("serveFetchLine() = %q, want %q", got, want)
	}
}

// TestServe_fetchFailureNamesItsCause: a failed fetch of serve prints the details of its error after the message.
func TestServe_fetchFailureNamesItsCause(t *testing.T) {
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	var out bytes.Buffer
	serveFetch(t.TempDir(), t.TempDir(), &out)
	if got := out.String(); !strings.HasPrefix(got, "gitsocial: fetch: enumerate lists: ") || !strings.Contains(got, "not a git repository") {
		t.Errorf("output = %q, want the message and the git error of the directory", got)
	}
}

// TestRefsSnapshot_branchesTagsAndStateRefs checks that the snapshot holds the name and tip of each branch, tag and state ref in the order of the ref names and no other ref, and is empty outside a repository.
func TestRefsSnapshot_branchesTagsAndStateRefs(t *testing.T) {
	dir := initCLITestRepo(t)
	head := gitOutput(t, dir, "rev-parse", "HEAD")
	runGit(t, dir, "tag", "v1")
	runGit(t, dir, "update-ref", "refs/gitmsg/core/config", head)
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", head)
	runGit(t, dir, "update-ref", "refs/notes/commits", head)
	want := "refs/gitmsg/core/config " + head + "\nrefs/heads/main " + head + "\nrefs/tags/v1 " + head
	if got := refsSnapshot(dir); got != want {
		t.Errorf("refsSnapshot() = %q, want %q", got, want)
	}
	if got := refsSnapshot(t.TempDir()); got != "" {
		t.Errorf("refsSnapshot() outside a repository = %q, want empty", got)
	}
}

// TestServe_fetchMovesTheSnapshot: a fetch that changes no ref moves the snapshot of serve, so the watch loop pushes one time after it.
func TestServe_fetchMovesTheSnapshot(t *testing.T) {
	dir := initCLITestRepo(t)
	var fetches atomic.Int64
	var branch string
	last := serveSnapshot(dir, &fetches, &branch)
	ctx, cancel := context.WithCancel(context.Background())
	fetchLoop(ctx, time.Hour, &fetches, cancel)
	pushes := 0
	watch, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer stop()
	watchRefs(watch, 5*time.Millisecond, last, func() string { return serveSnapshot(dir, &fetches, &branch) }, func() { pushes++ })
	if pushes != 1 {
		t.Errorf("pushes after a fetch with no ref change = %d, want 1", pushes)
	}
}
