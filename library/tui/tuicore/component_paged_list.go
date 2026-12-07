// component_paged_list.go - A list view of pages of rows with a "mine" filter, a search and a table of keys
package tuicore

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// autoLoads is the most loads that one key of the user starts while a filter is on.
const autoLoads = 5

// PagedRow is one row of a paged list: its card, the texts that the search reads and the "mine" mark.
type PagedRow struct {
	Item  DisplayItem
	Texts []string
	Mine  bool
}

// PagedQuery is what one load of a paged list reads.
type PagedQuery struct {
	Route     Location
	ShowAll   bool
	ShowEmail bool
	Cursor    string // "" for the first page
	Limit     int
}

// PagedPage is the result of one load: at most Limit rows, the cursor of the next page, and the total of a first page.
type PagedPage struct {
	Rows    []PagedRow
	Cursor  string
	HasMore bool
	Total   int
	Err     error
}

// PagedKey is one key of a paged list: a view row has an action, a host row keeps its handler.
type PagedKey struct {
	Key     string
	Label   string
	Action  func(l *PagedList) tea.Cmd
	Hidden  func(route Location) bool
	Handler func(ctx *HandlerContext) (bool, tea.Cmd)
}

// PagedListSpec holds what differs between two paged lists.
type PagedListSpec struct {
	Context   Context
	Path      string // the source path that a detail view reads
	Glyph     string
	Noun      string // the plural in the title, such as "Milestones"
	OpenWord  string // the title word of the default states, such as "Open"; "" for a list with no state toggle
	EmptyOpen string
	EmptyAll  string
	Card      CardOptions
	Load      func(q PagedQuery) PagedPage // runs in a command, so it reads the workspace value itself
	Open      func(id string) Location
	Keys      []PagedKey
}

// PagedList is a list view that loads its rows by pages and filters the loaded rows.
type PagedList struct {
	spec        PagedListSpec
	cardList    *CardList
	searchInput textinput.Model
	showEmail   bool
	// the state of the location
	route        Location
	rows         []PagedRow
	loaded       bool
	showAll      bool
	mine         bool
	searchActive bool
	query        string
	restoreID    string // the item to select after the next first page
	pag          Pagination
	load         int    // the number of the last load; a result of an older load is dropped
	loadErr      string // the error of the last failed load, which a later load clears
	autoLeft     int    // the loads that the last key of the user can still start
}

// pagedLoadedMsg is the result of one load of a list.
type pagedLoadedMsg struct {
	list       *PagedList
	load       int
	appendPage bool
	page       PagedPage
}

// NewPagedList creates a paged list from its spec.
func NewPagedList(spec PagedListSpec) *PagedList {
	input := textinput.New()
	input.Placeholder = "Filter " + strings.ToLower(spec.Noun) + "..."
	input.CharLimit = 100
	input.Prompt = "/ "
	StyleTextInput(&input, Title, Title, Dim)
	return &PagedList{spec: spec, cardList: NewCardList(nil), searchInput: input}
}

// OpenAction returns a key action that opens a location.
func OpenAction(loc Location) func(*PagedList) tea.Cmd {
	return func(*PagedList) tea.Cmd { return navigateTo(loc) }
}

// PushHandler is the handler of the push key of a view.
func PushHandler(ctx *HandlerContext) (bool, tea.Cmd) {
	if ctx.StartPush == nil {
		return false, nil
	}
	return true, ctx.StartPush()
}

// SetSize sets the view dimensions.
func (l *PagedList) SetSize(w, h int) {
	l.cardList.SetSize(w, h)
}

// Activate reads the route and loads the first page; a route of another repository starts with no filter, and returning from a detail view selects its item again.
func (l *PagedList) Activate(state *State) tea.Cmd {
	l.showEmail = state.ShowEmailOnCards
	l.searchActive = false
	l.query = ""
	l.searchInput.SetValue("")
	route := state.Router.Location()
	if !maps.Equal(l.route.Params, route.Params) {
		l.showAll, l.mine = false, false
	}
	l.route = route
	l.cardList.SetCardOptions(l.spec.Card)
	l.restoreID = ""
	if state.DetailSource != nil && state.DetailSource.Path == l.spec.Path {
		l.restoreID, _ = l.GetItemAt(state.DetailSource.Index)
	}
	l.pag.Reset()
	l.autoLeft = autoLoads
	return l.startLoad("", PageSize, false)
}

