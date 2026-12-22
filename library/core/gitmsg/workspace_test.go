// workspace_test.go - Tests for the read of the workspace value
package gitmsg

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestReadWorkspace_identityOfEachOriginForm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		remote string
		url    string
		want   string
	}{
		{"https", "origin", "https://Example.com/Owner/Repo.git", "https://example.com/Owner/Repo"},
		{"scp ssh", "origin", "git@example.com:owner/repo.git", "https://example.com/owner/repo"},
		{"ssh scheme", "origin", "ssh://git@Example.com/owner/repo.git/", "ssh://git@example.com/owner/repo"},
		{"s3", "origin", "s3://S3.Example.com/bucket/repo/", "s3://s3.example.com/bucket/repo"},
		{"first remote with no origin", "upstream", "https://example.com/owner/repo", "https://example.com/owner/repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			mustGit(t, dir, "remote", "add", tt.remote, tt.url)
			ws := ReadWorkspace(dir)
			if ws.RepoURL != protocol.RepoID(tt.want) {
				t.Errorf("RepoURL = %q, want %q", ws.RepoURL, tt.want)
			}
			if ws.Dir != dir {
				t.Errorf("Dir = %q, want %q", ws.Dir, dir)
			}
		})
	}
}

func TestReadWorkspace_noOriginIsLocal(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if got := ReadWorkspace(dir).RepoURL; got != protocol.RepoID("local:"+dir) {
		t.Errorf("RepoURL = %q, want %q", got, "local:"+dir)
	}
}

func TestReadWorkspace_noRemoteNamesTheRoot(t *testing.T) {
	t.Parallel()
	root := initTestRepo(t)
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadWorkspace(sub).RepoURL; got != protocol.RepoID("local:"+root) {
		t.Errorf("RepoURL of a subdirectory = %q, want %q", got, "local:"+root)
	}
	if got := ReadWorkspace(root).RepoURL; got != protocol.RepoID("local:"+root) {
		t.Errorf("RepoURL of the root = %q, want %q", got, "local:"+root)
	}
}

// TestReadWorkspace_noRemoteOneSpellingOfTheRoot: a trailing slash, a doubled slash, a ./ part and a relative path give the identity of the plain root.
func TestReadWorkspace_noRemoteOneSpellingOfTheRoot(t *testing.T) {
	root := initTestRepo(t)
	want := protocol.RepoID("local:" + root)
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root + "/", root + "//", root + "/.", filepath.Join(root, "a") + "/.."} {
		if got := ReadWorkspace(dir).RepoURL; got != want {
			t.Errorf("RepoURL of %q = %q, want %q", dir, got, want)
		}
	}
	t.Chdir(filepath.Dir(root))
	if got := ReadWorkspace(filepath.Base(root)).RepoURL; got != want {
		t.Errorf("RepoURL of the relative path %q = %q, want %q", filepath.Base(root), got, want)
	}
}

func TestReadWorkspace_bareRepositoryKeepsItsDir(t *testing.T) {
	t.Parallel()
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare", "-q")
	if got := ReadWorkspace(bare).RepoURL; got != protocol.RepoID("local:"+bare) {
		t.Errorf("RepoURL = %q, want %q", got, "local:"+bare)
	}
	outside := t.TempDir()
	if got := ReadWorkspace(outside).RepoURL; got != protocol.RepoID("local:"+outside) {
		t.Errorf("RepoURL of a directory that is no repository = %q, want %q", got, "local:"+outside)
	}
}

