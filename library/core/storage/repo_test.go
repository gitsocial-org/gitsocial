// repo_test.go - Tests for bare repository storage management
package storage

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var baseSourceRepoDir string

func TestMain(m *testing.M) {
	dir, err := testutil.NewRepoTemplate()
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	git.ExecGit(dir, []string{"checkout", "-b", "gitmsg/social/posts"})
	git.CreateCommit(dir, git.CommitOptions{Message: "post", AllowEmpty: true})
	git.ExecGit(dir, []string{"checkout", "main"})
	baseSourceRepoDir = dir
	os.Exit(m.Run())
}

func cloneFixture(t *testing.T) string {
	t.Helper()
	return testutil.CopyRepo(t, baseSourceRepoDir)
}

// failOnArg returns an ExecFunc that fails with exit code 128 when any arg matches failArg.
func failOnArg(failArg string) git.ExecFunc {
	return func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		for _, arg := range args {
			if arg == failArg {
				return nil, &git.GitError{
					Op:     "git " + strings.Join(args, " "),
					Args:   args,
					Err:    git.ErrGitExec,
					Stderr: "mock failure on " + failArg,
					Code:   128,
				}
			}
		}
		return git.DefaultExec(ctx, workdir, args)
	}
}

// initSourceRepo creates a git repo with commits and a gitmsg branch, returns dir.
func initSourceRepo(t *testing.T) string {
	t.Helper()
	return cloneFixture(t)
}

// pushToBare creates a bare repo and pushes all branches from source, returns bare dir.
func pushToBare(t *testing.T, sourceDir string) string {
	t.Helper()
	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})
	git.ExecGit(sourceDir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(sourceDir, []string{"push", "origin", "--all"})
	return bareDir
}

// --- urlToDirectoryName tests ---

