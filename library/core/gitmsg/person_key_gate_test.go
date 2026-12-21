// person_key_gate_test.go - The gate that holds each comparison of two emails to the key of a person
package gitmsg

import (
	"flag"
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var updatePersonKeyTodo = flag.Bool("update-person-key", false, "write the list of the person key violations of today")

const (
	personKeyTodoFile = "testdata/person-key-todo.txt"
	resolvePkg        = "library/core/resolve"
	textPkg           = "library/core/text"
)

// It does not see a comparison through a name whose last part does not say email and that is not a local assigned from one, a call of two levels around an email, a sort or a switch on an email, an SQL text with no upper-case keyword, SQL that a function builds from parts, or the JavaScript files.

// TestLibrary_personKey: each comparison, map index, slices search or case change of an email outside core/resolve, each call of text.InCSV and each SQL comparison, group or count of an email column with no LOWER( is on the sorted list or allowed with a reason, and each line of the list is a violation; -update-person-key writes the list.
func TestLibrary_personKey(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	used := map[string]bool{}
	var found []string
	for _, f := range files {
		found = append(found, personKeyViolations(f, used)...)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for key := range personKeyAllowed() {
		if !used[key] {
			t.Errorf("an entry of an allowed list is not in the code, remove it: %s", key)
		}
	}
	compareTodoList(t, personKeyTodoFile, found, *updatePersonKeyTodo)
}

// personKeyAllowed holds each violation, as rule, package, function and operand, that stays for a reason, with the reason.
func personKeyAllowed() map[string]string {
	const keyColumn = "the column is stored in the form of the key by its only writer"
	const bindingColumn = "the email column of core_verified_bindings is stored in the form of the key by its writers, storeBinding, storeDenial and writeDomainResult"
	const shownColumn = "the stored text of a column: the shown email is stored where its text differs from the actor email"
	return map[string]string{
		"1 library/core/cache.displayColumns != actor.Email":                               shownColumn,
		"1 library/core/cache.displayColumns != shown.Email":                               shownColumn,
		"1 library/core/notifications.ExtractMentions index email":                         "the stored form of a mention row: the mention pattern is ASCII, so the lower case is the key of a person",
		"1 library/core/notifications.ExtractMentions strings.ToLower m.Email":             "the stored form of a mention row: the mention pattern is ASCII, so the lower case is the key of a person",
		"3 library/core/identity.IsVerified email =":                                       bindingColumn,
		"3 library/core/identity.IsVerifiedCommit b.email =":                               bindingColumn,
		"3 library/core/identity.loadBindings email =":                                     bindingColumn,
		"3 library/core/identity.storeDenial email =":                                      bindingColumn,
		"3 library/core/identity.writeDomainResult email =":                                bindingColumn,
		"3 library/core/notifications.mentionProvider.GetNotifications m.email =":          keyColumn,
		"1 library/core/site.sitePageAuthorBit != email":                                   "a display: the title shows the email when the label is not that text",
		"1 library/extensions/social.matchesLogFilters strings.ToLower entry.Author.Email": "a text search: a part of the email, with no case",
		"1 library/import.RunAvatars index a.email":                                        "the memo key of an avatar author, which collectAvatarAuthors makes with resolve.PersonKey",
		"1 library/import.issueChanges != sortedCSV(item.Assignees)":                       "the change test of the stored text against the forge: a new spelling is a change to write",
		"1 library/import.prChanges != sortedCSV(item.Reviewers)":                          "the change test of the stored text against the forge: a new spelling is a change to write",
	}
}

// personNameParts holds the name parts, in lower case, that say that a value is an email of a person.
func personNameParts() []string {
	return []string{"email", "emails", "assignee", "assignees", "reviewer", "reviewers"}
}

// isPersonName reports if the last part of a name is one of the person name parts, in any case.
func isPersonName(name string) bool {
	parts := nameParts(name)
	return len(parts) > 0 && slices.Contains(personNameParts(), strings.ToLower(parts[len(parts)-1]))
}

// isPersonOperand reports if an expression is an identifier, a selector or a call whose last name is a person name.
func isPersonOperand(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return isPersonOperand(e.X)
	case *ast.Ident:
		return isPersonName(e.Name)
	case *ast.SelectorExpr:
		return isPersonName(e.Sel.Name)
	case *ast.CallExpr:
		return isPersonOperand(e.Fun)
	}
	return false
}

// wrapsPerson reports if an expression is a call, not of core/resolve or a builtin, that has a person operand as an argument.
func wrapsPerson(f gateFile, expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || isPkgCall(f, call, resolvePkg, "PersonKey", "SamePerson", "HasPerson") {
		return false
	}
	if id, ok := call.Fun.(*ast.Ident); ok && (id.Name == "len" || id.Name == "cap") {
		return false
	}
	return slices.ContainsFunc(call.Args, isPersonOperand)
}

// personLocals returns the name of each local of a function that is assigned from a person identifier or selector, or that ranges over one.
func personLocals(node ast.Node) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(node, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
			for i, lhs := range a.Lhs {
				id, ok := lhs.(*ast.Ident)
				if _, call := a.Rhs[i].(*ast.CallExpr); ok && !call && isPersonOperand(a.Rhs[i]) {
					out[id.Name] = true
				}
			}
		}
		if r, ok := n.(*ast.RangeStmt); ok && r.Value != nil && isPersonOperand(r.X) {
			if id, ok := r.Value.(*ast.Ident); ok {
				out[id.Name] = true
			}
		}
		return true
	})
	return out
}

