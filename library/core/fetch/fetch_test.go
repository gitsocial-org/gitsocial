// fetch_test.go - Tests for fetch orchestration and commit processing
package fetch

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var (
	baseRepoDir    string
	sharedCacheDir string
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fetch-test-base-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	if err := git.Init(dir, "main"); err != nil {
		panic(err)
	}
	git.ExecGit(dir, []string{"config", "user.email", "test@test.com"})
	git.ExecGit(dir, []string{"config", "user.name", "Test User"})
	for i := 0; i < 3; i++ {
		if _, err := git.CreateCommit(dir, git.CommitOptions{
			Message:    "commit " + string(rune('A'+i)),
			AllowEmpty: true,
		}); err != nil {
			panic(err)
		}
	}
	baseRepoDir = dir

	cacheDir, err := os.MkdirTemp("", "fetch-test-cache-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(cacheDir)
	if err := cache.Open(cacheDir); err != nil {
		panic(err)
	}
	sharedCacheDir = cacheDir

	os.Exit(m.Run())
}

// pushToBare creates a bare repo, adds it as repoDir's origin and pushes to it.
func pushToBare(t *testing.T, repoDir string, all bool) string {
	t.Helper()
	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})
	git.ExecGit(repoDir, []string{"remote", "add", "origin", bareDir})
	refspec := "main"
	if all {
		refspec = "--all"
	}
	git.ExecGit(repoDir, []string{"push", "origin", refspec})
	return bareDir
}

// setupTestCache initializes a fresh cache database in a temp directory.
func setupTestCache(t *testing.T) {
	t.Helper()
	testutil.OpenTempCache(t, "")
}

// testRepoURL names a repository after the test and drops the rows an earlier run of that test left.
func testRepoURL(t *testing.T) string {
	t.Helper()
	repoURL := "https://example.com/test/" + t.Name()
	if err := cache.ResetRepositoryData(protocol.RepoID(repoURL)); err != nil {
		t.Fatalf("ResetRepositoryData() error = %v", err)
	}
	return repoURL
}

// initTestRepo creates a git repo with N commits, returns dir and commit list (newest first).
func initTestRepo(t *testing.T, commitCount int) (string, []git.Commit) {
	t.Helper()
	var dir string
	if commitCount == 3 {
		dir = testutil.CopyRepo(t, baseRepoDir)
	} else {
		dir = t.TempDir()
		if err := git.Init(dir, "main"); err != nil {
			t.Fatalf("git.Init() error = %v", err)
		}
		git.ExecGit(dir, []string{"config", "user.email", "test@test.com"})
		git.ExecGit(dir, []string{"config", "user.name", "Test User"})
		for i := 0; i < commitCount; i++ {
			if _, err := git.CreateCommit(dir, git.CommitOptions{
				Message:    "commit " + string(rune('A'+i)),
				AllowEmpty: true,
			}); err != nil {
				t.Fatalf("CreateCommit(%d) error = %v", i, err)
			}
		}
	}
	commits, err := git.GetCommits(dir, &git.GetCommitsOptions{All: true})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	return dir, commits
}

// --- DedupeRepos tests (existing) ---

func TestDedupeRepos(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		repos []RepoInfo
		want  int
	}{
		{
			name:  "no duplicates",
			repos: []RepoInfo{{URL: "a", Branch: "main"}, {URL: "b", Branch: "main"}},
			want:  2,
		},
		{
			name:  "duplicate url+branch",
			repos: []RepoInfo{{URL: "a", Branch: "main"}, {URL: "a", Branch: "main"}},
			want:  1,
		},
		{
			name:  "same url different branch",
			repos: []RepoInfo{{URL: "a", Branch: "main"}, {URL: "a", Branch: "develop"}},
			want:  2,
		},
		{
			name:  "empty input",
			repos: nil,
			want:  0,
		},
		{
			name: "multiple duplicates",
			repos: []RepoInfo{
				{URL: "a", Branch: "main"},
				{URL: "b", Branch: "main"},
				{URL: "a", Branch: "main"},
				{URL: "b", Branch: "main"},
				{URL: "c", Branch: "main"},
			},
			want: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := DedupeRepos(tt.repos)
			if len(got) != tt.want {
				t.Errorf("DedupeRepos() returned %d items, want %d", len(got), tt.want)
			}
		})
	}
}

func TestDedupeRepos_preservesOrder(t *testing.T) {
	t.Parallel()
	repos := []RepoInfo{
		{URL: "c", Branch: "main"},
		{URL: "a", Branch: "main"},
		{URL: "b", Branch: "main"},
		{URL: "a", Branch: "main"},
	}

	got := DedupeRepos(repos)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0].URL != "c" || got[1].URL != "a" || got[2].URL != "b" {
		t.Errorf("Order not preserved: %v", got)
	}
}

// --- processCommits tests ---

func TestProcessCommits_insertsNewCommits(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()
	commits := []git.Commit{
		{Hash: "aaa111", Message: "first", Author: "Alice", Email: "alice@test.com", Timestamp: now},
		{Hash: "bbb222", Message: "second", Author: "Bob", Email: "bob@test.com", Timestamp: now},
	}

	count, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, nil)
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}

	// Verify commits are in cache
	dbCount, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow("SELECT COUNT(*) FROM core_commits WHERE repo_url = ?", repoURL).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("QueryLocked() error = %v", err)
	}
	if dbCount != 2 {
		t.Errorf("db count = %d, want 2", dbCount)
	}
}

func TestProcessCommits_filtersAlreadyFetched(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()

	// Pre-insert commits
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: "aaa111", RepoURL: protocol.RepoID(repoURL), Branch: branch, AuthorName: "Alice", AuthorEmail: "alice@test.com", Message: "first", Timestamp: now},
		{Hash: "bbb222", RepoURL: protocol.RepoID(repoURL), Branch: branch, AuthorName: "Bob", AuthorEmail: "bob@test.com", Message: "second", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}

	gitCommits := []git.Commit{
		{Hash: "aaa111", Message: "first", Author: "Alice", Email: "alice@test.com", Timestamp: now},
		{Hash: "bbb222", Message: "second", Author: "Bob", Email: "bob@test.com", Timestamp: now},
	}

	count, err := ProcessCommits("", gitCommits, protocol.RepoID(repoURL), branch, nil)
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0 (all already fetched)", count)
	}
}

func TestProcessCommits_callsProcessors(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()
	commits := []git.Commit{
		{Hash: "aaa111", Message: "first", Author: "Alice", Email: "alice@test.com", Timestamp: now},
		{Hash: "bbb222", Message: "second", Author: "Bob", Email: "bob@test.com", Timestamp: now},
	}

	var mu sync.Mutex
	var calls []string
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) {
		mu.Lock()
		calls = append(calls, commit.Hash)
		mu.Unlock()
	}

	count, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, []CommitProcessor{proc})
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
	if len(calls) != 2 {
		t.Errorf("processor called %d times, want 2", len(calls))
	}
}

func TestProcessCommits_parsesGitMsgHeaders(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()

	gitmsgMessage := testutil.Must(protocol.FormatMessage("Hello world", protocol.Header{
		Ext:    "social",
		V:      "1",
		Fields: map[string]string{"type": "post"},
	}, nil))

	commits := []git.Commit{
		{Hash: "aaa111", Message: gitmsgMessage, Author: "Alice", Email: "alice@test.com", Timestamp: now},
	}

	var receivedMsg *protocol.Message
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) {
		receivedMsg = msg
	}

	_, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, []CommitProcessor{proc})
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if receivedMsg == nil {
		t.Fatal("processor received nil msg for GitMsg commit")
	}
	if receivedMsg.Header.Ext != "social" {
		t.Errorf("header ext = %q, want social", receivedMsg.Header.Ext)
	}
	if receivedMsg.Header.Fields["type"] != "post" {
		t.Errorf("header type = %q, want post", receivedMsg.Header.Fields["type"])
	}
}

func TestProcessCommits_nilMsgForPlainCommits(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()

	commits := []git.Commit{
		{Hash: "aaa111", Message: "just a regular commit", Author: "Alice", Email: "alice@test.com", Timestamp: now},
	}

	var receivedMsg *protocol.Message
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) {
		receivedMsg = msg
	}

	_, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, []CommitProcessor{proc})
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if receivedMsg != nil {
		t.Errorf("processor received non-nil msg for plain commit: %+v", receivedMsg)
	}
}

func TestProcessCommits_emptySlice(t *testing.T) {
	t.Parallel()

	count, err := ProcessCommits("", nil, "https://example.com/test/pc-empty", "main", nil)
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0", count)
	}
}

func TestProcessCommits_multipleProcessors(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()
	commits := []git.Commit{
		{Hash: "aaa111", Message: "commit", Author: "Alice", Email: "alice@test.com", Timestamp: now},
	}

	var calls1, calls2 int
	proc1 := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) { calls1++ }
	proc2 := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) { calls2++ }

	_, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, []CommitProcessor{proc1, proc2})
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if calls1 != 1 || calls2 != 1 {
		t.Errorf("proc1 calls = %d, proc2 calls = %d, want 1 each", calls1, calls2)
	}
}

func TestProcessCommits_passesCorrectArgs(t *testing.T) {
	t.Parallel()
	repoURL := testRepoURL(t)
	branch := "main"
	now := time.Now()
	commits := []git.Commit{
		{Hash: "aaa111", Message: "test", Author: "Alice", Email: "alice@test.com", Timestamp: now},
	}

	var gotRepoURL, gotBranch, gotHash string
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) {
		gotRepoURL = string(rURL)
		gotBranch = b
		gotHash = commit.Hash
	}

	_, err := ProcessCommits("", commits, protocol.RepoID(repoURL), branch, []CommitProcessor{proc})
	if err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	if gotRepoURL != repoURL {
		t.Errorf("repoURL = %q, want %q", gotRepoURL, repoURL)
	}
	if gotBranch != branch {
		t.Errorf("branch = %q, want %q", gotBranch, branch)
	}
	if gotHash != "aaa111" {
		t.Errorf("hash = %q, want aaa111", gotHash)
	}
}

// --- runHooks tests ---

