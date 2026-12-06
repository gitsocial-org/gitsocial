// view_board.go - Kanban board view for PM issues
package tuipm

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// Column widths: the default, the floor a narrow terminal cuts to, and a collapsed column.
const (
	preferredColWidth = 15
	minColWidth       = 4
	collapsedColWidth = 4
)

// boardView displays issues in a kanban board layout.
type boardView struct {
	workdir        string
	ws             gitmsg.Workspace // the value of the last load
	framework      string           // the pm framework of the last load
	width          int
	height         int
	board          pm.BoardView // filtered view used for rendering
	allBoard       pm.BoardView // unfiltered load result
	prefs          pm.UserPrefs
	loaded         bool
	assigneeFilter string // "" = all, "me" = my issues
	selectedCol    int
	selectedRow    int
	scrollOffset   int
	zonePrefix     string
	lastClickCol   int
	lastClickRow   int
}

// newBoardView creates a new board view.
func newBoardView(workdir string) *boardView {
	return &boardView{
		workdir:      workdir,
		zonePrefix:   zone.NewPrefix(),
		lastClickCol: -1,
		lastClickRow: -1,
	}
}

// SetSize sets the view dimensions.
func (v *boardView) SetSize(w, h int) {
	v.width = w
	v.height = h
}

// Activate loads the board data.
func (v *boardView) Activate(state *tuicore.State) tea.Cmd {
	return v.loadBoard()
}

// Refresh loads the board again and keeps the selection, the filter and the scroll.
func (v *boardView) Refresh(_ *tuicore.State) tea.Cmd {
	return v.loadBoard()
}

// loadBoard fetches the board and marks the issues whose commits are not pushed yet.
func (v *boardView) loadBoard() tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := pm.GetBoardView(ws)
		if !result.Success {
			return boardLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		branch := pm.PMBranch
		unpushed, _ := git.GetUnpushedCommits(workdir, branch)
		for ci := range result.Data.Columns {
			for ii := range result.Data.Columns[ci].Issues {
				ref := protocol.ParseRef(result.Data.Columns[ci].Issues[ii].ID)
				if _, ok := unpushed[ref.Value]; ok {
					result.Data.Columns[ci].Issues[ii].IsUnpushed = true
				}
			}
		}
		return boardLoadedMsg{Workspace: ws, Framework: pm.GetPMConfig(ws).Framework, Board: result.Data}
	}
}

// boardLoadedMsg signals that the board has been loaded.
type boardLoadedMsg struct {
	Workspace gitmsg.Workspace
	Framework string
	Board     pm.BoardView
	Err       error
}

// Update handles messages.
func (v *boardView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case boardLoadedMsg:
		if msg.Err == nil {
			v.ws, v.framework = msg.Workspace, msg.Framework
			v.allBoard = msg.Board
			v.loaded = true
			v.applyFilter()
			v.clampRow()
			v.adjustScroll()
		}
		return nil

	case issueCreatedMsg:
		if msg.Err == nil {
			return v.loadBoard()
		}
		return nil

	case columnMoveResultMsg:
		if msg.err != nil {
			state.SetMessage("Move failed: "+msg.err.Error(), tuicore.MessageTypeError)
			return nil
		}
		v.selectedCol = msg.destCol
		return v.loadBoard()

	case tea.KeyPressMsg:
		return v.handleKey(msg, state)
	case tea.MouseMsg:
		return v.handleMouse(msg)
	}
	return nil
}

// IsInputActive returns false — board doesn't capture text input directly.
func (v *boardView) IsInputActive() bool { return false }

