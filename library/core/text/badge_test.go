// badge_test.go - Tests of the function that removes the verified glyph from a text
package text

import "testing"

// TestWithoutBadge: a name with the glyph at each place gives the name with no glyph, and a name with none stays.
func TestWithoutBadge(t *testing.T) {
	for in, want := range map[string]string{
		"Mallory ⚿":     "Mallory ",
		"⚿Mallory⚿⚿":    "Mallory",
		"Ann":           "Ann",
		"":              "",
		"Ann ⚿ <a@b.c>": "Ann  <a@b.c>",
	} {
		if got := WithoutBadge(in); got != want {
			t.Errorf("WithoutBadge(%q) = %q, want %q", in, got, want)
		}
	}
	if Badge != "\u26bf" {
		t.Errorf("Badge = %q, want U+26BF", Badge)
	}
}