// Refresh reads the display setting and reloads the list.
func (l *PagedList) Refresh(state *State) tea.Cmd {
	l.showEmail = state.ShowEmailOnCards
	return l.Reload()
}

// Reload loads the loaded rows again and keeps the selected item, the filters, the search and the next page.
func (l *PagedList) Reload() tea.Cmd {
	if id, ok := l.cardList.SelectedID(); ok {
		l.restoreID = id
	}
	return l.startLoad("", max(len(l.rows), PageSize), false)
}

// LoadFromTop loads the first page with no selection to keep.
func (l *PagedList) LoadFromTop() tea.Cmd {
	l.restoreID = ""
	l.pag.Reset()
	l.autoLeft = autoLoads
	return l.startLoad("", PageSize, false)
}

// ToggleAll changes between the default states and all states, and loads from the top.
func (l *PagedList) ToggleAll() tea.Cmd {
	l.showAll = !l.showAll
	return l.LoadFromTop()
}

// ToggleMine changes the "mine" filter.
func (l *PagedList) ToggleMine() tea.Cmd {
	l.mine = !l.mine
	l.show()
	l.autoLeft = autoLoads
	return l.fill()
}

// OpenSearch opens the search input with the present query.
func (l *PagedList) OpenSearch() tea.Cmd {
	l.searchActive = true
	l.searchInput.SetValue(l.query)
	return l.searchInput.Focus()
}

// LoadMorePosts loads the next page for the user when there is one and no load runs; with a filter on, the page can start autoLoads-1 more.
func (l *PagedList) LoadMorePosts() tea.Cmd {
	return l.pag.LoadMore(func() tea.Cmd {
		l.autoLeft = autoLoads - 1
		return l.loadNext()
	})
}

// loadNext loads the page after the cursor.
func (l *PagedList) loadNext() tea.Cmd {
	return l.startLoad(l.pag.Cursor, PageSize, true)
}

// startLoad gives the load a new number and returns the command that runs it.
func (l *PagedList) startLoad(cursor string, limit int, appendPage bool) tea.Cmd {
	l.load++
	l.pag.StartLoading()
	list, number, load := l, l.load, l.spec.Load
	q := PagedQuery{Route: l.route, ShowAll: l.showAll, ShowEmail: l.showEmail, Cursor: cursor, Limit: limit}
	return func() tea.Msg {
		return pagedLoadedMsg{list: list, load: number, appendPage: appendPage, page: load(q)}
	}
}

// fill loads the next page while a filter is on, the matches do not reach the end of the screen and the last key of the user can start a load.
func (l *PagedList) fill() tea.Cmd {
	if !l.filtered() || !l.pag.CanLoadMore() || l.autoLeft <= 0 {
		return nil
	}
	if len(l.cardList.Items()) > 0 && !l.cardList.NearBottom() {
		return nil
	}
	l.autoLeft--
	return l.loadNext()
}

// filtered reports whether "mine" or a search hides rows.
func (l *PagedList) filtered() bool {
	return l.mine || l.query != ""
}

// visible returns the items of the rows that pass the filters.
func (l *PagedList) visible(rows []PagedRow) []DisplayItem {
	pattern := CompileSearchPattern(l.query)
	items := make([]DisplayItem, 0, len(rows))
	for _, row := range rows {
		if l.mine && !row.Mine {
			continue
		}
		if pattern != nil && !slices.ContainsFunc(row.Texts, pattern.MatchString) {
			continue
		}
		items = append(items, row.Item)
	}
	return items
}

// show puts the rows that pass the filters into the card list, with the selection on the first row.
func (l *PagedList) show() {
	opts := l.spec.Card
	opts.HighlightText = l.query
	l.cardList.SetCardOptions(opts)
	l.cardList.SetItems(l.visible(l.rows))
}

