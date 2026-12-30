// view_prs_test.go - Tests of the pull request list through the surface of the view
package tuireview

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMain initializes the bubblezone global manager the card list requires.
func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// prUser is the email of the user of the workspace of formTestRepo.
const prUser = "form-test@example.com"

// prListURL is the identity of the workspace of the list tests.
const prListURL = "https://forge.example/team/app"

// prForkURL is a fork of the workspace of the list tests.
const prForkURL = "https://forge.example/fork/app"

// prRow is one pull request that a test stores: its index sets its time, so a higher index is newer.
type prRow struct {
	index  int
	state  string
	author string
}

// newPRWorkspace makes a workspace with an origin and an open cache.
func newPRWorkspace(t *testing.T) string {
	t.Helper()
	testutil.OpenTempCache(t, "")
	return formTestRepo(t, prListURL+".git")
}

// seedPRs stores the pull requests in a repository for the workspace, each with a hash that a reader reads, and returns the ID of each by its index.
func seedPRs(t *testing.T, repo protocol.RepoID, rows ...prRow) map[int]string {
	t.Helper()
	ids := map[int]string{}
	for _, row := range rows {
		hash := fmt.Sprintf("b%011d", row.index)
		when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(row.index) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: review.ReviewBranch, AuthorName: "Author", AuthorEmail: row.author, Message: "Item " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: repo, Hash: hash, Branch: review.ReviewBranch, Type: "pull-request", State: row.state, Base: prListURL + "#branch:main", Head: "#branch:feature"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
		ids[row.index] = protocol.CreateRef(protocol.RefTypeCommit, hash, repo, review.ReviewBranch)
	}
	return ids
}

// openPRRows returns count open rows, each of the user when mine says so and of another person else.
func openPRRows(count int, mine func(i int) bool) []prRow {
	rows := make([]prRow, count)
	for i := range rows {
		author := "bob@example.com"
		if mine(i) {
			author = prUser
		}
		rows[i] = prRow{index: i, state: "open", author: author}
	}
	return rows
}

