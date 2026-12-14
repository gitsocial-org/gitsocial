// component_nav_panel.go - Left navigation sidebar panel with domain/extension menu
package tuicore

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/tui/tuinav"
)

// Special nav item IDs (not in registry)
const (
	NavIDSearch        = "_search"
	NavIDNotifications = "_notifications"
	NavIDAnalytics     = "_analytics"
	NavIDErrorLog      = "_errorlog"
)

// NavPanel is the left navigation sidebar
type NavPanel struct {
	width         int
	height        int
	focused       bool
	registry      *tuinav.NavRegistry
	router        *Router
	cursorID      string // Visual cursor position (may differ from router selection when browsing)
	workdir       string
	cacheSize     string
	unreadCount   int
	unpushedCount int
	errorLogCount int
	historySync   bool // the background sync of the history runs
	historyPct    int  // the percent of the background sync
	zonePrefix    string
	// Cached flat items
	cachedItems      []tuinav.NavItem
	cachedDomain     string
	cachedRegVersion int
	// View cache
	cachedView           string
	viewDirty            bool
	cachedFocused        bool
	cachedActiveID       string
	cachedViewRegVersion int
}

// NewNavPanel creates a new navigation panel.
func NewNavPanel(workdir string, registry *tuinav.NavRegistry, r *Router) *NavPanel {
	return &NavPanel{
		registry:   registry,
		router:     r,
		cursorID:   r.NavItemID(),
		workdir:    workdir,
		zonePrefix: zone.NewPrefix(),
	}
}

// Update handles messages and returns updated model.
func (p *NavPanel) Update(msg tea.Msg) (*NavPanel, tea.Cmd) {
	if !p.focused {
		return p, nil
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "down", "j":
			return p.moveCursor(1)
		case "up", "k":
			return p.moveCursor(-1)
		case "home":
			p.cursorID = NavIDSearch
			p.viewDirty = true
			return p, p.previewCmd()
		case "end":
			items := p.getFlatItems()
			if len(items) > 0 {
				p.cursorID = items[len(items)-1].ID
				p.viewDirty = true
			}
			return p, p.previewCmd()
		case "enter":
			return p.commitNavigation()
		case "esc", "tab":
			// Reset cursor to router selection and focus content
			p.cursorID = p.router.NavItemID()
			p.viewDirty = true
			return p, func() tea.Msg { return FocusMsg{Panel: 0} }
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			idx := int(msg.String()[0] - '1')
			domains := p.shownDomains()
			if idx < len(domains) {
				p.cursorID = domains[idx].ID
				for _, child := range p.registry.GetChildren(domains[idx].ID) {
					if child.Enabled {
						p.cursorID = child.ID
						break
					}
				}
				p.viewDirty = true
			}
			return p, p.previewCmd()
		}
	}
	return p, nil
}

// getFlatItems returns all navigable items in order (cached per domain+registry version).
func (p *NavPanel) getFlatItems() []tuinav.NavItem {
	domain := p.currentDomain()
	regVersion := p.registry.Version()
	if p.cachedItems != nil && p.cachedDomain == domain && p.cachedRegVersion == regVersion {
		return p.cachedItems
	}
	items := p.buildFlatItems()
	p.cachedItems = items
	p.cachedDomain = domain
	p.cachedRegVersion = regVersion
	return items
}