func TestRunHooks(t *testing.T) {
	t.Parallel()
	var calls []string
	hook1 := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string) {
		calls = append(calls, string("hook1:"+repoURL))
	}
	hook2 := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string) {
		calls = append(calls, string("hook2:"+repoURL))
	}

	runHooks(gitmsg.Workspace{RepoURL: "https://workspace.com"}, []PostFetchHook{hook1, hook2}, "/storage", "https://example.com/repo", "main")

	if len(calls) != 2 {
		t.Fatalf("len(calls) = %d, want 2", len(calls))
	}
	if calls[0] != "hook1:https://example.com/repo" {
		t.Errorf("calls[0] = %q", calls[0])
	}
	if calls[1] != "hook2:https://example.com/repo" {
		t.Errorf("calls[1] = %q", calls[1])
	}
}

func TestRunHooks_passesAllArgs(t *testing.T) {
	t.Parallel()
	var gotStorage, gotRepo, gotBranch, gotWorkspace string
	hook := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string) {
		gotStorage = storageDir
		gotRepo = string(repoURL)
		gotBranch = branch
		gotWorkspace = string(ws.RepoURL)
	}

	runHooks(gitmsg.Workspace{RepoURL: "https://ws.com"}, []PostFetchHook{hook}, "/store", "https://repo.com", "dev")

	if gotStorage != "/store" {
		t.Errorf("storageDir = %q", gotStorage)
	}
	if gotRepo != "https://repo.com" {
		t.Errorf("repoURL = %q", gotRepo)
	}
	if gotBranch != "dev" {
		t.Errorf("branch = %q", gotBranch)
	}
	if gotWorkspace != "https://ws.com" {
		t.Errorf("workspaceURL = %q", gotWorkspace)
	}
}

func TestRunHooks_empty(t *testing.T) {
	t.Parallel()
	// nil hooks should not panic
	runHooks(gitmsg.Workspace{}, nil, "/storage", "https://example.com/repo", "main")
	// empty slice should not panic
	runHooks(gitmsg.Workspace{}, []PostFetchHook{}, "/storage", "https://example.com/repo", "main")
}

// --- DB-corrupting error path tests (sequential, each with fresh cache) ---

