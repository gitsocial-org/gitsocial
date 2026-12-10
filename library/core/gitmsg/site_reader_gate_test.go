// site_reader_gate_test.go - The gate that holds the pages of the site to the one reader of a message value
package gitmsg

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// siteHandRefTexts are the texts of a regexp that capture the hash of a reference or the name of a branch.
var siteHandRefTexts = []string{"commit:(", "]([0-9a-f]", "branch:("}

// siteHandCutTexts are the reference parts and the canceled prefix that a strings call cuts by hand, as the exact text of a literal or of a text joined by +.
var siteHandCutTexts = []string{"#commit:", "commit:", "#branch:", "branch:", "cancel"}

// isCanceledText reports whether a literal is a spelling of the canceled state, which only resolve.IsCanceled compares; it matches by prefix, as the misspell linter rewrites one spelling.
func isCanceledText(lit *ast.BasicLit) bool {
	text, err := strconv.Unquote(lit.Value)
	return err == nil && lit.Kind == token.STRING && strings.HasPrefix(text, "cancel")
}

// TestLibrary_siteReadsThroughResolve: the non-test source of library/core/site holds no hand reader of siteHandReaders.
func TestLibrary_siteReadsThroughResolve(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library/core/site")
	if len(files) == 0 {
		t.Fatal("no file in library/core/site: the gate reads nothing")
	}
	for _, f := range files {
		if f.pkg == "library/core/site" {
			for _, msg := range siteHandReaders(f) {
				t.Error(msg)
			}
		}
	}
}

// siteHandReaders lists the hand readers of a file: a call of time.Parse, protocol.ParseRef or protocol.StripRepoFromRef, a regexp that captures a hash or a branch name, a strings call that cuts a reference part or the cancel prefix, a compare of the Ref of a section or of a state with a canceled spelling, a read of the Metadata of a reference outside protocol.UnquoteContent, and a read of a type field outside resolve.ItemType.
func siteHandReaders(f gateFile) []string {
	var out []string
	fail := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	pkgOf := func(x ast.Expr) string {
		if id, ok := x.(*ast.Ident); ok {
			return f.imports[id.Name]
		}
		return ""
	}
	allowed := map[ast.Node]bool{}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, name := pkgOf(sel.X), sel.Sel.Name
		switch {
		case pkg == "time" && strings.HasPrefix(name, "Parse") && name != "ParseDuration":
			fail("%s/%s calls time.%s: read a time with resolve.ParseTime", f.pkg, f.name, name)
		case pkg == "library/core/protocol" && (name == "ParseRef" || name == "StripRepoFromRef"):
			fail("%s/%s calls protocol.%s: read a reference with resolve.RefKey, RefTarget or BranchTarget", f.pkg, f.name, name)
		case pkg == "library/core/protocol" && name == "UnquoteContent", pkg == "library/core/resolve" && name == "ItemType":
			for _, arg := range call.Args {
				allowed[arg] = true
			}
		case pkg == "regexp" || pkg == "strings":
			for _, arg := range call.Args {
				text, ok := concatText(arg)
				if !ok {
					continue
				}
				if pkg == "regexp" && slices.ContainsFunc(siteHandRefTexts, func(s string) bool { return strings.Contains(text, s) }) {
					fail("%s/%s has the regexp %q: read a reference with resolve.RefKey or BranchTarget", f.pkg, f.name, text)
				}
				if pkg == "strings" && slices.Contains(siteHandCutTexts, text) {
					fail("%s/%s cuts %q by hand: read a reference with resolve.RefKey or BranchTarget", f.pkg, f.name, text)
				}
			}
		}
		return true
	})
	ast.Inspect(f.ast, func(n ast.Node) bool {
		if allowed[n] {
			return false
		}
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if n.Sel.Name == "Metadata" {
				fail("%s/%s reads the Metadata of a reference: read the quoted text with protocol.UnquoteContent", f.pkg, f.name)
			}
		case *ast.BinaryExpr:
			if n.Op != token.EQL && n.Op != token.NEQ {
				break
			}
			for _, side := range []ast.Expr{n.X, n.Y} {
				if sel, ok := side.(*ast.SelectorExpr); ok && sel.Sel.Name == "Ref" {
					fail("%s/%s compares the Ref of a section: find the section with resolve.RefSection", f.pkg, f.name)
				}
				if lit, ok := side.(*ast.BasicLit); ok && isCanceledText(lit) {
					fail("%s/%s compares a state with %s: compare it with resolve.IsCanceled", f.pkg, f.name, lit.Value)
				}
			}
		case *ast.CaseClause:
			for _, expr := range n.List {
				if lit, ok := expr.(*ast.BasicLit); ok && isCanceledText(lit) {
					fail("%s/%s compares a state with %s: compare it with resolve.IsCanceled", f.pkg, f.name, lit.Value)
				}
			}
		case *ast.IndexExpr:
			if lit, ok := n.Index.(*ast.BasicLit); ok && lit.Value == `"type"` {
				fail("%s/%s reads a type field by hand: read it with resolve.ItemType", f.pkg, f.name)
			}
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && len(n.Args) == 2 && strings.HasPrefix(id.Name, "page") {
				if lit, ok := n.Args[1].(*ast.BasicLit); ok && lit.Value == `"type"` {
					fail("%s/%s reads a type field with %s: read it with resolve.ItemType", f.pkg, f.name, id.Name)
				}
			}
		}
		return true
	})
	return out
}

