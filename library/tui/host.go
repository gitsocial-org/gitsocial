// host.go - View host that manages routing, state, and cross-view coordination
package tui

import (
	"fmt"
	colorlib "image/color"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// View capability interfaces - used for type assertions on views

type (
	headerInfoProvider interface {
		HeaderInfo() (position int, total string)
	}

	searchHeaderProvider interface {
		headerInfoProvider
		TotalSearched() int
	}

	titleProvider interface {
		Title() string
	}

	listProvider interface {
		GetSelectedList() *tuicore.SelectedList
	}

	externalListChecker interface {
		IsExternalList() bool
	}

	postEditor interface {
		EditPost() tea.Cmd
		RetractPost() tea.Cmd
	}

	historyViewer interface {
		ShowHistory() tea.Cmd
	}

	rawViewer interface {
		ShowRawView() tea.Cmd
	}

	listHandler interface {
		CreateList() tea.Cmd
		DeleteList() tea.Cmd
	}

	listViewToggler interface {
		ToggleListView() tea.Cmd
	}

	loadMoreHandler interface {
		LoadMorePosts() tea.Cmd
	}

	notificationHandler interface {
		MarkNotificationRead() tea.Cmd
		MarkAllNotificationsRead() tea.Cmd
		MarkNotificationUnread() tea.Cmd
		MarkAllNotificationsUnread() tea.Cmd
		ToggleNotificationFilter() tea.Cmd
	}

	cacheHandler interface {
		RefreshCache() tea.Cmd
		ClearCacheDB() tea.Cmd
		ClearCacheRepos() tea.Cmd
		ClearCacheForks() tea.Cmd
		ClearCacheAll() tea.Cmd
	}

	repoFollower interface {
		FollowRepository() tea.Cmd
	}

	repoListsOpener interface {
		OpenRepoLists() tea.Cmd
	}

	repoSearcher interface {
		SearchInRepository() tea.Cmd
	}

	listSearcher interface {
		SearchInList() tea.Cmd
	}

	// displayItemsProvider provides universal item access.
	displayItemsProvider interface {
		DisplayItems() []tuicore.DisplayItem
		SetDisplayItems([]tuicore.DisplayItem)
		SelectedDisplayItem() (tuicore.DisplayItem, bool)
	}

	// displayItemUpdater provides universal item update support.
	displayItemUpdater interface {
		UpdateItem(item tuicore.DisplayItem)
		RemoveItem(itemID string)
	}

	cacheReloader interface {
		ReloadCacheIfActive() tea.Cmd
	}
)

// ClearMessageMsg signals that a timed message should be cleared
type ClearMessageMsg struct {
	ID int
}

// Host manages views and shared state.
// It dispatches messages to the active view and coordinates cross-view updates.
type Host struct {
	state          *tuicore.State
	views          map[string]tuicore.View
	shown          map[tuicore.View]string // the key of the location that each view object shows
	sortedPatterns []string                // pre-sorted view patterns (longest first) for prefix matching
	// Frame cache — avoids renderFrame() when inner content unchanged
	frameCache struct {
		content  string
		title    string
		focused  bool
		border   string
		width    int
		height   int
		rendered string
	}
}

// NewHost creates a new view host with shared state.
func NewHost(state *tuicore.State) *Host {
	return &Host{
		state: state,
		views: make(map[string]tuicore.View),
		shown: make(map[tuicore.View]string),
	}
}

// AddView registers a view for a URL pattern.
func (h *Host) AddView(pattern string, view tuicore.View) {
	h.views[pattern] = view
	if bp, ok := view.(tuicore.BindingProvider); ok {
		h.state.Registry.RegisterView(bp)
	}
	// Rebuild sorted patterns for prefix matching (longest first)
	h.sortedPatterns = make([]string, 0, len(h.views))
	for p := range h.views {
		h.sortedPatterns = append(h.sortedPatterns, p)
	}
	sort.Slice(h.sortedPatterns, func(i, j int) bool {
		return len(h.sortedPatterns[i]) > len(h.sortedPatterns[j])
	})
}

// State returns the shared state.
func (h *Host) State() *tuicore.State {
	return h.state
}

// SetSize sets the host dimensions and propagates to views.
func (h *Host) SetSize(width, height int) {
	h.state.Width = width
	h.state.Height = height

	innerW := h.state.InnerWidth()
	innerH := h.state.InnerHeight()
	for _, view := range h.views {
		if sizable, ok := view.(tuicore.Sizable); ok {
			sizable.SetSize(innerW, innerH)
		}
	}
}

// SetFocused sets the focus state of the host.
func (h *Host) SetFocused(focused bool) {
	h.state.Focused = focused
}

// Update gives a result to the view of its command while that view shows the location of the command, and each other message to the active view.
func (h *Host) Update(msg tea.Msg) tea.Cmd {
	if r, ok := msg.(locatedMsg); ok {
		if h.shown[r.view] != r.key {
			return nil
		}
		at := locatedMsg{view: r.view, key: r.key, background: r.view != h.resolveView()}
		return locateCmd(at, r.view.Update(r.msg, h.state))
	}
	view := h.resolveView()
	if view != nil {
		return h.locate(view, view.Update(msg, h.state))
	}
	// No view found — handle ESC to navigate back instead of getting stuck
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if keyMsg.String() == "esc" {
			return h.GoBack()
		}
	}
	return nil
}

