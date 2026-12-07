// error_code_gate_test.go - The gate that holds a refusal of an argument to the one code INVALID_ARGUMENT
package gitmsg

import (
	"go/ast"
	"go/token"
	"testing"
)

// TestLibrary_oneCodeForAnArgument: no non-test Go source of the library or the CLI has the code text INVALID_ARGS.
func TestLibrary_oneCodeForAnArgument(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && lit.Value == `"INVALID_ARGS"` {
				t.Errorf("%s/%s has the code INVALID_ARGS: use INVALID_ARGUMENT", f.pkg, f.name)
			}
			return true
		})
	}
}
