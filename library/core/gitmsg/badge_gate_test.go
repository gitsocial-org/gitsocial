// badge_gate_test.go - The gate that keeps the verified glyph in one constant of core/text
package gitmsg

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestLibrary_oneBadge: in the non-test source of the library and the CLI, a string or rune literal with the verified glyph is only text.Badge and the key of the ASCII map of the TUI; each other place uses text.Badge, and text.WithoutBadge removes the glyph from a text of a user.
func TestLibrary_oneBadge(t *testing.T) {
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || (lit.Kind != token.STRING && lit.Kind != token.CHAR) {
					return true
				}
				if value, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(value, "\u26bf") {
					got = append(got, f.pkg+"/"+f.name+":"+owner)
				}
				return true
			})
		}
	}
	want := []string{"library/core/text/badge.go:", "library/tui/tuicore/util_compat.go:"}
	if !slices.Equal(got, want) {
		t.Errorf("the verified glyph is at %v, want only %v: use text.Badge, and text.WithoutBadge for a text of a user", got, want)
	}
}