// View renders the active view with frame.
func (h *Host) View() string {
	h.state.BorderVariant = ""
	view := h.resolveView()
	var content, title string
	if view != nil {
		content = view.Render(h.state)
		title = h.currentTitleFor(view)
	} else {
		content = "No view available"
	}
	fc := &h.frameCache
	if content == fc.content && title == fc.title && h.state.Focused == fc.focused &&
		h.state.BorderVariant == fc.border && h.state.Width == fc.width && h.state.Height == fc.height {
		return fc.rendered
	}
	fc.content = content
	fc.title = title
	fc.focused = h.state.Focused
	fc.border = h.state.BorderVariant
	fc.width = h.state.Width
	fc.height = h.state.Height
	fc.rendered = h.renderFrame(title, content)
	return fc.rendered
}

// ActivateView shows the location of the router: a Refresh when its view shows that location already, else an Activate.
func (h *Host) ActivateView() tea.Cmd {
	view := h.resolveView()
	if refresher, ok := view.(tuicore.ViewRefresher); ok && h.shown[view] == h.state.Router.Location().Key() {
		return h.locate(view, refresher.Refresh(h.state))
	}
	return h.StartView()
}

// StartView activates the view of the router at its location from zero.
func (h *Host) StartView() tea.Cmd {
	view := h.resolveView()
	if view == nil {
		return nil
	}
	h.shown[view] = h.state.Router.Location().Key()
	if activator, ok := view.(tuicore.ViewActivator); ok {
		return h.locate(view, activator.Activate(h.state))
	}
	return nil
}

// RefreshView reloads the data of the current view and keeps its state; a view with no Refresh stays as it is.
func (h *Host) RefreshView() tea.Cmd {
	view := h.resolveView()
	if refresher, ok := view.(tuicore.ViewRefresher); ok {
		return h.locate(view, refresher.Refresh(h.state))
	}
	return nil
}

// locatedMsg is a result of a command of a view, with the key of the location that the view showed when the command started.
type locatedMsg struct {
	view       tuicore.View
	key        string
	background bool // the command came from the handling of a result while another view was active, so the app drops its navigation
	msg        tea.Msg
}

// The commands of this module carry the results of a view; a command of another module, such as a blink or a tick, carries none, and a Batch or Sequence of Bubbletea holds commands of a view.
const (
	modulePath = "github.com/gitsocial-org/gitsocial"
	teaPath    = "charm.land/bubbletea/v2"
)

