// view_releases.go - Release list view
package tuirelease

import (
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// releasesView displays a list of releases.
type releasesView struct {
	workdir      string
	ws           gitmsg.Workspace // the value of the last load
	width        int
	height       int
	loaded       bool
	showEmail    bool
	allReleases  []release.Release
	cardList     *tuicore.CardList
	searchActive bool
	searchInput  textinput.Model
	searchQuery  string
	pag          tuicore.Pagination
	restoreID    string // item ID to reselect after reload ("" = none)
}

// newReleasesView creates a new releases view.
func newReleasesView(workdir string) *releasesView {
	searchInput := textinput.New()
	searchInput.Placeholder = "Filter releases..."
	searchInput.CharLimit = 100
	searchInput.Prompt = "/ "
	tuicore.StyleTextInput(&searchInput, tuicore.Title, tuicore.Title, tuicore.Dim)
	return &releasesView{
		workdir:     workdir,
		cardList:    tuicore.NewCardList(nil),
		searchInput: searchInput,
	}
}

// SetSize sets the view dimensions.
func (v *releasesView) SetSize(w, h int) {
	v.width = w
	v.height = h
	v.cardList.SetSize(w, h-2)
}

// Activate loads the releases.
func (v *releasesView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	v.searchActive = false
	v.searchQuery = ""
	v.searchInput.SetValue("")
	v.cardList.SetCardOptions(tuicore.CardOptions{
		MaxLines:  2,
		ShowStats: false,
		Separator: true,
	})
	// Returning from this list's detail view: reselect the focused row by ID
	// after the reload. DetailSource.Index tracks left/right paging and indexes
	// the still-loaded list, so read the focused id there.
	v.restoreID = ""
	if state.DetailSource != nil && state.DetailSource.Path == "/release/list" {
		if id, ok := v.GetItemAt(state.DetailSource.Index); ok {
			v.restoreID = id
		}
	}
	v.pag.Reset()
	return v.loadReleases()
}

// Refresh reloads releases in place, preserving the focused row by ID.
func (v *releasesView) Refresh(_ *tuicore.State) tea.Cmd {
	if id, ok := v.cardList.SelectedID(); ok {
		v.restoreID = id
	}
	v.pag.ResetForRefresh(len(v.cardList.Items()))
	return v.loadReleases()
}

// navigateToSelected navigates to the selected release's detail view.
func (v *releasesView) navigateToSelected() tea.Cmd {
	item, ok := v.cardList.SelectedItem()
	if !ok {
		return nil
	}
	releaseID := item.ItemID()
	items := v.cardList.Items()
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location:    tuicore.LocReleaseDetail(releaseID),
			Action:      tuicore.NavPush,
			SourcePath:  "/release/list",
			SourceIndex: v.cardList.Selected(),
			SourceTotal: v.pag.Total(len(items)),
		}
	}
}

// GetItemAt returns the item ID at the given index.
func (v *releasesView) GetItemAt(index int) (string, bool) {
	items := v.cardList.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// GetItemCount returns the total number of items.
func (v *releasesView) GetItemCount() int {
	return len(v.cardList.Items())
}

// Update handles messages.
func (v *releasesView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case releasesLoadedMsg:
		v.pag.Loading = false
		v.loaded = true
		if msg.err != nil {
			state.SetMessage(msg.err.Error(), tuicore.MessageTypeError)
			return nil
		}
		v.ws = msg.ws
		v.pag.HasMore = msg.hasMore
		v.pag.SetTotal(msg.total)
		if msg.append {
			v.allReleases = append(v.allReleases, msg.releases...)
			newItems := make([]tuicore.DisplayItem, len(msg.releases))
			for i, rel := range msg.releases {
				newItems[i] = tuicore.NewItem(rel.ID, "release", "release", rel.Timestamp, releaseItemData{
					Release:      rel,
					ShowEmail:    v.showEmail,
					UserEmail:    v.ws.Email,
					WorkspaceURL: v.ws.RepoURL,
				})
			}
			v.cardList.AppendItems(newItems)
		} else {
			v.allReleases = msg.releases
			v.applyFilter()
			if v.restoreID != "" {
				v.cardList.SelectByID(v.restoreID)
				v.restoreID = ""
			}
		}
		if len(msg.releases) > 0 {
			v.pag.Cursor = cache.PageCursor(msg.releases[len(msg.releases)-1].Timestamp, protocol.RefHash(msg.releases[len(msg.releases)-1].ID))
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
				return tea.Batch(tuicore.ConsumedCmd, v.loadMoreReleases())
			}
			return tuicore.ConsumedCmd
		}
		if key, ok := msg.(tea.KeyPressMsg); ok {
			return v.handleKey(key)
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

// IsInputActive returns true when search input is active.
func (v *releasesView) IsInputActive() bool {
	return v.searchActive
}

// handleKey handles the list keys: n opens the new release form, r reloads the list, / opens search.
func (v *releasesView) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "n":
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocReleaseNew,
				Action:   tuicore.NavPush,
			}
		}
	case "r":
		if id, ok := v.cardList.SelectedID(); ok {
			v.restoreID = id
		}
		v.pag.ResetForRefresh(len(v.cardList.Items()))
		return v.loadReleases()
	case "/":
		v.searchActive = true
		v.searchInput.SetValue(v.searchQuery)
		return v.searchInput.Focus()
	}
	return nil
}

