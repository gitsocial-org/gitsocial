// provider_test.go - Tests for the PM notification provider's three sources
package pm

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// otherAuthorRepo clones the fixture under its own committer, so its issues come from someone else.
func otherAuthorRepo(t *testing.T, name, email string) string {
	t.Helper()
	dir := cloneFixture(t)
	if _, err := git.ExecGit(dir, []string{"config", "user.email", email}); err != nil {
		t.Fatalf("config user.email: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.name", name}); err != nil {
		t.Fatalf("config user.name: %v", err)
	}
	return dir
}

// notifTypeCounts counts notifications by type.
func notifTypeCounts(ns []notifications.Notification) map[string]int {
	counts := make(map[string]int)
	for _, n := range ns {
		counts[n.Type]++
	}
	return counts
}

// TestGetNotifications_everySource asserts one notification from each of the fork, assigned and state-change sources.
func TestGetNotifications_everySource(t *testing.T) {
	workdir := initWorkspace(t)
	me := gitmsg.ReadWorkspace(workdir).Email
	if me == "" {
		t.Fatal("the workspace has no committer email")
	}
	fork := otherAuthorRepo(t, "Forker", "forker@test.com")
	other := otherAuthorRepo(t, "Other", "other@test.com")

	newIssue(t, fork, "Filed from the fork", CreateIssueOptions{})
	if err := gitmsg.AddFork(workdir, string(gitmsg.ReadWorkspace(fork).RepoURL)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	assigned := newIssue(t, other, "Assigned to me", CreateIssueOptions{Assignees: []string{me}})
	closed := StateClosed
	if res := UpdateIssue(gitmsg.ReadWorkspace(other), assigned.ID, UpdateIssueOptions{State: &closed}); !res.Success {
		t.Fatalf("UpdateIssue() failed: %s", res.Error.Message)
	}

	provider := &pmNotificationProvider{}
	notifs, err := provider.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	for _, n := range notifs {
		if item, ok := n.Item.(PMNotification); !ok || item.Actor != n.Actor {
			t.Errorf("the item of %s has the actor of %+v, want %+v", n.Type, n.Item, n.Actor)
		}
	}
	counts := notifTypeCounts(notifs)
	for _, want := range []string{"fork-issue", "issue-assigned", "issue-closed"} {
		if counts[want] != 1 {
			t.Errorf("%s = %d notifications, want 1; got %v", want, counts[want], counts)
		}
	}

	count, err := unreadOf(provider, workdir)
	if err != nil {
		t.Fatalf("GetUnreadCount() error = %v", err)
	}
	if count != len(notifs) {
		t.Errorf("GetUnreadCount() = %d, want %d: none of them has been read", count, len(notifs))
	}
}

// TestGetNotifications_unreadOnly asserts a read notification leaves the unread filter and the count.
func TestGetNotifications_unreadOnly(t *testing.T) {
	workdir := initWorkspace(t)
	me := gitmsg.ReadWorkspace(workdir).Email
	other := otherAuthorRepo(t, "Other", "other@test.com")

	assigned := newIssue(t, other, "Assigned to me", CreateIssueOptions{Assignees: []string{me}})
	provider := &pmNotificationProvider{}
	notifs, err := provider.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{UnreadOnly: true})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	if len(notifs) != 1 {
		t.Fatalf("GetNotifications(unread) = %d notifications, want 1", len(notifs))
	}
	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, notifs[0].RepoURL, notifs[0].Hash); err != nil {
		t.Fatalf("MarkAsRead() error = %v", err)
	}

	unread, err := provider.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{UnreadOnly: true})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	if len(unread) != 0 {
		t.Errorf("GetNotifications(unread) = %d notifications after MarkAsRead(%s), want 0", len(unread), assigned.ID)
	}
	count, err := unreadOf(provider, workdir)
	if err != nil {
		t.Fatalf("GetUnreadCount() error = %v", err)
	}
	if count != 0 {
		t.Errorf("GetUnreadCount() = %d after MarkAsRead, want 0", count)
	}
}