// locate wraps a command of a view so that each result names the view and the location that it shows; a batch and a sequence keep their form.
func (h *Host) locate(view tuicore.View, cmd tea.Cmd) tea.Cmd {
	return locateCmd(locatedMsg{view: view, key: h.shown[view]}, cmd)
}

// locateCmd wraps a command of this module, or a batch or sequence of Bubbletea, so that its results carry the view, the key and the mark of at; it leaves each other command as it is.
func locateCmd(at locatedMsg, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
	if !strings.HasPrefix(name, modulePath+"/") && !strings.HasPrefix(name, teaPath+".compactCmds") {
		return cmd
	}
	return func() tea.Msg {
		msg := cmd()
		if msg == nil {
			return nil
		}
		rv := reflect.ValueOf(msg)
		if rv.Kind() == reflect.Slice && rv.Type().PkgPath() == teaPath {
			cmds := make([]tea.Cmd, rv.Len())
			for i := range cmds {
				cmds[i] = locateCmd(at, rv.Index(i).Interface().(tea.Cmd))
			}
			if _, ok := msg.(tea.BatchMsg); ok {
				return tea.BatchMsg(cmds)
			}
			return tea.Sequence(cmds...)()
		}
		if rv.Type().PkgPath() == teaPath {
			return msg
		}
		at.msg = msg
		return at
	}
}

// CurrentContext returns the context for the current view.
func (h *Host) CurrentContext() tuicore.Context {
	loc := h.state.Router.Location()
	// Special case: /social/repository with no URL param is MyRepository
	if loc.Is("/social/repository") && loc.Param("url") == "" {
		return tuicore.MyRepository
	}
	return tuicore.GetContextForPath(loc.Path)
}

// currentTitleFor builds the title for the given view.
func (h *Host) currentTitleFor(view tuicore.View) string {
	loc := h.state.Router.Location()
	meta, hasMeta := tuicore.GetViewMeta(loc.Path)
	// Special case: /config with extension param
	if loc.Is("/config") {
		ext := loc.Param("extension")
		icon := "※"
		extName := "Core"
		switch ext {
		case "social":
			icon = "⌘"
			extName = "Social"
		case "pm":
			icon = protocol.TypeGlyph("issue", "")
			extName = "PM"
		case "release":
			icon = protocol.TypeGlyph("release", "")
			extName = "Release"
		case "review":
			icon = protocol.TypeGlyph("pull-request", "")
			extName = "Review"
		case "memo":
			icon = protocol.TypeGlyph("memo", "")
			extName = "Memo"
		}
		return tuicore.SafeIcon(icon) + "  " + extName + " Configuration"
	}
	// Try view's Title() method first for dynamic titles
	if view != nil {
		if tp, ok := view.(titleProvider); ok {
			if title := tp.Title(); title != "" {
				return title
			}
		}
	}
	// Special case: /social/list/repos appends "repositories"
	if loc.Is("/social/list/repos") {
		title := "List"
		if view != nil {
			if tp, ok := view.(titleProvider); ok {
				if t := tp.Title(); t != "" {
					title = t
				}
			}
		}
		return title + " · repositories"
	}
	// Build title from registry metadata
	if !hasMeta {
		return ""
	}
	var parts []string
	baseTitle := meta.Title
	if icon := tuicore.SafeIcon(meta.Icon); icon != "" {
		baseTitle = icon + "  " + meta.Title
	}
	parts = append(parts, baseTitle)
	// Add position info if view provides it
	if view != nil {
		if provider, ok := view.(headerInfoProvider); ok {
			pos, total := provider.HeaderInfo()
			if total != "" {
				if searchProvider, ok := view.(searchHeaderProvider); ok {
					if totalSearched := searchProvider.TotalSearched(); totalSearched > 0 {
						parts = append(parts, fmt.Sprintf("%d/%s of %d", pos, total, totalSearched))
					} else {
						parts = append(parts, fmt.Sprintf("%d/%s", pos, total))
					}
				} else {
					parts = append(parts, fmt.Sprintf("%d/%s", pos, total))
				}
			}
		}
	}
	// Add fetch info for views that show it
	var dimParts []string
	if meta.ShowFetch {
		if !h.state.LastFetchTime.IsZero() {
			dimParts = append(dimParts, tuicore.FormatTime(h.state.LastFetchTime))
		}
		if h.state.NewItemCount > 0 {
			dimParts = append(dimParts, fmt.Sprintf("+%d new", h.state.NewItemCount))
		}
	}
	result := strings.Join(parts, " · ")
	if len(dimParts) > 0 {
		result += " · " + tuicore.Dim.Render(strings.Join(dimParts, " · "))
	}
	return result
}

