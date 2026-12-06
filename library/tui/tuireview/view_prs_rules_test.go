// view_prs_rules_test.go - Tests of the rules of the paged list in the pull request list
package tuireview

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// breakView drops a view of the cache, and returns the function that makes it again.
func breakView(t *testing.T, name string) func() {
	t.Helper()
	create, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var text string
		err := db.QueryRow("SELECT sql FROM sqlite_master WHERE name = ?", name).Scan(&text)
		return text, err
	})
	if err != nil {
		t.Fatalf("read the view %s: %v", name, err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP VIEW " + name); return err }); err != nil {
		t.Fatalf("drop the view %s: %v", name, err)
	}
	return func() {
		if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(create); return err }); err != nil {
			t.Fatalf("create the view %s: %v", name, err)
		}
	}
}

// countLoads feeds the messages of a command to a view, as runList does, and returns the count of the load results.
func countLoads(view prListView, state *tuicore.State, cmd tea.Cmd) int {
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
		if msg == nil || !strings.Contains(fmt.Sprintf("%T", msg), "oadedMsg") {
			continue
		}
		loads++
		queue = append(queue, view.Update(msg, state))
	}
	return loads
}

// filterPRRows are 110 open rows: the newest row and the five oldest rows are of the user, so page 1 has one and page 2 has five.
func filterPRRows() []prRow {
	const count = tuicore.PageSize + 10
	return openPRRows(count, func(i int) bool { return i < 5 || i == count-1 })
}

// TestPagedList_nextPageKeepsTheFilter checks that with "mine" on the next page loads with no key and adds only the pull requests of the user, with the selection on row 1, and that enter gives the count of the matches as the total of the source.
func TestPagedList_nextPageKeepsTheFilter(t *testing.T) {
	workdir := newPRWorkspace(t)
	ids := seedPRs(t, prListURL, filterPRRows()...)
	view, state := openPRs(workdir)
	runList(view, state, sendKey(view, state, "m"))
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
	if open := sendKey(view, state, "enter"); open == nil {
		t.Error("enter with mine on opens nothing")
	} else if msg, _ := open().(tuicore.NavigateMsg); msg.SourceTotal != len(mine) {
		t.Errorf("enter with mine on: source total %d, want the %d matches", msg.SourceTotal, len(mine))
	}
}

// TestPagedList_refreshWithAFilterKeepsTheLoadedRows checks that r with "mine" on loads each loaded row again, also when the matches fill the screen, so the rows stay after "mine" goes off.
func TestPagedList_refreshWithAFilterKeepsTheLoadedRows(t *testing.T) {
	workdir := newPRWorkspace(t)
	seedPRs(t, prListURL, openPRRows(2*tuicore.PageSize, func(i int) bool { return i%3 == 0 })...)
	view, state := openPRs(workdir)
	runList(view, state, view.LoadMorePosts())
	runList(view, state, sendKey(view, state, "m"))
	runList(view, state, sendKey(view, state, "r"))
	runList(view, state, sendKey(view, state, "m"))
	if got := view.GetItemCount(); got != 2*tuicore.PageSize {
		t.Errorf("r with mine on, then mine off: %d rows, want the %d loaded rows", got, 2*tuicore.PageSize)
	}
}

// TestPagedList_titleCountsTheFilter checks that with a filter on the title counts the rows that match, with + while more pages exist.
func TestPagedList_titleCountsTheFilter(t *testing.T) {
	workdir := newPRWorkspace(t)
	seedPRs(t, prListURL, filterPRRows()...)
	view, state := openPRs(workdir)
	next := sendKey(view, state, "m")
	if got := view.Title(); !strings.HasSuffix(got, "· Mine · 1/1+") {
		t.Errorf("with mine on and a page to load: title %q, want 1/1+", got)
	}
	runList(view, state, next)
	if got := view.Title(); !strings.HasSuffix(got, "· Mine · 1/6") {
		t.Errorf("with mine on and each page loaded: title %q, want 1/6", got)
	}
}

