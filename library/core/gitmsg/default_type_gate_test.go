// default_type_gate_test.go - The gate that holds the default type of an item to resolve.ItemType
package gitmsg

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// defaultTypeTexts are the types that resolve.DefaultType gives an extension.
var defaultTypeTexts = []string{"post", "issue", "pull-request", "release", "memo"}

// defaultTypeAllowed holds each function that states a default type itself for a reason that stays, with the reason.
func defaultTypeAllowed() map[string]string {
	return map[string]string{
		"library/core/notifications.commitGlyph":            "the glyph of a message of no known extension, for which resolve.ItemType gives no type",
		"library/extensions/social.refSection":              "the section of a social item; for a message of another extension with no type it writes post, which differs from resolve.ItemType",
		"library/extensions/social.createVirtualSocialItem": "the type of a virtual item; a section with an empty type field gives an empty type, which differs from resolve.ItemType",
		"library/extensions/social.resolveItem":             "the post type of a commit with no message, before getPostType reads a message",
	}
}

// defaultTypeNames returns the name of each constant of the files whose value is a default type text, and the name of each type of the files with string.
func defaultTypeNames(files []gateFile) (constants, types map[string]bool) {
	constants, types = map[string]bool{}, map[string]bool{"string": true}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch spec := n.(type) {
			case *ast.TypeSpec:
				types[spec.Name.Name] = true
			case *ast.ValueSpec:
				for i, value := range spec.Values {
					if text, ok := stringLit(value); ok && i < len(spec.Names) && slices.Contains(defaultTypeTexts, text) {
						constants[spec.Names[i].Name] = true
					}
				}
			}
			return true
		})
	}
	return constants, types
}

// isDefaultType reports whether an expression is a default type text, a constant of one, or a type conversion of one.
func isDefaultType(expr ast.Expr, constants, types map[string]bool) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		text, ok := stringLit(e)
		return ok && slices.Contains(defaultTypeTexts, text)
	case *ast.Ident:
		return constants[e.Name]
	case *ast.SelectorExpr:
		return constants[e.Sel.Name]
	case *ast.CallExpr:
		name := ""
		switch fun := e.Fun.(type) {
		case *ast.Ident:
			name = fun.Name
		case *ast.SelectorExpr:
			name = fun.Sel.Name
		}
		return len(e.Args) == 1 && types[name] && isDefaultType(e.Args[0], constants, types)
	}
	return false
}

// givesDefaultType reports whether a statement list assigns or returns a default type.
func givesDefaultType(stmts []ast.Stmt, constants, types map[string]bool) bool {
	return slices.ContainsFunc(stmts, func(stmt ast.Stmt) bool {
		var values []ast.Expr
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			values = s.Rhs
		case *ast.ReturnStmt:
			values = s.Results
		}
		return slices.ContainsFunc(values, func(x ast.Expr) bool { return isDefaultType(x, constants, types) })
	})
}

// overriddenNames returns each name of a function that an = gives a value that is not a string literal.
func overriddenNames(fn *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(fn, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && a.Tok == token.ASSIGN && len(a.Lhs) == len(a.Rhs) {
			for i, lhs := range a.Lhs {
				if _, lit := stringLit(a.Rhs[i]); !lit {
					if id, ok := lhs.(*ast.Ident); ok {
						out[id.Name] = true
					}
				}
			}
		}
		return true
	})
	return out
}

// isEmptyTest reports whether an expression compares a value with the empty text by ==.
func isEmptyTest(expr ast.Expr) bool {
	b, ok := ast.Unparen(expr).(*ast.BinaryExpr)
	return ok && b.Op == token.EQL && (isEmptyText(b.X) || isEmptyText(b.Y))
}