func TestCacheErrorPaths(t *testing.T) {
	t.Run("ProcessCommits_filterError", func(t *testing.T) {
		setupTestCache(t)
		// Rename core_commits to make FilterUnfetchedCommits fail
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec("ALTER TABLE core_commits RENAME TO core_commits_disabled")
			return err
		})
		commits := []git.Commit{
			{Hash: "aaa111", Message: "test", Author: "Alice", Email: "alice@test.com", Timestamp: time.Now()},
		}
		_, err := ProcessCommits("", commits, "https://example.com/repo", "main", nil)
		if err == nil {
			t.Error("expected error after renaming core_commits")
		}
	})
	t.Run("ProcessCommits_insertError", func(t *testing.T) {
		setupTestCache(t)
		// Block INSERT on core_commits to make InsertCommits fail
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		commits := []git.Commit{
			{Hash: "aaa111", Message: "test", Author: "Alice", Email: "alice@test.com", Timestamp: time.Now()},
		}
		_, err := ProcessCommits("", commits, "https://example.com/repo", "main", nil)
		if err == nil {
			t.Error("expected error with insert trigger")
		}
	})
	t.Run("FetchAllBranches_fullProcessError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		dir, _ := initTestRepo(t, 2)
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		_, err := fetchAllBranches(dir, "https://example.com/proc-err", "main", nil, true, nil)
		if err == nil {
			t.Error("expected error from processCommits")
		}
	})
	t.Run("FetchAllBranches_incrementalProcessError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		dir, _ := initTestRepo(t, 2)
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		sinceTime := time.Now().AddDate(0, 0, -1)
		_, err := fetchAllBranches(dir, "https://example.com/incr-err", "main", &sinceTime, true, nil)
		if err == nil {
			t.Error("expected error from processCommits")
		}
	})
	t.Run("Fetch30DayWindow_processError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		dir, _ := initTestRepo(t, 2)
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		_, err := fetch30DayWindow(gitmsg.Workspace{Now: time.Now()}, dir, "https://example.com/win-err", "main", since, "", nil)
		if err == nil {
			t.Error("expected error from processCommits")
		}
	})
	t.Run("FetchRepository_getMetaError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		// Rename core_commits to make GetRepositoryFetchMeta fail
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec("ALTER TABLE core_commits RENAME TO core_commits_disabled")
			return err
		})
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		cacheDir := t.TempDir()
		_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", false, "", "", nil, nil)
		if err == nil {
			t.Error("expected error from GetRepositoryFetchMeta")
		}
	})
	t.Run("FetchRepository_errorPropagation", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 2)
		bareDir := pushToBare(t, repoDir, false)
		// Block INSERT on core_commits: processCommits fails → error propagates through fetchRepository
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		// isFollowed=true, no prior commits → full history → processCommits → InsertCommits fails
		_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
		if err == nil {
			t.Error("expected error propagated from processCommits")
		}
	})
	t.Run("FetchRepository_processError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		// Block INSERT on core_commits so commit processing fails.
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_commit_insert BEFORE INSERT ON core_commits BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "main", nil, nil)
		if res.Success {
			t.Error("expected failure")
		}
		if res.Error.Code != "FETCH_ERROR" {
			t.Errorf("code = %q, want FETCH_ERROR", res.Error.Code)
		}
	})
	t.Run("FetchRepository_cacheLogErrors", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		// Block INSERT/UPDATE on core_repositories to make InsertRepository and UpdateLastFetch fail (logged only)
		cache.ExecLocked(func(db *sql.DB) error {
			db.Exec(`CREATE TRIGGER block_repo_insert BEFORE INSERT ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			_, err := db.Exec(`CREATE TRIGGER block_repo_update BEFORE UPDATE ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "main", nil, nil)
		if !res.Success {
			t.Errorf("FetchRepository() should succeed despite cache log errors: %v", res.Error)
		}
	})
	t.Run("FetchRepository_internal_cacheLogErrors", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		// Block INSERT/UPDATE on core_repositories
		cache.ExecLocked(func(db *sql.DB) error {
			db.Exec(`CREATE TRIGGER block_repo_insert BEFORE INSERT ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			_, err := db.Exec(`CREATE TRIGGER block_repo_update BEFORE UPDATE ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		// isFollowed=true → full history path (uses nil fetch options, avoids --shallow-since issues)
		_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
		if err != nil {
			t.Errorf("fetchRepository should succeed despite cache log errors: %v", err)
		}
	})
	t.Run("FetchAll_workspaceCacheErrors", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 2)
		pushToBare(t, repoDir, false)
		// Block INSERT on core_repositories to trigger InsertRepository error logging
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_repo_insert BEFORE INSERT ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		_, res := FetchAll(gitmsg.ReadWorkspace(repoDir), t.TempDir(), &Options{}, nil, nil, nil)
		if !res.Success {
			t.Errorf("FetchAll() should succeed: %v", res.Error)
		}
		if res.Data.Repositories != 1 {
			t.Errorf("repositories = %d, want 1 (workspace counted despite cache errors)", res.Data.Repositories)
		}
	})
	t.Run("FetchAll_workspaceUpdateLastFetchError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 2)
		pushToBare(t, repoDir, false)
		// Only block UPDATE: InsertRepository succeeds (row exists), UpdateLastFetch fails
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_repo_update BEFORE UPDATE ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		_, res := FetchAll(gitmsg.ReadWorkspace(repoDir), t.TempDir(), &Options{}, nil, nil, nil)
		if !res.Success {
			t.Errorf("FetchAll() should succeed: %v", res.Error)
		}
	})
	t.Run("FetchRepository_updateLastFetchError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		// Only block UPDATE: InsertRepository succeeds, UpdateLastFetch fails
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_repo_update BEFORE UPDATE ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "main", nil, nil)
		if !res.Success {
			t.Errorf("FetchRepository() should succeed: %v", res.Error)
		}
	})
	t.Run("FetchRepository_internal_updateLastFetchError", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping integration test")
		}
		setupTestCache(t)
		repoDir, _ := initTestRepo(t, 1)
		bareDir := pushToBare(t, repoDir, false)
		// Only block UPDATE
		cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`CREATE TRIGGER block_repo_update BEFORE UPDATE ON core_repositories BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
			return err
		})
		cacheDir := t.TempDir()
		// isFollowed=true → full history path (nil fetch options, no --shallow-since issues)
		_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
		if err != nil {
			t.Errorf("fetchRepository should succeed: %v", err)
		}
	})

	// Restore shared cache for parallel tests
	cache.Reset()
	if err := cache.Open(sharedCacheDir); err != nil {
		t.Fatalf("restore shared cache: %v", err)
	}
}

// --- fetchFullHistory tests (real git repo) ---

func TestFetchFullHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, commits := initTestRepo(t, 3)
	repoURL := testRepoURL(t)

	count, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", nil, true, nil)
	if err != nil {
		t.Fatalf("fetchAllBranches() error = %v", err)
	}
	if count != len(commits) {
		t.Errorf("count = %d, want %d", count, len(commits))
	}

	// Verify commits in cache
	dbCount, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow("SELECT COUNT(*) FROM core_commits WHERE repo_url = ?", repoURL).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("QueryLocked() error = %v", err)
	}
	if dbCount != len(commits) {
		t.Errorf("db count = %d, want %d", dbCount, len(commits))
	}
}

func TestFetchFullHistory_withProcessor(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, commits := initTestRepo(t, 2)
	repoURL := testRepoURL(t)

	var processed int
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) { processed++ }

	count, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", nil, true, []CommitProcessor{proc})
	if err != nil {
		t.Fatalf("fetchAllBranches() error = %v", err)
	}
	if count != len(commits) {
		t.Errorf("count = %d, want %d", count, len(commits))
	}
	if processed != len(commits) {
		t.Errorf("processed = %d, want %d", processed, len(commits))
	}
}

func TestFetchFullHistory_idempotent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, _ := initTestRepo(t, 3)
	repoURL := testRepoURL(t)

	count1, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", nil, true, nil)
	if err != nil {
		t.Fatalf("first fetchAllBranches() error = %v", err)
	}

	count2, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", nil, true, nil)
	if err != nil {
		t.Fatalf("second fetchAllBranches() error = %v", err)
	}
	if count2 != 0 {
		t.Errorf("second fetch count = %d, want 0 (all already cached)", count2)
	}
	if count1 == 0 {
		t.Error("first fetch should have returned > 0")
	}
}

// --- fetchIncremental tests ---

func TestFetchIncremental(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, commits := initTestRepo(t, 3)
	repoURL := testRepoURL(t)

	// Use yesterday to ensure all today's commits are included (git --since uses date granularity)
	sinceTime := time.Now().AddDate(0, 0, -1)
	count, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", &sinceTime, true, nil)
	if err != nil {
		t.Fatalf("fetchAllBranches() error = %v", err)
	}
	if count != len(commits) {
		t.Errorf("count = %d, want %d", count, len(commits))
	}
}

func TestFetchIncremental_onlyNewCommits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, _ := initTestRepo(t, 2)
	repoURL := "https://example.com/incr-new"

	// Fetch all first (use yesterday to avoid date boundary issues)
	sinceTime := time.Now().AddDate(0, 0, -1)
	_, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", &sinceTime, true, nil)
	if err != nil {
		t.Fatalf("first fetchAllBranches() error = %v", err)
	}

	// Add a new commit
	if _, err := git.CreateCommit(dir, git.CommitOptions{Message: "new commit", AllowEmpty: true}); err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}

	// Fetch again — only the new commit should be counted
	count, err := fetchAllBranches(dir, protocol.RepoID(repoURL), "main", &sinceTime, true, nil)
	if err != nil {
		t.Fatalf("second fetchAllBranches() error = %v", err)
	}
	if count != 1 {
		t.Errorf("count = %d, want 1 (only the new commit)", count)
	}
}

// --- fetch30DayWindow tests ---

func TestFetch30DayWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, commits := initTestRepo(t, 3)
	repoURL := testRepoURL(t)

	since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	count, err := fetch30DayWindow(gitmsg.Workspace{Now: time.Now()}, dir, protocol.RepoID(repoURL), "main", since, "", nil)
	if err != nil {
		t.Fatalf("fetch30DayWindow() error = %v", err)
	}
	if count != len(commits) {
		t.Errorf("count = %d, want %d", count, len(commits))
	}
}

func TestFetch30DayWindow_withBefore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, _ := initTestRepo(t, 3)
	repoURL := "https://example.com/window-before"

	// Use a "before" date in the past so no commits match
	since := "2020-01-01"
	before := "2020-01-02"
	count, err := fetch30DayWindow(gitmsg.Workspace{Now: time.Now()}, dir, protocol.RepoID(repoURL), "main", since, before, nil)
	if err != nil {
		t.Fatalf("fetch30DayWindow() error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0 (before date is in the past)", count)
	}
}

func TestFetch30DayWindow_futureRange(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, _ := initTestRepo(t, 2)
	repoURL := "https://example.com/window-future"

	since := "2099-01-01"
	count, err := fetch30DayWindow(gitmsg.Workspace{Now: time.Now()}, dir, protocol.RepoID(repoURL), "main", since, "", nil)
	if err != nil {
		t.Fatalf("fetch30DayWindow() error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0 (since is in the future)", count)
	}
}

// --- FetchAll edge cases ---

func TestFetchAll_nilOpts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git.Init(dir, "main")

	// Should not panic with nil opts
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), nil, nil, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
}

func TestFetchAll_emptyRepos(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git.Init(dir, "main")

	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), &Options{}, []RepoInfo{}, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
	if res.Data.Items != 0 {
		t.Errorf("items = %d, want 0", res.Data.Items)
	}
}

func TestFetchAll_progressCallback(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir := t.TempDir()
	git.Init(dir, "main")

	var mu sync.Mutex
	var progressCalls []int
	opts := &Options{
		OnProgress: func(repoURL protocol.RepoID, processed, total int) {
			mu.Lock()
			progressCalls = append(progressCalls, processed)
			mu.Unlock()
		},
	}

	// Create a bare repo to fetch from
	repoDir, _ := initTestRepo(t, 2)
	bareDir := pushToBare(t, repoDir, false)

	repos := []RepoInfo{{URL: protocol.RepoID(bareDir), Address: protocol.Address(bareDir), Branch: "main"}}
	cacheDir := t.TempDir()
	FetchAll(gitmsg.ReadWorkspace(dir), cacheDir, opts, repos, nil, nil)

	mu.Lock()
	defer mu.Unlock()
	if len(progressCalls) == 0 {
		t.Error("OnProgress was never called")
	}
}

func TestFetchAll_reconcileVersions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git.Init(dir, "main")

	// FetchAll with empty repos should still run ReconcileVersions without error
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), &Options{}, nil, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
}

// --- FetchRepositoryRange tests ---

func TestFetchRepositoryRange_defaultBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()

	// Create a repo with a gitmsg branch (required by storage.FetchRepository)
	repoDir, _ := initTestRepo(t, 2)
	git.ExecGit(repoDir, []string{"checkout", "-b", "gitmsg/social/posts"})
	git.CreateCommit(repoDir, git.CommitOptions{Message: "gitmsg post", AllowEmpty: true})
	git.ExecGit(repoDir, []string{"checkout", "main"})

	bareDir := pushToBare(t, repoDir, true)

	cacheDir := t.TempDir()
	since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	// Empty branch should default to "main"
	res := FetchRepositoryRange(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "", since, "", nil, nil)
	if !res.Success {
		t.Errorf("FetchRepositoryRange() failed: %v", res.Error)
	}
	if res.Data.Repositories != 1 {
		t.Errorf("repositories = %d, want 1", res.Data.Repositories)
	}
}

// --- FetchRepository tests ---

func TestFetchRepository_defaultBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()

	repoDir, _ := initTestRepo(t, 2)
	bareDir := pushToBare(t, repoDir, false)

	cacheDir := t.TempDir()
	res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "", nil, nil)
	if !res.Success {
		t.Errorf("FetchRepository() failed: %v", res.Error)
	}
	if res.Data.Repositories != 1 {
		t.Errorf("repositories = %d, want 1", res.Data.Repositories)
	}
	if res.Data.Items < 2 {
		t.Errorf("items = %d, want >= 2", res.Data.Items)
	}
}

func TestFetchRepository_runsHooks(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()

	repoDir, _ := initTestRepo(t, 1)
	bareDir := pushToBare(t, repoDir, false)

	hookCalled := false
	hook := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string) {
		hookCalled = true
	}

	cacheDir := t.TempDir()
	res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "main", nil, []PostFetchHook{hook})
	if !res.Success {
		t.Errorf("FetchRepository() failed: %v", res.Error)
	}
	if !hookCalled {
		t.Error("post-fetch hook was not called")
	}
}

func TestFetchRepository_runsProcessors(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()

	repoDir, _ := initTestRepo(t, 2)
	bareDir := pushToBare(t, repoDir, false)

	var processed int
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) { processed++ }

	cacheDir := t.TempDir()
	res := FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(bareDir), "main", []CommitProcessor{proc}, nil)
	if !res.Success {
		t.Errorf("FetchRepository() failed: %v", res.Error)
	}
	if processed < 2 {
		t.Errorf("processed = %d, want >= 2", processed)
	}
}

func TestFetchRepository_storageError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	res := FetchRepository(gitmsg.Workspace{}, "/dev/null/impossible", "https://invalid.example.com/repo", "main", nil, nil)
	if res.Success {
		t.Error("expected failure for invalid cache dir")
	}
	if res.Error.Code != "FETCH_ERROR" {
		t.Errorf("code = %q, want FETCH_ERROR", res.Error.Code)
	}
}

func TestFetchRepository_fetchError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	// Valid cache dir but unreachable remote: EnsureRepository succeeds (just inits bare + configures upstream),
	// storage.FetchRepository fails (git fetch upstream → remote not found)
	res := FetchRepository(gitmsg.Workspace{}, t.TempDir(), "/nonexistent/repo.git", "main", nil, nil)
	if res.Success {
		t.Error("expected failure for nonexistent remote")
	}
	if res.Error.Code != "FETCH_ERROR" {
		t.Errorf("code = %q, want FETCH_ERROR", res.Error.Code)
	}
}

// --- fetchRepository internal tests (followed paths) ---

func TestFetchRepository_followedNoCommits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 3)
	bareDir := pushToBare(t, repoDir, false)

	cacheDir := t.TempDir()
	// isFollowed=true, no commits in cache → takes full history path
	count, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
	if err != nil {
		t.Fatalf("fetchRepository() error = %v", err)
	}
	if count < 3 {
		t.Errorf("count = %d, want >= 3", count)
	}
}

func TestFetchRepository_followedIncremental(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 2)
	// Add gitmsg branch so storage.FetchRepository succeeds with --shallow-since/--depth
	git.ExecGit(repoDir, []string{"checkout", "-b", "gitmsg/ext/data"})
	git.CreateCommit(repoDir, git.CommitOptions{Message: "gitmsg data", AllowEmpty: true})
	git.ExecGit(repoDir, []string{"checkout", "main"})

	bareDir := pushToBare(t, repoDir, true)

	cacheDir := t.TempDir()
	// First fetch: full history (populates cache, meta.HasCommits becomes true)
	_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
	if err != nil {
		t.Fatalf("first fetch error = %v", err)
	}

	// The new commit lands later today than the newest cached one, the case a bare --since date drops.
	added, err := git.CreateCommit(repoDir, git.CommitOptions{Message: "incremental", AllowEmpty: true})
	if err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	git.ExecGit(repoDir, []string{"push", "origin", "main"})

	// Second fetch: exercises incremental path (meta.HasCommits is true).
	_, _, err = fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
	if err != nil {
		t.Fatalf("second fetch error = %v", err)
	}
	cached, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow("SELECT COUNT(*) FROM core_commits WHERE repo_url = ? AND hash = ?", bareDir, added).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("QueryLocked() error = %v", err)
	}
	if cached != 1 {
		t.Errorf("commit %s cached = %d, want 1 (the incremental fetch has to ingest it)", added, cached)
	}
}

func TestFetchRepository_ensureError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	_, _, err := fetchRepository(gitmsg.Workspace{}, "/dev/null/impossible", "https://invalid.example.com/repo", "https://invalid.example.com/repo", false, "main", false, "", "", nil, nil)
	if err == nil {
		t.Error("expected error for invalid cache dir")
	}
}

func TestFetchRepository_followedFullFetchError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	cacheDir := t.TempDir()
	// EnsureRepository succeeds (creates bare repo), but storage.FetchRepository fails (bad upstream)
	_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, "/nonexistent/repo.git", "/nonexistent/repo.git", false, "main", true, "", "", nil, nil)
	if err == nil {
		t.Error("expected error for nonexistent remote")
	}
}

func TestFetchRepository_notFollowedFetchError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	cacheDir := t.TempDir()
	since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, "/nonexistent/repo.git", "/nonexistent/repo.git", false, "main", false, since, "", nil, nil)
	if err == nil {
		t.Error("expected error for nonexistent remote")
	}
}

func TestFetchRepository_withHooksAndProcessors(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 2)
	// Add gitmsg branch so storage.FetchRepository succeeds with --shallow-since/--depth
	git.ExecGit(repoDir, []string{"checkout", "-b", "gitmsg/ext/data"})
	git.CreateCommit(repoDir, git.CommitOptions{Message: "gitmsg data", AllowEmpty: true})
	git.ExecGit(repoDir, []string{"checkout", "main"})

	bareDir := pushToBare(t, repoDir, true)

	hookCalled := false
	hook := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string) {
		hookCalled = true
	}
	var processed int
	proc := func(commit git.Commit, msg *protocol.Message, rURL protocol.RepoID, b string) { processed++ }

	cacheDir := t.TempDir()
	since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	_, _, err := fetchRepository(gitmsg.Workspace{RepoURL: "https://workspace.com"}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", false, since, "", []CommitProcessor{proc}, []PostFetchHook{hook})
	if err != nil {
		t.Fatalf("fetchRepository() error = %v", err)
	}
	if !hookCalled {
		t.Error("hook not called")
	}
	if processed < 2 {
		t.Errorf("processed = %d, want >= 2", processed)
	}
}

// --- Additional FetchAll tests ---

func TestFetchAll_workspaceSync(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 2)
	pushToBare(t, repoDir, false)

	// Workspace with valid origin exercises the origin sync block
	_, res := FetchAll(gitmsg.ReadWorkspace(repoDir), t.TempDir(), &Options{}, nil, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
	if res.Data.Repositories < 1 {
		t.Errorf("repositories = %d, want >= 1 (workspace sync)", res.Data.Repositories)
	}
}

func TestSyncWorkspaceOrigin_gitmsgBranches(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 1)
	for _, branch := range []string{"gitmsg/social/posts", "gitmsg/review/prs"} {
		git.ExecGit(repoDir, []string{"checkout", "-b", branch, "main"})
		if _, err := git.CreateCommit(repoDir, git.CommitOptions{Message: branch, AllowEmpty: true}); err != nil {
			t.Fatalf("CreateCommit(%s) error = %v", branch, err)
		}
	}
	git.ExecGit(repoDir, []string{"checkout", "main"})
	bareDir := pushToBare(t, repoDir, true)

	ws := t.TempDir()
	if err := git.Init(ws, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	git.ExecGit(ws, []string{"config", "user.email", "test@test.com"})
	git.ExecGit(ws, []string{"config", "user.name", "Test User"})
	git.ExecGit(ws, []string{"remote", "add", "origin", bareDir})

	// Absent locally: the fetch creates both branches at origin's tip.
	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)
	for _, branch := range []string{"gitmsg/social/posts", "gitmsg/review/prs"} {
		local, _ := git.ReadRef(ws, branch)
		remote, _ := git.ReadRef(repoDir, branch)
		if local == "" || local != remote {
			t.Errorf("%s created at %q, want origin's tip %q", branch, local, remote)
		}
	}

	// Diverged: a local-only commit on one branch must survive the next fetch.
	base, _ := git.ReadRef(ws, "gitmsg/review/prs")
	diverged, err := git.CreateCommitTree(ws, "local only\n", base)
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	if err := git.WriteRef(ws, "refs/heads/gitmsg/review/prs", diverged); err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}
	diverged, _ = git.ReadRef(ws, "gitmsg/review/prs")
	for _, branch := range []string{"gitmsg/social/posts", "gitmsg/review/prs"} {
		git.ExecGit(repoDir, []string{"checkout", branch})
		if _, err := git.CreateCommit(repoDir, git.CommitOptions{Message: "more " + branch, AllowEmpty: true}); err != nil {
			t.Fatalf("CreateCommit(%s) error = %v", branch, err)
		}
	}
	git.ExecGit(repoDir, []string{"checkout", "main"})
	git.ExecGit(repoDir, []string{"push", "origin", "--all"})

	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)

	// Ancestor locally: the fetch fast-forwards to origin's new tip.
	local, _ := git.ReadRef(ws, "gitmsg/social/posts")
	remote, _ := git.ReadRef(repoDir, "gitmsg/social/posts")
	if local != remote {
		t.Errorf("gitmsg/social/posts = %q, want fast-forward to %q", local, remote)
	}
	if local, _ := git.ReadRef(ws, "gitmsg/review/prs"); local != diverged {
		t.Errorf("gitmsg/review/prs = %q, want the diverged local commit %q", local, diverged)
	}
}

// stateRefOrigin returns a workspace whose origin is a bare repository, and that repository.
func stateRefOrigin(t *testing.T) (ws, bare string) {
	t.Helper()
	ws, _ = initTestRepo(t, 1)
	bare = t.TempDir()
	git.ExecGit(bare, []string{"init", "--bare"})
	git.ExecGit(bare, []string{"config", "user.email", "test@test.com"})
	git.ExecGit(bare, []string{"config", "user.name", "Test User"})
	git.ExecGit(ws, []string{"remote", "add", "origin", bare})
	return ws, bare
}

// writeStateCommit points ref in dir at a new state commit on top of parent and returns its full hash.
func writeStateCommit(t *testing.T, dir, ref, message, parent string) string {
	t.Helper()
	hash, err := git.CreateCommitTree(dir, message, parent)
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	if err := git.WriteRef(dir, ref, hash); err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}
	return hash
}

// fullRef returns the full hash of ref in dir, or "" when it is absent.
func fullRef(dir, ref string) string {
	out, err := git.ExecGit(dir, []string{"rev-parse", "--verify", "--quiet", ref})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out.Stdout)
}

func TestSyncWorkspaceOrigin_keepsLocalAheadStateRef(t *testing.T) {
	t.Parallel()
	ws, bare := stateRefOrigin(t)
	const ref = "refs/gitmsg/social/config"
	base := writeStateCommit(t, bare, ref, `{"version":"0.1.0"}`, "")
	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)
	if got := fullRef(ws, ref); got != base {
		t.Fatalf("%s after the first fetch = %q, want %q", ref, got, base)
	}

	ahead := writeStateCommit(t, ws, ref, `{"version":"0.1.0","branch":"gitmsg/social"}`, base)
	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)

	if got := fullRef(ws, ref); got != ahead {
		t.Errorf("%s = %q, want the unpushed local tip %q", ref, got, ahead)
	}
}

func TestSyncWorkspaceOrigin_divergedStateRefTakesRemote(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	ws, bare := stateRefOrigin(t)
	const ref = "refs/gitmsg/social/lists/reading/_meta"
	base := writeStateCommit(t, bare, ref, `{"version":"0.1.0"}`, "")
	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)
	remote := writeStateCommit(t, bare, ref, `{"version":"0.1.0","remote":true}`, base)
	local := writeStateCommit(t, ws, ref, `{"version":"0.1.0","local":true}`, base)

	SyncWorkspaceOrigin(gitmsg.ReadWorkspace(ws), nil, nil)

	if got := fullRef(ws, ref); got != remote {
		t.Errorf("%s = %q, want the remote tip %q", ref, got, remote)
	}
	if line := logs.String(); !strings.Contains(line, ref) || !strings.Contains(line, local) {
		t.Errorf("log = %q, want the ref %s and the dropped tip %s", line, ref, local)
	}
}

// TestSyncWorkspaceOrigin_returnsTheForksOfTheStateRefs: a fork that the state refs of origin bring is in the returned value.
func TestSyncWorkspaceOrigin_returnsTheForksOfTheStateRefs(t *testing.T) {
	t.Parallel()
	ws, bare := stateRefOrigin(t)
	const fork = "https://example.com/bob/fork"
	if err := gitmsg.AddFork(bare, fork); err != nil {
		t.Fatalf("AddFork() in the origin error = %v", err)
	}
	before := gitmsg.ReadWorkspace(ws)
	if len(before.Forks) != 0 {
		t.Fatalf("Forks before the fetch = %v, want none", before.Forks)
	}
	after, _, _ := SyncWorkspaceOrigin(before, nil, nil)
	if !slices.Equal(after.Forks, []protocol.RepoID{fork}) {
		t.Errorf("Forks of the returned value = %v, want [%s]", after.Forks, fork)
	}
}

// TestSyncWorkspaceOrigin_noRemoteHasNoOrigin: a workspace with no remote has the identity local:<root>, and the sync gives no origin URL.
func TestSyncWorkspaceOrigin_noRemoteHasNoOrigin(t *testing.T) {
	t.Parallel()
	dir, _ := initTestRepo(t, 1)
	ws := gitmsg.ReadWorkspace(dir)
	if ws.RepoURL == "" {
		t.Fatal("RepoURL is empty, want local:<root>")
	}
	if _, originURL, stats := SyncWorkspaceOrigin(ws, nil, nil); originURL != "" || stats.Repositories != 0 {
		t.Errorf("SyncWorkspaceOrigin() = %q, %d repositories, want no origin", originURL, stats.Repositories)
	}
}

func TestFetchAll_repoFetchError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir := t.TempDir()
	git.Init(dir, "main")

	// Invalid repo triggers error accumulation in the goroutine
	repos := []RepoInfo{{URL: "/nonexistent/repo", Address: "/nonexistent/repo.git", Branch: "main"}}
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), &Options{}, repos, nil, nil)
	if !res.Success {
		t.Error("FetchAll should succeed even with individual repo errors")
	}
	if len(res.Data.Errors) != 1 || res.Data.Repositories != 0 || res.Data.Errors[0].Repository != "/nonexistent/repo" {
		t.Errorf("stats = %+v, want one error of /nonexistent/repo and no fetched repository", res.Data)
	}
}

func TestFetchAll_withRealRepos(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	wsDir, _ := initTestRepo(t, 1)
	repoDir, _ := initTestRepo(t, 3)
	// Add gitmsg branch so storage.FetchRepository succeeds
	git.ExecGit(repoDir, []string{"checkout", "-b", "gitmsg/ext/data"})
	git.CreateCommit(repoDir, git.CommitOptions{Message: "gitmsg data", AllowEmpty: true})
	git.ExecGit(repoDir, []string{"checkout", "main"})

	bareDir := pushToBare(t, repoDir, true)

	repos := []RepoInfo{{URL: protocol.RepoID(bareDir), Address: protocol.Address(bareDir), Branch: "main"}}
	cacheDir := t.TempDir()
	_, res := FetchAll(gitmsg.ReadWorkspace(wsDir), cacheDir, &Options{}, repos, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
	if res.Data.Items < 3 {
		t.Errorf("items = %d, want >= 3", res.Data.Items)
	}
}

func TestFetchAll_followedViaListID(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	wsDir, _ := initTestRepo(t, 1)
	repoDir, _ := initTestRepo(t, 2)
	bareDir := pushToBare(t, repoDir, false)

	// ListID makes isFollowed=true, exercising the followed fetch strategy in goroutine
	repos := []RepoInfo{{URL: protocol.RepoID(bareDir), Address: protocol.Address(bareDir), Branch: "main", ListID: "test-list"}}
	cacheDir := t.TempDir()
	_, res := FetchAll(gitmsg.ReadWorkspace(wsDir), cacheDir, &Options{}, repos, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
}

// --- Additional FetchRepositoryRange tests ---

func TestFetchRepositoryRange_fetchError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	res := FetchRepositoryRange(gitmsg.Workspace{}, t.TempDir(), "/nonexistent/repo.git", "main", "", "", nil, nil)
	if res.Success {
		t.Error("expected failure for nonexistent remote")
	}
}

func TestFetchAll_reconcilesVersions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir, _ := initTestRepo(t, 1)
	repoURL := "https://example.com/versions"
	now := time.Now()

	// Insert EDIT commit first — canonical doesn't exist yet, so no version record is created
	// Hash in ref must be hex-only (ParseRef regex: [a-f0-9]+), truncated to 12 chars
	editMsg := testutil.Must(protocol.FormatMessage("edited content", protocol.Header{
		Ext:    "social",
		V:      "1",
		Fields: map[string]string{"type": "post", "edits": repoURL + "#commit:aaa111bbb222"},
	}, nil))
	cache.InsertCommits([]cache.Commit{
		{Hash: "eee555fff666", RepoURL: protocol.RepoID(repoURL), Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@test.com", Message: editMsg, Timestamp: now},
	})

	// Insert CANONICAL commit — InsertCommits won't retroactively link existing edits
	cache.InsertCommits([]cache.Commit{
		{Hash: "aaa111bbb222", RepoURL: protocol.RepoID(repoURL), Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@test.com", Message: "original", Timestamp: now},
	})

	// FetchAll returns early if repos is empty (before ReconcileVersions).
	// Pass a dummy repo so the goroutine loop runs, then ReconcileVersions executes.
	repos := []RepoInfo{{URL: "/nonexistent/repo", Address: "/nonexistent/repo.git", Branch: "main"}}
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), &Options{}, repos, nil, nil)
	if !res.Success {
		t.Errorf("FetchAll() failed: %v", res.Error)
	}
}

func TestFetchRepository_followedIncrementalFetchFail(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 2)
	git.ExecGit(repoDir, []string{"checkout", "-b", "gitmsg/ext/data"})
	git.CreateCommit(repoDir, git.CommitOptions{Message: "gitmsg data", AllowEmpty: true})
	git.ExecGit(repoDir, []string{"checkout", "main"})
	bareDir := pushToBare(t, repoDir, true)
	cacheDir := t.TempDir()
	// First fetch: full history
	_, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
	if err != nil {
		t.Fatalf("first fetch error = %v", err)
	}
	// Delete remote to make storage.FetchRepository fail on second call
	os.RemoveAll(bareDir)
	// Second fetch: incremental path, storage.FetchRepository fails, the store is read and the fetch is an error
	count, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, protocol.RepoID(bareDir), protocol.Address(bareDir), false, "main", true, "", "", nil, nil)
	if err == nil || count != 0 {
		t.Fatalf("second fetch = %d, %v, want 0 and an error", count, err)
	}
}

// monthlySource makes a repository with one commit in each of five months on gitmsg/social.
func monthlySource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "gitmsg/social"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for month := 1; month <= 5; month++ {
		datedCommit(t, dir, "post "+string(rune('0'+month)), time.Date(2026, time.Month(month), 10, 12, 0, 0, 0, time.UTC))
	}
	return dir
}

// liveAndStale counts the live and the stale rows of a repository.
func liveAndStale(t *testing.T, repo string) (live, stale int) {
	t.Helper()
	_, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		return 0, db.QueryRow(`SELECT COALESCE(SUM(stale_since IS NULL), 0), COALESCE(SUM(stale_since IS NOT NULL), 0)
			FROM core_commits WHERE repo_url = ? AND is_virtual = 0`, repo).Scan(&live, &stale)
	})
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return live, stale
}

// fetchFollowed fetches a repository with the parameters that FetchAll gives a list member.
func fetchFollowed(t *testing.T, cacheDir, src string) {
	t.Helper()
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), true, "gitmsg/social", true, "", "", nil, nil); err != nil {
		t.Fatalf("fetchRepository() error = %v", err)
	}
}

// storeIsShallow reports the shallow state of the store of a repository.
func storeIsShallow(t *testing.T, cacheDir, src string) bool {
	t.Helper()
	res, err := git.ExecGit(storage.GetStorageDir(cacheDir, protocol.RepoID(src)), []string{"rev-parse", "--is-shallow-repository"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	return strings.TrimSpace(res.Stdout) == "true"
}

// rangeRows counts the fetch ranges of a repository.
func rangeRows(t *testing.T, repo string) int {
	t.Helper()
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_fetch_ranges WHERE repo_url = ?`, repo).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count ranges: %v", err)
	}
	return n
}

