// view_prs.go - Pull request list view
package tuireview

import (
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// prsView displays a list of pull requests.
type prsView struct {
	workdir        string
	workspaceURL   protocol.RepoID
	unpushedHeads  map[string]bool // the pull requests of the loaded pages whose head is not pushed
	width          int
	height         int
	loaded         bool
	showEmail      bool
	userEmail      string
	assigneeFilter string // "" = all, "me" = my PRs
	showAll        bool   // false = open only, true = open + merged + closed
	allPRs         []review.PullRequest
	cardList       *tuicore.CardList
	searchActive   bool
	searchInput    textinput.Model
	searchQuery    string
	pag            tuicore.Pagination
	restoreID      string // item ID to reselect after reload ("" = none)
}

// newPRsView creates a new pull requests view.
func newPRsView(workdir string) *prsView {
	searchInput := textinput.New()
	searchInput.Placeholder = "Filter pull requests..."
	searchInput.CharLimit = 100
	searchInput.Prompt = "/ "
	tuicore.StyleTextInput(&searchInput, tuicore.Title, tuicore.Title, tuicore.Dim)
	return &prsView{
		workdir:     workdir,
		cardList:    tuicore.NewCardList(nil),
		searchInput: searchInput,
	}
}

// SetSize sets the view dimensions.
func (v *prsView) SetSize(w, h int) {
	v.width = w
	v.height = h
	v.cardList.SetSize(w, h-2)
}

// Activate loads the pull requests.
func (v *prsView) Activate(state *tuicore.State) tea.Cmd {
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
	if state.DetailSource != nil && state.DetailSource.Path == "/review/prs" {
		if id, ok := v.GetItemAt(state.DetailSource.Index); ok {
			v.restoreID = id
		}
	}
	v.pag.Reset()
	return v.loadPRs()
}

// Refresh reloads pull requests in place, preserving the focused row by ID.
func (v *prsView) Refresh(_ *tuicore.State) tea.Cmd {
	if id, ok := v.cardList.SelectedID(); ok {
		v.restoreID = id
	}
	v.pag.ResetForRefresh(len(v.cardList.Items()))
	return v.loadPRs()
}

// navigateToSelected navigates to the selected PR's detail view.
func (v *prsView) navigateToSelected() tea.Cmd {
	item, ok := v.cardList.SelectedItem()
	if !ok {
		return nil
	}
	prID := item.ItemID()
	items := v.cardList.Items()
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location:    tuicore.LocReviewPRDetail(prID),
			Action:      tuicore.NavPush,
			SourcePath:  "/review/prs",
			SourceIndex: v.cardList.Selected(),
			SourceTotal: v.pag.Total(len(items)),
		}
	}
}