// handleKey moves the selection, shifts an issue between columns and opens the issue under the cursor.
func (v *boardView) handleKey(msg tea.KeyPressMsg, _ *tuicore.State) tea.Cmd {
	if !v.loaded || len(v.board.Columns) == 0 {
		return nil
	}

	switch msg.String() {
	case "left":
		if v.selectedCol > 0 {
			v.selectedCol--
			v.clampRow()
			v.adjustScroll()
		}
	case "right":
		if v.selectedCol < len(v.board.Columns)-1 {
			v.selectedCol++
			v.clampRow()
			v.adjustScroll()
		}
	case "<":
		return v.moveIssue(v.selectedCol - 1)
	case ">":
		return v.moveIssue(v.selectedCol + 1)
	case "down":
		col := v.board.Columns[v.selectedCol]
		if v.selectedRow < len(col.Issues)-1 {
			v.selectedRow++
			v.adjustScroll()
		}
	case "up":
		if v.selectedRow > 0 {
			v.selectedRow--
			v.adjustScroll()
		}
	case "home":
		v.selectedRow = 0
		v.scrollOffset = 0
	case "end":
		if len(v.board.Columns) > 0 {
			col := v.board.Columns[v.selectedCol]
			if len(col.Issues) > 0 {
				v.selectedRow = len(col.Issues) - 1
				v.adjustScroll()
			}
		}
	case "enter":
		if v.selectedCol >= 0 && v.selectedCol < len(v.board.Columns) {
			col := v.board.Columns[v.selectedCol]
			if v.selectedRow >= 0 && v.selectedRow < len(col.Issues) {
				issueID := col.Issues[v.selectedRow].ID
				selectedRow := v.selectedRow
				colLen := len(col.Issues)
				return func() tea.Msg {
					return tuicore.NavigateMsg{
						Location:    tuicore.LocPMIssueDetail(issueID),
						Action:      tuicore.NavPush,
						SourcePath:  "/pm/board",
						SourceIndex: selectedRow,
						SourceTotal: colLen,
					}
				}
			}
		}
	case "r":
		return v.loadBoard()
	case "n":
		// Create - navigate to full issueForm
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocPMNewIssue,
				Action:   tuicore.NavPush,
			}
		}
	case "x":
		// Toggle column collapse
		if v.selectedCol >= 0 && v.selectedCol < len(v.board.Columns) {
			colName := v.board.Columns[v.selectedCol].Name
			v.prefs.ToggleColumnCollapsed(colName)
		}
		return nil
	case "K":
		return func() tea.Msg {
			return tuicore.NavigateMsg{
				Location: tuicore.LocForks,
				Action:   tuicore.NavPush,
			}
		}
	case "s":
		// Cycle swimlane grouping
		v.prefs.CycleSwimlaneField()
		return nil
	case "m":
		if v.assigneeFilter == "" {
			v.assigneeFilter = "me"
		} else {
			v.assigneeFilter = ""
		}
		v.applyFilter()
		return nil
	}
	return nil
}

// columnMoveResultMsg carries the outcome of a shift-arrow column move.
type columnMoveResultMsg struct {
	destCol int
	err     error
}

// moveIssue translates a one-column shift of the selected issue into a state
// or label edit, dispatched asynchronously. Returns nil when bounds
// are invalid; emits a result message with err set for filter or API failures.
func (v *boardView) moveIssue(destCol int) tea.Cmd {
	if destCol < 0 || destCol >= len(v.board.Columns) || destCol == v.selectedCol {
		return nil
	}
	if v.selectedCol < 0 || v.selectedCol >= len(v.board.Columns) {
		return nil
	}
	src := v.board.Columns[v.selectedCol]
	if v.selectedRow < 0 || v.selectedRow >= len(src.Issues) {
		return nil
	}
	issue := src.Issues[v.selectedRow]
	dst := v.board.Columns[destCol]
	opts, err := buildColumnMoveOpts(issue, src.Label, dst.Label)
	if err != nil {
		return func() tea.Msg { return columnMoveResultMsg{destCol: destCol, err: err} }
	}
	workdir := v.workdir
	issueID := issue.ID
	return func() tea.Msg {
		res := pm.UpdateIssue(gitmsg.ReadWorkspace(workdir), issueID, opts)
		if !res.Success {
			return columnMoveResultMsg{destCol: destCol, err: fmt.Errorf("%s", res.Error.Text())}
		}
		return columnMoveResultMsg{destCol: destCol}
	}
}

// parseColumnFilter extracts (field, value) from a simple "field:value" filter.
// Comma-OR or otherwise complex filters return ok=false — the move handler
// surfaces an error for those instead of guessing an edit.
func parseColumnFilter(filter string) (field, value string, ok bool) {
	filter = strings.TrimSpace(filter)
	if filter == "" || strings.Contains(filter, ",") {
		return "", "", false
	}
	idx := strings.Index(filter, ":")
	if idx < 0 {
		return "", "", false
	}
	field = strings.TrimSpace(filter[:idx])
	value = strings.TrimSpace(filter[idx+1:])
	if field == "" || value == "" {
		return "", "", false
	}
	return field, value, true
}

