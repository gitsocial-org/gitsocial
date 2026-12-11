// default_branch_gate_test.go - The gate that holds the known default branch of a repository to one rule and one reader
package gitmsg

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneDefaultBranch: in the non-test Go files of the library and the CLI, only git.KnownDefaultBranch has the literal "master" and only git.DefaultBranch has a literal with origin/HEAD; no Go file, a test included, names GetDefaultBranch.
func TestLibrary_oneDefaultBranch(t *testing.T) {
	root := moduleRoot(t)
	for _, f := range parseGateFiles(t, root, "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				text, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if text == "master" && (f.pkg != gitPkg || owner != "KnownDefaultBranch") {
					t.Errorf("%s/%s: %s has the literal \"master\": use git.KnownDefaultBranch", f.pkg, f.name, owner)
				}
				if strings.Contains(text, "origin/HEAD") && (f.pkg != gitPkg || owner != "DefaultBranch") {
					t.Errorf("%s/%s: %s reads origin/HEAD: use git.DefaultBranch", f.pkg, f.name, owner)
				}
				return true
			})
		}
	}
	for _, dir := range []string{"library", "cli"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "GetDefaultBranch" {
					t.Errorf("%s names GetDefaultBranch: use git.DefaultBranch", rel)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}
