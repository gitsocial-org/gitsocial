// view_forks.go - Fork management view for registering/removing fork repositories
package tuiviews

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// init registers the forks view at /config/forks and its message handler.
func init() {
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/config/forks", Context: tuicore.CoreForks, Title: "Forks", Icon: "⑂", NavItemID: "config.forks"})
	tuicore.RegisterMessageHandler(handleForkMessages)
}

// forkSort identifies the sort mode for the forks list.
type forkSort int

const (
	forkSortAlpha   forkSort = iota // alphabetical by display name
	forkSortFetched                 // most recently fetched first
	forkSortCommits                 // most commits first
)

// ForksView displays registered forks with add/remove support.
type ForksView struct {
	workdir      string
	forks        []protocol.RepoID
	meta         map[protocol.RepoID]forkInfo // the cache rows of each fork, from the last load
	loaded       bool
	cursor       int
	scroll       int
	lastClickIdx int

	// Add fork modal form
	inputMode bool
	addForm   *huh.Form
	addURL    string
	confirm   tuicore.ConfirmDialog
	choice    tuicore.ChoiceDialog

	// Search
	searchActive bool
	searchInput  textinput.Model
	searchQuery  string

	// Sort
	sortMode forkSort

	zonePrefix string
}

// NewForksView creates a new forks management view.
func NewForksView(workdir string) *ForksView {
	searchInput := textinput.New()
	searchInput.Placeholder = ""
	searchInput.CharLimit = 100
	searchInput.Prompt = "/ "
	tuicore.StyleTextInput(&searchInput, tuicore.Title, tuicore.Title, tuicore.Dim)

	return &ForksView{
		workdir:      workdir,
		searchInput:  searchInput,
		lastClickIdx: -1,
		zonePrefix:   zone.NewPrefix(),
	}
}

// SetSize sets the view dimensions.
func (v *ForksView) SetSize(width, height int) {}

// Activate loads forks when the view becomes active.
func (v *ForksView) Activate(state *tuicore.State) tea.Cmd {
	v.inputMode = false
	v.addForm = nil
	v.addURL = ""
	v.searchActive = false
	v.searchQuery = ""
	v.searchInput.SetValue("")
	v.confirm.Reset()
	v.choice.Reset()
	v.cursor = 0
	v.scroll = 0
	v.forks, v.meta, v.loaded = nil, nil, false
	return loadForks(v.workdir)
}

// Refresh reads the forks again and keeps the cursor, the sort, the search and an open form.
func (v *ForksView) Refresh(_ *tuicore.State) tea.Cmd {
	return loadForks(v.workdir)
}

// forkInfo is what the cache holds of a fork: its count of commits as text, the count for the sort, the last fetch and the time since which its remote does not answer.
type forkInfo struct {
	commits   string
	count     int
	fetchedAt time.Time
	goneSince time.Time
}

// forksLoadedMsg carries the registered forks and their cache rows.
type forksLoadedMsg struct {
	forks []protocol.RepoID
	meta  map[protocol.RepoID]forkInfo
}

// loadForks reads the registered forks of the workspace and the cache rows of each.
func loadForks(workdir string) tea.Cmd {
	return func() tea.Msg {
		forks := gitmsg.ReadWorkspace(workdir).Forks
		facts, err := cache.GetNoAnswers()
		if err != nil {
			log.Warn("read the forks that do not answer", "error", err)
		}
		meta := make(map[protocol.RepoID]forkInfo, len(forks))
		for _, f := range forks {
			info := readForkInfo(f)
			info.goneSince = facts[f].Since
			meta[f] = info
		}
		return forksLoadedMsg{forks: forks, meta: meta}
	}
}

