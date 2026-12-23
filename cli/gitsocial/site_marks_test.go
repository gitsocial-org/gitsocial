// site_marks_test.go - Tests of the records of the checked signatures that each entry of a site pass writes to a bucket
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// marksKey is the key of the records of a bucket under the prefix repo/.
const marksKey = "repo/.gitsocial/site/verified.json"

// signedEmptyCommit makes an SSH key and a signed empty commit on the current branch of the repository, and returns its full hash and the SHA256 fingerprint of the key.
func signedEmptyCommit(t *testing.T, dir string, env []string) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 2 {
		t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
	}
	gitIn(t, dir, env, "-c", "gpg.format=ssh", "-c", "user.signingkey="+key, "commit", "-q", "-S", "--allow-empty", "-m", "signed")
	return strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "HEAD")), fields[1]
}

// openTestCache opens the cache directory in the test process until the cleanup or the next open.
func openTestCache(t *testing.T, cacheDir string) {
	t.Helper()
	cache.Reset()
	t.Cleanup(cache.Reset)
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
}

// bindKey writes into the cache directory a positive forge binding of the key to the email.
func bindKey(t *testing.T, cacheDir, fingerprint, email string) {
	t.Helper()
	openTestCache(t, cacheDir)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'forge_gpg', 'example.test', 1, ?)`, fingerprint, email, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	cache.Reset()
}

// bindCommit writes into the cache directory the row of the commit of the workspace with its signer key and a positive forge binding of the key to the git author email.
func bindCommit(t *testing.T, dir, cacheDir, hash, fingerprint, email string) {
	t.Helper()
	openTestCache(t, cacheDir)
	key := fingerprint
	row := cache.Commit{Hash: hash[:12], RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Branch: "main", AuthorName: "CLI Test", AuthorEmail: email, Message: "signed", Timestamp: time.Now(), SignerKey: &key}
	if err := cache.InsertCommits([]cache.Commit{row}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	bindKey(t, cacheDir, fingerprint, email)
}

// commitRows returns the count of the commit rows of the cache directory.
func commitRows(t *testing.T, cacheDir string) int {
	t.Helper()
	openTestCache(t, cacheDir)
	defer cache.Reset()
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits`).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("count the commit rows: %v", err)
	}
	return n
}

