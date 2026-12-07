// component_version_picker.go - Reusable version history picker component
package tuicore

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
)

// VersionItem is implemented by extension-specific version types.
type VersionItem interface {
	GetID() string
	GetTimestamp() time.Time
	GetEditOf() string
	IsRetracted() bool
	RenderListEntry(number int, label string, selected bool, width int) string
	RenderDetail(width int) string
	// AuthorDisplay returns the author's display name for the title bar,
	// including the email when showEmail is set.
	AuthorDisplay(showEmail bool) string
	// Ref returns the version's repo URL, commit hash, and branch.
	Row() cache.RowKey
	// IsOpenProposal reports whether this version is an open cross-repo proposal.
	IsOpenProposal() bool
	// IsProposal reports whether the reader marked this row as an edit of another repository than that of the item.
	IsProposal() bool
}

// VersionPicker is a reusable component for browsing edit history.
type VersionPicker struct {
	items      []VersionItem
	proposal   []bool // the proposal mark of each item
	cursor     int
	viewport   viewport.Model
	detailMode bool
	loading    bool
	width      int
	height     int
	zonePrefix string
}

// NewVersionPicker creates a new version picker.
func NewVersionPicker() *VersionPicker {
	return &VersionPicker{
		viewport:   viewport.New(viewport.WithWidth(80), viewport.WithHeight(20)),
		zonePrefix: zone.NewPrefix(),
	}
}

// SetSize updates the picker dimensions.
func (p *VersionPicker) SetSize(width, height int) {
	p.width = width
	p.height = height
	p.viewport.SetWidth(width)
	p.viewport.SetHeight(height - 3) // -3 for footer
}

// SetLoading sets the loading state.
func (p *VersionPicker) SetLoading(loading bool) {
	p.loading = loading
	if loading {
		p.items = nil
		p.cursor = 0
		p.detailMode = false
	}
}

// SetItems sets the version items and keeps the selected version by its ID, with its detail open; a gone version gives the list with the cursor in range.
func (p *VersionPicker) SetItems(items []VersionItem) {
	selectedID := ""
	if sel := p.SelectedItem(); sel != nil {
		selectedID = sel.GetID()
	}
	p.items = items
	p.proposal = make([]bool, len(items))
	for i, item := range items {
		p.proposal[i] = item.IsProposal()
	}
	p.loading = false
	p.cursor = min(p.cursor, max(len(items)-1, 0))
	i := slices.IndexFunc(items, func(it VersionItem) bool { return it.GetID() == selectedID })
	if selectedID != "" && i >= 0 {
		p.cursor = i
	}
	p.detailMode = p.detailMode && selectedID != "" && i >= 0
	switch {
	case p.detailMode:
		p.viewport.SetContent(p.renderDetail())
	case len(items) > 0:
		p.viewport.SetContent(p.renderList())
	}
}

// Items returns the current items.
func (p *VersionPicker) Items() []VersionItem {
	return p.items
}

// IsLoading returns the loading state.
func (p *VersionPicker) IsLoading() bool {
	return p.loading
}

// IsDetailMode returns whether detail mode is active.
func (p *VersionPicker) IsDetailMode() bool {
	return p.detailMode
}

// Cursor returns the current cursor position.
func (p *VersionPicker) Cursor() int {
	return p.cursor
}

// SelectedItem returns the currently selected item.
func (p *VersionPicker) SelectedItem() VersionItem {
	if p.cursor >= 0 && p.cursor < len(p.items) {
		return p.items[p.cursor]
	}
	return nil
}

// HandleMouse processes mouse input, returns true if handled.
func (p *VersionPicker) HandleMouse(msg tea.MouseMsg) (handled bool, cmd tea.Cmd) {
	if len(p.items) == 0 {
		return false, nil
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		m := msg.Mouse()
		if m.Button == tea.MouseWheelUp {
			if p.detailMode {
				p.viewport.HalfPageUp()
			} else if p.cursor > 0 {
				p.cursor--
				p.viewport.SetContent(p.renderList())
			}
		} else {
			if p.detailMode {
				p.viewport.HalfPageDown()
			} else if p.cursor < len(p.items)-1 {
				p.cursor++
				p.viewport.SetContent(p.renderList())
			}
		}
		return true, nil
	case tea.MouseClickMsg:
		if p.detailMode {
			return true, nil
		}
		idx := ZoneClicked(msg, len(p.items), p.zonePrefix)
		if idx < 0 {
			return true, nil
		}
		if idx == p.cursor {
			p.detailMode = true
			p.viewport.SetContent(p.renderDetail())
			p.viewport.GotoTop()
			return true, nil
		}
		p.cursor = idx
		p.viewport.SetContent(p.renderList())
		return true, nil
	}
	return false, nil
}

// HandleKey processes keyboard input, returns true if handled.
func (p *VersionPicker) HandleKey(key string) (handled bool, cmd tea.Cmd) {
	if len(p.items) == 0 {
		if key == "esc" {
			return true, func() tea.Msg {
				return NavigateMsg{Action: NavBack}
			}
		}
		return false, nil
	}

	if p.detailMode {
		return p.handleDetailKey(key)
	}
	return p.handleListKey(key)
}

