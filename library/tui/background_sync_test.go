// background_sync_test.go - The nav panel shows the progress of the history sync, the footer of the view keeps its keys, and a chunk starts no reload
package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// historyLine is the line of the background sync in the nav panel.
var historyLine = regexp.MustCompile(`History \d+ %`)

// syncModel returns a headless model of a new repository at 120x40.
func syncModel(t *testing.T) Model {
	t.Helper()
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	m := NewModel(workdir, t.TempDir())
	m.SetHeadless(true)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return next.(Model)
}

// TestBackgroundSync_indicator: the nav panel shows the line from the first progress message, with the percent of the last one, to the end of the history sync, also with an error, and not during the identity backfill; the footer of the timeline shows its keys.
func TestBackgroundSync_indicator(t *testing.T) {
	for _, end := range []error{nil, errors.New("read the history: disk full")} {
		m := syncModel(t)
		send := func(msg tea.Msg) string {
			t.Helper()
			next, _ := m.Update(msg)
			m = next.(Model)
			return ansi.Strip(m.View().Content)
		}
		steps := []struct {
			msg  tea.Msg
			want string
		}{
			{tuicore.WorkspaceInitializedMsg{}, ""},
			{bgSyncProgressMsg{Processed: 0, Total: 100}, "History 0 %"},
			{bgSyncProgressMsg{Processed: 45, Total: 100}, "History 45 %"},
			{bgSyncProgressMsg{Processed: 2, Total: 3}, "History 66 %"},
			{bgSyncCompletedMsg{Err: end}, ""},
			{bgIdentityDoneMsg{}, ""},
		}
		syncing := true
		for _, step := range steps {
			frame := send(step.msg)
			if got := historyLine.FindString(frame); got != step.want {
				t.Errorf("end %v: after %T the line is %q, want %q:\n%s", end, step.msg, got, step.want, frame)
			}
			if _, ended := step.msg.(bgSyncCompletedMsg); ended {
				syncing = false
			}
			if syncing && (!strings.Contains(frame, "new post") || strings.Contains(frame, "Background sync")) {
				t.Errorf("after %T the footer does not show the keys of the timeline:\n%s", step.msg, frame)
			}
		}
	}
}

// TestBackgroundSync_chunkStartsNoReload: a progress message of the history sync starts no load of the active view, the end of the history sync starts one, and the end of the identity backfill one more.
func TestBackgroundSync_chunkStartsNoReload(t *testing.T) {
	m := syncModel(t)
	view := &refreshCountView{}
	m.host.AddView("/stub", view)
	m.host.State().Router = tuicore.NewRouter(tuicore.Location{Path: "/stub"})
	m.Update(bgSyncProgressMsg{Processed: 0, Total: 100})
	m.Update(bgSyncProgressMsg{Processed: 100, Total: 100})
	if view.refreshes != 0 {
		t.Errorf("refreshes after two progress messages = %d, want 0", view.refreshes)
	}
	m.Update(bgSyncCompletedMsg{})
	if view.refreshes != 1 {
		t.Errorf("refreshes after the end of the history sync = %d, want 1", view.refreshes)
	}
	m.Update(bgIdentityDoneMsg{})
	if view.refreshes != 2 {
		t.Errorf("refreshes after the end of the identity backfill = %d, want 2", view.refreshes)
	}
}