// Update handles messages and returns commands.
func (v *ForksView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case forksLoadedMsg:
		v.forks, v.meta, v.loaded = msg.forks, msg.meta, true
		v.sortForks()
		v.cursor = min(v.cursor, max(len(v.filteredIndices())-1, 0))
	case tea.MouseMsg:
		if v.inputMode || v.confirm.IsActive() || v.searchActive {
			return nil
		}
		return v.handleMouse(msg)
	case tea.KeyPressMsg:
		return v.handleKey(msg, state)
	case ForkAddedMsg:
		if msg.Err != nil {
			return nil // handleForkAdded has already reported it
		}
		v.forks = append(v.forks, msg.ForkURL)
		v.sortForks()
		for i, f := range v.forks {
			if f == msg.ForkURL {
				v.cursor = i
				break
			}
		}
	case ForkRemovedMsg:
		if msg.Err != nil {
			return nil // handleForkRemoved has already reported it
		}
		for i, f := range v.forks {
			if f == msg.ForkURL {
				v.forks = append(v.forks[:i], v.forks[i+1:]...)
				if v.cursor >= len(v.forks) && v.cursor > 0 {
					v.cursor--
				}
				break
			}
		}
	default:
		if v.inputMode && v.addForm != nil {
			form, cmd := v.addForm.Update(msg)
			if f, ok := form.(*huh.Form); ok {
				v.addForm = f
			}
			if v.addForm.State == huh.StateCompleted {
				return v.submitAdd()
			}
			return cmd
		}
		if v.searchActive {
			var cmd tea.Cmd
			v.searchInput, cmd = v.searchInput.Update(msg)
			return cmd
		}
	}
	return nil
}

// handleMouse processes mouse input.
func (v *ForksView) handleMouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.(type) {
	case tea.MouseClickMsg:
		idx := tuicore.ZoneClicked(msg, len(v.filteredIndices()), v.zonePrefix)
		if idx >= 0 {
			if idx == v.lastClickIdx && idx == v.cursor {
				v.lastClickIdx = -1
				return v.activateSelected()
			}
			v.cursor = idx
			v.lastClickIdx = idx
		}
	case tea.MouseWheelMsg:
		m := msg.Mouse()
		count := len(v.filteredIndices())
		if m.Button == tea.MouseWheelUp {
			if v.cursor > 0 {
				v.cursor--
			}
		} else {
			if v.cursor < count-1 {
				v.cursor++
			}
		}
	}
	return nil
}

// activateSelected navigates to the selected fork repository.
func (v *ForksView) activateSelected() tea.Cmd {
	indices := v.filteredIndices()
	if len(indices) == 0 || v.cursor >= len(indices) {
		return nil
	}
	repoURL := v.forks[indices[v.cursor]]
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocRepository(repoURL, ""),
			Action:   tuicore.NavPush,
		}
	}
}

// handleKey processes keyboard input.
func (v *ForksView) handleKey(msg tea.KeyPressMsg, state *tuicore.State) tea.Cmd {
	key := msg.String()

	if handled, cmd := v.confirm.HandleKey(key); handled {
		return cmd
	}
	if handled, cmd := v.choice.HandleKey(key); handled {
		return cmd
	}

	if v.searchActive {
		return v.handleSearchKey(msg)
	}
	if v.inputMode {
		return v.handleInputKey(msg)
	}

	count := len(v.filteredIndices())
	halfPage := state.InnerHeight() / 2

	switch key {
	case "j", "down":
		if v.cursor < count-1 {
			v.cursor++
		}
	case "k", "up":
		if v.cursor > 0 {
			v.cursor--
		}
	case "ctrl+d", "pgdown":
		v.cursor += halfPage
		if v.cursor >= count {
			v.cursor = count - 1
		}
		if v.cursor < 0 {
			v.cursor = 0
		}
	case "ctrl+u", "pgup":
		v.cursor -= halfPage
		if v.cursor < 0 {
			v.cursor = 0
		}
	case "home":
		v.cursor = 0
	case "end":
		if count > 0 {
			v.cursor = count - 1
		}
	case "enter":
		return v.activateSelected()
	case "a":
		return v.startAddForm()
	case "x":
		indices := v.filteredIndices()
		if len(indices) > 0 && v.cursor < len(indices) {
			forkURL := v.forks[indices[v.cursor]]
			name := protocol.GetDisplayName(string(forkURL))
			v.confirm.Show("Remove fork '"+name+"'?", true, func() tea.Cmd { return v.removeFork(forkURL) })
		}
	case "/":
		v.searchActive = true
		v.searchInput.SetValue(v.searchQuery)
		return v.searchInput.Focus()
	case "v":
		v.choice.Show("Sort by:", []tuicore.Choice{
			{Key: "a", Label: "name"},
			{Key: "f", Label: "fetched"},
			{Key: "c", Label: "commits"},
		}, func(key string) tea.Cmd {
			switch key {
			case "a":
				v.sortMode = forkSortAlpha
			case "f":
				v.sortMode = forkSortFetched
			case "c":
				v.sortMode = forkSortCommits
			}
			v.sortForks()
			v.cursor = 0
			v.scroll = 0
			return nil
		})
	}
	return nil
}

