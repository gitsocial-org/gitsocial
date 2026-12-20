// util_feedback_layer.go - Composable PR-feedback decoration for diff.DisplayPlan.
//
// Inline feedback rows are inserted after the diff line each comment
// anchors to, using the cell model directly (no ANSI-string round-trip).
// The layer reads file paths from plan.Logical.Files rather than parsing
// rendered cell text.
package tuireview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore/diff"
)

// feedbackLayer interleaves inline PR feedback rows into a DisplayPlan.
type feedbackLayer struct {
	items     []review.Feedback
	userEmail string
	showEmail bool
}

// newFeedbackLayer builds the layer that inlines the given feedback into a diff plan.
func newFeedbackLayer(items []review.Feedback, userEmail string, showEmail bool) feedbackLayer {
	return feedbackLayer{items: items, userEmail: userEmail, showEmail: showEmail}
}

// Decorate walks the plan and, after each body row that has matching
// feedback (by file and the keys of resolve.DiffLineKeys), inserts feedback rows built from cells.
func (l feedbackLayer) Decorate(plan diff.DisplayPlan, _ diff.ViewState) diff.DisplayPlan {
	if len(l.items) == 0 {
		return plan
	}
	out := diff.DisplayPlan{Rows: make([]diff.DisplayRow, 0, len(plan.Rows)), Logical: plan.Logical}
	for _, row := range plan.Rows {
		out.Rows = append(out.Rows, row)
		if row.Kind != diff.RowAdded && row.Kind != diff.RowRemoved && row.Kind != diff.RowContext {
			continue
		}
		keys := resolve.DiffLineKeys(row.Anchor.OldLine, row.Anchor.NewLine)
		filePath := filePathFromLogical(plan.Logical, row.Anchor.FileIdx)
		for _, fb := range l.items {
			if a := feedbackAnchor(fb); a.File != filePath || !slices.Contains(keys, a.Key) {
				continue
			}
			anchor := diff.RowAnchor{
				FileIdx: row.Anchor.FileIdx,
				HunkIdx: row.Anchor.HunkIdx,
				OldLine: row.Anchor.OldLine,
				NewLine: row.Anchor.NewLine,
			}
			out.Rows = append(out.Rows, feedbackRows(fb, l.userEmail, l.showEmail, anchor)...)
		}
	}
	return out
}

// feedbackAnchor returns the anchor of a feedback through resolve.Anchor, from the file, commit and line fields that the cache keeps.
func feedbackAnchor(fb review.Feedback) resolve.FeedbackAnchor {
	fields := map[string]string{"file": fb.File, "commit": fb.Commit}
	for key, n := range map[string]int{"new-line": fb.NewLine, "new-line-end": fb.NewLineEnd, "old-line": fb.OldLine, "old-line-end": fb.OldLineEnd} {
		if n > 0 {
			fields[key] = strconv.Itoa(n)
		}
	}
	return resolve.Anchor(fields)
}

// filePathFromLogical reads the file path for the given fileIdx from
// LogicalDiff.Files (NewPath, falling back to OldPath).
func filePathFromLogical(ld diff.LogicalDiff, fileIdx int) string {
	if fileIdx < 0 || fileIdx >= len(ld.Files) {
		return ""
	}
	fd := ld.Files[fileIdx]
	if fd.NewPath != "" {
		return fd.NewPath
	}
	return fd.OldPath
}

// feedbackRows builds the DisplayRows for one inline feedback item:
// header (icon + author + timestamp) followed by one row per content line.
// Cells carry style attributes directly — no ANSI round-trip.
func feedbackRows(fb review.Feedback, userEmail string, showEmail bool, anchor diff.RowAnchor) []diff.DisplayRow {
	icon := "↩"
	switch fb.ReviewState {
	case review.ReviewStateApproved:
		icon = "✓"
	case review.ReviewStateChangesRequested:
		icon = "✗"
	}
	name := text.WithoutBadge(fb.Author.Name)
	if showEmail && fb.Author.Email != "" {
		name += " <" + fb.Author.Email + ">"
	}
	authorFG, authorBold := authorAttrs(fb.Author.Email, userEmail)
	header := diff.DisplayRow{Row: diff.Row{
		Kind: diff.RowFeedback,
		Cells: []diff.Cell{
			{Text: "  "},
			{Text: icon},
			{Text: " "},
			{Text: name, FG: authorFG, Bold: authorBold},
			{Text: "  "},
			{Text: tuicore.FormatTime(fb.Timestamp), FG: tuicore.ThemeString(tuicore.TextSecondary)},
		},
		Anchor: feedbackRowAnchor(anchor, fb.ID, 0),
	}}
	rows := []diff.DisplayRow{header}
	if fb.Content == "" {
		return rows
	}
	for i, line := range strings.Split(fb.Content, "\n") {
		rows = append(rows, diff.DisplayRow{Row: diff.Row{
			Kind:   diff.RowFeedback,
			Cells:  []diff.Cell{{Text: "    " + line}},
			Anchor: feedbackRowAnchor(anchor, fb.ID, i+1),
		}})
	}
	return rows
}

// feedbackRowAnchor tags the anchor of a code line with the feedback and the row in it, so the cursor finds the row after a rebuild.
func feedbackRowAnchor(line diff.RowAnchor, feedbackID string, row int) diff.RowAnchor {
	line.Tag = fmt.Sprintf("feedback:%s:%d", feedbackID, row)
	return line
}

// authorAttrs picks the cell FG + Bold for an author name, mirroring
// tuicore.AuthorStyle's MeTitle-vs-Dim choice.
func authorAttrs(authorEmail, userEmail string) (fg string, bold bool) {
	if userEmail != "" && authorEmail != "" && resolve.SamePerson(authorEmail, userEmail) {
		return tuicore.ThemeString(tuicore.IdentityMe), true
	}
	return tuicore.ThemeString(tuicore.TextSecondary), false
}
