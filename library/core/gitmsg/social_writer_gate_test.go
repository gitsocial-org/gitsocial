// social_writer_gate_test.go - The gates that hold the local reference and the label text of a writer to their social helpers
package gitmsg

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// localRefAllowed holds each function that empties the repository of a stored reference by hand, with the reason.
func localRefAllowed() map[string]string {
	return map[string]string{
		"library/extensions/social.LocalItemRef":   "the one function",
		"library/extensions/review.UpdateFeedback": "the pull request of a feedback edit, whose text differs from LocalItemRef for an empty hash or an empty repository",
	}
}

// labelJoinAllowed holds each function that sorts a list and joins it with commas, with the reason.
func labelJoinAllowed() map[string]string {
	return map[string]string{
		"library/extensions/social.JoinLabels": "the one function",
		"library/import.sortedCSV":             "the change test of a stored list text against the forge, which keeps each entry as it is stored",
		"library/proposals.setKey":             "the set key of a list of references for the merge of a proposal",
	}
}

// isRepoURLName reports whether an expression is a name or a field whose name is RepoURL in any case.
func isRepoURLName(expr ast.Expr) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return strings.EqualFold(e.Name, "repoURL")
	case *ast.SelectorExpr:
		return strings.EqualFold(e.Sel.Name, "repoURL")
	}
	return false
}

// isRepoValue reports whether an expression is a name or a field whose name holds repo in any case.
func isRepoValue(expr ast.Expr) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return strings.Contains(strings.ToLower(e.Name), "repo")
	case *ast.SelectorExpr:
		return strings.Contains(strings.ToLower(e.Sel.Name), "repo")
	}
	return false
}

// emptiesRepository reports whether an if compares a RepoURL with another repository value and, for ==, assigns the empty text in its body or, for !=, assigns the repository.
func emptiesRepository(n *ast.IfStmt) bool {
	b, ok := ast.Unparen(n.Cond).(*ast.BinaryExpr)
	pair := ok && (isRepoURLName(b.X) && isRepoValue(b.Y) || isRepoURLName(b.Y) && isRepoValue(b.X))
	if !pair || b.Op != token.EQL && b.Op != token.NEQ {
		return false
	}
	value := isEmptyText
	if b.Op == token.NEQ {
		value = isRepoURLName
	}
	return slices.ContainsFunc(n.Body.List, func(stmt ast.Stmt) bool {
		a, ok := stmt.(*ast.AssignStmt)
		return ok && slices.ContainsFunc(a.Rhs, value)
	})
}

// buildsReference reports whether a function calls protocol.CreateRef or has a text that holds #commit:.
func buildsReference(f gateFile, fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isProtocolSelector(f, call.Fun, "CreateRef") {
			found = true
		}
		if text, ok := stringLit(n); ok && strings.Contains(text, "#commit:") {
			found = true
		}
		return !found
	})
	return found
}

// stringListNames returns each name of a function that is a []string: a parameter, a var, or a := of a []string literal or make.
func stringListNames(fn *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	isStringList := func(expr ast.Expr) bool {
		arr, ok := expr.(*ast.ArrayType)
		if !ok || arr.Len != nil {
			return false
		}
		elt, ok := arr.Elt.(*ast.Ident)
		return ok && elt.Name == "string"
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			for _, name := range n.Names {
				out[name.Name] = out[name.Name] || isStringList(n.Type)
			}
		case *ast.ValueSpec:
			for _, name := range n.Names {
				out[name.Name] = out[name.Name] || n.Type != nil && isStringList(n.Type)
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || n.Tok != token.DEFINE || i >= len(n.Rhs) {
					continue
				}
				switch rhs := n.Rhs[i].(type) {
				case *ast.CompositeLit:
					out[id.Name] = out[id.Name] || isStringList(rhs.Type)
				case *ast.CallExpr:
					if fun, ok := rhs.Fun.(*ast.Ident); ok && fun.Name == "make" && len(rhs.Args) > 0 {
						out[id.Name] = out[id.Name] || isStringList(rhs.Args[0])
					}
				}
			}
		}
		return true
	})
	return out
}

// sortsAndJoins reports whether a function sorts a []string and joins a list with a comma: a strings.Join whose separator is "," or a constant of it, or a += of ",".
func sortsAndJoins(f gateFile, fn *ast.FuncDecl, commas map[string]bool) bool {
	lists := stringListNames(fn)
	isComma := func(expr ast.Expr) bool {
		if text, ok := stringLit(expr); ok {
			return text == ","
		}
		id, ok := expr.(*ast.Ident)
		return ok && commas[id.Name]
	}
	sorts, joins := false, false
	ast.Inspect(fn, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && a.Tok == token.ADD_ASSIGN && len(a.Rhs) == 1 && isComma(a.Rhs[0]) {
			joins = true
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if isPkgCall(f, call, "sort", "Strings") || len(call.Args) > 0 && isPkgCall(f, call, "slices", "Sort", "SortFunc", "SortStableFunc") && isListName(call.Args[0], lists) {
			sorts = true
		}
		if isPkgCall(f, call, "strings", "Join") && len(call.Args) == 2 && isComma(call.Args[1]) {
			joins = true
		}
		return true
	})
	return sorts && joins
}

