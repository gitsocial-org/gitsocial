// view_repository.go - Repository view showing posts from a single repo
package tuisocial

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// allBranches is the branch value that reads every branch of a repository.
const allBranches = "*"

// repositoryView displays posts from a specific repository.
type repositoryView struct {
	name        string
	url         string
	id          protocol.RepoID // the identity of a repository that is not the workspace; the workspace has none
	branch      string
	isWorkspace bool
	originURL   string
	lastFetch   time.Time
	cardlist    *tuicore.CardList
	workdir     string
	gitDir      string           // the common git directory of the workspace, where the list rows are
	inList      bool             // the repository is in a list of the workspace, from the last load
	ws          gitmsg.Workspace // the value of the last load, for nested items
	showEmail   bool
	cacheDir    string
	restoreID   string // item ID to reselect after reload ("" = none)

	// Unfollowed repo fetch state
	isFetching    bool
	fetchingLabel string
	fetchedMonths []string

	// Follow status detection
	allLists    []social.List
	followerSet map[protocol.RepoID]bool

	pag tuicore.Pagination
}

// Bindings returns keybindings for the repository view.
func (v *repositoryView) Bindings() []tuicore.Binding {
	return []tuicore.Binding{
		{Key: "l", Label: "lists", Contexts: []tuicore.Context{tuicore.Repository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.OpenRepoLists()
			}},
		{Key: "a", Label: "add to my lists", Contexts: []tuicore.Context{tuicore.Repository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.FollowRepository()
			}},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.Repository, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.SearchInRepository()
			}},
		{Key: "b", Label: "branches", Contexts: []tuicore.Context{tuicore.Repository, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocRepoBranches(v.id), Action: tuicore.NavPush}
				}
			}},
		{Key: "w", Label: "changes", Contexts: []tuicore.Context{tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocChanges, Action: tuicore.NavPush}
				}
			}},
		{Key: "t", Label: "tags", Contexts: []tuicore.Context{tuicore.Repository, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocRepoTags(v.id), Action: tuicore.NavPush}
				}
			}},
		{Key: "c", Label: "code", Contexts: []tuicore.Context{tuicore.Repository, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				branch := v.scopeBranch()
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{Location: tuicore.LocRepoCode(v.id, branch, "", 0, 0), Action: tuicore.NavPush}
				}
			}},
		{Key: "[/]", Label: "older/newer", Contexts: []tuicore.Context{tuicore.Repository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return false, nil // Handled by view
			}},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.Repository, tuicore.MyRepository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return false, nil // Handled by view
			}},
		{Key: "%", Label: "analytics", Contexts: []tuicore.Context{tuicore.Repository},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				repoURL := v.id
				if repoURL == "" {
					return false, nil
				}
				return true, func() tea.Msg {
					return tuicore.NavigateMsg{
						Location: tuicore.LocAnalyticsRepo(repoURL),
						Action:   tuicore.NavPush,
					}
				}
			}},
	}
}

// newRepositoryView creates a new repository view.
func newRepositoryView(workdir string) *repositoryView {
	v := &repositoryView{
		workdir: workdir,
	}
	v.cardlist = tuicore.NewCardList(nil)
	v.cardlist.SetItemResolver(v.resolveItem)
	return v
}

// resolveItem fetches a post by ID via API.
func (v *repositoryView) resolveItem(itemID string) (tuicore.DisplayItem, bool) {
	result := social.GetPost(v.ws, itemID)
	if result.Success {
		post := result.Data
		post.Display.UserEmail = v.ws.Email
		return tuicore.NewItem(post.ID, "social", string(post.Type), post.Timestamp, post), true
	}
	return nil, false
}

// SetSize sets the view dimensions (receives inner content area).
func (v *repositoryView) SetSize(width, height int) {
	v.cardlist.SetSize(width, height-3) // -3 for footer
}

