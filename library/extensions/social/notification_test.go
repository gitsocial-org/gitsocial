// notification_test.go - Tests for notification queries and read status management
package social

import (
	"database/sql"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// --- Pure function tests ---

func TestSortNotificationsByTime_empty(t *testing.T) {
	var notifications []Notification
	sortNotificationsByTime(notifications)
	// Should not panic
}

func TestSortNotificationsByTime_alreadySorted(t *testing.T) {
	now := time.Now()
	notifications := []Notification{
		{ID: "a", Timestamp: now},
		{ID: "b", Timestamp: now.Add(-1 * time.Hour)},
		{ID: "c", Timestamp: now.Add(-2 * time.Hour)},
	}
	sortNotificationsByTime(notifications)
	if notifications[0].ID != "a" {
		t.Error("first should be most recent")
	}
	if notifications[2].ID != "c" {
		t.Error("last should be oldest")
	}
}

func TestSortNotificationsByTime_unsorted(t *testing.T) {
	now := time.Now()
	notifications := []Notification{
		{ID: "c", Timestamp: now.Add(-2 * time.Hour)},
		{ID: "a", Timestamp: now},
		{ID: "b", Timestamp: now.Add(-1 * time.Hour)},
	}
	sortNotificationsByTime(notifications)
	if notifications[0].ID != "a" {
		t.Errorf("first = %q, want a", notifications[0].ID)
	}
	if notifications[1].ID != "b" {
		t.Errorf("second = %q, want b", notifications[1].ID)
	}
	if notifications[2].ID != "c" {
		t.Errorf("third = %q, want c", notifications[2].ID)
	}
}

// --- DB tests ---

func TestMarkAsRead_viaCoreNotifications(t *testing.T) {
	setupTestDB(t)
	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, "https://github.com/a/b", "abc123"); err != nil {
		t.Fatalf("MarkAsRead() error = %v", err)
	}
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_notification_state WHERE repo_url = ? AND hash = ? AND read_at IS NOT NULL`,
			"https://github.com/a/b", "abc123").Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("expected 1 read record, got %d", count)
	}
}

func TestMarkAsUnread_viaCoreNotifications(t *testing.T) {
	setupTestDB(t)
	notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, "https://github.com/a/b", "abc123")
	if err := notifications.MarkAsUnread("https://github.com/a/b", "abc123"); err != nil {
		t.Fatalf("MarkAsUnread() error = %v", err)
	}
	count, _ := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_notification_state WHERE repo_url = ? AND hash = ? AND read_at IS NOT NULL`,
			"https://github.com/a/b", "abc123").Scan(&c)
		return c, err
	})
	if count != 0 {
		t.Errorf("expected 0 read records after unread, got %d", count)
	}
}

func TestMarkAsRead_idempotent_viaCoreNotifications(t *testing.T) {
	setupTestDB(t)
	notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, "https://github.com/a/b", "abc123")
	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, "https://github.com/a/b", "abc123"); err != nil {
		t.Fatalf("second MarkAsRead() error = %v", err)
	}
	count, _ := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_notification_state WHERE repo_url = ?`, "https://github.com/a/b").Scan(&c)
		return c, err
	})
	if count != 1 {
		t.Errorf("expected 1 record (idempotent), got %d", count)
	}
}

func TestGetFollowNotifications_withData(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/followers"
	followerURL := "https://github.com/follower/repo"
	// Insert follower
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(followerURL), Hash: "commit1"}, "list1", time.Now())
	// Insert a commit so author name can be resolved
	_ = cache.InsertCommits([]cache.Commit{{
		Hash: "flw_commit01", RepoURL: protocol.RepoID(followerURL), Branch: "main",
		AuthorName: "Follower Name", AuthorEmail: "follower@test.com",
		Message: "hello", Timestamp: time.Now(),
	}})
	// Insert list repo mapping for branch resolution
	_ = cache.ExecLocked(func(db *sql.DB) error {
		db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"list1", "Test", "local", "0.1.0", "/tmp")
		db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`,
			"/tmp", "list1", followerURL, "main")
		return nil
	})
	notifs, err := getFollowNotifications(gitmsg.Workspace{Root: "/tmp", CommonDir: "/tmp", RepoURL: protocol.RepoID(wsURL)}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) == 0 {
		t.Fatal("expected at least 1 follow notification")
	}
	n := notifs[0]
	if n.Type != NotificationTypeFollow {
		t.Errorf("Type = %q", n.Type)
	}
	if n.ActorRepo != protocol.RepoID(followerURL) {
		t.Errorf("ActorRepo = %q", n.ActorRepo)
	}
	if n.Actor.Name != "Follower Name" {
		t.Errorf("Actor.Name = %q", n.Actor.Name)
	}
	if n.Branch != "main" {
		t.Errorf("Branch = %q", n.Branch)
	}
}