// isEmptyText reports if an expression is the literal empty text or nil.
func isEmptyText(expr ast.Expr) bool {
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "nil"
	}
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && (lit.Value == `""` || lit.Value == "``")
}

// isPkgCall reports if a call is of the function name of the package at pkg.
func isPkgCall(f gateFile, call *ast.CallExpr, pkg string, names ...string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && f.imports[x.Name] == pkg && slices.Contains(names, sel.Sel.Name)
}

var (
	sqlKeywordRe = regexp.MustCompile(`\b(SELECT|WHERE|JOIN|UPDATE|INSERT|GROUP BY|AND|OR|ON|SET|EXISTS)\b`)
	sqlColumnRe  = regexp.MustCompile(`(?i)[\w.]*email\b`)
	sqlOpAfterRe = regexp.MustCompile(`(?i)^((?:\s*\))*)\s*(=|!=|<>|IN\b)(\s*'')?`)
	sqlOpEndRe   = regexp.MustCompile(`(?i)(=|!=|<>|\bIN)\s*$`)
	sqlNocaseRe  = regexp.MustCompile(`(?i)^\s*COLLATE\s+NOCASE\s*(=|!=|<>|IN\b)`)
	sqlOpenerRe  = regexp.MustCompile(`(?i)(\w*)\s*\(\s*$`)
	sqlGroupRe   = regexp.MustCompile(`(?i)(GROUP BY|DISTINCT)\s+((?:[\w.]+|LOWER\([\w.]+\))(?:\s*,\s*(?:[\w.]+|LOWER\([\w.]+\)))*)`)
)

// insideLower reports if one of the first n open parentheses before the end of a text, at depth zero, follows LOWER.
func insideLower(before string, n int) bool {
	depth := 0
	for i := len(before) - 1; i >= 0 && n > 0; i-- {
		switch before[i] {
		case ')':
			depth++
		case '(':
			if depth > 0 {
				depth--
				continue
			}
			n--
			if m := sqlOpenerRe.FindStringSubmatch(before[:i+1]); m != nil && strings.EqualFold(m[1], "LOWER") {
				return true
			}
		}
	}
	return false
}

