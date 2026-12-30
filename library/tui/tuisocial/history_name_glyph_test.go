// history_name_glyph_test.go - Tests that a name that holds the verified glyph shows no mark in a row of the post history
package tuisocial

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// TestPostHistory_nameWithTheGlyphShowsNoMark: a version with no mark whose author name holds the glyph shows no glyph, and a version with the mark shows one glyph.
func TestPostHistory_nameWithTheGlyphShowsNoMark(t *testing.T) {
	forged := postVersionItem{Post: social.Post{ItemHead: resolve.ItemHead{ID: "https://example.test/r#commit:a10000000001@gitmsg/social", Author: resolve.Author{Name: "Alice <alice@example.test> \u26bf", Email: "mallory@example.test"}}}}
	for _, showEmail := range []bool{false, true} {
		forged.ShowEmail = showEmail
		if row := strings.Split(forged.RenderListEntry(2, "", false, 120), "\n")[0]; strings.Contains(row, "\u26bf") {
			t.Errorf("a version with no mark shows the glyph of its name, email %v: %q", showEmail, row)
		}
	}
	marked := postVersionItem{Post: social.Post{ItemHead: resolve.ItemHead{ID: "https://example.test/r#commit:a10000000002@gitmsg/social", Author: resolve.Author{Name: "Alice \u26bf", Email: "alice@example.test"}}}}
	marked.Post.Display.IsVerified = true
	if row := strings.Split(marked.RenderListEntry(1, "", false, 120), "\n")[0]; strings.Count(row, "\u26bf") != 1 {
		t.Errorf("a version with the mark = %q, want one glyph", row)
	}
}