// Activate loads repository posts when the view becomes active.
func (v *repositoryView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	loc := state.Router.Location()
	url := loc.Param("url")
	branch := loc.Param("branch")
	v.cacheDir = state.CacheDir
	v.workdir = state.Workdir
	v.isFetching = false
	v.fetchingLabel = ""
	ws := gitmsg.ReadWorkspace(state.Workdir)
	v.gitDir = ws.CommonDir
	v.restoreID = ""

	// Check if URL matches workspace origin
	originURL := protocol.WithoutUserInformation(string(ws.Address))
	isOriginURL := url != "" && protocol.NormalizeURL(url) == protocol.NormalizeURL(originURL)

	if url == "" || loc.Is("/social/repository/my") || isOriginURL {
		// My repository
		v.isWorkspace = true
		v.url = originURL
		v.id = ""
		v.branch = branchOrAll(branch)
		v.originURL = v.url
		v.name = "My Repository"
		v.fetchedMonths = nil
		return v.loadPosts()
	}

	// Remote repository
	v.isWorkspace = false
	v.url = url
	v.id = loc.RepoParam("url")
	v.branch = branchOrAll(branch)
	v.lastFetch = time.Time{}
	v.fetchedMonths, v.allLists, v.followerSet = nil, nil, nil
	v.name = protocol.GetDisplayName(url)

	// Check if unfollowed and has no cached data - auto-fetch
	isFollowed := cache.IsRepositoryInAnyList(v.id, v.gitDir)
	v.inList = isFollowed
	if !isFollowed && !cache.HasFetchRanges(v.id) && !storeWasFetched(v.cacheDir, v.id) {
		return v.fetchInitialMonths(state)
	}

	return v.loadPosts()
}

// storeWasFetched reports whether a fetch of the full history read the store of the repository in this cache, which writes no range.
func storeWasFetched(cacheDir string, id protocol.RepoID) bool {
	repo, err := cache.GetRepository(id)
	return err == nil && repo.LastFetch.Valid && repo.StoragePath == storage.GetStorageDir(cacheDir, id)
}

// branchOrAll returns the branch a location names, or every branch when it names none.
func branchOrAll(branch string) string {
	if branch == "" {
		return allBranches
	}
	return branch
}

// scopeBranch returns the branch the social queries take, empty for every branch; the fetch takes v.branch, where * is every branch.
func (v *repositoryView) scopeBranch() string {
	if v.branch == allBranches {
		return ""
	}
	return v.branch
}

// loadPosts fetches posts for the current repository. The total count is
// loaded asynchronously so the page render isn't blocked on a multi-second
// COUNT(*) over huge repos.
func (v *repositoryView) loadPosts() tea.Cmd {
	v.pag.StartLoading()
	v.pag.Cursor = ""
	v.pag.HasMore = false
	workdir := v.workdir
	limit := v.pag.Limit()
	isWs := v.isWorkspace
	repoURL := v.id
	repoBranch := v.scopeBranch()
	pageCmd := func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := social.GetRepositoryPosts(ws, repositoryOf(ws, repoURL, isWs), repoBranch, &social.GetPostsOptions{Limit: limit + 1})
		if !result.Success {
			return repositoryLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		posts, hasMore := tuicore.TrimPage(result.Data, limit)
		MarkUnpushedHeads(ws, posts)
		msg := repositoryLoadedMsg{Workspace: ws, Posts: posts, HasMore: hasMore}
		if !isWs {
			msg.LastFetch, msg.Months, msg.Lists, msg.Followers = readRepositoryState(ws, repoURL)
			msg.InList = cache.IsRepositoryInAnyList(repoURL, ws.CommonDir)
		}
		return msg
	}
	countCmd := func() tea.Msg {
		return repositoryCountLoadedMsg{Total: social.CountRepository(repositoryOf(gitmsg.ReadWorkspace(workdir), repoURL, isWs), repoBranch)}
	}
	return tea.Batch(pageCmd, countCmd)
}

// repositoryOf returns the identity that the view reads: that of the workspace value of the load for the workspace, else id.
func repositoryOf(ws gitmsg.Workspace, id protocol.RepoID, isWorkspace bool) protocol.RepoID {
	if isWorkspace {
		return ws.RepoURL
	}
	return id
}