// buildColumnMoveOpts derives the UpdateIssueOptions needed to make `issue`
// match destFilter and stop matching sourceFilter. State-filter columns set
// State; label-filter columns add the label. The source's matching label is
// removed when it was label-based, otherwise the issue stays put because
// resolve.BoardColumn prefers label matches over state matches.
func buildColumnMoveOpts(issue pm.Issue, sourceFilter, destFilter string) (pm.UpdateIssueOptions, error) {
	destField, destValue, ok := parseColumnFilter(destFilter)
	if !ok {
		return pm.UpdateIssueOptions{}, fmt.Errorf("destination column filter must be field:value")
	}
	sourceField, sourceValue, sourceOK := parseColumnFilter(sourceFilter)

	var opts pm.UpdateIssueOptions
	labelsTouched := false
	newLabels := issue.Labels

	if sourceOK && sourceField != "state" {
		filtered := make([]pm.Label, 0, len(issue.Labels))
		for _, l := range issue.Labels {
			if l.Scope == sourceField && l.Value == sourceValue {
				continue
			}
			filtered = append(filtered, l)
		}
		if len(filtered) != len(issue.Labels) {
			newLabels = filtered
			labelsTouched = true
		}
	}

	if destField == "state" {
		s := pm.State(destValue)
		opts.State = &s
	} else {
		alreadyHas := false
		for _, l := range newLabels {
			if l.Scope == destField && l.Value == destValue {
				alreadyHas = true
				break
			}
		}
		if !alreadyHas {
			newLabels = append(newLabels, pm.Label{Scope: destField, Value: destValue})
			labelsTouched = true
		}
	}

	if labelsTouched {
		opts.Labels = &newLabels
	}
	return opts, nil
}

// applyFilter rebuilds v.board from v.allBoard based on the active filters.
// Currently only assigneeFilter ("me") is supported; column structure is preserved.
func (v *boardView) applyFilter() {
	if v.assigneeFilter == "" || v.ws.Email == "" {
		v.board = v.allBoard
		return
	}
	filtered := pm.BoardView{
		ID:      v.allBoard.ID,
		Name:    v.allBoard.Name,
		Columns: make([]pm.BoardColumn, len(v.allBoard.Columns)),
	}
	for i, col := range v.allBoard.Columns {
		var mine []pm.Issue
		for _, issue := range col.Issues {
			if isIssueMine(issue, v.ws.Email) {
				mine = append(mine, issue)
			}
		}
		filtered.Columns[i] = pm.BoardColumn{
			Name:   col.Name,
			Label:  col.Label,
			WIP:    col.WIP,
			Issues: mine,
		}
	}
	v.board = filtered
	// Clamp selection in case the active column shrank.
	if v.selectedCol >= 0 && v.selectedCol < len(v.board.Columns) {
		colLen := len(v.board.Columns[v.selectedCol].Issues)
		if v.selectedRow >= colLen {
			v.selectedRow = colLen - 1
			if v.selectedRow < 0 {
				v.selectedRow = 0
			}
		}
	}
}

// isIssueMine returns true if the issue is authored by or assigned to email.
func isIssueMine(issue pm.Issue, email string) bool {
	if resolve.SamePerson(issue.Author.Email, email) {
		return true
	}
	for _, a := range issue.Assignees {
		if resolve.SamePerson(a, email) {
			return true
		}
	}
	return false
}

// handleMouse scrolls on the wheel, selects a cell on a click and opens its issue on a second click.
func (v *boardView) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if !v.loaded || len(v.board.Columns) == 0 {
		return nil
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		m := msg.Mouse()
		if m.Button == tea.MouseWheelUp {
			if v.selectedRow > 0 {
				v.selectedRow--
				v.adjustScroll()
			}
		} else {
			if v.selectedCol < len(v.board.Columns) {
				col := v.board.Columns[v.selectedCol]
				if v.selectedRow < len(col.Issues)-1 {
					v.selectedRow++
					v.adjustScroll()
				}
			}
		}
		return nil
	case tea.MouseClickMsg:
		// Check header clicks
		for col := range v.board.Columns {
			zid := fmt.Sprintf("%sh%d", v.zonePrefix, col)
			if zone.Get(zid).InBounds(msg) {
				v.selectedCol = col
				v.clampRow()
				v.lastClickCol = -1
				v.lastClickRow = -1
				return nil
			}
		}
		// Check issue cell clicks
		for col := range v.board.Columns {
			for row := range v.board.Columns[col].Issues {
				zid := fmt.Sprintf("%s%d_%d", v.zonePrefix, col, row)
				if zone.Get(zid).InBounds(msg) {
					if v.lastClickCol == col && v.lastClickRow == row {
						// Second click on same cell — open detail
						v.lastClickCol = -1
						v.lastClickRow = -1
						issueID := v.board.Columns[col].Issues[row].ID
						return func() tea.Msg {
							return tuicore.NavigateMsg{
								Location: tuicore.LocPMIssueDetail(issueID),
								Action:   tuicore.NavPush,
							}
						}
					}
					v.selectedCol = col
					v.selectedRow = row
					v.lastClickCol = col
					v.lastClickRow = row
					v.adjustScroll()
					return nil
				}
			}
		}
	}
	return nil
}

