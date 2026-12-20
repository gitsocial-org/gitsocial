// item_verifier_gate_test.go - The gate that keeps the marks of an item in identity.VerifiedItem
package gitmsg

import (
	"go/ast"
	"slices"
	"sort"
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

// TestLibrary_postReadersSetTheMarks: each exported function of social that returns a post calls markItems, but the writes, the converter of one row and the history of the versions, whose row has the mark of its own commit.
func TestLibrary_postReadersSetTheMarks(t *testing.T) {
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library") {
		if f.pkg != "library/extensions/social" {
			continue
		}
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || fn.Type.Results == nil || !namesIdent(fn.Type.Results, "Post") {
				continue
			}
			if !callsFunc(fn.Body, "markItems") {
				got = append(got, fn.Name.Name)
			}
		}
	}
	sort.Strings(got)
	want := []string{"CreateComment", "CreatePost", "CreateQuote", "CreateRepost", "EditPost", "GetEditHistoryPosts", "SocialItemToPost"}
	if !slices.Equal(got, want) {
		t.Errorf("the functions of social that return a post with no call of markItems are %v, want only %v: a reader sets the marks in its load", got, want)
	}
}

// namesIdent reports whether a node holds an identifier of the name.
func namesIdent(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// callsFunc reports whether a body calls the function of the name.
func callsFunc(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == name {
				found = true
			}
		}
		return !found
	})
	return found
}