// IsInputActive returns true if the current view has active input.
func (h *Host) IsInputActive() bool {
	view := h.resolveView()
	if view != nil {
		if handler, ok := view.(tuicore.InputHandler); ok {
			return handler.IsInputActive()
		}
	}
	return false
}

// CurrentView returns the view registered for the router's current path,
// or nil when no match. Public accessor for tests.
func (h *Host) CurrentView() tuicore.View {
	return h.resolveView()
}

// ViewAt returns the view registered for a pattern, or nil.
func (h *Host) ViewAt(pattern string) tuicore.View {
	return h.views[pattern]
}

// resolveView finds the view matching the current route.
func (h *Host) resolveView() tuicore.View {
	loc := h.state.Router.Location()
	path := loc.Path

	if view, ok := h.views[path]; ok {
		return view
	}

	for _, pattern := range h.sortedPatterns {
		if strings.HasPrefix(path, pattern) {
			return h.views[pattern]
		}
	}

	return nil
}

// Pre-computed border and title styles — avoids lipgloss.NewStyle() per frame.
var (
	frameBorderStyles = map[colorlib.Color]lipgloss.Style{
		tuicore.BorderFocused:   lipgloss.NewStyle().Foreground(tuicore.BorderFocused),
		tuicore.BorderUnfocused: lipgloss.NewStyle().Foreground(tuicore.BorderUnfocused),
		tuicore.BorderError:     lipgloss.NewStyle().Foreground(tuicore.BorderError),
		tuicore.BorderWarning:   lipgloss.NewStyle().Foreground(tuicore.BorderWarning),
	}
	frameTitleStyles = map[colorlib.Color]lipgloss.Style{
		tuicore.BorderFocused:   lipgloss.NewStyle().Foreground(tuicore.BorderFocused).Bold(true),
		tuicore.BorderUnfocused: lipgloss.NewStyle().Foreground(tuicore.BorderUnfocused),
		tuicore.BorderError:     lipgloss.NewStyle().Foreground(tuicore.BorderError),
		tuicore.BorderWarning:   lipgloss.NewStyle().Foreground(tuicore.BorderWarning),
	}
)