// adjustScroll ensures the selected row is visible.
func (v *boardView) adjustScroll() {
	if v.selectedRow < v.scrollOffset {
		v.scrollOffset = v.selectedRow
	}
	visibleHeight := v.height - 1
	if visibleHeight < 1 {
		visibleHeight = 1
	}
	if v.selectedRow >= v.scrollOffset+visibleHeight {
		v.scrollOffset = v.selectedRow - visibleHeight + 1
	}
}

// clampRow pulls the selected column and row back inside the board.
func (v *boardView) clampRow() {
	if len(v.board.Columns) == 0 {
		return
	}
	if v.selectedCol >= len(v.board.Columns) {
		v.selectedCol = len(v.board.Columns) - 1
	}
	col := v.board.Columns[v.selectedCol]
	if v.selectedRow >= len(col.Issues) {
		v.selectedRow = len(col.Issues) - 1
	}
	if v.selectedRow < 0 {
		v.selectedRow = 0
	}
}

// Render renders the board view.
func (v *boardView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var content string
	if !v.loaded {
		content = "Loading board..."
	} else if len(v.board.Columns) == 0 {
		content = "No columns configured"
	} else {
		content = v.renderBoard(wrapper.ContentWidth(), wrapper.ContentHeight())
	}

	footer := tuicore.RenderFooter(state.Registry, tuicore.PMBoard, nil)
	return wrapper.Render(content, footer)
}

// renderBoard renders the kanban board content.
func (v *boardView) renderBoard(width, height int) string {
	colCount := len(v.board.Columns)
	// Count collapsed columns and calculate width for expanded ones
	collapsedCount := 0
	for _, col := range v.board.Columns {
		if v.prefs.IsColumnCollapsed(col.Name) {
			collapsedCount++
		}
	}
	expandedCount := colCount - collapsedCount
	// Width = total - separators - collapsed columns width
	separatorWidth := (colCount - 1) * 3
	collapsedWidth := collapsedCount * collapsedColWidth
	availableWidth := width - separatorWidth - collapsedWidth
	colWidth := preferredColWidth
	if expandedCount > 0 {
		colWidth = availableWidth / expandedCount
		if colWidth < minColWidth {
			colWidth = minColWidth
		}
	}

	var lines []string

	// Header row with swimlane indicator
	headers := make([]string, 0, len(v.board.Columns))
	for i, col := range v.board.Columns {
		count := len(col.Issues)
		isCollapsed := v.prefs.IsColumnCollapsed(col.Name)
		wip := col.WIP
		var header string
		collapseIndicator := ""
		if isCollapsed {
			collapseIndicator = "▸ "
		}
		if wip != nil {
			header = fmt.Sprintf(" %s%s (%d/%d)", collapseIndicator, col.Name, count, *wip)
		} else {
			header = fmt.Sprintf(" %s%s (%d)", collapseIndicator, col.Name, count)
		}
		thisColWidth := colWidth
		if isCollapsed {
			thisColWidth = collapsedColWidth
		}
		header = tuicore.TruncateToWidth(header, thisColWidth-2)
		style := lipgloss.NewStyle().Width(thisColWidth).Bold(i == v.selectedCol)
		if wip != nil && count > *wip {
			style = style.Foreground(tuicore.StatusError)
		}
		zid := fmt.Sprintf("%sh%d", v.zonePrefix, i)
		headers = append(headers, zone.Mark(zid, style.Render(header)))
	}
	lines = append(lines, strings.Join(headers, " │ "))

	// Swimlane indicator line
	if v.prefs.SwimlaneField != "" {
		indicator := fmt.Sprintf("─── grouped by %s ", v.prefs.SwimlaneField)
		indicator += strings.Repeat("─", width-len(indicator))
		lines = append(lines, tuicore.Dim.Render(indicator))
	} else {
		lines = append(lines, strings.Repeat("─", width))
	}

	// Issue rows (subtract header + separator)
	availableHeight := height - 2
	if availableHeight < 1 {
		availableHeight = 1
	}

	if v.prefs.SwimlaneField != "" {
		lines = append(lines, v.renderWithSwimlanes(colWidth, availableHeight, width)...)
	} else {
		lines = append(lines, v.renderWithoutSwimlanes(colWidth, availableHeight)...)
	}

	return strings.Join(lines, "\n")
}