func TestReadWorkspace_liveForksOnly(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const live, removed = "https://example.com/alice/Fork.git", "https://example.com/bob/fork"
	for _, u := range []string{live, removed} {
		if err := AddFork(dir, u); err != nil {
			t.Fatalf("AddFork(%q) error = %v", u, err)
		}
	}
	if err := RemoveFork(dir, removed); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	ws := ReadWorkspace(dir)
	if want := []protocol.RepoID{"https://example.com/alice/Fork"}; !slices.Equal(ws.Forks, want) {
		t.Errorf("Forks = %v, want %v", ws.Forks, want)
	}
	if len(ws.ForkAddresses) != 1 || ws.ForkAddresses["https://example.com/alice/Fork"] != live {
		t.Errorf("ForkAddresses = %v, want the address %q of the live fork only", ws.ForkAddresses, live)
	}
}

func TestReadWorkspace_userEmail(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mustGit(t, dir, "config", "user.email", "alice@example.com")
	if got := ReadWorkspace(dir).Email; got != "alice@example.com" {
		t.Errorf("Email = %q, want alice@example.com", got)
	}
}

func TestReadWorkspace_nowIsTheTimeOfTheCall(t *testing.T) {
	t.Parallel()
	before := time.Now()
	ws := ReadWorkspace(initTestRepo(t))
	if ws.Now.Before(before) || ws.Now.After(time.Now()) {
		t.Errorf("Now = %v, want the time of the call", ws.Now)
	}
	if ws.Today != utcDate(ws.Now) {
		t.Errorf("Today = %q, want utcDate(Now) = %q", ws.Today, utcDate(ws.Now))
	}
}

