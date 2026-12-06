// view_releases_test.go - Tests of the release list through the surface of the view
package tuirelease

import (
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMain initializes the bubblezone global manager the card list requires.
func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// releaseListURL is the identity of the workspace of the list tests.
const releaseListURL = "https://example.com/team/app"

// releaseListView is the surface of the list that the TUI uses.
type releaseListView interface {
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

// newReleaseWorkspace makes a workspace with an origin and an open cache.
func newReleaseWorkspace(t *testing.T) string {
	t.Helper()
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", releaseListURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	return workdir
}

// releaseSubject, releaseVersion and releaseTag are the three texts of the release of an index, each found by the search alone.
func releaseSubject(i int) string { return fmt.Sprintf("Item r%011d", i) }
func releaseVersion(i int) string { return fmt.Sprintf("9.%d.0", i) }
func releaseTag(i int) string     { return fmt.Sprintf("tag-%04d-x", i) }

// seedReleases stores the releases of the indexes in the workspace and returns the ID of each by its index; a higher index is newer.
func seedReleases(t *testing.T, indexes ...int) map[int]string {
	t.Helper()
	ids := map[int]string{}
	for _, i := range indexes {
		hash := fmt.Sprintf("r%011d", i)
		when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: releaseListURL, Branch: release.ReleaseBranch, AuthorName: "Author", AuthorEmail: "bob@example.com", Message: releaseSubject(i), Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: releaseListURL, Hash: hash, Branch: release.ReleaseBranch, Tag: releaseTag(i), Version: releaseVersion(i)}); err != nil {
			t.Fatalf("InsertReleaseItem: %v", err)
		}
		ids[i] = protocol.CreateRef(protocol.RefTypeCommit, hash, releaseListURL, release.ReleaseBranch)
	}
	return ids
}

// indexes returns the indexes from 0 to count-1.
func indexes(count int) []int {
	out := make([]int, count)
	for i := range out {
		out[i] = i
	}
	return out
}

