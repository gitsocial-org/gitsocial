// adopted_author_test.go - Tests of the original author of an adopted issue
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestPMItemToIssue_adoptedOriginalByCommitKey: the section of the original is found by its commit key, so an adopts hint of another text still gives the original author and time.
func TestPMItemToIssue_adoptedOriginalByCommitKey(t *testing.T) {
	item := PMItem{
		RepoURL: "https://example.test/o/w", Hash: "c10000000000", Branch: "gitmsg/pm", Type: "issue", State: "open",
		Adopts:      "https://example.test/o/f#commit:e10000000000@a",
		AdoptedRefs: []protocol.Ref{{Ext: "pm", Author: "Ann", Email: "ann@example.test", Time: "2025-03-01T10:00:00Z", Ref: "https://example.test/o/f#commit:e10000000000@b", V: "0.1.0"}},
	}
	issue := PMItemToIssue(item)
	if issue.OriginalAuthor == nil || issue.OriginalAuthor.Name != "Ann" || issue.OriginalAuthor.Email != "ann@example.test" {
		t.Fatalf("OriginalAuthor = %+v, want Ann <ann@example.test>", issue.OriginalAuthor)
	}
	if want := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC); !issue.OriginalTime.Equal(want) {
		t.Errorf("OriginalTime = %v, want %v", issue.OriginalTime, want)
	}
}
