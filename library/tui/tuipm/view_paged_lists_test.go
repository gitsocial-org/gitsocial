// view_paged_lists_test.go - Tests of the milestone, sprint and issue lists through the surface of a view
package tuipm

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// listView is the surface of a paged list view that the TUI uses.
type listView interface {
	tuicore.View
	Activate(state *tuicore.State) tea.Cmd
	Refresh(state *tuicore.State) tea.Cmd
	SetSize(w, h int)
	LoadMorePosts() tea.Cmd
	GetItemAt(index int) (string, bool)
	GetItemCount() int
	Title() string
	IsInputActive() bool
	Bindings() []tuicore.Binding
}

// listKind is one of the two lists, with the words that it shows.
type listKind struct {
	name, path, glyph, word, noun, typ, open, closed, emptyOpen, emptyAll string
	newView                                                               func(workdir string) listView
}

// issueKind is the issue list, whose "mine" is an assignee.
var issueKind = listKind{name: "issues", path: "/pm/issues", glyph: protocol.TypeGlyph("issue", ""), word: "Open", noun: "Issues", typ: "issue", open: "open", closed: "closed", emptyOpen: "No open issues", emptyAll: "No issues",
	newView: func(workdir string) listView { return newIssuesView(workdir) }}

// surfaceKinds are the lists that the surface tests hold.
var surfaceKinds = append(listKinds[:len(listKinds):len(listKinds)], issueKind)

// listKinds are the milestone and the sprint list.
var listKinds = []listKind{
	{name: "milestones", path: "/pm/milestones", glyph: protocol.TypeGlyph("milestone", ""), word: "Open", noun: "Milestones", typ: "milestone", open: "open", closed: "closed", emptyOpen: "No open milestones", emptyAll: "No milestones",
		newView: func(workdir string) listView { return newMilestonesView(workdir) }},
	{name: "sprints", path: "/pm/sprints", glyph: protocol.TypeGlyph("sprint", ""), word: "Active", noun: "Sprints", typ: "sprint", open: "planned", closed: "completed", emptyOpen: "No active/planned sprints", emptyAll: "No sprints",
		newView: func(workdir string) listView { return newSprintsView(workdir) }},
}

// listUser is the email of the user in the test template.
const listUser = "test@test.com"

// listWorkspaceURL is the origin of the workspace of the list tests.
const listWorkspaceURL = "https://example.com/team/app"

// newListWorkspace makes a workspace with an origin and an open cache.
func newListWorkspace(t *testing.T) string {
	t.Helper()
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", listWorkspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	return workdir
}

// listRow is one item that a test stores: its index sets its time and its start date, so a higher index is newer.
type listRow struct {
	index  int
	state  string
	author string
}

// seedListRows stores the items of a kind in the cache of the workspace and returns the ID of each by its index; an issue has the author of the row as its assignee.
func seedListRows(t *testing.T, kind listKind, rows ...listRow) map[int]string {
	t.Helper()
	ids := map[int]string{}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range rows {
		hash := fmt.Sprintf("%c%011d", kind.typ[0], row.index)
		when := base.Add(time.Duration(row.index) * time.Second)
		author := row.author
		item := pm.PMItem{RepoURL: listWorkspaceURL, Hash: hash, Branch: pm.PMBranch, Type: kind.typ, State: row.state}
		if kind.typ == "issue" {
			author, item.Assignees = "carol@example.com", row.author
		}
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: listWorkspaceURL, Branch: pm.PMBranch, AuthorName: "Author", AuthorEmail: author, Message: "Item " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if kind.typ == "sprint" {
			item.StartDate = base.AddDate(0, 0, row.index).Format("2006-01-02")
			item.EndDate = base.AddDate(0, 0, row.index+14).Format("2006-01-02")
		}
		if err := pm.InsertPMItem(item); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
		ids[row.index] = protocol.CreateRef(protocol.RefTypeCommit, hash, listWorkspaceURL, pm.PMBranch)
	}
	return ids
}

// openRows returns count open rows, each of the user when mine says so and of another person else.
func openRows(kind listKind, count int, mine func(i int) bool) []listRow {
	rows := make([]listRow, count)
	for i := range rows {
		author := "bob@example.com"
		if mine(i) {
			author = listUser
		}
		rows[i] = listRow{index: i, state: kind.open, author: author}
	}
	return rows
}

