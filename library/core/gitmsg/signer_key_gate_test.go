// signer_key_gate_test.go - The gate that keeps the read of a signature in core/git
package gitmsg

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneSignerKeyReader: in the non-test Go source of the library and the CLI, only the package core/git has a string literal that contains %G, verify-commit, --show-signature or gpgsig, so core/git is the one reader of a signature; the fixtures of internal/testutil can build a gpgsig header, and the config key commit.gpgsign is no signature.
func TestLibrary_oneSignerKeyReader(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == gitPkg {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, _ := strconv.Unquote(lit.Value)
			parts := []string{"%G", "verify-commit", "--show-signature"}
			if f.pkg != "library/internal/testutil" {
				parts = append(parts, "gpgsig")
				value = strings.ReplaceAll(value, "commit.gpgsign", "")
			}
			for _, part := range parts {
				if strings.Contains(value, part) {
					t.Errorf("%s/%s has the literal %q: read a signature in core/git", f.pkg, f.name, value)
				}
			}
			return true
		})
	}
}