// startAddForm builds and focuses the inline add-fork huh form.
func (v *ForksView) startAddForm() tea.Cmd {
	v.inputMode = true
	v.addURL = ""
	urlField := huh.NewInput().
		Key("url").
		Title(tuicore.PadLabel(tuicore.RequiredLabel("Fork URL"))).
		Placeholder("https://example.com/owner/repo").
		CharLimit(512).
		Value(&v.addURL).
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("URL is required")
			}
			return nil
		})
	v.addForm = huh.NewForm(huh.NewGroup(urlField, tuicore.NewSubmitField())).
		WithTheme(tuicore.FormTheme()).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(tuicore.FormKeyMap())
	return v.addForm.Init()
}

// handleInputKey processes esc/enter inside the add form.
func (v *ForksView) handleInputKey(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "esc" {
		v.inputMode = false
		v.addForm = nil
		return nil
	}
	if v.addForm == nil {
		return nil
	}
	form, cmd := v.addForm.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		v.addForm = f
	}
	if v.addForm.State == huh.StateCompleted {
		return v.submitAdd()
	}
	return cmd
}

// submitAdd dispatches the add-fork command after the inline form completes.
func (v *ForksView) submitAdd() tea.Cmd {
	url := strings.TrimSpace(v.addURL)
	v.inputMode = false
	v.addForm = nil
	if url == "" {
		return nil
	}
	return v.addFork(url)
}

// handleSearchKey handles input in search mode.
func (v *ForksView) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
	count := len(v.filteredIndices())
	switch msg.String() {
	case "esc":
		v.searchActive = false
		v.searchQuery = ""
		v.searchInput.SetValue("")
		v.searchInput.Blur()
		v.cursor = 0
		v.scroll = 0
		return nil
	case "enter":
		v.searchActive = false
		v.searchInput.Blur()
		return v.activateSelected()
	case "down":
		if v.cursor < count-1 {
			v.cursor++
		}
		return nil
	case "up":
		if v.cursor > 0 {
			v.cursor--
		}
		return nil
	}
	var cmd tea.Cmd
	v.searchInput, cmd = v.searchInput.Update(msg)
	v.searchQuery = v.searchInput.Value()
	v.cursor = 0
	v.scroll = 0
	return cmd
}

// filteredIndices returns indices into v.forks matching the search query.
func (v *ForksView) filteredIndices() []int {
	if v.searchQuery == "" {
		indices := make([]int, len(v.forks))
		for i := range v.forks {
			indices[i] = i
		}
		return indices
	}
	pattern := tuicore.CompileSearchPattern(v.searchQuery)
	if pattern == nil {
		indices := make([]int, len(v.forks))
		for i := range v.forks {
			indices[i] = i
		}
		return indices
	}
	var indices []int
	for i, forkURL := range v.forks {
		if pattern.MatchString(string(forkURL)) {
			indices = append(indices, i)
		}
	}
	return indices
}

