// person_field_gate_test.go - The gate that holds a person of a value to one field
package gitmsg

import (
	"go/ast"
	"slices"
	"sort"
	"strings"
	"testing"
)

// personFieldsAllowed holds each struct type that keeps the name and the email of a person as two flat fields, by its prefix, with its reason.
func personFieldsAllowed() map[string]string {
	return map[string]string{
		"library/core/cache.Commit.Author":                          "a row of the cache: the two columns of its person",
		"library/core/cache.ResolvedMeta.Author":                    "a row of the cache: the two columns of its person",
		"library/core/cache.TrailerRef.Author":                      "a row of the cache: the two columns of its person",
		"library/core/cache.VirtualCommit.Author":                   "a row of the cache: the two columns of its person",
		"library/core/protocol.Origin.Author":                       "the fields origin-author-name and origin-author-email of a message",
		"library/core/search.Item.Author":                           "a type whose JSON tags give its keys in snake case",
		"library/extensions/memo.MemoItem.Author":                   "the row of an item: the two columns of its person",
		"library/extensions/pm.PMItem.Author":                       "the row of an item: the two columns of its person",
		"library/extensions/pm.PMItem.Editor":                       "the row of an item: the two columns of its person",
		"library/extensions/pm.PMItem.GitAuthor":                    "the row of an item: the two columns of its person",
		"library/extensions/release.ReleaseItem.Author":             "the row of an item: the two columns of its person",
		"library/extensions/review.GetPRVersions.rawVersion.Author": "the scan of a version row",
		"library/extensions/review.PRVersion.Author":                "a type whose JSON tags give its keys in snake case",
		"library/extensions/review.ReviewItem.Actor":                "the row of an item: the two columns of its person",
		"library/extensions/review.ReviewItem.Author":               "the row of an item: the two columns of its person",
		"library/extensions/review.ReviewItem.Editor":               "the row of an item: the two columns of its person",
		"library/extensions/review.ReviewItem.GitAuthor":            "the row of an item: the two columns of its person",
		"library/extensions/review.VersionAwareReview.Reviewer":     "a type whose JSON tags give its keys in snake case",
		"library/extensions/social.SocialItem.Author":               "the row of an item: the two columns of its person",
		"library/extensions/social.SocialItem.Editor":               "the row of an item: the two columns of its person",
	}
}

// TestLibrary_onePersonField: in the non-test source of the library and the CLI, outside the forge types of library/import, no struct type, of the package level or local, has a pair of fields <P>Name and <P>Email for a prefix <P> that is not empty, in any case of its first letter: a person of a value is one field of type resolve.Author; the types of personFieldsAllowed are excepted, and each entry of that list is in the code.
func TestLibrary_onePersonField(t *testing.T) {
	allowed := personFieldsAllowed()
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
			prefix, ok := strings.CutSuffix(name, "Name")
			if !ok || prefix == "" || !slices.Contains(names, prefix+"Email") {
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
		if f.pkg == "library/import" || strings.HasPrefix(f.pkg, "library/import/") {
			continue
		}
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
			t.Errorf("an entry of personFieldsAllowed is not in the code, remove it: %s", key)
		}
	}
	if len(got) > 0 {
		t.Errorf("%d struct types hold a person as two flat fields, want none: use one field of type resolve.Author\n  %s", len(got), strings.Join(got, "\n  "))
	}
}
