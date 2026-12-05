// view_milestones.go - Milestones list view for PM
package tuipm

import (
	"cmp"
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// milestonesView displays a list of milestones.
type milestonesView struct {
	workdir        string
	repoURL        protocol.RepoID
	branch         string
	isRemote       bool
	width          int
	height         int
	loaded         bool
	showAll        bool
	assigneeFilter string           // "" = all, "me" = created by me
	ws             gitmsg.Workspace // the value of the last load
	showEmail      bool
	cardList       *tuicore.CardList
	allMilestones  []pm.Milestone
	searchActive   bool
	searchInput    textinput.Model
	searchQuery    string
	pag            tuicore.Pagination
	restoreID      string // item ID to reselect after reload ("" = none)
}

// newMilestonesView creates a new milestones view.
func newMilestonesView(workdir string) *milestonesView {
	searchInput := textinput.New()
	searchInput.Placeholder = "Filter milestones..."
	searchInput.CharLimit = 100
	searchInput.Prompt = "/ "
	tuicore.StyleTextInput(&searchInput, tuicore.Title, tuicore.Title, tuicore.Dim)
	return &milestonesView{
		workdir:     workdir,
		cardList:    tuicore.NewCardList(nil),
		searchInput: searchInput,
	}
}

// SetSize sets the view dimensions.
func (v *milestonesView) SetSize(w, h int) {
	v.width = w
	v.height = h
	v.cardList.SetSize(w, h-3)
}

// Activate loads the milestones.
func (v *milestonesView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	v.searchActive = false
	v.searchQuery = ""
	v.searchInput.SetValue("")
	loc := state.Router.Location()
	url := loc.RepoParam("url")
	branch := loc.Param("branch")
	if url != "" {
		v.repoURL = url
		v.branch = branch
		v.isRemote = true
	} else {
		v.repoURL = "" // the repository of the workspace, read by each load
		v.branch = pm.PMBranch
		v.isRemote = false
	}
	v.cardList.SetCardOptions(tuicore.CardOptions{
		MaxLines:  1,
		ShowStats: true,
		Separator: true,
	})
	// Returning from this list's detail view: reselect the focused row by ID
	// after the reload. DetailSource.Index tracks left/right paging and indexes
	// the still-loaded list, so read the focused id there.
	v.restoreID = ""
	if state.DetailSource != nil && state.DetailSource.Path == "/pm/milestones" {
		if id, ok := v.GetItemAt(state.DetailSource.Index); ok {
			v.restoreID = id
		}
	}
	v.pag.Reset()
	return v.loadMilestones()
}

// Refresh reloads milestones in place, preserving the focused row by ID.
func (v *milestonesView) Refresh(_ *tuicore.State) tea.Cmd {
	if id, ok := v.cardList.SelectedID(); ok {
		v.restoreID = id
	}
	v.pag.ResetForRefresh(len(v.cardList.Items()))
	return v.loadMilestones()
}

// loadMilestones fetches the first page of milestones for the selected states.
func (v *milestonesView) loadMilestones() tea.Cmd {
	v.pag.StartLoading()
	showAll := v.showAll
	repoURL := v.repoURL
	branch := v.branch
	workdir := v.workdir
	limit := v.pag.Limit()
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := cmp.Or(repoURL, ws.RepoURL)
		var states []string
		if showAll {
			states = []string{string(pm.StateOpen), string(pm.StateClosed), string(pm.StateCancelled)}
		} else {
			states = []string{string(pm.StateOpen)}
		}
		result := pm.GetMilestones(repoURL, branch, states, "", limit+1)
		if !result.Success {
			return milestonesLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		milestones, hasMore := tuicore.TrimPage(result.Data, limit)
		unpushed, _ := git.GetUnpushedCommits(workdir, branch)
		for i := range milestones {
			ref := protocol.ParseRef(milestones[i].ID)
			if _, ok := unpushed[ref.Value]; ok {
				milestones[i].IsUnpushed = true
			}
		}
		total, _ := pm.GetPMItemsCount(ws, pm.PMQuery{Types: []string{string(pm.ItemTypeMilestone)}, States: states, RepoURL: repoURL, Branch: branch})
		return milestonesLoadedMsg{Workspace: ws, Milestones: milestones, HasMore: hasMore, Total: total}
	}
}

// loadMoreMilestones fetches the next page of milestones from the pagination cursor.
func (v *milestonesView) loadMoreMilestones() tea.Cmd {
	v.pag.StartLoading()
	showAll := v.showAll
	repoURL := v.repoURL
	branch := v.branch
	workdir := v.workdir
	cursor := v.pag.Cursor
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := cmp.Or(repoURL, ws.RepoURL)
		var states []string
		if showAll {
			states = []string{string(pm.StateOpen), string(pm.StateClosed), string(pm.StateCancelled)}
		} else {
			states = []string{string(pm.StateOpen)}
		}
		result := pm.GetMilestones(repoURL, branch, states, cursor, tuicore.PageSize+1)
		if !result.Success {
			return milestonesLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		milestones, hasMore := tuicore.TrimPage(result.Data, tuicore.PageSize)
		unpushed, _ := git.GetUnpushedCommits(workdir, branch)
		for i := range milestones {
			ref := protocol.ParseRef(milestones[i].ID)
			if _, ok := unpushed[ref.Value]; ok {
				milestones[i].IsUnpushed = true
			}
		}
		return milestonesLoadedMsg{Workspace: ws, Milestones: milestones, HasMore: hasMore, Append: true}
	}
}

// LoadMorePosts implements the loadMoreHandler interface for infinite scroll.
func (v *milestonesView) LoadMorePosts() tea.Cmd {
	return v.pag.LoadMore(v.loadMoreMilestones)
}

// milestonesLoadedMsg signals that milestones have been loaded.
type milestonesLoadedMsg struct {
	Workspace  gitmsg.Workspace
	Milestones []pm.Milestone
	HasMore    bool
	Append     bool
	Total      int
	Err        error
}

// milestoneCreatedMsg signals that a milestone was created.
type milestoneCreatedMsg struct {
	Milestone pm.Milestone
	Err       error
}

// Update handles messages.
func (v *milestonesView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case milestonesLoadedMsg:
		v.pag.Loading = false
		if msg.Err == nil {
			v.ws = msg.Workspace
			v.pag.HasMore = msg.HasMore
			v.pag.SetTotal(msg.Total)
			if msg.Append {
				v.allMilestones = append(v.allMilestones, msg.Milestones...)
				newItems := milestonesToItems(msg.Milestones, v.ws.Email, v.showEmail, v.ws.RepoURL)
				v.cardList.AppendItems(newItems)
			} else {
				v.allMilestones = msg.Milestones
				v.applyFilter()
				if v.restoreID != "" {
					v.cardList.SelectByID(v.restoreID)
					v.restoreID = ""
				}
			}
			if len(msg.Milestones) > 0 {
				v.pag.Cursor = cache.PageCursor(msg.Milestones[len(msg.Milestones)-1].Timestamp, protocol.RefHash(msg.Milestones[len(msg.Milestones)-1].ID))
			}
			v.loaded = true
		}
		return nil

	case milestoneCreatedMsg:
		if msg.Err == nil {
			v.pag.Reset()
			return v.loadMilestones()
		}
		return nil

	case tea.KeyPressMsg, tea.MouseMsg:
		if key, ok := msg.(tea.KeyPressMsg); ok {
			if v.searchActive {
				return v.handleSearchKey(key)
			}
		} else if v.searchActive {
			return nil
		}
		consumed, activate, link := v.cardList.Update(msg)
		if link != nil {
			return func() tea.Msg { return tuicore.NavigateMsg{Location: *link, Action: tuicore.NavPush} }
		}
		if activate {
			return v.navigateToSelected()
		}
		if consumed {
			if v.cardList.NearBottom() && v.pag.CanLoadMore() {
				return tea.Batch(tuicore.ConsumedCmd, v.loadMoreMilestones())
			}
			return tuicore.ConsumedCmd
		}
		if key, ok := msg.(tea.KeyPressMsg); ok {
			return v.handleKey(key, state)
		}
	default:
		if v.searchActive {
			var cmd tea.Cmd
			v.searchInput, cmd = v.searchInput.Update(msg)
			return cmd
		}
	}
	return nil
}

