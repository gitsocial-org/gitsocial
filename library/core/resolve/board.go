// board.go - The framework presets, the board of a pm config, the column of an issue on a board and its lanes (GITPM.md, the board)
package resolve

import (
	"cmp"
	"slices"
	"strings"
)

// LabelConfig is the values a label scope of a framework takes.
type LabelConfig struct {
	Values  []string `json:"values"`
	Default string   `json:"default,omitempty"`
	Single  bool     `json:"single,omitempty"`
}

// Column is one column of a board: its name, its filter and its WIP limit, nil for none.
type Column struct {
	Name   string `json:"name"`
	Filter string `json:"filter"`
	WIP    *int   `json:"wip,omitempty"`
}

// FrameworkBoard is the board of a framework.
type FrameworkBoard struct {
	Scope   string   `json:"scope"`
	Columns []Column `json:"columns"`
}

// Framework is a pm workflow preset: its label scopes, its board and the features it has.
type Framework struct {
	Name          string                 `json:"name"`
	Description   string                 `json:"description"`
	Labels        map[string]LabelConfig `json:"labels"`
	Board         FrameworkBoard         `json:"board"`
	HasMilestones bool                   `json:"hasMilestones"`
	HasSprints    bool                   `json:"hasSprints"`
}

// Board is a board of a pm config: a custom board, the board of a framework or the default board.
type Board struct {
	ID              string   `json:"id,omitempty"`
	Name            string   `json:"name,omitempty"`
	Columns         []Column `json:"columns,omitempty"`
	DefaultSwimlane string   `json:"defaultSwimlane,omitempty"`
}

// wip returns a WIP limit.
func wip(n int) *int { return &n }

// Frameworks returns the framework presets: minimal, kanban and scrum.
func Frameworks() []Framework {
	priority := LabelConfig{Values: []string{"critical", "high", "medium", "low"}, Single: true}
	return []Framework{
		{Name: "minimal", Description: "Quick capture, no process overhead", Labels: map[string]LabelConfig{},
			Board: FrameworkBoard{Scope: "status", Columns: []Column{{Name: "Open", Filter: "state:open"}, {Name: "Closed", Filter: "state:closed"}}}},
		{Name: "kanban", Description: "Flow-based with status columns", HasMilestones: true,
			Labels: map[string]LabelConfig{
				"status":   {Values: []string{"in-progress", "review", "done"}, Single: true},
				"priority": priority,
				"kind":     {Values: []string{"bug", "feature", "task", "chore"}, Single: true},
			},
			Board: FrameworkBoard{Scope: "status", Columns: []Column{
				{Name: "Backlog", Filter: "state:open"},
				{Name: "In Progress", Filter: "status:in-progress", WIP: wip(3)},
				{Name: "Review", Filter: "status:review", WIP: wip(3)},
				{Name: "Done", Filter: "state:closed"},
			}}},
		{Name: "scrum", Description: "Sprint-based with story points", HasMilestones: true, HasSprints: true,
			Labels: map[string]LabelConfig{
				"status":   {Values: []string{"sprint-backlog", "in-progress", "review"}, Single: true},
				"priority": priority,
				"kind":     {Values: []string{"story", "bug", "task", "spike"}, Single: true},
				"points":   {Values: []string{"1", "2", "3", "5", "8", "13"}, Single: true},
			},
			Board: FrameworkBoard{Scope: "status", Columns: []Column{
				{Name: "Backlog", Filter: "state:open"},
				{Name: "Sprint", Filter: "status:sprint-backlog"},
				{Name: "In Progress", Filter: "status:in-progress"},
				{Name: "Review", Filter: "status:review"},
				{Name: "Done", Filter: "state:closed"},
			}}},
	}
}

// frameworkNamed returns the preset of a name; ok is false for an unknown name.
func frameworkNamed(name string) (Framework, bool) {
	all := Frameworks()
	if i := slices.IndexFunc(all, func(f Framework) bool { return f.Name == name }); i >= 0 {
		return all[i], true
	}
	return Framework{}, false
}

// ResolveBoard returns the board of a pm config: the custom board of boardID, else the first custom board, else the board of the framework named <framework> Board, else the default board, named Board with the columns of minimal.
func ResolveBoard(framework string, boards []Board, boardID string) Board {
	if boardID != "" {
		if i := slices.IndexFunc(boards, func(b Board) bool { return b.ID == boardID }); i >= 0 {
			return boards[i]
		}
	}
	if len(boards) > 0 {
		return boards[0]
	}
	if fw, ok := frameworkNamed(framework); ok {
		return Board{ID: fw.Name, Name: fw.Name + " Board", Columns: fw.Board.Columns}
	}
	minimal, _ := frameworkNamed("minimal")
	return Board{ID: "default", Name: "Board", Columns: minimal.Board.Columns}
}

// matchesFilter reports whether an issue matches a column filter: any of its comma-separated scope:value parts; state:value matches the state, an absent state reading as open, and any other part a label of that scope and value.
func matchesFilter(fields map[string]string, filter string) bool {
	for _, part := range strings.Split(filter, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok {
			continue
		}
		if key == "state" {
			if ItemState(fields["state"]) == value {
				return true
			}
			continue
		}
		for _, label := range Labels(fields["labels"]) {
			scope, rest := "", label
			if idx := strings.Index(label, "/"); idx > 0 {
				scope, rest = label[:idx], label[idx+1:]
			}
			if scope == key && rest == value {
				return true
			}
		}
	}
	return false
}

// BoardColumn returns the column of an issue on a board of filters: the first column whose filter matches and does not start with state:, else the first column whose filter matches, else the first column; -1 for a board with no columns.
func BoardColumn(fields map[string]string, filters []string) int {
	stateMatch := -1
	for i, filter := range filters {
		if !matchesFilter(fields, filter) {
			continue
		}
		if !strings.HasPrefix(filter, "state:") {
			return i
		}
		if stateMatch < 0 {
			stateMatch = i
		}
	}
	if stateMatch < 0 && len(filters) > 0 {
		return 0
	}
	return stateMatch
}

// SwimlaneFields returns the fields a board groups its lanes by, "" for no lanes first.
func SwimlaneFields() []string {
	return []string{"", "priority", "kind", "assignees", "author"}
}

// LaneValue returns the lane of an issue for a lane field: the key of its first assignee (PersonKey), the name of its display author else the email, or the value of its first label of the scope priority or kind; "" for none.
func LaneValue(fields map[string]string, author Author, field string) string {
	switch field {
	case "assignees":
		if assignees := Labels(fields["assignees"]); len(assignees) > 0 {
			return PersonKey(assignees[0])
		}
	case "author":
		return cmp.Or(author.Name, author.Email)
	case "priority", "kind":
		value, _ := LabelValue(fields["labels"], field)
		return value
	}
	return ""
}

// LaneOrder returns the lanes of a lane field for a set of lane values: for priority and kind the known values that are present in their order, else none; then each other present value in sort order, and the lane "" last when present.
func LaneOrder(values []string, field string) []string {
	out := []string{}
	if field == "" {
		return out
	}
	known := map[string][]string{"priority": {"critical", "high", "medium", "low"}, "kind": {"bug", "feature", "task", "story", "spike", "chore"}}[field]
	for _, v := range known {
		if slices.Contains(values, v) {
			out = append(out, v)
		}
	}
	var extra []string
	for _, v := range values {
		if v != "" && !slices.Contains(known, v) && !slices.Contains(extra, v) {
			extra = append(extra, v)
		}
	}
	slices.Sort(extra)
	out = append(out, extra...)
	if slices.Contains(values, "") {
		out = append(out, "")
	}
	return out
}
