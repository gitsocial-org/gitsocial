// sessions_test.go - Session/tier lifecycle tests: gc-by-age, push/fetch, tier sync
package memo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

func TestGCSessionsOlderThan_deletesOnlyStale(t *testing.T) {
	setupTestDB(t)
	freshHome(t)

	if res := InitSession(gitmsg.Workspace{}, "gc-old"); !res.Success {
		t.Fatalf("InitSession old: %s", res.Error.Message)
	}
	if res := InitSession(gitmsg.Workspace{}, "gc-fresh"); !res.Success {
		t.Fatalf("InitSession fresh: %s", res.Error.Message)
	}
	// No commits on either session, so last-used falls back to dir mtime.
	oldPath, err := SessionRepoPath("gc-old")
	if err != nil {
		t.Fatalf("SessionRepoPath: %v", err)
	}
	stale := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(oldPath, stale, stale); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	res := GCSessionsOlderThan(gitmsg.Workspace{Now: time.Now()}, 7*24*time.Hour)
	if !res.Success {
		t.Fatalf("GCSessionsOlderThan: %s", res.Error.Message)
	}
	if len(res.Data) != 1 || res.Data[0] != "gc-old" {
		t.Errorf("deleted = %v, want [gc-old]", res.Data)
	}
	if git.BareRepoExists(oldPath) {
		t.Error("stale session repo still exists after gc")
	}
	freshPath, _ := SessionRepoPath("gc-fresh")
	if !git.BareRepoExists(freshPath) {
		t.Error("fresh session repo was deleted by gc")
	}
}

func TestPushSession_errors(t *testing.T) {
	setupTestDB(t)
	freshHome(t)

	if res := PushSession(""); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
		t.Errorf("PushSession(\"\") = %+v, want INVALID_ARGUMENT", res.Error)
	}
	if res := PushSession("no-such-session"); res.Success || res.Error.Code != "NOT_FOUND" {
		t.Errorf("PushSession(missing) = %+v, want NOT_FOUND", res.Error)
	}
	if res := InitSession(gitmsg.Workspace{}, "push-no-remote"); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	if res := PushSession("push-no-remote"); res.Success || res.Error.Code != "NO_REMOTE" {
		t.Errorf("PushSession(no remote) = %+v, want NO_REMOTE", res.Error)
	}
}

func TestFetchSession_errors(t *testing.T) {
	setupTestDB(t)
	freshHome(t)

	if res := FetchSession(""); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
		t.Errorf("FetchSession(\"\") = %+v, want INVALID_ARGUMENT", res.Error)
	}
	if res := FetchSession("no-such-session"); res.Success || res.Error.Code != "NOT_FOUND" {
		t.Errorf("FetchSession(missing) = %+v, want NOT_FOUND", res.Error)
	}
	if res := InitSession(gitmsg.Workspace{}, "fetch-no-remote"); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	if res := FetchSession("fetch-no-remote"); res.Success || res.Error.Code != "NO_REMOTE" {
		t.Errorf("FetchSession(no remote) = %+v, want NO_REMOTE", res.Error)
	}
}

// TestFetchSession_remoteGone exercises the fetch-failure path: a configured
// remote that no longer exists must surface FETCH_FAILED, not silence.
func TestFetchSession_remoteGone(t *testing.T) {
	setupTestDB(t)
	freshHome(t)

	if res := InitSession(gitmsg.Workspace{}, "fetch-bad-remote"); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	path, err := SessionRepoPath("fetch-bad-remote")
	if err != nil {
		t.Fatalf("SessionRepoPath: %v", err)
	}
	gone := t.TempDir() + "/no-such-remote.git"
	if _, err := git.ExecGit(path, []string{"remote", "add", "origin", gone}); err != nil {
		t.Fatalf("remote add: %v", err)
	}
	if res := FetchSession("fetch-bad-remote"); res.Success || res.Error.Code != "FETCH_FAILED" {
		t.Errorf("FetchSession(remote gone) = %+v, want FETCH_FAILED", res.Error)
	}
}

