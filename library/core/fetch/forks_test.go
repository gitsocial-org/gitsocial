// forks_test.go - Tests for the fetch of registered forks into the shared fork repository
package fetch

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// forkSource makes a bare fork with posts on gitmsg/social, each message named by the fork, and returns its path.
func forkSource(t *testing.T, name string, posts int) string {
	t.Helper()
	dir, _ := initTestRepo(t, 3)
	if _, err := git.ExecGit(dir, []string{"checkout", "-b", "gitmsg/social"}); err != nil {
		t.Fatalf("create gitmsg/social: %v", err)
	}
	for i := 0; i < posts; i++ {
		if _, err := git.CreateCommit(dir, git.CommitOptions{Message: fmt.Sprintf("%s post %d", name, i), AllowEmpty: true}); err != nil {
			t.Fatalf("commit on gitmsg/social: %v", err)
		}
	}
	bare := filepath.Join(t.TempDir(), name)
	if _, err := git.ExecGit(t.TempDir(), []string{"clone", "--bare", dir, bare}); err != nil {
		t.Fatalf("clone bare fork: %v", err)
	}
	return bare
}

// forkRows counts the rows of core_commits under a repository.
func forkRows(t *testing.T, repo protocol.RepoID) int {
	t.Helper()
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow("SELECT COUNT(*) FROM core_commits WHERE repo_url = ?", repo).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return count
}

// workspaceWithForks returns a workspace value whose registered forks are the given bare repositories.
func workspaceWithForks(t *testing.T, bares []string) gitmsg.Workspace {
	t.Helper()
	wsDir, _ := initTestRepo(t, 3)
	ws := gitmsg.ReadWorkspace(wsDir)
	ws.Forks, ws.ForkAddresses = nil, map[protocol.RepoID]protocol.Address{}
	for _, bare := range bares {
		identity := protocol.NormalizeURL(bare)
		ws.Forks = append(ws.Forks, identity)
		ws.ForkAddresses[identity] = protocol.Address(bare)
	}
	return ws
}

// TestFetchForks_eachForkOfOneFirstFetch: the first fetch of many forks into a new shared fork repository stores the rows of each fork, with no error.
func TestFetchForks_eachForkOfOneFirstFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	const forks, posts = 8, 3
	bares := make([]string, forks)
	for i := range bares {
		bares[i] = forkSource(t, fmt.Sprintf("fork%d", i), posts)
	}
	for round := 0; round < 2; round++ {
		ws := workspaceWithForks(t, bares)
		stats := FetchForks(ws, t.TempDir(), nil, nil)
		if len(stats.Errors) > 0 {
			t.Fatalf("round %d: FetchForks() errors = %+v, want none", round, stats.Errors)
		}
		for _, fork := range ws.Forks {
			if got := forkRows(t, fork); got < posts {
				t.Fatalf("round %d: rows of %s = %d, want >= %d", round, fork, got, posts)
			}
			if err := cache.ResetRepositoryData(fork); err != nil {
				t.Fatalf("ResetRepositoryData() error = %v", err)
			}
		}
	}
}

// TestFetchForks_eachForkOfEqualCommits: two forks with the same commits, one a clone of the other, each get their rows under their own repository in one fetch.
func TestFetchForks_eachForkOfEqualCommits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	const posts = 3
	first := forkSource(t, "first", posts)
	second := filepath.Join(t.TempDir(), "second")
	if _, err := git.ExecGit(t.TempDir(), []string{"clone", "--bare", first, second}); err != nil {
		t.Fatalf("clone the second fork: %v", err)
	}
	for round := 0; round < 3; round++ {
		ws := workspaceWithForks(t, []string{first, second})
		if stats := FetchForks(ws, t.TempDir(), nil, nil); len(stats.Errors) > 0 {
			t.Fatalf("round %d: FetchForks() errors = %+v, want none", round, stats.Errors)
		}
		for _, fork := range ws.Forks {
			if got := forkRows(t, fork); got < posts {
				t.Fatalf("round %d: rows of %s = %d, want >= %d", round, fork, got, posts)
			}
			if err := cache.ResetRepositoryData(fork); err != nil {
				t.Fatalf("ResetRepositoryData() error = %v", err)
			}
		}
	}
}
