// view_cache.go - Cache management view for displaying and clearing cached data
package tuiviews

import (
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// CacheView displays cache statistics and management.
type CacheView struct {
	stats            *cache.CacheStats
	err              string
	confirm          string
	repopulatePrompt bool
	cacheDir         string
	workdir          string
	scroll           int
	cursor           int
	cursorLine       int
	workspaceURL     protocol.RepoID
	deleteTarget     *cache.RepositoryInfo

	// Callback to clear memory caches in other views
	onCacheCleared func()
}

// Bindings returns keybindings for the cache view.
func (v *CacheView) Bindings() []tuicore.Binding {
	return []tuicore.Binding{
		{Key: "x", Label: "delete selected", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				return true, nil
			}},
		{Key: "C", Label: "clear all", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.ClearCacheAll()
			}},
		{Key: "D", Label: "clear db", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.ClearCacheDB()
			}},
		{Key: "X", Label: "clear repos", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.ClearCacheRepos()
			}},
		{Key: "F", Label: "clear forks", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.ClearCacheForks()
			}},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.Cache},
			Handler: func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
				if ctx.Panel == nil {
					return false, nil
				}
				return true, ctx.Panel.RefreshCache()
			}},
	}
}

// NewCacheView creates a new cache view.
func NewCacheView() *CacheView {
	return &CacheView{}
}

// SetCacheClearedCallback sets the callback for when cache is cleared.
func (v *CacheView) SetCacheClearedCallback(fn func()) {
	v.onCacheCleared = fn
}

// Activate loads the cache stats when the view becomes active.
func (v *CacheView) Activate(state *tuicore.State) tea.Cmd {
	v.cacheDir = state.CacheDir
	v.scroll = 0
	v.cursor = 0
	v.workdir = state.Workdir
	return v.loadCache(state.CacheDir)
}

// Refresh loads the statistics again and keeps the cursor, the scroll and an open prompt.
func (v *CacheView) Refresh(state *tuicore.State) tea.Cmd {
	return v.loadCache(state.CacheDir)
}

// loadCache loads cache statistics from disk and the identity of the workspace that the rows mark.
func (v *CacheView) loadCache(cacheDir string) tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		stats, err := cache.GetStats(cacheDir)
		msg := CacheViewLoadedMsg{Stats: stats, Err: err}
		if workdir != "" {
			msg.WorkspaceURL = gitmsg.ReadWorkspace(workdir).RepoURL
		}
		return msg
	}
}

// CacheViewLoadedMsg is sent when cache stats are loaded.
type CacheViewLoadedMsg struct {
	Stats        *cache.CacheStats
	Err          error
	WorkspaceURL protocol.RepoID
}

// CacheViewClearedMsg is sent when cache is cleared.
type CacheViewClearedMsg struct {
	Action string
	Err    error
}

// CacheRepoDeletedMsg is sent when a single repo is deleted.
type CacheRepoDeletedMsg struct {
	Name string
	Err  error
}

// itemCount returns the total number of selectable repo+fork items.
func (v *CacheView) itemCount() int {
	if v.stats == nil {
		return 0
	}
	return len(v.stats.TopRepos) + len(v.stats.TopForks)
}

// itemAt returns the RepositoryInfo at the given cursor index, and whether it's a fork.
func (v *CacheView) itemAt(index int) (*cache.RepositoryInfo, bool) {
	if v.stats == nil {
		return nil, false
	}
	repoCount := len(v.stats.TopRepos)
	if index < repoCount {
		return &v.stats.TopRepos[index], false
	}
	forkIndex := index - repoCount
	if forkIndex < len(v.stats.TopForks) {
		return &v.stats.TopForks[forkIndex], true
	}
	return nil, false
}

