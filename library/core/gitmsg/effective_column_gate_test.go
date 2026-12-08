// effective_column_gate_test.go - The gate that holds the display author and time of an SQL query to the effective columns of core_commits
package gitmsg

import (
	"go/ast"
	"go/token"
	"regexp"
	"testing"
)

// originCoalesce matches an SQL text that takes an origin column over its git column by hand.
var originCoalesce = regexp.MustCompile(`(?i)COALESCE\(\s*(\w+\.)?origin_`)

// TestLibrary_effectiveColumns: outside core/cache/db.go, which defines the generated columns, no string literal of a non-test Go file of the library or the CLI has COALESCE of an origin column.
func TestLibrary_effectiveColumns(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if f.pkg == "library/core/cache" && f.name == "db.go" {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && originCoalesce.MatchString(lit.Value) {
				t.Errorf("%s/%s takes an origin column by hand: read effective_author_name, effective_author_email or effective_timestamp", f.pkg, f.name)
			}
			return true
		})
	}
}