// sortForks sorts the forks list by the current sort mode.
func (v *ForksView) sortForks() {
	switch v.sortMode {
	case forkSortAlpha:
		sort.Slice(v.forks, func(i, j int) bool {
			return strings.ToLower(string(v.forks[i])) < strings.ToLower(string(v.forks[j]))
		})
	case forkSortFetched:
		sort.Slice(v.forks, func(i, j int) bool {
			return v.meta[v.forks[i]].fetchedAt.After(v.meta[v.forks[j]].fetchedAt)
		})
	case forkSortCommits:
		sort.Slice(v.forks, func(i, j int) bool {
			return v.meta[v.forks[i]].count > v.meta[v.forks[j]].count
		})
	}
}

// addFork registers a fork URL.
func (v *ForksView) addFork(typed string) tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		forks := ws.Forks
		normalized := protocol.NormalizeURL(typed)
		for _, f := range forks {
			// A fork stored with user information is written again by the add.
			if _, credentials := protocol.StripUserInformation(ws.ForkAddresses[f]); f == normalized && !credentials {
				return ForkAddedMsg{ForkURL: normalized, Err: fmt.Errorf("fork already registered: %s", normalized)}
			}
		}
		stripped, err := gitmsg.RegisterFork(workdir, typed)
		return ForkAddedMsg{ForkURL: normalized, Err: err, IsFirst: len(forks) == 0, CredentialsRemoved: stripped}
	}
}

// removeFork removes a fork URL.
func (v *ForksView) removeFork(forkURL protocol.RepoID) tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		err := gitmsg.RemoveFork(workdir, string(forkURL))
		return ForkRemovedMsg{ForkURL: forkURL, Err: err}
	}
}