func TestUrlToDirectoryName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		url  string
		want string
	}{
		{"https github", "https://github.com/user/repo", "github.com-user-repo"},
		{"https with .git", "https://github.com/user/repo.git", "github.com-user-repo"},
		{"http prefix", "http://github.com/user/repo", "github.com-user-repo"},
		{"colon replaced", "git:github.com/user/repo", "git-github.com-user-repo"},
		{"slash replaced", "https://gitlab.com/org/sub/repo", "gitlab.com-org-sub-repo"},
		{"no prefix", "github.com/user/repo", "github.com-user-repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := urlToDirectoryName(protocol.RepoID(tt.url))
			if got != tt.want {
				t.Errorf("urlToDirectoryName(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestUrlToDirectoryName_truncation(t *testing.T) {
	t.Parallel()
	longURL := "https://github.com/organization-with-very-long-name/repository-with-extremely-long-name-that-exceeds-limit"
	got := urlToDirectoryName(protocol.RepoID(longURL))
	if len(got) > 50 {
		t.Errorf("urlToDirectoryName() length = %d, want <= 50", len(got))
	}
}

// --- GetStorageDir tests ---

func TestGetStorageDir(t *testing.T) {
	t.Parallel()
	baseDir := "/tmp/cache"
	repoURL := "https://github.com/user/repo"

	got := GetStorageDir(baseDir, protocol.RepoID(repoURL))

	if !strings.HasPrefix(got, filepath.Join(baseDir, "repositories")) {
		t.Errorf("GetStorageDir() = %q, should start with %q", got, filepath.Join(baseDir, "repositories"))
	}
	if !strings.Contains(got, "github.com-user-repo") {
		t.Errorf("GetStorageDir() = %q, should contain directory name", got)
	}
}

func TestGetStorageDir_deterministic(t *testing.T) {
	t.Parallel()
	baseDir := "/tmp/cache"
	repoURL := "https://github.com/user/repo"

	first := GetStorageDir(baseDir, protocol.RepoID(repoURL))
	second := GetStorageDir(baseDir, protocol.RepoID(repoURL))
	if first != second {
		t.Errorf("GetStorageDir() not deterministic: %q != %q", first, second)
	}
}

func TestGetStorageDir_uniqueForDifferentURLs(t *testing.T) {
	t.Parallel()
	baseDir := "/tmp/cache"
	dir1 := GetStorageDir(baseDir, "https://github.com/user/repo1")
	dir2 := GetStorageDir(baseDir, "https://github.com/user/repo2")
	if dir1 == dir2 {
		t.Errorf("GetStorageDir() should return unique dirs for different URLs: both = %q", dir1)
	}
}

// --- EnsureRepository tests ---

func TestEnsureRepository_createsBareRepo(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/repo"

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if storageDir == "" {
		t.Fatal("storageDir is empty")
	}

	// Verify bare repo was initialized
	if !git.IsRepository(storageDir) {
		t.Error("storage dir is not a git repository")
	}

	// Verify upstream remote points to repoURL
	result, err := git.ExecGit(storageDir, []string{"remote", "get-url", "upstream"})
	if err != nil {
		t.Fatalf("get remote url error = %v", err)
	}
	if strings.TrimSpace(result.Stdout) != repoURL {
		t.Errorf("upstream url = %q, want %q", strings.TrimSpace(result.Stdout), repoURL)
	}
}

func TestEnsureRepository_setsConfigs(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/config-repo"

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "develop", &EnsureOptions{IsPersistent: true})
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// Verify partial clone filter
	result, _ := git.ExecGit(storageDir, []string{"config", "remote.upstream.partialclonefilter"})
	if strings.TrimSpace(result.Stdout) != "blob:none" {
		t.Errorf("partialclonefilter = %q, want blob:none", strings.TrimSpace(result.Stdout))
	}

	// Verify push disabled
	result, _ = git.ExecGit(storageDir, []string{"config", "remote.upstream.pushurl"})
	if strings.TrimSpace(result.Stdout) != "" {
		t.Errorf("pushurl = %q, want empty", strings.TrimSpace(result.Stdout))
	}

	// Verify branch config
	result, _ = git.ExecGit(storageDir, []string{"config", "gitmsg.branch"})
	if strings.TrimSpace(result.Stdout) != "develop" {
		t.Errorf("gitmsg.branch = %q, want develop", strings.TrimSpace(result.Stdout))
	}

	// Verify persistent config
	result, _ = git.ExecGit(storageDir, []string{"config", "gitmsg.persistent"})
	if strings.TrimSpace(result.Stdout) != "1" {
		t.Errorf("gitmsg.persistent = %q, want 1", strings.TrimSpace(result.Stdout))
	}
}

func TestEnsureRepository_notPersistent(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, "https://github.com/test/np", "https://github.com/test/np", "main", &EnsureOptions{IsPersistent: false})
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	result, _ := git.ExecGit(storageDir, []string{"config", "gitmsg.persistent"})
	if strings.TrimSpace(result.Stdout) != "0" {
		t.Errorf("gitmsg.persistent = %q, want 0", strings.TrimSpace(result.Stdout))
	}
}

func TestEnsureRepository_nilOpts(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, "https://github.com/test/nilopt", "https://github.com/test/nilopt", "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// nil opts should default to non-persistent
	result, _ := git.ExecGit(storageDir, []string{"config", "gitmsg.persistent"})
	if strings.TrimSpace(result.Stdout) != "0" {
		t.Errorf("gitmsg.persistent = %q, want 0", strings.TrimSpace(result.Stdout))
	}
}

func TestEnsureRepository_existingDirSkipsInit(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/existing"

	first, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", nil)
	if err != nil {
		t.Fatalf("first EnsureRepository() error = %v", err)
	}

	// Second call should return the same dir without re-initializing
	second, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", nil)
	if err != nil {
		t.Fatalf("second EnsureRepository() error = %v", err)
	}
	if first != second {
		t.Errorf("second call returned %q, want %q", second, first)
	}
}

func TestEnsureRepository_forceReInitializes(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/force"

	// Force on a non-existing dir should create it normally
	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", &EnsureOptions{Force: true})
	if err != nil {
		t.Fatalf("EnsureRepository(Force) error = %v", err)
	}
	if !git.IsRepository(storageDir) {
		t.Error("forced repo is not a valid git repository")
	}

	// Verify Force=true doesn't short-circuit on existing dir
	// (it attempts re-init, which fails on remote add — this is expected behavior)
	_, err = EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", &EnsureOptions{Force: true})
	if err == nil {
		t.Error("expected error when forcing re-init on existing repo (remote already exists)")
	}
}

func TestEnsureRepository_storageDirMatchesGetStorageDir(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/path"

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	expected := GetStorageDir(baseDir, protocol.RepoID(repoURL))
	if storageDir != expected {
		t.Errorf("storageDir = %q, want %q", storageDir, expected)
	}
}

func TestEnsureRepository_gitInitFails(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/initfail"
	storagePath := GetStorageDir(baseDir, protocol.RepoID(repoURL))
	// Create dir normally, then make read-only so git init --bare can't write HEAD
	os.MkdirAll(storagePath, 0755)
	os.Chmod(storagePath, 0444)
	t.Cleanup(func() { os.Chmod(storagePath, 0755) })

	_, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", &EnsureOptions{Force: true})
	if err == nil {
		t.Error("expected error when git init fails on read-only dir")
	}
	if !strings.Contains(err.Error(), "init bare repo") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestEnsureRepository_mkdirFails(t *testing.T) {
	t.Parallel()
	// Place a file where the storage dir would be created, so MkdirAll fails
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/mkdirfail"
	storagePath := GetStorageDir(baseDir, protocol.RepoID(repoURL))
	os.MkdirAll(filepath.Dir(storagePath), 0755)
	os.WriteFile(storagePath, []byte("blocker"), 0644)

	_, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), protocol.Address(repoURL), "main", &EnsureOptions{Force: true})
	if err == nil {
		t.Error("expected error when MkdirAll fails")
	}
	if !strings.Contains(err.Error(), "create storage dir") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- FetchRepository tests ---

func TestFetchRepository_fetchesGitmsgBranches(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	err = FetchRepository(storageDir, "main", nil)
	if err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}

	// Verify gitmsg branch was fetched
	result, err := git.ExecGit(storageDir, []string{"branch", "-a"})
	if err != nil {
		t.Fatalf("git branch error = %v", err)
	}
	if !strings.Contains(result.Stdout, "gitmsg/social/posts") {
		t.Errorf("gitmsg/social/posts branch not found in: %s", result.Stdout)
	}
}

