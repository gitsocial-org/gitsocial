// wait_test.go - Tests for the record of the remotes that did not answer a fetch
package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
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

// TestFetch_noFactWhenNoRemoteAnswers: a fetch in which no remote answers records nothing, and a fetch in which a member, the origin or a fork alone answers records each remote that failed, at the time of the value that it returns.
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

	withForks := waitWorkspace(t)
	for _, fork := range []string{absent, bareWithCommit(t)} {
		if err := gitmsg.AddFork(withForks, fork); err != nil {
			t.Fatal(err)
		}
	}
	_, _, forkStats := Fetch(gitmsg.ReadWorkspace(withForks), cacheDir, FetchOptions{})
	if fact := noAnswerFacts(t)[id]; fact.Count != 1 || fact.Error != forkStats.Unanswered[id] {
		t.Errorf("fact with a fork that answers = %+v, want one with the error of the fork", fact)
	}
}

// TestFetch_oneRecordForAnIdentity: a repository that fails as two members and as a fork gets one record in a fetch, and a repository that answers as a fork gets none for its failure as a member.
func TestFetch_oneRecordForAnIdentity(t *testing.T) {
	dir, cacheDir := waitWorkspace(t), t.TempDir()
	mustGitIn(t, dir, "remote", "add", "origin", bareWithCommit(t))
	absent := filepath.Join(t.TempDir(), "absent")
	id := protocol.NormalizeURL(absent)
	follow(t, dir, "team", absent, "main")
	follow(t, dir, "other", absent, "next")
	if err := gitmsg.AddFork(dir, absent); err != nil {
		t.Fatal(err)
	}
	// git adds one .git to a path, so the identity with no .git finds no directory, and the address does.
	source := filepath.Join(t.TempDir(), "both.git.git")
	if err := os.Rename(bareWithCommit(t), source); err != nil {
		t.Fatal(err)
	}
	both := protocol.NormalizeURL("file://" + source)
	follow(t, dir, "other", string(both), "main")
	if err := gitmsg.AddFork(dir, "file://"+source); err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		if _, res, forkStats := Fetch(gitmsg.ReadWorkspace(dir), cacheDir, FetchOptions{}); len(res.Data.Errors) != 3 || res.Data.Unanswered[both] == "" || len(forkStats.Errors) != 1 {
			t.Fatalf("Fetch() = %+v, %+v, want the errors of three members and of one fork", res, forkStats)
		}
		if facts := noAnswerFacts(t); len(facts) != 1 || facts[id].Count != run {
			t.Errorf("facts after fetch %d = %+v, want the one of %s with count %d", run, facts, id, run)
		}
	}
}

// TestFetch_noRecordForAForkThatAnsweredBeforeTheRepair: a fork that answers, and then fails in the pass after a repair of the fork repository, loses its fact and gets no record.
func TestFetch_noRecordForAForkThatAnsweredBeforeTheRepair(t *testing.T) {
	dir := waitWorkspace(t)
	first, broken := bareWithCommit(t), bareWithCommit(t)
	for _, fork := range []string{first, broken} {
		if err := gitmsg.AddFork(dir, fork); err != nil {
			t.Fatal(err)
		}
	}
	id := protocol.NormalizeURL(first)
	if err := cache.RecordNoAnswer(id, "gone", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	fetches := map[string]int{}
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if args[0] == "fetch" {
			mu.Lock()
			fetches[args[1]]++
			count := fetches[args[1]]
			mu.Unlock()
			if args[1] == "remote-"+fetch.URLHash(protocol.NormalizeURL(broken)) && count == 1 {
				return &git.ExecResult{}, errors.New("fatal: bad object " + strings.Repeat("0", 40))
			}
			if args[1] == "remote-"+fetch.URLHash(id) && count == 2 {
				return &git.ExecResult{}, errors.New("fatal: no answer")
			}
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	_, _, forkStats := Fetch(gitmsg.ReadWorkspace(dir), t.TempDir(), FetchOptions{})
	restore()
	if len(forkStats.Errors) != 1 || forkStats.Errors[0].Repository != id {
		t.Fatalf("fork stats = %+v, want the error of %s after the repair", forkStats, id)
	}
	if facts := noAnswerFacts(t); len(facts) != 0 {
		t.Errorf("facts = %+v, want none", facts)
	}
}

// TestFetchForks_headsOnlyOfAForkThatAnswered: the fetch of the missing heads asks a fork that answered in the fork pass, and starts no process for a fork that failed or waited in it.
func TestFetchForks_headsOnlyOfAForkThatAnswered(t *testing.T) {
	dir, cacheDir := waitWorkspace(t), t.TempDir()
	origin := bareWithCommit(t)
	mustGitIn(t, dir, "remote", "add", "origin", origin)
	forkOrigin := filepath.Join(t.TempDir(), "fork")
	mustGitIn(t, t.TempDir(), "clone", "-q", "--bare", origin, forkOrigin)
	bob := cloneAs(t, forkOrigin, "bob")
	mustGitIn(t, bob, "checkout", "-q", "-b", "feature")
	mustGitIn(t, bob, "commit", "-q", "--allow-empty", "-m", "feature work")
	mustGitIn(t, bob, "push", "-q", "origin", "feature")
	base := string(protocol.NormalizeURL(origin) + "#branch:main")
	if created := review.CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", review.CreatePROptions{Base: base, Head: "feature"}); !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	mustGitIn(t, bob, "push", "-q", "origin", "gitmsg/review")
	if err := gitmsg.AddFork(dir, forkOrigin); err != nil {
		t.Fatal(err)
	}
	// The cache of the author holds the pull request, so the first pass starts from a new cache.
	testutil.OpenTempCache(t, "")
	headFetches := func(noWait bool, cacheDir string) int {
		count := 0
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			command := strings.Join(args, " ")
			if args[0] == "fetch" && strings.Contains(command, fetch.ForkCodeRefPrefix) && !strings.Contains(command, fetch.ForkDataRefPrefix) {
				count++
			}
			return git.DefaultExec(ctx, workdir, args)
		})
		defer restore()
		FetchForks(gitmsg.ReadWorkspace(dir), cacheDir, noWait)
		return count
	}
	if got := headFetches(false, cacheDir); got != 1 {
		t.Errorf("head fetches of a fork that answered = %d, want 1", got)
	}
	if err := os.RemoveAll(forkOrigin); err != nil {
		t.Fatal(err)
	}
	if got := headFetches(false, t.TempDir()); got != 0 {
		t.Errorf("head fetches of a fork that failed = %d, want 0", got)
	}
	fork := protocol.NormalizeURL(forkOrigin)
	for _, age := range []time.Duration{48 * time.Hour, time.Hour} {
		if err := cache.RecordNoAnswer(fork, "gone", time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if got := headFetches(false, t.TempDir()); got != 0 {
		t.Errorf("head fetches of a fork that waits = %d, want 0", got)
	}
	if got := headFetches(true, t.TempDir()); got != 0 {
		t.Errorf("head fetches of a fork that failed with noWait = %d, want 0", got)
	}
}