// TestSessionPushFetch_roundTrip pushes a session memo to a local bare remote
// and fetches it back, covering the push/fetch happy paths without network.
func TestSessionPushFetch_roundTrip(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)

	sessionID := "push-fetch-roundtrip"
	os.Setenv("MEMO_SESSION_ID", sessionID)
	t.Cleanup(func() { os.Setenv("MEMO_SESSION_ID", "memo-test-session") })

	created := CreateMemo(gitmsg.ReadWorkspace(dir), "roundtrip memo", "body", CreateMemoOptions{Tier: TierSession})
	if !created.Success {
		t.Fatalf("CreateMemo: %s", created.Error.Message)
	}

	remote := t.TempDir()
	if _, err := git.ExecGit(remote, []string{"init", "--bare"}); err != nil {
		t.Fatalf("init bare remote: %v", err)
	}
	path, err := SessionRepoPath(sessionID)
	if err != nil {
		t.Fatalf("SessionRepoPath: %v", err)
	}
	if _, err := git.ExecGit(path, []string{"remote", "add", "origin", remote}); err != nil {
		t.Fatalf("remote add: %v", err)
	}

	if res := PushSession(sessionID); !res.Success {
		t.Fatalf("PushSession: %s", res.Error.Message)
	}
	if tip, err := git.ReadRef(remote, MemoBranch); err != nil || tip == "" {
		t.Errorf("remote %s tip missing after push (err %v)", MemoBranch, err)
	}
	if res := FetchSession(sessionID); !res.Success {
		t.Fatalf("FetchSession: %s", res.Error.Message)
	}
}

func TestPersonalPushFetch_notInitialized(t *testing.T) {
	setupTestDB(t)
	freshHome(t)

	if res := PushPersonal(); res.Success || res.Error.Code != "NOT_INITIALIZED" {
		t.Errorf("PushPersonal() = %+v, want NOT_INITIALIZED", res.Error)
	}
	if res := FetchPersonal(); res.Success || res.Error.Code != "NOT_INITIALIZED" {
		t.Errorf("FetchPersonal() = %+v, want NOT_INITIALIZED", res.Error)
	}
}

// TestSyncAllTierReposToCache_syncsSessionRepo verifies the tier sweep indexes
// the session repo and skips the missing personal repo.
func TestSyncAllTierReposToCache_syncsSessionRepo(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)

	sessionID := "tier-sweep-session"
	os.Setenv("MEMO_SESSION_ID", sessionID)
	t.Cleanup(func() { os.Setenv("MEMO_SESSION_ID", "memo-test-session") })

	if r := InitProject(gitmsg.ReadWorkspace(dir)); !r.Success {
		t.Fatalf("InitProject: %s", r.Error.Message)
	}
	if r := CreateMemo(gitmsg.ReadWorkspace(dir), "session memo", "", CreateMemoOptions{Tier: TierSession}); !r.Success {
		t.Fatalf("CreateMemo session: %s", r.Error.Message)
	}

	if err := SyncAllTierReposToCache(gitmsg.ReadWorkspace(dir)); err != nil {
		t.Fatalf("SyncAllTierReposToCache: %v", err)
	}

	path, _ := SessionRepoPath(sessionID)
	sessItems, err := GetMemoItems(gitmsg.Workspace{}, MemoQuery{RepoURL: LocalRepoURL(path), Branch: MemoBranch})
	if err != nil || len(sessItems) == 0 {
		t.Errorf("session memos not in cache after sweep (err %v, n=%d)", err, len(sessItems))
	}
}

func TestFormatAge(t *testing.T) {
	at := time.Date(2020, 1, 15, 12, 0, 0, 0, time.UTC)
	if got := FormatAge(gitmsg.Workspace{Now: at}, time.Time{}); got != "?" {
		t.Errorf("FormatAge(zero) = %q, want ?", got)
	}
	cases := []struct {
		age  time.Duration
		want string
	}{
		{30 * time.Second, "30s"},
		{5 * time.Minute, "5m"},
		{3 * time.Hour, "3h"},
		{49 * time.Hour, "2d"},
	}
	for _, c := range cases {
		if got := FormatAge(gitmsg.Workspace{Now: at}, at.Add(-c.age)); got != c.want {
			t.Errorf("FormatAge(-%v) = %q, want %q", c.age, got, c.want)
		}
	}
}

// TestGCSessionsOlderThan_cutoffOfTheValue: the age of a session counts from ws.Now, not from the clock.
func TestGCSessionsOlderThan_cutoffOfTheValue(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	if res := InitSession(gitmsg.Workspace{}, "gc-value"); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	path, err := SessionRepoPath("gc-value")
	if err != nil {
		t.Fatalf("SessionRepoPath: %v", err)
	}
	stale := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	res := GCSessionsOlderThan(gitmsg.Workspace{Now: stale.Add(24 * time.Hour)}, 7*24*time.Hour)
	if !res.Success || len(res.Data) != 0 || !git.BareRepoExists(path) {
		t.Errorf("GCSessionsOlderThan a day after the last use = %+v, want no session deleted", res)
	}
}