// GetItemAt returns the item ID at the given index.
func (v *prsView) GetItemAt(index int) (string, bool) {
	items := v.cardList.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// GetItemCount returns the total number of items.
func (v *prsView) GetItemCount() int {
	return len(v.cardList.Items())
}

// Update handles messages.
func (v *prsView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case prsLoadedMsg:
		v.pag.Loading = false
		v.loaded = true
		if msg.err != nil {
			state.SetMessage(msg.err.Error(), tuicore.MessageTypeError)
			return nil
		}
		v.pag.HasMore = msg.hasMore
		v.pag.SetTotal(msg.total)
		if msg.append {
			v.allPRs = append(v.allPRs, msg.prs...)
			if v.unpushedHeads == nil {
				v.unpushedHeads = map[string]bool{}
			}
			for id := range msg.unpushedHeads {
				v.unpushedHeads[id] = true
			}
			newItems := make([]tuicore.DisplayItem, len(msg.prs))
			for i, pr := range msg.prs {
				newItems[i] = tuicore.NewItem(pr.ID, "review", "pull-request", pr.Timestamp, prItemData{
					PR:           pr,
					ShowEmail:    v.showEmail,
					UserEmail:    v.userEmail,
					WorkspaceURL: v.workspaceURL,
					HeadUnpushed: v.unpushedHeads[pr.ID],
				})
			}
			v.cardList.AppendItems(newItems)
		} else {
			v.allPRs = msg.prs
			v.workspaceURL = msg.ws.RepoURL
			v.userEmail = msg.ws.Email
			v.unpushedHeads = msg.unpushedHeads
			v.applyFilter()
			if v.restoreID != "" {
				v.cardList.SelectByID(v.restoreID)
				v.restoreID = ""
			}
		}
		if len(msg.prs) > 0 {
			v.pag.Cursor = cache.PageCursor(msg.prs[len(msg.prs)-1].Timestamp, protocol.RefHash(msg.prs[len(msg.prs)-1].ID))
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
				return tea.Batch(tuicore.ConsumedCmd, v.loadMorePRs())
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
func (v *prsView) IsInputActive() bool {
	return v.searchActive
}

// handleKey opens the new-PR form, toggles the state and author filters, refreshes and starts a search.
func (v *prsView) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "n":
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocReviewNewPR,
				Action:   tuicore.NavPush,
			}
		}
	case "m":
		if v.assigneeFilter == "" {
			v.assigneeFilter = "me"
		} else {
			v.assigneeFilter = ""
		}
		v.applyFilter()
		return nil
	case "F":
		v.showAll = !v.showAll
		v.pag.Reset()
		return v.loadPRs()
	case "r":
		if id, ok := v.cardList.SelectedID(); ok {
			v.restoreID = id
		}
		v.pag.ResetForRefresh(len(v.cardList.Items()))
		return v.loadPRs()
	case "K":
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocForks,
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
func (v *prsView) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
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

// applyFilter filters PRs by author and search query, then updates the card list.
func (v *prsView) applyFilter() {
	filtered := v.allPRs
	if v.assigneeFilter == "me" && v.userEmail != "" {
		var mine []review.PullRequest
		for _, pr := range filtered {
			if resolve.SamePerson(pr.Author.Email, v.userEmail) {
				mine = append(mine, pr)
			}
		}
		filtered = mine
	}
	if v.searchQuery != "" {
		pattern := tuicore.CompileSearchPattern(v.searchQuery)
		var matched []review.PullRequest
		for _, pr := range filtered {
			if pattern != nil && pattern.MatchString(pr.Subject) {
				matched = append(matched, pr)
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
	for i, pr := range filtered {
		items[i] = tuicore.NewItem(pr.ID, "review", "pull-request", pr.Timestamp, prItemData{
			PR:           pr,
			ShowEmail:    v.showEmail,
			UserEmail:    v.userEmail,
			WorkspaceURL: v.workspaceURL,
			HeadUnpushed: v.unpushedHeads[pr.ID],
		})
	}
	v.cardList.SetItems(items)
}

// Render renders the view.
func (v *prsView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var content string
	if !v.loaded {
		content = "Loading pull requests..."
	} else if len(v.cardList.Items()) == 0 {
		if v.showAll {
			content = tuicore.Dim.Render("  No pull requests")
		} else {
			content = tuicore.Dim.Render("  No open pull requests")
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
		footer = tuicore.RenderFooter(state.Registry, tuicore.ReviewPRs, nil)
	}
	return wrapper.Render(content, footer)
}

// Title returns the view title.
func (v *prsView) Title() string {
	stateFilter := "Open"
	if v.showAll {
		stateFilter = "All"
	}
	title := fmt.Sprintf("%s  %s Pull Requests", protocol.TypeGlyph("pull-request", ""), stateFilter)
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
func (v *prsView) HeaderInfo() (position int, total string) {
	items := v.cardList.Items()
	if len(items) == 0 {
		return 0, ""
	}
	return v.cardList.Selected() + 1, v.pag.TotalDisplay(len(items))
}

// Bindings returns keybindings for this view.
func (v *prsView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "n", Label: "new", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "F", Label: "filter", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "m", Label: "mine", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "K", Label: "forks", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.ReviewPRs}, Handler: push},
	}
}

type prsLoadedMsg struct {
	prs           []review.PullRequest
	ws            gitmsg.Workspace
	unpushedHeads map[string]bool
	hasMore       bool
	append        bool
	total         int
	err           error
}

// unpushedHeads gives the ID of each pull request whose head is not pushed, so that a card render runs no git.
func unpushedHeads(ws gitmsg.Workspace, prs []review.PullRequest) map[string]bool {
	out := map[string]bool{}
	for _, pr := range prs {
		if review.IsHeadUnpushed(ws, pr) {
			out[pr.ID] = true
		}
	}
	return out
}

// loadPRs fetches the first page of pull requests with their review summaries.
func (v *prsView) loadPRs() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	limit := v.pag.Limit()
	states := v.stateFilter()
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		branch := review.ReviewBranch

		res := review.GetPullRequestsWithForks(ws, branch, states, "", limit+1)
		if !res.Success {
			return prsLoadedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}

		prs, hasMore := tuicore.TrimPage(res.Data, limit)

		// Populate review summaries in a single batch query
		keys := make([]review.PRKey, len(prs))
		for i, pr := range prs {
			keys[i] = review.PRKey{
				CommitKey: protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.RefHash(pr.ID)},
				Reviewers: pr.Reviewers,
			}
		}
		summaries := review.GetBatchReviewSummaries(ws, keys)
		for i := range prs {
			hash := protocol.RefHash(prs[i].ID)
			if s, ok := summaries[hash]; ok {
				prs[i].ReviewSummary = s
			}
		}

		total := review.CountPRsWithForks(ws, branch, states)
		return prsLoadedMsg{prs: prs, ws: ws, unpushedHeads: unpushedHeads(ws, prs), hasMore: hasMore, total: total}
	}
}

// loadMorePRs fetches the next page of pull requests from the pagination cursor.
func (v *prsView) loadMorePRs() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	cursor := v.pag.Cursor
	states := v.stateFilter()
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		branch := review.ReviewBranch

		res := review.GetPullRequestsWithForks(ws, branch, states, cursor, tuicore.PageSize+1)
		if !res.Success {
			return prsLoadedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}

		prs, hasMore := tuicore.TrimPage(res.Data, tuicore.PageSize)

		// Populate review summaries for new items only
		keys := make([]review.PRKey, len(prs))
		for i, pr := range prs {
			keys[i] = review.PRKey{
				CommitKey: protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.RefHash(pr.ID)},
				Reviewers: pr.Reviewers,
			}
		}
		summaries := review.GetBatchReviewSummaries(ws, keys)
		for i := range prs {
			hash := protocol.RefHash(prs[i].ID)
			if s, ok := summaries[hash]; ok {
				prs[i].ReviewSummary = s
			}
		}

		return prsLoadedMsg{prs: prs, ws: ws, unpushedHeads: unpushedHeads(ws, prs), hasMore: hasMore, append: true}
	}
}

// LoadMorePosts implements the loadMoreHandler interface for infinite scroll.
func (v *prsView) LoadMorePosts() tea.Cmd {
	return v.pag.LoadMore(v.loadMorePRs)
}

// stateFilter returns the PR states to query based on the showAll toggle.
func (v *prsView) stateFilter() []string {
	if v.showAll {
		return []string{"open", "merged", "closed"}
	}
	return []string{"open"}
}