// TestLibrary_siteReadsThroughResolve_samples: siteHandReaders refuses each sample hand reader and accepts each read through its owner.
func TestLibrary_siteReadsThroughResolve_samples(t *testing.T) {
	imports := map[string]string{"protocol": "library/core/protocol", "resolve": "library/core/resolve", "strings": "strings", "regexp": "regexp", "time": "time"}
	check := func(stmt string) int {
		src := "package site\nfunc sample(msg *protocol.Message, ref protocol.Ref, val, state string) any {\n" + stmt + "\nreturn nil\n}\n"
		file, err := parser.ParseFile(token.NewFileSet(), "sample.go", src, 0)
		if err != nil {
			t.Fatalf("parse %q: %v", stmt, err)
		}
		return len(siteHandReaders(gateFile{pkg: "library/core/site", name: "sample.go", ast: file, imports: imports}))
	}
	for _, stmt := range []string{
		"_, _ = time.Parse(time.RFC3339, val)",
		"_ = protocol.ParseRef(val)",
		"_ = protocol.StripRepoFromRef(val)",
		"_ = regexp.MustCompile(`commit:([0-9a-f]{7,40})`)",
		"_, _ = strings.CutPrefix(val, \"branch:\")",
		"_ = strings.TrimPrefix(val, \"#\"+\"commit:\")",
		"for _, r := range msg.References { if r.Ref == val { return r } }",
		"for _, r := range msg.References { if val != r.Ref { return r } }",
		"_ = state == \"cancel" + "led\"",
		"switch state { case \"canceled\": return nil }",
		"_ = strings.HasPrefix(state, \"cancel\")",
		"_ = ref.Metadata",
		"_ = ref.Fields[\"type\"]",
	} {
		if check(stmt) != 1 {
			t.Errorf("siteHandReaders does not refuse %q one time", stmt)
		}
	}
	for _, stmt := range []string{
		"_, _ = resolve.ParseTime(val)",
		"_, _ = resolve.RefSection(val, msg.References, \"\")",
		"_ = resolve.IsCanceled(state)",
		"_ = protocol.UnquoteContent(ref.Metadata)",
		"_ = resolve.ItemType(\"pm\", ref.Fields[\"type\"])",
		"_ = strings.HasPrefix(val, \"../index.html#commit:\")",
		"_ = strings.ReplaceAll(val, \"press q to \"+\"cancel\", \"\")",
	} {
		if n := check(stmt); n != 0 {
			t.Errorf("siteHandReaders refuses the read through the owner %q", stmt)
		}
	}
}