// TestIssueStateChange_movedOnce checks one state-change notification for an edit with rows on two branches, whose reference names a branch with no row.
func TestIssueStateChange_movedOnce(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/moved"
	const issue, edit = "aa0011223344", "bb0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	closeMsg := "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"closed\"; assignees=\"me@x.com\"; edits=\"#commit:" + issue + "@feature/x\"; v=\"0.1.0\""
	for _, branch := range []string{"gitmsg/pm", "main"} {
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: issue, RepoURL: repoURL, Branch: branch, AuthorName: "Alice", AuthorEmail: "alice@x.com", Message: "Issue", Timestamp: ts},
			{Hash: edit, RepoURL: repoURL, Branch: branch, AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: closeMsg, Timestamp: ts.Add(time.Hour)},
		}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", branch, err)
		}
		for _, item := range []PMItem{
			{RepoURL: repoURL, Hash: issue, Branch: branch, Type: "issue", State: "open", Assignees: "me@x.com"},
			{RepoURL: repoURL, Hash: edit, Branch: branch, Type: "issue", State: "closed", Assignees: "me@x.com"},
		} {
			if err := InsertPMItem(item); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND branch = 'gitmsg/pm'`, repoURL)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
	got, err := getIssueStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, 0)
	if err != nil {
		t.Fatalf("getIssueStateChangeNotifications() error = %v", err)
	}
	if len(got) != 1 || got[0].Hash != edit || got[0].Branch != "main" {
		t.Errorf("notifications = %+v, want one for the edit on its live row under main", got)
	}
}

// TestAssignedIssueNotifications_excludesStaleCommit pins invariant 1 for the provider: an assigned issue whose row is stale does not notify.
func TestAssignedIssueNotifications_excludesStaleCommit(t *testing.T) {
	setupTestDB(t)
	const repoURL, issue = "https://github.com/test/stale-assigned", "a551a1e00001"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: issue, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Alice", AuthorEmail: "alice@x.com",
		Message: "Issue", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: issue, Branch: pmTestBranch, Type: "issue", State: "open",
		Assignees: "me@x.com"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	if got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, 0); err != nil || len(got) != 1 {
		t.Fatalf("getAssignedIssueNotifications() before the stale mark = %d, %v, want 1", len(got), err)
	}
	markStale(t, repoURL, issue, pmTestBranch)
	if got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, 0); err != nil || len(got) != 0 {
		t.Errorf("getAssignedIssueNotifications() after the stale mark = %d, %v, want 0", len(got), err)
	}
}

// TestIssueStateChange_actionOnly checks that only an edit whose action changes the state notifies: a text edit of an open issue and an edit of a closed issue give nothing, and a close and a reopen give one each.
func TestIssueStateChange_actionOnly(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/actions"
	const issue = "aa0011223355"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	message := func(subject, state, edits string) string {
		return subject + "\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"" + state + "\"; assignees=\"me@x.com\"; " + edits + "v=\"0.1.0\""
	}
	edits := "edits=\"#commit:" + issue + "@gitmsg/pm\"; "
	versions := []struct{ hash, subject, state string }{
		{issue, "Issue", "open"},
		{"bb0011223355", "Issue with a better title", "open"},
		{"cc0011223355", "Issue with a better title", "closed"},
		{"dd0011223355", "Issue with a label", "closed"},
		{"ee0011223355", "Issue with a label", "open"},
	}
	for i, v := range versions {
		ref := edits
		if i == 0 {
			ref = ""
		}
		if err := cache.InsertCommits([]cache.Commit{{Hash: v.hash, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: message(v.subject, v.state, ref), Timestamp: ts.Add(time.Duration(i) * time.Hour)}}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", v.hash, err)
		}
		if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: v.hash, Branch: "gitmsg/pm", Type: "issue", State: v.state, Assignees: "me@x.com"}); err != nil {
			t.Fatalf("InsertPMItem(%s) error = %v", v.hash, err)
		}
	}
	got, err := getIssueStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, 0)
	if err != nil {
		t.Fatalf("getIssueStateChangeNotifications() error = %v", err)
	}
	types := map[string]string{}
	for _, n := range got {
		types[n.Hash] = n.Type
	}
	want := map[string]string{"cc0011223355": "issue-closed", "ee0011223355": "issue-reopened"}
	if len(types) != len(want) || types["cc0011223355"] != want["cc0011223355"] || types["ee0011223355"] != want["ee0011223355"] {
		t.Errorf("state-change notifications = %v, want %v: one for the close, one for the reopen, none for a text edit", types, want)
	}
}

// TestGetNotifications_assignedForkIssueIsOneEvent checks that an issue of a fork that is assigned to the user is one issue-assigned notification in the feed.
func TestGetNotifications_assignedForkIssueIsOneEvent(t *testing.T) {
	workdir := initWorkspace(t)
	me := gitmsg.ReadWorkspace(workdir).Email
	fork := otherAuthorRepo(t, "Forker", "forker@test.com")
	newIssue(t, fork, "Filed from the fork for me", CreateIssueOptions{Assignees: []string{me}})
	if err := gitmsg.AddFork(workdir, string(gitmsg.ReadWorkspace(fork).RepoURL)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	raw, err := (&pmNotificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	if counts := notifTypeCounts(raw); counts["fork-issue"] != 1 || counts["issue-assigned"] != 1 {
		t.Fatalf("the provider gave %v, want one fork-issue and one issue-assigned for the one issue", counts)
	}
	feed, err := notifications.GetAll(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetAll() error = %v", err)
	}
	if counts := notifTypeCounts(feed); counts["issue-assigned"] != 1 || counts["fork-issue"] != 0 {
		t.Errorf("the feed gave %v, want the one issue-assigned", counts)
	}
}

// TestGetNotifications_assignActionAddsNothing checks that an edit that assigns an issue has the assigned action and gives only the one issue-assigned notification.
func TestGetNotifications_assignActionAddsNothing(t *testing.T) {
	workdir := initWorkspace(t)
	me := gitmsg.ReadWorkspace(workdir).Email
	other := otherAuthorRepo(t, "Other", "other@test.com")
	issue := newIssue(t, other, "Assigned later", CreateIssueOptions{})
	assignees := []string{me}
	if res := UpdateIssue(gitmsg.ReadWorkspace(other), issue.ID, UpdateIssueOptions{Assignees: &assignees}); !res.Success {
		t.Fatalf("UpdateIssue() failed: %s", res.Error.Message)
	}
	actions, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE action = 'assigned'`).Scan(&n)
		return n, err
	})
	if err != nil || actions != 1 {
		t.Fatalf("assigned actions = %d, %v, want 1", actions, err)
	}
	feed, err := notifications.GetAll(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetAll() error = %v", err)
	}
	if counts := notifTypeCounts(feed); len(feed) != 1 || counts["issue-assigned"] != 1 {
		t.Errorf("the feed gave %v, want the one issue-assigned", counts)
	}
}