// renderFrame renders content within a bordered frame.
func (h *Host) renderFrame(title, content string) string {
	borderColor := tuicore.BorderUnfocused
	if h.state.Focused {
		borderColor = tuicore.BorderFocused
	}
	switch h.state.BorderVariant {
	case "error":
		borderColor = tuicore.BorderError
	case "warning":
		borderColor = tuicore.BorderWarning
	}

	borderStyle := frameBorderStyles[borderColor]
	titleStyle := frameTitleStyles[borderColor]
	if h.state.Focused && borderColor != tuicore.BorderFocused {
		titleStyle = titleStyle.Bold(true)
	}

	innerWidth := h.state.FrameInnerWidth()
	innerHeight := h.state.Height - 2

	// Pre-render border segments once — avoids ~80 redundant style.Render() calls
	// per frame. lipgloss v2 uses grapheme cluster segmentation (UAX#29) per
	// Render() call, so reducing call count matters.
	borderV := borderStyle.Render("│")
	emptyRow := borderV + strings.Repeat(" ", innerWidth) + borderV

	var lines []string
	var topLine string
	if title != "" {
		// The title sits in the top border, so it cannot be wider than the frame.
		if titleMax := innerWidth - 3; tuicore.AnsiWidth(title) > titleMax {
			title = tuicore.TruncateToWidth(title, titleMax)
		}
		titleRendered := titleStyle.Render(title)
		titleLen := tuicore.AnsiWidth(title)
		rightPadLen := innerWidth - titleLen - 3
		if rightPadLen < 0 {
			rightPadLen = 0
		}
		topLine = borderStyle.Render("╭─ ") + titleRendered + borderStyle.Render(" "+strings.Repeat("─", rightPadLen)+"╮")
	} else {
		topLine = borderStyle.Render("╭" + strings.Repeat("─", innerWidth) + "╮")
	}
	lines = append(lines, topLine)

	for i := 0; i < tuicore.ContentPaddingTop; i++ {
		lines = append(lines, emptyRow)
	}

	contentLines := strings.Split(content, "\n")
	leftPad := strings.Repeat(" ", tuicore.ContentPaddingLeft)
	contentHeight := innerHeight - tuicore.ContentPaddingTop
	paddedWidth := innerWidth - tuicore.ContentPaddingLeft - tuicore.ContentPaddingRight
	for i := 0; i < contentHeight && i < len(contentLines); i++ {
		line := contentLines[i]
		lineWidth := tuicore.AnsiWidth(line)
		// Footer bar lines are rendered at the full inner width by
		// ViewWrapper — detect them and skip the content padding so the
		// bar extends border to border with no margins.
		if lineWidth >= innerWidth {
			lines = append(lines, borderV+tuicore.TruncateToWidth(line, innerWidth)+borderV)
			continue
		}
		// No content line passes the border, whatever width the view drew it at.
		if lineWidth > paddedWidth {
			line = tuicore.TruncateToWidth(line, paddedWidth)
			lineWidth = tuicore.AnsiWidth(line)
		}
		rightPad := innerWidth - lineWidth - tuicore.ContentPaddingLeft - tuicore.ContentPaddingRight
		if rightPad < 0 {
			rightPad = 0
		}
		lines = append(lines, borderV+leftPad+line+strings.Repeat(" ", rightPad+tuicore.ContentPaddingRight)+borderV)
	}

	for i := len(contentLines); i < contentHeight; i++ {
		lines = append(lines, emptyRow)
	}

	bottomLine := borderStyle.Render("╰" + strings.Repeat("─", innerWidth) + "╯")
	lines = append(lines, bottomLine)

	return strings.Join(lines, "\n")
}

// View delegation methods

// GetSelectedDisplayItem returns the selected item from the current view (extension-agnostic).
func (h *Host) GetSelectedDisplayItem() (tuicore.DisplayItem, bool) {
	if view := h.resolveView(); view != nil {
		if provider, ok := view.(displayItemsProvider); ok {
			return provider.SelectedDisplayItem()
		}
	}
	return nil, false
}

// GetSelectedList returns the selected list from the current view.
func (h *Host) GetSelectedList() *tuicore.SelectedList {
	if view := h.resolveView(); view != nil {
		if provider, ok := view.(listProvider); ok {
			return provider.GetSelectedList()
		}
	}
	return nil
}

// IsExternalList returns true if viewing an external list.
func (h *Host) IsExternalList() bool {
	if view := h.resolveView(); view != nil {
		if checker, ok := view.(externalListChecker); ok {
			return checker.IsExternalList()
		}
	}
	return false
}

// GoBack navigates to the previous view in history.
func (h *Host) GoBack() tea.Cmd {
	if !h.state.Router.Back() {
		h.state.Router.Replace(tuicore.LocTimeline)
	}
	return h.ActivateView()
}

// OpenRepository navigates to a repository view.
func (h *Host) OpenRepository(url protocol.RepoID, branch string) tea.Cmd {
	h.state.Router.Push(tuicore.LocRepository(url, branch))
	return h.ActivateView()
}

