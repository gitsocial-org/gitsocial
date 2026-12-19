// signer_key_gate_test.go - The gate that keeps the read of a signature in core/git and the signer keys in core/identity
package gitmsg

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneSignerKeyReader: in the non-test Go source of the library and the CLI, only the package core/git has a string literal that contains %G, verify-commit, --show-signature or gpgsig, so core/git is the one package that asks git about a signature; the fixtures of internal/testutil can build a gpgsig header, and the config key commit.gpgsign is no signature. Only core/identity calls git.GetCommitSignerKeys and git.MissingKeyIDs, so identity.SignerKeys is the one source of signer keys.
func TestLibrary_oneSignerKeyReader(t *testing.T) {
	calls := map[string]map[string]int{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == gitPkg {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "GetCommitSignerKeys" || sel.Sel.Name == "MissingKeyIDs") {
				if x, ok := sel.X.(*ast.Ident); ok && f.imports[x.Name] == gitPkg {
					if calls[f.pkg] == nil {
						calls[f.pkg] = map[string]int{}
					}
					calls[f.pkg][sel.Sel.Name]++
				}
			}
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
	for pkg, names := range calls {
		for name, n := range names {
			if pkg != "library/core/identity" {
				t.Errorf("%s calls git.%s %d times: call identity.SignerKeys", pkg, name, n)
			}
		}
	}
}
