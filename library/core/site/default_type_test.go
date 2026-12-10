// default_type_test.go - Tests of the glyph of a reference chip whose target has no type
package site

import "testing"

// TestSiteRefGlyph_defaultTypeOfTheBranch: a reference with no target type takes the glyph of the type of resolve.ItemType for the extension of its hint, an issue for no hint, and an unknown type keeps its own glyph.
func TestSiteRefGlyph_defaultTypeOfTheBranch(t *testing.T) {
	for _, tc := range []struct{ ref, typ, want string }{
		{"#commit:d10000000000@gitmsg/review", "", "pull-request"},
		{"#commit:d10000000000@gitmsg/release", "", "release"},
		{"#commit:d10000000000", "", "issue"},
		{"#commit:d10000000000@gitmsg/social", "", "post"},
		{"#commit:d10000000000@gitmsg/review", "unknown-type", "unknown-type"},
	} {
		if got, want := siteRefGlyph(tc.ref, tc.typ), sitePageTypeGlyph(tc.want); got != want {
			t.Errorf("siteRefGlyph(%q, %q) = %q, want %q", tc.ref, tc.typ, got, want)
		}
	}
}