// IsInputActive returns true when text input is active.
func (v *milestonesView) IsInputActive() bool {
	return v.searchActive
}

// navigateToSelected navigates to the selected milestone's detail view.
func (v *milestonesView) navigateToSelected() tea.Cmd {
	item, ok := v.cardList.SelectedItem()
	if !ok {
		return nil
	}
	milestone, ok := itemToMilestone(item)
	if !ok {
		return nil
	}
	milestoneID := milestone.ID
	items := v.cardList.Items()
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location:    tuicore.LocPMMilestoneDetail(milestoneID),
			Action:      tuicore.NavPush,
			SourcePath:  "/pm/milestones",
			SourceIndex: v.cardList.Selected(),
			SourceTotal: v.pag.Total(len(items)),
		}
	}
}

// GetItemAt returns the item ID at the given index.
func (v *milestonesView) GetItemAt(index int) (string, bool) {
	items := v.cardList.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// GetItemCount returns the total number of items.
func (v *milestonesView) GetItemCount() int {
	return len(v.cardList.Items())
}

// handleKey toggles the state and author filters, refreshes, opens the new-milestone form and starts a search.
func (v *milestonesView) handleKey(msg tea.KeyPressMsg, _ *tuicore.State) tea.Cmd {
	switch msg.String() {
	case "F":
		v.showAll = !v.showAll
		v.pag.Reset()
		return v.loadMilestones()
	case "m":
		if v.assigneeFilter == "" {
			v.assigneeFilter = "me"
		} else {
			v.assigneeFilter = ""
		}
		v.applyFilter()
		return nil
	case "r":
		if id, ok := v.cardList.SelectedID(); ok {
			v.restoreID = id
		}
		v.pag.ResetForRefresh(len(v.cardList.Items()))
		return v.loadMilestones()
	case "n":
		if v.isRemote {
			return nil
		}
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocPMNewMilestone,
				Action:   tuicore.NavPush,
			}
		}
	case "/":
		v.searchActive = true
		v.searchInput.SetValue(v.searchQuery)
		return v.searchInput.Focus()
	}
	return nil
}

