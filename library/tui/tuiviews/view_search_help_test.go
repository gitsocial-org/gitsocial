// view_search_help_test.go - Tests that the search help names only forms that the search reads as it says
package tuiviews

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestSearchHelp_formsOfTheSearch checks that a "Same as" row of the search help names a form with the filter key of its equal, and that no row shows an @name form, which the search reads as text.
func TestSearchHelp_formsOfTheSearch(t *testing.T) {
	v := NewSearchHelpView()
	v.Activate(nil)
	for _, line := range v.lines {
		text := strings.TrimSpace(ansi.Strip(line))
		form, desc, _ := strings.Cut(text, "  ")
		for _, token := range resolve.ParseSearch(form).Tokens {
			if token.Key == "@" {
				t.Errorf("row %q shows %s, which the search reads as text", text, token.Text)
			}
		}
		if _, equal, ok := strings.Cut(strings.TrimSpace(desc), "Same as "); ok {
			equal, _, _ = strings.Cut(equal, " ")
			got, want := resolve.ParseSearch(form).Tokens[0].Key, resolve.ParseSearch(equal).Tokens[0].Key
			if got != want {
				t.Errorf("row %q: %s has the filter key %q, %s has %q", text, form, got, equal, want)
			}
		}
	}
}