// handleListKey handles keys in list mode.
func (p *VersionPicker) handleListKey(key string) (bool, tea.Cmd) {
	switch key {
	case "j", "down":
		if p.cursor < len(p.items)-1 {
			p.cursor++
			p.viewport.SetContent(p.renderList())
		}
		return true, nil
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
			p.viewport.SetContent(p.renderList())
		}
		return true, nil
	case "g":
		p.cursor = 0
		p.viewport.SetContent(p.renderList())
		return true, nil
	case "G":
		p.cursor = len(p.items) - 1
		p.viewport.SetContent(p.renderList())
		return true, nil
	case "enter":
		p.detailMode = true
		p.viewport.SetContent(p.renderDetail())
		p.viewport.GotoTop()
		return true, nil
	case "ctrl+d", "pgdown":
		p.viewport.HalfPageDown()
		return true, nil
	case "ctrl+u", "pgup":
		p.viewport.HalfPageUp()
		return true, nil
	case "home":
		p.cursor = 0
		p.viewport.SetContent(p.renderList())
		return true, nil
	case "end":
		p.cursor = len(p.items) - 1
		p.viewport.SetContent(p.renderList())
		return true, nil
	case "esc":
		return true, func() tea.Msg {
			return NavigateMsg{Action: NavBack}
		}
	}
	return false, nil
}

// handleDetailKey handles keys in detail mode.
func (p *VersionPicker) handleDetailKey(key string) (bool, tea.Cmd) {
	switch key {
	case "esc":
		// Return ConsumedCmd so the app's global esc handler doesn't fire
		// NavBack on top of the detail-mode exit.
		p.detailMode = false
		p.viewport.SetContent(p.renderList())
		p.viewport.GotoTop()
		return true, ConsumedCmd
	case "left":
		if p.cursor > 0 {
			p.cursor--
			p.viewport.SetContent(p.renderDetail())
			p.viewport.GotoTop()
		}
		return true, nil
	case "right":
		if p.cursor < len(p.items)-1 {
			p.cursor++
			p.viewport.SetContent(p.renderDetail())
			p.viewport.GotoTop()
		}
		return true, nil
	case "ctrl+d", "pgdown":
		p.viewport.HalfPageDown()
		return true, nil
	case "ctrl+u", "pgup":
		p.viewport.HalfPageUp()
		return true, nil
	}
	return false, nil
}

// Render returns the picker content.
func (p *VersionPicker) Render() string {
	if p.loading {
		return Dim.Render("Loading history...")
	}
	if len(p.items) == 0 {
		return Dim.Render("No edit history")
	}
	return p.viewport.View()
}

// renderList renders the list view.
func (p *VersionPicker) renderList() string {
	if len(p.items) == 0 {
		return "No versions found."
	}
	var content string
	content += Title.Render("Edit History") + "\n"
	content += Dim.Render(versionCount(p.proposal)) + "\n\n"
	for i, item := range p.items {
		number, label := VersionLabel(i, p.proposal, item.GetEditOf() != "")
		selected := i == p.cursor
		entry := item.RenderListEntry(number, label, selected, p.width)
		entryLines := strings.Split(entry, "\n")
		if len(entryLines) > 0 {
			entryLines[0] = MarkZone(ZoneID(p.zonePrefix, i), entryLines[0])
		}
		content += strings.Join(entryLines, "\n") + "\n"
	}
	return content
}

// renderDetail renders the detail view.
func (p *VersionPicker) renderDetail() string {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return ""
	}
	item := p.items[p.cursor]
	number, label := VersionLabel(p.cursor, p.proposal, item.GetEditOf() != "")
	heading := VersionHeading(number, label)
	if number > 0 {
		newest, _ := VersionLabel(slices.Index(p.proposal, false), p.proposal, true)
		heading = fmt.Sprintf("Version %d of %d (%s)", number, newest, label)
	}
	return Title.Render(heading) + "\n\n" + item.RenderDetail(p.width)
}

// versionCount returns the count of the versions of a history and of its proposals, such as "2 versions, 1 proposal".
func versionCount(proposal []bool) string {
	proposals := 0
	for _, other := range proposal {
		if other {
			proposals++
		}
	}
	text := countText(len(proposal)-proposals, "version")
	if proposals > 0 {
		text += ", " + countText(proposals, "proposal")
	}
	return text
}

// countText returns a count with its noun, in the plural for each count but one.
func countText(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// VersionLabel returns the number and the label of row index of a history from the latest row to the first version: a proposal has no number and the label proposal, and only the versions take a number.
func VersionLabel(index int, proposal []bool, hasEditOf bool) (int, string) {
	if proposal[index] {
		return 0, "proposal"
	}
	number := 0
	for _, other := range proposal[index:] {
		if !other {
			number++
		}
	}
	switch {
	case !slices.Contains(proposal[:index], false):
		return number, "current"
	case index == len(proposal)-1 && !hasEditOf:
		return number, "original"
	}
	return number, fmt.Sprintf("v%d", number)
}

// VersionHeading returns the heading of a row of a history: "Version <number> (<label>)", or "Proposal" for a row with no number.
func VersionHeading(number int, label string) string {
	if number == 0 {
		return "Proposal"
	}
	return fmt.Sprintf("Version %d (%s)", number, label)
}
