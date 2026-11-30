// view_notifications_test.go - The notifications view reports a failed load
package tuiviews

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestNotificationsLoadFailureSurfaces checks that a failed notifications load reaches the status bar.
func TestNotificationsLoadFailureSurfaces(t *testing.T) {
	view := NewNotificationsView(t.TempDir(), nil, nil, nil, nil)
	view.loading = true
	state := &tuicore.State{}
	view.Update(NotificationsLoadedMsg{Err: errors.New("get notifications: cache closed")}, state)
	if state.Message != "get notifications: cache closed" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
	if view.loading {
		t.Error("a failed load left the view loading; the panel would keep saying Loading")
	}
}

// TestNotificationsConditionKeepsItsState checks that a click, "read all" and the mark keys leave a condition row unread.
func TestNotificationsConditionKeepsItsState(t *testing.T) {
	marked := 0
	mark := func(gitmsg.Workspace, protocol.RepoID, string) error { marked++; return nil }
	unmark := func(protocol.RepoID, string) error { marked++; return nil }
	view := NewNotificationsView(t.TempDir(), nil, mark, unmark, nil)
	repo, hash := "https://example.com/owner/repo", "abc123456789"
	now := time.Now()
	view.Update(NotificationsLoadedMsg{Result: tuicore.NotificationsResult{
		Items: []tuicore.DisplayItem{
			tuicore.NewItem("condition", "review", "head-advanced", now, nil),
			tuicore.NewItem("event", "review", "review-requested", now, nil),
		},
		Meta: []tuicore.NotificationMeta{
			{RepoURL: protocol.RepoID(repo), Hash: hash, Type: "head-advanced", Condition: true},
			{RepoURL: protocol.RepoID(repo), Hash: hash, Type: "review-requested"},
		},
	}}, &tuicore.State{})
	if cmd := view.MarkNotificationRead(); cmd != nil {
		t.Error("the read key on a condition row returned a command")
	}
	if cmd := view.MarkNotificationUnread(); cmd != nil {
		t.Error("the unread key on a condition row returned a command")
	}
	view.MarkReadByHash(protocol.RepoID(repo), hash)
	if view.meta[0].IsRead || !view.meta[1].IsRead {
		t.Errorf("after a click: condition read = %v, event read = %v, want false and true", view.meta[0].IsRead, view.meta[1].IsRead)
	}
	view.meta[1].IsRead = false
	view.Update(NotificationsAllMarkedReadMsg{}, &tuicore.State{})
	if view.meta[0].IsRead || !view.meta[1].IsRead || view.countUnread() != 1 {
		t.Errorf("after read all: condition read = %v, event read = %v, unread = %d, want false, true and 1", view.meta[0].IsRead, view.meta[1].IsRead, view.countUnread())
	}
	if marked != 0 {
		t.Errorf("the mark function ran %d times, want 0", marked)
	}
}

// TestMarkReadByHash_repositoryOfTheEvent checks that a click marks read only the row of its repository when two repositories hold one hash.
func TestMarkReadByHash_repositoryOfTheEvent(t *testing.T) {
	view := NewNotificationsView(t.TempDir(), nil, nil, nil, nil)
	hash, now := "abc123456789", time.Now()
	view.Update(NotificationsLoadedMsg{Result: tuicore.NotificationsResult{
		Items: []tuicore.DisplayItem{
			tuicore.NewItem("a", "social", "comment", now, nil),
			tuicore.NewItem("b", "social", "comment", now, nil),
		},
		Meta: []tuicore.NotificationMeta{
			{RepoURL: "https://example.com/a/repo", Hash: hash, Type: "comment"},
			{RepoURL: "https://example.com/b/repo", Hash: hash, Type: "comment"},
		},
	}}, &tuicore.State{})
	view.MarkReadByHash("https://example.com/b/repo", hash)
	if view.meta[0].IsRead || !view.meta[1].IsRead {
		t.Errorf("read of a = %v, of b = %v, want false and true", view.meta[0].IsRead, view.meta[1].IsRead)
	}
}

// TestNotificationsOpen_marksWithTheValueOfTheLoad checks that the open key marks the row read with the value of the last load and starts no git process.
func TestNotificationsOpen_marksWithTheValueOfTheLoad(t *testing.T) {
	loaded := gitmsg.Workspace{Dir: t.TempDir(), Now: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}
	var got gitmsg.Workspace
	mark := func(ws gitmsg.Workspace, _ protocol.RepoID, _ string) error { got = ws; return nil }
	view := NewNotificationsView(loaded.Dir, nil, mark, nil, nil)
	view.Update(NotificationsLoadedMsg{Result: tuicore.NotificationsResult{
		Workspace: loaded,
		Items:     []tuicore.DisplayItem{tuicore.NewItem("event", "review", "review-requested", time.Now(), nil)},
		Meta:      []tuicore.NotificationMeta{{RepoURL: "https://example.com/owner/repo", Hash: "abc123456789", Type: "review-requested"}},
	}}, &tuicore.State{})
	calls := 0
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		calls++
		return git.DefaultExec(ctx, dir, args)
	})
	defer restore()
	view.navigateToSelected()
	if calls != 0 || !got.Now.Equal(loaded.Now) || !view.meta[0].IsRead {
		t.Errorf("open: git processes = %d, Now of the mark = %v, read = %v, want 0, the time of the load %v and true", calls, got.Now, view.meta[0].IsRead, loaded.Now)
	}
}