// buildFlatItems rebuilds the flat navigation item list.
func (p *NavPanel) buildFlatItems() []tuinav.NavItem {
	var items []tuinav.NavItem
	items = append(items, tuinav.NavItem{ID: NavIDSearch, Label: "Search", Icon: "⌕", Enabled: true})
	items = append(items, tuinav.NavItem{ID: NavIDNotifications, Label: "Notifications", Icon: "⚑", Enabled: true})
	items = append(items, tuinav.NavItem{ID: NavIDAnalytics, Label: "Analytics", Icon: "◧", Enabled: true})

	currentDomain := p.currentDomain()

	// Separate into extension items, DM, and bottom items (config, cache, settings)
	var extItems, bottomItems []tuinav.NavItem
	var dmItem *tuinav.NavItem
	for _, top := range p.registry.GetTopLevel() {
		if top.ID == "dm" {
			t := top
			dmItem = &t
		} else if top.Order >= 9 {
			bottomItems = append(bottomItems, top)
		} else {
			extItems = append(extItems, top)
		}
	}

	// Add extension items (skip disabled/unimplemented)
	for _, top := range extItems {
		if !top.Enabled && top.ID != "social" {
			continue
		}
		items = append(items, top)
		if top.ID == currentDomain || top.ID == "social" {
			items = append(items, p.flattenChildren(top.ID)...)
		}
	}

	// Add DM (anchored above bottom section, skip if disabled)
	if dmItem != nil && dmItem.Enabled {
		items = append(items, *dmItem)
		if dmItem.ID == currentDomain {
			items = append(items, p.flattenChildren(dmItem.ID)...)
		}
	}

	// Add bottom items last (skip disabled)
	for _, top := range bottomItems {
		if !top.Enabled {
			continue
		}
		items = append(items, top)
		if top.ID == currentDomain {
			items = append(items, p.flattenChildren(top.ID)...)
		}
	}

	// Error log at the very bottom
	items = append(items, tuinav.NavItem{ID: NavIDErrorLog, Label: "Error Log", Icon: "⚠", Enabled: true})

	return items
}

// shownDomains returns the domains that the panel shows, in the order shown, for the digit keys.
func (p *NavPanel) shownDomains() []tuinav.NavItem {
	var domains []tuinav.NavItem
	for _, item := range p.getFlatItems() {
		if p.domainOf(item.ID) == item.ID {
			domains = append(domains, item)
		}
	}
	return domains
}

// flattenChildren recursively flattens child nav items.
func (p *NavPanel) flattenChildren(parentID string) []tuinav.NavItem {
	children := p.registry.GetChildren(parentID)
	result := make([]tuinav.NavItem, 0, len(children))
	for _, child := range children {
		result = append(result, child)
		result = append(result, p.flattenChildren(child.ID)...)
	}
	return result
}

// currentDomain returns the domain of the current cursor.
func (p *NavPanel) currentDomain() string {
	return p.domainOf(p.cursorID)
}

// domainOf returns the domain portion of a nav item ID.
func (p *NavPanel) domainOf(id string) string {
	if id == NavIDSearch || id == NavIDNotifications || id == NavIDAnalytics || id == NavIDErrorLog {
		return ""
	}
	parts := strings.Split(id, ".")
	if len(parts) > 0 {
		return parts[0]
	}
	return id
}

// moveCursor moves the cursor by delta items.
func (p *NavPanel) moveCursor(delta int) (*NavPanel, tea.Cmd) {
	items := p.getFlatItems()
	currentIdx := -1
	for i, item := range items {
		if item.ID == p.cursorID {
			currentIdx = i
			break
		}
	}
	if currentIdx < 0 {
		if len(items) > 0 {
			p.cursorID = items[0].ID
		}
		return p, p.previewCmd()
	}

	// Find next enabled item
	for i := 1; i <= len(items); i++ {
		nextIdx := (currentIdx + i*delta + len(items)) % len(items)
		if items[nextIdx].Enabled {
			p.cursorID = items[nextIdx].ID
			p.viewDirty = true
			break
		}
	}
	return p, p.previewCmd()
}

// previewCmd returns a navigate command that updates the right panel without stealing focus.
func (p *NavPanel) previewCmd() tea.Cmd {
	if p.cursorID == p.router.NavItemID() {
		return nil
	}
	loc := p.cursorToLocation()
	return func() tea.Msg {
		return NavigateMsg{Location: loc, Action: NavReplace, KeepFocus: true}
	}
}

// commitNavigation commits the current cursor selection.
func (p *NavPanel) commitNavigation() (*NavPanel, tea.Cmd) {
	loc := p.cursorToLocation()
	return p, func() tea.Msg {
		return NavigateMsg{Location: loc, Action: NavPush}
	}
}