// renderWithoutSwimlanes renders issues without swimlane grouping.
func (v *boardView) renderWithoutSwimlanes(colWidth, availableHeight int) []string {
	var lines []string
	for row := 0; row < availableHeight; row++ {
		dataRow := v.scrollOffset + row
		var cells []string
		for colIdx, col := range v.board.Columns {
			isCollapsed := v.prefs.IsColumnCollapsed(col.Name)
			thisColWidth := colWidth
			if isCollapsed {
				thisColWidth = collapsedColWidth
			}
			if isCollapsed {
				cells = append(cells, strings.Repeat(" ", thisColWidth))
			} else if dataRow < len(col.Issues) {
				issue := col.Issues[dataRow]
				zid := fmt.Sprintf("%s%d_%d", v.zonePrefix, colIdx, dataRow)
				cells = append(cells, zone.Mark(zid, v.renderIssueCell(issue, thisColWidth, colIdx == v.selectedCol && dataRow == v.selectedRow)))
			} else {
				cells = append(cells, strings.Repeat(" ", thisColWidth))
			}
		}
		lines = append(lines, strings.Join(cells, " │ "))
	}
	return lines
}

// renderWithSwimlanes renders issues grouped by swimlane field.
func (v *boardView) renderWithSwimlanes(colWidth, availableHeight, totalWidth int) []string {
	swimlanes := v.getSwimlaneOrder()
	grouped := v.groupIssuesBySwimlane(swimlanes)

	// Build per-column issue index maps: for each column, map issue hash to its
	// flat index within col.Issues so zone IDs and selection match keyboard nav.
	colIssueIndex := make([]map[string]int, len(v.board.Columns))
	for colIdx, col := range v.board.Columns {
		colIssueIndex[colIdx] = make(map[string]int, len(col.Issues))
		for i, issue := range col.Issues {
			colIssueIndex[colIdx][issue.ID] = i
		}
	}

	var lines []string
	rowCount := 0

	for _, lane := range swimlanes {
		if rowCount >= availableHeight {
			break
		}
		hasIssues := false
		for _, col := range v.board.Columns {
			if len(grouped[col.Name][lane]) > 0 {
				hasIssues = true
				break
			}
		}
		if !hasIssues {
			continue
		}

		header := fmt.Sprintf("─ ▾ %s ", laneText(lane, v.prefs.SwimlaneField, grouped, v.board.Columns))
		header += strings.Repeat("─", totalWidth-len(header))
		lines = append(lines, tuicore.Dim.Render(header))
		rowCount++

		maxInLane := 0
		for _, col := range v.board.Columns {
			if len(grouped[col.Name][lane]) > maxInLane {
				maxInLane = len(grouped[col.Name][lane])
			}
		}

		for laneRow := 0; laneRow < maxInLane && rowCount < availableHeight; laneRow++ {
			var cells []string
			for colIdx, col := range v.board.Columns {
				isColCollapsed := v.prefs.IsColumnCollapsed(col.Name)
				thisColWidth := colWidth
				if isColCollapsed {
					thisColWidth = collapsedColWidth
				}
				if isColCollapsed {
					cells = append(cells, strings.Repeat(" ", thisColWidth))
				} else if laneRow < len(grouped[col.Name][lane]) {
					issue := grouped[col.Name][lane][laneRow]
					flatIdx := colIssueIndex[colIdx][issue.ID]
					isSelected := colIdx == v.selectedCol && flatIdx == v.selectedRow
					zid := fmt.Sprintf("%s%d_%d", v.zonePrefix, colIdx, flatIdx)
					cells = append(cells, zone.Mark(zid, v.renderIssueCell(issue, thisColWidth, isSelected)))
				} else {
					cells = append(cells, strings.Repeat(" ", thisColWidth))
				}
			}
			lines = append(lines, strings.Join(cells, " │ "))
			rowCount++
		}
	}

	for rowCount < availableHeight {
		cells := make([]string, 0, len(v.board.Columns))
		for _, col := range v.board.Columns {
			isCollapsed := v.prefs.IsColumnCollapsed(col.Name)
			thisColWidth := colWidth
			if isCollapsed {
				thisColWidth = collapsedColWidth
			}
			cells = append(cells, strings.Repeat(" ", thisColWidth))
		}
		lines = append(lines, strings.Join(cells, " │ "))
		rowCount++
	}

	return lines
}

