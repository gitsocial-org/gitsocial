// virtual_key_test.go - Tests of the key of a virtual item
package social

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCreateVirtualSocialItem_hintOutOfTheGrammar: a section whose reference has a branch hint that the grammar refuses still gives a virtual item, keyed by its repository and hash, under its hint as the branch, as the edits reference of a version row.
func TestCreateVirtualSocialItem_hintOutOfTheGrammar(t *testing.T) {
	ref := protocol.Ref{Ext: "social", Time: time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339), Ref: "https://example.test/o/r#commit:abc123def456@feature+x", Metadata: "> content"}
	got := createVirtualSocialItem(ref, "https://example.test/o/w", "gitmsg/social")
	if got == nil {
		t.Fatal("createVirtualSocialItem = nil, want a virtual item")
	}
	if got.RepoURL != "https://example.test/o/r" || got.Hash != "abc123def456" || got.Branch != "feature+x" {
		t.Errorf("key = %s %s %s, want https://example.test/o/r abc123def456 feature+x", got.RepoURL, got.Hash, got.Branch)
	}
}