// readRepositoryState reads the last fetch time, the fetched months, the lists and the followers of a repository that is not the workspace.
func readRepositoryState(ws gitmsg.Workspace, id protocol.RepoID) (time.Time, []string, []social.List, map[protocol.RepoID]bool) {
	var lastFetch time.Time
	if repo, err := cache.GetRepository(id); err == nil && repo.LastFetch.Valid {
		lastFetch, _ = time.Parse(time.RFC3339, repo.LastFetch.String)
	}
	months, _ := cache.GetFetchedMonths(id) // no months shows no range
	var lists []social.List
	if res := social.GetLists(ws); res.Success {
		lists = res.Data
	}
	followers, err := social.GetFollowerSet(ws)
	if err != nil {
		log.Debug("failed to get follower set", "error", err)
	}
	return lastFetch, months, lists, followers
}

// loadMorePosts fetches the next page of repository posts.
func (v *repositoryView) loadMorePosts() tea.Cmd {
	v.pag.StartLoading()
	workdir := v.workdir
	cursor := v.pag.Cursor
	isWs := v.isWorkspace
	repoURL := v.id
	branch := v.scopeBranch()
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := social.GetRepositoryPosts(ws, repositoryOf(ws, repoURL, isWs), branch, &social.GetPostsOptions{Limit: tuicore.PageSize + 1, Cursor: cursor})
		if !result.Success {
			return repositoryLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		posts, hasMore := tuicore.TrimPage(result.Data, tuicore.PageSize)
		MarkUnpushedHeads(ws, posts)
		return repositoryLoadedMsg{Workspace: ws, Posts: posts, HasMore: hasMore, Append: true}
	}
}

// fetchInitialMonths fetches the initial months for unfollowed repos.
func (v *repositoryView) fetchInitialMonths(state *tuicore.State) tea.Cmd {
	v.isFetching = true
	v.fetchingLabel = "Fetching posts..."
	cacheDir := state.CacheDir
	workdir := state.Workdir
	id := v.id
	branch := v.branch
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		address := social.RepositoryAddress(ws, id)
		months := social.InitialFetchMonths(ws)
		var totalPosts int
		var fetchedMonths []string
		for _, m := range months {
			result := client.FetchRepositoryRange(ws, cacheDir, address, branch, m.Start, m.End)
			if result.Success {
				totalPosts += result.Data.Items
				fetchedMonths = append(fetchedMonths, social.YearMonthFromRange(m))
			}
		}
		// Also fetch the repo's lists for exploration
		social.CacheExternalRepoLists(ws, cacheDir, address, branch)
		return repositoryFetchedMsg{Posts: totalPosts, Months: fetchedMonths}
	}
}

// fetchOlderMonth fetches posts from the previous month.
func (v *repositoryView) fetchOlderMonth(state *tuicore.State) tea.Cmd {
	if v.isWorkspace || v.isFetching || len(v.fetchedMonths) == 0 {
		return nil
	}
	oldest := v.fetchedMonths[len(v.fetchedMonths)-1]
	m := social.PreviousMonthRange(v.ws, oldest)
	v.isFetching = true
	v.fetchingLabel = "Fetching " + social.FormatMonthDisplay(social.YearMonthFromRange(m)) + "..."
	cacheDir := state.CacheDir
	workdir := state.Workdir
	id := v.id
	branch := v.branch
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := client.FetchRepositoryRange(ws, cacheDir, social.RepositoryAddress(ws, id), branch, m.Start, m.End)
		if !result.Success {
			return repositoryFetchedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return repositoryFetchedMsg{Posts: result.Data.Items, Months: []string{social.YearMonthFromRange(m)}}
	}
}

// fetchNewerMonth fetches posts from the next month.
func (v *repositoryView) fetchNewerMonth(state *tuicore.State) tea.Cmd {
	if v.isWorkspace || v.isFetching || len(v.fetchedMonths) == 0 {
		return nil
	}
	newest := v.fetchedMonths[0]
	currentMonth := social.CurrentYearMonth(v.ws)
	if newest >= currentMonth {
		return nil // Already at current month
	}
	m := social.NextMonthRange(v.ws, newest)
	ym := social.YearMonthFromRange(m)
	if ym > currentMonth {
		return nil // Don't fetch future months
	}
	// Check if already fetched
	for _, fetched := range v.fetchedMonths {
		if fetched == ym {
			return nil
		}
	}
	v.isFetching = true
	v.fetchingLabel = "Fetching " + social.FormatMonthDisplay(ym) + "..."
	cacheDir := state.CacheDir
	workdir := state.Workdir
	id := v.id
	branch := v.branch
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := client.FetchRepositoryRange(ws, cacheDir, social.RepositoryAddress(ws, id), branch, m.Start, m.End)
		if !result.Success {
			return repositoryFetchedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return repositoryFetchedMsg{Posts: result.Data.Items, Months: []string{ym}}
	}
}