// Render renders the forks view.
func (v *ForksView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	height := wrapper.ContentHeight()

	var lines []string
	if v.inputMode && v.addForm != nil {
		lines = append(lines, v.addForm.View(), "")
	}
	if v.searchActive {
		lines = append(lines, v.searchInput.View(), "")
	}

	indices := v.filteredIndices()

	if !v.loaded {
		lines = append(lines, tuicore.Dim.Render("Loading forks..."))
	} else if len(v.forks) == 0 {
		lines = append(lines, tuicore.Dim.Render("No forks registered"))
	} else if len(indices) == 0 {
		lines = append(lines, tuicore.Dim.Render("No matches"))
	} else {
		// Keep cursor in bounds
		if v.cursor >= len(indices) {
			v.cursor = len(indices) - 1
		}
		if v.cursor < 0 {
			v.cursor = 0
		}

		// Keep cursor in view (account for header line)
		listHeight := height - len(lines) - 1 // -1 for header
		if listHeight < 1 {
			listHeight = 1
		}
		if v.cursor < v.scroll {
			v.scroll = v.cursor
		} else if v.cursor >= v.scroll+listHeight {
			v.scroll = v.cursor - listHeight + 1
		}
		if v.scroll < 0 {
			v.scroll = 0
		}

		// Pre-compute to find column widths
		type forkRow struct {
			url              string
			commits, fetched string
		}
		rows := make([]forkRow, len(indices))
		commitsHeader := "Commits"
		fetchedHeader := "Fetched"
		urlHeader := "URL"
		switch v.sortMode {
		case forkSortCommits:
			commitsHeader += " ↓"
		case forkSortFetched:
			fetchedHeader += " ↓"
		case forkSortAlpha:
			urlHeader += " ↓"
		}
		maxCommits := lipgloss.Width(commitsHeader)
		maxFetched := lipgloss.Width(fetchedHeader)
		for ri, idx := range indices {
			forkURL := v.forks[idx]
			c, f := forkMetaText(v.meta[forkURL])
			rows[ri] = forkRow{
				url:     strings.TrimPrefix(strings.TrimPrefix(string(forkURL), "https://"), "http://"),
				commits: c,
				fetched: f,
			}
			if len(c) > maxCommits {
				maxCommits = len(c)
			}
			if len(f) > maxFetched {
				maxFetched = len(f)
			}
		}
		commitsCol := lipgloss.NewStyle().Width(maxCommits).Align(lipgloss.Right)
		fetchedCol := lipgloss.NewStyle().Width(maxFetched)
		header := fmt.Sprintf("  %s  %s  %s",
			tuicore.Dim.Render(commitsCol.Render(commitsHeader)),
			tuicore.Dim.Render(fetchedCol.Render(fetchedHeader)),
			tuicore.Dim.Render(urlHeader),
		)
		lines = append(lines, header)

		// Visible slice
		end := v.scroll + listHeight
		if end > len(indices) {
			end = len(indices)
		}
		visibleRows := rows[v.scroll:end]
		visibleIndices := indices[v.scroll:end]

		searchPattern := tuicore.CompileSearchPattern(v.searchQuery)

		for vi, r := range visibleRows {
			listIdx := v.scroll + vi
			selected := listIdx == v.cursor
			prefix := "  "
			if selected {
				prefix = tuicore.Title.Render("▸ ")
			}
			dim := tuicore.Dim
			if selected {
				dim = tuicore.DimSelected
			}

			var line strings.Builder
			line.WriteString(prefix)
			line.WriteString(dim.Render(commitsCol.Render(r.commits)))
			line.WriteString(dim.Render("  "))
			line.WriteString(dim.Render(fetchedCol.Render(r.fetched)))
			line.WriteString(dim.Render("  "))
			forkURL := v.forks[visibleIndices[vi]]
			if searchPattern != nil {
				line.WriteString(highlightMatch(r.url, searchPattern))
			} else if selected {
				line.WriteString(tuicore.Hyperlink(string(forkURL), tuicore.TitleSelected.Render(r.url)))
			} else {
				line.WriteString(tuicore.Hyperlink(string(forkURL), r.url))
			}
			lines = append(lines, tuicore.MarkZone(tuicore.ZoneID(v.zonePrefix, listIdx), line.String()))
		}
	}

	// Pad to fill height so footer stays at bottom
	for len(lines) < height {
		lines = append(lines, "")
	}

	var footer string
	switch {
	case v.confirm.IsActive():
		footer = v.confirm.Render()
	case v.choice.IsActive():
		footer = v.choice.Render()
	case v.inputMode && v.addForm != nil:
		footer = tuicore.FormFooter(false, v.addForm.Errors())
	default:
		footer = tuicore.RenderFooter(state.Registry, tuicore.CoreForks, nil)
	}
	return wrapper.Render(strings.Join(lines[:height], "\n"), footer)
}

// highlightMatch highlights search matches in a fork name.
func highlightMatch(text string, pattern *regexp.Regexp) string {
	return pattern.ReplaceAllStringFunc(text, func(match string) string {
		return tuicore.Highlight.Render(match)
	})
}

// IsInputActive returns true when input or confirmation is active.
func (v *ForksView) IsInputActive() bool {
	return v.inputMode || v.confirm.IsActive() || v.searchActive || v.choice.IsActive()
}

// Title returns the view title.
func (v *ForksView) Title() string {
	indices := v.filteredIndices()
	total := len(v.forks)
	if v.searchQuery != "" && len(indices) != total {
		return fmt.Sprintf("⑂  Forks (%d/%d)", len(indices), total)
	}
	return fmt.Sprintf("⑂  Forks (%d)", total)
}

// HeaderInfo returns position and total for the header.
func (v *ForksView) HeaderInfo() (position int, total string) {
	indices := v.filteredIndices()
	if len(indices) == 0 {
		return 0, ""
	}
	return v.cursor + 1, fmt.Sprintf("%d", len(indices))
}