// bucketRecords returns the email of each record of the file of the bucket by full hash, none with no file.
func bucketRecords(t *testing.T, fixture *s3Fixture) map[string]string {
	t.Helper()
	body, ok := fixture.object(marksKey)
	if !ok {
		return nil
	}
	raw, err := objstore.BrotliDecompress(body)
	if err != nil {
		t.Fatalf("decompress %s: %v", marksKey, err)
	}
	var doc struct {
		V      int `json:"v"`
		Checks []struct {
			Email string `json:"email"`
		} `json:"checks"`
		Commits map[string]int `json:"commits"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.V != 1 {
		t.Fatalf("parse %s: %v: %s", marksKey, err, raw)
	}
	out := map[string]string{}
	for hash, i := range doc.Commits {
		out[hash] = doc.Checks[i].Email
	}
	return out
}

// pushWithCache runs gitsocial push with the cache directory in a child process.
func pushWithCache(t *testing.T, dir, cacheDir string, env []string, args ...string) {
	t.Helper()
	push := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", cacheDir, "push"}, args...)...)
	push.Env = env
	out, err := push.CombinedOutput()
	if err != nil {
		t.Fatalf("gitsocial push %v: %v\n%s", args, err, out)
	}
}

// TestPush_marksFollowTheGuards: a dry run, --no-site, a git push with no site hook, a bucket with no publish and a thin bucket get no file of records and write no cache row; a gitsocial push to a publishing bucket writes the record of the signed commit.
func TestPush_marksFollowTheGuards(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	hash, fingerprint := signedEmptyCommit(t, dir, env)
	bindCommit(t, dir, cacheDir, hash, fingerprint, "cli-test@test.com")
	rows := commitRows(t, cacheDir)
	none := func(step string) {
		t.Helper()
		if _, ok := fixture.object(marksKey); ok {
			t.Errorf("%s wrote the records", step)
		}
		if n := commitRows(t, cacheDir); n != rows {
			t.Errorf("%s wrote %d cache rows", step, n-rows)
		}
	}
	pushWithCache(t, dir, cacheDir, env, "--dry-run", "bucket")
	none("a dry run")
	pushWithCache(t, dir, cacheDir, env, "--no-site", "bucket")
	none("push --no-site")
	gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+cacheDir), "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
	none("a git push with no site hook")
	pushWithCache(t, dir, cacheDir, env, "bucket")
	if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
		t.Errorf("records after gitsocial push = %v, want the record of %s", records, hash)
	}

	plain, plainCache, plainFixture, plainEnv := newPushBucket(t)
	plainHash, plainKey := signedEmptyCommit(t, plain, plainEnv)
	bindCommit(t, plain, plainCache, plainHash, plainKey, "cli-test@test.com")
	plainRows := commitRows(t, plainCache)
	pushWithCache(t, plain, plainCache, plainEnv, "bucket")
	if _, ok := plainFixture.object(marksKey); ok {
		t.Error("a bucket with no publish got the records")
	}
	if n := commitRows(t, plainCache); n != plainRows {
		t.Errorf("a push to a bucket with no publish wrote %d cache rows", n-plainRows)
	}

	tf := newThinFork(t)
	setCLIBucketEnv(t, tf)
	thinCache := t.TempDir()
	mustRunCLI(t, tf.forkDir, thinCache, "config", "site", "set", "publish", "true")
	thinHash, thinKey := signedEmptyCommit(t, tf.forkDir, tf.env)
	bindCommit(t, tf.forkDir, thinCache, thinHash, thinKey, "fork@test.com")
	thinRows := commitRows(t, thinCache)
	pushWithCache(t, tf.forkDir, thinCache, tf.env, "fork")
	if _, ok := tf.fixture.object("fork/.gitsocial/site/verified.json"); ok {
		t.Error("a thin bucket got the records")
	}
	if n := commitRows(t, thinCache); n != thinRows {
		t.Errorf("a push to a thin bucket wrote %d cache rows", n-thinRows)
	}
}

// dirFiles returns each file of a directory with its bytes, "absent" for no directory.
func dirFiles(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "absent"
	}
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var b strings.Builder
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		b.WriteString(e.Name() + "\x00" + string(data) + "\x00")
	}
	return b.String()
}

// TestS3Helper_marksOpenTheCacheOnlyWhenItExists: the remote helper of a plain git push opens the cache for the records only through OpenCurrent; with no file, an older file, a held lock and an open error, the push and the pass are complete and the cache directory is as before, each failure with one note, and a cache of the present version gives the record.
func TestS3Helper_marksOpenTheCacheOnlyWhenItExists(t *testing.T) {
	fullTierOnly(t)
	for _, tt := range []struct {
		name     string
		setup    func(t *testing.T, cacheDir string) func()
		wantNote bool
	}{
		{"no file", func(t *testing.T, cacheDir string) func() { return func() {} }, false},
		{"an older file", func(t *testing.T, cacheDir string) func() {
			setCacheVersion(t, cacheDir, -1)
			return func() {}
		}, true},
		{"a held lock", func(t *testing.T, cacheDir string) func() {
			lock, err := os.OpenFile(filepath.Join(cacheDir, "cache.lock"), os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if err := holdExclusive(lock); err != nil {
				t.Skipf("no exclusive lock: %v", err)
			}
			return func() { lock.Close() }
		}, true},
		{"an open error", func(t *testing.T, cacheDir string) func() {
			if err := os.Chmod(cacheDir, 0o500); err != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Chmod(cacheDir, 0o700) }
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, cacheDir, fixture, env := newPushBucket(t)
			mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
			hash, fingerprint := signedEmptyCommit(t, dir, env)
			helperCache := filepath.Join(t.TempDir(), "helper")
			if tt.name != "no file" {
				bindCommit(t, dir, helperCache, hash, fingerprint, "cli-test@test.com")
			}
			release := tt.setup(t, helperCache)
			before := dirFiles(t, helperCache)
			out := gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+helperCache), "push", "bucket", "main", "refs/gitmsg/core/config")
			release()
			if after := dirFiles(t, helperCache); after != before {
				t.Errorf("the cache directory changed")
			}
			if _, ok := fixture.object("repo/.gitsocial/site/push-state"); !ok {
				t.Errorf("the pass is not complete:\n%s", out)
			}
			if n := strings.Count(out, "gitsocial s3: signature records: "); n != map[bool]int{true: 1, false: 0}[tt.wantNote] {
				t.Errorf("notes of the step = %d, want one for %v:\n%s", n, tt.wantNote, out)
			}
			if _, ok := fixture.object(marksKey); ok {
				t.Error("the push wrote records from a cache that it must not open")
			}
		})
	}
	t.Run("the present version", func(t *testing.T) {
		dir, cacheDir, fixture, env := newPushBucket(t)
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
		hash, fingerprint := signedEmptyCommit(t, dir, env)
		helperCache := filepath.Join(t.TempDir(), "helper")
		bindCommit(t, dir, helperCache, hash, fingerprint, "cli-test@test.com")
		gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+helperCache), "push", "bucket", "main", "refs/gitmsg/core/config")
		if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
			t.Errorf("records = %v, want the record of %s", records, hash)
		}
	})
}

// setCacheVersion moves the user_version of the cache file of the directory by the step.
func setCacheVersion(t *testing.T, cacheDir string, step int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(cacheDir, "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = ` + strconv.Itoa(version+step)); err != nil {
		t.Fatal(err)
	}
}