// Update handles messages and returns commands.
func (v *repositoryView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg:
		if v.isFetching {
			return nil
		}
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
			return v.handleKey(key, state)
		}
	default:
		switch msg := msg.(type) {
		case repositoryLoadedMsg:
			v.handleLoaded(msg, state)
		case repositoryCountLoadedMsg:
			v.pag.SetTotal(msg.Total)
		case repositoryFetchedMsg:
			return v.handleFetched(msg, state)
		}
	}
	return nil
}

// handleFetched processes fetch completion and reloads posts.
func (v *repositoryView) handleFetched(msg repositoryFetchedMsg, state *tuicore.State) tea.Cmd {
	v.isFetching = false
	v.fetchingLabel = ""
	if msg.Err != nil {
		state.SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return nil
	}
	// Merge new months into fetchedMonths (keep sorted desc)
	v.fetchedMonths = mergeMonths(v.fetchedMonths, msg.Months)
	return v.loadPosts()
}

// mergeMonths merges and sorts month strings in descending order.
func mergeMonths(existing, new []string) []string {
	seen := make(map[string]bool)
	for _, m := range existing {
		seen[m] = true
	}
	for _, m := range new {
		if !seen[m] {
			existing = append(existing, m)
			seen[m] = true
		}
	}
	// Sort descending
	for i := 0; i < len(existing)-1; i++ {
		for j := i + 1; j < len(existing); j++ {
			if existing[j] > existing[i] {
				existing[i], existing[j] = existing[j], existing[i]
			}
		}
	}
	return existing
}

// navigateToSelected navigates to the selected item's detail view.
func (v *repositoryView) navigateToSelected() tea.Cmd {
	item, ok := v.cardlist.SelectedItem()
	if !ok {
		return nil
	}
	items := v.cardlist.Items()
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location:    tuicore.GetNavTarget(item),
			Action:      tuicore.NavPush,
			SourcePath:  "/social/repository",
			SourceIndex: v.cardlist.Selected(),
			SourceTotal: v.pag.Total(len(items)),
		}
	}
}

// Refresh reloads posts in place, preserving the focused row by ID.
func (v *repositoryView) Refresh(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	if id, ok := v.cardlist.SelectedID(); ok {
		v.restoreID = id
	}
	v.pag.ResetForRefresh(len(v.cardlist.Items()))
	return v.loadPosts()
}

// handleKey processes view-specific keyboard input.
func (v *repositoryView) handleKey(msg tea.KeyPressMsg, state *tuicore.State) tea.Cmd {
	switch msg.String() {
	case "r":
		if id, ok := v.cardlist.SelectedID(); ok {
			v.restoreID = id
		}
		v.pag.ResetForRefresh(len(v.cardlist.Items()))
		return v.loadPosts()
	case "[":
		if !v.isWorkspace {
			return v.fetchOlderMonth(state)
		}
	case "]":
		if !v.isWorkspace {
			return v.fetchNewerMonth(state)
		}
	}
	return nil
}

// handleLoaded processes the loaded repository posts.
func (v *repositoryView) handleLoaded(msg repositoryLoadedMsg, state *tuicore.State) {
	if msg.Err != nil {
		v.pag.Loading = false
		state.SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return
	}
	cursor := ""
	if len(msg.Posts) > 0 {
		cursor = cache.PageCursor(msg.Posts[len(msg.Posts)-1].Timestamp, protocol.RefHash(msg.Posts[len(msg.Posts)-1].ID))
	}
	v.pag.Done(msg.HasMore, cursor)
	v.pag.SetTotal(msg.Total)
	v.ws = msg.Workspace
	if !msg.Append && !v.isWorkspace {
		v.lastFetch, v.fetchedMonths, v.allLists, v.followerSet, v.inList = msg.LastFetch, msg.Months, msg.Lists, msg.Followers, msg.InList
	}
	items := postsToItems(msg.Posts, v.ws.Email, v.showEmail)
	if msg.Append {
		v.cardlist.AppendItems(items)
	} else {
		v.cardlist.SetItems(items)
		if v.restoreID != "" {
			v.cardlist.SelectByID(v.restoreID)
			v.restoreID = ""
		}
	}
}

