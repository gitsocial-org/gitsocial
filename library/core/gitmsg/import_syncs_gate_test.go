// import_syncs_gate_test.go - The gate that holds each caller of the import to the sync functions of the workspace sync
package gitmsg

import (
	"go/ast"
	"testing"
)

// TestLibrary_importGivesTheWorkspaceSyncs: each importpkg.Options literal in the non-test source of the library and the CLI sets WorkspaceSyncs, so the first versions of an import get their cache rows.
func TestLibrary_importGivesTheWorkspaceSyncs(t *testing.T) {
	literals := 0
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Options" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || f.imports[pkg.Name] != "library/import" {
				return true
			}
			literals++
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "WorkspaceSyncs" {
						return true
					}
				}
			}
			t.Errorf("%s/%s has an importpkg.Options with no WorkspaceSyncs", f.pkg, f.name)
			return true
		})
	}
	if literals == 0 {
		t.Error("no importpkg.Options literal found: the gate reads nothing")
	}
}