// OpenMyRepo navigates to the workspace repository view.
func (h *Host) OpenMyRepo() tea.Cmd {
	h.state.Router.Push(tuicore.LocMyRepo)
	return h.ActivateView()
}

// OpenLists navigates to the lists view.
func (h *Host) OpenLists() tea.Cmd {
	h.state.Router.Push(tuicore.LocLists)
	return h.ActivateView()
}

// EditPost delegates post editing to the current view.
func (h *Host) EditPost() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if editor, ok := view.(postEditor); ok {
			return editor.EditPost()
		}
	}
	return nil
}

// RetractPost delegates post retraction to the current view.
func (h *Host) RetractPost() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if editor, ok := view.(postEditor); ok {
			return editor.RetractPost()
		}
	}
	return nil
}

// ShowHistory delegates history view to the current view.
func (h *Host) ShowHistory() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if viewer, ok := view.(historyViewer); ok {
			return viewer.ShowHistory()
		}
	}
	return nil
}

// ShowRawView delegates raw view toggle to the current view.
func (h *Host) ShowRawView() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if viewer, ok := view.(rawViewer); ok {
			return viewer.ShowRawView()
		}
	}
	return nil
}

// CreateList delegates list creation to the current view.
func (h *Host) CreateList() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(listHandler); ok {
			return handler.CreateList()
		}
	}
	return nil
}

// DeleteList delegates list deletion to the current view.
func (h *Host) DeleteList() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(listHandler); ok {
			return handler.DeleteList()
		}
	}
	return nil
}

// LoadMorePosts delegates loading more posts to the current view.
func (h *Host) LoadMorePosts() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(loadMoreHandler); ok {
			return handler.LoadMorePosts()
		}
	}
	return nil
}

// ToggleListView delegates list view toggle to the current view.
func (h *Host) ToggleListView() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if toggler, ok := view.(listViewToggler); ok {
			return toggler.ToggleListView()
		}
	}
	return nil
}

// MarkNotificationRead delegates marking notification read to the current view.
func (h *Host) MarkNotificationRead() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(notificationHandler); ok {
			return handler.MarkNotificationRead()
		}
	}
	return nil
}

// MarkAllNotificationsRead delegates marking all notifications read.
func (h *Host) MarkAllNotificationsRead() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(notificationHandler); ok {
			return handler.MarkAllNotificationsRead()
		}
	}
	return nil
}

// MarkNotificationUnread delegates marking notification unread to the current view.
func (h *Host) MarkNotificationUnread() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(notificationHandler); ok {
			return handler.MarkNotificationUnread()
		}
	}
	return nil
}

// MarkAllNotificationsUnread delegates marking all notifications unread.
func (h *Host) MarkAllNotificationsUnread() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(notificationHandler); ok {
			return handler.MarkAllNotificationsUnread()
		}
	}
	return nil
}

// ToggleNotificationFilter delegates notification filter toggle.
func (h *Host) ToggleNotificationFilter() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(notificationHandler); ok {
			return handler.ToggleNotificationFilter()
		}
	}
	return nil
}

// RefreshCache delegates cache refresh to the current view.
func (h *Host) RefreshCache() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(cacheHandler); ok {
			return handler.RefreshCache()
		}
	}
	return nil
}

// ClearCacheDB delegates clearing the cache database.
func (h *Host) ClearCacheDB() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(cacheHandler); ok {
			return handler.ClearCacheDB()
		}
	}
	return nil
}

// ClearCacheRepos delegates clearing the cached repositories.
func (h *Host) ClearCacheRepos() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(cacheHandler); ok {
			return handler.ClearCacheRepos()
		}
	}
	return nil
}

// ClearCacheForks delegates clearing the fork bare repos.
func (h *Host) ClearCacheForks() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(cacheHandler); ok {
			return handler.ClearCacheForks()
		}
	}
	return nil
}

// ClearCacheAll delegates clearing all cache data.
func (h *Host) ClearCacheAll() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(cacheHandler); ok {
			return handler.ClearCacheAll()
		}
	}
	return nil
}