// Render renders the repository view to a string.
func (v *repositoryView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var content string
	if v.isFetching {
		content = tuicore.Dim.Render(v.fetchingLabel)
	} else if len(v.cardlist.Items()) == 0 {
		if len(v.fetchedMonths) > 0 && !v.inList {
			content = tuicore.Dim.Render("No posts in " + social.FormatMonthRangeDisplay(v.fetchedMonths))
		} else {
			content = tuicore.Dim.Render("No posts")
		}
	} else {
		content = v.cardlist.View()
	}

	ctx := tuicore.Repository
	if v.isWorkspace {
		ctx = tuicore.MyRepository
	}
	var footer string
	if v.isFetching {
		footer = tuicore.RenderMessageFooter(v.fetchingLabel, tuicore.MessageTypeNone)
	} else {
		status := getFollowStatus(v.url, v.allLists, v.followerSet)
		isFollowed := v.isWorkspace || status == followStatusFollowed || status == followStatusMutual
		include := map[string]bool{"%": !v.isWorkspace}
		if isFollowed {
			exclude := map[string]bool{"[": true, "]": true}
			footer = tuicore.RenderFooterInclude(state.Registry, ctx, exclude, include)
		} else {
			footer = tuicore.RenderFooterInclude(state.Registry, ctx, nil, include)
		}
	}
	return wrapper.Render(content, footer)
}

// IsInputActive returns false since repository view has no text input.
func (v *repositoryView) IsInputActive() bool {
	return false
}

// URL returns the repository URL.
func (v *repositoryView) URL() string {
	return v.url
}

// HeaderInfo returns position and total for the header.
func (v *repositoryView) HeaderInfo() (position int, total string) {
	items := v.cardlist.Items()
	if len(items) == 0 {
		return 0, ""
	}
	return v.cardlist.Selected() + 1, v.pag.TotalDisplay(len(items))
}

// Title returns the fully formatted header for the repository view.
// Format: repo name · n/m · x ago · date range · [lists] · url#branch:name, or url · all branches
func (v *repositoryView) Title() string {
	if v.isWorkspace {
		pos, total := v.HeaderInfo()
		title := "⊡  " + v.name
		if total != "" {
			title += " · " + fmt.Sprintf("%d/%s", pos, total)
		}
		return tuicore.MeTitle.Render(title) + " · " + tuicore.Dim.Render(v.branchLabel())
	}
	if v.name == "" {
		return "Repository"
	}
	status := getFollowStatus(v.url, v.allLists, v.followerSet)
	listNames := getListNamesForRepo(v.id, v.allLists, "")
	pos, total := v.HeaderInfo()
	var styledParts []string
	counter := ""
	if total != "" {
		counter = fmt.Sprintf("%d/%s", pos, total)
	}
	switch status {
	case followStatusMutual:
		styledParts = append(styledParts, tuicore.MutualTitle.Render("⊡  "+v.name))
		if counter != "" {
			styledParts = append(styledParts, tuicore.MutualTitle.Render(counter))
		}
	case followStatusFollowed:
		styledParts = append(styledParts, tuicore.Title.Render("⊡  ✓ "+v.name))
		if counter != "" {
			styledParts = append(styledParts, tuicore.Title.Render(counter))
		}
	default:
		styledParts = append(styledParts, "⊡  ☐ "+v.name)
		if counter != "" {
			styledParts = append(styledParts, counter)
		}
	}
	var dimParts []string
	if !v.lastFetch.IsZero() {
		dimParts = append(dimParts, tuicore.FormatTime(v.lastFetch))
	}
	if !v.isWorkspace && len(v.fetchedMonths) > 0 && !v.inList {
		dimParts = append(dimParts, social.FormatMonthRangeDisplay(v.fetchedMonths))
	}
	indicator := formatListIndicator(listNames, 2)
	if indicator == "" && status != followStatusMutual && status != followStatusFollowed {
		if v.followerSet[protocol.NormalizeURL(v.url)] {
			indicator = "[follows you]"
		} else {
			indicator = "[not followed]"
		}
	}
	if indicator != "" {
		dimParts = append(dimParts, indicator)
	}
	if v.url != "" {
		dimParts = append(dimParts, v.branchLabel())
	}
	result := strings.Join(styledParts, " · ")
	if len(dimParts) > 0 {
		result += " · " + tuicore.Dim.Render(strings.Join(dimParts, " · "))
	}
	return result
}