func TestUTCDate_differsFromTheLocalDate(t *testing.T) {
	t.Parallel()
	late := time.Date(2026, 11, 28, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	if got := utcDate(late); got != "2026-11-29" {
		t.Errorf("utcDate(%v) = %q, want 2026-11-29", late, got)
	}
}

func TestReadWorkspace_readsTheOriginEachTime(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mustGit(t, dir, "remote", "add", "origin", "https://example.com/owner/old.git")
	if ws := ReadWorkspace(dir); ws.RepoURL != "https://example.com/owner/old" || ws.Address != "https://example.com/owner/old.git" {
		t.Fatalf("first read = %q, %q, want the old origin", ws.RepoURL, ws.Address)
	}
	mustGit(t, dir, "remote", "set-url", "origin", "https://example.com/owner/new.git")
	if ws := ReadWorkspace(dir); ws.RepoURL != "https://example.com/owner/new" || ws.Address != "https://example.com/owner/new.git" {
		t.Errorf("read after set-url = %q, %q, want the new origin", ws.RepoURL, ws.Address)
	}
}

func TestReadWorkspace_noRemoteHasNoAddress(t *testing.T) {
	t.Parallel()
	if got := ReadWorkspace(initTestRepo(t)).Address; got != "" {
		t.Errorf("Address = %q, want empty", got)
	}
}

// TestReadWorkspace_commonGitDir: the common git directory of each repository form is the absolute path that git gives, the same for each spelling of one repository; a directory that is no repository gives its absolute clean path.
func TestReadWorkspace_commonGitDir(t *testing.T) {
	real := func(path string) string {
		t.Helper()
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	mainTree := initTestRepo(t)
	sub := filepath.Join(mainTree, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	mustGit(t, mainTree, "worktree", "add", "-q", "-b", "wt", linked)
	parent := t.TempDir()
	bare := filepath.Join(parent, "ws.git")
	mustGit(t, parent, "init", "-q", "--bare", bare)
	if err := os.MkdirAll(filepath.Join(bare, "refs", "heads"), 0o755); err != nil {
		t.Fatal(err)
	}
	super := initTestRepo(t)
	mustGit(t, super, "-c", "protocol.file.allow=always", "submodule", "add", "-q", mainTree, "inner")
	none := t.TempDir()
	mainGitDir := real(filepath.Join(mainTree, ".git"))
	tests := []struct{ name, dir, want string }{
		{"work tree", mainTree, mainGitDir},
		{"work tree with a trailing slash", mainTree + "/", mainGitDir},
		{"subdirectory", sub, mainGitDir},
		{"linked worktree", linked, mainGitDir},
		{".git directory", filepath.Join(mainTree, ".git"), mainGitDir},
		{"bare repository", bare, real(bare)},
		{"bare repository with a trailing slash", bare + "/", real(bare)},
		{"directory in a bare repository", filepath.Join(bare, "refs", "heads"), real(bare)},
		{"submodule", filepath.Join(super, "inner"), real(filepath.Join(super, ".git", "modules", "inner"))},
		{"no repository", none + "/", none},
	}
	for _, tt := range tests {
		if got := ReadWorkspace(tt.dir).CommonDir; got != tt.want {
			t.Errorf("CommonDir of the %s %q = %q, want %q", tt.name, tt.dir, got, tt.want)
		}
	}
	t.Chdir(parent)
	if got := ReadWorkspace("ws.git").CommonDir; got != real(bare) {
		t.Errorf("CommonDir of the relative path of the bare repository = %q, want %q", got, real(bare))
	}
}

func TestReadWorkspace_gitProcesses(t *testing.T) {
	dir := initTestRepo(t)
	mustGit(t, dir, "remote", "add", "origin", "https://example.com/owner/repo")
	if err := AddFork(dir, testFork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	var calls [][]string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if workdir == dir {
			calls = append(calls, args)
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	for _, read := range []string{"first", "second"} {
		calls = nil
		ReadWorkspace(dir)
		if len(calls) != 3 {
			t.Errorf("git processes of the %s read = %d, want 3: %v", read, len(calls), calls)
		}
	}
}

func TestReadWorkspace_noRepositoryLogsNothing(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(previous)
	dir := t.TempDir()
	ws := ReadWorkspace(dir)
	if ws.Dir != dir || ws.RepoURL != protocol.RepoID("local:"+dir) || ws.Address != "" || len(ws.Forks) != 0 || len(ws.ForkAddresses) != 0 {
		t.Errorf("ReadWorkspace(no repository) = %+v, want the directory, a local identity, no address and no fork", ws)
	}
	if logged.Len() != 0 {
		t.Errorf("log of ReadWorkspace(no repository) = %q, want none", logged.String())
	}
}

func TestReadWorkspace_addressAndEmailEqualThePresentReaders(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup [][]string
		want  string
	}{
		{"origin and another remote", [][]string{{"remote", "add", "alpha", "https://example.com/a"}, {"remote", "add", "origin", "https://example.com/o.git"}}, "https://example.com/o.git"},
		{"no remote", nil, ""},
		{"insteadOf", [][]string{{"config", "url.https://example.com/.insteadOf", "ex:"}, {"remote", "add", "origin", "ex:owner/repo.git"}}, "https://example.com/owner/repo.git"},
		{"longest insteadOf", [][]string{{"config", "url.https://a.example.com/.insteadOf", "ex:"}, {"config", "url.https://b.example.com/.insteadOf", "ex:owner/"}, {"remote", "add", "origin", "ex:owner/repo"}}, "https://b.example.com/repo"},
		{"pushurl", [][]string{{"remote", "add", "origin", "https://example.com/fetch"}, {"config", "remote.origin.pushurl", "https://example.com/push"}}, "https://example.com/fetch"},
		{"two url values", [][]string{{"remote", "add", "origin", "https://example.com/one"}, {"config", "--add", "remote.origin.url", "https://example.com/two"}}, "https://example.com/one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			for _, args := range tt.setup {
				mustGit(t, dir, args...)
			}
			ws := ReadWorkspace(dir)
			if present := remoteVURL(t, dir); string(ws.Address) != tt.want || string(ws.Address) != present {
				t.Errorf("Address = %q, want %q, git remote -v gives %q", ws.Address, tt.want, present)
			}
			if want := git.PushURL(dir, "origin"); string(ws.PushAddress) != want {
				t.Errorf("PushAddress = %q, want the push URL %q of origin", ws.PushAddress, want)
			}
			if ws.Email != git.GetGitConfig(dir, "user.email") || ws.Email != "test@test.com" {
				t.Errorf("Email = %q, want %q", ws.Email, git.GetGitConfig(dir, "user.email"))
			}
		})
	}
}

// remoteVURL gives the fetch URL that git remote -v lists for origin, else for the first remote by name, as the reader before the batched read did.
func remoteVURL(t *testing.T, dir string) string {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"remote", "-v"})
	if err != nil {
		t.Fatalf("git remote -v: %v", err)
	}
	urls := map[string]string{}
	for _, line := range strings.Split(out.Stdout, "\n") {
		if fields := strings.Fields(line); len(fields) == 3 && fields[2] == "(fetch)" {
			urls[fields[0]] = fields[1]
		}
	}
	if url, ok := urls["origin"]; ok {
		return url
	}
	if len(urls) == 0 {
		return ""
	}
	return urls[slices.Min(slices.Collect(maps.Keys(urls)))]
}

