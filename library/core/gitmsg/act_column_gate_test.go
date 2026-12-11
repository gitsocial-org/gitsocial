// act_column_gate_test.go - The gate that holds each provider and act query to the actor columns
package gitmsg

import (
	"go/ast"
	"go/token"
	"path"
	"regexp"
	"strings"
	"testing"
)

// shownColumns matches a shown column of a resolved view under the alias v, or a shown column of core_commits.
var shownColumns = regexp.MustCompile(`\bv\.(author_name|author_email|timestamp)\b|\beffective_(author_name|author_email|timestamp)\b`)

// ownerCompare matches the one read of a shown column that an act query has: the compare of the author of the target item with the user.
var ownerCompare = regexp.MustCompile(`LOWER\(\w+\.effective_author_email\) = \?`)

// isActQueryFile reports whether a file of the library holds a provider or an act query of a notification.
func isActQueryFile(f gateFile) bool {
	switch {
	case strings.HasPrefix(f.name, "provider") && (strings.HasPrefix(f.pkg, "library/extensions/") || f.pkg == "library/core/notifications"):
		return true
	case f.pkg == "library/extensions/social":
		return f.name == "notification.go" || f.name == "activity.go"
	}
	return false
}

// TestLibrary_actQueriesReadTheActor: a string of a provider file or an act query file names no shown column, other than the compare of the author of the target item with the user, so a notification reads who did the act and when.
func TestLibrary_actQueriesReadTheActor(t *testing.T) {
	files := 0
	for _, f := range parseGateFiles(t, moduleRoot(t), "library") {
		if !isActQueryFile(f) {
			continue
		}
		files++
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if m := shownColumns.FindString(ownerCompare.ReplaceAllString(lit.Value, "")); m != "" {
					t.Errorf("%s: a query reads the shown column %s: read the actor column", path.Join(f.pkg, f.name), m)
				}
			}
			return true
		})
	}
	if files == 0 {
		t.Error("no provider file found: the gate reads nothing")
	}
}