// FollowRepository delegates repository following to the current view.
func (h *Host) FollowRepository() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(repoFollower); ok {
			return handler.FollowRepository()
		}
	}
	return nil
}

// OpenRepoLists delegates opening repository lists to the current view.
func (h *Host) OpenRepoLists() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(repoListsOpener); ok {
			return handler.OpenRepoLists()
		}
	}
	return nil
}

// SearchInRepository delegates repository search to the current view.
func (h *Host) SearchInRepository() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(repoSearcher); ok {
			return handler.SearchInRepository()
		}
	}
	return nil
}

// SearchInList delegates list search to the current view.
func (h *Host) SearchInList() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if handler, ok := view.(listSearcher); ok {
			return handler.SearchInList()
		}
	}
	return nil
}

// Cross-view data methods

// DisplayItems returns all items from the current view.
func (h *Host) DisplayItems() []tuicore.DisplayItem {
	if view := h.resolveView(); view != nil {
		if provider, ok := view.(displayItemsProvider); ok {
			return provider.DisplayItems()
		}
	}
	return nil
}

// SetDisplayItems updates items in the current view (extension-agnostic).
func (h *Host) SetDisplayItems(items []tuicore.DisplayItem) {
	if view := h.resolveView(); view != nil {
		if provider, ok := view.(displayItemsProvider); ok {
			provider.SetDisplayItems(items)
		}
	}
}

// SelectedDisplayItem returns the selected item from the current view (extension-agnostic).
func (h *Host) SelectedDisplayItem() (tuicore.DisplayItem, bool) {
	if view := h.resolveView(); view != nil {
		if provider, ok := view.(displayItemsProvider); ok {
			return provider.SelectedDisplayItem()
		}
	}
	return nil, false
}

// UpdateDisplayItem propagates an item update to all views (extension-agnostic).
func (h *Host) UpdateDisplayItem(item tuicore.DisplayItem) {
	for _, view := range h.views {
		if updater, ok := view.(displayItemUpdater); ok {
			updater.UpdateItem(item)
		}
	}
}

// RemoveDisplayItem propagates an item removal to all views.
func (h *Host) RemoveDisplayItem(itemID string) {
	for _, view := range h.views {
		if updater, ok := view.(displayItemUpdater); ok {
			updater.RemoveItem(itemID)
		}
	}
}

// ReloadCacheIfActive reloads cache if the cache view is active.
func (h *Host) ReloadCacheIfActive() tea.Cmd {
	if view := h.resolveView(); view != nil {
		if reloader, ok := view.(cacheReloader); ok {
			return reloader.ReloadCacheIfActive()
		}
	}
	return nil
}

// State setters

// SetFetchStatus updates the fetch status in state.
func (h *Host) SetFetchStatus(fetchTime time.Time, newItems int) {
	h.state.LastFetchTime = fetchTime
	h.state.NewItemCount = newItems
}

// SetFetchingInfo sets the fetch progress info.
func (h *Host) SetFetchingInfo(repos, lists int) {
	h.state.FetchRepos = repos
	h.state.FetchLists = lists
}

// SetSyncing sets the syncing state.
func (h *Host) SetSyncing(syncing bool) {
	h.state.Syncing = syncing
}

// SetFetching sets the fetching state.
func (h *Host) SetFetching(fetching bool) {
	h.state.Fetching = fetching
}

// SetPushing sets the pushing state.
func (h *Host) SetPushing(pushing bool) {
	h.state.Pushing = pushing
}

// SetPushingInfo sets the push remote info.
func (h *Host) SetPushingInfo(remote string) {
	h.state.PushRemote = remote
}

// SetImporting sets the importing state.
func (h *Host) SetImporting(importing bool) {
	h.state.Importing = importing
	if !importing {
		h.state.ImportRepoURL = ""
		h.state.ImportPhase = ""
		h.state.ImportDetail = ""
	}
}

// SetImportingInfo sets the import target URL displayed in the footer.
func (h *Host) SetImportingInfo(repoURL string) {
	h.state.ImportRepoURL = repoURL
}