func TestFetchRepository_fetchesDefaultBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	err = FetchRepository(storageDir, "main", nil)
	if err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}

	// Verify main branch was fetched
	result, err := git.ExecGit(storageDir, []string{"branch", "-a"})
	if err != nil {
		t.Fatalf("git branch error = %v", err)
	}
	if !strings.Contains(result.Stdout, "main") {
		t.Errorf("main branch not found in: %s", result.Stdout)
	}
}

func TestFetchRepository_skipsDefaultBranchFetchForGitmsgPrefix(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "gitmsg/social/posts", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// Should not error when branch starts with gitmsg/
	err = FetchRepository(storageDir, "gitmsg/social/posts", nil)
	if err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}
}

func TestFetchRepository_nilOpts(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// nil opts should work without panic
	err = FetchRepository(storageDir, "main", nil)
	if err != nil {
		t.Fatalf("FetchRepository(nil opts) error = %v", err)
	}
}

func TestFetchRepository_withDepth(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	err = FetchRepository(storageDir, "main", &FetchOptions{Depth: 1})
	if err != nil {
		t.Fatalf("FetchRepository(Depth=1) error = %v", err)
	}
}

func TestFetchRepository_withSince(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// Fetch with since option — may fall back to depth=100 if shallow-since fails
	err = FetchRepository(storageDir, "main", &FetchOptions{Since: "2020-01-01"})
	if err != nil {
		t.Fatalf("FetchRepository(Since) error = %v", err)
	}
}

func TestFetchRepository_emptyBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// Empty branch should skip the default branch fetch (branch != "")
	err = FetchRepository(storageDir, "", nil)
	if err != nil {
		t.Fatalf("FetchRepository(empty branch) error = %v", err)
	}
}

func TestFetchRepository_withSinceAndDefaultBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	bare := pushToBare(t, source)
	baseDir := t.TempDir()

	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}

	// Since + non-gitmsg branch covers the --shallow-since append for default branch fetch
	err = FetchRepository(storageDir, "main", &FetchOptions{Since: "2020-01-01"})
	if err != nil {
		t.Fatalf("FetchRepository(Since + main branch) error = %v", err)
	}
}

// TestFetchRepository_windowKeepsTheFirstUTCDay: a window fetch from a date keeps each commit from 00:00:00 UTC of that date, in each zone and at each clock time.
func TestFetchRepository_windowKeepsTheFirstUTCDay(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	source := t.TempDir()
	if err := git.Init(source, "gitmsg/social/posts"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	hashes := map[string]string{}
	for _, stamp := range []string{"2024-02-29T23:59:30Z", "2024-03-01T00:00:30Z", "2024-03-15T12:00:00Z"} {
		cmd := exec.Command("git", "-c", "user.name=Test User", "-c", "user.email=test@test.com", "commit", "--allow-empty", "-m", stamp)
		cmd.Dir = source
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("commit: %v: %s", err, out)
		}
		tip, _ := git.ReadRef(source, "HEAD")
		hashes[stamp] = tip
	}
	bare := pushToBare(t, source)
	for _, zone := range []string{"UTC0", "XYZ+12", "XYZ-14"} {
		t.Setenv("TZ", zone)
		storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), "gitmsg/social/posts", nil)
		if err != nil {
			t.Fatalf("EnsureRepository() error = %v", err)
		}
		if err := FetchRepository(storageDir, "gitmsg/social/posts", &FetchOptions{Since: "2024-03-01"}); err != nil {
			t.Fatalf("TZ=%s: FetchRepository() error = %v", zone, err)
		}
		if !git.CommitExists(storageDir, hashes["2024-03-01T00:00:30Z"]) {
			t.Errorf("TZ=%s: the store has no commit of 00:00:30 UTC of the first day", zone)
		}
		if git.CommitExists(storageDir, hashes["2024-02-29T23:59:30Z"]) {
			t.Errorf("TZ=%s: the store has the commit of the day before the window", zone)
		}
	}
}

