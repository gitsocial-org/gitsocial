// view_lists_value_test.go - Tests that the pm lists take the user from the value of their load
package tuipm

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestListViews_mineKeyUsesTheValueOfTheLoad checks that the "m" key of the issue, milestone, sprint and board views keeps the items of the user of the last load, compared by the key of the person.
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
	keyed := newIssuesView(t.TempDir())
	keyed.Update(issuesLoadedMsg{Workspace: gitmsg.Workspace{Email: "\u00e9mile@example.com"}, Issues: []pm.Issue{
		{ID: "#commit:eee000000001", Assignees: []string{" \u00e9mile@Example.COM "}},
		{ID: "#commit:eee000000002", Assignees: []string{"\u00c9mile@example.com"}},
	}}, state)
	pressKey(keyed, 'm', state)
	if got := keyed.cardList.Items(); len(got) != 1 || !strings.Contains(got[0].ItemID(), "eee000000001") {
		t.Errorf("issues after the mine key = %d, want the 1 issue whose assignee has the key of the user; a non-ASCII letter in another case is another person", len(got))
	}
}

// TestListViews_personKey checks that the "m" key of the milestone and sprint views, the mine rule of the board and the me mark of the issue, milestone and sprint cards find the user in another case of the email.
func TestListViews_personKey(t *testing.T) {
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	const user = "alice@example.com"
	ws := gitmsg.Workspace{Email: user}
	mine, other := resolve.Author{Email: "Alice@Example.COM"}, resolve.Author{Email: "bob@example.com"}
	milestones := newMilestonesView(t.TempDir())
	milestones.Update(milestonesLoadedMsg{Workspace: ws, Milestones: []pm.Milestone{{ID: "#commit:bbb000000001", Author: mine}, {ID: "#commit:bbb000000002", Author: other}}}, state)
	pressKey(milestones, 'm', state)
	if got := len(milestones.cardList.Items()); got != 1 {
		t.Errorf("milestones after the mine key = %d, want the 1 milestone of the user", got)
	}
	sprints := newSprintsView(t.TempDir())
	sprints.Update(sprintsLoadedMsg{Workspace: ws, Sprints: []pm.Sprint{{ID: "#commit:ccc000000001", Author: mine}, {ID: "#commit:ccc000000002", Author: other}}}, state)
	pressKey(sprints, 'm', state)
	if got := len(sprints.cardList.Items()); got != 1 {
		t.Errorf("sprints after the mine key = %d, want the 1 sprint of the user", got)
	}
	if !isIssueMine(pm.Issue{Author: mine}, user) || !isIssueMine(pm.Issue{Author: other, Assignees: []string{"ALICE@example.com"}}, user) || isIssueMine(pm.Issue{Author: other}, user) {
		t.Error("isIssueMine, want true for the author and for an assignee in another case of the email")
	}
	issue := issueToCardWithOptions(pm.Issue{Assignees: []string{"Alice@Example.com"}}, issueToCardOptions{UserEmail: user})
	if !issue.Header.IsAssigned || len(issue.Stats) == 0 || !strings.Contains(issue.Stats[0].Text, "me") {
		t.Errorf("issue card = %+v, want the me mark", issue.Header)
	}
	if !milestoneToCardWithOptions(pm.Milestone{Author: mine}, milestoneToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("milestone card has no me mark")
	}
	if !sprintToCardWithOptions(pm.Sprint{Author: mine}, sprintToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("sprint card has no me mark")
	}
}
