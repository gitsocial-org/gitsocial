// state_default_gate_test.go - The gates that hold the default state of an item to resolve.ItemState and the open sprint states to pm.SprintListStates
package gitmsg

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	sqlOpenDefault = regexp.MustCompile(`(?is)` + strings.Join([]string{
		`\b(COALESCE|IFNULL)\s*\((?:[^()]|\([^()]*\))*?\bstate\b(?:[^()]|\([^()]*\))*,\s*'open'\s*\)`,
		`\b(COALESCE|IFNULL)\s*\(\s*\w+\s*\([^()]*\bstate\b[^()]*\)\s*,\s*'open'\s*\)`,
		`\bTHEN\s+'open'\s+END\b`,
		`\bWHEN\s+[\w.]*\bstate\s+(IS\s+NULL|=\s*'')\s+THEN\s+'open'`,
		`\bCASE\s+WHEN\s[^;]*?\bstate\b[^;]*?\bELSE\s+'open'`,
		`\biif\s*\([^,]*\bstate\b[^,]*,\s*'open'`,
		`\bstate\s*(=|\bIN\b)[^()]*?\(?[^()]*'open'[^()]*\)?\s+OR\s+[\w.]*\bstate\s+IS\s+NULL`,
		`\bstate\s+IS\s+NULL\s+OR\s+[\w.]*\bstate\s*(=|\bIN\b)[^()]*'open'`,
	}, "|"))
	sqlStateIsNull = regexp.MustCompile(`(?i)((^|[^\w])state\s+|\b(OR|AND|WHERE|WHEN)\s{2,})IS\s+NULL\b`)
)

// stateDefaultAllowed holds each function that states the open default itself for a reason that stays, with the reason.
func stateDefaultAllowed() map[string]string {
	return map[string]string{
		"library/extensions/pm.buildIssueContentWithEdits": "the state that a new issue gets when the caller gives none, not the reading of an absent field",
		"library/extensions/pm.MilestoneMessage":           "the state that a new milestone gets when the caller gives none, not the reading of an absent field",
		"library/core/cache.StateIn":                       "review_items.state is NULL for an absent state, so the open filter of the review readers also takes NULL",
		"library/core/search.buildResolvedStateExpr":       "review_items.state is NULL for an absent state, so the search reads a pull request with no state as open",
	}
}

// stateOpenNames returns the name of each constant of the files whose value is the text open.
func stateOpenNames(files []gateFile) map[string]bool {
	names := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, value := range spec.Values {
					if text, ok := stringLit(value); ok && text == "open" && i < len(spec.Names) {
						names[spec.Names[i].Name] = true
					}
				}
			}
			return true
		})
	}
	return names
}

// isOpenState reports whether an expression is the text open, a constant of it, or a conversion of one.
func isOpenState(expr ast.Expr, constants map[string]bool) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		text, ok := stringLit(e)
		return ok && text == "open"
	case *ast.Ident:
		return constants[e.Name]
	case *ast.SelectorExpr:
		return constants[e.Sel.Name]
	case *ast.CallExpr:
		return len(e.Args) == 1 && isOpenState(e.Args[0], constants)
	}
	return false
}

// namesAState reports whether an expression names a state and no filter: its text has the word state, and neither filter nor flag.
func namesAState(expr ast.Expr) bool {
	text := strings.ToLower(types.ExprString(expr))
	return strings.Contains(text, "state") && !strings.Contains(text, "filter") && !strings.Contains(text, "flag")
}

// emptyTested returns the value of x == "", x != "", len(x) == 0 or len(x) != 0, nil for another test; empty is true for the test of an empty value.
func emptyTested(cond ast.Expr) (x ast.Expr, empty bool) {
	b, ok := ast.Unparen(cond).(*ast.BinaryExpr)
	if !ok || b.Op != token.EQL && b.Op != token.NEQ {
		return nil, false
	}
	for _, pair := range [][2]ast.Expr{{b.X, b.Y}, {b.Y, b.X}} {
		if isEmptyText(pair[1]) {
			return pair[0], b.Op == token.EQL
		}
		if call, ok := pair[0].(*ast.CallExpr); ok && len(call.Args) == 1 && types.ExprString(call.Fun) == "len" && types.ExprString(pair[1]) == "0" {
			return call.Args[0], b.Op == token.EQL
		}
	}
	return nil, false
}