// cursorToLocation converts cursor ID to a location.
func (p *NavPanel) cursorToLocation() Location {
	switch p.cursorID {
	case NavIDSearch:
		return LocSearch
	case NavIDNotifications:
		return LocNotifications
	case NavIDAnalytics:
		return LocAnalytics
	case NavIDErrorLog:
		return LocErrorLog
	case "social.timeline":
		return LocTimeline
	case "social.myrepo":
		return LocMyRepo
	case "social.branches":
		return LocRepoBranches("")
	case "social.tags":
		return LocRepoTags("")
	case "social.lists":
		return LocLists
	case "social.explore":
		return locExplore
	case "social.followers":
		return locFollowers
	case "settings":
		return locSettings
	case "config", "config.core":
		return LocConfig("core")
	case "config.forks":
		return LocForks
	case "config.site":
		return locSite
	case "config.social":
		return LocConfig("social")
	case "config.pm":
		return locPMConfig
	case "config.release":
		return LocConfig("release")
	case "config.review":
		return LocConfig("review")
	case "config.memo":
		return LocConfig("memo")
	case "identity":
		return locIdentity
	case "cache":
		return locCache
	case "pm", "pm.board":
		return LocPMBoard
	case "pm.issues":
		return locPMIssues
	case "pm.milestones":
		return locPMMilestones
	case "pm.sprints":
		return locPMSprints
	case "release":
		return LocReleaseList
	case "review", "review.prs":
		return LocReviewPRs
	case "memo":
		return LocMemoProject
	case "memo.list":
		return locMemoList
	case "memo.project":
		return LocMemoProject
	case "memo.inherited":
		return locMemoInherited
	case "memo.personal":
		return locMemoPersonal
	case "memo.session":
		return locMemoSession
	default:
		if strings.HasPrefix(p.cursorID, "social.lists.") {
			listID := strings.TrimPrefix(p.cursorID, "social.lists.")
			return LocList(listID)
		}
		return LocTimeline
	}
}

// SetSize sets the panel dimensions.
func (p *NavPanel) SetSize(width, height int) {
	if p.width != width || p.height != height {
		p.width = width
		p.height = height
		p.viewDirty = true
	}
}

// SetFocused sets the focus state of the panel.
func (p *NavPanel) SetFocused(focused bool) {
	p.focused = focused
	p.cursorID = p.router.NavItemID()
	p.viewDirty = true
}

// SetCacheSize sets the displayed cache size.
func (p *NavPanel) SetCacheSize(size string) {
	p.cacheSize = size
	p.viewDirty = true
}

// SetUnreadCount sets the unread notification count.
func (p *NavPanel) SetUnreadCount(count int) {
	p.unreadCount = count
	p.viewDirty = true
}

// SetUnpushedCount sets the unpushed posts count.
func (p *NavPanel) SetUnpushedCount(count int) {
	p.unpushedCount = count
	p.viewDirty = true
}

// SetErrorLogCount sets the error log entry count.
func (p *NavPanel) SetErrorLogCount(count int) {
	p.errorLogCount = count
	p.viewDirty = true
}

// SetHistorySync sets whether the background sync of the history runs, and its percent.
func (p *NavPanel) SetHistorySync(running bool, percent int) {
	p.historySync = running
	p.historyPct = percent
	p.viewDirty = true
}

// Registry returns the navigation registry.
func (p *NavPanel) Registry() *tuinav.NavRegistry {
	return p.registry
}

// UpdateMouse handles mouse events on the nav panel.
func (p *NavPanel) UpdateMouse(msg tea.MouseMsg) (*NavPanel, tea.Cmd) {
	switch msg.(type) {
	case tea.MouseWheelMsg:
		m := msg.Mouse()
		if m.Button == tea.MouseWheelUp {
			return p.moveCursor(-1)
		}
		return p.moveCursor(1)
	case tea.MouseClickMsg:
		for _, item := range p.getFlatItems() {
			if zone.Get(p.zonePrefix + item.ID).InBounds(msg) {
				p.cursorID = item.ID
				return p.commitNavigation()
			}
		}
		return p, nil
	}
	return p, nil
}

