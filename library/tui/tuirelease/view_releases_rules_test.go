// view_releases_rules_test.go - Tests of the rules of the paged list in the release list
package tuirelease

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// tenOldest is a search that matches the subjects of the releases 0 to 9.
const tenOldest = "r0000000000"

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
func countLoads(view releaseListView, state *tuicore.State, cmd tea.Cmd) int {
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

// search opens the search, types a query and runs the command of each key but the last, and returns the command of the last key.
func search(view releaseListView, state *tuicore.State, query string) tea.Cmd {
	sendKey(view, state, "/")
	for _, r := range query[:len(query)-1] {
		runList(view, state, sendKey(view, state, string(r)))
	}
	return sendKey(view, state, query[len(query)-1:])
}

// TestPagedList_nextPageKeepsTheFilter checks that with a search on the next page loads with no key and adds only the rows that match, and that enter gives the count of the matches as the total of the source.
func TestPagedList_nextPageKeepsTheFilter(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	ids := seedReleases(t, indexes(tuicore.PageSize+12)...)
	view, state := openReleases(workdir)
	runList(view, state, search(view, state, tenOldest))
	runList(view, state, sendKey(view, state, "enter"))
	runList(view, state, view.LoadMorePosts())
	got := listIDs(view)
	for i, id := range got {
		if i > 9 || id != ids[9-i] {
			t.Errorf("row %d with the search on = %s, want the release %s", i+1, id, ids[9-i])
		}
	}
	if len(got) != 10 || !strings.HasSuffix(view.Title(), "· /"+tenOldest+" · 1/10") {
		t.Errorf("with the search on: %d rows, title %q; want the 10 rows that match and row 1 selected", len(got), view.Title())
	}
	if open := sendKey(view, state, "enter"); open == nil {
		t.Error("enter with the search on opens nothing")
	} else if msg, _ := open().(tuicore.NavigateMsg); msg.SourceTotal != 10 {
		t.Errorf("enter with the search on: source total %d, want the 10 matches", msg.SourceTotal)
	}
}

// TestPagedList_refreshWithAFilterKeepsTheLoadedRows checks that r with a search on loads each loaded row again, also when the matches fill the screen, so the rows stay after esc.
func TestPagedList_refreshWithAFilterKeepsTheLoadedRows(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, indexes(2*tuicore.PageSize)...)
	view, state := openReleases(workdir)
	runList(view, state, view.LoadMorePosts())
	runList(view, state, search(view, state, "tag-01"))
	runList(view, state, sendKey(view, state, "enter"))
	runList(view, state, sendKey(view, state, "r"))
	sendKey(view, state, "/")
	sendKey(view, state, "esc")
	if got := view.GetItemCount(); got != 2*tuicore.PageSize {
		t.Errorf("r with the search on, then esc: %d rows, want the %d loaded rows", got, 2*tuicore.PageSize)
	}
}

// TestPagedList_titleCountsTheFilter checks that with a filter on the title counts the rows that match, with + while more pages exist.
func TestPagedList_titleCountsTheFilter(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, indexes(tuicore.PageSize+5)...)
	view, state := openReleases(workdir)
	next := search(view, state, tenOldest)
	if got := view.Title(); !strings.HasSuffix(got, " · 1/5+") {
		t.Errorf("with the search on and a page to load: title %q, want 1/5+", got)
	}
	runList(view, state, next)
	if got := view.Title(); !strings.HasSuffix(got, " · 1/10") {
		t.Errorf("with the search on and each page loaded: title %q, want 1/10", got)
	}
}

// TestPagedList_failedLoadShowsTheError checks that a failed first load shows its error and the empty text, that a load that succeeds clears that error, and that a failed refresh keeps the rows and the next page.
func TestPagedList_failedLoadShowsTheError(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, indexes(tuicore.PageSize+3)...)
	repair := breakView(t, "release_items_resolved")
	view, state := openReleases(workdir)
	if out := renderList(view, state); state.MessageType != tuicore.MessageTypeError || state.Message == "" || !strings.Contains(out, "No releases found") {
		t.Errorf("failed first load: message %q, want the error and the empty text:\n%s", state.Message, out)
	}
	repair()
	runList(view, state, view.Refresh(state))
	if view.GetItemCount() != tuicore.PageSize || state.Message != "" {
		t.Fatalf("load after a repair: %d rows, message %q; want %d rows and no error", view.GetItemCount(), state.Message, tuicore.PageSize)
	}
	repair = breakView(t, "release_items_resolved")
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

// TestPagedList_lateLoadIsDropped checks that a next page that arrives after r is not added to the list of r.
func TestPagedList_lateLoadIsDropped(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, indexes(tuicore.PageSize+5)...)
	view, state := openReleases(workdir)
	late := view.LoadMorePosts()
	if late == nil {
		t.Fatal("the first page has no next page")
	}
	runList(view, state, sendKey(view, state, "r"))
	runList(view, state, late)
	if got := view.GetItemCount(); got != tuicore.PageSize {
		t.Errorf("after r and a late next page: %d rows; want the %d rows of the first page", got, tuicore.PageSize)
	}
}

// TestPagedList_footerEqualsKeys checks that each footer row of the list that the view owns changes the view.
func TestPagedList_footerEqualsKeys(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, indexes(3)...)
	view, state := openReleases(workdir)
	footer := renderList(view, state)
	for _, binding := range view.Bindings() {
		if binding.Key == "p" || binding.Key == "L" {
			continue
		}
		shown := binding.Key == "/" || strings.Contains(footer, binding.Key+":"+binding.Label)
		fresh, freshState := openReleases(workdir)
		before := fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
		cmd := sendKey(fresh, freshState, binding.Key)
		acts := cmd != nil || before != fmt.Sprint(fresh.Title(), fresh.IsInputActive(), listIDs(fresh))
		if shown != acts {
			t.Errorf("key %s is in the footer %v and changes the view %v; want both or neither", binding.Key, shown, acts)
		}
	}
}

// TestPagedList_autoLoadsStopAtTheBound checks that a search key with no match loads at most 5 pages for one key, with a text that names the key that loads 5 more.
func TestPagedList_autoLoadsStopAtTheBound(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	const count = 10*tuicore.PageSize + 50
	seedReleases(t, indexes(count)...)
	view, state := openReleases(workdir)
	chain := search(view, state, "q")
	if body := renderList(view, state); !strings.Contains(body, "Loading releases...") {
		t.Errorf("while the chain loads: %q, want the loading text", body)
	}
	if got := countLoads(view, state, chain); got != 5 {
		t.Errorf("loads of one key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, fmt.Sprintf("No match in the first %d releases; press j to search more", 6*tuicore.PageSize)) {
		t.Errorf("after the chain: %q, want the text of the bound", body)
	}
	if got := countLoads(view, state, sendKey(view, state, "j")); got != 5 {
		t.Errorf("loads of the j key = %d, want 5", got)
	}
	if body := renderList(view, state); !strings.Contains(body, "No releases found") {
		t.Errorf("after each page: %q, want the empty text", body)
	}
}

// TestPagedList_nextPageAfterADroppedPage checks that j on the last row loads the next page when a refresh dropped the page that the row started.
func TestPagedList_nextPageAfterADroppedPage(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	const count = tuicore.PageSize + 50
	seedReleases(t, indexes(count)...)
	view, state := openReleases(workdir)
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
