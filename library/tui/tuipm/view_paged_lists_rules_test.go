// view_paged_lists_rules_test.go - Tests of the rules of the paged list in the milestone, sprint and issue lists
package tuipm

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// filterRows are 110 open rows: the newest row and the five oldest rows are of the user, so page 1 has one and page 2 has five.
func filterRows(kind listKind) []listRow {
	const count = tuicore.PageSize + 10
	return openRows(kind, count, func(i int) bool { return i < 5 || i == count-1 })
}

// TestPagedList_nextPageKeepsTheFilter checks that with "mine" on the next page loads with no key and adds only the rows of the user, with the selection on row 1, and that enter gives the count of the matches as the total of the source.
func TestPagedList_nextPageKeepsTheFilter(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			ids := seedListRows(t, kind, filterRows(kind)...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			runList(view, state, sendListKey(view, state, "m"))
			runList(view, state, view.LoadMorePosts())
			mine := map[string]bool{ids[0]: true, ids[1]: true, ids[2]: true, ids[3]: true, ids[4]: true, ids[tuicore.PageSize+9]: true}
			got := listIDs(view)
			for _, id := range got {
				if !mine[id] {
					t.Errorf("with mine on the list has %s of another person", id)
				}
			}
			if len(got) != len(mine) || !strings.Contains(view.Title(), "· Mine · 1/") {
				t.Errorf("with mine on: %d rows, title %q; want the %d rows of the user and row 1 selected", len(got), view.Title(), len(mine))
			}
			if open := sendListKey(view, state, "enter"); open == nil {
				t.Error("enter with mine on opens nothing")
			} else if msg, _ := open().(tuicore.NavigateMsg); msg.SourceTotal != len(mine) {
				t.Errorf("enter with mine on: source total %d, want the %d matches", msg.SourceTotal, len(mine))
			}
		})
	}
}

// TestPagedList_refreshWithAFilterKeepsTheLoadedRows checks that r with "mine" on loads each loaded row again, also when the matches fill the screen, so the rows stay after "mine" goes off.
func TestPagedList_refreshWithAFilterKeepsTheLoadedRows(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, openRows(kind, 2*tuicore.PageSize, func(i int) bool { return i%10 == 0 })...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			runList(view, state, view.LoadMorePosts())
			runList(view, state, sendListKey(view, state, "m"))
			runList(view, state, sendListKey(view, state, "r"))
			runList(view, state, sendListKey(view, state, "m"))
			if got := view.GetItemCount(); got != 2*tuicore.PageSize {
				t.Errorf("r with mine on, then mine off: %d rows, want the %d loaded rows", got, 2*tuicore.PageSize)
			}
		})
	}
}

// TestPagedList_titleCountsTheFilter checks that with a filter on the title counts the rows that match, with + while more pages exist.
func TestPagedList_titleCountsTheFilter(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, filterRows(kind)...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			next := sendListKey(view, state, "m")
			if got := view.Title(); !strings.HasSuffix(got, "· Mine · 1/1+") {
				t.Errorf("with mine on and a page to load: title %q, want 1/1+", got)
			}
			runList(view, state, next)
			if got := view.Title(); !strings.HasSuffix(got, "· Mine · 1/6") {
				t.Errorf("with mine on and each page loaded: title %q, want 1/6", got)
			}
		})
	}
}

// breakPMItems drops the view that the pm readers read, and returns the function that makes it again.
func breakPMItems(t *testing.T) func() {
	t.Helper()
	create, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var text string
		err := db.QueryRow("SELECT sql FROM sqlite_master WHERE name = 'pm_items_resolved'").Scan(&text)
		return text, err
	})
	if err != nil {
		t.Fatalf("read the pm view: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP VIEW pm_items_resolved"); return err }); err != nil {
		t.Fatalf("drop the pm view: %v", err)
	}
	return func() {
		if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(create); return err }); err != nil {
			t.Fatalf("create the pm view: %v", err)
		}
	}
}

// TestPagedList_failedLoadShowsTheError checks that a failed first load shows its error and the empty text, that a load that succeeds clears that error, and that a failed refresh keeps the rows and the next page.
func TestPagedList_failedLoadShowsTheError(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, openRows(kind, tuicore.PageSize+3, func(int) bool { return false })...)
			repair := breakPMItems(t)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			if out := renderList(view, state); state.MessageType != tuicore.MessageTypeError || state.Message == "" || strings.Contains(out, "Loading") || !strings.Contains(out, kind.emptyOpen) {
				t.Errorf("failed first load: message %q, want the error and the empty text:\n%s", state.Message, out)
			}
			repair()
			runList(view, state, view.Refresh(state))
			if view.GetItemCount() != tuicore.PageSize || state.Message != "" {
				t.Fatalf("load after a repair: %d rows, message %q; want %d rows and no error", view.GetItemCount(), state.Message, tuicore.PageSize)
			}
			repair = breakPMItems(t)
			runList(view, state, view.Refresh(state))
			if view.GetItemCount() != tuicore.PageSize || state.MessageType != tuicore.MessageTypeError {
				t.Errorf("failed refresh: %d rows, message %q; want the %d rows and the error", view.GetItemCount(), state.Message, tuicore.PageSize)
			}
			repair()
			runList(view, state, view.LoadMorePosts())
			if view.GetItemCount() != tuicore.PageSize+3 {
				t.Errorf("next page after a failed refresh: %d rows, want %d", view.GetItemCount(), tuicore.PageSize+3)
			}
		})
	}
}

