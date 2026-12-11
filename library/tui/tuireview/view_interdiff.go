// view_interdiff.go - Range-diff view comparing PR versions
package tuireview

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// interdiffView displays range-diff output between two PR versions.
type interdiffView struct {
	workdir       string
	cacheDir      string
	prID          string
	width         int
	height        int
	loaded        bool
	versions      []review.PRVersion // the versions of the pull request, with no proposal
	fromVersion   int
	toVersion     int
	renderedLines []string
	cursor        int
	scroll        int
	errMsg        string
}

// newInterdiffView creates a new interdiff view.
func newInterdiffView(workdir string) *interdiffView {
	return &interdiffView{workdir: workdir}
}

// SetSize sets the view dimensions.
func (v *interdiffView) SetSize(w, h int) {
	v.width = w
	v.height = h - 3
}

type interdiffLoadedMsg struct {
	versions []review.PRVersion
	diff     string
	from     int
	to       int
	err      string
}

// Activate loads versions and range-diff when view becomes active.
func (v *interdiffView) Activate(state *tuicore.State) tea.Cmd {
	prID := state.Router.Location().Param("prID")
	if prID == "" {
		return nil
	}
	v.prID = prID
	v.loaded = false
	v.errMsg = ""
	v.cursor = 0
	v.scroll = 0
	v.cacheDir = state.CacheDir
	workdir := v.workdir
	cacheDir := v.cacheDir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		vRes := review.GetPRVersions(ws, prID)
		if !vRes.Success {
			return interdiffLoadedMsg{err: vRes.Error.Text()}
		}
		var versions []review.PRVersion
		for _, version := range vRes.Data {
			if !version.IsProposal {
				versions = append(versions, version)
			}
		}
		if len(versions) < 2 {
			return interdiffLoadedMsg{versions: versions, err: "Need two versions for an interdiff: a proposal is not a step"}
		}
		from := len(versions) - 2
		to := len(versions) - 1
		dRes := review.ComparePRVersions(ws, cacheDir, prID, versions[from].CommitHash, versions[to].CommitHash)
		if !dRes.Success {
			return interdiffLoadedMsg{versions: versions, from: from, to: to, err: dRes.Error.Text()}
		}
		return interdiffLoadedMsg{versions: versions, diff: dRes.Data.RangeDiff, from: from, to: to}
	}
}

// Update handles messages.
func (v *interdiffView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case interdiffLoadedMsg:
		v.loaded = true
		v.versions = msg.versions
		v.fromVersion = msg.from
		v.toVersion = msg.to
		v.errMsg = msg.err
		if msg.err == "" {
			v.buildRenderedLines(msg.diff)
		} else {
			v.renderedLines = nil
		}
		return nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "j", "down":
			if v.cursor < len(v.renderedLines)-1 {
				v.cursor++
				v.ensureVisible()
			}
		case "k", "up":
			if v.cursor > 0 {
				v.cursor--
				v.ensureVisible()
			}
		case "g", "home":
			v.cursor = 0
			v.scroll = 0
		case "G", "end":
			if len(v.renderedLines) > 0 {
				v.cursor = len(v.renderedLines) - 1
				v.ensureVisible()
			}
		case "]":
			return v.cycleVersions(1)
		case "[":
			return v.cycleVersions(-1)
		}
	}
	return nil
}

// cycleVersions shifts the version pair by one version and reloads.
func (v *interdiffView) cycleVersions(dir int) tea.Cmd {
	if len(v.versions) < 2 {
		return nil
	}
	newFrom := v.fromVersion + dir
	newTo := v.toVersion + dir
	if newFrom < 0 || newTo >= len(v.versions) {
		return nil
	}
	v.loaded = false
	v.errMsg = ""
	from, to := newFrom, newTo
	workdir := v.workdir
	cacheDir := v.cacheDir
	versions := v.versions
	prID := v.prID
	return func() tea.Msg {
		dRes := review.ComparePRVersions(gitmsg.ReadWorkspace(workdir), cacheDir, prID, versions[from].CommitHash, versions[to].CommitHash)
		if !dRes.Success {
			return interdiffLoadedMsg{versions: versions, from: from, to: to, err: dRes.Error.Text()}
		}
		return interdiffLoadedMsg{versions: versions, diff: dRes.Data.RangeDiff, from: from, to: to}
	}
}

