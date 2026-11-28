// util_feedback_layer_test.go - The feedback layer places a feedback on the diff line of its side
package tuireview

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore/diff"
)

// TestFeedbackLayer_placesBySide checks that a feedback on an old line goes under the removed line and the context line of that old number, and not under an added line with the same new number (resolve.Anchor, resolve.DiffLineKeys).
func TestFeedbackLayer_placesBySide(t *testing.T) {
	row := func(kind diff.RowKind, oldLine, newLine int) diff.DisplayRow {
		return diff.DisplayRow{Row: diff.Row{Kind: kind, Anchor: diff.RowAnchor{FileIdx: 0, OldLine: oldLine, NewLine: newLine}}}
	}
	plan := diff.DisplayPlan{Logical: diff.LogicalDiff{Files: []git.FileDiff{{NewPath: "main.go"}}},
		Rows: []diff.DisplayRow{row(diff.RowAdded, 0, 5), row(diff.RowRemoved, 5, 0), row(diff.RowContext, 6, 7)}}
	layer := newFeedbackLayer([]review.Feedback{
		{File: "main.go", OldLine: 5, Content: "old five"},
		{File: "main.go", NewLine: 7, Content: "new seven"},
		{File: "main.go", OldLine: 6, Content: "old six"},
	}, "", false)
	out := layer.Decorate(plan, diff.ViewState{})
	var under []string
	last := ""
	for _, r := range out.Rows {
		if r.Kind != diff.RowFeedback {
			last = map[diff.RowKind]string{diff.RowAdded: "added", diff.RowRemoved: "removed", diff.RowContext: "context"}[r.Kind]
			continue
		}
		if len(r.Cells) == 1 {
			under = append(under, last+": "+r.Cells[0].Text)
		}
	}
	want := []string{"removed:     old five", "context:     new seven", "context:     old six"}
	if len(under) != len(want) {
		t.Fatalf("feedback rows = %q, want %q", under, want)
	}
	for i := range want {
		if under[i] != want[i] {
			t.Errorf("feedback row %d = %q, want %q", i, under[i], want[i])
		}
	}
}
