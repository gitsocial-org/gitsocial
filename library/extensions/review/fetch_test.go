// fetch_test.go - Tests for review fetch wrapper functions
package review

import (
	"database/sql"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestProcessors(t *testing.T) {
	procs := Processors()
	if len(procs) != 1 {
		t.Errorf("len(Processors()) = %d, want 1", len(procs))
	}
	if procs[0] == nil {
		t.Error("Processors()[0] should not be nil")
	}
}

func TestFetchRepository_error(t *testing.T) {
	cacheDir := t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open() error = %v", err)
	}
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	res := FetchRepository(gitmsg.Workspace{}, cacheDir, "file:///nonexistent/path/repo", "gitmsg/review")
	if res.Success {
		t.Error("FetchRepository() should fail for non-existent repo")
	}
}

func TestFetchRepository_defaultBranch(t *testing.T) {
	cacheDir := t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open() error = %v", err)
	}
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	res := FetchRepository(gitmsg.Workspace{}, cacheDir, "file:///nonexistent/path/repo", "")
	if res.Success {
		t.Error("FetchRepository() should fail for non-existent repo")
	}
}

func TestFetchRepository_success(t *testing.T) {
	cacheDir := t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open() error = %v", err)
	}
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	srcDir := initTestRepo(t)
	git.CreateCommitOnBranch(srcDir, "gitmsg/review", "PR\n\n"+`GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`)

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})
	git.ExecGit(srcDir, []string{"push", bareDir, "gitmsg/review"})

	res := FetchRepository(gitmsg.ReadWorkspace(srcDir), cacheDir, protocol.Address(bareDir), "gitmsg/review")
	if !res.Success {
		t.Fatalf("FetchRepository() failed: %s", res.Error.Message)
	}
	if res.Data.Items < 1 {
		t.Errorf("expected at least 1 item, got %d", res.Data.Items)
	}
}

func TestFetchForks(t *testing.T) {
	dir := initTestRepo(t)

	t.Run("noForks", func(t *testing.T) {
		stats := fetch.FetchForks(gitmsg.ReadWorkspace(dir), t.TempDir(), Processors(), nil)
		if stats.Repositories != 0 {
			t.Errorf("Repositories = %d, want 0", stats.Repositories)
		}
		if stats.Items != 0 {
			t.Errorf("Items = %d, want 0", stats.Items)
		}
	})

	t.Run("withSuccess", func(t *testing.T) {
		srcDir := initTestRepo(t)
		git.CreateCommitOnBranch(srcDir, "gitmsg/review", "PR\n\n"+`GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`)
		bareDir := t.TempDir()
		git.ExecGit(bareDir, []string{"init", "--bare"})
		git.ExecGit(srcDir, []string{"push", bareDir, "gitmsg/review"})

		gitmsg.AddFork(dir, bareDir)

		cacheDir := t.TempDir()
		cache.Reset()
		if err := cache.Open(cacheDir); err != nil {
			t.Fatalf("cache.Open() error = %v", err)
		}
		t.Cleanup(func() {
			cache.Reset()
			cache.Open(testCacheDir)
		})

		stats := fetch.FetchForks(gitmsg.ReadWorkspace(dir), cacheDir, Processors(), nil)
		if stats.Repositories != 1 {
			t.Errorf("Repositories = %d, want 1", stats.Repositories)
		}
		if stats.Items < 1 {
			t.Errorf("expected at least 1 item, got %d", stats.Items)
		}
		if len(stats.Errors) != 0 {
			t.Errorf("expected 0 errors, got %d", len(stats.Errors))
		}
	})

	t.Run("withError", func(t *testing.T) {
		errDir := initTestRepo(t)
		gitmsg.AddFork(errDir, "file:///nonexistent/fork/repo")

		cacheDir := t.TempDir()
		cache.Reset()
		if err := cache.Open(cacheDir); err != nil {
			t.Fatalf("cache.Open() error = %v", err)
		}
		t.Cleanup(func() {
			cache.Reset()
			cache.Open(testCacheDir)
		})

		stats := fetch.FetchForks(gitmsg.ReadWorkspace(errDir), cacheDir, Processors(), nil)
		if stats.Repositories != 1 {
			t.Errorf("Repositories = %d, want 1", stats.Repositories)
		}
		if len(stats.Errors) != 1 {
			t.Errorf("len(Errors) = %d, want 1", len(stats.Errors))
		}
	})
}