func TestGetFollowNotifications_unreadOnly(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fol-unread"
	followerURL := "https://github.com/fol-unread/repo"
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(followerURL), Hash: ""}, "list1", time.Now())
	// Mark as read
	_ = notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, protocol.RepoID(followerURL), "follow")
	notifs, err := getFollowNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 unread follow notifications, got %d", len(notifs))
	}
}

// TestFollow_markByKey checks that one follow is marked read and unread by its key, and that a second follow keeps its state.
func TestFollow_markByKey(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fol-key"
	first, second := "https://github.com/fol-key/first", "https://github.com/fol-key/second"
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(first), Hash: ""}, "list1", time.Now())
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(second), Hash: ""}, "list1", time.Now())
	unreadRepos := func() []string {
		notifs, err := getFollowNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, true)
		if err != nil {
			t.Fatalf("getFollowNotifications() error = %v", err)
		}
		repos := make([]string, 0, len(notifs))
		for _, n := range notifs {
			repos = append(repos, string(n.ActorRepo))
		}
		sort.Strings(repos)
		return repos
	}
	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, protocol.RepoID(first), "follow"); err != nil {
		t.Fatalf("MarkAsRead() error = %v", err)
	}
	if got := unreadRepos(); len(got) != 1 || got[0] != second {
		t.Errorf("unread follows after the mark = %v, want only %s", got, second)
	}
	if err := notifications.MarkAsUnread(protocol.RepoID(first), "follow"); err != nil {
		t.Fatalf("MarkAsUnread() error = %v", err)
	}
	if got := unreadRepos(); len(got) != 2 {
		t.Errorf("unread follows after the unread mark = %v, want both", got)
	}
}

func TestGetFollowNotifications_noAuthor(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fol-noauth"
	followerURL := "https://github.com/fol-noauth/repo"
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(followerURL), Hash: ""}, "", time.Now())
	notifs, err := getFollowNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(notifs) == 0 {
		t.Fatal("expected follow notification")
	}
	// With no commits, author falls back to display name from URL
	if notifs[0].Actor.Name == "" {
		t.Error("Actor.Name should fallback to display name")
	}
}

// TestUserThreads_movedOriginal pins invariant 6: a comment under the new branch of a thread the user joined under the old one notifies the user.
func TestUserThreads_movedOriginal(t *testing.T) {
	workdir := initWorkspace(t)
	workspaceURL := gitmsg.ReadWorkspace(workdir).RepoURL
	userEmail := gitmsg.ReadWorkspace(workdir).Email
	followed := "https://github.com/moved/followed"
	other := "https://github.com/moved/other"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"moved-follow", "Follow", "local", "0.1.0", gitmsg.ReadWorkspace(workdir).CommonDir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`,
			gitmsg.ReadWorkspace(workdir).CommonDir, "moved-follow", followed, "*")
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
	insertMovedCommit(t, followed, "d0d000000001")
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	commits := []cache.Commit{
		{Hash: "d0d000000002", RepoURL: workspaceURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: userEmail, Message: "Mine", Timestamp: at},
		{Hash: "d0d000000003", RepoURL: protocol.RepoID(other), Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@test.com", Message: "Theirs", Timestamp: at.Add(time.Hour)},
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range []struct{ repo, hash, branch string }{
		{string(workspaceURL), "d0d000000002", movedFromBranch},
		{other, "d0d000000003", itemsTestBranch},
	} {
		if err := InsertSocialItem(SocialItem{
			RepoURL: protocol.RepoID(c.repo), Hash: c.hash, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: protocol.RepoID(followed), Valid: true},
			OriginalHash:    "d0d000000001",
			OriginalBranch:  c.branch,
		}); err != nil {
			t.Fatalf("InsertSocialItem(%s) error = %v", c.hash, err)
		}
	}

	notifs, err := getNotifications(gitmsg.ReadWorkspace(workdir), notificationFilter{})
	if err != nil {
		t.Fatalf("getNotifications() error = %v", err)
	}
	for _, n := range notifs {
		if n.Item != nil && n.Item.Display.CommitHash == "d0d000000003" {
			return
		}
	}
	t.Errorf("notifications = %+v, want the comment under the new branch", notifs)
}

// TestNotifications_excludesStaleComment pins invariant 3: a stale comment on a workspace post does not notify and does not count.
func TestNotifications_excludesStaleComment(t *testing.T) {
	workdir := initWorkspace(t)
	workspaceURL := gitmsg.ReadWorkspace(workdir).RepoURL
	const other, post, comment = "https://github.com/stale/other", "57a1e0000001", "57a1e0000002"
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: post, RepoURL: workspaceURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: gitmsg.ReadWorkspace(workdir).Email, Message: "Mine", Timestamp: at},
		{Hash: comment, RepoURL: other, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@test.com", Message: "Theirs", Timestamp: at.Add(time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertSocialItem(SocialItem{RepoURL: other, Hash: comment, Branch: "gitmsg/social", Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: workspaceURL, Valid: workspaceURL != ""}, OriginalHash: post, OriginalBranch: "gitmsg/social"}); err != nil {
		t.Fatalf("InsertSocialItem() error = %v", err)
	}
	if notifs, err := getNotifications(gitmsg.ReadWorkspace(workdir), notificationFilter{}); err != nil || len(notifs) != 1 {
		t.Fatalf("getNotifications() before the stale mark = %d, %v, want 1", len(notifs), err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-23T00:00:00Z' WHERE repo_url = ? AND hash = ?`, other, comment)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
	if notifs, err := getNotifications(gitmsg.ReadWorkspace(workdir), notificationFilter{}); err != nil || len(notifs) != 0 {
		t.Errorf("getNotifications() after the stale mark = %+v, %v, want none", notifs, err)
	}
	if count, err := unreadOf(&notificationProvider{}, workdir); err != nil || count != 0 {
		t.Errorf("unread count = %d, %v, want 0", count, err)
	}
}