// TestFetchRepository_ignoresConfiguredBranch checks that a remote's config never names a branch to fetch.
func TestFetchRepository_ignoresConfiguredBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	source := initSourceRepo(t)
	git.ExecGit(source, []string{"checkout", "-b", "releases"})
	releaseTip, err := git.CreateCommit(source, git.CommitOptions{Message: "release", AllowEmpty: true})
	if err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	git.ExecGit(source, []string{"checkout", "main"})
	hash, err := git.CreateCommit(source, git.CommitOptions{
		Message:    `{"version": "0.1.0", "branch": "releases"}`,
		AllowEmpty: true,
	})
	if err != nil {
		t.Fatalf("CreateCommit(config) error = %v", err)
	}
	full, _ := git.ExecGit(source, []string{"rev-parse", hash})
	git.ExecGit(source, []string{"update-ref", "refs/gitmsg/release/config", strings.TrimSpace(full.Stdout)})

	bare := pushToBare(t, source)
	git.ExecGit(source, []string{"push", "origin", "refs/gitmsg/release/config:refs/gitmsg/release/config"})

	baseDir := t.TempDir()
	storageDir, err := EnsureRepository(baseDir, protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if err := FetchRepository(storageDir, "main", nil); err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}

	refs, err := git.ExecGit(storageDir, []string{"for-each-ref", "--format=%(refname:short)", "refs/heads/"})
	if err != nil {
		t.Fatalf("for-each-ref error = %v", err)
	}
	fetched := strings.Fields(refs.Stdout)
	want := map[string]bool{"main": true, "gitmsg/social/posts": true}
	for _, ref := range fetched {
		if !want[ref] {
			t.Errorf("fetched branch %q, want only the entry's branch and gitmsg/*", ref)
		}
	}
	if len(fetched) != len(want) {
		t.Errorf("fetched %v, want %v", fetched, want)
	}
	if git.CommitExists(storageDir, releaseTip) {
		t.Errorf("the fetch brought %s from the configured branch", releaseTip)
	}
}

// --- EnsureForkRepository tests ---

func TestEnsureForkRepository_createsRepo(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repoURL := "https://github.com/test/fork-repo"

	dir, err := EnsureForkRepository(cacheDir, protocol.RepoID(repoURL))
	if err != nil {
		t.Fatalf("EnsureForkRepository() error = %v", err)
	}
	if dir == "" {
		t.Fatal("dir is empty")
	}

	// Verify it's under forks/
	if !strings.Contains(dir, "forks") {
		t.Errorf("dir = %q, should contain 'forks'", dir)
	}

	// Verify bare repo was initialized
	if !git.IsRepository(dir) {
		t.Error("fork dir is not a git repository")
	}

	// No upstream remote — remotes are added on-demand by fetchFromUpstream
	_, err = git.ExecGit(dir, []string{"remote"})
	if err != nil {
		t.Fatalf("git remote error = %v", err)
	}
}

func TestEnsureForkRepository_existingDirSkipsInit(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repoURL := "https://github.com/test/fork-existing"

	first, err := EnsureForkRepository(cacheDir, protocol.RepoID(repoURL))
	if err != nil {
		t.Fatalf("first EnsureForkRepository() error = %v", err)
	}

	// Write marker to detect re-init
	marker := filepath.Join(first, "marker")
	os.WriteFile(marker, []byte("x"), 0644)

	second, err := EnsureForkRepository(cacheDir, protocol.RepoID(repoURL))
	if err != nil {
		t.Fatalf("second EnsureForkRepository() error = %v", err)
	}
	if first != second {
		t.Errorf("second call returned different dir: %q vs %q", first, second)
	}

	// Marker should still exist (dir was not re-created)
	if _, err := os.Stat(marker); err != nil {
		t.Error("marker file was removed — dir was re-initialized unexpectedly")
	}
}

