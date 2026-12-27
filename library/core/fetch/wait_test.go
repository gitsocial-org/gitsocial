// wait_test.go - Tests for the wait of a fetch for a remote that does not answer
package fetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// waitTestNow is the time of each command of these tests.
var waitTestNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// waitWorkspace opens a new cache and returns a workspace with no origin at waitTestNow.
func waitWorkspace(t *testing.T) gitmsg.Workspace {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	testutil.OpenTempCache(t, sharedCacheDir)
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	ws.Now = waitTestNow
	return ws
}

// absentRemote returns the identity of a directory that does not exist.
func absentRemote(t *testing.T) protocol.RepoID {
	t.Helper()
	return protocol.NormalizeURL(filepath.Join(t.TempDir(), "absent"))
}

// storeFact stores a fact with its first and its last failure at two ages before waitTestNow; two equal ages are one failure.
func storeFact(t *testing.T, repo protocol.RepoID, since, last time.Duration) {
	t.Helper()
	for _, age := range slices.Compact([]time.Duration{since, last}) {
		if err := cache.RecordNoAnswer(repo, "gone", waitTestNow.Add(-age)); err != nil {
			t.Fatalf("RecordNoAnswer() error = %v", err)
		}
	}
}

// storedFacts returns the facts of the cache.
func storedFacts(t *testing.T) map[protocol.RepoID]cache.NoAnswer {
	t.Helper()
	facts, err := cache.GetNoAnswers()
	if err != nil {
		t.Fatalf("GetNoAnswers() error = %v", err)
	}
	return facts
}

// members gives each identity as a list member on gitmsg/social, with the identity as its address.
func members(repos ...protocol.RepoID) []RepoInfo {
	out := make([]RepoInfo, 0, len(repos))
	for _, repo := range repos {
		out = append(out, RepoInfo{URL: repo, Address: protocol.Address(repo), Branch: "gitmsg/social"})
	}
	return out
}

// memberPass runs the member pass and returns its stats.
func memberPass(t *testing.T, ws gitmsg.Workspace, cacheDir string, opts *Options, repos ...protocol.RepoID) Stats {
	t.Helper()
	_, res := FetchAll(ws, cacheDir, opts, members(repos...), nil, nil)
	if !res.Success {
		t.Fatalf("FetchAll() = %+v", res.Error)
	}
	return res.Data
}

// withForks returns the workspace with each identity as a registered fork, with the identity as its address.
func withForks(ws gitmsg.Workspace, repos ...protocol.RepoID) gitmsg.Workspace {
	ws.Forks, ws.ForkAddresses = repos, map[protocol.RepoID]protocol.Address{}
	for _, repo := range repos {
		ws.ForkAddresses[repo] = protocol.Address(repo)
	}
	return ws
}

// gitCallsDuring returns the git commands that run through the executor during fn.
func gitCallsDuring(fn func()) []string {
	var calls []string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls = append(calls, strings.Join(args, " "))
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	fn()
	return calls
}

// waitCases are the ages of a fact, and whether a fetch asks the remote.
var waitCases = []struct {
	name        string
	since, last time.Duration
	asks        bool
}{
	{"one failure at 09:00, a fetch at 11:00", 2 * time.Hour, 2 * time.Hour, true},
	{"one failure 31 days ago", 31 * 24 * time.Hour, 31 * 24 * time.Hour, true},
	{"failures that span 59 minutes, a fetch 2 hours after the last", 2*time.Hour + 59*time.Minute, 2 * time.Hour, true},
	{"failures that span one hour", time.Hour, 0, false},
	{"a day after the first try, 23 hours after the last", 47 * time.Hour, 23 * time.Hour, false},
	{"24 hours after the last", 48 * time.Hour, 24 * time.Hour, true},
	{"30 days, 24 hours after the last", 30 * 24 * time.Hour, 24 * time.Hour, true},
	{"over 30 days, 6 days after the last", 31 * 24 * time.Hour, 6 * 24 * time.Hour, false},
	{"over 30 days, 7 days after the last", 38 * 24 * time.Hour, 7 * 24 * time.Hour, true},
}

