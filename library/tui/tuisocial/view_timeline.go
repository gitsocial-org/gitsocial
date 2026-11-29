// view_timeline.go - Main timeline view showing aggregated posts from all sources
package tuisocial

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// timelineView displays the social timeline.
type timelineView struct {
	cardlist    *tuicore.CardList
	workdir     string
	ws          gitmsg.Workspace // the value of the last load, for nested items
	gitRoot     string
	userEmail   string
	showEmail   bool
	pag         tuicore.Pagination
	identityGen int // tracks State.IdentityGeneration to detect verified badge staleness
}

// Bindings returns keybindings for the timeline view.
func (v *timelineView) Bindings() []tuicore.Binding {
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "m", Label: "my repo", Contexts: []tuicore.Context{tuicore.Timeline},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocMyRepo, Action: tuicore.NavPush}
				}
			}},
		{Key: "n", Label: "new post", Contexts: []tuicore.Context{tuicore.Timeline, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocSocialPostForm("new", ""), Action: tuicore.NavPush}
				}
			}},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.Timeline, tuicore.MyRepository}, Handler: push},
		{Key: "l", Label: "lists", Contexts: []tuicore.Context{tuicore.Timeline, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocLists, Action: tuicore.NavPush}
				}
			}},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.Timeline},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return false, nil // Handled by view
			}},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.Timeline, tuicore.Search},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Navigate != nil {
					return true, ctx.Navigate(tuicore.Search)
				}
				return true, nil
			}},
	}
}

// newTimelineView creates a new timeline view.
func newTimelineView(workdir string, userEmail string, showEmail bool) *timelineView {
	v := &timelineView{
		workdir:   workdir,
		userEmail: userEmail,
		showEmail: showEmail,
	}
	v.cardlist = tuicore.NewCardList(nil)
	v.cardlist.SetItemResolver(v.resolveItem)
	return v
}

// resolveItem fetches a post by ID via API.
func (v *timelineView) resolveItem(itemID string) (tuicore.DisplayItem, bool) {
	result := social.GetPosts(v.ws, "post:"+itemID, nil)
	if result.Success && len(result.Data) > 0 {
		post := result.Data[0]
		post.Display.UserEmail = v.userEmail
		post.Display.ShowEmail = v.showEmail
		return tuicore.NewItem(post.ID, "social", string(post.Type), post.Timestamp, post), true
	}
	return nil, false
}

// SetSize sets the view dimensions (receives inner content area).
func (v *timelineView) SetSize(width, height int) {
	v.cardlist.SetSize(width, height-3) // -3 for footer
}

// Activate loads timeline posts when the view becomes active.
func (v *timelineView) Activate(state *tuicore.State) tea.Cmd {
	// Returning from a detail view: pre-select the focused row by ID so that any
	// reload below (and ReloadItems) keeps the cursor on it. DetailSource.Index
	// tracks left/right paging and indexes the still-loaded list.
	backFromDetail := false
	if state.DetailSource != nil && state.DetailSource.Path == "/social/timeline" && len(v.cardlist.Items()) > 0 {
		if id, ok := v.GetItemAt(state.DetailSource.Index); ok {
			v.cardlist.SelectByID(id)
			backFromDetail = true
		}
	}
	if v.gitRoot == "" {
		v.gitRoot = state.GitRoot
	}
	// Identity changed: reload so verified badges update (ReloadItems keeps cursor)
	if v.identityGen != state.IdentityGeneration {
		v.identityGen = state.IdentityGeneration
		return v.loadPosts()
	}
	// Navigating back with data already loaded: cursor set above, skip reload
	if backFromDetail {
		return nil
	}
	// Instant display: synchronous preload from cache when empty
	if len(v.cardlist.Items()) == 0 {
		v.ws = gitmsg.ReadWorkspace(v.workdir)
		result := social.GetPosts(v.ws, "timeline", &social.GetPostsOptions{
			Limit: 10, GitRoot: v.gitRoot, SkipUnpushed: true,
		})
		if result.Success && len(result.Data) > 0 {
			MarkUnpushedHeads(v.ws, result.Data)
			v.cardlist.SetItems(postsToItems(result.Data, v.userEmail, v.showEmail))
		}
	}
	return v.loadPosts()
}

// Refresh reloads timeline data; ReloadItems preserves the cursor by ID.
func (v *timelineView) Refresh(state *tuicore.State) tea.Cmd {
	return v.loadPosts()
}

// loadPosts fetches timeline posts from the social API. The total count is
// loaded asynchronously so the page render isn't blocked on a multi-second
// COUNT(*).
func (v *timelineView) loadPosts() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	gitRoot := v.gitRoot
	limit := v.pag.Limit()
	pageCmd := func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := social.GetPosts(ws, "timeline", &social.GetPostsOptions{
			Limit:   limit + 1,
			GitRoot: gitRoot,
		})
		if !result.Success {
			return TimelineLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		posts, hasMore := tuicore.TrimPage(result.Data, limit)
		MarkUnpushedHeads(ws, posts)
		return TimelineLoadedMsg{Workspace: ws, Posts: posts, HasMore: hasMore}
	}
	countCmd := func() tea.Msg {
		return TimelineCountLoadedMsg{Total: social.CountTimeline(gitmsg.ReadWorkspace(workdir), gitRoot)}
	}
	return tea.Batch(pageCmd, countCmd)
}