func TestEnsureForkRepository_usesUrlName(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()

	dir, err := EnsureForkRepository(cacheDir, "https://github.com/org/myrepo")
	if err != nil {
		t.Fatalf("EnsureForkRepository() error = %v", err)
	}

	expected := filepath.Join(cacheDir, "forks", filepath.Base(GetStorageDir(cacheDir, "https://github.com/org/myrepo")))
	if dir != expected || !strings.HasPrefix(filepath.Base(dir), "github.com-org-myrepo-") {
		t.Errorf("dir = %q, want %q", dir, expected)
	}
}

// TestEnsureForkRepository_twoIdentitiesTwoDirectories gives two identities whose slugs are equal in the first 50 characters, or equal by the map of / and : to -, two fork directories.
func TestEnsureForkRepository_twoIdentitiesTwoDirectories(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	long := "https://forge.example/an-organization-with-a-long-name/repository-"
	for _, pair := range [][2]protocol.RepoID{{protocol.RepoID(long + "one"), protocol.RepoID(long + "two")}, {"https://forge.example/a/b-c", "https://forge.example/a-b/c"}} {
		first, err := EnsureForkRepository(cacheDir, pair[0])
		if err != nil {
			t.Fatal(err)
		}
		second, err := EnsureForkRepository(cacheDir, pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if first == second {
			t.Errorf("%s and %s share the fork directory %s", pair[0], pair[1], first)
		}
	}
}

func TestEnsureForkRepository_mkdirFails(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	// Create forks/ dir as read-only so MkdirAll fails for subdirectory
	forksDir := filepath.Join(cacheDir, "forks")
	os.MkdirAll(forksDir, 0755)
	os.Chmod(forksDir, 0444)
	t.Cleanup(func() { os.Chmod(forksDir, 0755) })

	_, err := EnsureForkRepository(cacheDir, "https://github.com/test/fork-mkdir-fail")
	if err == nil {
		t.Error("expected error when MkdirAll fails")
	}
	if !strings.Contains(err.Error(), "create fork dir") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- SetAlternate / RepairForkRepository tests ---

func TestSetAlternate_borrowsDonorObjects(t *testing.T) {
	t.Parallel()
	donor := initSourceRepo(t)
	forkDir, err := EnsureForkRepository(t.TempDir(), "https://github.com/test/borrow")
	if err != nil {
		t.Fatalf("EnsureForkRepository() error = %v", err)
	}

	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("SetAlternate() error = %v", err)
	}

	content, err := os.ReadFile(filepath.Join(forkDir, "objects", "info", "alternates"))
	if err != nil {
		t.Fatalf("read alternates: %v", err)
	}
	want := filepath.Join(donor, ".git", "objects")
	if got := strings.TrimSpace(string(content)); got != want {
		t.Errorf("alternates = %q, want %q", got, want)
	}
	if !filepath.IsAbs(strings.TrimSpace(string(content))) {
		t.Error("alternate must be an absolute path")
	}

	// The donor's tip is readable in the fork repo, and only through the borrow.
	tip, err := git.ExecGit(donor, []string{"rev-parse", "main"})
	if err != nil {
		t.Fatalf("resolve donor tip: %v", err)
	}
	sha := strings.TrimSpace(tip.Stdout)
	if _, err := git.ExecGit(forkDir, []string{"cat-file", "-e", sha}); err != nil {
		t.Errorf("borrowed object not readable in fork repo: %v", err)
	}
	os.Remove(filepath.Join(forkDir, "objects", "info", "alternates"))
	if _, err := git.ExecGit(forkDir, []string{"cat-file", "-e", sha}); err == nil {
		t.Error("fork repo holds a copy of the donor's object; it should only borrow")
	}
}

func TestSetAlternate_idempotent(t *testing.T) {
	t.Parallel()
	donor := initSourceRepo(t)
	forkDir, _ := EnsureForkRepository(t.TempDir(), "https://github.com/test/borrow-twice")

	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("first SetAlternate() error = %v", err)
	}
	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("second SetAlternate() error = %v", err)
	}

	if entries := readAlternates(forkDir); len(entries) != 1 {
		t.Errorf("alternates = %v, want a single donor", entries)
	}
}