// TestFetch_waitsByTime: a fetch asks a remote while its failures span under one hour, so one failure starts no wait, then 24 hours after the last try, and 7 days after it when the first failure is over 30 days old; NoWait asks each.
func TestFetch_waitsByTime(t *testing.T) {
	ws := waitWorkspace(t)
	if stats := memberPass(t, ws, t.TempDir(), nil, absentRemote(t)); len(stats.Errors) != 1 || len(stats.Waiting) != 0 {
		t.Errorf("with no fact = %+v, want one error and no wait", stats)
	}
	for _, c := range waitCases {
		repo := absentRemote(t)
		storeFact(t, repo, c.since, c.last)
		stats := memberPass(t, ws, t.TempDir(), nil, repo)
		if _, waits := stats.Waiting[repo]; waits == c.asks || (len(stats.Errors) == 1) != c.asks {
			t.Errorf("%s: %+v, want asks = %v", c.name, stats, c.asks)
		}
		if stats := memberPass(t, ws, t.TempDir(), &Options{NoWait: true}, repo); len(stats.Waiting) != 0 || len(stats.Errors) != 1 {
			t.Errorf("%s with NoWait: %+v, want one error and no wait", c.name, stats)
		}
		stats = FetchForks(withForks(ws, repo), t.TempDir(), nil, nil, false)
		if _, waits := stats.Waiting[repo]; waits == c.asks || (len(stats.Errors) == 1) != c.asks {
			t.Errorf("%s as a fork: %+v, want asks = %v", c.name, stats, c.asks)
		}
		if stats := FetchForks(withForks(ws, repo), t.TempDir(), nil, nil, true); len(stats.Waiting) != 0 || len(stats.Errors) != 1 {
			t.Errorf("%s as a fork with noWait: %+v, want one error and no wait", c.name, stats)
		}
	}
}

