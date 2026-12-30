// view_lists_value_test.go - Tests that the pm lists take the user from the value of their load
package tuipm

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestListViews_mineKeyUsesTheValueOfTheLoad checks that the "m" key of the issue, milestone, sprint and board views keeps the items of the user of the last load, also when the email changes after the load, compared by the key of the person.
func TestListViews_mineKeyUsesTheValueOfTheLoad(t *testing.T) {
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	ws := gitmsg.Workspace{Email: "alice@example.com"}
	mine, other := resolve.Author{Email: "alice@example.com"}, resolve.Author{Email: "bob@example.com"}
	for _, kind := range listKinds {
		if got, want := mineAfterTheKey(t, kind, listUser); len(got) != 1 || got[0] != want {
			t.Errorf("%s after the mine key = %v, want the 1 item %s of the user of the load", kind.name, got, want)
		}
	}
	board := newBoardView(t.TempDir())
	board.Update(boardLoadedMsg{Workspace: ws, Framework: "kanban", Board: pm.BoardView{Columns: []pm.BoardColumn{{Name: "Open", Issues: []pm.Issue{{ItemHead: resolve.ItemHead{ID: "#commit:ddd000000001", Author: mine}}, {ItemHead: resolve.ItemHead{ID: "#commit:ddd000000002", Author: other}}}}}}}, state)
	pressKey(board, 'm', state)
	if got := len(board.board.Columns[0].Issues); got != 1 {
		t.Errorf("board issues after the mine key = %d, want the 1 issue of the user of the load", got)
	}
	workdir := newListWorkspace(t)
	if _, err := git.ExecGit(workdir, []string{"config", "user.email", "\u00e9mile@example.com"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	ids := seedListRows(t, issueKind, listRow{index: 1, state: "open", author: " \u00e9mile@Example.COM "}, listRow{index: 2, state: "open", author: "\u00c9mile@example.com"})
	keyed := newIssuesView(workdir)
	keyedState := newListState(keyed, tuicore.Location{Path: issueKind.path})
	runList(keyed, keyedState, keyed.Activate(keyedState))
	if _, err := git.ExecGit(workdir, []string{"config", "user.email", "bob@example.com"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	runList(keyed, keyedState, sendListKey(keyed, keyedState, "m"))
	if got := listIDs(keyed); len(got) != 1 || got[0] != ids[1] {
		t.Errorf("issues after the mine key = %v, want the 1 issue %s whose assignee has the key of the user; a non-ASCII letter in another case is another person", got, ids[1])
	}
}

// TestListViews_personKey checks that the "m" key of the milestone, sprint and issue views, the mine rule of the board and the me mark of the issue, milestone and sprint cards find the user in another case of the email.
func TestListViews_personKey(t *testing.T) {
	const user = "alice@example.com"
	mine, other := resolve.Author{Email: "Alice@Example.COM"}, resolve.Author{Email: "bob@example.com"}
	for _, kind := range listKinds {
		if got, want := mineAfterTheKey(t, kind, "Test@Test.COM"); len(got) != 1 || got[0] != want {
			t.Errorf("%s after the mine key = %v, want the 1 item %s of the user", kind.name, got, want)
		}
	}
	if !isIssueMine(pm.Issue{ItemHead: resolve.ItemHead{Author: mine}}, user) || !isIssueMine(pm.Issue{ItemHead: resolve.ItemHead{Author: other}, Assignees: []string{"ALICE@example.com"}}, user) || isIssueMine(pm.Issue{ItemHead: resolve.ItemHead{Author: other}}, user) {
		t.Error("isIssueMine, want true for the author and for an assignee in another case of the email")
	}
	issue := issueToCardWithOptions(pm.Issue{Assignees: []string{"Alice@Example.com"}}, issueToCardOptions{UserEmail: user})
	if !issue.Header.IsAssigned || len(issue.Stats) == 0 || !strings.Contains(issue.Stats[0].Text, "me") {
		t.Errorf("issue card = %+v, want the me mark", issue.Header)
	}
	if !milestoneToCardWithOptions(pm.Milestone{ItemHead: resolve.ItemHead{Author: mine}}, milestoneToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("milestone card has no me mark")
	}
	if !sprintToCardWithOptions(pm.Sprint{ItemHead: resolve.ItemHead{Author: mine}}, sprintToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("sprint card has no me mark")
	}
}
