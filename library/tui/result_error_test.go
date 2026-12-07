// result_error_test.go - A push, a fetch or an import that ends with an error refreshes the view, because a part of the work can be done
package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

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