// View renders the navigation panel.
func (p *NavPanel) View() string {
	// Determine effective active ID for cache key
	activeID := p.cursorID
	if !p.focused {
		activeID = p.router.NavItemID()
	}
	if !p.viewDirty && p.cachedView != "" && p.cachedFocused == p.focused && p.cachedActiveID == activeID && p.cachedViewRegVersion == p.registry.Version() {
		return p.cachedView
	}

	borderColor := BorderUnfocused
	if p.focused {
		borderColor = BorderFocused
	}

	borderStyle := lipgloss.NewStyle().Foreground(borderColor)
	titleStyle := lipgloss.NewStyle().Foreground(borderColor)
	if p.focused {
		titleStyle = titleStyle.Bold(true)
	}

	selectedStyle := lipgloss.NewStyle().
		Foreground(TextPrimary).
		Background(BgSelected).
		Bold(true)
	normalStyle := lipgloss.NewStyle().
		Foreground(TextNormal)

	innerWidth := p.width - 2
	padToWidth := func(s string) string {
		w := AnsiWidth(s)
		if w < innerWidth {
			return s + selectedStyle.Render(strings.Repeat(" ", innerWidth-w))
		}
		return s
	}

	currentDomain := p.domainOf(activeID)

	// Separate top-level items into extensions, DM, and bottom (config, cache, settings)
	topLevel := p.registry.GetTopLevel()
	var extItems, bottomItems []tuinav.NavItem
	var dmItem *tuinav.NavItem
	for _, item := range topLevel {
		if item.ID == "dm" {
			t := item
			dmItem = &t
		} else if item.Order >= 9 {
			bottomItems = append(bottomItems, item)
		} else {
			extItems = append(extItems, item)
		}
	}

	// markLine wraps a rendered line with a zone marker for mouse click detection.
	markLine := func(itemID, line string) string {
		if itemID == "" {
			return line
		}
		return zone.Mark(p.zonePrefix+itemID, line)
	}
	var cursorBuf *strings.Builder
	cursorRow := 0
	noteCursor := func(b *strings.Builder) { cursorBuf, cursorRow = b, strings.Count(b.String(), "\n") }

	// Build top section (search, notifications, extensions)
	var topContent strings.Builder
	topContent.WriteString("\n")

	// Search /
	searchText := "  " + SafeIcon("⌕") + "  Search"
	searchSelected := activeID == NavIDSearch
	if searchSelected {
		noteCursor(&topContent)
		topContent.WriteString(markLine(NavIDSearch, formatNavItem(searchText, "/", innerWidth, selectedStyle, true)))
	} else {
		topContent.WriteString(markLine(NavIDSearch, formatNavItem(searchText, "/", innerWidth, normalStyle, false)))
	}
	topContent.WriteString("\n")

	// Notifications
	notifIcon := SafeIcon("⚑")
	notifText := "  " + notifIcon + "  Notifications"
	if p.unreadCount > 0 {
		notifText = fmt.Sprintf("  "+notifIcon+"  Notifications (%d)", p.unreadCount)
	}
	notifSelected := activeID == NavIDNotifications
	if notifSelected {
		noteCursor(&topContent)
		topContent.WriteString(markLine(NavIDNotifications, formatNavItem(notifText, "@", innerWidth, selectedStyle, true)))
	} else {
		topContent.WriteString(markLine(NavIDNotifications, formatNavItem(notifText, "@", innerWidth, normalStyle, false)))
	}
	topContent.WriteString("\n")

	// Analytics
	analyticsText := "  " + SafeIcon("◧") + "  Analytics"
	analyticsSelected := activeID == NavIDAnalytics
	if analyticsSelected {
		noteCursor(&topContent)
		topContent.WriteString(markLine(NavIDAnalytics, formatNavItem(analyticsText, "%", innerWidth, selectedStyle, true)))
	} else {
		topContent.WriteString(markLine(NavIDAnalytics, formatNavItem(analyticsText, "%", innerWidth, normalStyle, false)))
	}
	topContent.WriteString("\n")
	topContent.WriteString(Dim.Render(" " + strings.Repeat("─", innerWidth-2) + " "))
	topContent.WriteString("\n")

	// Render extension domains (skip disabled/unimplemented)
	for _, item := range extItems {
		if !item.Enabled && item.ID != "social" {
			continue
		}
		isSelected := activeID == item.ID
		label := "  " + iconWithSpacing(SafeIcon(item.Icon)) + item.Label
		key := getDomainKey(item.ID)

		if isSelected {
			noteCursor(&topContent)
			topContent.WriteString(markLine(item.ID, formatNavItem(label, key, innerWidth, selectedStyle, true)))
		} else {
			topContent.WriteString(markLine(item.ID, formatNavItem(label, key, innerWidth, normalStyle, false)))
		}
		topContent.WriteString("\n")

		if currentDomain == item.ID || isSelected || item.ID == "social" {
			p.renderChildren(&topContent, item.ID, activeID, padToWidth, selectedStyle, normalStyle, noteCursor)
		}
	}

	// Build DM section (anchored above bottom divider, skip if disabled)
	var dmContent strings.Builder
	if dmItem != nil && dmItem.Enabled {
		isSelected := activeID == dmItem.ID
		label := "  " + iconWithSpacing(SafeIcon(dmItem.Icon)) + dmItem.Label
		key := getDomainKey(dmItem.ID)

		if isSelected {
			noteCursor(&dmContent)
			dmContent.WriteString(markLine(dmItem.ID, formatNavItem(label, key, innerWidth, selectedStyle, true)))
		} else {
			dmContent.WriteString(markLine(dmItem.ID, formatNavItem(label, key, innerWidth, normalStyle, false)))
		}
		dmContent.WriteString("\n")

		if currentDomain == dmItem.ID || isSelected {
			p.renderChildren(&dmContent, dmItem.ID, activeID, padToWidth, selectedStyle, normalStyle, noteCursor)
		}
	}

	// Build bottom section (config, cache, settings)
	var bottomContent strings.Builder
	bottomContent.WriteString(Dim.Render(" " + strings.Repeat("─", innerWidth-2) + " "))
	bottomContent.WriteString("\n")

	for _, item := range bottomItems {
		if !item.Enabled {
			continue
		}
		isSelected := activeID == item.ID
		if isSelected {
			noteCursor(&bottomContent)
		}
		label := "  " + iconWithSpacing(SafeIcon(item.Icon)) + item.Label

		// Cache item has special right-aligned size display
		if item.ID == "cache" && p.cacheSize != "" {
			suffix := " " + p.cacheSize + "  "
			padding := innerWidth - AnsiWidth(label) - len(suffix) - 2 // -2 for spaces before dots
			if padding > 0 {
				dots := "  " + strings.Repeat("·", padding)
				var rendered string
				if isSelected {
					dimSelected := lipgloss.NewStyle().
						Foreground(TextSecondary).
						Background(BgSelected)
					rendered = selectedStyle.Render(label) + dimSelected.Render(dots+suffix)
				} else {
					rendered = normalStyle.Render(label) + Dim.Render(dots+suffix)
				}
				bottomContent.WriteString(markLine(item.ID, rendered))
				bottomContent.WriteString("\n")
				continue
			}
		}

		var rendered string
		if isSelected {
			rendered = padToWidth(selectedStyle.Render(label))
		} else {
			rendered = normalStyle.Render(label)
		}
		bottomContent.WriteString(markLine(item.ID, rendered))
		bottomContent.WriteString("\n")

		if currentDomain == item.ID || isSelected {
			p.renderChildren(&bottomContent, item.ID, activeID, padToWidth, selectedStyle, normalStyle, noteCursor)
		}
	}

	// Error Log (at the very bottom)
	errorLogIcon := SafeIcon("⚠")
	errorLogText := "  " + errorLogIcon + "  Error Log"
	if p.errorLogCount > 0 {
		errorLogText = fmt.Sprintf("  "+errorLogIcon+"  Error Log (%d)", p.errorLogCount)
	}
	errorLogSelected := activeID == NavIDErrorLog
	if errorLogSelected {
		noteCursor(&bottomContent)
		bottomContent.WriteString(markLine(NavIDErrorLog, formatNavItem(errorLogText, "!", innerWidth, selectedStyle, true)))
	} else {
		bottomContent.WriteString(markLine(NavIDErrorLog, formatNavItem(errorLogText, "!", innerWidth, normalStyle, false)))
	}
	bottomContent.WriteString("\n")

	innerHeight := p.height - 2
	contentLines := p.contentLines(&topContent, &dmContent, &bottomContent, cursorBuf, cursorRow, innerWidth)

	// Build frame
	title := SafeIcon("※") + "  GitSocial"
	titleRendered := titleStyle.Render(title)
	titleLen := AnsiWidth(title)
	rightPadLen := innerWidth - titleLen - 3
	if rightPadLen < 0 {
		rightPadLen = 0
	}
	topLine := borderStyle.Render("╭─ ") + titleRendered + borderStyle.Render(" "+strings.Repeat("─", rightPadLen)+"╮")

	borderV := borderStyle.Render("│")

	var lines []string
	lines = append(lines, topLine)
	for i := 0; i < innerHeight && i < len(contentLines); i++ {
		line := contentLines[i]
		lineWidth := AnsiWidth(line)
		padding := innerWidth - lineWidth
		if padding < 0 {
			padding = 0
		}
		lines = append(lines, borderV+line+strings.Repeat(" ", padding)+borderV)
	}
	bottomLine := borderStyle.Render("╰" + strings.Repeat("─", innerWidth) + "╯")
	lines = append(lines, bottomLine)

	p.cachedView = strings.Join(lines, "\n")
	p.cachedFocused = p.focused
	p.cachedActiveID = activeID
	p.cachedViewRegVersion = p.registry.Version()
	p.viewDirty = false
	return p.cachedView
}

