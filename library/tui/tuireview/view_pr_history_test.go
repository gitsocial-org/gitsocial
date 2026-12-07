// view_pr_history_test.go - The number of a row of the pull request history is the number that review pr diff takes
package tuireview

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// TestPRHistoryRow_numberOfTheDiffCommand checks that a version row shows the number of its PRVersion and its label, and a proposal row shows Proposal with that number.
func TestPRHistoryRow_numberOfTheDiffCommand(t *testing.T) {
	version := prVersionItem{Version: review.PRVersion{Number: 3, Label: "latest"}}
	if row := version.RenderListEntry(2, "current", false, 120); !strings.Contains(row, "#3  current") {
		t.Errorf("the row of version 3 = %q, want #3  current", row)
	}
	proposal := prVersionItem{Version: review.PRVersion{Number: 2, Label: "proposal", IsProposal: true}}
	if row := proposal.RenderListEntry(0, "proposal", false, 120); !strings.Contains(row, "Proposal #2") {
		t.Errorf("the row of the proposal 2 = %q, want Proposal #2", row)
	}
}
