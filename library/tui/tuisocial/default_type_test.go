// default_type_test.go - Tests of the type that a search card gives an item with no type
package tuisocial

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
)

// TestSearchItemToPost_typeOfResolve: a search item with no type and one with an unknown type have the type of resolve.ItemType of social.
func TestSearchItemToPost_typeOfResolve(t *testing.T) {
	for _, typ := range []string{"", "unknown-type"} {
		got := searchItemToPost(search.Item{RepoURL: "https://example.test/o/r", Hash: "c10000000000", Type: typ})
		if want := resolve.ItemType("social", typ); string(got.Type) != want {
			t.Errorf("type of %q = %q, want %q", typ, got.Type, want)
		}
	}
}