// TestFetch_onlyATransferFailureCounts: the failed transfer of a first fetch, of a later fetch and of a shallow store and of a fork is a failure of the remote; a store that cannot be made or read, a missing object of the fork store and a remote that cannot be set are none.
func TestFetch_onlyATransferFailureCounts(t *testing.T) {
	ws := waitWorkspace(t)
	absent := absentRemote(t)
	stats := memberPass(t, ws, t.TempDir(), nil, absent)
	if text := stats.Unanswered[absent]; text == "" || strings.Contains(text, "\n") || text != stats.Errors[0].Error {
		t.Errorf("first fetch = %+v, want the one line of the error in Unanswered", stats)
	}

	cacheDir := t.TempDir()
	src, storageDir := storeWithUnreadCommit(t, cacheDir)
	later := protocol.RepoID(src)
	if stats := memberPass(t, ws, cacheDir, nil, later); stats.Unanswered[later] == "" {
		t.Errorf("later fetch = %+v, want %s in Unanswered", stats, later)
	}
	tip := mustGit(t, storageDir, "rev-parse", "refs/heads/gitmsg/social")
	if err := os.WriteFile(filepath.Join(storageDir, "shallow"), []byte(tip+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if stats := memberPass(t, ws, cacheDir, nil, later); stats.Unanswered[later] == "" || !strings.Contains(stats.Errors[0].Error, "fetch shallow store") {
		t.Errorf("fetch of a shallow store = %+v, want %s in Unanswered", stats, later)
	}

	if err := os.RemoveAll(filepath.Join(storageDir, "objects")); err != nil {
		t.Fatal(err)
	}
	if stats := memberPass(t, ws, cacheDir, nil, later); len(stats.Errors) != 1 || len(stats.Unanswered) != 0 {
		t.Errorf("a store that cannot be read = %+v, want one error and none in Unanswered", stats)
	}
	noStore := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(noStore, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if stats := memberPass(t, ws, noStore, nil, absent); len(stats.Errors) != 1 || len(stats.Unanswered) != 0 {
		t.Errorf("a store that cannot be made = %+v, want one error and none in Unanswered", stats)
	}

	forks := withForks(ws, absent)
	if stats := FetchForks(forks, t.TempDir(), nil, nil, false); stats.Unanswered[absent] == "" || stats.Unanswered[absent] != stats.Errors[0].Error {
		t.Errorf("fork fetch = %+v, want the error in Unanswered", stats)
	}
	if stats := FetchForks(forks, noStore, nil, nil, false); len(stats.Errors) != 1 || len(stats.Unanswered) != 0 {
		t.Errorf("a fork store that cannot be made = %+v, want one error and none in Unanswered", stats)
	}
	for name, command := range map[string]string{"a missing object of the fork store": "fetch", "a remote that cannot be set": "remote"} {
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			if args[0] == command {
				return &git.ExecResult{}, errors.New("fatal: bad object " + strings.Repeat("0", 40))
			}
			return git.DefaultExec(ctx, workdir, args)
		})
		stats := FetchForks(forks, t.TempDir(), nil, nil, false)
		restore()
		if len(stats.Errors) != 1 || len(stats.Unanswered) != 0 {
			t.Errorf("%s = %+v, want one error and none in Unanswered", name, stats)
		}
	}
}

// TestFetch_answerClearsTheFact: a remote that answers after its wait has no fact, and the fact of a remote that fails stays.
func TestFetch_answerClearsTheFact(t *testing.T) {
	ws := waitWorkspace(t)
	live, dead := protocol.RepoID(monthlySource(t)), absentRemote(t)
	for _, repo := range []protocol.RepoID{live, dead} {
		storeFact(t, repo, 48*time.Hour, 25*time.Hour)
	}
	memberPass(t, ws, t.TempDir(), nil, live, dead)
	if facts := storedFacts(t); len(facts) != 1 || facts[dead].Count != 2 {
		t.Errorf("facts after the member pass = %+v, want the unchanged one of %s", facts, dead)
	}
	storeFact(t, live, 48*time.Hour, 25*time.Hour)
	FetchForks(withForks(ws, live, dead), t.TempDir(), nil, nil, false)
	if facts := storedFacts(t); len(facts) != 1 || facts[dead].Count != 2 {
		t.Errorf("facts after the fork pass = %+v, want the unchanged one of %s", facts, dead)
	}
}

// TestFetch_waitingMemberChangesNothing: a member that waits starts no git process, makes no store, runs no hook and changes no row, no gate and no fact; the identity pass runs on its store; a member with a clone is read from the clone and does not wait.
func TestFetch_waitingMemberChangesNothing(t *testing.T) {
	ws := waitWorkspace(t)
	cacheDir := t.TempDir()
	src := monthlySource(t)
	stored, noStore := protocol.RepoID(src), absentRemote(t)
	memberPass(t, ws, cacheDir, nil, stored)
	storageDir := storage.GetStorageDir(cacheDir, stored)
	mustGit(t, storageDir, "update-ref", "-d", "refs/heads/gitmsg/social")
	if err := cache.SetSyncTip(workspaceTipKey(stored), "gate"); err != nil {
		t.Fatal(err)
	}
	row, err := cache.GetRepository(stored)
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []protocol.RepoID{stored, noStore} {
		storeFact(t, repo, 48*time.Hour, time.Hour)
	}
	facts := storedFacts(t)
	hooks := 0
	var res Result
	calls := gitCallsDuring(func() {
		_, res = FetchAll(ws, cacheDir, nil, members(stored, noStore), nil, []PostFetchHook{func(gitmsg.Workspace, string, protocol.RepoID, string) { hooks++ }})
	})
	if len(res.Data.Waiting) != 2 || res.Data.Waiting[stored] != facts[stored] || len(res.Data.Errors) != 0 || res.Data.Repositories != 0 {
		t.Fatalf("FetchAll() = %+v, want the two members in Waiting", res.Data)
	}
	if len(calls) != 0 || hooks != 0 {
		t.Errorf("git commands = %q, hooks = %d, want none", calls, hooks)
	}
	if _, err := os.Stat(storage.GetStorageDir(cacheDir, noStore)); !os.IsNotExist(err) {
		t.Errorf("a store of the member that waits exists: %v", err)
	}
	if live, stale := liveAndStale(t, src); live != 5 || stale != 0 {
		t.Errorf("live = %d stale = %d, want 5 and 0", live, stale)
	}
	if gate, _ := cache.GetSyncTip(workspaceTipKey(stored)); gate != "gate" {
		t.Errorf("gate = %q, want the one before the fetch", gate)
	}
	if after, err := cache.GetRepository(stored); err != nil || *after != *row {
		t.Errorf("repository row = %+v, %v, want %+v", after, err, row)
	}
	if after := storedFacts(t); after[stored] != facts[stored] || after[noStore] != facts[noStore] {
		t.Errorf("facts = %+v, want %+v", after, facts)
	}
}

// TestFetch_waitingMemberRunsTheIdentityPass: a member that waits gets the binding of a pair of its store when the forge answers.
func TestFetch_waitingMemberRunsTheIdentityPass(t *testing.T) {
	ws := waitWorkspace(t)
	f := passHost(t)
	bare, key := signedSource(t)
	repo := protocol.RepoID("https://" + f.host + "/team/repo")
	member := []RepoInfo{{URL: repo, Address: protocol.Address(bare), Branch: "main"}}
	cacheDir := t.TempDir()
	FetchAll(ws, cacheDir, nil, member, nil, nil)
	if identity.IsVerified(key, "signer@example.test") {
		t.Fatal("precondition: a binding after a fetch with no answer of the forge")
	}
	ageNoAnswer(t, f.host)
	f.answer()
	storeFact(t, repo, 48*time.Hour, time.Hour)
	if _, res := FetchAll(ws, cacheDir, nil, member, nil, nil); len(res.Data.Waiting) != 1 {
		t.Fatalf("FetchAll() = %+v, want the member in Waiting", res.Data)
	}
	if !identity.IsVerified(key, "signer@example.test") {
		t.Error("the pair has no binding after the fetch of a member that waits")
	}
}

// TestFetch_waitingForkGetsNoProcess: a fork that waits gets no remote in the fork repository and no git process, also in the second pass after a repair of the fork repository.
func TestFetch_waitingForkGetsNoProcess(t *testing.T) {
	ws := waitWorkspace(t)
	live, waiting := protocol.RepoID(forkSource(t, "live", 1)), absentRemote(t)
	storeFact(t, waiting, 48*time.Hour, time.Hour)
	for _, repairs := range []bool{false, true} {
		if err := cache.ResetRepositoryData(live); err != nil {
			t.Fatal(err)
		}
		cacheDir := t.TempDir()
		fetches := 0
		var calls []string
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			calls = append(calls, strings.Join(args, " "))
			if args[0] == "fetch" {
				if fetches++; repairs && fetches == 1 {
					return &git.ExecResult{}, errors.New("fatal: bad object " + strings.Repeat("0", 40))
				}
			}
			return git.DefaultExec(ctx, workdir, args)
		})
		stats := FetchForks(withForks(ws, live, waiting), cacheDir, nil, nil, false)
		restore()
		if len(stats.Errors) != 0 || stats.Repositories != 2 || stats.Items == 0 || len(stats.Waiting) != 1 || stats.Waiting[waiting].Count != 2 {
			t.Errorf("repairs = %v: FetchForks() = %+v, want the items of %s and %s in Waiting", repairs, stats, live, waiting)
		}
		if repairs && fetches != 2 {
			t.Errorf("fetches = %d, want the one before the repair and the one after it", fetches)
		}
		for _, call := range calls {
			if strings.Contains(call, URLHash(waiting)) || strings.Contains(call, string(waiting)) {
				t.Errorf("repairs = %v: git %s, want no process for a fork that waits", repairs, call)
			}
		}
	}
}