// defaultTypeStatements returns the name of each function of one parsed file that states a default type itself: a call of resolve.DefaultType, a := of a default type to a name that a later = gives another value, an if on an empty value that assigns or returns a default type, a cmp.Or whose last argument is a default type, or a case of an extension name that assigns or returns one.
func defaultTypeStatements(f gateFile, constants, types map[string]bool) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		owner := f.pkg + "." + funcName(fn, f.name)
		overridden := overriddenNames(fn)
		ast.Inspect(fn, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if isPkgCall(f, n, resolvePkg, "DefaultType") || isPkgCall(f, n, "cmp", "Or") && len(n.Args) > 1 && isDefaultType(n.Args[len(n.Args)-1], constants, types) {
					out = append(out, owner)
				}
			case *ast.AssignStmt:
				if n.Tok == token.DEFINE && len(n.Lhs) == len(n.Rhs) && slices.ContainsFunc(n.Lhs, func(lhs ast.Expr) bool {
					id, ok := lhs.(*ast.Ident)
					return ok && overridden[id.Name] && isDefaultType(n.Rhs[slices.Index(n.Lhs, lhs)], constants, types)
				}) {
					out = append(out, owner)
				}
			case *ast.IfStmt:
				if isEmptyTest(n.Cond) && givesDefaultType(n.Body.List, constants, types) {
					out = append(out, owner)
				}
			case *ast.CaseClause:
				names := slices.ContainsFunc(n.List, func(x ast.Expr) bool {
					text, ok := stringLit(x)
					return ok && slices.Contains([]string{"social", "pm", "review", "release", "memo"}, text)
				})
				if names && givesDefaultType(n.Body, constants, types) {
					out = append(out, owner)
				}
			}
			return true
		})
	}
	return slices.Compact(out)
}

// TestLibrary_defaultTypeOfResolve: outside core/resolve and defaultTypeAllowed, no function of the non-test Go source of the library or the CLI calls resolve.DefaultType, or gives a default type of an extension in a := that a later = overrides, after a test of an empty value, as the last argument of cmp.Or or in a case of an extension name: resolve.ItemType gives the type of an item with no type.
func TestLibrary_defaultTypeOfResolve(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	constants, types := defaultTypeNames(files)
	used := map[string]bool{}
	for _, f := range files {
		if f.pkg == resolvePkg {
			continue
		}
		for _, owner := range defaultTypeStatements(f, constants, types) {
			if _, ok := defaultTypeAllowed()[owner]; ok {
				used[owner] = true
				continue
			}
			t.Errorf("%s, in %s, states the default type of an item itself: read it with resolve.ItemType", owner, f.name)
		}
	}
	for owner := range defaultTypeAllowed() {
		if !used[owner] {
			t.Errorf("an entry of defaultTypeAllowed is not in the code, remove it: %s", owner)
		}
	}
}

// sampleGateFile parses one sample source as the file sample.go of a package, with the imports that the samples use.
func sampleGateFile(t *testing.T, pkg, src string) gateFile {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	imports := map[string]string{"protocol": protocolPkg, "resolve": resolvePkg, "tuicore": "library/tui/tuicore", "cmp": "cmp", "fmt": "fmt", "sort": "sort", "slices": "slices", "strings": "strings"}
	return gateFile{pkg: pkg, name: "sample.go", ast: file, imports: imports}
}

// TestLibrary_defaultTypeOfResolve_samples: defaultTypeStatements refuses each sample default and accepts each word that is no default type.
func TestLibrary_defaultTypeOfResolve_samples(t *testing.T) {
	constants, types := map[string]bool{"ItemTypeIssue": true}, map[string]bool{"string": true, "ItemType": true}
	check := func(body string) int {
		f := sampleGateFile(t, "library/extensions/sample", "package sample\nfunc sample(typ string, n int) string {\n"+body+"\nreturn typ\n}\n")
		return len(defaultTypeStatements(f, constants, types))
	}
	for _, body := range []string{
		`if typ == "" { typ = "release" }`,
		`typ = cmp.Or(typ, "issue")`,
		`typ = cmp.Or(typ, resolve.DefaultType("pm"))`,
		`t := string(ItemTypeIssue); if v := typ; v != "" { t = v }; typ = t`,
		`switch typ { case "memo": return "memo" }`,
	} {
		if check(body) != 1 {
			t.Errorf("defaultTypeStatements does not refuse %q", body)
		}
	}
	for _, body := range []string{
		`noun := "release"; if n != 1 { noun += "s" }; typ = noun`,
		`title := strings.ToUpper("issue"); typ = title`,
		`kind := "post"; if n == 1 { kind = "comment" }; typ = kind`,
		`typ = resolve.ItemType("pm", typ)`,
	} {
		if n := check(body); n != 0 {
			t.Errorf("defaultTypeStatements refuses the correct form %q", body)
		}
	}
}
