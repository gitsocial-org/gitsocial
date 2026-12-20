// badge_test.go - Tests that the CLI prints no verified glyph that a user gives in a name
package main

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestFormatAuthorWithVerification_nameWithTheBadge: a name with the glyph prints with no glyph when the commit has no mark.
func TestFormatAuthorWithVerification_nameWithTheBadge(t *testing.T) {
	got := FormatAuthorWithVerification("Mallory \u26bf", "mallory@example.test", protocol.CommitKey{})
	if strings.Contains(got, "\u26bf") {
		t.Errorf("FormatAuthorWithVerification() = %q, want no glyph", got)
	}
}
