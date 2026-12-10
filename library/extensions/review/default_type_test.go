// default_type_test.go - Tests of the type that the review reader gives a message with no type
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestMessageToReviewItem_typeOfResolve: a review message with no type and one with an unknown type have the type of resolve.ItemType.
func TestMessageToReviewItem_typeOfResolve(t *testing.T) {
	row := cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://example.test/o/r", Hash: "a10000000000"}, Branch: ReviewBranch}
	for _, typ := range []string{"", "unknown-type"} {
		msg := &protocol.Message{Header: protocol.Header{Ext: "review", Fields: map[string]string{"type": typ}}}
		if got, want := MessageToReviewItem(msg, row).Type, resolve.ItemType("review", typ); got != want {
			t.Errorf("type of %q = %q, want %q", typ, got, want)
		}
	}
}