// openReleases opens the list of a workspace and runs its load.
func openReleases(workdir string) (releaseListView, *tuicore.State) {
	view := newReleasesView(workdir)
	registry := tuicore.NewRegistry()
	registry.RegisterView(view)
	view.SetSize(100, 40)
	state := &tuicore.State{Width: 120, Height: 40, Registry: registry, Router: tuicore.NewRouter(tuicore.LocReleaseList)}
	runList(view, state, view.Activate(state))
	return view, state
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

// sendKey sends one key to a view and returns its command; a name of more than one letter is a special key.
func sendKey(view tuicore.View, state *tuicore.State, key string) tea.Cmd {
	msg := tea.KeyPressMsg{Code: []rune(key)[0], Text: key}
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return view.Update(msg, state)
}

// typeText sends each letter of a text as a key.
func typeText(view tuicore.View, state *tuicore.State, text string) {
	for _, r := range text {
		sendKey(view, state, string(r))
	}
}

// listIDs returns the IDs of the rows that a view lists.
func listIDs(view releaseListView) []string {
	ids := make([]string, view.GetItemCount())
	for i := range ids {
		ids[i], _ = view.GetItemAt(i)
	}
	return ids
}

// renderList renders a view with no ANSI codes.
func renderList(view releaseListView, state *tuicore.State) string {
	return ansi.Strip(view.Render(state))
}

// position returns the position of the selection in the title, such as "3/130".
func position(view releaseListView) string {
	title := view.Title()
	return title[strings.LastIndex(title, " · ")+len(" · "):]
}

// TestReleaseList_surfaceOfEachMode holds what the list shows in each mode: the first page, the next page, the selection after r and after a refresh, the search by each text, and the keys of the view.
func TestReleaseList_surfaceOfEachMode(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	const count = tuicore.PageSize + 3
	ids := seedReleases(t, indexes(count)...)
	view, state := openReleases(workdir)
	title := protocol.TypeGlyph("release", "") + "  Releases"
	if got, want := view.Title(), fmt.Sprintf("%s · 1/%d", title, count); got != want || view.GetItemCount() != tuicore.PageSize {
		t.Errorf("first page: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, tuicore.PageSize)
	}
	if first, _ := view.GetItemAt(0); first != ids[count-1] {
		t.Errorf("first row = %s, want the newest release %s", first, ids[count-1])
	}
	if footer := renderList(view, state); !strings.Contains(footer, "n:new  r:refresh  p:push  L:push lfs") {
		t.Errorf("the footer does not have the keys of the list in their order:\n%s", footer)
	}
	if cmd := sendKey(view, state, "n"); cmd == nil {
		t.Error("n does nothing")
	} else if msg, _ := cmd().(tuicore.NavigateMsg); msg.Location.Path != tuicore.LocReleaseNew.Path {
		t.Errorf("n opens %q, want %q", msg.Location.Path, tuicore.LocReleaseNew.Path)
	}
	for _, key := range []string{"F", "m"} {
		before := view.Title()
		if cmd := sendKey(view, state, key); cmd != nil || view.Title() != before {
			t.Errorf("%s changes the list: title %q, want %q", key, view.Title(), before)
		}
	}
	runList(view, state, view.LoadMorePosts())
	if got, want := view.Title(), fmt.Sprintf("%s · 1/%d", title, count); got != want || view.GetItemCount() != count {
		t.Errorf("next page: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, count)
	}
	sendKey(view, state, "j")
	sendKey(view, state, "j")
	selected, _ := view.GetItemAt(2)
	runList(view, state, sendKey(view, state, "r"))
	if got, want := view.Title(), fmt.Sprintf("%s · 3/%d", title, count); got != want || view.GetItemCount() != count {
		t.Errorf("after r: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, count)
	}
	newest := seedReleases(t, count)[count]
	runList(view, state, view.Refresh(state))
	if got, want := view.Title(), fmt.Sprintf("%s · 4/%d", title, count+1); got != want {
		t.Errorf("after a refresh: title %q, want %q", got, want)
	}
	if first, _ := view.GetItemAt(0); first != newest {
		t.Errorf("after a refresh the first row = %s, want the new release %s", first, newest)
	}
	if at, _ := view.GetItemAt(3); at != selected {
		t.Errorf("after a refresh row 4 = %s, want the selected release %s", at, selected)
	}
	for i, query := range []string{releaseSubject(5)[5:], releaseVersion(6), releaseTag(7)} {
		sendKey(view, state, "/")
		if !view.IsInputActive() {
			t.Fatal("after / the search input is not open")
		}
		typeText(view, state, query)
		if out := renderList(view, state); !strings.Contains(out, "/ "+query) {
			t.Errorf("the open search input does not show %q:\n%s", query, out)
		}
		sendKey(view, state, "enter")
		if got := listIDs(view); view.IsInputActive() || len(got) != 1 || got[0] != ids[5+i] || !strings.HasPrefix(view.Title(), fmt.Sprintf("%s · /%s · 1/", title, query)) {
			t.Errorf("search %q: rows %v, title %q; want the release %s", query, got, view.Title(), ids[5+i])
		}
		sendKey(view, state, "/")
		sendKey(view, state, "esc")
		if strings.Contains(view.Title(), "/"+query) || view.GetItemCount() != count {
			t.Errorf("after esc: title %q, %d rows; want no query and the %d rows of the refresh", view.Title(), view.GetItemCount(), count)
		}
	}
}

// TestReleaseList_hostKeys holds that p and L of the list act through the handlers of the host.
func TestReleaseList_hostKeys(t *testing.T) {
	view, _ := openReleases(newReleaseWorkspace(t))
	started := map[string]bool{}
	ctx := &tuicore.HandlerContext{
		StartPush:    func() tea.Cmd { started["p"] = true; return nil },
		StartLFSPush: func() tea.Cmd { started["L"] = true; return nil },
	}
	for _, binding := range view.Bindings() {
		if binding.Key != "p" && binding.Key != "L" {
			continue
		}
		if handled, _ := binding.Handler(&tuicore.HandlerContext{}); handled {
			t.Errorf("%s with no host action is handled", binding.Key)
		}
		if handled, _ := binding.Handler(ctx); !handled || !started[binding.Key] {
			t.Errorf("%s does not start its host action", binding.Key)
		}
	}
	if len(started) != 2 {
		t.Errorf("host keys = %v, want p and L", started)
	}
}

// TestReleaseList_emptyText holds the text and the title of an empty list.
func TestReleaseList_emptyText(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	view := newReleasesView(workdir)
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocReleaseList)}
	if out := renderList(view, state); !strings.Contains(out, "Loading releases...") {
		t.Errorf("before the load the view does not show the loading text:\n%s", out)
	}
	runList(view, state, view.Activate(state))
	if out := renderList(view, state); !strings.Contains(out, "No releases found") || view.Title() != protocol.TypeGlyph("release", "")+"  Releases" {
		t.Errorf("empty list: title %q, want no count and the empty text:\n%s", view.Title(), out)
	}
}

// TestReleaseList_selectionOfEachAction holds where each action puts the selection, with a selection that is not on the first row.
func TestReleaseList_selectionOfEachAction(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	const count = tuicore.PageSize + 30
	seedReleases(t, indexes(count)...)
	down := func(view releaseListView, state *tuicore.State, n int) {
		for range n {
			sendKey(view, state, "j")
		}
	}
	view, state := openReleases(workdir)
	down(view, state, 19)
	sendKey(view, state, "/")
	runList(view, state, sendKey(view, state, "1"))
	if got := position(view); !strings.HasPrefix(got, "1/") {
		t.Errorf("a search key from row 20 = %q, want the first match", got)
	}
	view, state = openReleases(workdir)
	state.DetailSource = &tuicore.SourceContext{Path: "/release/list", Index: 5}
	runList(view, state, view.Activate(state))
	state.DetailSource = nil
	if got, want := position(view), fmt.Sprintf("6/%d", count); got != want {
		t.Errorf("back from the detail of row 6 = %q, want %q", got, want)
	}
	view, state = openReleases(workdir)
	if body := renderList(view, state); !strings.Contains(body, releaseSubject(count-1)) {
		t.Fatalf("the first screen has no %q", releaseSubject(count-1))
	}
	down(view, state, 50)
	runList(view, state, view.LoadMorePosts())
	if got, want := position(view), fmt.Sprintf("51/%d", count); got != want || view.GetItemCount() != count {
		t.Errorf("the next page from row 51 = %q with %d rows, want %q with %d", got, view.GetItemCount(), want, count)
	}
	if body := renderList(view, state); !strings.Contains(body, releaseSubject(count-1-50)) || strings.Contains(body, releaseSubject(count-1)) {
		t.Errorf("the next page moved the screen back to the top")
	}
	view, state = openReleases(workdir)
	sendKey(view, state, "/")
	runList(view, state, sendKey(view, state, "5"))
	runList(view, state, sendKey(view, state, "enter"))
	runList(view, state, view.Activate(state))
	if strings.Contains(view.Title(), "/5") || view.GetItemCount() != tuicore.PageSize {
		t.Errorf("activate after a search = %q with %d rows, want no search", view.Title(), view.GetItemCount())
	}
	view, state = openReleases(workdir)
	down(view, state, 2)
	msg, ok := sendKey(view, state, "enter")().(tuicore.NavigateMsg)
	if !ok || msg.SourceIndex != 2 || msg.SourcePath != "/release/list" || msg.Location.Path != tuicore.LocReleaseDetail("").Path {
		t.Errorf("enter on row 3 = %+v, want the detail and the source index 2", msg)
	}
}

// breakReleaseItems drops the view that the release readers read.
func breakReleaseItems(t *testing.T) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP VIEW release_items_resolved"); return err }); err != nil {
		t.Fatalf("drop the release view: %v", err)
	}
}