// isListName reports whether an expression is a name in a set.
func isListName(expr ast.Expr, names map[string]bool) bool {
	id, ok := expr.(*ast.Ident)
	return ok && names[id.Name]
}

// commaConstants returns the name of each constant of the files whose value is ",".
func commaConstants(files []gateFile) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, value := range spec.Values {
					if text, ok := stringLit(value); ok && text == "," && i < len(spec.Names) {
						out[spec.Names[i].Name] = true
					}
				}
			}
			return true
		})
	}
	return out
}

// TestLibrary_localItemRefBySocial: outside localRefAllowed, no function of the non-test Go source of the library or the CLI that builds a reference compares a RepoURL with another repository value and empties or copies a value in the body of that if: social.LocalItemRef writes a stored reference with no repository for the workspace.
func TestLibrary_localItemRefBySocial(t *testing.T) {
	used := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if !buildsReference(f, fn) {
				continue
			}
			owner := f.pkg + "." + funcName(fn, f.name)
			ast.Inspect(fn, func(n ast.Node) bool {
				if stmt, ok := n.(*ast.IfStmt); ok && emptiesRepository(stmt) {
					if _, ok := localRefAllowed()[owner]; ok {
						used[owner] = true
					} else {
						t.Errorf("%s, in %s, empties the repository of a reference by hand: write it with social.LocalItemRef", owner, f.name)
					}
				}
				return true
			})
		}
	}
	for owner := range localRefAllowed() {
		if !used[owner] {
			t.Errorf("an entry of localRefAllowed is not in the code, remove it: %s", owner)
		}
	}
}

// TestLibrary_joinLabelsBySocial: outside labelJoinAllowed, no function of the non-test Go source of the library or the CLI both sorts a []string and joins a list with a comma: social.JoinLabels writes the labels of a message.
func TestLibrary_joinLabelsBySocial(t *testing.T) {
	used := map[string]bool{}
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	commas := commaConstants(files)
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !sortsAndJoins(f, fn, commas) {
				continue
			}
			owner := f.pkg + "." + funcName(fn, f.name)
			if _, ok := labelJoinAllowed()[owner]; ok {
				used[owner] = true
				continue
			}
			t.Errorf("%s, in %s, sorts a list and joins it with commas: join labels with social.JoinLabels", owner, f.name)
		}
	}
	for owner := range labelJoinAllowed() {
		if !used[owner] {
			t.Errorf("an entry of labelJoinAllowed is not in the code, remove it: %s", owner)
		}
	}
}

// TestLibrary_socialWriters_samples: the local reference and the label join refuse each sample copy and accept each correct form.
func TestLibrary_socialWriters_samples(t *testing.T) {
	check := func(src string) (local, join int) {
		f := sampleGateFile(t, "library/extensions/sample", "package sample\n"+src)
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if stmt, ok := n.(*ast.IfStmt); ok && emptiesRepository(stmt) && buildsReference(f, fn) {
					local++
				}
				return true
			})
			if sortsAndJoins(f, fn, map[string]bool{"labelSep": true}) {
				join++
			}
		}
		return local, join
	}
	for _, c := range []struct {
		src         string
		local, join int
	}{
		{"func s(ws W, repoURL, hash string) string { if repoURL == ws.RepoURL { repoURL = \"\" }; return protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, \"\") }", 1, 0},
		{"func s(ref ResolvedRef, defaultRepoURL string) string { repo := \"\"; if ref.RepoURL != defaultRepoURL { repo = ref.RepoURL }; return protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, repo, \"\") }", 1, 0},
		{"func s(opts Q) Q { q := Q{}; if opts.RepoURL != \"\" { q.RepoURL = opts.RepoURL }; return q }", 0, 0},
		{"func s(item I) string { label := \"remote\"; if item.RepoURL == \"\" { label = \"\" }; return label }", 0, 0},
		{"func s(a, b R) string { if a.RepoURL == b.RepoURL { return \"same\" }; return \"\" }", 0, 0},
		{"func s(labels []string) string { sort.Strings(labels); return strings.Join(labels, \",\") }", 0, 1},
		{"func s(labels []string) string { slices.Sort(labels); return strings.Join(labels, labelSep) }", 0, 1},
		{"func s(ids []int) string { sort.Ints(ids); marks := make([]string, len(ids)); return strings.Join(marks, \",\") }", 0, 0},
		{"func s(names []string, sep string) string { slices.Sort(names); return strings.Join(names, sep) }", 0, 0},
	} {
		if local, join := check(c.src); local != c.local || join != c.join {
			t.Errorf("sample %q gives local %d and join %d, want %d and %d", c.src, local, join, c.local, c.join)
		}
	}
}
