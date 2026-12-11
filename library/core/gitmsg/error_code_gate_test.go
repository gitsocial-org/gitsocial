// error_code_gate_test.go - The gate that holds each error code that a reader decides on to its constant
package gitmsg

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// readCodeOwners gives each error code that a reader decides on, with the one file that has its constant.
func readCodeOwners() map[string]string {
	return map[string]string{
		"INVALID_ARGUMENT":     "library/core/result/result.go",
		"REPOSITORY_EXISTS":    "library/extensions/social/types.go",
		"REPOSITORY_NOT_FOUND": "library/extensions/social/types.go",
		"INVALID_PARENT":       "library/extensions/pm/types.go",
	}
}

// deadCodes gives the deleted names of a refused argument, each now INVALID_ARGUMENT.
func deadCodes() map[string]bool {
	return map[string]bool{"INVALID_ARGS": true, "INVALID_LIST_ID": true, "EMPTY_CONTENT": true, "INVALID_LABELS": true, "VALIDATION_ERROR": true}
}

// isCodeField reports whether an expression is a selector of a field Code.
func isCodeField(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Code"
}

// isStringLit reports whether an expression is a string literal.
func isStringLit(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
}

// readCodeViolations returns each place of a file that compares a Code field with a string literal, has the literal of a read code outside its owner or a dead code, or tests the text of an error in the TUI.
func readCodeViolations(f gateFile) []string {
	var out []string
	owners, dead := readCodeOwners(), deadCodes()
	ast.Inspect(f.ast, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			if (n.Op == token.EQL || n.Op == token.NEQ) && ((isCodeField(n.X) && isStringLit(n.Y)) || (isCodeField(n.Y) && isStringLit(n.X))) {
				out = append(out, "compares a Code with a literal: use the constant")
			}
		case *ast.SwitchStmt:
			if n.Tag == nil || !isCodeField(n.Tag) {
				return true
			}
			for _, stmt := range n.Body.List {
				for _, expr := range stmt.(*ast.CaseClause).List {
					if isStringLit(expr) {
						out = append(out, "has a case of a Code with a literal: use the constant")
					}
				}
			}
		case *ast.BasicLit:
			text, ok := stringLit(n)
			if !ok {
				return true
			}
			if owner, read := owners[text]; read && owner != f.pkg+"/"+f.name {
				out = append(out, "has the literal "+text+": use the constant of "+owner)
			}
			if dead[text] {
				out = append(out, "has the deleted code "+text+": use result.InvalidArgument")
			}
		case *ast.CallExpr:
			if (f.pkg != "library/tui" && !strings.HasPrefix(f.pkg, "library/tui/")) || !isPkgCall(f, n, "strings", "HasPrefix", "Contains") || len(n.Args) == 0 {
				return true
			}
			if call, ok := n.Args[0].(*ast.CallExpr); ok && len(call.Args) == 0 {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" {
					out = append(out, "tests the text of an error: read the code of the result")
				}
			}
		}
		return true
	})
	return out
}

// TestLibrary_readCodesAreConstants: in the non-test Go source of the library and the CLI, no compare or case of a Code names a string literal, the literal of a read code is only in the file of its constant, no deleted code is left, and no TUI file tests the text of an error.
func TestLibrary_readCodesAreConstants(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, v := range readCodeViolations(f) {
			t.Errorf("%s/%s %s", f.pkg, f.name, v)
		}
	}
}

// TestLibrary_readCodesAreConstants_samples: readCodeViolations refuses each sample form and accepts each read through a constant.
func TestLibrary_readCodesAreConstants_samples(t *testing.T) {
	check := func(pkg, body string) int {
		f := sampleGateFile(t, pkg, "package sample\nfunc sample(res R, err error) bool {\n"+body+"\nreturn false\n}\n")
		return len(readCodeViolations(f))
	}
	for _, body := range []string{
		`return res.Error.Code == "NOT_FOUND"`,
		`return "NOT_FOUND" != res.Error.Code`,
		`switch res.Error.Code { case "NOT_FOUND": return true }`,
		`code := "REPOSITORY_EXISTS"; _ = code`,
		`code := "INVALID_ARGS"; _ = code`,
	} {
		if check("library/extensions/sample", body) != 1 {
			t.Errorf("readCodeViolations does not refuse %q", body)
		}
	}
	for _, pkg := range []string{"library/tui", "library/tui/sample"} {
		if check(pkg, `return strings.HasPrefix(err.Error(), "repository already in the list")`) != 1 {
			t.Errorf("readCodeViolations does not refuse a prefix test of the text of an error in %s", pkg)
		}
	}
	for _, body := range []string{
		`return res.Error.Code == social.CodeRepositoryExists`,
		`switch res.Error.Code { case result.InvalidArgument: return true }`,
		`return strings.Contains(res.Error.Message, "NOT")`,
	} {
		if n := check("library/tui/sample", body); n != 0 {
			t.Errorf("readCodeViolations refuses %q", body)
		}
	}
}