// Bindings returns keybindings for the forks view.
func (v *ForksView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "a", Label: "add fork", Contexts: []tuicore.Context{tuicore.CoreForks}, Handler: noop},
		{Key: "x", Label: "remove fork", Contexts: []tuicore.Context{tuicore.CoreForks}, Handler: noop},
		{Key: "v", Label: "sort", Contexts: []tuicore.Context{tuicore.CoreForks}, Handler: noop},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.CoreForks}, Handler: noop},
	}
}

// ForkAddedMsg is sent when a fork is added. IsFirst is set when this was the
// first registered fork, so the handler can nudge soft-fork users toward lists.
type ForkAddedMsg struct {
	ForkURL            protocol.RepoID
	Err                error
	IsFirst            bool
	CredentialsRemoved bool
}

// ForkRemovedMsg is sent when a fork is removed.
type ForkRemovedMsg struct {
	ForkURL protocol.RepoID
	Err     error
}

// readForkInfo reads the count of commits and the last fetch of a fork from the cache.
func readForkInfo(forkURL protocol.RepoID) forkInfo {
	info := forkInfo{commits: "-"}
	repo, err := cache.GetRepository(forkURL)
	if err == nil && repo.LastFetch.Valid {
		info.commits = "0"
		info.fetchedAt, _ = time.Parse(time.RFC3339, repo.LastFetch.String) // a value that does not parse shows no time
	}
	if meta, err := cache.GetRepositoryFetchMeta(forkURL); err == nil {
		info.count = meta.CommitCount
		if meta.HasCommits {
			info.commits = fmt.Sprintf("%d", meta.CommitCount)
		}
	}
	return info
}

// forkMetaText returns the count of commits and the time of the last fetch of a fork as text, or for a fork that does not answer the time of its first failure.
func forkMetaText(info forkInfo) (commits, fetched string) {
	if info.commits == "" {
		return "-", "-"
	}
	if !info.goneSince.IsZero() {
		return info.commits, "no answer, " + tuicore.FormatTime(info.goneSince)
	}
	if info.fetchedAt.IsZero() {
		return info.commits, "-"
	}
	return info.commits, tuicore.FormatTime(info.fetchedAt)
}

// handleForkMessages handles fork-related messages at the core level.
func handleForkMessages(msg tea.Msg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case ForkAddedMsg:
		return handleForkAdded(msg, ctx)
	case ForkRemovedMsg:
		return handleForkRemoved(msg, ctx)
	}
	return false, nil
}

// handleForkAdded reports the new fork, pointing at lists when it is the first one.
func handleForkAdded(msg ForkAddedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return true, ctx.Host().Update(msg)
	}
	text := fmt.Sprintf("Fork added: %s", protocol.GetDisplayName(string(msg.ForkURL)))
	timeout := 5 * time.Second
	if msg.CredentialsRemoved {
		msgCmd := ctx.Host().SetMessageWithTimeout(protocol.CredentialsNotStored, tuicore.MessageTypeWarning, 9*time.Second)
		return true, tea.Batch(msgCmd, ctx.Host().Update(msg))
	}
	if msg.IsFirst {
		text += ". For a soft/packaging fork, a list may fit better (Timeline → My Lists)"
		timeout = 9 * time.Second
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(text, tuicore.MessageTypeSuccess, timeout)
	viewCmd := ctx.Host().Update(msg)
	return true, tea.Batch(msgCmd, viewCmd)
}

// handleForkRemoved reports the fork that was dropped.
func handleForkRemoved(msg ForkRemovedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return true, ctx.Host().Update(msg)
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Fork removed: %s", protocol.GetDisplayName(string(msg.ForkURL))),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	viewCmd := ctx.Host().Update(msg)
	return true, tea.Batch(msgCmd, viewCmd)
}
