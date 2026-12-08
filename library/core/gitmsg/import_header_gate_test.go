// import_header_gate_test.go - The gate that holds the forge import to the message builders of the extensions
package gitmsg

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// TestLibrary_importBuildsNoHeader: the non-test source of library/import calls no protocol.FormatMessage, protocol.CreateHeader or protocol.CreateRefSection, names no protocol.Header or protocol.Ref, and has no text with "GitMsg:" or "GitMsg-Ref", so each header and reference section of an import is that of the builders of the extensions; a text with "#commit:" or "#branch:" is refused too, so each reference text is that of protocol.CreateRef.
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
				if isProtocol(n.X) && strings.Contains(" FormatMessage CreateHeader CreateRefSection Header Ref ", " "+n.Sel.Name+" ") {
					t.Errorf("%s/%s uses protocol.%s: build the message with the builder of the extension", f.pkg, f.name, n.Sel.Name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && (strings.Contains(n.Value, "GitMsg:") || strings.Contains(n.Value, "GitMsg-Ref")) {
					t.Errorf("%s/%s has the text %s: build the message with the builder of the extension", f.pkg, f.name, n.Value)
				}
				if n.Kind == token.STRING && (strings.Contains(n.Value, "#commit:") || strings.Contains(n.Value, "#branch:")) {
					t.Errorf("%s/%s has the text %s: write the reference with protocol.CreateRef", f.pkg, f.name, n.Value)
				}
			}
			return true
		})
	}
}
