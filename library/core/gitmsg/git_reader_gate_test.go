// git_reader_gate_test.go - The gates that hold a fact that git gives to one reader of core/git
package gitmsg

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"testing"
)

// literalPlaces gives, for each of the texts, each <package>/<file>:<function> of the non-test Go files of the library and the CLI that has it as a string literal.
func literalPlaces(t *testing.T, texts ...string) map[string][]string {
	t.Helper()
	places := map[string][]string{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if text, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(texts, text) {
						places[text] = append(places[text], f.pkg+"/"+f.name+":"+owner)
					}
				}
				return true
			})
		}
	}
	return places
}

// TestLibrary_oneGitDirReader: in the non-test source of the library and the CLI, only git.AbsoluteGitDir has the literal --absolute-git-dir, only git.IsRepository has --git-dir, and only the LFS store reader git.commonGitDir and gitmsg.readRoot have --git-common-dir.
func TestLibrary_oneGitDirReader(t *testing.T) {
	places := literalPlaces(t, "--absolute-git-dir", "--git-dir", "--git-common-dir")
	for flag, c := range map[string]struct {
		want []string
		hint string
	}{
		"--absolute-git-dir": {[]string{gitPkg + "/operations.go:AbsoluteGitDir"}, "read the git directory with git.AbsoluteGitDir"},
		"--git-dir":          {[]string{gitPkg + "/operations.go:IsRepository"}, "read the git directory with git.AbsoluteGitDir, or a repository with git.IsRepository"},
		"--git-common-dir":   {[]string{gitPkg + "/lfs.go:commonGitDir", gitmsgPkg + "/workspace.go:readRoot"}, "read the common git directory from ws.CommonDir"},
	} {
		if got := places[flag]; !slices.Equal(got, c.want) {
			t.Errorf("%s is at %v, want only %v: %s", flag, got, c.want, c.hint)
		}
	}
}

// TestLibrary_oneAncestorCheck: in the non-test source of the library and the CLI, only git.IsAncestor and the git process of core/objstore/helper_push.go have the literal --is-ancestor.
func TestLibrary_oneAncestorCheck(t *testing.T) {
	want := []string{gitPkg + "/operations.go:IsAncestor", "library/core/objstore/helper_push.go:isAncestor"}
	if got := literalPlaces(t, "--is-ancestor")["--is-ancestor"]; !slices.Equal(got, want) {
		t.Errorf("--is-ancestor is at %v, want only %v: check an ancestor with git.IsAncestor", got, want)
	}
}