// SetImportProgress updates the current import phase + detail strings.
func (h *Host) SetImportProgress(phase, detail string) {
	h.state.ImportPhase = phase
	h.state.ImportDetail = detail
}

// SetSaving sets the saving state.
func (h *Host) SetSaving(saving bool) {
	h.state.Saving = saving
}

// SetRetracting sets the retracting state.
func (h *Host) SetRetracting(retracting bool) {
	h.state.Retracting = retracting
}

// SetMessage sets a status message with type. Thin wrapper around
// State.SetMessage so both paths cancel pending auto-clear timers identically.
func (h *Host) SetMessage(msg string, msgType tuicore.MessageType) {
	h.state.SetMessage(msg, msgType)
}

// SetMessageWithTimeout sets a status message that auto-clears.
func (h *Host) SetMessageWithTimeout(msg string, msgType tuicore.MessageType, d time.Duration) tea.Cmd {
	h.state.SetMessage(msg, msgType)
	id := h.state.MessageID
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return ClearMessageMsg{ID: id}
	})
}

// GetSourceItem gets a post from the source list with offset.
func (h *Host) GetSourceItem(offset int) (postID string, newIndex int, ok bool) {
	ctx := h.state.DetailSource
	if ctx == nil {
		return "", 0, false
	}
	view, exists := h.views[ctx.Path]
	if !exists {
		return "", 0, false
	}
	provider, isProvider := view.(tuicore.SourceListProvider)
	if !isProvider {
		return "", 0, false
	}
	newIndex = ctx.Index + offset
	if newIndex < 0 || newIndex >= provider.GetItemCount() {
		return "", 0, false
	}
	postID, ok = provider.GetItemAt(newIndex)
	return postID, newIndex, ok
}

// GetSourceDisplayItem gets a full DisplayItem from the source list with offset.
// Used for type-aware navigation when the source contains mixed item types (e.g., search).
func (h *Host) GetSourceDisplayItem(offset int) (tuicore.DisplayItem, int, bool) {
	ctx := h.state.DetailSource
	if ctx == nil {
		return nil, 0, false
	}
	view, exists := h.views[ctx.Path]
	if !exists {
		return nil, 0, false
	}
	provider, isProvider := view.(tuicore.SourceListProvider)
	if !isProvider {
		return nil, 0, false
	}
	newIndex := ctx.Index + offset
	if newIndex < 0 || newIndex >= provider.GetItemCount() {
		return nil, 0, false
	}
	if dp, ok := view.(tuicore.DisplayItemProvider); ok {
		item, found := dp.GetDisplayItemAt(newIndex)
		if found {
			return item, newIndex, true
		}
	}
	return nil, 0, false
}

// UpdateSourceIndex updates the source context index.
func (h *Host) UpdateSourceIndex(index, total int) {
	if h.state.DetailSource == nil {
		return
	}
	h.state.DetailSource.Index = index
	h.state.DetailSource.Total = total
	// Forward the new cursor to the source view so a subsequent esc-back lands
	// on the currently-displayed item rather than the originally-opened one.
	if view, exists := h.views[h.state.DetailSource.Path]; exists {
		if updater, ok := view.(tuicore.SourceCursorUpdater); ok {
			updater.SetSourceCursor(index)
		}
	}
}

// Layout calculates panel dimensions
type Layout struct {
	Width  int
	Height int

	NavWidth     int
	ContentWidth int
}

const navPanelWidth = 32

// NewLayout creates a new layout with the given dimensions.
func NewLayout(width, height int) Layout {
	navWidth := navPanelWidth
	if width < 80 {
		navWidth = 0
	}

	return Layout{
		Width:        width,
		Height:       height,
		NavWidth:     navWidth,
		ContentWidth: width - navWidth,
	}
}

// ShowNav returns true if nav panel should be shown.
func (l Layout) ShowNav() bool {
	return l.NavWidth > 0
}