// workspaceWithMovedHead gives a workspace with an open pull request whose head moved after its creation, and the 12-character tip it moved to.
func workspaceWithMovedHead(t *testing.T) (string, string) {
	t.Helper()
	dir := initTestRepo(t)
	if _, err := git.CreateCommitOnBranch(dir, "feature", "v1"); err != nil {
		t.Fatalf("CreateCommitOnBranch v1: %v", err)
	}
	v1Tip, err := git.ReadRef(dir, "feature")
	if err != nil {
		t.Fatalf("ReadRef v1: %v", err)
	}
	if err := git.WriteRef(dir, "refs/remotes/origin/feature", v1Tip); err != nil {
		t.Fatalf("WriteRef origin/feature: %v", err)
	}
	if created := CreatePR(gitmsg.ReadWorkspace(dir), "subj", "", CreatePROptions{Base: "main", Head: "feature"}); !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	v2Tip, err := git.CreateCommitTree(dir, "v2 commit\n", v1Tip)
	if err != nil {
		t.Fatalf("CreateCommitTree v2: %v", err)
	}
	if err := git.WriteRef(dir, "refs/remotes/origin/feature", v2Tip); err != nil {
		t.Fatalf("WriteRef origin/feature v2: %v", err)
	}
	return dir, v2Tip[:12]
}

// reviewRemote gives a bare repository with one open pull request from its branch feature to its branch main.
func reviewRemote(t *testing.T) string {
	t.Helper()
	srcDir := initTestRepo(t)
	if _, err := git.CreateCommitOnBranch(srcDir, "gitmsg/review", "PR\n\n"+`GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:feature"; v="0.1.0"`); err != nil {
		t.Fatalf("CreateCommitOnBranch: %v", err)
	}
	bareDir := t.TempDir()
	if _, err := git.ExecGit(bareDir, []string{"init", "--bare"}); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}
	if _, err := git.ExecGit(srcDir, []string{"push", bareDir, "gitmsg/review"}); err != nil {
		t.Fatalf("git push: %v", err)
	}
	return bareDir
}

// observationRows counts the rows of review_branch_observations.
func observationRows(t *testing.T) int {
	t.Helper()
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM review_branch_observations`).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("count observations: %v", err)
	}
	return count
}

// TestPostFetchHook_getsTheWorkspace checks that the hook after a fetch of the workspace or of a registered fork records the live tip of the head of the open pull request of the workspace.
func TestPostFetchHook_getsTheWorkspace(t *testing.T) {
	check := func(t *testing.T, wantTip string) {
		t.Helper()
		obs, err := getBranchObservation(reviewTestRepoURL, "feature")
		if err != nil {
			t.Fatalf("no observation of the head branch of the open pull request of the workspace: %v", err)
		}
		if !obs.Exists || obs.Tip != wantTip {
			t.Errorf("observation = %+v, want the live tip %s of the head branch", obs, wantTip)
		}
	}
	t.Run("the workspace", func(t *testing.T) {
		setupTestDB(t)
		dir, wantTip := workspaceWithMovedHead(t)
		ws := gitmsg.ReadWorkspace(dir)
		for _, hook := range PostFetchHooks() {
			hook(ws, dir, ws.RepoURL, "*")
		}
		check(t, wantTip)
	})
	t.Run("a registered fork", func(t *testing.T) {
		setupTestDB(t)
		dir, wantTip := workspaceWithMovedHead(t)
		forkDir := reviewRemote(t)
		if err := gitmsg.AddFork(dir, forkDir); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		res := fetch.FetchRepository(gitmsg.ReadWorkspace(dir), t.TempDir(), protocol.Address(forkDir), "gitmsg/review", Processors(), PostFetchHooks())
		if !res.Success {
			t.Fatalf("FetchRepository() failed: %s", res.Error.Message)
		}
		check(t, wantTip)
	})
}

// TestPostFetchHook_followedRepositoryRefreshesNothing checks that the hook after a fetch of a followed repository writes no observation, of the workspace or of the followed repository.
func TestPostFetchHook_followedRepositoryRefreshesNothing(t *testing.T) {
	setupTestDB(t)
	dir, _ := workspaceWithMovedHead(t)
	res := fetch.FetchRepository(gitmsg.ReadWorkspace(dir), t.TempDir(), protocol.Address(reviewRemote(t)), "gitmsg/review", Processors(), PostFetchHooks())
	if !res.Success {
		t.Fatalf("FetchRepository() failed: %s", res.Error.Message)
	}
	if got := observationRows(t); got != 0 {
		t.Errorf("observation rows after the fetch of a followed repository = %d, want 0", got)
	}
}