// contentLines stacks the top, DM and bottom sections over the footer, with the window of item lines that shows the cursor row of cursorBuf.
func (p *NavPanel) contentLines(top, dm, bottom, cursorBuf *strings.Builder, cursorRow, innerWidth int) []string {
	// Calculate heights and combine: top + padding + dm + bottom + footer
	topLines := strings.Split(strings.TrimSuffix(top.String(), "\n"), "\n")
	var dmLines []string
	if dm.Len() > 0 {
		dmLines = strings.Split(strings.TrimSuffix(dm.String(), "\n"), "\n")
	}
	bottomLines := strings.Split(strings.TrimSuffix(bottom.String(), "\n"), "\n")
	innerHeight := p.height - 2
	footerHeight := 2 // separator + directory path line
	if p.historySync {
		footerHeight++
	}

	topCount := len(topLines)
	dmCount := len(dmLines)
	bottomCount := len(bottomLines)
	paddingNeeded := innerHeight - topCount - dmCount - bottomCount - footerHeight
	if paddingNeeded < 0 {
		paddingNeeded = 0
	}

	var contentLines []string
	contentLines = append(contentLines, topLines...)
	for i := 0; i < paddingNeeded; i++ {
		contentLines = append(contentLines, "")
	}
	contentLines = append(contentLines, dmLines...)
	contentLines = append(contentLines, bottomLines...)
	cursorLine := -1
	switch cursorBuf {
	case top:
		cursorLine = cursorRow
	case dm:
		cursorLine = topCount + paddingNeeded + cursorRow
	case bottom:
		cursorLine = topCount + paddingNeeded + dmCount + cursorRow
	}
	itemHeight := max(innerHeight-footerHeight, 1)
	offset := navScrollOffset(cursorLine, len(contentLines), itemHeight)
	contentLines = contentLines[offset:min(len(contentLines), offset+itemHeight)]

	// Separator before directory path
	contentLines = append(contentLines, Dim.Render(" "+strings.Repeat("─", innerWidth-2)+" "))

	// The line of the background sync is directly above the path, and only while the sync runs.
	if p.historySync {
		contentLines = append(contentLines, dimStyle.Width(innerWidth).Render(fmt.Sprintf("Syncing %d %%", p.historyPct)))
	}

	// Directory path with background (similar to footer)
	footerStyle := lipgloss.NewStyle().
		Foreground(TextSecondary).
		Background(bgFooter)
	dirPath := p.truncatePath(innerWidth)
	dirLine := footerStyle.Width(innerWidth).Render(dirPath)
	contentLines = append(contentLines, dirLine)
	return contentLines
}