// ensureVisible scrolls just far enough to bring the cursor line into the viewport.
func (v *interdiffView) ensureVisible() {
	viewH := v.height
	if viewH < 1 {
		viewH = 1
	}
	if v.cursor < v.scroll {
		v.scroll = v.cursor
	} else if v.cursor >= v.scroll+viewH {
		v.scroll = v.cursor - viewH + 1
	}
}

// buildRenderedLines parses range-diff output and colorizes it.
func (v *interdiffView) buildRenderedLines(raw string) {
	v.renderedLines = nil
	if strings.TrimSpace(raw) == "" {
		return
	}
	lines := strings.Split(raw, "\n")
	equalStyle := lipgloss.NewStyle().Foreground(tuicore.TextSecondary)
	modifiedStyle := lipgloss.NewStyle().Foreground(tuicore.StatusWarning)
	addedStyle := lipgloss.NewStyle().Foreground(tuicore.DiffAdded)
	removedStyle := lipgloss.NewStyle().Foreground(tuicore.DiffRemoved)
	hunkStyle := lipgloss.NewStyle().Foreground(tuicore.DiffHunkHeader)
	for _, line := range lines {
		if line == "" {
			v.renderedLines = append(v.renderedLines, "")
			continue
		}
		// Range-diff output uses prefixes at start or after commit summary indent
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case strings.HasPrefix(trimmed, "@@"):
			v.renderedLines = append(v.renderedLines, "  "+hunkStyle.Render(line))
		case strings.HasPrefix(trimmed, "+") && !strings.HasPrefix(trimmed, "+++"):
			v.renderedLines = append(v.renderedLines, "  "+addedStyle.Render(line))
		case strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "---"):
			v.renderedLines = append(v.renderedLines, "  "+removedStyle.Render(line))
		case strings.HasPrefix(line, "="):
			v.renderedLines = append(v.renderedLines, "  "+equalStyle.Render(line))
		case strings.HasPrefix(line, "!"):
			v.renderedLines = append(v.renderedLines, "  "+modifiedStyle.Render(line))
		default:
			v.renderedLines = append(v.renderedLines, "  "+line)
		}
	}
}

// Render renders the interdiff view.
func (v *interdiffView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	var content string
	if !v.loaded {
		content = tuicore.Dim.Render("  Loading interdiff...")
	} else if v.errMsg != "" {
		content = tuicore.Dim.Render("  " + v.errMsg)
	} else if len(v.renderedLines) == 0 {
		content = tuicore.Dim.Render("  No differences between versions")
	} else {
		viewH := v.height
		if viewH < 1 {
			viewH = 1
		}
		end := v.scroll + viewH
		if end > len(v.renderedLines) {
			end = len(v.renderedLines)
		}
		visible := v.renderedLines[v.scroll:end]
		var lines []string
		for i, line := range visible {
			lineIdx := v.scroll + i
			if lineIdx == v.cursor {
				lines = append(lines, tuicore.Title.Render("▏")+line)
			} else {
				lines = append(lines, " "+line)
			}
		}
		content = strings.Join(lines, "\n")
	}
	footer := v.renderFooter(wrapper.ContentWidth())
	return wrapper.Render(content, footer)
}

// renderFooter returns the version and scroll hints plus the range-diff prefix legend.
func (v *interdiffView) renderFooter(_ int) string {
	parts := make([]string, 0, 3)
	parts = append(parts, "[/]:versions")
	parts = append(parts, "j/k:scroll")
	parts = append(parts, "g/G:top/bottom")
	legend := "= unchanged  ! modified  + added  - removed"
	return tuicore.Dim.Render(strings.Join(parts, "  ") + "  " + legend)
}

// IsInputActive returns false.
func (v *interdiffView) IsInputActive() bool {
	return false
}

// Title returns the view title.
func (v *interdiffView) Title() string {
	if !v.loaded || len(v.versions) < 2 {
		return protocol.TypeGlyph("pull-request", "") + "  Interdiff"
	}
	from, to := v.versions[v.fromVersion], v.versions[v.toVersion]
	return fmt.Sprintf("%s  Interdiff · #%d %s → #%d %s", protocol.TypeGlyph("pull-request", ""), from.Number, from.Label, to.Number, to.Label)
}

// Bindings returns keybindings for this view.
func (v *interdiffView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "[/]", Label: "prev/next version", Contexts: []tuicore.Context{tuicore.ReviewInterdiff}, Handler: noop},
	}
}