// TestReleasesLoadFailureSurfaces checks that a failed release load reaches the status bar and ends the loading text.
func TestReleasesLoadFailureSurfaces(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	breakReleaseItems(t)
	view, state := openReleases(workdir)
	if out := renderList(view, state); state.MessageType != tuicore.MessageTypeError || state.Message == "" || strings.Contains(out, "Loading") {
		t.Errorf("failed load: message %q, want the error and no loading text:\n%s", state.Message, out)
	}
}

// titleCodes returns the escape code that a render puts before a title, the style of the title.
func titleCodes(raw, title string) string {
	at := strings.Index(raw, title)
	if at < 0 {
		return ""
	}
	return raw[strings.LastIndex(raw[:at], "\x1b["):at]
}

// TestReleaseList_meMark: the card of a release of the user has the "me" style, and the card of a release of another person does not.
func TestReleaseList_meMark(t *testing.T) {
	workdir := newReleaseWorkspace(t)
	seedReleases(t, 0, 2)
	if err := cache.InsertCommits([]cache.Commit{{Hash: "r00000000001", RepoURL: releaseListURL, Branch: release.ReleaseBranch, AuthorName: "Me", AuthorEmail: "test@test.com", Message: releaseSubject(1), Timestamp: time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: releaseListURL, Hash: "r00000000001", Branch: release.ReleaseBranch, Tag: releaseTag(1), Version: releaseVersion(1)}); err != nil {
		t.Fatalf("InsertReleaseItem: %v", err)
	}
	view, state := openReleases(workdir)
	raw := view.Render(state)
	if mine, other := titleCodes(raw, releaseVersion(1)+" "+releaseSubject(1)), titleCodes(raw, releaseVersion(0)+" "+releaseSubject(0)); mine == "" || mine == other {
		t.Errorf("the title of the release of the user has the style %q, the title of another person %q; want two styles", mine, other)
	}
}
