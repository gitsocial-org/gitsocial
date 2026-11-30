// items_db_test.go - Tests for memo item database lookups and the comment provider
package memo

import (
	"database/sql"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// insertMemoTestCommit caches one commit of the author me@x.com with its memo row under the given branch.
func insertMemoTestCommit(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch, AuthorName: "Author", AuthorEmail: "me@x.com",
		Message: "memo", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertMemoItem(MemoItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch}); err != nil {
		t.Fatalf("InsertMemoItem() error = %v", err)
	}
}

// markStale sets stale_since on one cached row.
func markStale(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND hash = ? AND branch = ?`, repoURL, hash, branch)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
}

// TestGetMemoItemByRef_liveFirst pins invariant 2: a prefix lookup opens the live row of a moved memo, a prefix names it before a stale-only one, and the full hash still finds the stale-only one.
func TestGetMemoItemByRef_liveFirst(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/prefix-memo"
	const moved, gone = "11fe00000001", "11fe00000002"
	for _, row := range []struct{ hash, branch string }{{moved, "feature/x"}, {moved, MemoBranch}, {gone, "feature/x"}} {
		insertMemoTestCommit(t, repoURL, row.hash, row.branch)
	}
	markStale(t, repoURL, moved, "feature/x")
	markStale(t, repoURL, gone, "feature/x")

	if item, err := GetMemoItemByRef(gitmsg.Workspace{}, "11fe000000"); err != nil || item.Hash != moved || item.Branch != MemoBranch {
		t.Errorf("a prefix of the two = %+v, %v, want the live item before the item with only stale rows", item, err)
	}
	item, err := GetMemoItemByRef(gitmsg.Workspace{}, moved)
	if err != nil || item.Branch != MemoBranch {
		t.Errorf("GetMemoItemByRef(gitmsg.Workspace{}, moved) = %+v, %v, want the live row under %s", item, err, MemoBranch)
	}
	item, err = GetMemoItemByRef(gitmsg.Workspace{}, gone)
	if err != nil || item.Branch != "feature/x" || !item.IsStale {
		t.Errorf("GetMemoItemByRef(gitmsg.Workspace{}, gone) = %+v, %v, want the stale row", item, err)
	}
}

// TestMemoCommentNotifications_excludesStaleComment pins invariant 3: a stale comment on the user's memo does not notify.
func TestMemoCommentNotifications_excludesStaleComment(t *testing.T) {
	setupTestDB(t)
	const repoURL, memo, comment = "https://github.com/test/stale-memo-comment", "3e3000000001", "3e3000000002"
	insertMemoTestCommit(t, repoURL, memo, MemoBranch)
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: comment, RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com",
		Message: "Looks good", Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: comment, Branch: "gitmsg/social", Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: MemoBranch}); err != nil {
		t.Fatalf("InsertSocialItem() error = %v", err)
	}
	if got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{}); err != nil || len(got) != 1 {
		t.Fatalf("getMemoCommentNotifications() before the stale mark = %d, %v, want 1", len(got), err)
	}
	markStale(t, repoURL, comment, "gitmsg/social")
	if got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{}); err != nil || len(got) != 0 {
		t.Errorf("getMemoCommentNotifications() after the stale mark = %d, %v, want 0", len(got), err)
	}
}

// TestMemoItemByRef_groups checks the groups of a memo reference and the write flag: the personal repository comes before the project, and a hash in two inherited repositories gives the first to a read and stops a write.
func TestMemoItemByRef_groups(t *testing.T) {
	setupTestDB(t)
	personal := filepath.Join(t.TempDir(), "personal")
	if out, err := exec.Command("git", "init", "-q", "--bare", personal).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Setenv("GITSOCIAL_PERSONAL_REPO", personal)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://example.com/team/ws"}
	const shared, inherited = "ab12cd34ef56", "ab22cd34ef56"
	const first, second = "https://example.com/a/inherited", "https://example.com/b/inherited"
	for _, repo := range []string{string(ws.RepoURL), string(LocalRepoURL(personal))} {
		insertMemoTestCommit(t, repo, shared, MemoBranch)
	}
	for _, repo := range []string{first, second} {
		insertMemoTestCommit(t, repo, inherited, MemoBranch)
	}
	if item, err := memoItemByRef(ws, shared, nil, false); err != nil || item.RepoURL != LocalRepoURL(personal) {
		t.Errorf("memoItemByRef(shared) = %+v, %v, want the memo of the personal repository", item, err)
	}
	if item, err := memoItemByRef(ws, inherited, []protocol.RepoID{first, second}, false); err != nil || item.RepoURL != first {
		t.Errorf("memoItemByRef(inherited) read = %+v, %v, want the first inherited repository", item, err)
	}
	if _, err := memoItemByRef(ws, inherited, []protocol.RepoID{first, second}, true); err == nil || !strings.Contains(err.Error(), first+"#commit:"+inherited) || !strings.Contains(err.Error(), second+"#commit:"+inherited) {
		t.Errorf("memoItemByRef(inherited) write = %v, want the error that lists both references", err)
	}
}
