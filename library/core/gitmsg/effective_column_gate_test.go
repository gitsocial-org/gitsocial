// effective_column_gate_test.go - The gate that holds the author and time of an SQL query to the generated columns of core_commits
package gitmsg

import (
	"go/ast"
	"go/token"
	"regexp"
	"testing"
)

// authorColumns matches an SQL text that names a stored column of the shown or the actor author: an origin or a display column.
var authorColumns = regexp.MustCompile(`(?i)\b(origin_author_name|origin_author_email|origin_time|display_author_name|display_author_email|display_time)\b`)

// TestLibrary_effectiveColumns: outside core/cache/db.go, which defines the generated columns, and core/cache/commits.go, their one writer, no string literal of a non-test Go file of the library or the CLI names an origin or a display column.
func TestLibrary_effectiveColumns(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/cache" && (f.name == "db.go" || f.name == "commits.go") {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && authorColumns.MatchString(lit.Value) {
				t.Errorf("%s/%s reads a stored author column: read the effective_* columns for the shown author and the actor_* columns for the actor", f.pkg, f.name)
			}
			return true
		})
	}
}
