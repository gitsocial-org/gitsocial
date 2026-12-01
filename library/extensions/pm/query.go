// query.go - Query parsing for PM item filtering
package pm

import (
	"regexp"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// Filter represents a single filter condition.
type Filter struct {
	Field    string // state, assignees, due, milestone, or label scope
	Value    string // filter value
	Negate   bool   // true if prefixed with -
	IsLabel  bool   // true if this is a label filter (scope:value)
	Operator string // for date comparisons: eq, lt, gt, lte, gte
}

// Query represents a parsed filter query.
type Query struct {
	Filters    []Filter
	TextSearch string // free text search
	SortField  string // priority, created, updated, due
	SortOrder  string // asc, desc
}

// knownFields are fields that map directly to database columns.
var knownFields = map[string]bool{
	"state":     true,
	"assignees": true,
	"due":       true,
	"milestone": true,
	"parent":    true,
	"root":      true,
}

// ParseQuery parses a filter string into a Query struct; a relative due word takes the UTC date of the workspace value.
func ParseQuery(ws gitmsg.Workspace, input string) Query {
	q := Query{
		SortField: "created",
		SortOrder: "desc",
	}
	if strings.TrimSpace(input) == "" {
		return q
	}

	// Extract quoted text search first
	textSearchRe := regexp.MustCompile(`"([^"]*)"`)
	if matches := textSearchRe.FindStringSubmatch(input); len(matches) > 1 {
		q.TextSearch = matches[1]
		input = textSearchRe.ReplaceAllString(input, "")
	}

	// Split remaining input by whitespace
	tokens := strings.Fields(input)
	for _, token := range tokens {
		// Skip OR for now (treat as implicit AND)
		if strings.ToUpper(token) == "OR" {
			continue
		}

		filter := parseFilterToken(ws, token)
		if filter != nil {
			q.Filters = append(q.Filters, *filter)
		}
	}

	return q
}

// parseFilterToken parses a single filter token like "state:open" or "-kind:chore".
func parseFilterToken(ws gitmsg.Workspace, token string) *Filter {
	negate := false
	if strings.HasPrefix(token, "-") {
		negate = true
		token = token[1:]
	}

	idx := strings.Index(token, ":")
	if idx < 0 {
		return nil // Not a filter token
	}

	field := token[:idx]
	value := token[idx+1:]
	if field == "" || value == "" {
		return nil
	}

	filter := &Filter{
		Field:  field,
		Value:  value,
		Negate: negate,
	}

	// Check if it's a known field or a label
	if !knownFields[field] {
		filter.IsLabel = true
	}

	// Parse date operators for due field
	if field == "due" {
		filter.Operator, filter.Value = parseDateValue(ws, value)
	}

	return filter
}

// parseDateValue handles special date values like "today", "overdue", "week", "7d", with the UTC date of the workspace value.
func parseDateValue(ws gitmsg.Workspace, value string) (operator, resolved string) {
	day, _ := time.Parse(time.DateOnly, ws.Today) // a value with no date gives the zero day
	switch value {
	case "today":
		return "eq", ws.Today
	case "overdue":
		return "lt", ws.Today
	case "week":
		return "lte", day.AddDate(0, 0, 7).Format(time.DateOnly)
	default:
		if strings.HasSuffix(value, "d") {
			if days := parseInt(strings.TrimSuffix(value, "d")); days > 0 {
				return "lte", day.AddDate(0, 0, days).Format(time.DateOnly)
			}
		}
		return "eq", value
	}
}

// parseInt parses a string to int, returns 0 on error.
func parseInt(s string) int {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// BuildWhereClause converts filters to SQL WHERE conditions.
func (q *Query) BuildWhereClause() (where string, args []interface{}) {
	var conditions []string

	for _, f := range q.Filters {
		cond, condArgs := f.toSQLCondition()
		if cond != "" {
			conditions = append(conditions, cond)
			args = append(args, condArgs...)
		}
	}

	// Text search on message content
	if q.TextSearch != "" {
		conditions = append(conditions, `v.resolved_message LIKE ? ESCAPE '\'`)
		args = append(args, "%"+cache.EscapeLike(q.TextSearch)+"%")
	}

	if len(conditions) == 0 {
		return "", nil
	}

	return strings.Join(conditions, " AND "), args
}

// toSQLCondition converts a single filter to SQL.
func (f *Filter) toSQLCondition() (string, []interface{}) {
	if f.IsLabel {
		// Label filter: check if labels field contains scope/value
		label := cache.EscapeLike(f.Field + "/" + f.Value)
		if f.Negate {
			return `(v.labels IS NULL OR v.labels NOT LIKE ? ESCAPE '\')`, []interface{}{"%" + label + "%"}
		}
		return `v.labels LIKE ? ESCAPE '\'`, []interface{}{"%" + label + "%"}
	}

	// Field filter
	col := fieldToColumn(f.Field)
	if col == "" {
		return "", nil
	}

	if f.Field == "due" {
		return f.dueSQLCondition(col)
	}

	// A canceled state matches each spelling by the prefix cancel (resolve.IsCanceled).
	if f.Field == "state" && resolve.IsCanceled(f.Value) {
		if f.Negate {
			return "substr(" + col + ", 1, 6) != 'cancel'", nil
		}
		return "substr(" + col + ", 1, 6) = 'cancel'", nil
	}

	// An assignees filter holds when each entry of its comma text is an assignee of the item, by the key of the person (resolve.PersonKey).
	if f.Field == "assignees" {
		entries := text.SplitCSV(f.Value)
		members := make([]string, len(entries))
		args := make([]interface{}, len(entries))
		for i, entry := range entries {
			members[i] = "EXISTS (SELECT 1 FROM pm_assignees pa WHERE pa.repo_url = v.repo_url AND pa.hash = v.hash AND pa.branch = v.branch AND LOWER(pa.email) = ?)"
			args[i] = resolve.PersonKey(entry)
		}
		cond := "0"
		if len(members) > 0 {
			cond = "(" + strings.Join(members, " AND ") + ")"
		}
		if f.Negate {
			cond = "NOT " + cond
		}
		return cond, args
	}

	if f.Negate {
		return col + " != ?", []interface{}{f.Value}
	}
	return col + " = ?", []interface{}{f.Value}
}

// dueSQLCondition handles date comparison operators.
func (f *Filter) dueSQLCondition(col string) (string, []interface{}) {
	op := "="
	switch f.Operator {
	case "lt":
		op = "<"
	case "gt":
		op = ">"
	case "lte":
		op = "<="
	case "gte":
		op = ">="
	}

	if f.Negate {
		// Flip the operator for negation
		switch op {
		case "=":
			op = "!="
		case "<":
			op = ">="
		case ">":
			op = "<="
		case "<=":
			op = ">"
		case ">=":
			op = "<"
		}
	}

	return col + " " + op + " ?", []interface{}{f.Value}
}

// fieldToColumn maps filter field names to SQL column names.
func fieldToColumn(field string) string {
	switch field {
	case "state":
		return "v.state"
	case "assignees":
		return "v.assignees"
	case "due":
		return "v.due"
	case "milestone":
		return "v.milestone_hash"
	case "parent":
		return "v.parent_hash"
	case "root":
		return "v.root_hash"
	default:
		return ""
	}
}

// BuildOrderClause returns SQL ORDER BY clause.
func (q *Query) BuildOrderClause() string {
	col := "v.timestamp"
	switch q.SortField {
	case "created":
		col = "v.timestamp"
	case "updated":
		col = "v.timestamp"
	case "due":
		col = "v.due"
	case "priority":
		// Sort by priority label value
		col = "CASE " +
			"WHEN v.labels LIKE '%priority/critical%' THEN 1 " +
			"WHEN v.labels LIKE '%priority/high%' THEN 2 " +
			"WHEN v.labels LIKE '%priority/medium%' THEN 3 " +
			"WHEN v.labels LIKE '%priority/low%' THEN 4 " +
			"ELSE 5 END"
	}

	order := "DESC"
	if q.SortOrder == "asc" {
		order = "ASC"
	}

	// For due date, put NULLs last
	if q.SortField == "due" {
		return "CASE WHEN " + col + " IS NULL THEN 1 ELSE 0 END, " + col + " " + order
	}

	return col + " " + order
}
