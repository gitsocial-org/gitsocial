// forge_mark_test.go - Tests of the gray mark of a commit that a forge signed in the card header
package tuicore

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// TestCardHeader_forgeMark: a header with the host of a forge and no author mark writes the glyph in the dim style directly after the name, also for a dimmed card; with both it writes only the green mark, and with no host none.
func TestCardHeader_forgeMark(t *testing.T) {
	gray := Dim.Render(SafeIcon(text.Badge))
	for _, tc := range []struct {
		name          string
		header        CardHeader
		dimmed        bool
		count         int
		after, styled string
	}{
		{"host", CardHeader{Title: "Ada", ForgeSignedHost: "github.com"}, false, 1, "Ada ⚿", gray},
		{"host of a dimmed card", CardHeader{Title: "Ada", ForgeSignedHost: "github.com"}, true, 1, "Ada ⚿", gray},
		{"host and an author mark", CardHeader{Title: "Ada", ForgeSignedHost: "github.com", VerifiedEmail: "ada@example.test"}, false, 1, "Ada ⚿", CardHeader{}.BadgeStyle(false).Render(SafeIcon(text.Badge))},
		{"no host", CardHeader{Title: "Ada"}, false, 0, "Ada", ""},
	} {
		got := RenderCard(Card{Header: tc.header}, CardOptions{Width: 80, WrapWidth: 79, Dimmed: tc.dimmed})
		if n := strings.Count(got, text.Badge); n != tc.count || !strings.HasPrefix(strings.TrimSpace(ansi.Strip(got)), tc.after) || !strings.Contains(got, tc.styled) {
			t.Errorf("%s: header %q has %d marks, want %d after %q in the style %q", tc.name, got, n, tc.count, tc.after, tc.styled)
		}
	}
}
