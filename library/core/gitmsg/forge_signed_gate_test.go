// forge_signed_gate_test.go - The gate that keeps the row condition of a forge_signed reader in one fragment of core/identity
package gitmsg

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneForgeSignedReader: in the non-test source of the library and the CLI, each place in a function or a package-level declaration that names the source forge_signed, the identifier SourceForgeSigned or a literal that is forge_signed or holds 'forge_signed', is its declaration, the one row condition forgeSignedCondition, the two writers or the fact of Attestations; a reader of the rows calls forgeSignedCondition, forgeSignedKey or forgeKeyMatch.
func TestLibrary_oneForgeSignedReader(t *testing.T) {
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			for owner, node := range declOwners(decl) {
				ast.Inspect(node, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.Ident:
						if n.Name == "SourceForgeSigned" {
							got = append(got, f.pkg+"/"+f.name+":"+owner)
						}
					case *ast.BasicLit:
						if value, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil && (value == "forge_signed" || strings.Contains(value, "'forge_signed'")) {
							got = append(got, f.pkg+"/"+f.name+":"+owner)
						}
					}
					return true
				})
			}
		}
	}
	slices.Sort(got)
	want := []string{
		"library/core/identity/attestations.go:Attestations",
		"library/core/identity/signer_keys.go:storeForgeBlock",
		"library/core/identity/signer_keys.go:writeForgeSigned",
		"library/core/identity/verifier.go:SourceForgeSigned",
		"library/core/identity/verifier.go:SourceForgeSigned",
		"library/core/identity/verifier.go:forgeSignedCondition",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the source forge_signed is named at %v, want only %v: a reader of the forge_signed rows uses forgeSignedCondition, forgeSignedKey or forgeKeyMatch, the commits that a forge signed come from identity.ForgeSignedCommits, and a Go reader of the fact that compares Attestation.Source with SourceForgeSigned adds its place to this list", got, want)
	}
}

// declOwners returns each part of a declaration by the name that owns it: a function by its name, and each spec of a package-level declaration by its first name.
func declOwners(decl ast.Decl) map[string]ast.Node {
	out := map[string]ast.Node{}
	switch d := decl.(type) {
	case *ast.FuncDecl:
		out[d.Name.Name] = d
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch sp := spec.(type) {
			case *ast.ValueSpec:
				out[sp.Names[0].Name] = sp
			case *ast.TypeSpec:
				out[sp.Name.Name] = sp
			}
		}
	}
	return out
}