// TestPush_newSignedCommitGetsItsRecord: a signed commit and then gitsocial push --no-check or push --no-check --site-only, with a binding of its key in the cache and no fetch, gives its record and sends no request.
func TestPush_newSignedCommitGetsItsRecord(t *testing.T) {
	var requests atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	for _, args := range [][]string{{"bucket"}, {"--site-only", "bucket"}} {
		dir, cacheDir, fixture, env := newPushBucket(t)
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
		hash, fingerprint := signedEmptyCommit(t, dir, env)
		bindKey(t, cacheDir, fingerprint, "cli-test@test.com")
		if args[0] == "--site-only" {
			gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
		}
		pushWithCache(t, dir, cacheDir, append(env, "HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL), append([]string{"--no-check"}, args...)...)
		if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
			t.Errorf("push %v: records = %v, want the record of the new signed commit %s", args, records, hash)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("the pushes sent %d requests", n)
	}
}

// checkForge is a forge of the test process that answers the commits API with its answer and counts its requests; with a block, it signs as web-flow with the address noreply@<host> and gives the block of web-flow.
type checkForge struct {
	host     string
	answer   func() (*forge.CommitVerification, error)
	block    string
	requests atomic.Int64
}

func (f *checkForge) Host() string { return f.host }

func (f *checkForge) SigningLogin() string {
	if f.block == "" {
		return ""
	}
	return "web-flow"
}

func (f *checkForge) SigningEmail() string {
	if f.block == "" {
		return ""
	}
	return "noreply@" + f.host
}

func (f *checkForge) FetchGPGKeys(_ context.Context, user string) (string, error) {
	if f.block == "" || user != f.SigningLogin() {
		return "", forge.ErrNotFound
	}
	return f.block, nil
}

func (f *checkForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	f.requests.Add(1)
	return f.answer()
}

// inProcessBucket makes a publishing bucket of the test whose workspace has its origin on the host of the forge, and sets the environment of the bucket in the test process, where the helper of a test process fails, so an in-process push may only run the site step.
func inProcessBucket(t *testing.T, f *checkForge) (string, string, *s3Fixture, []string) {
	t.Helper()
	t.Setenv("GITSOCIAL_PERSONAL_REPO", filepath.Join(t.TempDir(), "personal"))
	dir, cacheDir, fixture, env := newPushBucket(t)
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GITSOCIAL_S3_") || strings.HasPrefix(key, "AWS_") {
			t.Setenv(key, value)
		}
	}
	forge.Register(f)
	gitIn(t, dir, env, "remote", "set-url", "origin", "https://"+f.host+"/team/repo.git")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	return dir, cacheDir, fixture, env
}

// sendRefs pushes the refs of the workspace to the bucket with the helper of the child binary and no site pass.
func sendRefs(t *testing.T, dir string, env []string) {
	t.Helper()
	gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
}

// TestPush_asksTheSourcesBeforeTheRecords: a push with no binding in the cache asks the forge and writes the record of the attested commit in the same push; in the test process, the push is push --site-only after a git push with no site pass.
func TestPush_asksTheSourcesBeforeTheRecords(t *testing.T) {
	f := &checkForge{host: "forge-check.example.test", answer: func() (*forge.CommitVerification, error) {
		return &forge.CommitVerification{Verified: true, AuthorEmail: "cli-test@test.com", CommitterEmail: "cli-test@test.com", AccountID: "7"}, nil
	}}
	dir, cacheDir, fixture, env := inProcessBucket(t, f)
	hash, _ := signedEmptyCommit(t, dir, env)
	sendRefs(t, dir, env)
	mustRunCLI(t, dir, cacheDir, "push", "--site-only", "bucket")
	if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
		t.Errorf("records = %v, want the record of %s after %d requests", records, hash, f.requests.Load())
	}
}