// givesOpen reports whether a statement assigns or returns open.
func givesOpen(stmt ast.Stmt, constants map[string]bool) bool {
	var values []ast.Expr
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		values = s.Rhs
	case *ast.ReturnStmt:
		values = s.Results
	}
	return slices.ContainsFunc(values, func(x ast.Expr) bool { return isOpenState(x, constants) })
}

// earlyReturnOpen reports whether a block has an if x != "" that returns x, then a return of open, for a value that names a state.
func earlyReturnOpen(block *ast.BlockStmt, constants map[string]bool) bool {
	for i := 0; i+1 < len(block.List); i++ {
		ifStmt, ok := block.List[i].(*ast.IfStmt)
		if !ok || ifStmt.Else != nil || !givesOpen(block.List[i+1], constants) {
			continue
		}
		x, empty := emptyTested(ifStmt.Cond)
		if x != nil && !empty && namesAState(x) && slices.ContainsFunc(ifStmt.Body.List, func(stmt ast.Stmt) bool {
			ret, ok := stmt.(*ast.ReturnStmt)
			return ok && slices.ContainsFunc(ret.Results, func(r ast.Expr) bool { return types.ExprString(r) == types.ExprString(x) })
		}) {
			return true
		}
	}
	return false
}

// absentOrOpen reports whether an expression is x != "" && x != open, or x == "" || x == open, in either order, for a value that names a state.
func absentOrOpen(b *ast.BinaryExpr, constants map[string]bool) bool {
	if b.Op != token.LAND && b.Op != token.LOR {
		return false
	}
	cmpOp := map[token.Token]token.Token{token.LAND: token.NEQ, token.LOR: token.EQL}[b.Op]
	operand := func(x ast.Expr, open bool) ast.Expr {
		c, ok := ast.Unparen(x).(*ast.BinaryExpr)
		if !ok || c.Op != cmpOp {
			return nil
		}
		for _, pair := range [][2]ast.Expr{{c.X, c.Y}, {c.Y, c.X}} {
			if open && isOpenState(pair[1], constants) || !open && isEmptyText(pair[1]) {
				return pair[0]
			}
		}
		return nil
	}
	for _, pair := range [][2]ast.Expr{{b.X, b.Y}, {b.Y, b.X}} {
		if empty, open := operand(pair[0], false), operand(pair[1], true); empty != nil && open != nil && types.ExprString(empty) == types.ExprString(open) && namesAState(empty) {
			return true
		}
	}
	return false
}

// stateDefaultStatements returns the owner of each place of one parsed file that states the open default of a value that names a state: a cmp.Or whose last argument is open, an if on an empty value that assigns or returns open, an early return of a value that is not empty before a return of open, a test of a value against the empty text and open, an SQL text that gives 'open' for an absent state column, or a function with the text open and an SQL IS NULL of a state column or of a column that the text joins.
func stateDefaultStatements(f gateFile, constants map[string]bool) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + ".package-level"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			owner = f.pkg + "." + funcName(fn, f.name)
		}
		isNull, open := false, false
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if isPkgCall(f, n, "cmp", "Or") && len(n.Args) > 1 && isOpenState(n.Args[len(n.Args)-1], constants) && slices.ContainsFunc(n.Args[:len(n.Args)-1], namesAState) {
					out = append(out, owner)
				}
			case *ast.IfStmt:
				if x, empty := emptyTested(n.Cond); x != nil && empty && namesAState(x) && slices.ContainsFunc(n.Body.List, func(stmt ast.Stmt) bool { return givesOpen(stmt, constants) }) {
					out = append(out, owner)
				}
			case *ast.BlockStmt:
				if earlyReturnOpen(n, constants) {
					out = append(out, owner)
				}
			case *ast.BinaryExpr:
				if absentOrOpen(n, constants) {
					out = append(out, owner)
				}
				if text, ok := concatText(n); ok {
					if sqlOpenDefault.MatchString(text) {
						out = append(out, owner)
					}
					isNull = isNull || sqlStateIsNull.MatchString(text)
					return false
				}
			case *ast.BasicLit:
				if text, ok := stringLit(n); ok {
					if sqlOpenDefault.MatchString(text) {
						out = append(out, owner)
					}
					isNull = isNull || sqlStateIsNull.MatchString(text)
					open = open || text == "open"
				}
			}
			return true
		})
		if isNull && open {
			out = append(out, owner)
		}
	}
	return slices.Compact(out)
}