// navScrollOffset returns the first item line to show: the smallest offset that keeps the cursor line in a window of height lines.
func navScrollOffset(cursor, count, height int) int {
	if count <= height || cursor < height {
		return 0
	}
	return min(cursor-height+1, count-height)
}

// renderChildren renders child navigation items.
func (p *NavPanel) renderChildren(content *strings.Builder, parentID, activeID string, padToWidth func(string) string, selectedStyle, normalStyle lipgloss.Style, noteCursor func(*strings.Builder)) {
	children := p.registry.GetChildren(parentID)

	for _, child := range children {
		if !child.Enabled {
			continue
		}
		indent := "   "
		if strings.Count(child.ID, ".") > 1 {
			indent = "     "
		}

		icon := iconWithSpacing(SafeIcon(child.Icon))

		prefix := "  "
		if strings.HasPrefix(child.ID, "social.lists.") {
			prefix = "   • "
		}
		label := child.Label
		if child.ID == "social.myrepo" && p.unpushedCount > 0 {
			label = fmt.Sprintf("%s (%d)", child.Label, p.unpushedCount)
		}
		isSelected := activeID == child.ID
		// padToWidth only pads, so an over-long child label (memo's auto-managed
		// inherit list, for one) would push the panel border past the terminal.
		line := TruncateToWidth(indent+prefix+icon+label, p.width-2)
		var rendered string
		if isSelected {
			noteCursor(content)
			rendered = padToWidth(selectedStyle.Render(line))
		} else {
			rendered = normalStyle.Render(line)
		}
		content.WriteString(zone.Mark(p.zonePrefix+child.ID, rendered))
		content.WriteString("\n")

		if p.registry.HasChildren(child.ID) {
			p.renderChildren(content, child.ID, activeID, padToWidth, selectedStyle, normalStyle, noteCursor)
		}
	}
}