// clampCursor ensures the cursor stays within valid bounds.
func (v *CacheView) clampCursor() {
	total := v.itemCount()
	if total == 0 {
		v.cursor = 0
		return
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	if v.cursor >= total {
		v.cursor = total - 1
	}
}

// handleLoaded updates the view with loaded cache stats.
func (v *CacheView) handleLoaded(msg CacheViewLoadedMsg) tea.Cmd {
	v.workspaceURL = msg.WorkspaceURL
	if msg.Err != nil {
		v.err = msg.Err.Error()
		return nil
	}
	v.stats = msg.Stats
	v.err = ""
	v.clampCursor()
	return func() tea.Msg {
		return tuicore.CacheSizeMsg{Size: cache.FormatBytes(msg.Stats.TotalBytes)}
	}
}

// handleCleared processes cache cleared message and reloads stats.
func (v *CacheView) handleCleared(msg CacheViewClearedMsg, cacheDir string) tea.Cmd {
	if msg.Err != nil {
		v.err = msg.Err.Error()
		return nil
	}
	v.err = ""
	v.repopulatePrompt = true
	if v.onCacheCleared != nil {
		v.onCacheCleared()
	}
	return v.loadCache(cacheDir)
}

// handleRepoDeleted processes single repo deletion and reloads stats.
func (v *CacheView) handleRepoDeleted(msg CacheRepoDeletedMsg, cacheDir string) tea.Cmd {
	if msg.Err != nil {
		v.err = msg.Err.Error()
		return nil
	}
	v.err = ""
	if v.onCacheCleared != nil {
		v.onCacheCleared()
	}
	return v.loadCache(cacheDir)
}

// Update handles messages and returns commands.
func (v *CacheView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return v.handleKey(msg, state)
	case tea.MouseMsg:
		switch msg.(type) {
		case tea.MouseWheelMsg:
			m := msg.Mouse()
			if m.Button == tea.MouseWheelUp {
				v.scroll -= 3
				if v.scroll < 0 {
					v.scroll = 0
				}
			} else {
				v.scroll += 3
			}
		}
		return nil
	case CacheViewLoadedMsg:
		return v.handleLoaded(msg)
	case CacheViewClearedMsg:
		return v.handleCleared(msg, state.CacheDir)
	case CacheRepoDeletedMsg:
		return v.handleRepoDeleted(msg, state.CacheDir)
	}
	return nil
}

// handleKey processes keyboard input.
func (v *CacheView) handleKey(msg tea.KeyPressMsg, state *tuicore.State) tea.Cmd {
	if v.confirm != "" {
		switch msg.String() {
		case "y", "Y":
			action := v.confirm
			v.confirm = ""
			return v.clearCache(state.CacheDir, action)
		case "n", "N", "esc":
			v.confirm = ""
			v.deleteTarget = nil
			return nil
		}
		return nil
	}
	if v.repopulatePrompt {
		switch msg.String() {
		case "y", "Y":
			v.repopulatePrompt = false
			return func() tea.Msg { return tuicore.TriggerFetchMsg{} }
		case "n", "N", "esc":
			v.repopulatePrompt = false
			return nil
		}
		return nil
	}
	switch msg.String() {
	case "x":
		item, _ := v.itemAt(v.cursor)
		if item == nil {
			return nil
		}
		if item.RepoURL != "" && item.RepoURL == v.workspaceURL {
			v.err = "Cannot delete workspace repository"
			return nil
		}
		v.deleteTarget = item
		return v.deleteRepo()
	case "j", "down":
		v.cursor++
		v.clampCursor()
	case "k", "up":
		v.cursor--
		v.clampCursor()
	case "ctrl+d", "pgdown":
		v.cursor += state.InnerHeight() / 2
		v.clampCursor()
	case "ctrl+u", "pgup":
		v.cursor -= state.InnerHeight() / 2
		v.clampCursor()
	case "home", "g":
		v.cursor = 0
	case "end", "G":
		v.cursor = v.itemCount() - 1
		if v.cursor < 0 {
			v.cursor = 0
		}
	}
	return nil
}

// deleteRepo performs the actual repo deletion.
func (v *CacheView) deleteRepo() tea.Cmd {
	target := v.deleteTarget
	v.deleteTarget = nil
	if target == nil {
		return nil
	}
	repoURL := target.RepoURL
	path := target.Path
	name := target.URL
	return func() tea.Msg {
		return CacheRepoDeletedMsg{Name: name, Err: client.RemoveRepository(repoURL, path)}
	}
}

// clearCache performs the actual cache clearing.
func (v *CacheView) clearCache(cacheDir, action string) tea.Cmd {
	return func() tea.Msg {
		var err error
		switch action {
		case "db":
			err = cache.ClearDatabase(cacheDir)
		case "repos":
			err = cache.ClearRepositories(cacheDir)
		case "forks":
			err = cache.ClearForks(cacheDir)
		case "all":
			err = cache.ClearAll(cacheDir)
		}
		return CacheViewClearedMsg{Action: action, Err: err}
	}
}

// ClearCacheDB initiates database clearing with confirmation.
func (v *CacheView) ClearCacheDB() tea.Cmd {
	v.confirm = "db"
	return nil
}

// ClearCacheRepos initiates repository clearing with confirmation.
func (v *CacheView) ClearCacheRepos() tea.Cmd {
	v.confirm = "repos"
	return nil
}

// ClearCacheForks initiates fork clearing with confirmation.
func (v *CacheView) ClearCacheForks() tea.Cmd {
	v.confirm = "forks"
	return nil
}

// ClearCacheAll initiates full cache clearing with confirmation.
func (v *CacheView) ClearCacheAll() tea.Cmd {
	v.confirm = "all"
	return nil
}

