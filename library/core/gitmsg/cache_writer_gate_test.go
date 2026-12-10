// cache_writer_gate_test.go - The gates that hold the writes of pm_items and of the list tables to their writers
package gitmsg

import (
	"go/ast"
	"go/token"
	"regexp"
	"testing"
)

var (
	pmItemsInsert   = regexp.MustCompile(`(?is)\b(INSERT|REPLACE)\b(\s+OR\s+\w+)?\s+INTO\s+pm_items\b`)
	listTablesWrite = regexp.MustCompile(`(?is)\b(INSERT(\s+OR\s+\w+)?\s+INTO|REPLACE\s+INTO|DELETE\s+FROM|UPDATE(\s+OR\s+\w+)?)\s+(core_list_repositories|core_lists)\b`)
)

// listTableWriters holds each function that writes the list tables, with what it writes.
func listTableWriters() map[string]string {
	return map[string]string{
		"library/core/cache.writeList":           "one list of a git directory with its members, for InsertList and ReplaceLists",
		"library/core/cache.ReplaceLists":        "the delete of each other list of a git directory",
		"library/core/cache.AddRepositoryToList": "one member that a list add writes between two syncs",
		"library/core/cache.DeleteOldIdentity":   "the delete of each member row of an old identity of the workspace",
	}
}

// concatText returns the text of a string literal, or of a + of string literals with a space for each other operand.
func concatText(expr ast.Expr) (string, bool) {
	if text, ok := stringLit(expr); ok {
		return text, true
	}
	b, ok := expr.(*ast.BinaryExpr)
	if !ok || b.Op != token.ADD {
		return " ", false
	}
	x, xok := concatText(b.X)
	y, yok := concatText(b.Y)
	return x + y, xok || yok
}

// sqlWriters returns the owner of each SQL text of a file that matches a write pattern, a text joined by + included.
func sqlWriters(f gateFile, write *regexp.Regexp) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + ".package-level"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			owner = f.pkg + "." + funcName(fn, f.name)
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr, *ast.BasicLit:
				if text, ok := concatText(n.(ast.Expr)); ok {
					if write.MatchString(text) {
						out = append(out, owner)
					}
					return false
				}
			}
			return true
		})
	}
	return out
}

// TestLibrary_onePMItemsInsert: in the non-test source of the library and the CLI, only pm.InsertPMItems has an SQL text that inserts or replaces a row of pm_items, so each writer of a pm item goes through it.
func TestLibrary_onePMItemsInsert(t *testing.T) {
	found := 0
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, owner := range sqlWriters(f, pmItemsInsert) {
			if owner == "library/extensions/pm.InsertPMItems" {
				found++
				continue
			}
			t.Errorf("%s, in %s, inserts a row of pm_items: write it with pm.InsertPMItems", owner, f.name)
		}
	}
	if found != 1 {
		t.Errorf("pm.InsertPMItems has %d insert texts of pm_items, want one", found)
	}
}

// TestLibrary_listTableWriters: in the non-test source of the library and the CLI, only the functions of listTableWriters have an SQL text that inserts, replaces, deletes or updates a row of core_lists or core_list_repositories; a new statement in a listed writer passes.
func TestLibrary_listTableWriters(t *testing.T) {
	used := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, owner := range sqlWriters(f, listTablesWrite) {
			if _, ok := listTableWriters()[owner]; ok {
				used[owner] = true
				continue
			}
			t.Errorf("%s, in %s, writes a list table: write the lists with cache.ReplaceLists or cache.AddRepositoryToList", owner, f.name)
		}
	}
	for owner := range listTableWriters() {
		if !used[owner] {
			t.Errorf("an entry of listTableWriters is not in the code, remove it: %s", owner)
		}
	}
}
