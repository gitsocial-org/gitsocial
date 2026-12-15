// result_error_test.go - A push, a fetch or an import that ends with an error refreshes the view, because a part of the work can be done
package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// refreshCountView is a view that counts the calls of its Refresh.
type refreshCountView struct{ refreshes int }

func (v *refreshCountView) Update(tea.Msg, *tuicore.State) tea.Cmd { return nil }
func (v *refreshCountView) Render(*tuicore.State) string           { return "" }
func (v *refreshCountView) Activate(*tuicore.State) tea.Cmd        { return nil }
func (v *refreshCountView) Refresh(*tuicore.State) tea.Cmd {
	v.refreshes++
	return nil
}

// TestResultWithAnError_refreshesTheView sends a push, a fetch and an import result with an error, and finds a refresh of the view and the error in the status line.
func TestResultWithAnError_refreshesTheView(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, row := range []struct {
		name string
		msg  tea.Msg
		want string
	}{
		{"push", tuisocial.PushCompletedMsg{Err: errors.New("remote backup: connection refused")}, "Push failed: remote backup: connection refused"},
		{"fetch", tuisocial.FetchCompletedMsg{Err: errors.New("fetch of a list member failed")}, "Fetch failed: fetch of a list member failed"},
		{"import", importCompletedMsg{Err: errors.New("forge rate limit")}, "Import failed: forge rate limit"},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := NewModel(workdir, t.TempDir())
			view := &refreshCountView{}
			m.host.AddView("/stub", view)
			m.host.State().Router = tuicore.NewRouter(tuicore.Location{Path: "/stub"})
			m.Update(row.msg)
			if view.refreshes != 1 {
				t.Errorf("refreshes of the view = %d, want 1", view.refreshes)
			}
			if got := m.host.State().Message; got != row.want {
				t.Errorf("status line = %q, want %q", got, row.want)
			}
		})
	}
}

// TestFetchWithAnError_showsTheNewItems: a fetch with new items and an error shows the summary of the new items and the count of the errors as a warning, and a fetch with an error and nothing new shows the count only.
func TestFetchWithAnError_showsTheNewItems(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	failed := fetch.Stats{Items: 3, Errors: []fetch.Error{{Repository: "https://example.com/team/fork", Error: "access denied"}}}
	for _, row := range []struct {
		msg  tuisocial.FetchCompletedMsg
		want string
	}{
		{tuisocial.FetchCompletedMsg{Stats: failed, Breakdown: map[string]int{"social": 2, "pm": 1}}, "Fetched 2 discussions, 1 PM (1 errors)"},
		{tuisocial.FetchCompletedMsg{Stats: fetch.Stats{Errors: failed.Errors}}, "Fetch complete (1 errors)"},
	} {
		m := NewModel(workdir, t.TempDir())
		m.Update(row.msg)
		if got, kind := m.host.State().Message, m.host.State().MessageType; got != row.want || kind != tuicore.MessageTypeWarning {
			t.Errorf("status line = %q of type %d, want %q as a warning", got, kind, row.want)
		}
	}
}

// TestAutoFetch_logsARepeatedErrorOnce: an automatic fetch logs the error of a repository only when it differs from the cycle before, and a fetch that the user starts logs each error.
func TestAutoFetch_logsARepeatedErrorOnce(t *testing.T) {
	testutil.OpenTempCache(t, "")
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	m := NewModel(workdir, t.TempDir())
	failed := func(text string) fetch.Stats {
		return fetch.Stats{Errors: []fetch.Error{{Repository: "https://example.com/team/app", Error: text}}}
	}
	for i, step := range []struct {
		msg  tuisocial.FetchCompletedMsg
		logs int
	}{
		{tuisocial.FetchCompletedMsg{Auto: true, Stats: failed("no answer")}, 1},
		{tuisocial.FetchCompletedMsg{Auto: true, Stats: failed("no answer")}, 1},
		{tuisocial.FetchCompletedMsg{Auto: true, Stats: failed("refused")}, 2},
		{tuisocial.FetchCompletedMsg{Stats: failed("refused")}, 3},
		{tuisocial.FetchCompletedMsg{Auto: true}, 3},
		{tuisocial.FetchCompletedMsg{Auto: true, Stats: failed("refused")}, 4},
	} {
		m.Update(step.msg)
		if got := m.host.State().ErrorLogCount(); got != step.logs {
			t.Errorf("step %d: log entries = %d, want %d", i, got, step.logs)
		}
		if len(step.msg.Stats.Errors) > 0 && m.host.State().Message != "Fetch complete (1 errors)" {
			t.Errorf("step %d: status line = %q, want the count of the errors", i, m.host.State().Message)
		}
	}
}