// TestPush_noAnswerKeepsThePush: a push whose forge gives no answer succeeds and writes the records of the bindings of the cache.
func TestPush_noAnswerKeepsThePush(t *testing.T) {
	f := &checkForge{host: "forge-no-answer.example.test", answer: func() (*forge.CommitVerification, error) {
		return nil, fmt.Errorf("rate limit: %w", forge.ErrNoAnswer)
	}}
	dir, cacheDir, fixture, env := inProcessBucket(t, f)
	bound, fingerprint := signedEmptyCommit(t, dir, env)
	bindKey(t, cacheDir, fingerprint, "cli-test@test.com")
	signedEmptyCommit(t, dir, env)
	sendRefs(t, dir, env)
	mustRunCLI(t, dir, cacheDir, "push", "--site-only", "bucket")
	if f.requests.Load() == 0 {
		t.Error("the push asked the forge nothing")
	}
	if records := bucketRecords(t, fixture); records[bound] != "cli-test@test.com" {
		t.Errorf("records = %v, want the record of %s from the cache", records, bound)
	}
}

// TestPush_noCheckSendsNoRequest: push --no-check, a dry run, --no-site and a plain git push of a workspace with a forge origin send no request, and push --no-check writes the records of the cache; a last push with no flag sends requests, so the full path of the test reaches the check.
func TestPush_noCheckSendsNoRequest(t *testing.T) {
	var requests atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	hash, fingerprint := signedEmptyCommit(t, dir, env)
	bindKey(t, cacheDir, fingerprint, "cli-test@test.com")
	signedEmptyCommit(t, dir, env)
	proxied := append(env, "HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL)
	for _, args := range [][]string{{"--dry-run", "bucket"}, {"--no-site", "bucket"}, {"--no-check", "bucket"}} {
		pushWithCache(t, dir, cacheDir, proxied, args...)
		if n := requests.Load(); n != 0 {
			t.Errorf("push %v sent %d requests", args, n)
		}
	}
	if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
		t.Errorf("records after push --no-check = %v, want the record of %s", records, hash)
	}
	signedEmptyCommit(t, dir, env)
	gitIn(t, dir, append(proxied, "GITSOCIAL_CACHE_DIR="+cacheDir), "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
	if n := requests.Load(); n != 0 {
		t.Errorf("a plain git push sent %d requests", n)
	}
	pushWithCache(t, dir, cacheDir, proxied, "bucket")
	if n := requests.Load(); n == 0 {
		t.Error("a push with no flag sent no request, so the test does not reach the check of the full push")
	}
}

// bucketChecks returns the source, the host and the email of each record of the file of the bucket by full hash.
func bucketChecks(t *testing.T, fixture *s3Fixture) map[string]string {
	t.Helper()
	body, ok := fixture.object(marksKey)
	if !ok {
		return nil
	}
	raw, err := objstore.BrotliDecompress(body)
	if err != nil {
		t.Fatalf("decompress %s: %v", marksKey, err)
	}
	var doc struct {
		Checks []struct {
			Source string `json:"source"`
			Host   string `json:"host"`
			Email  string `json:"email"`
		} `json:"checks"`
		Commits map[string]int `json:"commits"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v: %s", marksKey, err, raw)
	}
	out := map[string]string{}
	for hash, i := range doc.Commits {
		c := doc.Checks[i]
		out[hash] = c.Source + " " + c.Host + " <" + c.Email + ">"
	}
	return out
}

// TestPush_forgeSignedRecord: a push asks the block of the signing login for a merge commit that the forge signed and writes its record with the source forge_signed, the forge host and no email.
func TestPush_forgeSignedRecord(t *testing.T) {
	f := &checkForge{host: "forge-signed.example.test", answer: func() (*forge.CommitVerification, error) {
		return nil, forge.ErrNotFound
	}}
	keyID := gpgTestKey(t)
	out, err := exec.Command("gpg", "--armor", "--export", keyID).Output()
	if err != nil {
		t.Fatalf("gpg --export: %v", err)
	}
	f.block = string(out)
	dir, cacheDir, fixture, env := inProcessBucket(t, f)
	base := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "HEAD"))
	side := strings.TrimSpace(gitIn(t, dir, env, "commit-tree", base+"^{tree}", "-p", base, "-m", "side"))
	merged := strings.TrimSpace(gitIn(t, dir, append(env, "GNUPGHOME="+os.Getenv("GNUPGHOME"), "GIT_COMMITTER_EMAIL="+f.SigningEmail()), "-c", "gpg.format=openpgp", "-c", "user.signingkey="+keyID, "-c", "gpg.program=gpg", "commit-tree", base+"^{tree}", "-p", base, "-p", side, "-S", "-m", "merged on the forge"))
	gitIn(t, dir, env, "update-ref", "refs/heads/main", merged)
	sendRefs(t, dir, env)
	mustRunCLI(t, dir, cacheDir, "push", "--site-only", "bucket")
	if got, want := bucketChecks(t, fixture), "forge_signed "+f.host+" <>"; got[merged] != want || len(got) != 1 {
		t.Errorf("records = %v, want %q of %s", got, want, merged)
	}
}
