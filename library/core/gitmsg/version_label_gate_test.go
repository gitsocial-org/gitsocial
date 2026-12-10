// version_label_gate_test.go - The gate that holds the number and the label of a history row to resolve.HistoryLabels
package gitmsg

import (
	"go/ast"
	"go/token"
	"testing"
)

// TestLibrary_oneVersionLabel: outside core/resolve and review/versions.go, whose numbers from 0 are the arguments of review pr diff, no function of a non-test Go file of the library or the CLI has the label "original" with "current" or "latest".
func TestLibrary_oneVersionLabel(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/resolve" || (f.pkg == "library/extensions/review" && f.name == "versions.go") {
			continue
		}
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			labels := map[string]bool{}
			ast.Inspect(fn, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					labels[lit.Value] = true
				}
				return true
			})
			if labels[`"original"`] && (labels[`"current"`] || labels[`"latest"`]) {
				t.Errorf("%s/%s: %s builds the label of a version: use resolve.HistoryLabels", f.pkg, f.name, fn.Name.Name)
			}
		}
	}
}