func TestFetchRepository_followedWritesNoRange(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	fetchFollowed(t, cacheDir, src)
	if n := rangeRows(t, src); n != 0 {
		t.Errorf("fetch ranges after two followed fetches = %d, want 0", n)
	}
}

// TestFetchRepository_unreachableRemoteIsAnError: a fetch that reaches no remote reads the store, returns its count with the error, and keeps the last fetch time and the ranges.
func TestFetchRepository_unreachableRemoteIsAnError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	repo := protocol.RepoID(src)
	if _, err := cache.InsertFetchRange(repo, "2026-01-01", "2026-01-31"); err != nil {
		t.Fatalf("InsertFetchRange() error = %v", err)
	}
	ranges := rangeRows(t, src)
	const lastFetch = "2026-01-02T03:04:05Z"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_repositories SET last_fetch = ? WHERE url = ?`, lastFetch, repo)
		return err
	}); err != nil {
		t.Fatalf("set the last fetch time: %v", err)
	}
	// A commit that is in the store and has no row, as after a fetch whose read did not complete.
	added := datedCommit(t, src, "post 6", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	if _, err := git.ExecGit(storage.GetStorageDir(cacheDir, repo), []string{"fetch", "upstream", "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--no-tags"}); err != nil {
		t.Fatalf("fetch into the store: %v", err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatalf("remove the remote: %v", err)
	}
	count, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, repo, protocol.Address(src), true, "gitmsg/social", true, "", "", nil, nil)
	if err == nil {
		t.Error("a fetch that reached no remote gave no error")
	}
	if count != 1 || isStale(t, src, added) || len(rowsOfHash(t, src, added)) != 1 {
		t.Errorf("count = %d and rows of the commit of the store = %v, want 1 and one live row", count, rowsOfHash(t, src, added))
	}
	if after, err := cache.GetRepository(repo); err != nil || after.LastFetch.String != lastFetch {
		t.Errorf("last fetch = %+v, %v, want %s", after, err, lastFetch)
	}
	if n := rangeRows(t, src); n != ranges {
		t.Errorf("fetch ranges after a failed fetch = %d, want %d", n, ranges)
	}
}

func TestFetchRepository_secondFetchKeepsTheHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("after the second fetch live = %d stale = %d, want 5 and 0", live, stale)
	}
	if storeIsShallow(t, cacheDir, src) {
		t.Error("the second fetch made the store shallow")
	}
	datedCommit(t, src, "post 6", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 6 || stale != 0 {
		t.Errorf("after the third fetch live = %d stale = %d, want 6 and 0", live, stale)
	}
}

func TestFetchRepository_storesNoStateRefCommit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	git.ExecGit(src, []string{"config", "user.email", "test@test.com"})
	git.ExecGit(src, []string{"config", "user.name", "Test User"})
	writeStateCommit(t, src, "refs/gitmsg/social/config", `{"version":"0.1.0"}`, "")
	writeStateCommit(t, src, "refs/gitmsg/social/lists/friends/_meta", `{"version":"0.1.0","name":"friends"}`, "")
	writeStateCommit(t, src, "refs/gitmsg/social/lists/friends/items/0123456789ab", "", "")
	cacheDir := t.TempDir()
	count, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), true, "gitmsg/social", true, "", "", nil, nil)
	if err != nil {
		t.Fatalf("fetchRepository() error = %v", err)
	}
	if count != 5 {
		t.Errorf("count = %d, want 5", count)
	}
	stateRows := func() int {
		t.Helper()
		n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
			var c int
			err := db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = ? AND branch LIKE 'refs/gitmsg/%' AND stale_since IS NULL`, src).Scan(&c)
			return c, err
		})
		if err != nil {
			t.Fatalf("count state ref rows: %v", err)
		}
		return n
	}
	if n := stateRows(); n != 0 {
		t.Errorf("live rows of a state ref commit = %d, want 0", n)
	}
	// A row that an older binary stored for a state ref commit becomes stale at the next fetch of a complete store.
	old := strings.TrimSpace(fullRef(src, "refs/gitmsg/social/config"))[:12]
	if err := cache.InsertCommits([]cache.Commit{{Hash: old, RepoURL: protocol.RepoID(src), Branch: "refs/gitmsg/social/config", AuthorName: "T", AuthorEmail: "t@t.com", Message: "{}", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	fetchFollowed(t, cacheDir, src)
	if n := stateRows(); n != 0 {
		t.Errorf("live rows of a state ref commit after the next fetch = %d, want 0", n)
	}
}

func TestFetchRepository_repairsAShallowStore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	storageDir := storage.GetStorageDir(cacheDir, protocol.RepoID(src))
	// The state of the old incremental fetch: a shallow store, and each row before the shallow time stale.
	if _, err := git.ExecGit(storageDir, []string{"fetch", "upstream", "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--shallow-since=2026-05-10T11:59:00Z", "--no-tags"}); err != nil {
		t.Fatalf("shallow fetch: %v", err)
	}
	liveHashes, err := git.GetAllCommitHashes(storageDir)
	if err != nil {
		t.Fatalf("GetAllCommitHashes() error = %v", err)
	}
	if _, err := cache.MarkCommitsStaleByRepo(protocol.RepoID(src), liveHashes); err != nil {
		t.Fatalf("MarkCommitsStaleByRepo() error = %v", err)
	}
	if live, stale := liveAndStale(t, src); live != 1 || stale != 4 {
		t.Fatalf("the defect state is live = %d stale = %d, want 1 and 4", live, stale)
	}
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("after the repair live = %d stale = %d, want 5 and 0", live, stale)
	}
	if storeIsShallow(t, cacheDir, src) {
		t.Error("the store is shallow after the repair")
	}
}

