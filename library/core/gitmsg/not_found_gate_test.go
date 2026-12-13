// not_found_gate_test.go - The gate that holds each reader outside core/cache to the one name of "not found"
package gitmsg

import (
	"go/ast"
	"strconv"
	"testing"
)

// notFoundViolations returns each place of a file outside core/cache that names ErrNoRows of database/sql, under any import name, or imports database/sql with a dot.
func notFoundViolations(f gateFile) []string {
	if f.pkg == cachePkg {
		return nil
	}
	var out []string
	for _, spec := range f.ast.Imports {
		if ipath, _ := strconv.Unquote(spec.Path.Value); ipath == "database/sql" && spec.Name != nil && spec.Name.Name == "." {
			out = append(out, "imports database/sql with a dot: import it by its name")
		}
	}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "ErrNoRows" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && f.imports[x.Name] == "database/sql" {
			out = append(out, "names sql.ErrNoRows: use cache.ErrNotFound")
		}
		return true
	})
	return out
}

// TestLibrary_oneNotFound: in the non-test Go source of the library and the CLI, outside core/cache, no file names sql.ErrNoRows or imports database/sql with a dot; a reader returns and compares cache.ErrNotFound.
func TestLibrary_oneNotFound(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, v := range notFoundViolations(f) {
			t.Errorf("%s/%s %s", f.pkg, f.name, v)
		}
	}
}

// TestLibrary_oneNotFound_samples: notFoundViolations refuses each form of sql.ErrNoRows outside core/cache and accepts cache.ErrNotFound, each other name of database/sql and the old name in core/cache.
func TestLibrary_oneNotFound_samples(t *testing.T) {
	check := func(pkg, imports, body string, names map[string]string) int {
		f := sampleGateFile(t, pkg, "package sample\n"+imports+"func sample(err error) bool {\n"+body+"\nreturn false\n}\n")
		f.imports = names
		return len(notFoundViolations(f))
	}
	plain := map[string]string{"sql": "database/sql", "cache": cachePkg, "errors": "errors"}
	for _, body := range []string{
		`return errors.Is(err, sql.ErrNoRows)`,
		`return err == sql.ErrNoRows`,
		`_ = sql.ErrNoRows`,
	} {
		if check("library/extensions/sample", "", body, plain) != 1 {
			t.Errorf("notFoundViolations does not refuse %q", body)
		}
	}
	if check("cli/gitsocial", "", `return dbsql.ErrNoRows == err`, map[string]string{"dbsql": "database/sql"}) != 1 {
		t.Error("notFoundViolations does not refuse sql.ErrNoRows under another import name")
	}
	if check("library/tui/sample", "import . \"database/sql\"\n", `return err == ErrNoRows`, map[string]string{".": "database/sql"}) != 1 {
		t.Error("notFoundViolations does not refuse a dot import of database/sql")
	}
	for _, body := range []string{
		`return errors.Is(err, cache.ErrNotFound)`,
		`var db *sql.DB; var s sql.NullString; _, _ = db, s`,
		`return err == other.ErrNoRows`,
	} {
		if n := check("library/extensions/sample", "", body, plain); n != 0 {
			t.Errorf("notFoundViolations refuses %q", body)
		}
	}
	if n := check(cachePkg, "", `return err == sql.ErrNoRows`, plain); n != 0 {
		t.Error("notFoundViolations refuses sql.ErrNoRows in core/cache")
	}
}
