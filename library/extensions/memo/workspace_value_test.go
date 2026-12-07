// workspace_value_test.go - The fields of the workspace value that the memo readers use
package memo

import (
	"database/sql"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// workspaceAs returns the value of dir with the given identity.
func workspaceAs(dir, repoURL string) gitmsg.Workspace {
	ws := gitmsg.ReadWorkspace(dir)
	ws.RepoURL = protocol.RepoID(repoURL)
	return ws
}

// sessionPath returns the path of the session repository of an id.
func sessionPath(t *testing.T, id string) string {
	t.Helper()
	path, err := SessionRepoPath(id)
	if err != nil {
		t.Fatalf("SessionRepoPath(%s): %v", id, err)
	}
	return path
}

// memoRows counts the cached memo items of a repository.
func memoRows(t *testing.T, repoURL string) int {
	t.Helper()
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM memo_items WHERE repo_url = ?`, repoURL).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("count memo items: %v", err)
	}
	return n
}

// TestSyncAllTierReposToCache_ownSessions: the tier sync of a workspace syncs its own sessions, not the sessions of another workspace.
func TestSyncAllTierReposToCache_ownSessions(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	own, other := workspaceAs(dir, "https://github.com/value/own"), workspaceAs(dir, "https://github.com/value/other")
	t.Setenv("MEMO_SESSION_ID", "value-own")
	if res := CreateMemo(own, "Own session memo", "", CreateMemoOptions{Tier: TierSession}); !res.Success {
		t.Fatalf("CreateMemo(own): %s", res.Error.Message)
	}
	t.Setenv("MEMO_SESSION_ID", "value-other")
	if res := CreateMemo(other, "Other session memo", "", CreateMemoOptions{Tier: TierSession}); !res.Success {
		t.Fatalf("CreateMemo(other): %s", res.Error.Message)
	}
	testutil.OpenTempCache(t, testCacheDir)
	if err := SyncAllTierReposToCache(own); err != nil {
		t.Fatalf("SyncAllTierReposToCache: %v", err)
	}
	if n := memoRows(t, string(LocalRepoURL(sessionPath(t, "value-own")))); n != 1 {
		t.Errorf("memos of the own session = %d, want 1", n)
	}
	if n := memoRows(t, string(LocalRepoURL(sessionPath(t, "value-other")))); n != 0 {
		t.Errorf("memos of the session of another workspace = %d, want 0", n)
	}
}

// TestListSessions_expiredMemoDoesNotCount: the memo count of a session reads the date of the value, so an expired memo does not count.
func TestListSessions_expiredMemoDoesNotCount(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := workspaceAs(initTestRepo(t), "https://github.com/value/expiry")
	t.Setenv("MEMO_SESSION_ID", "value-expiry")
	if res := CreateMemo(ws, "Live memo", "", CreateMemoOptions{Tier: TierSession}); !res.Success {
		t.Fatalf("CreateMemo(live): %s", res.Error.Message)
	}
	if res := CreateMemo(ws, "Expired memo", "", CreateMemoOptions{Tier: TierSession, Labels: []string{"expires/2000-01-01"}}); !res.Success {
		t.Fatalf("CreateMemo(expired): %s", res.Error.Message)
	}
	res := ListSessions(ws)
	if !res.Success || len(res.Data) != 1 || res.Data[0].MemoCount != 1 {
		t.Errorf("ListSessions = %+v, want one session with the live memo alone", res)
	}
}

// TestMemoNotifications_noEmail: with no user email the provider gives no notification, also for an inherited policy memo.
func TestMemoNotifications_noEmail(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	inheritedURL := protocol.NormalizeURL("https://example.com/value-policies.git")
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(inheritedURL)); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	message := testutil.Must(buildMemoContent("Encrypt at rest", "", CreateMemoOptions{Labels: []string{"priority/critical"}}, ""))
	if err := cache.InsertCommits([]cache.Commit{{Hash: "fe5000000001", RepoURL: inheritedURL, Branch: MemoBranch, AuthorName: "Bot", AuthorEmail: "bot@x.com", Message: message}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertMemoItem(MemoItem{RepoURL: inheritedURL, Hash: "fe5000000001", Branch: MemoBranch, Type: "memo"}); err != nil {
		t.Fatalf("InsertMemoItem: %v", err)
	}
	ws := gitmsg.Workspace{Dir: dir, Repository: true}
	if got, err := (&memoNotificationProvider{}).GetNotifications(ws, notifications.Filter{}); err != nil || len(got) != 0 {
		t.Errorf("GetNotifications with no email = %+v, %v; want none", got, err)
	}
	ws.Email = "me@x.com"
	if got, err := (&memoNotificationProvider{}).GetNotifications(ws, notifications.Filter{}); err != nil || len(got) != 1 {
		t.Errorf("GetNotifications with an email = %+v, %v; want the policy memo", got, err)
	}
}