func TestFetchRepository_windowOfARepositoryThatIsNotFollowed(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), false, "gitmsg/social", false, "2026-04-01", "", nil, nil); err != nil {
		t.Fatalf("window fetch: %v", err)
	}
	if live, stale := liveAndStale(t, src); live != 2 || stale != 0 {
		t.Errorf("after the window live = %d stale = %d, want 2 and 0", live, stale)
	}
	if !storeIsShallow(t, cacheDir, src) {
		t.Error("the window fetch did not make the store shallow")
	}
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("after the follow live = %d stale = %d, want 5 and 0", live, stale)
	}
}

func TestFetchRepository_forcePushStalesTheDroppedCommit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	if _, err := git.ExecGit(src, []string{"reset", "--hard", "HEAD~1"}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 4 || stale != 1 {
		t.Errorf("after the force push live = %d stale = %d, want 4 and 1", live, stale)
	}
}

func TestFetchRepository_followAfterAVirtualRow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := cache.UpsertVirtualCommit(db, cache.VirtualCommit{RepoURL: protocol.RepoID(src), Hash: "0123456789ab", Branch: "gitmsg/social",
			AuthorName: "T", AuthorEmail: "t@t.com", Message: "post 4", Timestamp: time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)})
		return err
	})
	if err != nil {
		t.Fatalf("UpsertVirtualCommit() error = %v", err)
	}
	fetchFollowed(t, t.TempDir(), src)
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("after the first fetch live = %d stale = %d, want 5 and 0", live, stale)
	}
}

