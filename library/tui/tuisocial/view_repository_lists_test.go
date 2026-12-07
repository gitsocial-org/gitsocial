// view_repository_lists_test.go - The repository lists view reports a failed load, and shows no list of the repository before
package tuisocial

import (
	"errors"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestRepoListsLoadFailureSurfaces checks that a failed lists load reaches the status bar.
func TestRepoListsLoadFailureSurfaces(t *testing.T) {
	view := newRepoListsView(t.TempDir())
	view.loading = true
	state := &tuicore.State{}
	view.Update(repoListsLoadedMsg{Err: errors.New("get external lists: cache closed")}, state)
	if state.Message != "get external lists: cache closed" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
	if view.loading {
		t.Error("a failed load left the view loading; the panel would keep saying Loading")
	}
}

// TestRepoLists_failedLoadOfASecondRepository: a failed load of repository B shows no list of repository A.
func TestRepoLists_failedLoadOfASecondRepository(t *testing.T) {
	view := newRepoListsView(t.TempDir())
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocRepoLists("https://github.com/user/first"))}
	view.Activate(state)
	view.Update(repoListsLoadedMsg{Lists: []cache.ExternalRepoList{{ListID: "picks-of-first", Name: "Picks of first"}}}, state)
	if got := view.Render(state); !strings.Contains(got, "Picks of first") {
		t.Fatalf("render of A = %q, want its list", got)
	}
	state.Router.Replace(tuicore.LocRepoLists("https://github.com/user/second"))
	view.Activate(state)
	view.Update(repoListsLoadedMsg{Err: errors.New("get external lists: cache closed")}, state)
	if got := view.Render(state); strings.Contains(got, "Picks of first") {
		t.Errorf("render of B after a failed load = %q, want no list of A", got)
	}
}
