// signer_key_gate_test.go - The gate that keeps the read of a signature in one reader of core/git
package gitmsg

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneSignerKeyReader: in the non-test Go source of the library and the CLI, only core/git/operations.go has a string literal that contains %G, verify-commit or --show-signature, so git.GetCommitSignerKeys, which reads the result of the check, is the one reader of a signer key.
func TestLibrary_oneSignerKeyReader(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == gitPkg && f.name == "operations.go" {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, _ := strconv.Unquote(lit.Value)
			for _, part := range []string{"%G", "verify-commit", "--show-signature"} {
				if strings.Contains(value, part) {
					t.Errorf("%s/%s has the literal %q: read a signer key with git.GetCommitSignerKeys", f.pkg, f.name, value)
				}
			}
			return true
		})
	}
}