// formatNavItem formats a nav item with right-aligned key and middot fill.
// Format: "label  ·······  key  " where middots fill to reach targetWidth.
// If label is long enough, dots are omitted.
func formatNavItem(label, key string, targetWidth int, labelStyle lipgloss.Style, selected bool) string {
	if key == "" {
		return labelStyle.Render(label)
	}
	keyPart := "  " + key + "  "
	labelWidth := AnsiWidth(label)
	keyWidth := len(keyPart)
	dotsNeeded := targetWidth - labelWidth - keyWidth - 2 // -2 for spaces before dots
	var fill string
	if dotsNeeded > 0 {
		fill = "  " + strings.Repeat("·", dotsNeeded)
	} else {
		fill = "  " // just spacing, no dots
	}
	if selected {
		// Apply selected background to entire line, but keep fill/key dimmed
		dimSelected := lipgloss.NewStyle().
			Foreground(TextSecondary).
			Background(BgSelected)
		return labelStyle.Render(label) + dimSelected.Render(fill+keyPart)
	}
	return labelStyle.Render(label) + Dim.Render(fill+keyPart)
}

// iconWithSpacing returns the icon padded with trailing spaces so icon+spacing
// occupies 3 visual cells. This keeps labels aligned across rows whether the
// icon is single- or double-wide (runewidth 1 → 2 spaces, runewidth 2 → 1 space).
func iconWithSpacing(icon string) string {
	if icon == "" {
		return ""
	}
	spacing := 3 - AnsiWidth(icon)
	if spacing < 1 {
		spacing = 1
	}
	return icon + strings.Repeat(" ", spacing)
}

// getDomainKey returns the extension key for a domain, or empty string.
func getDomainKey(itemID string) string {
	if ek := getExtensionKey(itemID); ek != nil {
		return ek.Key
	}
	return ""
}

// truncatePath truncates the workdir path to fit width.
func (p *NavPanel) truncatePath(maxWidth int) string {
	path := p.workdir
	if len(path) <= maxWidth {
		return path
	}
	base := filepath.Base(path)
	if len(base)+4 <= maxWidth {
		return ".../" + base
	}
	if maxWidth > 3 {
		return "..." + base[len(base)-(maxWidth-3):]
	}
	return base[:maxWidth]
}
