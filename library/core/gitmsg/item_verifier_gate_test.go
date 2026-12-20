// item_verifier_gate_test.go - The gate that keeps the marks of an item in identity.VerifiedItem
package gitmsg

import (
	"go/ast"
	"slices"
	"testing"
)

// TestLibrary_oneItemVerifier: in the non-test source of the library and the CLI, a reader of a mark outside core/identity calls identity.VerifiedItem or its batch form; identity.IsVerifiedCommit stays only for the row of one version in the post history, and no file declares the readers that the one function replaced.
func TestLibrary_oneItemVerifier(t *testing.T) {
	commitReaders := []string{"IsVerified", "IsVerifiedCommit", "IsVerifiedCommitBatch", "VerifyTarget"}
	replaced := []string{"IsVerifiedCommitBatch", "VerifyTarget", "VerifiedCommit", "annotateVerified", "batchVerify"}
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
				if slices.Contains(replaced, owner) {
					got = append(got, f.pkg+"/"+f.name+":"+owner+" declares "+owner)
				}
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); ok && (slices.Contains(replaced, sel.Sel.Name) || (slices.Contains(commitReaders, sel.Sel.Name) && f.imports[x.Name] == "library/core/identity")) {
					got = append(got, f.pkg+"/"+f.name+":"+owner+" "+sel.Sel.Name)
				}
				return true
			})
		}
	}
	want := []string{"library/extensions/social/items.go:GetEditHistoryPosts IsVerifiedCommit"}
	if !slices.Equal(got, want) {
		t.Errorf("the readers of a mark are %v, want only %v: an item reads identity.VerifiedItem or identity.VerifiedItemBatch", got, want)
	}
}