// renderIssueCell renders a single issue cell.
func (v *boardView) renderIssueCell(issue pm.Issue, width int, isSelected bool) string {
	stateIcon := protocol.TypeGlyph("issue", string(issue.State))
	cell := tuicore.TruncateToWidth(fmt.Sprintf(" %s %s", stateIcon, issue.Subject), width-2)
	style := lipgloss.NewStyle().Width(width)
	if isSelected {
		style = style.Reverse(true)
	}
	return style.Render(cell)
}

// laneText returns the text a lane shows: (none) for the lane none, the first assignee as it is written of the first issue of an assignee lane, else the lane.
func laneText(lane, field string, grouped map[string]map[string][]pm.Issue, columns []pm.BoardColumn) string {
	if lane == "" {
		return "(none)"
	}
	if field == "assignees" {
		for _, col := range columns {
			if issues := grouped[col.Name][lane]; len(issues) > 0 {
				if assignees := resolve.Labels(pm.IssueFields(issues[0])["assignees"]); len(assignees) > 0 {
					return assignees[0]
				}
			}
		}
	}
	return lane
}

// getSwimlaneOrder returns the lanes of the board through resolve.LaneOrder.
func (v *boardView) getSwimlaneOrder() []string {
	var values []string
	for _, col := range v.board.Columns {
		for _, issue := range col.Issues {
			values = append(values, v.getSwimlaneValue(issue))
		}
	}
	return resolve.LaneOrder(values, v.prefs.SwimlaneField)
}

// getSwimlaneValue returns the lane of an issue through resolve.LaneValue, its author the display author of resolve.DisplayAuthor.
func (v *boardView) getSwimlaneValue(issue pm.Issue) string {
	fields := map[string]string{}
	protocol.ApplyOrigin(fields, issue.Origin)
	author := resolve.DisplayAuthor(resolve.Entry{Author: issue.Author.Name, Email: issue.Author.Email, Fields: fields})
	return resolve.LaneValue(pm.IssueFields(issue), author, v.prefs.SwimlaneField)
}

// groupIssuesBySwimlane groups issues by swimlane value for each column.
func (v *boardView) groupIssuesBySwimlane(swimlanes []string) map[string]map[string][]pm.Issue {
	result := make(map[string]map[string][]pm.Issue)
	for _, col := range v.board.Columns {
		result[col.Name] = make(map[string][]pm.Issue)
		for _, lane := range swimlanes {
			result[col.Name][lane] = nil
		}
		for _, issue := range col.Issues {
			val := v.getSwimlaneValue(issue)
			result[col.Name][val] = append(result[col.Name][val], issue)
		}
	}
	return result
}

// Title returns the view title.
func (v *boardView) Title() string {
	framework := v.framework
	if framework == "" {
		framework = "minimal"
	}
	// Capitalize first letter
	framework = strings.ToUpper(framework[:1]) + framework[1:]
	title := "▦  Boards " + tuicore.Dim.Render("· "+framework)
	if v.assigneeFilter == "me" {
		title += " · Mine"
	}
	return title
}

// Bindings returns keybindings for this view.
func (v *boardView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "n", Label: "new", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "m", Label: "mine", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "x", Label: "collapse col", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "s", Label: "swimlanes", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "K", Label: "forks", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "r", Label: "refresh", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "up", Label: "up", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "down", Label: "down", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "left", Label: "prev col", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "right", Label: "next col", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "</>", Label: "move", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "home", Label: "first", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "end", Label: "last", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.PMBoard}, Handler: push},
	}
}

// GetItemAt returns the issue ID at the given index in the selected column.
func (v *boardView) GetItemAt(index int) (string, bool) {
	if v.selectedCol >= 0 && v.selectedCol < len(v.board.Columns) {
		col := v.board.Columns[v.selectedCol]
		if index >= 0 && index < len(col.Issues) {
			return col.Issues[index].ID, true
		}
	}
	return "", false
}

// GetItemCount returns the number of issues in the selected column.
func (v *boardView) GetItemCount() int {
	if v.selectedCol >= 0 && v.selectedCol < len(v.board.Columns) {
		return len(v.board.Columns[v.selectedCol].Issues)
	}
	return 0
}
