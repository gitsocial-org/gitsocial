// wait_test.go - Tests for the record of the remotes that did not answer a fetch
package client

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// waitWorkspace makes a workspace with one commit and no origin, in a new cache.
func waitWorkspace(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("real git")
	}
	testutil.OpenTempCache(t, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	template := testutil.Must(testutil.NewRepoTemplate())
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	return testutil.CopyRepo(t, template)
}

// follow adds a member at the branch to a list of the workspace, and makes the list when it does not exist.
func follow(t *testing.T, dir, list, address, branch string) {
	t.Helper()
	ws := gitmsg.ReadWorkspace(dir)
	if r := social.GetList(ws, list); !r.Success || r.Data == nil {
		if r := social.CreateList(ws, list, list); !r.Success {
			t.Fatal(r.Error.Message)
		}
	}
	if r, _ := social.AddRepositoryToList(ws, list, address, branch, false); !r.Success {
		t.Fatal(r.Error.Message)
	}
}

// bareWithCommit makes a bare repository with one commit on main.
func bareWithCommit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustGitIn(t, dir, "init", "-q", "--bare", "--initial-branch=main")
	mustGitIn(t, dir, "config", "user.name", "Ada")
	mustGitIn(t, dir, "config", "user.email", "ada@example.com")
	if _, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "main", Message: "first", Signing: git.Unsigned}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// noAnswerFacts returns the facts of the cache.
func noAnswerFacts(t *testing.T) map[protocol.RepoID]cache.NoAnswer {
	t.Helper()
	facts, err := cache.GetNoAnswers()
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

// TestFetch_noFactWhenNoRemoteAnswers: a fetch in which no remote answers records nothing, and a fetch in which a member or the origin alone answers records each remote that failed, at the time of the value that it returns.
func TestFetch_noFactWhenNoRemoteAnswers(t *testing.T) {
	dir, cacheDir := waitWorkspace(t), t.TempDir()
	absent := filepath.Join(t.TempDir(), "absent")
	id := protocol.NormalizeURL(absent)
	follow(t, dir, "team", absent, "main")
	if _, res, _ := Fetch(gitmsg.ReadWorkspace(dir), cacheDir, FetchOptions{}); len(res.Data.Errors) != 1 {
		t.Fatalf("Fetch() = %+v, want one error", res)
	}
	if facts := noAnswerFacts(t); len(facts) != 0 {
		t.Errorf("facts with no answer = %+v, want none", facts)
	}
	follow(t, dir, "team", bareWithCommit(t), "main")
	after, res, _ := Fetch(gitmsg.ReadWorkspace(dir), cacheDir, FetchOptions{})
	if fact := noAnswerFacts(t)[id]; fact.Count != 1 || !fact.Since.Equal(after.Now) || !fact.Last.Equal(after.Now) || fact.Error != res.Data.Unanswered[id] {
		t.Errorf("fact with a member that answers = %+v, want one of %v", fact, after.Now)
	}

	withOrigin := waitWorkspace(t)
	mustGitIn(t, withOrigin, "remote", "add", "origin", bareWithCommit(t))
	follow(t, withOrigin, "team", absent, "main")
	after, _, _ = Fetch(gitmsg.ReadWorkspace(withOrigin), cacheDir, FetchOptions{})
	if fact := noAnswerFacts(t)[id]; fact.Count != 1 || !fact.Since.Equal(after.Now) {
		t.Errorf("fact with an origin that answers = %+v, want one of %v", fact, after.Now)
	}
}

// TestFetch_oneRecordForAnIdentity: a repository that fails as two members gets one record in a fetch.
func TestFetch_oneRecordForAnIdentity(t *testing.T) {
	dir, cacheDir := waitWorkspace(t), t.TempDir()
	mustGitIn(t, dir, "remote", "add", "origin", bareWithCommit(t))
	absent := filepath.Join(t.TempDir(), "absent")
	id := protocol.NormalizeURL(absent)
	follow(t, dir, "team", absent, "main")
	follow(t, dir, "other", absent, "next")
	for run := 1; run <= 2; run++ {
		if _, res, _ := Fetch(gitmsg.ReadWorkspace(dir), cacheDir, FetchOptions{}); len(res.Data.Errors) != 2 {
			t.Fatalf("Fetch() = %+v, want the errors of the two members", res)
		}
		if fact := noAnswerFacts(t)[id]; fact.Count != run {
			t.Errorf("fact after fetch %d = %+v, want count %d", run, fact, run)
		}
	}
}