// handleSearchKey handles keys while the search input is focused: esc clears, enter applies the filter.
func (v *releasesView) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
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

// applyFilter filters releases by search query and updates the card list.
func (v *releasesView) applyFilter() {
	filtered := v.allReleases
	if v.searchQuery != "" {
		pattern := tuicore.CompileSearchPattern(v.searchQuery)
		var matched []release.Release
		for _, rel := range filtered {
			if pattern != nil && (pattern.MatchString(rel.Subject) || pattern.MatchString(rel.Version) || pattern.MatchString(rel.Tag)) {
				matched = append(matched, rel)
			}
		}
		filtered = matched
	}
	v.cardList.SetCardOptions(tuicore.CardOptions{
		MaxLines:      2,
		ShowStats:     false,
		Separator:     true,
		HighlightText: v.searchQuery,
	})
	items := make([]tuicore.DisplayItem, len(filtered))
	for i, rel := range filtered {
		items[i] = tuicore.NewItem(rel.ID, "release", "release", rel.Timestamp, releaseItemData{
			Release:      rel,
			ShowEmail:    v.showEmail,
			UserEmail:    v.ws.Email,
			WorkspaceURL: v.ws.RepoURL,
		})
	}
	v.cardList.SetItems(items)
}

// Render renders the view.
func (v *releasesView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var content string
	if !v.loaded {
		content = "Loading releases..."
	} else if len(v.cardList.Items()) == 0 {
		content = tuicore.Dim.Render("  No releases found")
	} else {
		v.cardList.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())
		content = v.cardList.View()
	}

	var footer string
	if v.searchActive {
		v.searchInput.SetWidth(wrapper.ContentWidth() - 5)
		footer = v.searchInput.View()
	} else {
		footer = tuicore.RenderFooter(state.Registry, tuicore.ReleaseList, nil)
	}
	return wrapper.Render(content, footer)
}

// Title returns the view title.
func (v *releasesView) Title() string {
	title := protocol.TypeGlyph("release", "") + "  Releases"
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
func (v *releasesView) HeaderInfo() (position int, total string) {
	items := v.cardList.Items()
	if len(items) == 0 {
		return 0, ""
	}
	return v.cardList.Selected() + 1, v.pag.TotalDisplay(len(items))
}

// Bindings returns keybindings for this view.
func (v *releasesView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	lfsPush := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartLFSPush == nil {
			return false, nil
		}
		return true, ctx.StartLFSPush()
	}
	checkLFS := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.CheckLFS == nil {
			return false, nil
		}
		return true, ctx.CheckLFS()
	}
	return []tuicore.Binding{
		{Key: "n", Label: "new", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: noop},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: noop},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: push},
		{Key: "l", Label: "check lfs", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: checkLFS},
		{Key: "L", Label: "push lfs", Contexts: []tuicore.Context{tuicore.ReleaseList}, Handler: lfsPush},
	}
}

type releasesLoadedMsg struct {
	ws       gitmsg.Workspace
	releases []release.Release
	hasMore  bool
	append   bool
	total    int
	err      error
}

// loadReleases fetches the first page of releases for the workspace and delivers a releasesLoadedMsg.
func (v *releasesView) loadReleases() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	limit := v.pag.Limit()
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := ws.RepoURL
		branch := release.ReleaseBranch

		res := release.GetReleases(repoURL, branch, "", limit+1)
		if !res.Success {
			return releasesLoadedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		releases, hasMore := tuicore.TrimPage(res.Data, limit)
		total, _ := release.CountReleases(repoURL, branch)
		return releasesLoadedMsg{ws: ws, releases: releases, hasMore: hasMore, total: total}
	}
}

// loadMoreReleases fetches the next page after the pagination cursor and delivers a releasesLoadedMsg.
func (v *releasesView) loadMoreReleases() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	cursor := v.pag.Cursor
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := ws.RepoURL
		branch := release.ReleaseBranch

		res := release.GetReleases(repoURL, branch, cursor, tuicore.PageSize+1)
		if !res.Success {
			return releasesLoadedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		releases, hasMore := tuicore.TrimPage(res.Data, tuicore.PageSize)
		return releasesLoadedMsg{ws: ws, releases: releases, hasMore: hasMore, append: true}
	}
}

// LoadMorePosts implements the loadMoreHandler interface for infinite scroll.
func (v *releasesView) LoadMorePosts() tea.Cmd {
	return v.pag.LoadMore(v.loadMoreReleases)
}
