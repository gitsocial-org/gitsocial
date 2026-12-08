// adopted_author_test.go - Tests of the original author of an adopted pull request
package review

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestReviewItemToPullRequest_adoptedOriginalByCommitKey: the section of the original is found by its commit key, so an adopts hint of another text still gives the original author and time.
func TestReviewItemToPullRequest_adoptedOriginalByCommitKey(t *testing.T) {
	item := ReviewItem{
		RepoURL: "https://example.test/o/w", Hash: "c10000000000", Branch: "gitmsg/review", Type: "pull-request", State: "open",
		Adopts:     "https://example.test/o/f#commit:e10000000000@a",
		References: []protocol.Ref{{Ext: "review", Author: "Ann", Email: "ann@example.test", Time: "2025-03-01T10:00:00Z", Ref: "https://example.test/o/f#commit:e10000000000@b", V: "0.1.0"}},
	}
	pr := ReviewItemToPullRequest(item)
	if pr.OriginalAuthor == nil || pr.OriginalAuthor.Name != "Ann" || pr.OriginalAuthor.Email != "ann@example.test" {
		t.Fatalf("OriginalAuthor = %+v, want Ann <ann@example.test>", pr.OriginalAuthor)
	}
	if want := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC); !pr.OriginalTime.Equal(want) {
		t.Errorf("OriginalTime = %v, want %v", pr.OriginalTime, want)
	}
}