func TestSetAlternate_bloblessDonorRemovesAlternate(t *testing.T) {
	t.Parallel()
	donor := initSourceRepo(t)
	forkDir, _ := EnsureForkRepository(t.TempDir(), "https://github.com/test/blobless-donor")

	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("SetAlternate() error = %v", err)
	}
	// The donor becomes blobless: it can no longer lend objects it fetches lazily.
	git.ExecGit(donor, []string{"config", "remote.origin.partialclonefilter", "blob:none"})

	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("SetAlternate(blobless) error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(forkDir, "objects", "info", "alternates")); !os.IsNotExist(err) {
		t.Error("blobless donor must leave no alternate behind")
	}
}

func TestSetAlternate_dropsMissingDonor(t *testing.T) {
	t.Parallel()
	donor := initSourceRepo(t)
	forkDir, _ := EnsureForkRepository(t.TempDir(), "https://github.com/test/stale-donor")
	os.MkdirAll(filepath.Join(forkDir, "objects", "info"), 0700)
	os.WriteFile(filepath.Join(forkDir, "objects", "info", "alternates"), []byte("/nonexistent/objects\n"), 0600)

	if err := SetAlternate(forkDir, donor); err != nil {
		t.Fatalf("SetAlternate() error = %v", err)
	}

	entries := readAlternates(forkDir)
	if len(entries) != 1 || entries[0] != filepath.Join(donor, ".git", "objects") {
		t.Errorf("alternates = %v, want only the live donor", entries)
	}
}

func TestIsPartialClone(t *testing.T) {
	t.Parallel()
	repo := initSourceRepo(t)
	if IsPartialClone(repo) {
		t.Error("full clone reported as partial")
	}
	git.ExecGit(repo, []string{"config", "remote.upstream.partialclonefilter", "blob:none"})
	if !IsPartialClone(repo) {
		t.Error("partialclonefilter not detected")
	}
}

func TestRepairForkRepository_rebuilds(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repoURL := "https://github.com/test/fork-repair"

	dir, err := EnsureForkRepository(cacheDir, protocol.RepoID(repoURL))
	if err != nil {
		t.Fatalf("EnsureForkRepository() error = %v", err)
	}
	marker := filepath.Join(dir, "marker")
	os.WriteFile(marker, []byte("x"), 0644)

	repaired, err := RepairForkRepository(cacheDir, protocol.RepoID(repoURL))
	if err != nil {
		t.Fatalf("RepairForkRepository() error = %v", err)
	}
	if repaired != dir {
		t.Errorf("repaired dir = %q, want %q", repaired, dir)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("repair must delete the old fork repo")
	}
	if !git.IsRepository(repaired) {
		t.Error("repaired fork dir is not a git repository")
	}
}

