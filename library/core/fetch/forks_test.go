// forks_test.go - Tests for the fetch of registered forks into the shared fork repository
package fetch

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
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
		stats := FetchForks(ws, t.TempDir(), nil, nil, false)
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
		if stats := FetchForks(ws, t.TempDir(), nil, nil, false); len(stats.Errors) > 0 {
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

// TestFetchForks_forkThatIsAWorkspace: a registered fork that is a workspace of the cache keeps the rows of its clone, and its data refs, its decline refs and its heads are still fetched.
func TestFetchForks_forkThatIsAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir := initWorkspace(t)
	mustGit(t, dir, "branch", "feature")
	mustGit(t, dir, "checkout", "-q", "-b", "gitmsg/social")
	datedCommit(t, dir, "pushed post", time.Now().Add(-2*time.Minute))
	mustGit(t, dir, "update-ref", "refs/gitmsg/core/declines/abc", "HEAD")
	bare := pushToBare(t, dir, true)
	mustGit(t, dir, "push", "-q", "origin", "refs/gitmsg/core/declines/abc")
	mustGit(t, dir, "fetch", "-q", "origin")
	unpushed := datedCommit(t, dir, "unpushed post", time.Now().Add(-time.Minute))
	syncLocal(t, dir)
	fork := gitmsg.ReadWorkspace(dir).RepoURL
	ws := workspaceWithForks(t, []string{bare})
	cacheDir := t.TempDir()
	stats := FetchForks(ws, cacheDir, nil, map[protocol.RepoID][]string{fork: {"feature"}}, false)
	if len(stats.Errors) != 0 || stats.Clones[fork] != gitmsg.ReadWorkspace(dir).CommonDir {
		t.Fatalf("FetchForks() = %+v, want the clone of %s", stats, fork)
	}
	if isStale(t, string(fork), unpushed) {
		t.Error("the fork fetch marked the unpushed commit of the clone stale")
	}
	if row, err := cache.GetRepository(fork); err != nil || row.Branch != "*" || row.StoragePath != dir {
		t.Errorf("repository row = %+v, %v, want the clone %s on *", row, err, dir)
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		t.Fatal(err)
	}
	refs := strings.Fields(mustGit(t, forkDir, "for-each-ref", "--format=%(refname)"))
	hash := URLHash(fork)
	for _, ref := range []string{ForkDataRefPrefix + hash + "/gitmsg/social", ForkDataRefPrefix + hash + "/declines/abc", ForkCodeRefPrefix + hash + "/feature"} {
		if !slices.Contains(refs, ref) {
			t.Errorf("the fork repository has no %s: %v", ref, refs)
		}
	}
}

// TestFetchForks_firstSyncOfTheCloneDuringTheFetch: a fork clone that syncs for the first time while the fork pass writes its rows has its rows live after its next sync, because the pass empties the gate after its last write.
func TestFetchForks_firstSyncOfTheCloneDuringTheFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	dir := initWorkspace(t)
	mustGit(t, dir, "checkout", "-q", "-b", "gitmsg/social")
	datedCommit(t, dir, "pushed post", time.Now().Add(-2*time.Minute))
	bare := pushToBare(t, dir, true)
	mustGit(t, dir, "fetch", "-q", "origin")
	unpushed := datedCommit(t, dir, "unpushed post", time.Now().Add(-time.Minute))
	fork := gitmsg.ReadWorkspace(dir).RepoURL
	cacheDir := t.TempDir()
	restore := syncDuringGit(t, cacheDir, "log", dir)
	stats := FetchForks(workspaceWithForks(t, []string{bare}), cacheDir, nil, nil, false)
	restore()
	if len(stats.Errors) != 0 {
		t.Fatalf("FetchForks() = %+v", stats)
	}
	if gate, _ := cache.GetSyncTip(workspaceTipKey(fork)); gate != "" {
		t.Errorf("the gate after the fork pass = %q, want empty", gate)
	}
	syncLocal(t, dir)
	if isStale(t, string(fork), unpushed) {
		t.Error("the next sync of the clone did not make its rows live")
	}
}
