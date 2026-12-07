// import_header_gate_test.go - The gate that holds the forge import to the message builders of the extensions
package gitmsg

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// TestLibrary_importBuildsNoHeader: the non-test source of library/import calls no protocol.FormatMessage or protocol.CreateHeader, has no protocol.Header literal and no text with "GitMsg:", so each first version of an import is the message of the builder of its extension.
func TestLibrary_importBuildsNoHeader(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library/import")
	if len(files) == 0 {
		t.Fatal("no file in library/import: the gate reads nothing")
	}
	for _, f := range files {
		isProtocol := func(x ast.Expr) bool {
			pkg, ok := x.(*ast.Ident)
			return ok && f.imports[pkg.Name] == "library/core/protocol"
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if isProtocol(n.X) && (n.Sel.Name == "FormatMessage" || n.Sel.Name == "CreateHeader") {
					t.Errorf("%s/%s uses protocol.%s: build the message with the builder of the extension", f.pkg, f.name, n.Sel.Name)
				}
			case *ast.CompositeLit:
				if sel, ok := n.Type.(*ast.SelectorExpr); ok && isProtocol(sel.X) && sel.Sel.Name == "Header" {
					t.Errorf("%s/%s has a protocol.Header literal: build the message with the builder of the extension", f.pkg, f.name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.Contains(n.Value, "GitMsg:") {
					t.Errorf("%s/%s has the text %s: build the message with the builder of the extension", f.pkg, f.name, n.Value)
				}
			}
			return true
		})
	}
}