// storeWithUnreadCommit fetches a followed source, puts one commit with no row into its store, removes the source, and returns the source path and the store.
func storeWithUnreadCommit(t *testing.T, cacheDir string) (string, string) {
	t.Helper()
	src := monthlySource(t)
	fetchFollowed(t, cacheDir, src)
	storageDir := storage.GetStorageDir(cacheDir, protocol.RepoID(src))
	datedCommit(t, src, "post 6", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	if _, err := git.ExecGit(storageDir, []string{"fetch", "upstream", "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--no-tags"}); err != nil {
		t.Fatalf("fetch into the store: %v", err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatalf("remove the remote: %v", err)
	}
	return src, storageDir
}

// TestFetchRepository_noAnswerAfterAFetchIsAnEntry: a fetch of one repository whose remote does not answer after an earlier fetch reads the store and gives its items with one error entry; a store that cannot be read stays FETCH_ERROR.
func TestFetchRepository_noAnswerAfterAFetchIsAnEntry(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	cacheDir := t.TempDir()
	src, storageDir := storeWithUnreadCommit(t, cacheDir)
	res := FetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.Address(src), "gitmsg/social", nil, nil)
	if !res.Success || res.Data.Items != 1 || res.Data.Repositories != 0 || len(res.Data.Errors) != 1 || res.Data.Errors[0].Repository != protocol.RepoID(src) {
		t.Errorf("FetchRepository() = %+v, %+v, want success with 1 item and one error of %s", res.Data, res.Error, src)
	}
	if err := os.RemoveAll(filepath.Join(storageDir, "objects")); err != nil {
		t.Fatalf("break the store: %v", err)
	}
	if res := FetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.Address(src), "gitmsg/social", nil, nil); res.Success || res.Error.Code != "FETCH_ERROR" {
		t.Errorf("FetchRepository() of a broken store = %+v, %+v, want FETCH_ERROR", res.Data, res.Error)
	}
}

// TestFetchAll_itemsBesideTheError: a member whose remote does not answer adds the items of its store and one error, and is no fetched repository.
func TestFetchAll_itemsBesideTheError(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	cacheDir := t.TempDir()
	src, _ := storeWithUnreadCommit(t, cacheDir)
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), cacheDir, nil, []RepoInfo{{URL: protocol.RepoID(src), Address: protocol.Address(src), Branch: "gitmsg/social"}}, nil, nil)
	if !res.Success || res.Data.Items != 1 || res.Data.Repositories != 0 || len(res.Data.Errors) != 1 {
		t.Errorf("FetchAll() = %+v, want 1 item, no repository and one error", res.Data)
	}
}

// TestFetchAll_errorIsOneLine: the error of a member whose remote does not answer is one line.
func TestFetchAll_errorIsOneLine(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	address := protocol.Address(filepath.Join(t.TempDir(), "absent"))
	_, res := FetchAll(gitmsg.ReadWorkspace(dir), t.TempDir(), nil, []RepoInfo{{URL: protocol.IdentityOf(address), Address: address, Branch: "main"}}, nil, nil)
	if len(res.Data.Errors) != 1 {
		t.Fatalf("FetchAll() = %+v, want one error", res.Data)
	}
	if text := res.Data.Errors[0].Error; strings.Contains(text, "\n") || !strings.Contains(text, "Could not read from remote repository") {
		t.Errorf("error = %q, want each line of the error on one line", text)
	}
}

// TestRepositoryError_noUserInformation: the error of a repository holds no user information of an address.
func TestRepositoryError_noUserInformation(t *testing.T) {
	t.Parallel()
	got := repositoryError("https://host.example/team/app", errors.New("fetch: fatal: unable to access 'https://user:secret@host.example/team/app/'\nfatal: no answer"))
	if strings.Contains(got.Error, "secret") || strings.Contains(got.Error, "\n") || !strings.Contains(got.Error, "host.example/team/app") || got.Repository != "https://host.example/team/app" {
		t.Errorf("repositoryError() = %+v, want one line with the address and no secret", got)
	}
}

func TestFetchRepository_failedFetchKeepsTheLastFetchTime(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	if err := os.RemoveAll(filepath.Join(storage.GetStorageDir(cacheDir, protocol.RepoID(src)), "objects")); err != nil {
		t.Fatalf("break the store: %v", err)
	}
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), true, "gitmsg/social", true, "", "", nil, nil); err == nil {
		t.Fatal("the fetch of a broken store did not fail")
	}
	repo, err := cache.GetRepository(protocol.RepoID(src))
	if err != nil {
		t.Fatalf("GetRepository() error = %v", err)
	}
	if !repo.LastFetch.Valid {
		t.Error("a failed fetch deleted the last fetch time")
	}
}

// servedSource serves a bare copy of a source repository over the dumb http transport, and returns the bare directory and its URL.
func servedSource(t *testing.T, src string) (bare, url string) {
	t.Helper()
	bare = filepath.Join(t.TempDir(), "source.git")
	if _, err := git.ExecGit(src, []string{"clone", "-q", "--bare", src, bare}); err != nil {
		t.Fatalf("clone --bare: %v", err)
	}
	return bare, testutil.ServeBare(t, bare, false)
}

// publish pushes the branches of a source to its bare copy and refreshes the files of the dumb transport.
func publish(t *testing.T, src, bare string) {
	t.Helper()
	if _, err := git.ExecGit(src, []string{"push", "-q", bare, "+refs/heads/*:refs/heads/*"}); err != nil {
		t.Fatalf("push: %v", err)
	}
	if _, err := git.ExecGit(bare, []string{"update-server-info"}); err != nil {
		t.Fatalf("update-server-info: %v", err)
	}
}

// tracedFetch fetches a followed repository from address and returns the count of git processes that the fetch started.
func tracedFetch(t *testing.T, cacheDir string, repo protocol.RepoID, address string) int {
	t.Helper()
	traceDir := t.TempDir()
	t.Setenv("GIT_TRACE2_EVENT", traceDir)
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, repo, protocol.Address(address), true, "gitmsg/social", true, "", "", nil, nil); err != nil {
		t.Fatalf("fetchRepository() error = %v", err)
	}
	entries, err := os.ReadDir(traceDir)
	if err != nil {
		t.Fatalf("read trace dir: %v", err)
	}
	return len(entries)
}