// applyPage takes the result of the last load: a first page replaces the rows, a next page appends the rows that pass the filters.
func (l *PagedList) applyPage(msg pagedLoadedMsg, state *State) tea.Cmd {
	l.loaded = true
	if msg.page.Err != nil {
		l.pag.Loading = false
		l.loadErr = msg.page.Err.Error()
		state.SetMessage(l.loadErr, MessageTypeError)
		return nil
	}
	if l.loadErr != "" && state.MessageType == MessageTypeError && state.Message == l.loadErr {
		state.SetMessage("", MessageTypeNone)
	}
	l.loadErr = ""
	l.pag.Done(msg.page.HasMore, msg.page.Cursor)
	l.pag.SetTotal(msg.page.Total)
	if msg.appendPage {
		l.rows = append(l.rows, msg.page.Rows...)
		l.cardList.AppendItems(l.visible(msg.page.Rows))
		return l.fill()
	}
	l.rows = msg.page.Rows
	l.show()
	if l.restoreID != "" {
		l.cardList.SelectByID(l.restoreID)
		l.restoreID = ""
	}
	return l.fill()
}

// Update takes the results of its own loads, the keys and the mouse.
func (l *PagedList) Update(msg tea.Msg, state *State) tea.Cmd {
	switch msg := msg.(type) {
	case pagedLoadedMsg:
		if msg.list != l || msg.load != l.load {
			return nil
		}
		return l.applyPage(msg, state)
	case tea.KeyPressMsg, tea.MouseMsg:
		return l.handleInput(msg)
	default:
		if l.searchActive {
			var cmd tea.Cmd
			l.searchInput, cmd = l.searchInput.Update(msg)
			return cmd
		}
	}
	return nil
}

// handleInput gives a key to the open search, else to the card list, else to the key table.
func (l *PagedList) handleInput(msg tea.Msg) tea.Cmd {
	key, isKey := msg.(tea.KeyPressMsg)
	if l.searchActive {
		if isKey {
			return l.handleSearchKey(key)
		}
		return nil
	}
	consumed, activate, link := l.cardList.Update(msg)
	if link != nil {
		return navigateTo(*link)
	}
	if activate {
		return l.openSelected()
	}
	if consumed {
		if l.cardList.NearBottom() && l.pag.CanLoadMore() {
			return tea.Batch(ConsumedCmd, l.LoadMorePosts())
		}
		return ConsumedCmd
	}
	if resolveListAction(msg) == listActionMoveDown && l.pag.CanLoadMore() {
		return tea.Batch(ConsumedCmd, l.LoadMorePosts())
	}
	if !isKey {
		return nil
	}
	for _, k := range l.spec.Keys {
		if k.Key == key.String() && k.Action != nil && !l.hidden(k) {
			return k.Action(l)
		}
	}
	return nil
}

// handleSearchKey feeds the search input and filters the rows again on each key.
func (l *PagedList) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
	var cmd tea.Cmd
	switch msg.String() {
	case "esc":
		l.autoLeft = 0
		l.searchActive = false
		l.query = ""
		l.searchInput.SetValue("")
		l.searchInput.Blur()
	case "enter":
		l.query = l.searchInput.Value()
		l.searchActive = false
		l.searchInput.Blur()
	default:
		l.searchInput, cmd = l.searchInput.Update(msg)
		l.query = l.searchInput.Value()
	}
	l.show()
	if msg.String() != "esc" {
		l.autoLeft = autoLoads
	}
	return tea.Batch(cmd, l.fill())
}

// hidden reports whether a key is off on the present route.
func (l *PagedList) hidden(k PagedKey) bool {
	return k.Hidden != nil && k.Hidden(l.route)
}

// openSelected opens the detail view of the selected row.
func (l *PagedList) openSelected() tea.Cmd {
	item, ok := l.cardList.SelectedItem()
	if !ok {
		return nil
	}
	msg := NavigateMsg{
		Location:    l.spec.Open(item.ItemID()),
		Action:      NavPush,
		SourcePath:  l.spec.Path,
		SourceIndex: l.cardList.Selected(),
		SourceTotal: l.pag.Total(len(l.cardList.Items())),
	}
	if l.filtered() {
		msg.SourceTotal = len(l.cardList.Items())
	}
	return func() tea.Msg { return msg }
}

