// equal_types_gate_test.go - The gate that refuses a second struct type with the fields of another
package gitmsg

import (
	"go/ast"
	"go/parser"
	"go/types"
	"slices"
	"sort"
	"strings"
	"testing"
)

// equalTypesAllowed holds each group of struct types of core and the extensions that have the same fields and stay apart, with its reason.
func equalTypesAllowed() map[string]string {
	return map[string]string{
		"library/core/cache.Contributor = library/core/notifications.Actor = library/core/resolve.Author":                                             "the person of a contributor row, of a notification and of a value; one type is the form of the model",
		"library/extensions/social.CreateCommentOptions = library/extensions/social.CreatePostOptions = library/extensions/social.CreateQuoteOptions": "the options of three writers: a new option of one writer does not reach the two others",
	}
}

// TestLibrary_noEqualStructTypes: in the non-test source of library/core and library/extensions, no two struct types of the package level with two or more fields have the same field names, types and tags, the groups of equalTypesAllowed excepted, and each group of that list is in the code.
func TestLibrary_noEqualStructTypes(t *testing.T) {
	groups := map[string][]string{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library/core", "library/extensions") {
		for _, decl := range f.ast.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				named, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := named.Type.(*ast.StructType)
				if !ok || st.Fields.NumFields() < 2 {
					continue
				}
				var fields []string
				for _, field := range st.Fields.List {
					tag := ""
					if field.Tag != nil {
						tag = " " + field.Tag.Value
					}
					typ := qualifiedType(field.Type, f)
					if len(field.Names) == 0 {
						fields = append(fields, typ+tag)
					}
					for _, name := range field.Names {
						fields = append(fields, name.Name+" "+typ+tag)
					}
				}
				key := strings.Join(fields, "; ")
				groups[key] = append(groups[key], f.pkg+"."+named.Name.Name)
			}
		}
	}
	allowed := equalTypesAllowed()
	var got []string
	for _, names := range groups {
		if len(names) > 1 {
			sort.Strings(names)
			got = append(got, strings.Join(names, " = "))
		}
	}
	sort.Strings(got)
	want := make([]string, 0, len(allowed))
	for group := range allowed {
		want = append(want, group)
	}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("the groups of struct types with the same fields are %d, want the %d of equalTypesAllowed: use the one type, or add the group with its reason\n  got:  %s\n  want: %s", len(got), len(want), strings.Join(got, "\n        "), strings.Join(want, "\n        "))
	}
}

// qualifiedType renders the type of a field in one pass: each package name as its import path, each local type name with the package of the file, and no name of a field or a parameter of an inline type.
func qualifiedType(expr ast.Expr, f gateFile) string {
	list := func(fields *ast.FieldList, sep string) string {
		if fields == nil {
			return ""
		}
		var parts []string
		for _, field := range fields.List {
			typ := qualifiedType(field.Type, f)
			if sep == "; " {
				for _, name := range field.Names {
					parts = append(parts, name.Name+" "+typ)
				}
				if len(field.Names) > 0 {
					continue
				}
			}
			parts = append(parts, slices.Repeat([]string{typ}, max(1, len(field.Names)))...)
		}
		return strings.Join(parts, sep)
	}
	switch e := expr.(type) {
	case *ast.Ident:
		if types.Universe.Lookup(e.Name) != nil {
			return e.Name
		}
		return f.pkg + "." + e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && f.imports[x.Name] != "" {
			return f.imports[x.Name] + "." + e.Sel.Name
		}
	case *ast.StarExpr:
		return "*" + qualifiedType(e.X, f)
	case *ast.ParenExpr:
		return qualifiedType(e.X, f)
	case *ast.Ellipsis:
		return "..." + qualifiedType(e.Elt, f)
	case *ast.ArrayType:
		if e.Len != nil {
			return "[" + types.ExprString(e.Len) + "]" + qualifiedType(e.Elt, f)
		}
		return "[]" + qualifiedType(e.Elt, f)
	case *ast.MapType:
		return "map[" + qualifiedType(e.Key, f) + "]" + qualifiedType(e.Value, f)
	case *ast.ChanType:
		return "chan " + qualifiedType(e.Value, f)
	case *ast.IndexExpr:
		return qualifiedType(e.X, f) + "[" + qualifiedType(e.Index, f) + "]"
	case *ast.IndexListExpr:
		args := make([]string, len(e.Indices))
		for i, index := range e.Indices {
			args[i] = qualifiedType(index, f)
		}
		return qualifiedType(e.X, f) + "[" + strings.Join(args, ", ") + "]"
	case *ast.StructType:
		return "struct{" + list(e.Fields, "; ") + "}"
	case *ast.FuncType:
		text := "func(" + list(e.Params, ", ") + ")"
		if results := list(e.Results, ", "); results != "" {
			text += " " + results
		}
		return text
	}
	return types.ExprString(expr)
}

// TestQualifiedType_onePrefixForEachName: the text of a field type has the package of each type name one time, of an exported and an unexported local name, of a name that is two times in the type and of a name that starts another, and no prefix on a field name of an inline struct.
func TestQualifiedType_onePrefixForEachName(t *testing.T) {
	f := gateFile{pkg: "p", imports: map[string]string{"q": "lib/q"}}
	for expr, want := range map[string]string{
		"map[RepoID]RepoID":       "map[p.RepoID]p.RepoID",
		"map[q.RepoID]q.RepoID":   "map[lib/q.RepoID]lib/q.RepoID",
		"map[Post]PostType":       "map[p.Post]p.PostType",
		"itemKey":                 "p.itemKey",
		"[]*q.Item":               "[]*lib/q.Item",
		"q.Null[q.RepoID]":        "lib/q.Null[lib/q.RepoID]",
		"struct{ Name string }":   "struct{Name string}",
		"func(Name itemKey) bool": "func(p.itemKey) bool",
		"string":                  "string",
	} {
		parsed, err := parser.ParseExpr(expr)
		if err != nil {
			t.Fatalf("parse %s: %v", expr, err)
		}
		if got := qualifiedType(parsed, f); got != want {
			t.Errorf("qualifiedType(%s) = %s, want %s", expr, got, want)
		}
	}
}