// TestLibrary_oneStateDefault: outside core/resolve and stateDefaultAllowed, no place of the non-test Go source of the library or the CLI states that an absent state is open: resolve.ItemState gives the state of an item.
func TestLibrary_oneStateDefault(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	constants := stateOpenNames(files)
	used := map[string]bool{}
	for _, f := range files {
		if f.pkg == resolvePkg {
			continue
		}
		for _, owner := range stateDefaultStatements(f, constants) {
			if _, ok := stateDefaultAllowed()[owner]; ok {
				used[owner] = true
				continue
			}
			t.Errorf("%s, in %s, states the default state of an item itself: read it with resolve.ItemState", owner, f.name)
		}
	}
	for owner := range stateDefaultAllowed() {
		if !used[owner] {
			t.Errorf("an entry of stateDefaultAllowed is not in the code, remove it: %s", owner)
		}
	}
}

// TestLibrary_oneStateDefault_samples: stateDefaultStatements refuses each sample default of a state and accepts each read through resolve, each default of a filter, a flag or a value that is no state, and each SQL text that maps a state or tests another column.
func TestLibrary_oneStateDefault_samples(t *testing.T) {
	constants := map[string]bool{"StateOpen": true, "PRStateOpen": true}
	check := func(body string) int {
		f := sampleGateFile(t, "library/extensions/sample", "package sample\nfunc sample(state, stateFilter, flagState string, n int, item struct{ State string }, m map[string]string) string {\n"+body+"\nreturn state\n}\n")
		return len(stateDefaultStatements(f, constants))
	}
	for _, body := range []string{
		`state = cmp.Or(state, "open")`,
		`state = cmp.Or(state, string(review.PRStateOpen))`,
		`if state == "" { state = StateOpen }`,
		`if item.State == "" { item.State = "open" }`,
		`if len(state) == 0 { state = "open" }`,
		`if state != "" { return state }; return "open"`,
		`if state != "" && state != review.PRStateOpen { n++ }`,
		`if state == "" || "open" == state { n++ }`,
		`q := "SELECT COALESCE(ri.state, 'open') FROM review_items ri"; state = q`,
		`q := "SELECT COALESCE(NULLIF(ri.state, ''), 'open') FROM review_items ri"; state = q`,
		`q := "SELECT IFNULL(state, 'open') FROM pm_items"; state = q`,
		`q := "CASE WHEN ri.type = 'pull-request' THEN 'open' END"; state = q`,
		`q := "SELECT CASE WHEN state IS NULL THEN 'open' ELSE state END FROM pm_items"; state = q`,
		`q := "SELECT CASE WHEN ri.state IS NOT NULL THEN ri.state ELSE 'open' END FROM review_items ri"; state = q`,
		`q := "SELECT iif(ri.state IS NULL, 'open', ri.state) FROM review_items ri"; state = q`,
		`q := "SELECT 1 FROM review_items ri WHERE ri.state = 'open' OR ri.state IS NULL"; state = q`,
		`q := "SELECT 1 FROM review_items ri WHERE (ri.state IN ('open') OR ri.state IS NULL)"; state = q`,
		`q := "x.state IN (?) OR " + state + " IS NULL"; if n > 0 { state = "open" }; state = q`,
	} {
		if check(body) != 1 {
			t.Errorf("stateDefaultStatements does not refuse %q", body)
		}
	}
	for _, body := range []string{
		`state = resolve.ItemState(state)`,
		`if resolve.ItemState(state) != "open" { n++ }`,
		`if state != "" { n++ }`,
		`filter := cmp.Or(flagState, "open"); n += len(filter)`,
		`if stateFilter == "" { stateFilter = "open" }; n += len(stateFilter)`,
		`if stateFilter != "" && stateFilter != "open" { return "unknown filter" }`,
		`mode := cmp.Or(m["door"], "open"); n += len(mode)`,
		`if m["flag"] == "" { return "open" }`,
		`q := "SELECT COALESCE(state, '') FROM review_items WHERE state = 'open'"; state = q`,
		`q := "SELECT 1 WHERE x IS NULL"; state = q`,
		`q := "SELECT 1 WHERE stale_since IS NULL"; if state == "open" { n++ }; state = q`,
		`q := "SELECT 1 FROM core_commits WHERE resolved_state IS NULL"; if state == "open" { n++ }; state = q`,
		`q := "SELECT 1 FROM review_items WHERE review_state IS NULL AND type = 'feedback'"; n += len(m["open"]); state = q`,
		`q := "SELECT COALESCE(SUM(state = 'open'), 0), COALESCE(MAX(x), 'open') FROM pm_items"; state = q`,
		`q := "SELECT CASE WHEN state = 'planned' THEN 'open' ELSE state END FROM pm_items"; state = q`,
	} {
		if n := check(body); n != 0 {
			t.Errorf("stateDefaultStatements refuses the correct form %q", body)
		}
	}
}