// TestPagedList_failedLoadShowsTheError checks that a failed first load shows its error and the empty text, that a load that succeeds clears that error, and that a failed refresh keeps the rows and the next page.
func TestPagedList_failedLoadShowsTheError(t *testing.T) {
	workdir := newPRWorkspace(t)
	seedPRs(t, prListURL, openPRRows(tuicore.PageSize+3, func(int) bool { return false })...)
	repair := breakView(t, "review_items_resolved")
	view, state := openPRs(workdir)
	if out := renderList(view, state); state.MessageType != tuicore.MessageTypeError || state.Message == "" || !strings.Contains(out, "No open pull requests") {
		t.Errorf("failed first load: message %q, want the error and the empty text:\n%s", state.Message, out)
	}
	repair()
	runList(view, state, view.Refresh(state))
	if view.GetItemCount() != tuicore.PageSize || state.Message != "" {
		t.Fatalf("load after a repair: %d rows, message %q; want %d rows and no error", view.GetItemCount(), state.Message, tuicore.PageSize)
	}
	repair = breakView(t, "review_items_resolved")
	runList(view, state, view.Refresh(state))
	if view.GetItemCount() != tuicore.PageSize || state.MessageType != tuicore.MessageTypeError {
		t.Errorf("failed refresh: %d rows, message %q; want the %d rows and the error", view.GetItemCount(), state.Message, tuicore.PageSize)
	}
	repair()
	runList(view, state, view.LoadMorePosts())
	if view.GetItemCount() != tuicore.PageSize+3 {
		t.Errorf("next page after a failed refresh: %d rows, want %d", view.GetItemCount(), tuicore.PageSize+3)
	}
}

// TestPagedList_lateLoadIsDropped checks that a next page that arrives after F is not added to the list of F.
func TestPagedList_lateLoadIsDropped(t *testing.T) {
	workdir := newPRWorkspace(t)
	seedPRs(t, prListURL, openPRRows(tuicore.PageSize+5, func(int) bool { return false })...)
	seedPRs(t, prListURL, prRow{index: tuicore.PageSize + 10, state: "closed", author: "bob@example.com"})
	view, state := openPRs(workdir)
	late := view.LoadMorePosts()
	if late == nil {
		t.Fatal("the first page has no next page")
	}
	runList(view, state, sendKey(view, state, "F"))
	runList(view, state, late)
	if got := view.GetItemCount(); got != tuicore.PageSize || !strings.Contains(view.Title(), "All") {
		t.Errorf("after F and a late next page: %d rows, title %q; want the %d rows of the first page of All", got, view.Title(), tuicore.PageSize)
	}
}

// TestPagedList_footerEqualsKeys checks that each footer row of the list changes the view.
func TestPagedList_footerEqualsKeys(t *testing.T) {
	workdir := newPRWorkspace(t)
	seedPRs(t, prListURL, openPRRows(3, func(i int) bool { return i == 0 })...)
	view, state := openPRs(workdir)
	footer := renderList(view, state)
	for _, binding := range view.Bindings() {
		if binding.Key == "p" {
			continue
		}
		shown := binding.Key == "/" || strings.Contains(footer, binding.Key+":"+binding.Label)
		fresh, freshState := openPRs(workdir)
		before := fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
		cmd := sendKey(fresh, freshState, binding.Key)
		acts := cmd != nil || before != fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
		if shown != acts {
			t.Errorf("key %s is in the footer %v and changes the view %v; want both or neither", binding.Key, shown, acts)
		}
	}
}

// TestPagedList_autoLoadsStopAtTheBound checks that a filter with no match loads at most 5 pages for one key, with a text that names the key that loads 5 more.
func TestPagedList_autoLoadsStopAtTheBound(t *testing.T) {
	workdir := newPRWorkspace(t)
	const count = 10*tuicore.PageSize + 50
	seedPRs(t, prListURL, openPRRows(count, func(int) bool { return false })...)
	view, state := openPRs(workdir)
	chain := sendKey(view, state, "m")
	if body := renderList(view, state); !strings.Contains(body, "Loading pull requests...") {
		t.Errorf("while the chain loads: %q, want the loading text", body)
	}
	if got := countLoads(view, state, chain); got != 5 {
		t.Errorf("loads of one key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, fmt.Sprintf("No match in the first %d pull requests; press j to search more", 6*tuicore.PageSize)) {
		t.Errorf("after the chain: %q, want the text of the bound", body)
	}
	if got := countLoads(view, state, sendKey(view, state, "j")); got != 5 {
		t.Errorf("loads of the j key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, "No open pull requests") {
		t.Errorf("after each page: %q, want the empty text", body)
	}
}

// TestPagedList_nextPageAfterADroppedPage checks that j on the last row loads the next page when a refresh dropped the page that the row started.
func TestPagedList_nextPageAfterADroppedPage(t *testing.T) {
	workdir := newPRWorkspace(t)
	const count = tuicore.PageSize + 50
	seedPRs(t, prListURL, openPRRows(count, func(int) bool { return false })...)
	view, state := openPRs(workdir)
	var late tea.Cmd
	for range tuicore.PageSize - 1 {
		if cmd := sendKey(view, state, "j"); cmd != nil && late == nil {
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
	runList(view, state, sendKey(view, state, "j"))
	if got := view.GetItemCount(); got != count {
		t.Errorf("j on the last row after the refresh = %d rows, want %d", got, count)
	}
}