func TestFetchRepository_dumbHTTPRemote(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	src := monthlySource(t)
	bare, url := servedSource(t, src)
	repo := protocol.IdentityOf(protocol.Address(url))
	cacheDir := t.TempDir()
	if procs := tracedFetch(t, cacheDir, repo, url); procs > 40 {
		t.Errorf("the first fetch started %d git processes, want at most 40", procs)
	}
	if live, stale := liveAndStale(t, string(repo)); live != 5 || stale != 0 {
		t.Errorf("after the first fetch live = %d stale = %d, want 5 and 0", live, stale)
	}
	datedCommit(t, src, "post 6", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	publish(t, src, bare)
	if procs := tracedFetch(t, cacheDir, repo, url); procs > 40 {
		t.Errorf("the second fetch started %d git processes, want at most 40", procs)
	}
	if live, stale := liveAndStale(t, string(repo)); live != 6 || stale != 0 {
		t.Errorf("after the second fetch live = %d stale = %d, want 6 and 0", live, stale)
	}
}

func TestFetchRepository_shallowStoreOverDumbHTTP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	bare, url := servedSource(t, src)
	repo := protocol.RepoID(url)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, url)
	storageDir := storage.GetStorageDir(cacheDir, repo)
	if _, err := git.ExecGit(storageDir, []string{"fetch", "file://" + bare, "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--depth=1", "--no-tags"}); err != nil {
		t.Fatalf("shallow fetch: %v", err)
	}
	datedCommit(t, src, "post 6", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	publish(t, src, bare)
	fetchFollowed(t, cacheDir, url)
	if live, stale := liveAndStale(t, string(repo)); live != 6 || stale != 0 {
		t.Errorf("after the fetch of a shallow store live = %d stale = %d, want 6 and 0", live, stale)
	}
	if err := os.RemoveAll(bare); err != nil {
		t.Fatalf("remove the remote: %v", err)
	}
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, repo, protocol.Address(url), true, "gitmsg/social", true, "", "", nil, nil); err == nil {
		t.Error("a fetch that reached no remote reported success")
	}
}

// bulkSource makes a repository with count commits on gitmsg/social, one each day of 2025, through one fast-import.
func bulkSource(t *testing.T, count int) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "gitmsg/social"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	var stream strings.Builder
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range count {
		message := fmt.Sprintf("post %d\n", i)
		fmt.Fprintf(&stream, "commit refs/heads/gitmsg/social\ncommitter T <t@t.com> %d +0000\ndata %d\n%s\n", start.AddDate(0, 0, i).Unix(), len(message), message)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v\n%s", err, out)
	}
	return dir
}

func TestFetchRepository_followAfterAWindowWithNoRow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := bulkSource(t, 150)
	cacheDir := t.TempDir()
	// No commit is in the window, so the window fetch falls back to the last 100 commits and writes no row.
	if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), false, "gitmsg/social", false, "2026-06-01", "", nil, nil); err != nil {
		t.Fatalf("window fetch: %v", err)
	}
	if live, _ := liveAndStale(t, src); live != 0 || !storeIsShallow(t, cacheDir, src) {
		t.Fatalf("after the window live = %d shallow = %v, want 0 and true", live, storeIsShallow(t, cacheDir, src))
	}
	fetchFollowed(t, cacheDir, src)
	if live, stale := liveAndStale(t, src); live != 150 || stale != 0 {
		t.Errorf("after the follow live = %d stale = %d, want 150 and 0", live, stale)
	}
	if storeIsShallow(t, cacheDir, src) {
		t.Error("the store is shallow after the follow")
	}
}

func TestFetchAllBranches_shallowStoreMarksNoRowStale(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	storageDir := storage.GetStorageDir(cacheDir, protocol.RepoID(src))
	if _, err := git.ExecGit(storageDir, []string{"fetch", "upstream", "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--depth=1", "--no-tags"}); err != nil {
		t.Fatalf("shallow fetch: %v", err)
	}
	if _, err := fetchAllBranches(storageDir, protocol.RepoID(src), "gitmsg/social", nil, false, nil); err != nil {
		t.Fatalf("fetchAllBranches() error = %v", err)
	}
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("after a read of a shallow store live = %d stale = %d, want 5 and 0", live, stale)
	}
}

// TestFetchRange_utcDate: a window range has the date of since and, with no end, the UTC date of the command, also in a zone where the local date differs.
func TestFetchRange_utcDate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	zone := time.FixedZone("UTC-10", -10*60*60)
	ws := gitmsg.Workspace{Now: time.Date(2026, 12, 1, 20, 0, 0, 0, zone), Today: "2026-12-02"}
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	cmd := exec.Command("git", "-c", "user.name=Test User", "-c", "user.email=test@test.com", "commit", "--allow-empty", "-m", "late commit")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-11-20T20:00:00-10:00", "GIT_COMMITTER_DATE=2026-11-20T20:00:00-10:00")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
	url := protocol.RepoID(testRepoURL(t))
	if _, err := fetch30DayWindow(ws, dir, url, "main", "2026-11-01", "", nil); err != nil {
		t.Fatalf("fetch30DayWindow() error = %v", err)
	}
	ranges, err := cache.GetFetchRanges(url)
	if err != nil || len(ranges) != 1 {
		t.Fatalf("GetFetchRanges() = %v, %v, want one range", ranges, err)
	}
	if ranges[0].RangeStart != "2026-11-01" || ranges[0].RangeEnd != "2026-12-02" {
		t.Errorf("range = %s to %s, want 2026-11-01 to 2026-12-02", ranges[0].RangeStart, ranges[0].RangeEnd)
	}
}

// rowsOfHash lists the branch and the stale state of each row of one commit of a repository.
func rowsOfHash(t *testing.T, repo, hash string) []string {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		res, err := db.Query(`SELECT branch, stale_since IS NOT NULL FROM core_commits WHERE repo_url = ? AND hash = ? AND is_virtual = 0 ORDER BY branch`, repo, hash)
		if err != nil {
			return nil, err
		}
		defer res.Close()
		var out []string
		for res.Next() {
			var branch string
			var stale bool
			if err := res.Scan(&branch, &stale); err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprintf("%s stale=%t", branch, stale))
		}
		return out, res.Err()
	})
	if err != nil {
		t.Fatalf("rows of %s: %v", hash, err)
	}
	return rows
}

// TestFetchAllBranches_codeBranchFromTheContentBranch: a code branch made from the tip of gitmsg/review keeps each pull request commit live under gitmsg/review in an all-branch follow.
func TestFetchAllBranches_codeBranchFromTheContentBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	const header = "\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\""
	start := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	for _, name := range []string{"aaa", "zzz"} {
		for _, order := range []string{"new pull request after the branch", "new commit on the branch", "branch after the new pull request", "newer code commit on a branch from a new pull request"} {
			t.Run(name+"/"+order, func(t *testing.T) {
				t.Parallel()
				src := t.TempDir()
				if err := git.Init(src, "gitmsg/review"); err != nil {
					t.Fatalf("git.Init() error = %v", err)
				}
				run := func(args ...string) {
					t.Helper()
					if _, err := git.ExecGit(src, args); err != nil {
						t.Fatalf("git %v: %v", args, err)
					}
				}
				first := datedCommit(t, src, "first"+header, start)
				cacheDir := t.TempDir()
				fetch := func() {
					t.Helper()
					if _, _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, protocol.RepoID(src), protocol.Address(src), true, "*", true, "", "", nil, nil); err != nil {
						t.Fatalf("fetchRepository() error = %v", err)
					}
				}
				fetch()
				want := map[string]string{first: "gitmsg/review stale=false"}
				switch order {
				case "new pull request after the branch":
					run("branch", name)
					want[datedCommit(t, src, "second"+header, start.Add(time.Hour))] = "gitmsg/review stale=false"
				case "new commit on the branch":
					run("checkout", "-q", "-b", name)
					want[datedCommit(t, src, "code", start.Add(time.Hour))] = name + " stale=false"
					run("checkout", "-q", "gitmsg/review")
				case "branch after the new pull request":
					want[datedCommit(t, src, "second"+header, start.Add(time.Hour))] = "gitmsg/review stale=false"
					run("branch", name)
				case "newer code commit on a branch from a new pull request":
					want[datedCommit(t, src, "second"+header, start.Add(time.Hour))] = "gitmsg/review stale=false"
					run("branch", name)
					want[datedCommit(t, src, "third"+header, start.Add(2*time.Hour))] = "gitmsg/review stale=false"
					run("checkout", "-q", name)
					want[datedCommit(t, src, "code", start.Add(3*time.Hour))] = name + " stale=false"
					run("checkout", "-q", "gitmsg/review")
				}
				fetch()
				for hash, row := range want {
					if got := rowsOfHash(t, src, hash); len(got) != 1 || got[0] != row {
						t.Errorf("rows of %s = %v, want [%s]", hash, got, row)
					}
				}
			})
		}
	}
}

// checkCloneKept fails the test when a fetch changed the rows of a repository that is a workspace of the cache: the unpushed commit goes stale, the row loses * or the clone directory, or a store exists.
func checkCloneKept(t *testing.T, cacheDir string, repo protocol.RepoID, dir, unpushed string) {
	t.Helper()
	if isStale(t, string(repo), unpushed) {
		t.Error("the fetch marked the unpushed commit of the clone stale")
	}
	if row, err := cache.GetRepository(repo); err != nil || row.Branch != "*" || row.StoragePath != dir {
		t.Errorf("repository row = %+v, %v, want the clone %s on *", row, err, dir)
	}
	if _, err := os.Stat(storage.GetStorageDir(cacheDir, repo)); !os.IsNotExist(err) {
		t.Errorf("a store of the clone exists: %v", err)
	}
}

// TestFetchAll_memberThatIsAWorkspace: a list member whose identity is a workspace of the same cache keeps the rows of its clone, and the next sync of the clone keeps them.
func TestFetchAll_memberThatIsAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	cacheDir := t.TempDir()
	_, res := FetchAll(gitmsg.ReadWorkspace(initWorkspace(t)), cacheDir, nil, []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "*"}}, nil, nil)
	if !res.Success || len(res.Data.Errors) != 0 || res.Data.Repositories != 0 || res.Data.Clones[repo] != gitmsg.ReadWorkspace(dir).CommonDir {
		t.Fatalf("FetchAll() = %+v, want the clone of %s", res, repo)
	}
	checkCloneKept(t, cacheDir, repo, dir, unpushed)
	syncLocal(t, dir)
	if isStale(t, string(repo), unpushed) {
		t.Error("the next sync of the clone marked the unpushed commit stale")
	}
}