// prListView is the surface of the list that the TUI uses.
type prListView interface {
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

// newPRState returns a state at the list, with the keys of the view in its registry.
func newPRState(view prListView) *tuicore.State {
	registry := tuicore.NewRegistry()
	registry.RegisterView(view)
	view.SetSize(100, 40)
	return &tuicore.State{Width: 120, Height: 40, Registry: registry, Router: tuicore.NewRouter(tuicore.LocReviewPRs)}
}

// openPRs opens the list of a workspace and runs its load.
func openPRs(workdir string) (prListView, *tuicore.State) {
	view := newPRsView(workdir)
	state := newPRState(view)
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

// listIDs returns the IDs of the rows that a view lists.
func listIDs(view prListView) []string {
	ids := make([]string, view.GetItemCount())
	for i := range ids {
		ids[i], _ = view.GetItemAt(i)
	}
	return ids
}

// renderList renders a view with no ANSI codes.
func renderList(view prListView, state *tuicore.State) string {
	return ansi.Strip(view.Render(state))
}

// position returns the position of the selection in the title, such as "3/130".
func position(view prListView) string {
	title := view.Title()
	return title[strings.LastIndex(title, " · ")+len(" · "):]
}

// navigation returns the location of the navigation of a command, or an empty location.
func navigation(cmd tea.Cmd) tuicore.Location {
	if cmd == nil {
		return tuicore.Location{}
	}
	msg, _ := cmd().(tuicore.NavigateMsg)
	return msg.Location
}

// TestPRList_surfaceOfEachMode holds what the list shows in each mode: the first page, the next page, the selection after r and after a refresh, "mine", the search, "show all" and the keys of the view.
func TestPRList_surfaceOfEachMode(t *testing.T) {
	workdir := newPRWorkspace(t)
	const count = tuicore.PageSize + 3
	ids := seedPRs(t, prListURL, openPRRows(count, func(i int) bool { return i%10 == 0 })...)
	closed := seedPRs(t, prListURL, prRow{index: count + 10, state: "merged", author: prUser})[count+10]
	view, state := openPRs(workdir)
	title := protocol.TypeGlyph("pull-request", "") + "  Open Pull Requests"
	if got, want := view.Title(), fmt.Sprintf("%s · 1/%d", title, count); got != want || view.GetItemCount() != tuicore.PageSize {
		t.Errorf("first page: title %q, %d rows; want %q and %d rows", got, view.GetItemCount(), want, tuicore.PageSize)
	}
	if first, _ := view.GetItemAt(0); first != ids[count-1] {
		t.Errorf("first row = %s, want the newest open pull request %s", first, ids[count-1])
	}
	if footer := renderList(view, state); !strings.Contains(footer, "n:new  F:filter  m:mine  K:forks  r:refresh  p:push") {
		t.Errorf("the footer does not have the keys of the list in their order:\n%s", footer)
	}
	if got := navigation(sendKey(view, state, "K")); got.Path != tuicore.LocForks.Path {
		t.Errorf("K opens %q, want %q", got.Path, tuicore.LocForks.Path)
	}
	if got := navigation(sendKey(view, state, "n")); got.Path != tuicore.LocReviewNewPR.Path {
		t.Errorf("n opens %q, want %q", got.Path, tuicore.LocReviewNewPR.Path)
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
	newest := seedPRs(t, prListURL, prRow{index: count, state: "open", author: "bob@example.com"})[count]
	runList(view, state, view.Refresh(state))
	if got, want := view.Title(), fmt.Sprintf("%s · 4/%d", title, count+1); got != want {
		t.Errorf("after a refresh: title %q, want %q", got, want)
	}
	if first, _ := view.GetItemAt(0); first != newest {
		t.Errorf("after a refresh the first row = %s, want the new pull request %s", first, newest)
	}
	if at, _ := view.GetItemAt(3); at != selected {
		t.Errorf("after a refresh row 4 = %s, want the selected pull request %s", at, selected)
	}
	runList(view, state, sendKey(view, state, "m"))
	if got := view.Title(); !strings.HasPrefix(got, title+" · Mine · 1/") {
		t.Errorf("after m: title %q, want the selection on row 1 of the mine filter", got)
	}
	if first, _ := view.GetItemAt(0); first != ids[100] {
		t.Errorf("after m the first row = %s, want the newest pull request of the user %s", first, ids[100])
	}
	for _, id := range listIDs(view) {
		if hash, _, _ := strings.Cut(id, "@"); !strings.HasSuffix(hash, "0") {
			t.Errorf("after m the list has %s of another person", id)
		}
	}
	runList(view, state, sendKey(view, state, "m"))
	sendKey(view, state, "/")
	if !view.IsInputActive() {
		t.Fatal("after / the search input is not open")
	}
	query := fmt.Sprintf("%011d", 5)
	for _, r := range query {
		sendKey(view, state, string(r))
	}
	if out := renderList(view, state); !strings.Contains(out, "/ "+query) {
		t.Errorf("the open search input does not show %q:\n%s", query, out)
	}
	if got := view.Title(); !strings.HasPrefix(got, fmt.Sprintf("%s · /%s · 1/", title, query)) || view.GetItemCount() != 1 {
		t.Errorf("search: title %q, %d rows; want the query and 1 row", got, view.GetItemCount())
	}
	sendKey(view, state, "enter")
	if view.IsInputActive() || view.GetItemCount() != 1 {
		t.Errorf("after enter: input open %v, %d rows; want closed and 1 row", view.IsInputActive(), view.GetItemCount())
	}
	sendKey(view, state, "/")
	sendKey(view, state, "esc")
	if strings.Contains(view.Title(), "/"+query) || view.GetItemCount() != count {
		t.Errorf("after esc: title %q, %d rows; want no query and the %d rows of the refresh", view.Title(), view.GetItemCount(), count)
	}
	sendKey(view, state, "j")
	runList(view, state, sendKey(view, state, "F"))
	if got := view.Title(); !strings.HasPrefix(got, protocol.TypeGlyph("pull-request", "")+"  All Pull Requests · 1/") {
		t.Errorf("after F: title %q, want All and row 1", got)
	}
	if first, _ := view.GetItemAt(0); first != closed {
		t.Errorf("after F the first row = %s, want the merged pull request %s", first, closed)
	}
}

// TestPRList_emptyTexts holds the text and the title of an empty list, open and "show all".
func TestPRList_emptyTexts(t *testing.T) {
	workdir := newPRWorkspace(t)
	view := newPRsView(workdir)
	state := newPRState(view)
	if out := renderList(view, state); !strings.Contains(out, "Loading pull requests...") {
		t.Errorf("before the load the view does not show the loading text:\n%s", out)
	}
	for range 2 {
		if cmd := sendKey(view, state, "m"); cmd != nil || view.GetItemCount() != 0 {
			t.Errorf("the mine key before the load gives a command %v and %d rows, want none", cmd != nil, view.GetItemCount())
		}
	}
	runList(view, state, view.Activate(state))
	if out := renderList(view, state); !strings.Contains(out, "No open pull requests") || view.Title() != protocol.TypeGlyph("pull-request", "")+"  Open Pull Requests" {
		t.Errorf("empty list: title %q, want no count and the empty text:\n%s", view.Title(), out)
	}
	runList(view, state, sendKey(view, state, "F"))
	if out := renderList(view, state); !strings.Contains(out, "No pull requests") {
		t.Errorf("empty list after F: want the empty text:\n%s", out)
	}
}

// TestPRList_selectionOfEachAction holds where each action puts the selection, with a selection that is not on the first row.
func TestPRList_selectionOfEachAction(t *testing.T) {
	workdir := newPRWorkspace(t)
	const count = tuicore.PageSize + 30
	seedPRs(t, prListURL, openPRRows(count, func(i int) bool { return i%10 == 0 })...)
	down := func(view prListView, state *tuicore.State, n int) {
		for range n {
			sendKey(view, state, "j")
		}
	}
	view, state := openPRs(workdir)
	down(view, state, 19)
	runList(view, state, sendKey(view, state, "m"))
	if got := position(view); !strings.HasPrefix(got, "1/") {
		t.Errorf("mine from the second match = %q, want the first match", got)
	}
	view, state = openPRs(workdir)
	down(view, state, 19)
	sendKey(view, state, "/")
	runList(view, state, sendKey(view, state, "1"))
	if got := position(view); !strings.HasPrefix(got, "1/") {
		t.Errorf("a search key from row 20 = %q, want the first match", got)
	}
	view, state = openPRs(workdir)
	state.DetailSource = &tuicore.SourceContext{Path: "/review/prs", Index: 5}
	runList(view, state, view.Activate(state))
	state.DetailSource = nil
	if got, want := position(view), fmt.Sprintf("6/%d", count); got != want {
		t.Errorf("back from the detail of row 6 = %q, want %q", got, want)
	}
	view, state = openPRs(workdir)
	subject := func(index int) string { return fmt.Sprintf("Item b%011d", index) }
	if body := renderList(view, state); !strings.Contains(body, subject(count-1)) {
		t.Fatalf("the first screen has no %q", subject(count-1))
	}
	down(view, state, 50)
	runList(view, state, view.LoadMorePosts())
	if got, want := position(view), fmt.Sprintf("51/%d", count); got != want || view.GetItemCount() != count {
		t.Errorf("the next page from row 51 = %q with %d rows, want %q with %d", got, view.GetItemCount(), want, count)
	}
	if body := renderList(view, state); !strings.Contains(body, subject(count-1-50)) || strings.Contains(body, subject(count-1)) {
		t.Errorf("the next page moved the screen back to the top")
	}
	view, state = openPRs(workdir)
	sendKey(view, state, "/")
	runList(view, state, sendKey(view, state, "5"))
	runList(view, state, sendKey(view, state, "enter"))
	runList(view, state, view.Activate(state))
	if strings.Contains(view.Title(), "/5") || view.GetItemCount() != tuicore.PageSize {
		t.Errorf("activate after a search = %q with %d rows, want no search", view.Title(), view.GetItemCount())
	}
	view, state = openPRs(workdir)
	down(view, state, 2)
	msg, ok := sendKey(view, state, "enter")().(tuicore.NavigateMsg)
	if !ok || msg.SourceIndex != 2 || msg.SourcePath != "/review/prs" || msg.Location.Path != tuicore.LocReviewPRDetail("").Path {
		t.Errorf("enter on row 3 = %+v, want the detail and the source index 2", msg)
	}
}

// mineAfterTheKey loads the list with one pull request of an author and one of another person, changes the email of the user, presses m and returns the rows and the pull request of the author.
func mineAfterTheKey(t *testing.T, author string) ([]string, string) {
	t.Helper()
	workdir := newPRWorkspace(t)
	ids := seedPRs(t, prListURL, prRow{index: 1, state: "open", author: author}, prRow{index: 2, state: "open", author: "bob@example.com"})
	view, state := openPRs(workdir)
	if _, err := git.ExecGit(workdir, []string{"config", "user.email", "bob@example.com"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	runList(view, state, sendKey(view, state, "m"))
	return listIDs(view), ids[1]
}

// TestPRList_mineKeyUsesTheValueOfTheLoad checks that the "m" key keeps the pull requests of the user of the load, also when the email changes after the load.
func TestPRList_mineKeyUsesTheValueOfTheLoad(t *testing.T) {
	if got, want := mineAfterTheKey(t, prUser); len(got) != 1 || got[0] != want {
		t.Errorf("after the mine key = %v, want the 1 pull request %s of the user of the load", got, want)
	}
}

// TestPRsLoadFailureSurfaces checks that a failed pull request load reaches the status bar and ends the loading text.
func TestPRsLoadFailureSurfaces(t *testing.T) {
	workdir := newPRWorkspace(t)
	breakView(t, "review_items_resolved")
	view, state := openPRs(workdir)
	if out := renderList(view, state); state.MessageType != tuicore.MessageTypeError || state.Message == "" || strings.Contains(out, "Loading") {
		t.Errorf("failed load: message %q, want the error and no loading text:\n%s", state.Message, out)
	}
}

// TestPRsPaging_overRowsNotForTheWorkspace fills the first page and keeps the next page when newer fork pull requests are not for the workspace.
func TestPRsPaging_overRowsNotForTheWorkspace(t *testing.T) {
	workdir := newPRWorkspace(t)
	if err := gitmsg.AddFork(workdir, prForkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	ids := seedPRs(t, prForkURL, openPRRows(tuicore.PageSize+1, func(int) bool { return false })...)
	for i := range 5 {
		hash := fmt.Sprintf("d%011d", i)
		when := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: prForkURL, Branch: review.ReviewBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Other " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: prForkURL, Hash: hash, Branch: review.ReviewBranch, Type: "pull-request", State: "open", Base: "https://forge.example/other/app#branch:main", Head: "#branch:feature"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	view, state := openPRs(workdir)
	if got := view.Title(); view.GetItemCount() != tuicore.PageSize || !strings.HasSuffix(got, fmt.Sprintf("· 1/%d", tuicore.PageSize+1)) {
		t.Fatalf("first page: %d rows, title %q; want %d rows of %d", view.GetItemCount(), got, tuicore.PageSize, tuicore.PageSize+1)
	}
	runList(view, state, view.LoadMorePosts())
	if got := listIDs(view); len(got) != tuicore.PageSize+1 || got[len(got)-1] != ids[0] {
		t.Errorf("next page: %d rows; want the 1 pull request %s for the workspace added", len(got), ids[0])
	}
}

// observeFeature records a tip of the branch feature of a repository that differs from the head tip of the seeds.
func observeFeature(t *testing.T, repo protocol.RepoID) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feature', 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, repo)
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
}

// seedMovedHeads stores count fork pull requests whose head moved, for the workspace.
func seedMovedHeads(t *testing.T, count int) {
	t.Helper()
	for i := range count {
		hash := fmt.Sprintf("c%011d", i)
		when := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: prForkURL, Branch: review.ReviewBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Moved " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: prForkURL, Hash: hash, Branch: review.ReviewBranch, Type: "pull-request",
			State: "open", Base: prListURL + "#branch:main", Head: "#branch:feature", HeadTip: "aaaaaaaaaaaa"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	observeFeature(t, prForkURL)
}

// TestPRsCards_renderRunsNoGit loads a fork pull request whose head moved and renders its card: the load finds the unpushed head, and the render starts no git process.
func TestPRsCards_renderRunsNoGit(t *testing.T) {
	workdir := newPRWorkspace(t)
	if err := gitmsg.AddFork(workdir, prForkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	seedMovedHeads(t, 1)
	view, state := openPRs(workdir)
	var calls atomic.Int32
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls.Add(1)
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	body := renderList(view, state)
	if n := calls.Load(); n != 0 {
		t.Errorf("git processes of a render = %d, want 0", n)
	}
	if view.GetItemCount() != 1 || !strings.Contains(body, "⚠ unpushed head") {
		t.Errorf("%d rows, want the card with the unpushed head:\n%s", view.GetItemCount(), body)
	}
}

// TestPRsView_valueOfTheLoad checks that the list marks the unpushed head of a pull request of the next page with the value of its load.
func TestPRsView_valueOfTheLoad(t *testing.T) {
	workdir := newPRWorkspace(t)
	if err := gitmsg.AddFork(workdir, prForkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	seedMovedHeads(t, tuicore.PageSize+1)
	view, state := openPRs(workdir)
	runList(view, state, view.LoadMorePosts())
	for range tuicore.PageSize {
		sendKey(view, state, "j")
	}
	body := renderList(view, state)
	last := ""
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "Moved c00000000000") {
			last = line
		}
	}
	if view.GetItemCount() != tuicore.PageSize+1 || !strings.Contains(last, "⚠ unpushed head") {
		t.Errorf("the last pull request of the next page: %d rows, line %q; want the unpushed head mark", view.GetItemCount(), last)
	}
}

// TestPRsLoad_seesANewFork checks that a fork registered after the view starts, as from a second terminal, has its pull request in the next load.
func TestPRsLoad_seesANewFork(t *testing.T) {
	workdir := newPRWorkspace(t)
	const fork = "https://forge.example/late/app"
	id := seedPRs(t, fork, prRow{index: 1, state: "open", author: "bob@example.com"})[1]
	view, state := openPRs(workdir)
	if view.GetItemCount() != 0 {
		t.Fatalf("load before the fork = %d pull requests, want none", view.GetItemCount())
	}
	if err := gitmsg.AddFork(workdir, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	runList(view, state, view.Refresh(state))
	if got := listIDs(view); len(got) != 1 || got[0] != id {
		t.Errorf("load after the fork = %v, want the pull request %s of the new fork", got, id)
	}
}

// TestPRList_mineWithNoUserEmailKeepsEachRow: with no email of the user, "mine" keeps each pull request.
func TestPRList_mineWithNoUserEmailKeepsEachRow(t *testing.T) {
	workdir := newPRWorkspace(t)
	if _, err := git.ExecGit(workdir, []string{"config", "--unset", "user.email"}); err != nil {
		t.Fatalf("git config --unset user.email: %v", err)
	}
	seedPRs(t, prListURL, openPRRows(3, func(int) bool { return false })...)
	view, state := openPRs(workdir)
	runList(view, state, sendKey(view, state, "m"))
	if got := view.GetItemCount(); got != 3 {
		t.Errorf("mine with no email of the user: %d rows, want the 3 pull requests", got)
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

// TestPRList_cardsOfTheLoad: a card of the list has the "me" style for a pull request of the user, the style of the workspace for a pull request of the workspace and not of a fork, and the chip of its review summary.
func TestPRList_cardsOfTheLoad(t *testing.T) {
	workdir := newPRWorkspace(t)
	if err := gitmsg.AddFork(workdir, prForkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	seedPRs(t, prListURL, openPRRows(3, func(i int) bool { return i == 0 })...)
	seedPRs(t, prForkURL, prRow{index: 3, state: "open", author: "bob@example.com"})
	seedPRs(t, prListURL, prRow{index: 4, state: "open", author: "bob@example.com"})
	if err := cache.InsertCommits([]cache.Commit{{Hash: "f00000000001", RepoURL: prListURL, Branch: review.ReviewBranch, AuthorName: "Alice", AuthorEmail: "alice@example.com", Message: "Approved", Timestamp: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: prListURL, Hash: "f00000000001", Branch: review.ReviewBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: prListURL, Hash: "b00000000001", Branch: review.ReviewBranch}, ReviewStateField: "approved"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	view, state := openPRs(workdir)
	raw := view.Render(state)
	if mine, other := titleCodes(raw, "Item b00000000000"), titleCodes(raw, "Item b00000000001"); mine == "" || mine == other {
		t.Errorf("the title of the pull request of the user has the style %q, the title of another person %q; want two styles", mine, other)
	}
	if own, fork := titleCodes(raw, "Item b00000000001"), titleCodes(raw, "Item b00000000003"); own == "" || own == fork {
		t.Errorf("the title of a pull request of the workspace has the style %q, of a fork %q; want two styles", own, fork)
	}
	body := renderList(view, state)
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "Item b0000000000") && strings.Contains(line, "[✓1]") != strings.Contains(line, "Item b00000000001") {
			t.Errorf("the review chip is on the wrong card: %q", line)
		}
	}
	if !strings.Contains(body, "[✓1]") {
		t.Errorf("no card has the chip of the approval:\n%s", body)
	}
}

// TestPRsLoad_gitProcessesDoNotGrowWithTheRows: a load of the list starts as many git processes for 8 pull requests of the workspace whose head moved as for 2.
func TestPRsLoad_gitProcessesDoNotGrowWithTheRows(t *testing.T) {
	counts := map[int]int32{}
	for _, n := range []int{2, 8} {
		workdir := newPRWorkspace(t)
		for i := range n {
			hash := fmt.Sprintf("e%011d", i)
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: prListURL, Branch: review.ReviewBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Moved " + hash, Timestamp: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC)}}); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			if err := review.InsertReviewItem(review.ReviewItem{RepoURL: prListURL, Hash: hash, Branch: review.ReviewBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: fmt.Sprintf("#branch:topic-%d", i), HeadTip: "aaaaaaaaaaaa"}); err != nil {
				t.Fatalf("InsertReviewItem: %v", err)
			}
			if err := cache.ExecLocked(func(db *sql.DB) error {
				_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, ?, 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, prListURL, fmt.Sprintf("topic-%d", i))
				return err
			}); err != nil {
				t.Fatalf("insert observation: %v", err)
			}
		}
		var calls atomic.Int32
		restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
			calls.Add(1)
			return git.DefaultExec(ctx, dir, args)
		})
		page := loadPRs(workdir, tuicore.PagedQuery{Limit: tuicore.PageSize})
		restore()
		if page.Err != nil || len(page.Rows) != n {
			t.Fatalf("load of %d pull requests: %d rows, %v", n, len(page.Rows), page.Err)
		}
		counts[n] = calls.Load()
	}
	if counts[8] != counts[2] {
		t.Errorf("git processes of a load = %d for 2 pull requests and %d for 8, want no growth with the rows", counts[2], counts[8])
	}
}