// stringConstants returns the value of each string constant of the files by its name.
func stringConstants(files []gateFile) map[string]string {
	values := map[string]string{}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, value := range spec.Values {
					if text, ok := stringLit(value); ok && i < len(spec.Names) {
						values[spec.Names[i].Name] = text
					}
				}
			}
			return true
		})
	}
	return values
}

// constText returns the text of a string literal, of a string constant or of a conversion of one.
func constText(expr ast.Expr, constants map[string]string) (string, bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		return stringLit(e)
	case *ast.Ident:
		text, ok := constants[e.Name]
		return text, ok
	case *ast.SelectorExpr:
		text, ok := constants[e.Sel.Name]
		return text, ok
	case *ast.CallExpr:
		if len(e.Args) == 1 {
			return constText(e.Args[0], constants)
		}
	}
	return "", false
}

// sprintOpenSets returns the owner of each string list of one parsed file that has planned and active and no other state than open.
func sprintOpenSets(f gateFile, constants map[string]string) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + ".package-level"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			owner = f.pkg + "." + funcName(fn, f.name)
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			list, ok := n.(*ast.CompositeLit)
			if !ok || types.ExprString(list.Type) != "[]string" {
				return true
			}
			texts := map[string]bool{}
			for _, elt := range list.Elts {
				text, ok := constText(elt, constants)
				if !ok || text != "planned" && text != "active" && text != "open" {
					return true
				}
				texts[text] = true
			}
			if texts["planned"] && texts["active"] {
				out = append(out, owner)
			}
			return true
		})
	}
	return slices.Compact(out)
}

// TestLibrary_oneSprintOpenSet: outside extensions/pm and core/resolve, no non-test Go file of the library or the CLI has a string list of planned and active with no other state than open: pm.SprintListStates gives the states of a list of open sprints.
func TestLibrary_oneSprintOpenSet(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	constants := stringConstants(files)
	for _, f := range files {
		if f.pkg == resolvePkg || f.pkg == "library/extensions/pm" {
			continue
		}
		for _, owner := range sprintOpenSets(f, constants) {
			t.Errorf("%s, in %s, states the open states of a sprint itself: call pm.SprintListStates", owner, f.name)
		}
	}
}

// TestLibrary_oneSprintOpenSet_samples: sprintOpenSets refuses each hand set of the open sprint states and accepts each list with another state.
func TestLibrary_oneSprintOpenSet_samples(t *testing.T) {
	constants := map[string]string{"SprintStatePlanned": "planned", "SprintStateActive": "active", "SprintStateCompleted": "completed", "StateOpen": "open"}
	check := func(body string) int {
		f := sampleGateFile(t, "library/tui/sample", "package sample\nfunc sample(states []string) []string {\n"+body+"\nreturn states\n}\n")
		return len(sprintOpenSets(f, constants))
	}
	for _, body := range []string{
		`states = []string{"planned", "active"}`,
		`states = []string{string(pm.SprintStatePlanned), string(pm.SprintStateActive)}`,
		`states = []string{"active", "planned", string(pm.StateOpen)}`,
	} {
		if check(body) != 1 {
			t.Errorf("sprintOpenSets does not refuse %q", body)
		}
	}
	for _, body := range []string{
		`states = pm.SprintListStates(false)`,
		`states = []string{"planned"}`,
		`states = []string{string(pm.SprintStatePlanned), string(pm.SprintStateActive), string(pm.SprintStateCompleted)}`,
		`states = []string{"planned", "active", "all"}`,
	} {
		if n := check(body); n != 0 {
			t.Errorf("sprintOpenSets refuses the list %q", body)
		}
	}
}