// TestFetchAll_memberSyncedFromALinkedWorktree: a member whose clone synced last from a linked worktree is read from the main tree after the worktree is removed.
func TestFetchAll_memberSyncedFromALinkedWorktree(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	linked := filepath.Join(t.TempDir(), "wt")
	mustGit(t, dir, "worktree", "add", "-q", "-b", "side", linked)
	syncLocal(t, linked)
	mustGit(t, dir, "worktree", "remove", linked)
	cacheDir := t.TempDir()
	if _, res := FetchAll(gitmsg.ReadWorkspace(initWorkspace(t)), cacheDir, nil, []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "*"}}, nil, nil); !res.Success || len(res.Data.Errors) != 0 {
		t.Fatalf("FetchAll() = %+v", res)
	}
	if isStale(t, string(repo), unpushed) {
		t.Error("the fetch marked the unpushed commit of the clone stale")
	}
	if _, err := os.Stat(storage.GetStorageDir(cacheDir, repo)); !os.IsNotExist(err) {
		t.Errorf("a store of the clone exists: %v", err)
	}
}

// TestFetchRepository_identityThatIsAWorkspace: the fetch of one repository that is a workspace of the cache keeps the rows of its clone and makes no store.
func TestFetchRepository_identityThatIsAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	cacheDir := t.TempDir()
	res := FetchRepository(gitmsg.ReadWorkspace(initWorkspace(t)), cacheDir, protocol.Address(bare), "main", nil, nil)
	if !res.Success || len(res.Data.Errors) != 0 || res.Data.Repositories != 0 || res.Data.Clones[repo] != gitmsg.ReadWorkspace(dir).CommonDir {
		t.Fatalf("FetchRepository() = %+v, want the clone of %s", res, repo)
	}
	checkCloneKept(t, cacheDir, repo, dir, unpushed)
}

// TestFetchRepository_theWorkspaceItself: the fetch of the origin of the workspace marks no row of the workspace stale.
func TestFetchRepository_theWorkspaceItself(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	cacheDir := t.TempDir()
	if res := FetchRepository(gitmsg.ReadWorkspace(dir), cacheDir, protocol.Address(bare), "", nil, nil); !res.Success || len(res.Data.Errors) != 0 {
		t.Fatalf("FetchRepository() = %+v", res)
	}
	checkCloneKept(t, cacheDir, repo, dir, unpushed)
}

// TestFetchRepositoryRange_identityThatIsAWorkspace: the window fetch of a repository that is a workspace of the cache keeps the rows of its clone and writes no range.
func TestFetchRepositoryRange_identityThatIsAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	cacheDir := t.TempDir()
	follower := gitmsg.ReadWorkspace(initWorkspace(t))
	if res := FetchRepositoryRange(follower, cacheDir, protocol.Address(bare), "main", follower.Today, "", nil, nil); !res.Success || res.Data.Items != 0 || res.Data.Clones[repo] == "" {
		t.Errorf("FetchRepositoryRange() = %+v, want Ok with no item", res)
	}
	checkCloneKept(t, cacheDir, repo, dir, unpushed)
	if cache.HasFetchRanges(repo) {
		t.Error("the window fetch of a clone wrote a range")
	}
}

// TestFetchAll_hooksOnAWorkspaceMember: on a member that is a workspace of the cache, each hook runs with the value of the command and the clone directory.
func TestFetchAll_hooksOnAWorkspaceMember(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, _ := syncedClone(t)
	follower := gitmsg.ReadWorkspace(initWorkspace(t))
	var calls []string
	hook := func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, _ string) {
		calls = append(calls, string(ws.RepoURL)+" "+storageDir+" "+string(repoURL))
	}
	FetchAll(follower, t.TempDir(), nil, []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "*"}}, nil, []PostFetchHook{hook})
	want := string(follower.RepoURL) + " " + gitmsg.ReadWorkspace(dir).CommonDir + " " + string(repo)
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("hook calls = %q, want %q", calls, want)
	}
}

// TestFetchAll_otherMemberBesideAWorkspace: a member beside one that is a workspace of the cache is fetched as before.
func TestFetchAll_otherMemberBesideAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	_, bare, repo, unpushed := syncedClone(t)
	src := monthlySource(t)
	repos := []RepoInfo{
		{URL: repo, Address: protocol.Address(bare), Branch: "*"},
		{URL: protocol.RepoID(src), Address: protocol.Address(src), Branch: "gitmsg/social"},
	}
	_, res := FetchAll(gitmsg.ReadWorkspace(initWorkspace(t)), t.TempDir(), nil, repos, nil, nil)
	if !res.Success || len(res.Data.Errors) != 0 || res.Data.Repositories != 1 {
		t.Fatalf("FetchAll() = %+v", res)
	}
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("the other member has live = %d stale = %d, want 5 and 0", live, stale)
	}
	if isStale(t, string(repo), unpushed) {
		t.Error("the fetch marked the unpushed commit of the clone stale")
	}
}

// TestFetchAll_memberWhoseCloneIsGone: a stored clone directory that holds no clone of the identity ends the skip: the member is fetched from its address, the fact and the gate are empty after the fetch, and the next sync of a clone makes its rows live.
func TestFetchAll_memberWhoseCloneIsGone(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir, bare, repo, unpushed := syncedClone(t)
	if err := cache.SetSyncTip("workspace-dir:"+string(repo), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	cacheDir := t.TempDir()
	_, res := FetchAll(gitmsg.ReadWorkspace(initWorkspace(t)), cacheDir, nil, []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "*"}}, nil, nil)
	if !res.Success || len(res.Data.Errors) != 0 || res.Data.Repositories != 1 {
		t.Fatalf("FetchAll() = %+v", res)
	}
	if row, err := cache.GetRepository(repo); err != nil || row.StoragePath != storage.GetStorageDir(cacheDir, repo) {
		t.Errorf("repository row = %+v, %v, want the store", row, err)
	}
	if !isStale(t, string(repo), unpushed) {
		t.Error("a commit that the origin does not hold is live after the fetch of the origin")
	}
	for _, key := range []string{"workspace-dir:", "workspace:"} {
		if tip, _ := cache.GetSyncTip(key + string(repo)); tip != "" {
			t.Errorf("the tip %s after the fetch = %q, want empty", key, tip)
		}
	}
	syncLocal(t, dir)
	if isStale(t, string(repo), unpushed) {
		t.Error("the next sync of the clone did not make its rows live")
	}
}

// syncDuringGit runs the sync of a clone one time, at the first git command in the cache directory whose first argument is name, and returns the function that restores the executor.
func syncDuringGit(t *testing.T, cacheDir, name, cloneDir string) func() {
	t.Helper()
	var once sync.Once
	return git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if strings.HasPrefix(workdir, cacheDir) && len(args) > 0 && args[0] == name {
			once.Do(func() { syncLocal(t, cloneDir) })
		}
		return git.DefaultExec(ctx, workdir, args)
	})
}

// TestFetchAll_firstSyncOfTheCloneDuringTheFetch: a clone that syncs for the first time during the fetch of its origin as a member has its rows live after its next sync, because the fetch empties the gate after its last write.
func TestFetchAll_firstSyncOfTheCloneDuringTheFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir := initWorkspace(t)
	bare := pushToBare(t, dir, false)
	mustGit(t, dir, "fetch", "-q", "origin")
	unpushed := datedCommit(t, dir, "unpushed", time.Now().Add(-time.Minute))
	repo := gitmsg.ReadWorkspace(dir).RepoURL
	cacheDir := t.TempDir()
	restore := syncDuringGit(t, cacheDir, "fetch", dir)
	_, res := FetchAll(gitmsg.ReadWorkspace(initWorkspace(t)), cacheDir, nil, []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "*"}}, nil, nil)
	restore()
	if !res.Success || len(res.Data.Errors) != 0 {
		t.Fatalf("FetchAll() = %+v", res)
	}
	if gate, _ := cache.GetSyncTip(workspaceTipKey(repo)); gate != "" {
		t.Errorf("the gate after the fetch = %q, want empty", gate)
	}
	syncLocal(t, dir)
	if isStale(t, string(repo), unpushed) {
		t.Error("the next sync of the clone did not make its rows live")
	}
}

// TestFetchAll_oneWorkerForEachStore: a repository that is a member of two lists, one on a branch and one with all branches, is fetched by one worker at a time, so the two fetches do not make its store together.
func TestFetchAll_oneWorkerForEachStore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	wsDir, _ := initTestRepo(t, 1)
	repoDir, _ := initTestRepo(t, 2)
	bare := pushToBare(t, repoDir, false)
	cacheDir := t.TempDir()
	var mu sync.Mutex
	running, most := map[string]int{}, map[string]int{}
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if !strings.HasPrefix(workdir, cacheDir) {
			return git.DefaultExec(ctx, workdir, args)
		}
		mu.Lock()
		running[workdir]++
		most[workdir] = max(most[workdir], running[workdir])
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		res, err := git.DefaultExec(ctx, workdir, args)
		mu.Lock()
		running[workdir]--
		mu.Unlock()
		return res, err
	})
	repos := []RepoInfo{
		{URL: protocol.RepoID(bare), Address: protocol.Address(bare), Branch: "main", ListID: "a"},
		{URL: protocol.RepoID(bare), Address: protocol.Address(bare), Branch: "*", ListID: "b"},
	}
	_, res := FetchAll(gitmsg.ReadWorkspace(wsDir), cacheDir, &Options{Parallel: 4}, repos, nil, nil)
	restore()
	if !res.Success || len(res.Data.Errors) != 0 {
		t.Fatalf("FetchAll() = %+v", res)
	}
	for dir, n := range most {
		if n > 1 {
			t.Errorf("%d git processes ran together in %s, want 1", n, dir)
		}
	}
}