// isMineRow reports whether an ID is of a row of the user among the rows of openRows with every tenth row of the user.
func isMineRow(ids map[int]string, id string) bool {
	for i, rowID := range ids {
		if rowID == id {
			return i%10 == 0
		}
	}
	return false
}

// newListState returns a state at a location, with the keys of the view in its registry.
func newListState(view listView, loc tuicore.Location) *tuicore.State {
	registry := tuicore.NewRegistry()
	registry.RegisterView(view)
	view.SetSize(100, 40)
	return &tuicore.State{Width: 120, Height: 40, Registry: registry, Router: tuicore.NewRouter(loc)}
}

// runList feeds the messages of a command to a view, as the TUI does, and leaves out the blink of a cursor.
func runList(view tuicore.View, state *tuicore.State, cmd tea.Cmd) {
	for depth := 0; cmd != nil && depth < 50; depth++ {
		name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
		if strings.Contains(strings.ToLower(name), "blink") || strings.Contains(name, "Tick") {
			return
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				runList(view, state, c)
			}
			return
		}
		if msg == nil || strings.Contains(fmt.Sprintf("%T", msg), "Blink") {
			return
		}
		cmd = view.Update(msg, state)
	}
}

// sendListKey sends one key to a view and returns its command; a name of more than one letter is a special key.
func sendListKey(view tuicore.View, state *tuicore.State, key string) tea.Cmd {
	msg := tea.KeyPressMsg{Code: []rune(key)[0], Text: key}
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return view.Update(msg, state)
}

// listIDs returns the IDs of the rows that a view lists.
func listIDs(view listView) []string {
	ids := make([]string, view.GetItemCount())
	for i := range ids {
		ids[i], _ = view.GetItemAt(i)
	}
	return ids
}

// renderList renders a view with no ANSI codes.
func renderList(view listView, state *tuicore.State) string {
	return ansi.Strip(view.Render(state))
}