func TestIsMissingObjectError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"bad object", fmt.Errorf("git diff: fatal: bad object refs/workspace/main"), true},
		{"nonexistent object", fmt.Errorf("git update-ref: fatal: trying to write ref with nonexistent object abc"), true},
		{"broken alternate", fmt.Errorf("error: unable to normalize alternate object path: /gone/objects"), true},
		{"unknown branch", fmt.Errorf("git fetch: fatal: couldn't find remote ref main"), false},
		{"network", fmt.Errorf("git fetch: fatal: could not read from remote repository"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsMissingObjectError(tt.err); got != tt.want {
				t.Errorf("IsMissingObjectError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// --- FetchRepository error path tests ---

func TestFetchRepository_sinceFallbackOnFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git.ExecGit(dir, []string{"init", "--bare"})
	git.ExecGit(dir, []string{"remote", "add", "upstream", "file:///nonexistent-repo"})

	err := FetchRepository(dir, "main", &FetchOptions{Since: "2020-01-01"})
	if err == nil {
		t.Fatal("expected error with non-existent upstream")
	}
}

// --- EnsureRepository config error path tests ---

func TestEnsureRepository_partialCloneFilterFails(t *testing.T) {
	restore := git.SetExecutor(failOnArg("remote.upstream.partialclonefilter"))
	defer restore()

	baseDir := t.TempDir()
	_, err := EnsureRepository(baseDir, "https://github.com/test/pcf-fail", "https://github.com/test/pcf-fail", "main", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "set partial clone filter") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestEnsureRepository_pushUrlFails(t *testing.T) {
	restore := git.SetExecutor(failOnArg("remote.upstream.pushurl"))
	defer restore()

	baseDir := t.TempDir()
	_, err := EnsureRepository(baseDir, "https://github.com/test/push-fail", "https://github.com/test/push-fail", "main", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "disable push") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestEnsureRepository_branchConfigFails(t *testing.T) {
	restore := git.SetExecutor(failOnArg("gitmsg.branch"))
	defer restore()

	baseDir := t.TempDir()
	_, err := EnsureRepository(baseDir, "https://github.com/test/branch-fail", "https://github.com/test/branch-fail", "main", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "set branch config") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestEnsureRepository_persistentConfigFails(t *testing.T) {
	restore := git.SetExecutor(failOnArg("gitmsg.persistent"))
	defer restore()

	baseDir := t.TempDir()
	_, err := EnsureRepository(baseDir, "https://github.com/test/persist-fail", "https://github.com/test/persist-fail", "main", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "set persistent config") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- EnsureForkRepository error path tests ---

func TestEnsureForkRepository_gitInitFails(t *testing.T) {
	restore := git.SetExecutor(failOnArg("--bare"))
	defer restore()

	cacheDir := t.TempDir()
	_, err := EnsureForkRepository(cacheDir, "https://github.com/test/fork-init-fail")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "init fork repo") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestEnsureRepository_noAddressOnCreate: a create with no address is an error and leaves no directory, and the identity is never the remote.
func TestEnsureRepository_noAddressOnCreate(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	repoURL := "https://github.com/test/no-address"
	if _, err := EnsureRepository(baseDir, protocol.RepoID(repoURL), "", "main", nil); err == nil || !strings.Contains(err.Error(), "no address") {
		t.Errorf("EnsureRepository() with no address error = %v, want no address", err)
	}
	if _, err := os.Stat(GetStorageDir(baseDir, protocol.RepoID(repoURL))); err == nil {
		t.Error("EnsureRepository() with no address left a storage directory")
	}
}

// TestEnsureRepository_debugLineHasNoUserInformation: the debug line of a remote that cannot be set prints the address with no user information.
func TestEnsureRepository_debugLineHasNoUserInformation(t *testing.T) {
	var out strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)
	base := t.TempDir()
	const identity = "https://example.invalid/o/r"
	if err := os.MkdirAll(GetStorageDir(base, identity), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRepository(base, identity, "https://user:tok@example.invalid/o/r.git", "", &EnsureOptions{SetRemote: true}); err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if text := out.String(); !strings.Contains(text, "set upstream url") || strings.Contains(text, "tok") {
		t.Errorf("the debug line = %q, want it with no user information", text)
	}
}

// --- FitFilter tests ---

// filterConfig returns the partial clone filter and the promisor mark of the upstream of a store.
func filterConfig(t *testing.T, storageDir string) (filter, promisor string) {
	t.Helper()
	return git.GetGitConfig(storageDir, "remote.upstream.partialclonefilter"), git.GetGitConfig(storageDir, "remote.upstream.promisor")
}

// servedStore makes a store whose upstream is a bare repository that a server on 127.0.0.1 serves.
func servedStore(t *testing.T, smart, allowFilter bool) (storageDir, url string) {
	t.Helper()
	bare := pushToBare(t, initSourceRepo(t))
	if allowFilter {
		git.ExecGit(bare, []string{"config", "uploadpack.allowFilter", "true"})
	}
	url = testutil.ServeBare(t, bare, smart)
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(url), protocol.Address(url), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	return storageDir, url
}

func TestFitFilter_dumbHTTPRemoteHasNoFilter(t *testing.T) {
	t.Parallel()
	storageDir, url := servedStore(t, false, false)
	if err := FitFilter(storageDir, protocol.Address(url)); err != nil {
		t.Fatalf("FitFilter() error = %v", err)
	}
	if filter, _ := filterConfig(t, storageDir); filter != "" {
		t.Errorf("filter of a dumb http remote = %q, want none", filter)
	}
	if err := FetchRepository(storageDir, "main", nil); err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}
}

func TestFitFilter_smartHTTPRemote(t *testing.T) {
	t.Parallel()
	storageDir, url := servedStore(t, true, true)
	if err := FitFilter(storageDir, protocol.Address(url)); err != nil {
		t.Fatalf("FitFilter() error = %v", err)
	}
	if filter, promisor := filterConfig(t, storageDir); filter != "blob:none" || promisor != "true" {
		t.Errorf("filter = %q promisor = %q, want blob:none and true", filter, promisor)
	}
	// A checked remote is not probed again, so a remote that is gone gives no error.
	git.ExecGit(storageDir, []string{"remote", "set-url", "upstream", "http://127.0.0.1:1/gone.git"})
	if err := FitFilter(storageDir, protocol.Address(url)); err != nil {
		t.Errorf("FitFilter() of a checked remote error = %v", err)
	}
}

func TestFitFilter_smartHTTPRemoteThatCannotFilter(t *testing.T) {
	t.Parallel()
	storageDir, url := servedStore(t, true, false)
	if err := FitFilter(storageDir, protocol.Address(url)); err != nil {
		t.Fatalf("FitFilter() error = %v", err)
	}
	if filter, _ := filterConfig(t, storageDir); filter != "" {
		t.Errorf("filter of a server with no filter capability = %q, want none", filter)
	}
}

func TestFitFilter_unreachableRemoteKeepsTheFilter(t *testing.T) {
	t.Parallel()
	url := "http://127.0.0.1:1/gone.git"
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(url), protocol.Address(url), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if err := FitFilter(storageDir, protocol.Address(url)); err == nil {
		t.Error("FitFilter() of an unreachable remote gave no error")
	}
	if filter, promisor := filterConfig(t, storageDir); filter != "blob:none" || promisor != "" {
		t.Errorf("filter = %q promisor = %q, want blob:none and no mark", filter, promisor)
	}
}

func TestFitFilter_remoteHelperHasNoFilter(t *testing.T) {
	t.Parallel()
	url := "s3://bucket/repo"
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(url), protocol.Address(url), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if err := FitFilter(storageDir, protocol.Address(url)); err != nil {
		t.Fatalf("FitFilter() error = %v", err)
	}
	if filter, _ := filterConfig(t, storageDir); filter != "" {
		t.Errorf("filter of a remote helper = %q, want none", filter)
	}
}

func TestFitFilter_smartByFormRunsNoGit(t *testing.T) {
	bare := pushToBare(t, initSourceRepo(t))
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	var calls int
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls++
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	for _, address := range []string{bare, "file://" + bare, "ssh://host/repo.git", "git@host:repo.git", "git://host/repo.git"} {
		if err := FitFilter(storageDir, protocol.Address(address)); err != nil {
			t.Errorf("FitFilter(%q) error = %v", address, err)
		}
	}
	if calls != 0 {
		t.Errorf("FitFilter of a smart address ran %d git processes, want 0", calls)
	}
	if filter, _ := filterConfig(t, storageDir); filter != "blob:none" {
		t.Errorf("filter of a local path = %q, want blob:none", filter)
	}
}

func TestHistoryArgs_unshallowOnlyForAShallowStore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	bare := pushToBare(t, initSourceRepo(t))
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if err := FetchRepository(storageDir, "main", nil); err != nil {
		t.Fatalf("FetchRepository() error = %v", err)
	}
	unshallow := &FetchOptions{Unshallow: true}
	if got := historyArgs(storageDir, unshallow); got != nil {
		t.Errorf("historyArgs() of a complete store = %v, want none", got)
	}
	if err := FetchRepository(storageDir, "main", &FetchOptions{Depth: 1}); err != nil {
		t.Fatalf("FetchRepository() with depth error = %v", err)
	}
	if got := historyArgs(storageDir, unshallow); !slices.Equal(got, []string{"--unshallow"}) {
		t.Errorf("historyArgs() of a shallow store = %v, want [--unshallow]", got)
	}
}

// TestFetchRepository_stateRefErrorIsAnError: a fetch whose branches arrive and whose refs under refs/gitmsg/ fail gives the error.
func TestFetchRepository_stateRefErrorIsAnError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	bare := pushToBare(t, initSourceRepo(t))
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	restore := git.SetExecutor(failOnArg("+refs/gitmsg/*:refs/gitmsg/*"))
	defer restore()
	if err := FetchRepository(storageDir, "main", nil); err == nil || !strings.Contains(err.Error(), "refs/gitmsg") {
		t.Errorf("FetchRepository() error = %v, want the error of the refs under refs/gitmsg/", err)
	}
}

// TestFetchRepository_noStateRefsIsNoError: a remote with no ref under refs/gitmsg/ gives no error.
func TestFetchRepository_noStateRefsIsNoError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	bare := pushToBare(t, initSourceRepo(t))
	if out, err := git.ExecGit(bare, []string{"for-each-ref", "refs/gitmsg/"}); err != nil || out.Stdout != "" {
		t.Fatalf("refs under refs/gitmsg/ of the remote = %q, %v, want none", out.Stdout, err)
	}
	storageDir, err := EnsureRepository(t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), "main", nil)
	if err != nil {
		t.Fatalf("EnsureRepository() error = %v", err)
	}
	if err := FetchRepository(storageDir, "main", nil); err != nil {
		t.Errorf("FetchRepository() error = %v, want none", err)
	}
}