// TestEditMemo_sessionOfAnotherSession: an edit and a retract of a session memo from another session, and with no session ID, write to the session of the memo and make no session repository.
func TestEditMemo_sessionOfAnotherSession(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	t.Setenv("MEMO_SESSION_ID", "s1")
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	created := CreateMemo(ws, "A session memo", "", CreateMemoOptions{})
	if !created.Success {
		t.Fatalf("CreateMemo: %s", created.Error.Message)
	}
	dir, err := SessionDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEMO_SESSION_ID", "s2")
	if res := InitSession(ws, "s2"); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	entries, _ := os.ReadDir(dir)
	subject := "An edited session memo"
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:01Z")
	if res := EditMemo(ws, created.Data.ID, EditMemoOptions{Subject: &subject}); !res.Success || res.Data.Subject != subject {
		t.Errorf("EditMemo from session s2 = %+v, want the edited subject", res)
	}
	if got := GetSingleMemo(ws, created.Data.ID, nil); !got.Success || got.Data.Subject != subject {
		t.Errorf("the memo after the edit = %+v, want the subject %q", got, subject)
	}
	os.Unsetenv("MEMO_SESSION_ID")
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:02Z")
	if res := RetractMemo(ws, created.Data.ID); !res.Success {
		t.Fatalf("RetractMemo with no session ID: %s", res.Error.Message)
	}
	if got := GetSingleMemo(ws, created.Data.ID, nil); got.Success && !got.Data.IsRetracted {
		t.Errorf("the memo after the retract = %+v, want it retracted", got)
	}
	if after, _ := os.ReadDir(dir); len(after) != len(entries) {
		t.Errorf("session repositories after the edit and the retract = %d, want %d", len(after), len(entries))
	}
}

// TestSessionDir_cacheDirOfTheCommand checks the order of the session directory: MEMO_SESSION_DIR, then the memo/session directory of GITSOCIAL_CACHE_DIR, then the default.
func TestSessionDir_cacheDirOfTheCommand(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	cacheDir := t.TempDir()
	t.Setenv("MEMO_SESSION_DIR", "")
	t.Setenv("GITSOCIAL_CACHE_DIR", cacheDir)
	t.Setenv("MEMO_SESSION_ID", "cache-dir")
	created := CreateMemo(ws, "A session memo", "", CreateMemoOptions{Tier: TierSession})
	if !created.Success {
		t.Fatalf("CreateMemo: %s", created.Error.Message)
	}
	if want := LocalRepoURL(filepath.Join(cacheDir, "memo", "session", "cache-dir")); created.Data.Repository != want || created.Data.Tier != TierSession {
		t.Errorf("the session memo is in %q with the tier %q, want %q with the tier session", created.Data.Repository, created.Data.Tier, want)
	}
	defaultDir, err := DefaultSessionDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(defaultDir); !os.IsNotExist(err) {
		t.Errorf("the default session directory exists after a write with a cache directory: %v", err)
	}
	override := t.TempDir()
	t.Setenv("MEMO_SESSION_DIR", override)
	if got, _ := SessionDir(); got != override {
		t.Errorf("SessionDir() with MEMO_SESSION_DIR = %q, want %q", got, override)
	}
	t.Setenv("MEMO_SESSION_DIR", "")
	t.Setenv("GITSOCIAL_CACHE_DIR", "")
	if got, _ := SessionDir(); got != defaultDir {
		t.Errorf("SessionDir() with neither = %q, want %q", got, defaultDir)
	}
}

// TestResolveSessionID_oneForEachWorkspaceAndDay: with no MEMO_SESSION_ID, one workspace on one UTC day has one session ID, and another workspace or the next UTC day has another.
func TestResolveSessionID_oneForEachWorkspaceAndDay(t *testing.T) {
	t.Setenv("MEMO_SESSION_ID", "")
	day := time.Date(2026, 3, 4, 23, 0, 0, 0, time.UTC)
	ws := gitmsg.Workspace{RepoURL: "https://example.com/team/app", Now: day}
	first := ResolveSessionID(ws)
	if second := ResolveSessionID(gitmsg.Workspace{RepoURL: ws.RepoURL, Now: day.Add(59 * time.Minute)}); second != first {
		t.Errorf("two IDs of one workspace on one UTC day = %q and %q, want one", first, second)
	}
	if !strings.HasPrefix(first, "20260304-") || len(first) != len("20260304-")+8 {
		t.Errorf("ID = %q, want the UTC date, a dash and 8 hex characters", first)
	}
	if other := ResolveSessionID(gitmsg.Workspace{RepoURL: "https://example.com/team/other", Now: day}); other == first {
		t.Errorf("the ID of another workspace = %q, want another ID", other)
	}
	if next := ResolveSessionID(gitmsg.Workspace{RepoURL: ws.RepoURL, Now: day.Add(2 * time.Hour)}); next == first || !strings.HasPrefix(next, "20260305-") {
		t.Errorf("the ID of the next UTC day = %q, want another ID of 20260305", next)
	}
}