func TestReadWorkspace_firstRemoteByNameWithNoOrigin(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mustGit(t, dir, "remote", "add", "zeta", "https://example.com/z")
	mustGit(t, dir, "remote", "add", "alpha", "https://example.com/a")
	if got := ReadWorkspace(dir).Address; got != "https://example.com/a" {
		t.Errorf("Address = %q, want the remote alpha", got)
	}
}

func TestReadWorkspace_addressEqualsGit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		config string
		setup  [][]string
		remote string
		want   string
	}{
		{"insteadOf tie of a base with an earlier line", "[url \"https://a.example.com/\"]\n\tinsteadOf = zzz:\n[url \"https://b.example.com/\"]\n\tinsteadOf = short:\n[url \"https://a.example.com/\"]\n\tinsteadOf = short:\n", [][]string{{"remote", "add", "origin", "short:owner/repo"}}, "origin", "https://a.example.com/owner/repo"},
		{"insteadOf tie of two bases", "", [][]string{{"config", "url.https://a.example.com/.insteadOf", "short:"}, {"config", "url.https://b.example.com/.insteadOf", "short:"}, {"remote", "add", "origin", "short:owner/repo"}}, "origin", "https://a.example.com/owner/repo"},
		{"origin with an empty url", "", [][]string{{"config", "remote.origin.url", ""}, {"remote", "add", "other", "https://example.com/a/other"}}, "other", "https://example.com/a/other"},
		{"origin url with a space", "", [][]string{{"remote", "add", "origin", "/srv/my repo/x.git"}}, "origin", "/srv/my repo/x.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			if tt.config != "" {
				f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o644)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteString(tt.config); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			for _, args := range tt.setup {
				mustGit(t, dir, args...)
			}
			got := string(ReadWorkspace(dir).Address)
			out, err := git.ExecGit(dir, []string{"ls-remote", "--get-url", tt.remote})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want || got != out.Stdout {
				t.Errorf("Address = %q, want %q, git ls-remote --get-url %s gives %q", got, tt.want, tt.remote, out.Stdout)
			}
		})
	}
}