// TestFetchForks_answerBeforeTheRepairStays: a fork that answered before the repair of the fork repository and fails in the transfer after it is in Answered alone and has no fact, a fork that failed in the transfer before the repair alone is in Unanswered, and the errors are those of the pass after the repair.
func TestFetchForks_answerBeforeTheRepairStays(t *testing.T) {
	ws := waitWorkspace(t)
	first, broken, failed := protocol.RepoID(forkSource(t, "first", 1)), protocol.RepoID(forkSource(t, "broken", 1)), protocol.RepoID(forkSource(t, "failed", 1))
	storeFact(t, first, 48*time.Hour, 25*time.Hour)
	badObject, noAnswer := errors.New("fatal: bad object "+strings.Repeat("0", 40)), errors.New("fatal: no answer")
	results := map[string][]error{URLHash(first): {nil, noAnswer}, URLHash(broken): {badObject, nil}, URLHash(failed): {noAnswer, badObject}}
	var mu sync.Mutex
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if args[0] == "fetch" {
			mu.Lock()
			hash := strings.TrimPrefix(args[1], "remote-")
			err := results[hash][0]
			results[hash] = results[hash][1:]
			mu.Unlock()
			if err != nil {
				return &git.ExecResult{}, err
			}
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	stats := FetchForks(withForks(ws, first, broken, failed), t.TempDir(), nil, nil, false)
	restore()
	want := []protocol.RepoID{first, broken}
	slices.Sort(want)
	slices.Sort(stats.Answered)
	if !slices.Equal(stats.Answered, want) || len(stats.Unanswered) != 1 || stats.Unanswered[failed] == "" {
		t.Errorf("Answered = %v, Unanswered = %v, want %v and %s", stats.Answered, stats.Unanswered, want, failed)
	}
	if len(stats.Errors) != 2 {
		t.Errorf("Errors = %+v, want the two of the pass after the repair", stats.Errors)
	}
	if facts := storedFacts(t); len(facts) != 0 {
		t.Errorf("facts = %+v, want none", facts)
	}
}

// TestFetch_statsNameEachRemote: each pass names each remote that answered, each whose transfer failed and each that waited; the origin is in the member pass, a member that is a clone of the cache is in none of the three, and a fork that is a clone answered.
func TestFetch_statsNameEachRemote(t *testing.T) {
	ws := waitWorkspace(t)
	_, cloneBare, clone, _ := syncedClone(t)
	pushToBare(t, ws.Dir, false)
	ws = gitmsg.ReadWorkspace(ws.Dir)
	live, dead, waiting := protocol.RepoID(monthlySource(t)), absentRemote(t), absentRemote(t)
	// The value of a workspace with an origin has the time of the clock after the state refs.
	for repo, last := range map[protocol.RepoID]time.Time{waiting: time.Now().Add(-time.Hour), clone: time.Now().Add(-time.Hour)} {
		for _, at := range []time.Time{last.Add(-time.Hour), last} {
			if err := cache.RecordNoAnswer(repo, "gone", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	repos := append(members(live, dead, waiting), RepoInfo{URL: clone, Address: protocol.Address(cloneBare), Branch: "*"})
	_, res := FetchAll(ws, t.TempDir(), nil, repos, nil, nil)
	stats := res.Data
	slices.Sort(stats.Answered)
	want := []protocol.RepoID{ws.RepoURL, live}
	slices.Sort(want)
	if !slices.Equal(stats.Answered, want) {
		t.Errorf("Answered = %v, want %v", stats.Answered, want)
	}
	if len(stats.Unanswered) != 1 || stats.Unanswered[dead] == "" {
		t.Errorf("Unanswered = %v, want %s", stats.Unanswered, dead)
	}
	if len(stats.Waiting) != 1 || stats.Waiting[waiting].Count != 2 {
		t.Errorf("Waiting = %v, want %s", stats.Waiting, waiting)
	}
	if len(stats.Clones) != 1 || stats.Clones[clone] == "" {
		t.Errorf("Clones = %v, want %s", stats.Clones, clone)
	}

	if err := cache.ClearNoAnswer(clone); err != nil {
		t.Fatal(err)
	}
	forks := withForks(ws, live, dead, waiting, clone)
	forks.ForkAddresses[clone] = protocol.Address(cloneBare)
	stats = FetchForks(forks, t.TempDir(), nil, nil, false)
	slices.Sort(stats.Answered)
	want = []protocol.RepoID{live, clone}
	slices.Sort(want)
	if !slices.Equal(stats.Answered, want) || len(stats.Unanswered) != 1 || stats.Unanswered[dead] == "" || len(stats.Waiting) != 1 || stats.Waiting[waiting].Count != 2 || stats.Clones[clone] == "" {
		t.Errorf("FetchForks() = %+v, want %v answered, %s unanswered and %s waiting", stats, want, dead, waiting)
	}
}

// TestFetchRepository_asksAWaitingRemote: the fetch of one repository asks a remote that waits; a failure leaves the fact as it is and makes none, and an answer deletes it.
func TestFetchRepository_asksAWaitingRemote(t *testing.T) {
	ws := waitWorkspace(t)
	cacheDir := t.TempDir()
	src := filepath.Join(t.TempDir(), "source")
	repo := protocol.RepoID(src)
	if res := FetchRepository(ws, cacheDir, protocol.Address(src), "gitmsg/social", nil, nil); res.Success {
		t.Fatalf("FetchRepository() of an absent remote = %+v, want an error", res.Data)
	}
	if facts := storedFacts(t); len(facts) != 0 {
		t.Errorf("facts after a failure = %+v, want none", facts)
	}
	storeFact(t, repo, 48*time.Hour, time.Hour)
	if res := FetchRepository(ws, cacheDir, protocol.Address(src), "gitmsg/social", nil, nil); res.Success {
		t.Fatalf("FetchRepository() of an absent remote = %+v, want an error", res.Data)
	}
	if fact := storedFacts(t)[repo]; fact.Count != 2 {
		t.Errorf("fact after a failure = %+v, want it unchanged", fact)
	}
	if err := os.Rename(monthlySource(t), src); err != nil {
		t.Fatal(err)
	}
	if res := FetchRepository(ws, cacheDir, protocol.Address(src), "gitmsg/social", nil, nil); !res.Success || res.Data.Repositories != 1 {
		t.Fatalf("FetchRepository() = %+v, want an answer", res)
	}
	if facts := storedFacts(t); len(facts) != 0 {
		t.Errorf("facts after an answer = %+v, want none", facts)
	}
}

// TestNoAnswers_onlyOfRegistrations: a pass names only the fact of a repository that it has as a member or a fork, and the fact of another repository stays.
func TestNoAnswers_onlyOfRegistrations(t *testing.T) {
	ws := waitWorkspace(t)
	registered, removed := absentRemote(t), absentRemote(t)
	for _, repo := range []protocol.RepoID{registered, removed} {
		storeFact(t, repo, 48*time.Hour, time.Hour)
	}
	if stats := memberPass(t, ws, t.TempDir(), nil, registered); len(stats.Waiting) != 1 || stats.Waiting[registered].Count != 2 {
		t.Errorf("Waiting of the member pass = %+v, want %s alone", stats.Waiting, registered)
	}
	if stats := FetchForks(withForks(ws, registered), t.TempDir(), nil, nil, false); len(stats.Waiting) != 1 || stats.Waiting[registered].Count != 2 {
		t.Errorf("Waiting of the fork pass = %+v, want %s alone", stats.Waiting, registered)
	}
	if facts := storedFacts(t); len(facts) != 2 {
		t.Errorf("facts = %+v, want the two", facts)
	}
}