// totalText is the count of the title: the rows that match with + while more pages exist when a filter is on, else the count of the list.
func (l *PagedList) totalText(shown int) string {
	if !l.filtered() {
		return l.pag.TotalDisplay(shown)
	}
	if l.pag.HasMore {
		return humanCount(shown) + "+"
	}
	return humanCount(shown)
}

// GetItemAt returns the item ID at the given index.
func (l *PagedList) GetItemAt(index int) (string, bool) {
	items := l.cardList.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// SetSourceCursor selects the row that the detail of the list shows after left or right.
func (l *PagedList) SetSourceCursor(index int) {
	l.cardList.SetSelected(index)
}

// GetItemCount returns the count of the rows that the list shows.
func (l *PagedList) GetItemCount() int {
	return len(l.cardList.Items())
}

// IsInputActive returns true when the search input is open.
func (l *PagedList) IsInputActive() bool {
	return l.searchActive
}

// Render renders the rows, the loading text or the empty text, and the footer or the open search input.
func (l *PagedList) Render(state *State) string {
	wrapper := NewViewWrapper(state)
	var content string
	switch {
	case !l.loaded || len(l.cardList.Items()) == 0 && l.pag.Loading:
		content = "Loading " + strings.ToLower(l.spec.Noun) + "..."
	case len(l.cardList.Items()) == 0 && l.filtered() && l.pag.HasMore:
		content = Dim.Render(fmt.Sprintf("  No match in the first %d %s; press j to search more", len(l.rows), strings.ToLower(l.spec.Noun)))
	case len(l.cardList.Items()) == 0 && l.showAll:
		content = Dim.Render("  " + l.spec.EmptyAll)
	case len(l.cardList.Items()) == 0:
		content = Dim.Render("  " + l.spec.EmptyOpen)
	default:
		l.cardList.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())
		content = l.cardList.View()
	}
	if l.searchActive {
		l.searchInput.SetWidth(wrapper.ContentWidth() - 5)
		return wrapper.Render(content, l.searchInput.View())
	}
	off := map[string]bool{}
	for _, k := range l.spec.Keys {
		off[k.Key] = l.hidden(k)
	}
	return wrapper.Render(content, RenderFooter(state.Registry, l.spec.Context, off))
}

// Title returns the title with the state word, the filters and the position.
func (l *PagedList) Title() string {
	title := l.spec.Glyph + "  " + l.spec.Noun
	if l.spec.OpenWord != "" {
		word := l.spec.OpenWord
		if l.showAll {
			word = "All"
		}
		title = fmt.Sprintf("%s  %s %s", l.spec.Glyph, word, l.spec.Noun)
	}
	if l.mine {
		title += " · Mine"
	}
	if l.query != "" {
		title += " · /" + l.query
	}
	if position, total := l.HeaderInfo(); total != "" {
		return fmt.Sprintf("%s · %d/%s", title, position, total)
	}
	return title
}

// HeaderInfo returns the position of the selection and the count of the title.
func (l *PagedList) HeaderInfo() (position int, total string) {
	shown := len(l.cardList.Items())
	if shown == 0 {
		return 0, ""
	}
	return l.cardList.Selected() + 1, l.totalText(shown)
}

// Bindings returns the key table as bindings: a view row gets a handler that does nothing, because the list acts on its key.
func (l *PagedList) Bindings() []Binding {
	noop := func(*HandlerContext) (bool, tea.Cmd) { return false, nil }
	bindings := make([]Binding, len(l.spec.Keys))
	for i, k := range l.spec.Keys {
		handler := k.Handler
		if handler == nil {
			handler = noop
		}
		bindings[i] = Binding{Key: k.Key, Label: k.Label, Contexts: []Context{l.spec.Context}, Handler: handler}
	}
	return bindings
}
