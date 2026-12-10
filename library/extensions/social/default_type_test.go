// default_type_test.go - Tests of the type that a post gives an item with no type
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestSocialItemToPost_typeOfResolve: an item with no type and one with an unknown type have the type of resolve.ItemType of social.
func TestSocialItemToPost_typeOfResolve(t *testing.T) {
	for _, typ := range []string{"", "unknown-type"} {
		got := SocialItemToPost(SocialItem{RepoURL: "https://example.test/o/r", Hash: "e10000000000", Type: typ})
		if want := resolve.ItemType("social", typ); string(got.Type) != want {
			t.Errorf("type of %q = %q, want %q", typ, got.Type, want)
		}
	}
}