// mineAfterTheKey loads a list with one item of an author and one of another person, changes the email of the user, presses m and returns the rows and the item of the author.
func mineAfterTheKey(t *testing.T, kind listKind, author string) ([]string, string) {
	t.Helper()
	workdir := newListWorkspace(t)
	ids := seedListRows(t, kind, listRow{index: 1, state: kind.open, author: author}, listRow{index: 2, state: kind.open, author: "bob@example.com"})
	view := kind.newView(workdir)
	state := newListState(view, tuicore.Location{Path: kind.path})
	runList(view, state, view.Activate(state))
	if _, err := git.ExecGit(workdir, []string{"config", "user.email", "bob@example.com"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	runList(view, state, sendListKey(view, state, "m"))
	return listIDs(view), ids[1]
}

// TestListViews_surfaceOfEachMode holds what the milestone, sprint and issue lists show in each mode: the first page, the next page, the selection after r and after a refresh, "mine", the search, "show all" and the empty texts.
func TestListViews_surfaceOfEachMode(t *testing.T) {
	for _, kind := range surfaceKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			const count = tuicore.PageSize + 3
			ids := seedListRows(t, kind, openRows(kind, count, func(i int) bool { return i%10 == 0 })...)
			closed := seedListRows(t, kind, listRow{index: count + 10, state: kind.closed, author: listUser})[count+10]
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			title := fmt.Sprintf("%s  %s %s", kind.glyph, kind.word, kind.noun)
			runList(view, state, view.Activate(state))
			if got, want := view.Title(), fmt.Sprintf("%s · 1/%d", title, count); got != want || view.GetItemCount() != tuicore.PageSize {
				t.Errorf("first page: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, tuicore.PageSize)
			}
			if first, _ := view.GetItemAt(0); first != ids[count-1] {
				t.Errorf("first row = %s, want the newest open item %s", first, ids[count-1])
			}
			footer := renderList(view, state)
			for _, row := range []string{"n:new", "F:filter", "m:mine", "r:refresh", "p:push"} {
				if !strings.Contains(footer, row) {
					t.Errorf("the footer has no %q:\n%s", row, footer)
				}
			}
			runList(view, state, view.LoadMorePosts())
			if got, want := view.Title(), fmt.Sprintf("%s · 1/%d", title, count); got != want || view.GetItemCount() != count {
				t.Errorf("next page: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, count)
			}
			sendListKey(view, state, "j")
			sendListKey(view, state, "j")
			selected, _ := view.GetItemAt(2)
			runList(view, state, sendListKey(view, state, "r"))
			if got, want := view.Title(), fmt.Sprintf("%s · 3/%d", title, count); got != want || view.GetItemCount() != count {
				t.Errorf("after r: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, count)
			}
			newest := seedListRows(t, kind, listRow{index: count, state: kind.open, author: "bob@example.com"})[count]
			runList(view, state, view.Refresh(state))
			if got, want := view.Title(), fmt.Sprintf("%s · 4/%d", title, count+1); got != want {
				t.Errorf("after a refresh: title %q, want %q", got, want)
			}
			if first, _ := view.GetItemAt(0); first != newest {
				t.Errorf("after a refresh the first row = %s, want the new item %s", first, newest)
			}
			if at, _ := view.GetItemAt(3); at != selected {
				t.Errorf("after a refresh row 4 = %s, want the selected item %s", at, selected)
			}
			runList(view, state, sendListKey(view, state, "m"))
			if got := view.Title(); !strings.HasPrefix(got, title+" · Mine · 1/") {
				t.Errorf("after m: title %q, want the selection on row 1 of the mine filter", got)
			}
			if first, _ := view.GetItemAt(0); first != ids[100] {
				t.Errorf("after m the first row = %s, want the newest item of the user %s", first, ids[100])
			}
			for _, id := range listIDs(view) {
				if !isMineRow(ids, id) {
					t.Errorf("after m the list has %s of another person", id)
				}
			}
			runList(view, state, sendListKey(view, state, "m"))
			sendListKey(view, state, "/")
			if !view.IsInputActive() {
				t.Fatal("after / the search input is not open")
			}
			query := fmt.Sprintf("%011d", 5)
			for _, r := range query {
				sendListKey(view, state, string(r))
			}
			if out := renderList(view, state); !strings.Contains(out, "/ "+query) {
				t.Errorf("the open search input does not show %q:\n%s", query, out)
			}
			if got := view.Title(); !strings.HasPrefix(got, fmt.Sprintf("%s · /%s · 1/", title, query)) || view.GetItemCount() != 1 {
				t.Errorf("search: title %q, %d rows; want the query and 1 row", got, view.GetItemCount())
			}
			sendListKey(view, state, "enter")
			if view.IsInputActive() || view.GetItemCount() != 1 {
				t.Errorf("after enter: input open %v, %d rows; want closed and 1 row", view.IsInputActive(), view.GetItemCount())
			}
			sendListKey(view, state, "/")
			sendListKey(view, state, "esc")
			if strings.Contains(view.Title(), "/"+query) || view.GetItemCount() != count {
				t.Errorf("after esc: title %q, %d rows; want no query and the %d rows of the refresh", view.Title(), view.GetItemCount(), count)
			}
			sendListKey(view, state, "j")
			runList(view, state, sendListKey(view, state, "F"))
			if got := view.Title(); !strings.HasPrefix(got, fmt.Sprintf("%s  All %s · 1/", kind.glyph, kind.noun)) {
				t.Errorf("after F: title %q, want All and row 1", got)
			}
			if first, _ := view.GetItemAt(0); first != closed {
				t.Errorf("after F the first row = %s, want the closed item %s", first, closed)
			}
		})
	}
}

// TestListViews_emptyTexts holds the text and the title of an empty list, open and "show all".
func TestListViews_emptyTexts(t *testing.T) {
	for _, kind := range surfaceKinds {
		t.Run(kind.name, func(t *testing.T) {
			workdir := newListWorkspace(t)
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			if out := renderList(view, state); !strings.Contains(out, "Loading "+strings.ToLower(kind.noun)+"...") {
				t.Errorf("before the load the view does not show the loading text:\n%s", out)
			}
			runList(view, state, view.Activate(state))
			if out := renderList(view, state); !strings.Contains(out, kind.emptyOpen) || view.Title() != fmt.Sprintf("%s  %s %s", kind.glyph, kind.word, kind.noun) {
				t.Errorf("empty list: title %q, want no count and the text %q:\n%s", view.Title(), kind.emptyOpen, out)
			}
			runList(view, state, sendListKey(view, state, "F"))
			if out := renderList(view, state); !strings.Contains(out, kind.emptyAll) {
				t.Errorf("empty list after F: want the text %q:\n%s", kind.emptyAll, out)
			}
		})
	}
}

// selectedPosition returns the position of the selection in the title, such as "3/130".
func selectedPosition(view listView) string {
	title := view.Title()
	return title[strings.LastIndex(title, " · ")+len(" · "):]
}

// TestListViews_selectionOfEachAction holds where each action puts the selection, with a selection that is not on the first row.
func TestListViews_selectionOfEachAction(t *testing.T) {
	for _, kind := range surfaceKinds {
		workdir := newListWorkspace(t)
		const count = tuicore.PageSize + 30
		seedListRows(t, kind, openRows(kind, count, func(i int) bool { return i%10 == 0 })...)
		open := func() (listView, *tuicore.State) {
			view := kind.newView(workdir)
			state := newListState(view, tuicore.Location{Path: kind.path})
			runList(view, state, view.Activate(state))
			return view, state
		}
		down := func(view listView, state *tuicore.State, n int) {
			for range n {
				sendListKey(view, state, "j")
			}
		}
		view, state := open()
		down(view, state, 19)
		runList(view, state, sendListKey(view, state, "m"))
		if got := selectedPosition(view); !strings.HasPrefix(got, "1/") {
			t.Errorf("%s: mine from the second match = %q, want the first match", kind.name, got)
		}
		view, state = open()
		down(view, state, 19)
		sendListKey(view, state, "/")
		runList(view, state, sendListKey(view, state, "1"))
		if !strings.HasPrefix(selectedPosition(view), "1/") {
			t.Errorf("%s: a search key from row 20 = %q, want the first match", kind.name, selectedPosition(view))
		}
		view, state = open()
		state.DetailSource = &tuicore.SourceContext{Path: kind.path, Index: 5}
		runList(view, state, view.Activate(state))
		state.DetailSource = nil
		if got, want := selectedPosition(view), fmt.Sprintf("6/%d", count); got != want {
			t.Errorf("%s: back from the detail of row 6 = %q, want %q", kind.name, got, want)
		}
		view, state = open()
		subject := func(index int) string { return fmt.Sprintf("Item %c%011d", kind.typ[0], index) }
		if body := renderList(view, state); !strings.Contains(body, subject(count-1)) {
			t.Fatalf("%s: the first screen has no %q", kind.name, subject(count-1))
		}
		down(view, state, 50)
		runList(view, state, view.LoadMorePosts())
		if got, want := selectedPosition(view), fmt.Sprintf("51/%d", count); got != want || view.GetItemCount() != count {
			t.Errorf("%s: the next page from row 51 = %q with %d rows, want %q with %d", kind.name, got, view.GetItemCount(), want, count)
		}
		if body := renderList(view, state); !strings.Contains(body, subject(count-1-50)) || strings.Contains(body, subject(count-1)) {
			t.Errorf("%s: the next page moved the screen back to the top", kind.name)
		}
		view, state = open()
		sendListKey(view, state, "/")
		runList(view, state, sendListKey(view, state, "5"))
		runList(view, state, sendListKey(view, state, "enter"))
		runList(view, state, view.Activate(state))
		if strings.Contains(view.Title(), "/5") || view.GetItemCount() != tuicore.PageSize {
			t.Errorf("%s: activate after a search = %q with %d rows, want no search", kind.name, view.Title(), view.GetItemCount())
		}
		view, state = open()
		down(view, state, 2)
		msg, ok := sendListKey(view, state, "enter")().(tuicore.NavigateMsg)
		if !ok || msg.SourceIndex != 2 || msg.SourcePath != kind.path {
			t.Errorf("%s: enter on row 3 = %+v, want the source index 2", kind.name, msg)
		}
	}
}
