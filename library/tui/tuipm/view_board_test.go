// view_board_test.go - Tests for the lanes of the board view through resolve
package tuipm

import (
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestBoardView_lanes asserts the lanes of the board view: resolve.LaneOrder gives a priority outside the known values after them and the lane none last, and resolve.LaneValue gives the display author, the handle of an origin email included.
func TestBoardView_lanes(t *testing.T) {
	issue := func(id, name string, origin *protocol.Origin, labels ...pm.Label) pm.Issue {
		return pm.Issue{ID: id, Author: resolve.Author{Name: name, Email: "x@example.com"}, Origin: origin, Labels: labels}
	}
	v := &boardView{board: pm.BoardView{Columns: []pm.BoardColumn{
		{Name: "Open", Issues: []pm.Issue{issue("a", "Carol", nil, pm.Label{Scope: "priority", Value: "urgent"}), issue("b", "Ada", nil)}},
		{Name: "Closed", Issues: []pm.Issue{issue("c", "Bob", &protocol.Origin{AuthorEmail: "dave@example.com"}, pm.Label{Scope: "priority", Value: "high"})}},
	}}}
	v.prefs.SwimlaneField = "priority"
	if got, want := v.getSwimlaneOrder(), []string{"high", "urgent", ""}; !slices.Equal(got, want) {
		t.Errorf("priority lanes = %v, want %v", got, want)
	}
	v.prefs.SwimlaneField = "author"
	if got, want := v.getSwimlaneOrder(), []string{"@dave", "Ada", "Carol"}; !slices.Equal(got, want) {
		t.Errorf("author lanes = %v, want %v", got, want)
	}
}

// TestBoardView_keepsTheValueOfTheLoad: a board load sets the value and the framework that the title names.
func TestBoardView_keepsTheValueOfTheLoad(t *testing.T) {
	v := newBoardView("")
	ws := gitmsg.Workspace{RepoURL: "https://example.com/owner/repo"}
	v.Update(boardLoadedMsg{Workspace: ws, Framework: "kanban"}, &tuicore.State{})
	if v.ws.RepoURL != ws.RepoURL || !strings.Contains(v.Title(), "Kanban") {
		t.Errorf("after a load: RepoURL = %q, title = %q, want %q and the framework kanban", v.ws.RepoURL, v.Title(), ws.RepoURL)
	}
}
