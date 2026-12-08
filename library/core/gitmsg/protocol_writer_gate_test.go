// protocol_writer_gate_test.go - The gates that hold a section time, a retraction and a reference text to their writers in core/protocol
package gitmsg

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// handRefTextFuncs are the functions outside core/protocol that build a reference text by hand, each with its reason in the guide: a display link, a list member that holds an address, a display line.
var handRefTextFuncs = map[string]bool{
	"library/tui/tuicore.buildRef":                  true,
	"library/extensions/social.AddRepositoryToList": true,
	"cli/gitsocial.formatNotification":              true,
}

// stringLit returns the text of a string literal, and false for another node.
func stringLit(n ast.Node) (string, bool) {
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(lit.Value)
	return text, err == nil
}

// isProtocolSelector reports whether an expression is protocol.<name> in a file.
func isProtocolSelector(f gateFile, x ast.Expr, name string) bool {
	sel, ok := x.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && f.imports[id.Name] == "library/core/protocol"
}

// sectionLiterals returns each composite literal of a file that is a protocol.Ref, also as an element of a list of protocol.Ref.
func sectionLiterals(f gateFile) []*ast.CompositeLit {
	var out []*ast.CompositeLit
	ast.Inspect(f.ast, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if isProtocolSelector(f, lit.Type, "Ref") {
			out = append(out, lit)
		}
		if arr, ok := lit.Type.(*ast.ArrayType); ok && isProtocolSelector(f, arr.Elt, "Ref") {
			for _, elt := range lit.Elts {
				if inner, ok := elt.(*ast.CompositeLit); ok && inner.Type == nil {
					out = append(out, inner)
				}
			}
		}
		return true
	})
	return out
}

// TestLibrary_sectionTimeByRefTime: outside core/protocol, the Time of each protocol.Ref literal of a non-test Go file of the library or the CLI is a call of protocol.RefTime.
func TestLibrary_sectionTimeByRefTime(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/protocol" {
			continue
		}
		for _, lit := range sectionLiterals(f) {
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if key, isIdent := kv.Key.(*ast.Ident); !ok || !isIdent || key.Name != "Time" {
					continue
				}
				if call, ok := kv.Value.(*ast.CallExpr); ok && isProtocolSelector(f, call.Fun, "RefTime") {
					continue
				}
				t.Errorf("%s/%s writes the Time of a protocol.Ref by hand: write protocol.RefTime(t)", f.pkg, f.name)
			}
		}
	}
}

// TestLibrary_retractionByProtocol: outside core/protocol, no non-test Go file of the library or the CLI writes the retracted field: a map literal key "retracted" with a string value, or an assignment to an index "retracted".
func TestLibrary_retractionByProtocol(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/protocol" {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := stringLit(n.Key); ok && key == "retracted" {
					if _, isString := stringLit(n.Value); isString {
						t.Errorf("%s/%s writes the retracted field by hand: build the message with protocol.RetractionMessage", f.pkg, f.name)
					}
				}
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					if index, ok := lhs.(*ast.IndexExpr); ok {
						if key, ok := stringLit(index.Index); ok && key == "retracted" {
							t.Errorf("%s/%s writes the retracted field by hand: build the message with protocol.RetractionMessage", f.pkg, f.name)
						}
					}
				}
			}
			return true
		})
	}
}

// TestLibrary_referenceTextByCreateRef: in the non-test source of library/import, library/tui, library/extensions/social and the CLI, no "#commit:" or "#branch:" literal is an operand of + or an argument of fmt.Sprintf, outside handRefTextFuncs.
func TestLibrary_referenceTextByCreateRef(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library/import", "library/tui", "library/extensions/social", "cli") {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := f.pkg + "." + fn.Name.Name
			if handRefTextFuncs[name] {
				seen[name] = true
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				var operands []ast.Expr
				switch n := n.(type) {
				case *ast.BinaryExpr:
					if n.Op == token.ADD {
						operands = []ast.Expr{n.X, n.Y}
					}
				case *ast.CallExpr:
					if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" {
						if id, ok := sel.X.(*ast.Ident); ok && f.imports[id.Name] == "fmt" {
							operands = n.Args
						}
					}
				}
				for _, x := range operands {
					if text, ok := stringLit(x); ok && (strings.Contains(text, "#commit:") || strings.Contains(text, "#branch:")) {
						t.Errorf("%s (%s) builds a reference text by hand: write it with protocol.CreateRef", name, f.name)
					}
				}
				return true
			})
		}
	}
	for name := range handRefTextFuncs {
		if !seen[name] {
			t.Errorf("handRefTextFuncs names %s, which is not in the code", name)
		}
	}
}