// loadMorePosts fetches the next page of timeline posts.
func (v *timelineView) loadMorePosts() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	cursor := v.pag.Cursor
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := social.GetPosts(ws, "timeline", &social.GetPostsOptions{Limit: tuicore.PageSize + 1, Cursor: cursor})
		if !result.Success {
			return TimelineLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text()), Append: true}
		}
		posts, hasMore := tuicore.TrimPage(result.Data, tuicore.PageSize)
		MarkUnpushedHeads(ws, posts)
		return TimelineLoadedMsg{Workspace: ws, Posts: posts, HasMore: hasMore, Append: true}
	}
}

// LoadMorePosts implements the loadMoreHandler interface for infinite scroll.
func (v *timelineView) LoadMorePosts() tea.Cmd {
	return v.pag.LoadMore(v.loadMorePosts)
}

// Update handles messages and returns commands.
func (v *timelineView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg:
		consumed, activate, link := v.cardlist.Update(msg)
		if link != nil {
			return func() tea.Msg { return tuicore.NavigateMsg{Location: *link, Action: tuicore.NavPush} }
		}
		if activate {
			return v.navigateToSelected()
		}
		if consumed {
			if v.cardlist.NearBottom() && v.pag.CanLoadMore() {
				return tea.Batch(tuicore.ConsumedCmd, v.loadMorePosts())
			}
			return tuicore.ConsumedCmd
		}
		if key, ok := msg.(tea.KeyPressMsg); ok {
			return v.handleKey(key)
		}
	case TimelineLoadedMsg:
		v.handleLoaded(msg, state)
	case TimelineCountLoadedMsg:
		v.pag.SetTotal(msg.Total)
	}
	return nil
}

// navigateToSelected navigates to the selected item's detail view.
func (v *timelineView) navigateToSelected() tea.Cmd {
	item, ok := v.cardlist.SelectedItem()
	if !ok {
		return nil
	}
	items := v.cardlist.Items()
	total := v.pag.Total(len(items))
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location:    tuicore.GetNavTarget(item),
			Action:      tuicore.NavPush,
			SourcePath:  "/social/timeline",
			SourceIndex: v.cardlist.Selected(),
			SourceTotal: total,
		}
	}
}

// handleKey processes view-specific keyboard input.
func (v *timelineView) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "r":
		v.pag.ResetForRefresh(len(v.cardlist.Items()))
		return v.loadPosts()
	}
	return nil
}

// handleLoaded updates the view with loaded posts.
func (v *timelineView) handleLoaded(msg TimelineLoadedMsg, state *tuicore.State) {
	if msg.Err != nil {
		v.pag.Loading = false
		state.SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return
	}
	cursor := ""
	if len(msg.Posts) > 0 {
		cursor = msg.Posts[len(msg.Posts)-1].Timestamp.Format(time.RFC3339)
	}
	v.pag.Done(msg.HasMore, cursor)
	v.pag.SetTotal(msg.Total)
	v.ws = msg.Workspace
	items := postsToItems(msg.Posts, v.userEmail, v.showEmail)
	if msg.Append {
		v.cardlist.AppendItems(items)
	} else {
		v.cardlist.ReloadItems(items)
	}
}

// Render renders the timeline view to a string.
func (v *timelineView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	content := v.cardlist.View()

	footer := tuicore.RenderFooter(state.Registry, tuicore.Timeline, nil)
	if v.pag.Loading && len(v.cardlist.Items()) > 0 {
		footer = tuicore.RenderLoadingFooter()
	}

	return wrapper.Render(content, footer)
}

// IsInputActive returns false since timeline doesn't have text input.
func (v *timelineView) IsInputActive() bool {
	return false
}

// UpdateItem updates an item in the list by ID.
func (v *timelineView) UpdateItem(item tuicore.DisplayItem) {
	items := v.cardlist.Items()
	for i, existing := range items {
		if existing.ItemID() == item.ItemID() {
			items[i] = item
			v.cardlist.SetItems(items)
			return
		}
	}
}

// RemoveItem removes an item from the list by ID.
func (v *timelineView) RemoveItem(itemID string) {
	items := v.cardlist.Items()
	for i, item := range items {
		if item.ItemID() == itemID {
			v.cardlist.SetItems(append(items[:i], items[i+1:]...))
			return
		}
	}
}

// DisplayItems returns all timeline items.
func (v *timelineView) DisplayItems() []tuicore.DisplayItem {
	return v.cardlist.Items()
}

// SetDisplayItems replaces all timeline items (extension-agnostic).
func (v *timelineView) SetDisplayItems(items []tuicore.DisplayItem) {
	v.cardlist.ReloadItems(items)
}

// SelectedDisplayItem returns the currently selected item (extension-agnostic).
func (v *timelineView) SelectedDisplayItem() (tuicore.DisplayItem, bool) {
	return v.cardlist.SelectedItem()
}

// HeaderInfo returns position and total for the header display.
func (v *timelineView) HeaderInfo() (position int, total string) {
	items := v.cardlist.Items()
	if len(items) == 0 || v.pag.Loading {
		return 0, ""
	}
	return v.cardlist.Selected() + 1, v.pag.TotalDisplay(len(items))
}

// GetDisplayItemAt returns the full DisplayItem at the given index.
func (v *timelineView) GetDisplayItemAt(index int) (tuicore.DisplayItem, bool) {
	items := v.cardlist.Items()
	if index >= 0 && index < len(items) {
		return items[index], true
	}
	return nil, false
}

// GetItemAt returns the post ID at the given index.
func (v *timelineView) GetItemAt(index int) (string, bool) {
	items := v.cardlist.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// GetItemCount returns the total number of items.
func (v *timelineView) GetItemCount() int {
	return len(v.cardlist.Items())
}
