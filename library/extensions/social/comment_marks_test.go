// comment_marks_test.go - Tests that the comments of an item, the interaction notifications and the activity events carry the marks of their authors
package social

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetComments_setsTheMarks: a signed comment with a binding has the mark, an unsigned comment has none, and a comment that another person edited with no signature has none.
func TestGetComments_setsTheMarks(t *testing.T) {
	setupTestDB(t)
	const repo protocol.RepoID = "https://example.test/team/up"
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	comment := func(hash, name, email string) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: repo, Branch: itemsTestBranch, AuthorName: name, AuthorEmail: email, Timestamp: at,
			Message: "Reply\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"#commit:b00000000001@main\"; v=\"0.1.0\""}
	}
	insertItemsTestCommit(t, string(repo), "b00000000001")
	testutil.BoundCommit(t, comment("c00000000001", "Ann", "ann@example.test"))
	if err := cache.InsertCommits([]cache.Commit{comment("c00000000002", "Carl", "carl@example.test")}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	testutil.BoundCommit(t, comment("c00000000003", "Ann", "ann@example.test"))
	if err := cache.InsertCommits([]cache.Commit{{Hash: "e00000000003", RepoURL: repo, Branch: itemsTestBranch, AuthorName: "Bob", AuthorEmail: "bob@example.test", Timestamp: at.Add(time.Hour),
		Message: "Reply, edited\n\nGitMsg: ext=\"social\"; type=\"comment\"; edits=\"#commit:c00000000003@main\"; original=\"#commit:b00000000001@main\"; v=\"0.1.0\""}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"c00000000001", "c00000000002", "c00000000003"} {
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: itemsTestBranch, Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repo, Valid: true}, OriginalHash: "b00000000001", OriginalBranch: itemsTestBranch}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	comments, err := GetComments(protocol.CommitKey{RepoURL: repo, Hash: "b00000000001"}, string(repo)+"#commit:b00000000001@main")
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	want := map[string]bool{"c00000000001": true, "c00000000002": false, "c00000000003": false}
	if len(comments) != len(want) {
		t.Fatalf("GetComments() = %d comments, want %d", len(comments), len(want))
	}
	for _, c := range comments {
		if c.Display.IsVerified != want[c.Display.CommitHash] {
			t.Errorf("comment %s: IsVerified = %v, want %v", c.Display.CommitHash, c.Display.IsVerified, want[c.Display.CommitHash])
		}
	}
}

// TestGetNotifications_setsTheMarks: the notification of a signed comment with a binding on a post of the workspace has the mark, and that of an unsigned comment has none.
func TestGetNotifications_setsTheMarks(t *testing.T) {
	setupTestDB(t)
	const ws, other protocol.RepoID = "https://example.test/me/home", "https://example.test/ann/repo"
	insertItemsTestCommit(t, string(ws), "b00000000001")
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	comment := func(hash, name, email string) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: other, Branch: itemsTestBranch, AuthorName: name, AuthorEmail: email, Timestamp: at,
			Message: "Reply\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"https://example.test/me/home#commit:b00000000001@main\"; v=\"0.1.0\""}
	}
	testutil.BoundCommit(t, comment("c00000000001", "Ann", "ann@example.test"))
	if err := cache.InsertCommits([]cache.Commit{comment("c00000000002", "Carl", "carl@example.test")}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"c00000000001", "c00000000002"} {
		if err := InsertSocialItem(SocialItem{RepoURL: other, Hash: hash, Branch: itemsTestBranch, Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: ws, Valid: true}, OriginalHash: "b00000000001", OriginalBranch: itemsTestBranch}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	got, err := getNotifications(gitmsg.Workspace{RepoURL: ws, Email: "me@example.test", CommonDir: t.TempDir()}, notificationFilter{})
	if err != nil {
		t.Fatalf("getNotifications() error = %v", err)
	}
	want := map[string]bool{"c00000000001": true, "c00000000002": false}
	if len(got) != len(want) {
		t.Fatalf("getNotifications() = %d notifications, want %d", len(got), len(want))
	}
	for _, n := range got {
		if n.Item == nil || n.Item.Display.IsVerified != want[n.Item.Display.CommitHash] {
			t.Errorf("notification %s: item %+v, want IsVerified %v", n.ID, n.Item, want[n.Item.Display.CommitHash])
		}
	}
}

// TestActivityEvents_setsTheMarks: the activity event of a signed post with a binding has the mark, and that of an unsigned post has none.
func TestActivityEvents_setsTheMarks(t *testing.T) {
	setupTestDB(t)
	const repo protocol.RepoID = "https://example.test/team/up"
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	post := func(hash, name, email string) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: repo, Branch: itemsTestBranch, AuthorName: name, AuthorEmail: email, Timestamp: at,
			Message: "News\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""}
	}
	testutil.BoundCommit(t, post("d00000000001", "Ann", "ann@example.test"))
	if err := cache.InsertCommits([]cache.Commit{post("d00000000002", "Carl", "carl@example.test")}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"d00000000001", "d00000000002"} {
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: itemsTestBranch, Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	events, err := activityEvents(gitmsg.Workspace{RepoURL: repo, Email: "me@example.test", CommonDir: t.TempDir()}, repo, false, time.Time{}, false)
	if err != nil {
		t.Fatalf("activityEvents() error = %v", err)
	}
	want := map[string]bool{"d00000000001": true, "d00000000002": false}
	if len(events) != len(want) {
		t.Fatalf("activityEvents() = %d events, want %d", len(events), len(want))
	}
	for _, e := range events {
		if e.Item == nil || e.Item.Display.IsVerified != want[e.Item.Display.CommitHash] {
			t.Errorf("event %s: item %+v, want IsVerified %v", e.ID, e.Item, want[e.Item.Display.CommitHash])
		}
	}
}