// TestPagedList_lateLoadIsDropped checks that a next page that arrives after F is not added to the list of F.
func TestPagedList_lateLoadIsDropped(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, openRows(kind, tuicore.PageSize+5, func(int) bool { return false })...)
			seedListRows(t, kind, listRow{index: tuicore.PageSize + 10, state: kind.closed, author: "bob@example.com"})
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			late := view.LoadMorePosts()
			if late == nil {
				t.Fatal("the first page has no next page")
			}
			runList(view, state, sendListKey(view, state, "F"))
			runList(view, state, late)
			if got := view.GetItemCount(); got != tuicore.PageSize || !strings.Contains(view.Title(), "All") {
				t.Errorf("after F and a late next page: %d rows, title %q; want the %d rows of the first page of All", got, view.Title(), tuicore.PageSize)
			}
		})
	}
}

// TestPagedList_footerEqualsKeys checks that each footer row of a list changes the view, and that the list of another repository has no n row.
func TestPagedList_footerEqualsKeys(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, openRows(kind, 3, func(i int) bool { return i == 0 })...)
			for _, remote := range []bool{false, true} {
				loc := tuicore.Location{Path: kind.path}
				if remote {
					loc.Params = map[string]string{"url": listWorkspaceURL, "branch": "gitmsg/pm"}
				}
				view := kind.newView(workdir)
				state := newListState(view, loc)
				runList(view, state, view.Activate(state))
				footer := renderList(view, state)
				for _, binding := range view.Bindings() {
					if binding.Key == "p" {
						continue
					}
					shown := strings.Contains(footer, binding.Key+":"+binding.Label)
					if binding.Key == "/" {
						shown = true
					}
					fresh := kind.newView(workdir)
					freshState := newListState(fresh, loc)
					runList(fresh, freshState, fresh.Activate(freshState))
					before := fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
					cmd := sendListKey(fresh, freshState, binding.Key)
					acts := cmd != nil || before != fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
					if shown != acts {
						t.Errorf("remote %v: key %s is in the footer %v and changes the view %v; want both or neither", remote, binding.Key, shown, acts)
					}
				}
				if remote && strings.Contains(footer, "n:new") {
					t.Errorf("the list of another repository shows n:new:\n%s", footer)
				}
			}
		})
	}
}

// TestListViews_allListsEachState checks that "show all" of the milestone, sprint and issue lists has no state filter, so an item with another state is listed.
func TestListViews_allListsEachState(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			id := seedListRows(t, kind, listRow{index: 1, state: "on-hold", author: "bob@example.com"})[1]
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			runList(view, state, sendListKey(view, state, "F"))
			if got := listIDs(view); len(got) != 1 || got[0] != id || !strings.HasSuffix(view.Title(), "· 1/1") {
				t.Errorf("All: rows %v, title %q; want the item in state on-hold", got, view.Title())
			}
		})
	}
}

// TestPagedList_resultOfAnotherListIsDropped checks that the sprint list drops a result of a load of the milestone list.
func TestPagedList_resultOfAnotherListIsDropped(t *testing.T) {
	workdir := newListWorkspace(t)
	seedListRows(t, listKinds[0], openRows(listKinds[0], 2, func(int) bool { return false })...)
	milestones, sprints := listKinds[0].newView(workdir), listKinds[1].newView(workdir)
	milestoneState := newListState(milestones, tuicore.Location{Path: listKinds[0].path})
	sprintState := newListState(sprints, tuicore.Location{Path: listKinds[1].path})
	result := milestones.Activate(milestoneState)()
	sprints.Activate(sprintState)
	sprints.Update(result, sprintState)
	if out := renderList(sprints, sprintState); sprints.GetItemCount() != 0 || !strings.Contains(out, "Loading sprints...") {
		t.Errorf("the sprint list took a result of the milestone list: %d rows:\n%s", sprints.GetItemCount(), out)
	}
}

// countLoads feeds the messages of a command to a view, as runList does, and returns the count of the load results.
func countLoads(view listView, state *tuicore.State, cmd tea.Cmd) int {
	loads := 0
	for queue := []tea.Cmd{cmd}; len(queue) > 0; queue = queue[1:] {
		if queue[0] == nil {
			continue
		}
		msg := queue[0]()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		if msg == nil || !strings.Contains(fmt.Sprintf("%T", msg), "pagedLoadedMsg") {
			continue
		}
		loads++
		queue = append(queue, view.Update(msg, state))
	}
	return loads
}