// branchLabel returns the branch part of the title: the branch ref, linked for a remote, or "all branches".
func (v *repositoryView) branchLabel() string {
	switch {
	case v.isWorkspace && v.branch == allBranches:
		return "all branches"
	case v.isWorkspace:
		return protocol.CreateRef(protocol.RefTypeBranch, v.branch, "", "")
	case v.branch == allBranches:
		return tuicore.Hyperlink(v.url, v.url) + " · all branches"
	}
	repoRef := v.url + protocol.CreateRef(protocol.RefTypeBranch, v.branch, "", "")
	return tuicore.Hyperlink(protocol.BranchURL(v.url, v.branch), repoRef)
}

// GetDisplayItemAt returns the full DisplayItem at the given index.
func (v *repositoryView) GetDisplayItemAt(index int) (tuicore.DisplayItem, bool) {
	items := v.cardlist.Items()
	if index >= 0 && index < len(items) {
		return items[index], true
	}
	return nil, false
}

// GetItemAt returns the post ID at the given index.
func (v *repositoryView) GetItemAt(index int) (string, bool) {
	items := v.cardlist.Items()
	if index >= 0 && index < len(items) {
		return items[index].ItemID(), true
	}
	return "", false
}

// GetItemCount returns the total number of items.
func (v *repositoryView) GetItemCount() int {
	return len(v.cardlist.Items())
}

// DisplayItems returns all repository items.
func (v *repositoryView) DisplayItems() []tuicore.DisplayItem {
	return v.cardlist.Items()
}

// SetDisplayItems replaces all repository items.
func (v *repositoryView) SetDisplayItems(items []tuicore.DisplayItem) {
	v.cardlist.SetItems(items)
	if v.restoreID != "" {
		v.cardlist.SelectByID(v.restoreID)
		v.restoreID = ""
	}
}

// SelectedDisplayItem returns the currently selected item.
func (v *repositoryView) SelectedDisplayItem() (tuicore.DisplayItem, bool) {
	return v.cardlist.SelectedItem()
}

// UpdateItem updates an item in the list by ID.
func (v *repositoryView) UpdateItem(item tuicore.DisplayItem) {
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
func (v *repositoryView) RemoveItem(itemID string) {
	items := v.cardlist.Items()
	for i, item := range items {
		if item.ItemID() == itemID {
			v.cardlist.SetItems(append(items[:i], items[i+1:]...))
			return
		}
	}
}

// FollowRepository opens the list picker to add this repository to a list.
func (v *repositoryView) FollowRepository() tea.Cmd {
	if v.isWorkspace || v.url == "" {
		return nil
	}
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocListsWithRepo(v.id),
			Action:   tuicore.NavPush,
		}
	}
}

// OpenRepoLists opens the repository's defined lists.
func (v *repositoryView) OpenRepoLists() tea.Cmd {
	if v.isWorkspace || v.url == "" {
		return nil
	}
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocRepoLists(v.id),
			Action:   tuicore.NavPush,
		}
	}
}

// SearchInRepository opens search with the repository scope prefilled.
func (v *repositoryView) SearchInRepository() tea.Cmd {
	if !v.isWorkspace && v.url == "" {
		return nil
	}
	scope := v.url
	if v.isWorkspace {
		scope = "my"
	}
	query := "repository:" + scope
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocSearchQuery(query),
			Action:   tuicore.NavPush,
		}
	}
}

// SetSourceCursor selects the row that the detail of the repository shows after left or right.
func (v *repositoryView) SetSourceCursor(index int) {
	v.cardlist.SetSelected(index)
}