// handleSearchKey feeds the search input and refilters the list on every keystroke.
func (v *milestonesView) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		v.searchActive = false
		v.searchQuery = ""
		v.searchInput.SetValue("")
		v.searchInput.Blur()
		v.applyFilter()
		return nil
	case "enter":
		v.searchQuery = v.searchInput.Value()
		v.searchActive = false
		v.searchInput.Blur()
		v.applyFilter()
		return nil
	}
	var cmd tea.Cmd
	v.searchInput, cmd = v.searchInput.Update(msg)
	v.searchQuery = v.searchInput.Value()
	v.applyFilter()
	return cmd
}

// applyFilter filters milestones by author and search query, then updates the card list.
func (v *milestonesView) applyFilter() {
	filtered := v.allMilestones
	if v.assigneeFilter == "me" && v.ws.Email != "" {
		var mine []pm.Milestone
		for _, ms := range filtered {
			if resolve.SamePerson(ms.Author.Email, v.ws.Email) {
				mine = append(mine, ms)
			}
		}
		filtered = mine
	}
	if v.searchQuery != "" {
		pattern := tuicore.CompileSearchPattern(v.searchQuery)
		var matched []pm.Milestone
		for _, ms := range filtered {
			if pattern != nil && pattern.MatchString(ms.Title) {
				matched = append(matched, ms)
			}
		}
		filtered = matched
	}
	v.cardList.SetCardOptions(tuicore.CardOptions{
		MaxLines:      1,
		ShowStats:     true,
		Separator:     true,
		HighlightText: v.searchQuery,
	})
	v.cardList.SetItems(milestonesToItems(filtered, v.ws.Email, v.showEmail, v.ws.RepoURL))
}

// Render renders the milestones view.
func (v *milestonesView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var content string
	if !v.loaded {
		content = "Loading milestones..."
	} else if len(v.cardList.Items()) == 0 {
		if v.showAll {
			content = tuicore.Dim.Render("  No milestones")
		} else {
			content = tuicore.Dim.Render("  No open milestones")
		}
	} else {
		v.cardList.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())
		content = v.cardList.View()
	}

	var footer string
	if v.searchActive {
		v.searchInput.SetWidth(wrapper.ContentWidth() - 5)
		footer = v.searchInput.View()
	} else {
		footer = tuicore.RenderFooter(state.Registry, tuicore.PMMilestones, nil)
	}
	return wrapper.Render(content, footer)
}

// Title returns the view title.
func (v *milestonesView) Title() string {
	filter := "Open"
	if v.showAll {
		filter = "All"
	}
	title := fmt.Sprintf("%s  %s Milestones", protocol.TypeGlyph("milestone", ""), filter)
	if v.assigneeFilter == "me" {
		title += " · Mine"
	}
	if v.searchQuery != "" {
		title += fmt.Sprintf(" · /%s", v.searchQuery)
	}
	items := v.cardList.Items()
	if len(items) > 0 {
		return fmt.Sprintf("%s · %d/%s", title, v.cardList.Selected()+1, v.pag.TotalDisplay(len(items)))
	}
	return title
}

// HeaderInfo returns position info for the title.
func (v *milestonesView) HeaderInfo() (position int, total string) {
	items := v.cardList.Items()
	if len(items) == 0 {
		return 0, ""
	}
	return v.cardList.Selected() + 1, v.pag.TotalDisplay(len(items))
}

// Bindings returns keybindings for this view.
func (v *milestonesView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "n", Label: "new", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: noop},
		{Key: "F", Label: "filter", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: noop},
		{Key: "m", Label: "mine", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: noop},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: noop},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.PMMilestones}, Handler: push},
	}
}
