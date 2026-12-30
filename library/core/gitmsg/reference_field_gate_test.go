// reference_field_gate_test.go - The gate that holds a reference to another item to one field
package gitmsg

import (
	"go/ast"
	"slices"
	"sort"
	"strings"
	"testing"
)

// referenceFieldsAllowed holds each struct type that keeps the repository and the hash of another item as flat fields, by its prefix, with its reason.
func referenceFieldsAllowed() map[string]string {
	return map[string]string{
		"library/extensions/social.SocialItem.Original": "three states of the stored original: NULL, valid with an empty repository, valid with a repository",
		"library/proposals.Outcome.Mirror":              "the mirror edit of an accept, three keys of its --json output",
	}
}

// TestLibrary_oneReferenceField: in the non-test source of the library and the CLI, no struct type, of the package level or local, has the fields <P>RepoURL and <P>Hash for a prefix <P> that is not empty, in any case of its first letter: a reference to another item is one field of type protocol.ResolvedRef, or cache.RowKey for a row; the types of referenceFieldsAllowed are excepted, and each entry of that list is in the code.
func TestLibrary_oneReferenceField(t *testing.T) {
	allowed := referenceFieldsAllowed()
	used := map[string]bool{}
	var got []string
	check := func(owner string, st *ast.StructType) {
		var names []string
		for _, field := range st.Fields.List {
			for _, name := range field.Names {
				names = append(names, name.Name)
			}
		}
		for _, name := range names {
			prefix, ok := strings.CutSuffix(name, "RepoURL")
			if !ok || prefix == "" || !slices.Contains(names, prefix+"Hash") {
				continue
			}
			key := owner + "." + strings.ToUpper(prefix[:1]) + prefix[1:]
			if _, ok := allowed[key]; ok {
				used[key] = true
				continue
			}
			got = append(got, key)
		}
	}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := f.pkg
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner += "." + funcName(fn, f.name)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if spec, ok := n.(*ast.TypeSpec); ok {
					if st, ok := spec.Type.(*ast.StructType); ok {
						check(owner+"."+spec.Name.Name, st)
					}
				}
				return true
			})
		}
	}
	sort.Strings(got)
	for key := range allowed {
		if !used[key] {
			t.Errorf("an entry of referenceFieldsAllowed is not in the code, remove it: %s", key)
		}
	}
	if len(got) > 0 {
		t.Errorf("%d struct types hold a reference to another item as flat fields, want none: use one field of type protocol.ResolvedRef, or cache.RowKey for a row\n  %s", len(got), strings.Join(got, "\n  "))
	}
}
