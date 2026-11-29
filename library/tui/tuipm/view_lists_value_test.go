// view_lists_value_test.go - Tests that the pm lists take the user from the value of their load
package tuipm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestListViews_mineKeyUsesTheValueOfTheLoad checks that the "m" key of the issue, milestone, sprint and board views keeps the items of the user of the last load.
func TestListViews_mineKeyUsesTheValueOfTheLoad(t *testing.T) {
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	ws := gitmsg.Workspace{Email: "alice@example.com"}
	mine, other := resolve.Author{Email: "alice@example.com"}, resolve.Author{Email: "bob@example.com"}
	issues := newIssuesView(t.TempDir())
	issues.Update(issuesLoadedMsg{Workspace: ws, Issues: []pm.Issue{{ID: "#commit:aaa000000001", Assignees: []string{"alice@example.com"}}, {ID: "#commit:aaa000000002", Assignees: []string{"bob@example.com"}}}}, state)
	pressKey(issues, 'm', state)
	if got := len(issues.cardList.Items()); got != 1 {
		t.Errorf("issues after the mine key = %d, want the 1 issue of the user of the load", got)
	}
	milestones := newMilestonesView(t.TempDir())
	milestones.Update(milestonesLoadedMsg{Workspace: ws, Milestones: []pm.Milestone{{ID: "#commit:bbb000000001", Author: mine}, {ID: "#commit:bbb000000002", Author: other}}}, state)
	pressKey(milestones, 'm', state)
	if got := len(milestones.cardList.Items()); got != 1 {
		t.Errorf("milestones after the mine key = %d, want the 1 milestone of the user of the load", got)
	}
	sprints := newSprintsView(t.TempDir())
	sprints.Update(sprintsLoadedMsg{Workspace: ws, Sprints: []pm.Sprint{{ID: "#commit:ccc000000001", Author: mine}, {ID: "#commit:ccc000000002", Author: other}}}, state)
	pressKey(sprints, 'm', state)
	if got := len(sprints.cardList.Items()); got != 1 {
		t.Errorf("sprints after the mine key = %d, want the 1 sprint of the user of the load", got)
	}
	board := newBoardView(t.TempDir())
	board.Update(boardLoadedMsg{Workspace: ws, Framework: "kanban", Board: pm.BoardView{Columns: []pm.BoardColumn{{Name: "Open", Issues: []pm.Issue{{ID: "#commit:ddd000000001", Author: mine}, {ID: "#commit:ddd000000002", Author: other}}}}}}, state)
	pressKey(board, 'm', state)
	if got := len(board.board.Columns[0].Issues); got != 1 {
		t.Errorf("board issues after the mine key = %d, want the 1 issue of the user of the load", got)
	}
}
