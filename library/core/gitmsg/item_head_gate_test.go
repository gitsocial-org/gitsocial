// item_head_gate_test.go - The gates that hold the eight values to one head and a label to a text
package gitmsg

import (
	"go/ast"
	"slices"
	"sort"
	"strings"
	"testing"
)

// headValues holds each value of the extension API that embeds resolve.ItemHead, and reports if it has a title: a value with a title declares Subject and Body, and a value with none declares Content.
func headValues() map[string]bool {
	return map[string]bool{
		"library/extensions/memo.Memo":          true,
		"library/extensions/pm.Issue":           true,
		"library/extensions/pm.Milestone":       true,
		"library/extensions/pm.Sprint":          true,
		"library/extensions/release.Release":    true,
		"library/extensions/review.Feedback":    false,
		"library/extensions/review.PullRequest": true,
		"library/extensions/social.Post":        false,
	}
}

// TestLibrary_itemHead: in the non-test source of the library and the CLI, resolve.ItemHead has its nine fields and no method, each of the eight values embeds it, no struct type that embeds it declares a field with the name of one of its fields, which would take the JSON key with no compile error, and a value gives its text as Subject and Body when it has a title and as Content when it has none, not as both.
func TestLibrary_itemHead(t *testing.T) {
	const resolvePkg = "library/core/resolve"
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	var head []string
	var got []string
	for _, f := range files {
		if f.pkg != resolvePkg {
			continue
		}
		for _, decl := range f.ast.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if named, ok := spec.(*ast.TypeSpec); ok && named.Name.Name == "ItemHead" {
						if st, ok := named.Type.(*ast.StructType); ok {
							for _, field := range st.Fields.List {
								for _, name := range field.Names {
									head = append(head, name.Name)
								}
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil && namesIdent(d.Recv, "ItemHead") {
					got = append(got, resolvePkg+".ItemHead has the method "+d.Name.Name)
				}
			}
		}
	}
	if want := []string{"ID", "Repository", "Branch", "Author", "Timestamp", "Labels", "Origin", "IsEdited", "IsRetracted"}; !slices.Equal(head, want) {
		t.Fatalf("fields of resolve.ItemHead = %v, want %v", head, want)
	}
	embeds := map[string][]string{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			owner := f.pkg
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner += "." + funcName(fn, f.name)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				named, ok := n.(*ast.TypeSpec)
				if !ok {
					return true
				}
				st, ok := named.Type.(*ast.StructType)
				if !ok {
					return true
				}
				embedded := false
				for _, field := range st.Fields.List {
					if len(field.Names) > 0 {
						continue
					}
					if sel, ok := field.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "ItemHead" {
						if x, ok := sel.X.(*ast.Ident); ok && f.imports[x.Name] == resolvePkg {
							embedded = true
						}
					}
				}
				if !embedded {
					return true
				}
				key := owner + "." + named.Name.Name
				embeds[key] = []string{}
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						embeds[key] = append(embeds[key], name.Name)
						if slices.Contains(head, name.Name) {
							got = append(got, key+" declares the head field "+name.Name)
						}
					}
				}
				return true
			})
		}
	}
	for value, titled := range headValues() {
		fields, ok := embeds[value]
		if !ok {
			got = append(got, value+" does not embed resolve.ItemHead")
			continue
		}
		subject, body, content := slices.Contains(fields, "Subject"), slices.Contains(fields, "Body"), slices.Contains(fields, "Content")
		if titled && (!subject || !body || content) {
			got = append(got, value+" has a title and does not declare Subject and Body with no Content")
		}
		if !titled && (subject || body || !content) {
			got = append(got, value+" has no title and does not declare Content with no Subject and no Body")
		}
	}
	sort.Strings(got)
	if len(got) > 0 {
		t.Errorf("the item head has %d violations, want none\n  %s", len(got), strings.Join(got, "\n  "))
	}
}

// TestLibrary_labelIsAText: in the non-test source of the library and the CLI, no struct type has the two fields Scope and Value: a label is the text of the message, and pm.LabelScope gives its scope.
func TestLibrary_labelIsAText(t *testing.T) {
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			named, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := named.Type.(*ast.StructType)
			if !ok {
				return true
			}
			var names []string
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					names = append(names, name.Name)
				}
			}
			if slices.Contains(names, "Scope") && slices.Contains(names, "Value") {
				got = append(got, f.pkg+"."+named.Name.Name)
			}
			return true
		})
	}
	sort.Strings(got)
	if len(got) > 0 {
		t.Errorf("struct types with the fields Scope and Value = %v, want none: a label is a text", got)
	}
}