// unreadOf returns the number of unread notifications of one provider.
func unreadOf(p notifications.Provider, workdir string) (int, error) {
	items, err := p.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{UnreadOnly: true})
	return len(items), err
}

func TestNotificationText_fields(t *testing.T) {
	workdir := initWorkspace(t)
	me := gitmsg.ReadWorkspace(workdir).Email
	fork := otherAuthorRepo(t, "Forker", "forker@test.com")
	other := otherAuthorRepo(t, "Other", "other@test.com")
	newIssue(t, fork, "Filed from the fork", CreateIssueOptions{})
	if err := gitmsg.AddFork(workdir, string(gitmsg.ReadWorkspace(fork).RepoURL)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	newIssue(t, other, "Still open", CreateIssueOptions{Assignees: []string{me}})
	for subject, state := range map[string]State{"Closed for me": StateClosed, "Canceled for me": StateCancelled} {
		issue := newIssue(t, other, subject, CreateIssueOptions{Assignees: []string{me}})
		if res := UpdateIssue(gitmsg.ReadWorkspace(other), issue.ID, UpdateIssueOptions{State: &state}); !res.Success {
			t.Fatalf("UpdateIssue() failed: %s", res.Error.Message)
		}
	}
	notifs, err := (&pmNotificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	got := make(map[[5]string]bool, len(notifs))
	for _, n := range notifs {
		got[[5]string{n.Type, n.Subject, n.Excerpt, n.Phrase, n.Glyph}] = true
	}
	for _, want := range [][5]string{
		{"fork-issue", "Filed from the fork", "", "", "☐"},
		{"issue-assigned", "Still open", "", "", "☐"},
		{"issue-closed", "Closed for me", "", "", "☑"},
		{"issue-closed", "Canceled for me", "", "canceled an issue of yours", "☒"},
	} {
		if !got[want] {
			t.Errorf("no notification %q in %v", want, got)
		}
	}
}

// TestIssueAssigned_emailCase: an assignee whose email differs in case from the assignees field gets issue-assigned and the close of the issue, and a close by the assignee in another case is no notification.
func TestIssueAssigned_emailCase(t *testing.T) {
	const repoURL, issue = "https://github.com/test/email-case", "aa0011223366"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ stored, user, closer string }{
		{"Bob@Example.com", "bob@example.com", "carol@x.com"},
		{"bob@example.com", "Bob@Example.com", "carol@x.com"},
		{"Bob@Example.com", "bob@example.com", "BOB@example.com"},
	} {
		setupTestDB(t)
		closeMsg := "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"closed\"; assignees=\"carol@x.com, " + tt.stored + "\"; edits=\"#commit:" + issue + "@gitmsg/pm\"; v=\"0.1.0\""
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: issue, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Alice", AuthorEmail: "alice@x.com", Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; assignees=\"carol@x.com, " + tt.stored + "\"; v=\"0.1.0\"", Timestamp: ts},
			{Hash: "bb0011223366", RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Closer", AuthorEmail: tt.closer, Message: closeMsg, Timestamp: ts.Add(time.Hour)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range []PMItem{
			{RepoURL: repoURL, Hash: issue, Branch: "gitmsg/pm", Type: "issue", State: "open", Assignees: "carol@x.com, " + tt.stored},
			{RepoURL: repoURL, Hash: "bb0011223366", Branch: "gitmsg/pm", Type: "issue", State: "closed", Assignees: "carol@x.com, " + tt.stored},
		} {
			if err := InsertPMItem(item); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
		notifs, err := (&pmNotificationProvider{}).GetNotifications(gitmsg.Workspace{RepoURL: repoURL, Email: tt.user}, notifications.Filter{})
		if err != nil {
			t.Fatalf("GetNotifications() error = %v", err)
		}
		want := map[string]int{"issue-assigned": 1, "issue-closed": 1}
		if tt.closer != "carol@x.com" {
			want = map[string]int{"issue-assigned": 1}
		}
		if got := notifTypeCounts(notifs); len(got) != len(want) || got["issue-assigned"] != want["issue-assigned"] || got["issue-closed"] != want["issue-closed"] {
			t.Errorf("field %q, user %q, closer %q: notifications = %v, want %v", tt.stored, tt.user, tt.closer, got, want)
		}
	}
}

// TestPMNotifications_personKey: the own action is no notification in each case of the email, an assignee is an entry and not a part of one, and a user in upper case is an assignee of an entry in lower case.
func TestPMNotifications_personKey(t *testing.T) {
	const repoURL, forkURL = "https://github.com/test/person-key", "https://github.com/fork/person-key"
	const issue, edit = "ab0011223366", "ac0011223366"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name      string
		repo      protocol.RepoID
		author    string
		assignees string
		closer    string
		user      string
		want      map[string]int
	}{
		{"user upper", repoURL, "alice@x.com", "carol@x.com, bob@example.com", "carol@x.com", "Bob@Example.com", map[string]int{"issue-assigned": 1, "issue-closed": 1}},
		{"own issue", repoURL, "BOB@Example.com", "bob@example.com", "", "bob@example.com", map[string]int{}},
		{"own issue user upper", repoURL, "bob@example.com", "bob@example.com", "", "Bob@Example.com", map[string]int{}},
		{"own close user upper", repoURL, "alice@x.com", "bob@example.com", "bob@example.com", "Bob@Example.com", map[string]int{"issue-assigned": 1}},
		{"part of an entry", repoURL, "alice@x.com", "jimbob@example.com", "carol@x.com", "bob@example.com", map[string]int{}},
		{"fork issue", forkURL, "forker@x.com", "", "", "bob@example.com", map[string]int{"fork-issue": 1}},
		{"own fork issue", forkURL, "BOB@Example.com", "", "", "bob@example.com", map[string]int{}},
		{"own fork issue user upper", forkURL, "bob@example.com", "", "", "Bob@Example.com", map[string]int{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDB(t)
			header := func(state, extra string) string {
				return "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"" + state + "\"; assignees=\"" + tt.assignees + "\";" + extra + " v=\"0.1.0\""
			}
			commits := []cache.Commit{{Hash: issue, RepoURL: tt.repo, Branch: "gitmsg/pm", AuthorName: "A", AuthorEmail: tt.author, Message: header("open", ""), Timestamp: ts}}
			items := []PMItem{{RepoURL: tt.repo, Hash: issue, Branch: "gitmsg/pm", Type: "issue", State: "open", Assignees: tt.assignees}}
			if tt.closer != "" {
				commits = append(commits, cache.Commit{Hash: edit, RepoURL: tt.repo, Branch: "gitmsg/pm", AuthorName: "C", AuthorEmail: tt.closer, Message: header("closed", " edits=\"#commit:"+issue+"@gitmsg/pm\";"), Timestamp: ts.Add(time.Hour)})
				items = append(items, PMItem{RepoURL: tt.repo, Hash: edit, Branch: "gitmsg/pm", Type: "issue", State: "closed", Assignees: tt.assignees})
			}
			if err := cache.InsertCommits(commits); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			for _, item := range items {
				if err := InsertPMItem(item); err != nil {
					t.Fatalf("InsertPMItem() error = %v", err)
				}
			}
			notifs, err := (&pmNotificationProvider{}).GetNotifications(gitmsg.Workspace{RepoURL: repoURL, Forks: []protocol.RepoID{forkURL}, Email: tt.user}, notifications.Filter{})
			if err != nil {
				t.Fatalf("GetNotifications() error = %v", err)
			}
			if got := notifTypeCounts(notifs); !maps.Equal(got, tt.want) {
				t.Errorf("notifications = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestForkIssueNotifications_workspaceRowWins checks that an issue of the workspace that a registered fork mirrors gives no fork-issue notification, an issue that only the fork has gives one, and an adopted original still gives one.
func TestForkIssueNotifications_workspaceRowWins(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/notify", "https://github.com/test/notify-fork"
	const mirrored, forkOnly, original, copied = "a10000000000", "b10000000000", "c10000000000", "d10000000000"
	issue := "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`
	for _, repo := range []string{workspace, fork} {
		processPM(t, repo, mirrored, 0, issue)
	}
	processPM(t, fork, forkOnly, 1, issue)
	processPM(t, fork, original, 2, issue)
	processPM(t, workspace, copied, 3, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="closed"; adopts="`+fork+`#commit:`+original+`@gitmsg/pm"; v="0.1.0"`)
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}, Email: "me@x.com"}
	got, err := (&pmNotificationProvider{}).GetNotifications(ws, notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	hashes := map[string]bool{}
	for _, n := range got {
		if n.Type == "fork-issue" {
			hashes[n.Hash] = true
		}
	}
	if want := map[string]bool{forkOnly: true, original: true}; !maps.Equal(hashes, want) {
		t.Errorf("fork-issue notifications = %v, want %v", hashes, want)
	}
}

// TestForkIssueNotifications_staleOrRetractedWorkspaceRow gives a fork-issue notification for a fork issue whose workspace row is stale or retracted.
func TestForkIssueNotifications_staleOrRetractedWorkspaceRow(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/notify-gone", "https://github.com/test/notify-gone-fork"
	const stale, retracted = "a20000000000", "b20000000000"
	issue := "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`
	for i, hash := range []string{stale, retracted} {
		for _, repo := range []string{workspace, fork} {
			processPM(t, repo, hash, i, issue)
		}
	}
	processPM(t, workspace, "c20000000000", 5, testutil.Must(protocol.RetractionMessage("pm", "#commit:"+retracted+"@gitmsg/pm", nil, nil)))
	markStale(t, workspace, stale, PMBranch)
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}, Email: "me@x.com"}
	got, err := (&pmNotificationProvider{}).GetNotifications(ws, notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	hashes := map[string]bool{}
	for _, n := range got {
		if n.Type == "fork-issue" {
			hashes[n.Hash] = true
		}
	}
	if want := map[string]bool{stale: true, retracted: true}; !maps.Equal(hashes, want) {
		t.Errorf("fork-issue notifications = %v, want %v", hashes, want)
	}
}

// TestIssueStateChange_ordersByTheActorTime: an imported close whose origin time is older than a later local close sorts after it, also when a limit keeps one row.
func TestIssueStateChange_ordersByTheActorTime(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/order"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, v := range []struct {
		issue, edit, origin string
		after               time.Duration
	}{
		{"aa0000000001", "ce0000000001", `origin-time="2020-01-01T00:00:00Z"; `, 2 * time.Hour},
		{"aa0000000002", "ce0000000002", "", time.Hour},
	} {
		closeMsg := "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"closed\"; assignees=\"me@x.com\"; " + v.origin + "edits=\"#commit:" + v.issue + "@gitmsg/pm\"; v=\"0.1.0\""
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: v.issue, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Alice", AuthorEmail: "alice@x.com", Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; assignees=\"me@x.com\"; v=\"0.1.0\"", Timestamp: ts},
			{Hash: v.edit, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: closeMsg, Timestamp: ts.Add(v.after)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range []PMItem{
			{RepoURL: repoURL, Hash: v.issue, Branch: "gitmsg/pm", Type: "issue", State: "open", Assignees: "me@x.com"},
			{RepoURL: repoURL, Hash: v.edit, Branch: "gitmsg/pm", Type: "issue", State: "closed", Assignees: "me@x.com"},
		} {
			if err := InsertPMItem(item); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
	}
	for limit, want := range map[int][]string{0: {"ce0000000002", "ce0000000001"}, 1: {"ce0000000002"}} {
		got, err := getIssueStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, limit)
		if err != nil {
			t.Fatalf("getIssueStateChangeNotifications() error = %v", err)
		}
		var hashes []string
		for _, n := range got {
			hashes = append(hashes, n.Hash)
		}
		if !slices.Equal(hashes, want) {
			t.Errorf("limit %d: notifications = %v, want %v", limit, hashes, want)
		}
	}
}

// TestIssueStateChange_planUsesTheActorIndex: the query of the state changes reads the edits in the order of idx_core_commits_actor_timestamp after ANALYZE.
func TestIssueStateChange_planUsesTheActorIndex(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/plan"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		issue, edit := fmt.Sprintf("aa%010x", i), fmt.Sprintf("ce%010x", i)
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: issue, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Alice", AuthorEmail: "alice@x.com", Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; assignees=\"me@x.com\"; v=\"0.1.0\"", Timestamp: ts},
			{Hash: edit, RepoURL: repoURL, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"closed\"; assignees=\"me@x.com\"; edits=\"#commit:" + issue + "@gitmsg/pm\"; v=\"0.1.0\"", Timestamp: ts.Add(time.Duration(i+1) * time.Minute)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range []PMItem{{RepoURL: repoURL, Hash: issue, Branch: "gitmsg/pm", Type: "issue", State: "open", Assignees: "me@x.com"}, {RepoURL: repoURL, Hash: edit, Branch: "gitmsg/pm", Type: "issue", State: "closed", Assignees: "me@x.com"}} {
			if err := InsertPMItem(item); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
	}
	query, args := issueStateChangeQuery(gitmsg.Workspace{Email: "me@x.com"}, false, 50)
	if plan := testutil.PlanAfterAnalyze(t, query, args); !strings.Contains(plan, "SCAN ec USING INDEX idx_core_commits_actor_timestamp") {
		t.Errorf("plan does not read the edits by idx_core_commits_actor_timestamp:\n%s", plan)
	}
}

// TestPMNotificationJSON_actorKey: the JSON of a pm notification item has its actor under the key Actor with Name and Email, and no key ActorName or ActorEmail.
func TestPMNotificationJSON_actorKey(t *testing.T) {
	data, err := json.Marshal(PMNotification{Actor: resolve.Author{Name: "Ann", Email: "ann@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, `"Actor":{"Name":"Ann","Email":"ann@example.test"}`) || strings.Contains(text, "ActorName") || strings.Contains(text, "ActorEmail") {
		t.Errorf("JSON of a pm notification item = %s, want the key Actor with Name and Email", text)
	}
}