// RefreshCache reloads the cache stats.
func (v *CacheView) RefreshCache() tea.Cmd {
	return v.loadCache(v.cacheDir)
}

// ReloadCacheIfActive reloads the cache if currently viewing cache view.
func (v *CacheView) ReloadCacheIfActive() tea.Cmd {
	if v.cacheDir != "" {
		return v.loadCache(v.cacheDir)
	}
	return nil
}

// IsInputActive returns true if the view is handling input.
func (v *CacheView) IsInputActive() bool {
	return v.confirm != "" || v.repopulatePrompt
}

// Render renders the cache view to a string.
func (v *CacheView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	if v.stats == nil {
		content := tuicore.Dim.Render("Loading cache stats...")
		footer := tuicore.RenderFooter(state.Registry, tuicore.Cache, nil)
		return wrapper.Render(content, footer)
	}

	// Column widths follow the content pane: a fixed label width overflows the
	// border on any terminal narrower than it plus the value and hint columns.
	// Budget is label + gap + value(10) + gap + the widest hint ("C:clear all").
	inner := wrapper.ContentWidth()
	labelWidth := inner - 25
	if labelWidth < 20 {
		labelWidth = 20
	}
	rs := tuicore.RowStylesWithWidths(labelWidth, 10)
	dbSize := cache.FormatBytesMB(v.stats.DbSizeBytes)
	repoSize := cache.FormatBytesMB(v.stats.RepoSizeBytes)
	forkSize := cache.FormatBytesMB(v.stats.ForkSizeBytes)
	totalSize := cache.FormatBytesMB(v.stats.TotalBytes)
	memorySize := cache.FormatBytesMB(v.stats.MemoryBytes)

	totalRepoCommits := 0
	for _, repo := range v.stats.TopRepos {
		totalRepoCommits += repo.Commits
	}

	rowBg := lipgloss.NewStyle().Background(tuicore.BgSelected).Width(wrapper.ContentWidth())
	cursorIndex := 0

	var b strings.Builder

	// Memory
	memLabel := rs.Header.Width(labelWidth).Render("Memory")
	fmt.Fprintf(&b, "%s  %s", memLabel, rs.Value.Render(memorySize))
	b.WriteString("\n\n")

	// Cache header. The "C:clear all" hint uses local inline styles (no
	// BgFooter background) because it renders inside content, not the footer.
	cacheLabel := rs.Header.Width(labelWidth).Render("Cache")
	keyHint := lipgloss.NewStyle().Foreground(tuicore.BorderFocused).Bold(true).Render("C")
	labelHint := lipgloss.NewStyle().Foreground(tuicore.TextNormal).Render("clear all")
	fmt.Fprintf(&b, "%s  %s  %s", cacheLabel, rs.Value.Render(totalSize), keyHint+":"+labelHint)
	b.WriteString("\n")
	b.WriteString(rs.Dim.Render(tuicore.TruncateToWidth(v.stats.Location, inner)))
	b.WriteString("\n\n")

	// Database header
	dbHeader := rs.Header.Width(labelWidth).Render("Database")
	fmt.Fprintf(&b, "%s  %s  %s", dbHeader, rs.Value.Render(dbSize), tuicore.KeyStyle.Render("D")+":"+tuicore.LabelStyle.Render("clear"))
	b.WriteString("\n")
	b.WriteString(rs.Dim.Render(tuicore.TruncateToWidth(fmt.Sprintf("%d repos, %d commits (%s/cache.db)", v.stats.Repositories, v.stats.Items, v.stats.Location), inner)))
	b.WriteString("\n\n")

	// Repositories header
	repoHeader := rs.Header.Width(labelWidth).Render("Repositories")
	fmt.Fprintf(&b, "%s  %s  %s", repoHeader, rs.Value.Render(repoSize), tuicore.KeyStyle.Render("X")+":"+tuicore.LabelStyle.Render("clear"))
	b.WriteString("\n")
	b.WriteString(rs.Dim.Render(tuicore.TruncateToWidth(fmt.Sprintf("%d repos, %d commits (%s/repositories)", v.stats.Repositories, totalRepoCommits, v.stats.Location), inner)))
	b.WriteString("\n")

	if len(v.stats.TopRepos) > 0 {
		for _, repo := range v.stats.TopRepos {
			// Keep the tail of a long URL: the host prefix repeats, the path
			// is what distinguishes one repo from another.
			repoName := repo.URL
			if nameMax := labelWidth - 10; len(repoName) > nameMax && nameMax > 3 {
				repoName = "..." + repoName[len(repoName)-(nameMax-3):]
			}
			label := fmt.Sprintf("%s (%d)", repoName, repo.Commits)
			size := cache.FormatBytesMB(repo.Size)
			isSelected := cursorIndex == v.cursor
			isWorkspace := repo.RepoURL != "" && repo.RepoURL == v.workspaceURL
			var suffix string
			if isWorkspace {
				suffix = "(workspace)"
			} else if !repo.LastFetch.IsZero() {
				suffix = tuicore.FormatTime(repo.LastFetch)
			}
			if isSelected {
				v.cursorLine = strings.Count(b.String(), "\n")
				raw := fmt.Sprintf("  %-*s  %s", labelWidth, label, size)
				if suffix != "" {
					raw += "  " + suffix
				}
				b.WriteString(rowBg.Render(raw))
			} else {
				row := fmt.Sprintf("  %s  %s", rs.Label.Render(label), rs.Value.Render(size))
				if suffix != "" {
					row += "  " + tuicore.Dim.Render(suffix)
				}
				b.WriteString(row)
			}
			b.WriteString("\n")
			cursorIndex++
		}
	}
	b.WriteString("\n")

	// Forks header
	forkHeader := rs.Header.Width(labelWidth).Render("Forks")
	fmt.Fprintf(&b, "%s  %s  %s", forkHeader, rs.Value.Render(forkSize), tuicore.KeyStyle.Render("F")+":"+tuicore.LabelStyle.Render("clear"))
	b.WriteString("\n")
	b.WriteString(rs.Dim.Render(tuicore.TruncateToWidth(fmt.Sprintf("%d forks (%s/forks)", v.stats.ForkCount, v.stats.Location), inner)))
	b.WriteString("\n")
	if len(v.stats.TopForks) > 0 {
		for _, fork := range v.stats.TopForks {
			forkName := fork.URL
			if nameMax := labelWidth - 10; len(forkName) > nameMax && nameMax > 3 {
				forkName = "..." + forkName[len(forkName)-(nameMax-3):]
			}
			size := cache.FormatBytesMB(fork.Size)
			isSelected := cursorIndex == v.cursor
			if isSelected {
				v.cursorLine = strings.Count(b.String(), "\n")
				b.WriteString(rowBg.Render(fmt.Sprintf("  %-*s  %s", labelWidth, forkName, size)))
			} else {
				fmt.Fprintf(&b, "  %s  %s", rs.Label.Render(forkName), rs.Value.Render(size))
			}
			b.WriteString("\n")
			cursorIndex++
		}
	}
	b.WriteString("\n")

	if v.confirm != "" {
		b.WriteString("\n")
		confirmStyle := lipgloss.NewStyle().Foreground(tuicore.ConfirmAction).Bold(true)
		var what string
		switch v.confirm {
		case "db":
			what = "database"
		case "repos":
			what = "repositories"
		case "forks":
			what = "forks"
		case "all":
			what = "all cache"
		}
		b.WriteString(confirmStyle.Render(fmt.Sprintf("Delete %s? ", what)) + tuicore.KeyStyle.Render("y") + tuicore.LabelStyle.Render("/") + tuicore.KeyStyle.Render("n"))
	}

	if v.repopulatePrompt {
		b.WriteString("\n")
		promptStyle := lipgloss.NewStyle().Foreground(tuicore.StatusInfo).Bold(true)
		b.WriteString(promptStyle.Render("Repopulate cache? ") + tuicore.KeyStyle.Render("y") + tuicore.LabelStyle.Render("/") + tuicore.KeyStyle.Render("n"))
	}

	if v.err != "" {
		b.WriteString("\n")
		b.WriteString(lipgloss.NewStyle().Foreground(tuicore.StatusError).Render("Error: " + v.err))
	}

	// Apply scroll offset, auto-scroll to keep cursor visible
	lines := strings.Split(b.String(), "\n")
	height := wrapper.ContentHeight()
	v.ensureCursorVisible(height)
	maxScroll := len(lines) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	if v.scroll > maxScroll {
		v.scroll = maxScroll
	}
	if v.scroll < 0 {
		v.scroll = 0
	}
	end := v.scroll + height
	if end > len(lines) {
		end = len(lines)
	}
	visible := strings.Join(lines[v.scroll:end], "\n")

	footer := tuicore.RenderFooter(state.Registry, tuicore.Cache, nil)

	return wrapper.Render(visible, footer)
}

// ensureCursorVisible adjusts scroll so the cursor line stays in view.
func (v *CacheView) ensureCursorVisible(viewHeight int) {
	if v.cursorLine < v.scroll {
		v.scroll = v.cursorLine
	} else if v.cursorLine >= v.scroll+viewHeight {
		v.scroll = v.cursorLine - viewHeight + 1
	}
}