// TestPagedList_autoLoadsStopAtTheBound checks that a filter with no match loads at most 5 pages for one key, with a text that names the key that loads 5 more.
func TestPagedList_autoLoadsStopAtTheBound(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			const count = 10*tuicore.PageSize + 50
			seedListRows(t, kind, openRows(kind, count, func(int) bool { return false })...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			loading := "Loading " + strings.ToLower(kind.noun) + "..."
			chain := sendListKey(view, state, "m")
			if body := renderList(view, state); !strings.Contains(body, loading) || strings.Contains(body, kind.emptyOpen) {
				t.Errorf("while the chain loads: %q, want %q", body, loading)
			}
			if got := countLoads(view, state, chain); got != 5 {
				t.Errorf("loads of one key = %d, want 5", got)
			}
			stopped := fmt.Sprintf("No match in the first %d %s; press j to search more", 6*tuicore.PageSize, strings.ToLower(kind.noun))
			if body := renderList(view, state); !strings.Contains(body, stopped) {
				t.Errorf("after the chain: %q, want %q", body, stopped)
			}
			if got := countLoads(view, state, sendListKey(view, state, "j")); got != 5 {
				t.Errorf("loads of the j key = %d, want 5", got)
			}
			if body := renderList(view, state); !strings.Contains(body, kind.emptyOpen) {
				t.Errorf("after each page: %q, want %q", body, kind.emptyOpen)
			}
		})
	}
}

// TestPagedList_escAndAFilterChangeStopTheChain checks that a page that arrives after esc or after "mine" goes off starts no load.
func TestPagedList_escAndAFilterChangeStopTheChain(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			seedListRows(t, kind, openRows(kind, 3*tuicore.PageSize, func(int) bool { return false })...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			chain := sendListKey(view, state, "m")
			if chain == nil {
				t.Fatal("m starts no load")
			}
			sendListKey(view, state, "/")
			sendListKey(view, state, "z")
			sendListKey(view, state, "esc")
			if next := view.Update(chain(), state); next != nil {
				t.Errorf("a page after esc starts a load")
			}
			view = kind.newView(workdir)
			state = newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			chain = sendListKey(view, state, "m")
			sendListKey(view, state, "m")
			if next := view.Update(chain(), state); next != nil {
				t.Errorf("a page after mine goes off starts a load")
			}
		})
	}
}

// TestPagedList_nextPageAfterADroppedPage checks that j on the last row loads the next page when a refresh dropped the page that the row started.
func TestPagedList_nextPageAfterADroppedPage(t *testing.T) {
	for _, kind := range listKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			const count = tuicore.PageSize + 50
			seedListRows(t, kind, openRows(kind, count, func(int) bool { return false })...)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			var late tea.Cmd
			for range tuicore.PageSize - 1 {
				if cmd := sendListKey(view, state, "j"); cmd != nil && late == nil {
					if batch, ok := cmd().(tea.BatchMsg); ok {
						late = batch[len(batch)-1]
					}
				}
			}
			if late == nil {
				t.Fatal("no page load on the way to the last row")
			}
			runList(view, state, view.Refresh(state))
			if next := view.Update(late(), state); next != nil || view.GetItemCount() != tuicore.PageSize {
				t.Fatalf("the page of the old load: %d rows, want it dropped", view.GetItemCount())
			}
			runList(view, state, sendListKey(view, state, "j"))
			if got := view.GetItemCount(); got != count {
				t.Errorf("j on the last row after the refresh = %d rows, want %d", got, count)
			}
		})
	}
}

// TestIssuesList_autoLoadsStopAtTheBoundOverForkRows checks the bound of 5 loads and its texts on the issue list, where a registered fork mirrors each issue and its rows drop.
func TestIssuesList_autoLoadsStopAtTheBoundOverForkRows(t *testing.T) {
	workdir := workspaceWithFork(t)
	const count = 10*tuicore.PageSize + 50
	seedIssues(t, []protocol.RepoID{listWorkspaceURL, issueForkURL}, issueHashes(count, func(i int) int { return i }), secondsFrom, "bob@example.com")
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	chain := sendListKey(view, state, "m")
	if body := renderList(view, state); !strings.Contains(body, "Loading issues...") {
		t.Errorf("while the chain loads: %q, want the loading text", body)
	}
	if got := countLoads(view, state, chain); got != 5 {
		t.Errorf("loads of one key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, fmt.Sprintf("No match in the first %d issues; press j to search more", 6*tuicore.PageSize)) {
		t.Errorf("after the chain: %q, want the text of the bound", body)
	}
	if got := countLoads(view, state, sendListKey(view, state, "j")); got != 5 {
		t.Errorf("loads of the j key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, "No open issues") || !strings.HasSuffix(view.Title(), "Open Issues · Mine") {
		t.Errorf("after each page: title %q, %q; want the empty text", view.Title(), body)
	}
}