func TestReadWorkspace_repositoryWithAForkRefThatGitCannotRead(t *testing.T) {
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare", "-q")
	tests := []struct {
		name, dir, gitDir string
	}{
		{"bare", bare, bare},
		{"work tree", initTestRepo(t), ""},
	}
	for _, tt := range tests {
		gitDir := tt.gitDir
		if gitDir == "" {
			gitDir = filepath.Join(tt.dir, ".git")
		}
		ref := filepath.Join(gitDir, "refs", "gitmsg", "core", "forks", "broken")
		if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ref, []byte(strings.Repeat("12", 20)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if ws := ReadWorkspace(tt.dir); !ws.Repository || len(ws.Forks) != 0 {
			t.Errorf("%s: Repository = %v, Forks = %v, want a repository with no fork", tt.name, ws.Repository, ws.Forks)
		}
	}
	if ws := ReadWorkspace(t.TempDir()); ws.Repository {
		t.Errorf("Repository of a directory that is no repository = true, want false")
	}
}

func TestReadWorkspace_emailOfEachConfigScope(t *testing.T) {
	global := filepath.Join(t.TempDir(), "global")
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = workdir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+global, "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		return &git.ExecResult{Stdout: strings.TrimSpace(string(out))}, nil
	})
	defer restore()
	dir := initTestRepo(t)
	mustGit(t, dir, "config", "--unset", "user.email")
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadWorkspace(dir).Email; got != "" || got != git.GetGitConfig(dir, "user.email") {
		t.Errorf("Email with none = %q, want empty", got)
	}
	if err := os.WriteFile(global, []byte("[user]\n\temail = global@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadWorkspace(dir).Email; got != "global@example.com" || got != git.GetGitConfig(dir, "user.email") {
		t.Errorf("Email only in the global config = %q, want global@example.com", got)
	}
	included := filepath.Join(t.TempDir(), "included")
	if err := os.WriteFile(included, []byte("[user]\n\temail = included@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "config", "include.path", included)
	if got := ReadWorkspace(dir).Email; got != "included@example.com" || got != git.GetGitConfig(dir, "user.email") {
		t.Errorf("Email of an include = %q, want included@example.com", got)
	}
}

func TestReadWorkspace_rootOfTheWorkTree(t *testing.T) {
	t.Parallel()
	root := initTestRepo(t)
	sub := filepath.Join(root, "a")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	want, err := git.GetRootDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if ws := ReadWorkspace(sub); ws.Root != want || !ws.Repository {
		t.Errorf("ReadWorkspace(subdirectory) = Root %q, Repository %v, want %q, true", ws.Root, ws.Repository, want)
	}
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare", "-q")
	if ws := ReadWorkspace(bare); ws.Root != bare || !ws.Repository {
		t.Errorf("ReadWorkspace(bare) = Root %q, Repository %v, want the directory, true", ws.Root, ws.Repository)
	}
	outside := t.TempDir()
	if ws := ReadWorkspace(outside); ws.Root != outside || ws.Repository {
		t.Errorf("ReadWorkspace(no repository) = Root %q, Repository %v, want the directory, false", ws.Root, ws.Repository)
	}
}

func TestIsWorkspaceOrFork_equalsEachFormOfItsCallers(t *testing.T) {
	t.Parallel()
	registered := func(ws Workspace, u string) bool {
		return protocol.RepoID(u) == ws.RepoURL || slices.Contains(ws.Forks, protocol.NormalizeURL(u))
	}
	inFamily := func(ws Workspace, u string) bool {
		return slices.Contains([]string{string(ws.RepoURL), string(ws.Forks[0])}, u)
	}
	hook := func(ws Workspace, u string) bool {
		identity := protocol.NormalizeURL(u)
		return identity == ws.RepoURL || slices.Contains(ws.Forks, identity)
	}
	remote := Workspace{RepoURL: "https://example.com/owner/repo", Forks: []protocol.RepoID{"https://example.com/alice/fork"}}
	local := Workspace{RepoURL: "local:/work/repo.git", Forks: []protocol.RepoID{"local:/work/fork"}}
	tests := []struct {
		name     string
		ws       Workspace
		url      string
		identity bool
		want     bool
	}{
		{"the workspace", remote, "https://example.com/owner/repo", true, true},
		{"a fork", remote, "https://example.com/alice/fork", true, true},
		{"another repository", remote, "https://example.com/bob/other", true, false},
		{"a local workspace with .git", local, "local:/work/repo.git", true, true},
		{"a local fork", local, "local:/work/fork", true, true},
		{"another local repository", local, "local:/work/repo", true, false},
		{"an address of a fork with .git and another case", remote, "https://Example.com/alice/fork.git", false, true},
		{"an address of the workspace with .git", remote, "https://example.com/owner/repo.git/", false, true},
		{"an address of another repository", remote, "https://example.com/bob/other.git", false, false},
	}
	for _, tt := range tests {
		id := protocol.RepoID(tt.url)
		if !tt.identity {
			id = protocol.NormalizeURL(tt.url)
		}
		got := IsWorkspaceOrFork(tt.ws, id)
		// The hook runs only for a workspace with an origin, so it never gets a local identity.
		if got != tt.want || !strings.HasPrefix(tt.url, "local:") && got != hook(tt.ws, tt.url) {
			t.Errorf("%s: IsWorkspaceOrFork = %v, want %v, the hook form gives %v", tt.name, got, tt.want, hook(tt.ws, tt.url))
		}
		if tt.identity && (got != registered(tt.ws, tt.url) || got != inFamily(tt.ws, tt.url)) {
			t.Errorf("%s: IsWorkspaceOrFork = %v, the registered form gives %v, the family form %v", tt.name, got, registered(tt.ws, tt.url), inFamily(tt.ws, tt.url))
		}
	}
	if got := WorkspaceAndForks(remote); !slices.Equal(got, []protocol.RepoID{remote.RepoURL, remote.Forks[0]}) {
		t.Errorf("WorkspaceAndForks = %v, want the workspace, then the forks", got)
	}
}

// TestReadWorkspace_addressKeepsUserInformation keeps the origin as git gives it in the address, drops its user information from the identity and from the push result, whose URL is the push URL, and pushes by the remote name.
func TestReadWorkspace_addressKeepsUserInformation(t *testing.T) {
	t.Parallel()
	const origin = "https://user:tok@example.invalid/o/r.git"
	dir := initTestRepo(t)
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare")
	mustGit(t, dir, "remote", "add", "origin", origin)
	mustGit(t, dir, "config", "url."+bare+".pushInsteadOf", origin)
	ws := ReadWorkspace(dir)
	if ws.Address != origin || ws.RepoURL != "https://example.invalid/o/r" {
		t.Fatalf("ReadWorkspace() = address %q, identity %q", ws.Address, ws.RepoURL)
	}
	if err := AddFork(dir, "https://example.invalid/f/r"); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	res, err := PushWithProgress(dir, false, nil, "", false, false, false, nil, nil)
	if err != nil || res.Remote != "origin" || res.RemoteURL != bare {
		t.Fatalf("PushWithProgress() = %+v, %v, want a push to origin with the push URL", res, err)
	}
	if out, err := git.ExecGit(bare, []string{"for-each-ref", "refs/gitmsg/core/forks/"}); err != nil || out.Stdout == "" {
		t.Errorf("the bare repository of the push has no fork ref: %v", err)
	}
	mustGit(t, dir, "config", "--unset", "url."+bare+".pushInsteadOf")
	if res, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil); err != nil || res.RemoteURL != "https://example.invalid/o/r.git" {
		t.Errorf("a dry run = %+v, %v, want the URL with no user information", res, err)
	}
}

// TestRepositoryOfText_workspaceWords: my and workspace name the workspace, each other text is its identity, and a text with no identity gives none.
func TestRepositoryOfText_workspaceWords(t *testing.T) {
	ws := Workspace{RepoURL: "https://example.com/team/app"}
	for text, want := range map[string]protocol.RepoID{
		"my":                           ws.RepoURL,
		"workspace":                    ws.RepoURL,
		" my ":                         ws.RepoURL,
		"https://GitHub.com/u/r.git/":  "https://github.com/u/r",
		"https://user:tok@host.test/r": "https://host.test/r",
		"https://tok@":                 "",
		"":                             "",
	} {
		if got := RepositoryOfText(ws, text); got != want {
			t.Errorf("RepositoryOfText(%q) = %q, want %q", text, got, want)
		}
	}
}