// unreadOf returns the number of unread notifications of one provider.
func unreadOf(p notifications.Provider, workdir string) (int, error) {
	items, err := p.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{UnreadOnly: true})
	return len(items), err
}

func TestNotificationText_fields(t *testing.T) {
	workdir := initWorkspace(t)
	workspaceURL := gitmsg.ReadWorkspace(workdir).RepoURL
	const other, follower = "https://github.com/text/other", "https://github.com/text/follower"
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	texts := []string{"Looks good\n\nMore", "", "Read this first", "An answer"}
	commits := make([]cache.Commit, 0, 1+len(texts))
	commits = append(commits, cache.Commit{Hash: "7e0000000001", RepoURL: workspaceURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: gitmsg.ReadWorkspace(workdir).Email, Message: "Release notes for v1.2\n\nThe body", Timestamp: at})
	for i, text := range texts {
		commits = append(commits, cache.Commit{Hash: fmt.Sprintf("7e000000001%d", i), RepoURL: other, Branch: "gitmsg/social", AuthorName: "Bob", AuthorEmail: "bob@test.com", Message: text, Timestamp: at.Add(time.Duration(i+1) * time.Hour)})
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for i, typ := range []string{"comment", "repost", "quote", "comment"} {
		original := "7e0000000001"
		if i == 3 {
			original = "7e00000000ff"
		}
		if err := InsertSocialItem(SocialItem{RepoURL: other, Hash: fmt.Sprintf("7e000000001%d", i), Branch: "gitmsg/social", Type: typ,
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: workspaceURL, Valid: workspaceURL != ""}, OriginalHash: original, OriginalBranch: "gitmsg/social"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	if err := insertFollower(gitmsg.ReadWorkspace(workdir), protocol.CommitKey{RepoURL: follower, Hash: ""}, "list1", at); err != nil {
		t.Fatalf("insertFollower() error = %v", err)
	}
	items, err := (&notificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	got := make(map[string][5]string, len(items))
	for _, n := range items {
		got[n.Hash] = [5]string{n.Actor.Name, n.Subject, n.Excerpt, n.Phrase, n.Glyph}
	}
	for hash, want := range map[string][5]string{
		"7e0000000010": {"Bob", "Release notes for v1.2", "Looks good", "", "↩"},
		"7e0000000011": {"Bob", "Release notes for v1.2", "", "", "↻"},
		"7e0000000012": {"Bob", "Release notes for v1.2", "Read this first", "", "↻"},
		"7e0000000013": {"Bob", "", "An answer", "", "↩"},
		"follow":       {"text/follower", "", "", "", "☷"},
	} {
		if got[hash] != want {
			t.Errorf("%s = %q, want %q", hash, got[hash], want)
		}
	}
}

// TestGetNotifications_workspaceWithNoOrigin: with no remote the identity is local:<dir>, as the old read gave, and a comment on a post of it is a notification.
func TestGetNotifications_workspaceWithNoOrigin(t *testing.T) {
	setupTestDB(t)
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.email", "me@test.com"}); err != nil {
		t.Fatal(err)
	}
	ws := gitmsg.ReadWorkspace(dir)
	if want := gitmsg.ReadWorkspace(dir).RepoURL; ws.RepoURL != want || ws.RepoURL != protocol.RepoID("local:"+dir) {
		t.Fatalf("RepoURL = %q, want %q", ws.RepoURL, want)
	}
	insertItemsTestCommit(t, string(ws.RepoURL), "a0a000000001")
	insertCommentOn(t, "a0a000000002", string(ws.RepoURL), "a0a000000001", itemsTestBranch)
	notifs, err := getNotifications(ws, notificationFilter{})
	if err != nil {
		t.Fatalf("getNotifications() error = %v", err)
	}
	if len(notifs) != 1 || notifs[0].Item == nil || notifs[0].Item.Display.CommitHash != "a0a000000002" {
		t.Errorf("getNotifications() = %+v, want the one comment", notifs)
	}
}

// TestOwnActions_emailCase: a comment of another person on the own post is a notification for each case of the email of the author, and the own comment in another case is none.
func TestOwnActions_emailCase(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	ws.Email = "me@test.com"
	const other, post = "https://github.com/case/other", "0ca5e0000001"
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: post, RepoURL: ws.RepoURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: "Me@Test.com", Message: "Mine", Timestamp: at},
		{Hash: "0ca5e0000002", RepoURL: other, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@test.com", Message: "Theirs", Timestamp: at.Add(time.Hour)},
		{Hash: "0ca5e0000003", RepoURL: other, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: "ME@test.com", Message: "Mine too", Timestamp: at.Add(2 * time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"0ca5e0000002", "0ca5e0000003"} {
		if err := InsertSocialItem(SocialItem{RepoURL: other, Hash: hash, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: ws.RepoURL, Valid: true}, OriginalHash: post, OriginalBranch: "gitmsg/social"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	notifs, err := getNotifications(ws, notificationFilter{})
	if err != nil || len(notifs) != 1 || notifs[0].Item == nil || notifs[0].Item.Display.CommitHash != "0ca5e0000002" {
		t.Errorf("getNotifications() = %+v, %v, want the comment of the other person only", notifs, err)
	}
}

// TestUserThreads_ownCommentEachCase: a comment of the user in another case of the email puts the user in its thread, so a comment of another person in that thread is a notification.
func TestUserThreads_ownCommentEachCase(t *testing.T) {
	for _, tt := range []struct{ user, stored string }{{"me@test.com", "ME@Test.com"}, {"Me@TEST.com", "me@test.com"}} {
		workdir := initWorkspace(t)
		ws := gitmsg.ReadWorkspace(workdir)
		ws.Email = tt.user
		const followed, other, post = "https://github.com/threads/followed", "https://github.com/threads/other", "7e0000000001"
		if err := cache.ExecLocked(func(db *sql.DB) error {
			if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`, "threads-follow", "Follow", "local", "0.1.0", ws.CommonDir); err != nil {
				return err
			}
			_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, ws.CommonDir, "threads-follow", followed, "*")
			return err
		}); err != nil {
			t.Fatalf("seed list: %v", err)
		}
		at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: post, RepoURL: followed, Branch: "gitmsg/social", AuthorName: "Coder", AuthorEmail: "coder@test.com", Message: "Post", Timestamp: at},
			{Hash: "7e0000000002", RepoURL: ws.RepoURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: tt.stored, Message: "Mine", Timestamp: at.Add(time.Hour)},
			{Hash: "7e0000000003", RepoURL: other, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@test.com", Message: "Theirs", Timestamp: at.Add(2 * time.Hour)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, c := range []struct {
			repo protocol.RepoID
			hash string
		}{{ws.RepoURL, "7e0000000002"}, {other, "7e0000000003"}} {
			if err := InsertSocialItem(SocialItem{RepoURL: c.repo, Hash: c.hash, Branch: "gitmsg/social", Type: "comment",
				OriginalRepoURL: sql.Null[protocol.RepoID]{V: followed, Valid: true}, OriginalHash: post, OriginalBranch: "gitmsg/social"}); err != nil {
				t.Fatalf("InsertSocialItem() error = %v", err)
			}
		}
		notifs, err := getNotifications(ws, notificationFilter{})
		if err != nil || len(notifs) != 1 || notifs[0].Item == nil || notifs[0].Item.Display.CommitHash != "7e0000000003" {
			t.Errorf("user %q, stored %q: notifications = %+v, %v, want the comment of the other person", tt.user, tt.stored, notifs, err)
		}
	}
}