// TestListMemos_twoCreatesInOneSession: with no MEMO_SESSION_ID, two creates write to one session, and the default list shows both.
func TestListMemos_twoCreatesInOneSession(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	t.Setenv("MEMO_SESSION_ID", "")
	dir := initTestRepo(t)
	ids := make([]string, 0, 2)
	for _, subject := range []string{"First session memo", "Second session memo"} {
		created := CreateMemo(gitmsg.ReadWorkspace(dir), subject, "", CreateMemoOptions{})
		if !created.Success {
			t.Fatalf("CreateMemo: %s", created.Error.Message)
		}
		ids = append(ids, created.Data.ID)
	}
	listed := ListMemos(gitmsg.ReadWorkspace(dir), ListOptions{Tier: TierSession})
	if !listed.Success {
		t.Fatalf("ListMemos: %s", listed.Error.Message)
	}
	got := map[string]bool{}
	for _, m := range listed.Data {
		got[m.ID] = true
	}
	if len(listed.Data) != 2 || !got[ids[0]] || !got[ids[1]] {
		t.Errorf("session memos = %d, want the two created memos %v", len(listed.Data), ids)
	}
}

// TestSessionID_refusesAPath: a session id that is no single directory name is refused with INVALID_ARGUMENT, and no file is written.
func TestSessionID_refusesAPath(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	for _, id := range []string{"feature/y", "/y", "y/", ".", "..", "../y"} {
		parent := t.TempDir()
		t.Setenv("MEMO_SESSION_DIR", filepath.Join(parent, "session"))
		t.Setenv("MEMO_SESSION_ID", id)
		if res := CreateMemo(ws, "A session memo", "", CreateMemoOptions{}); res.Success || res.Error.Code != result.InvalidArgument {
			t.Errorf("CreateMemo() in session %q = %+v, want INVALID_ARGUMENT", id, res)
		}
		if res := InitSession(ws, id); res.Success || res.Error.Code != result.InvalidArgument {
			t.Errorf("InitSession(%q) = %+v, want INVALID_ARGUMENT", id, res)
		}
		if entries, _ := os.ReadDir(parent); len(entries) != 0 {
			t.Errorf("session id %q wrote %v", id, entries)
		}
	}
}

// TestSessionSync_emptyRemote: a fetch and a push of a session with an empty remote succeed, with no memo and with one, and the memo is on the remote after the push.
func TestSessionSync_emptyRemote(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	const id = "empty-remote"
	t.Setenv("MEMO_SESSION_ID", id)
	if res := InitSession(ws, id); !res.Success {
		t.Fatalf("InitSession: %s", res.Error.Message)
	}
	path, err := SessionRepoPath(id)
	if err != nil {
		t.Fatal(err)
	}
	remote := t.TempDir()
	if err := git.EnsureBareRepo(remote); err != nil {
		t.Fatal(err)
	}
	if err := git.AddRemote(path, "origin", remote); err != nil {
		t.Fatal(err)
	}
	sync := func(state string) {
		t.Helper()
		if res := FetchSession(id); !res.Success {
			t.Errorf("FetchSession() %s = %s", state, res.Error.Text())
		}
		if res := PushSession(id); !res.Success {
			t.Errorf("PushSession() %s = %s", state, res.Error.Text())
		}
	}
	sync("with no memo")
	if res := CreateMemo(ws, "A session memo", "", CreateMemoOptions{}); !res.Success {
		t.Fatalf("CreateMemo: %s", res.Error.Message)
	}
	sync("with a memo")
	want, _ := git.ReadRef(path, MemoBranch)
	if got, err := git.ReadRef(remote, MemoBranch); err != nil || got != want {
		t.Errorf("gitmsg/memo of the remote = %q (%v), want %q", got, err, want)
	}
}