// sqlEmailViolations returns each comparison, group or distinct count of an email column in an SQL text that has no LOWER( around the column; an assignment of SET or of an upsert is no comparison.
func sqlEmailViolations(sql string) []string {
	if !sqlKeywordRe.MatchString(sql) {
		return nil
	}
	var out []string
	for _, loc := range sqlColumnRe.FindAllStringIndex(sql, -1) {
		col, before, after := sql[loc[0]:loc[1]], sql[:loc[0]], sql[loc[1]:]
		if strings.HasPrefix(strings.ToLower(col), "excluded.") {
			continue
		}
		if m := sqlNocaseRe.FindStringSubmatch(after); m != nil {
			out = append(out, col+" COLLATE NOCASE "+strings.ToUpper(m[1]))
			continue
		}
		if m := sqlOpAfterRe.FindStringSubmatch(after); m != nil {
			trimmed, closers := strings.TrimRight(before, " \t\n"), strings.Count(m[1], ")")
			if m[3] != "" || closers == 0 && (strings.HasSuffix(trimmed, ",") || strings.HasSuffix(strings.ToUpper(trimmed), "SET")) {
				continue
			}
			if closers == 0 || !insideLower(before, closers) {
				out = append(out, col+" "+strings.ToUpper(m[2]))
			}
			continue
		}
		left := strings.TrimRight(before, " \t\n")
		lowered := false
		for {
			m := sqlOpenerRe.FindStringSubmatchIndex(left)
			if m == nil {
				break
			}
			if strings.EqualFold(left[m[2]:m[3]], "LOWER") {
				lowered = true
				break
			}
			left = strings.TrimRight(left[:m[0]], " \t\n")
		}
		if op := sqlOpEndRe.FindStringSubmatch(left); op != nil && !lowered {
			out = append(out, strings.ToUpper(op[1])+" "+col)
		}
	}
	for _, m := range sqlGroupRe.FindAllStringSubmatch(sql, -1) {
		for _, col := range strings.Split(m[2], ",") {
			col = strings.TrimSpace(col)
			if strings.HasSuffix(strings.ToLower(col), "email") {
				out = append(out, m[1]+" "+col)
			}
		}
	}
	return out
}

// personKeyViolations returns one line for each violation of the person key rules in one parsed file, and marks each allowed entry that it uses.
func personKeyViolations(f gateFile, used map[string]bool) []string {
	if f.pkg == resolvePkg {
		return nil
	}
	var out []string
	add := func(rule, owner, what string) {
		key := rule + " " + f.pkg + "." + owner + " " + what
		if _, ok := personKeyAllowed()[key]; ok {
			used[key] = true
			return
		}
		out = append(out, key)
	}
	walk := func(owner string, node ast.Node) {
		locals := personLocals(node)
		person := func(expr ast.Expr) bool {
			id, ok := expr.(*ast.Ident)
			return isPersonOperand(expr) || ok && locals[id.Name]
		}
		ast.Inspect(node, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				if n.Op != token.EQL && n.Op != token.NEQ || isEmptyText(n.X) || isEmptyText(n.Y) {
					return true
				}
				for _, side := range []ast.Expr{n.X, n.Y} {
					if person(side) || wrapsPerson(f, side) {
						add("1", owner, n.Op.String()+" "+types.ExprString(side))
					}
				}
			case *ast.IndexExpr:
				if person(n.Index) {
					add("1", owner, "index "+types.ExprString(n.Index))
				}
			case *ast.CallExpr:
				if isPkgCall(f, n, "strings", "EqualFold", "ToLower", "ToUpper") && slices.ContainsFunc(n.Args, person) {
					add("1", owner, "strings."+n.Fun.(*ast.SelectorExpr).Sel.Name+" "+types.ExprString(n.Args[0]))
				}
				if isPkgCall(f, n, "slices", "Contains", "Index") && slices.ContainsFunc(n.Args, person) {
					add("1", owner, "slices."+n.Fun.(*ast.SelectorExpr).Sel.Name+" "+types.ExprString(n.Args[0]))
				}
				if isPkgCall(f, n, textPkg, "InCSV") {
					add("2", owner, "text.InCSV")
				}
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				sql, err := strconv.Unquote(n.Value)
				if err != nil {
					return true
				}
				for _, v := range sqlEmailViolations(sql) {
					add("3", owner, v)
				}
			}
			return true
		})
	}
	for _, decl := range f.ast.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			walk(funcName(d, f.name), d)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					walk(s.Name.Name, s.Type)
				case *ast.ValueSpec:
					walk(s.Names[0].Name, s)
				}
			}
		}
	}
	return out
}
