// section_reader_gate_test.go - The gate that holds each read of a reference section to core/resolve
package gitmsg

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// sectionHandReadAllowed holds each function that reads a reference section by hand for a reason that stays, with the reason.
func sectionHandReadAllowed() map[string]string {
	return map[string]string{
		"library/extensions/social.createVirtualSocialItem time.Parse": "the time of a virtual row, read by RFC 3339 as resolve.ParseTime reads it; the time reads of the cache are not folded",
	}
}

// isProtocolRefType reports whether a type expression is protocol.Ref or *protocol.Ref in a file.
func isProtocolRefType(f gateFile, expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	return isProtocolSelector(f, expr, "Ref")
}

// sectionNames returns the names that hold a reference section in a declaration: a parameter or a variable of type protocol.Ref, and the value of a range over a []protocol.Ref parameter or over a References or AdoptedRefs field.
func sectionNames(f gateFile, decl ast.Node) map[string]bool {
	sections, lists := map[string]bool{}, map[string]bool{}
	addFields := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, field := range fields.List {
			arr, isList := field.Type.(*ast.ArrayType)
			for _, name := range field.Names {
				switch {
				case isProtocolRefType(f, field.Type):
					sections[name.Name] = true
				case isList && isProtocolRefType(f, arr.Elt):
					lists[name.Name] = true
				}
			}
		}
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncType:
			addFields(n.Params)
		case *ast.ValueSpec:
			if n.Type != nil && isProtocolRefType(f, n.Type) {
				for _, name := range n.Names {
					sections[name.Name] = true
				}
			}
		}
		return true
	})
	ast.Inspect(decl, func(n ast.Node) bool {
		r, ok := n.(*ast.RangeStmt)
		if !ok || r.Value == nil {
			return true
		}
		value, ok := r.Value.(*ast.Ident)
		if !ok {
			return true
		}
		switch x := r.X.(type) {
		case *ast.Ident:
			sections[value.Name] = sections[value.Name] || lists[x.Name]
		case *ast.SelectorExpr:
			sections[value.Name] = sections[value.Name] || x.Sel.Name == "References" || x.Sel.Name == "AdoptedRefs"
		}
		return true
	})
	return sections
}

// sectionField reports whether an expression is the named field of a name that holds a reference section.
func sectionField(expr ast.Expr, sections map[string]bool, field string) bool {
	sel, ok := ast.Unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != field {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && sections[id.Name]
}

// isResolveCall reports whether a call is of a function of core/resolve.
func isResolveCall(f gateFile, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && f.imports[x.Name] == resolvePkg
}

// sectionHandReads returns "owner what" for each hand read of a reference section in one parsed file: a compare, an assignment or a switch of its Ref, its Ref as an argument of a call that is not of core/resolve, and a time.Parse of its Time.
func sectionHandReads(f gateFile) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		owner := f.pkg + "." + funcName(fn, f.name)
		sections := sectionNames(f, fn)
		ast.Inspect(fn, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				if (n.Op == token.EQL || n.Op == token.NEQ) && !isEmptyText(n.X) && !isEmptyText(n.Y) && (sectionField(n.X, sections, "Ref") || sectionField(n.Y, sections, "Ref")) {
					out = append(out, owner+" compare")
				}
			case *ast.AssignStmt:
				if slices.ContainsFunc(n.Rhs, func(rhs ast.Expr) bool { return sectionField(rhs, sections, "Ref") }) {
					out = append(out, owner+" assign")
				}
			case *ast.SwitchStmt:
				if n.Tag != nil && sectionField(n.Tag, sections, "Ref") {
					out = append(out, owner+" switch")
				}
			case *ast.CallExpr:
				if isPkgCall(f, n, "time", "Parse") && len(n.Args) == 2 && sectionField(n.Args[1], sections, "Time") {
					out = append(out, owner+" time.Parse")
				}
				if !isResolveCall(f, n) && slices.ContainsFunc(n.Args, func(arg ast.Expr) bool { return sectionField(arg, sections, "Ref") }) {
					out = append(out, owner+" "+types.ExprString(n.Fun))
				}
			}
			return true
		})
	}
	return out
}

// TestLibrary_sectionReadThroughResolve: outside core/protocol, core/resolve and sectionHandReadAllowed, no function of the non-test Go source of the library or the CLI compares, assigns or switches on the Ref of a reference section, gives it to a call that is not of core/resolve, or parses its Time with time.Parse.
func TestLibrary_sectionReadThroughResolve(t *testing.T) {
	used := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == protocolPkg || f.pkg == resolvePkg {
			continue
		}
		for _, found := range sectionHandReads(f) {
			if _, ok := sectionHandReadAllowed()[found]; ok {
				used[found] = true
				continue
			}
			t.Errorf("%s, in %s, reads a reference section by hand: find it with resolve.Adopted or resolve.RefSection, key it with resolve.RefKey and read its time with resolve.ParseTime", found, f.name)
		}
	}
	for key := range sectionHandReadAllowed() {
		if !used[key] {
			t.Errorf("an entry of sectionHandReadAllowed is not in the code, remove it: %s", key)
		}
	}
}
