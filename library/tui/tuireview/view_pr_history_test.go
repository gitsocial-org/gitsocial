// view_pr_history_test.go - The number and the label of each row of the pull request history
package tuireview

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRHistoryRow_numberOfTheOneRule checks that a version row shows the number and the label of its PRVersion, and a proposal row shows Proposal with no number.
func TestPRHistoryRow_numberOfTheOneRule(t *testing.T) {
	version := prVersionItem{Version: review.PRVersion{Number: 3, Label: "current"}}
	if row := version.RenderListEntry(3, "current", false, 120); !strings.Contains(row, "#3  current") {
		t.Errorf("the row of version 3 = %q, want #3  current", row)
	}
	proposal := prVersionItem{Version: review.PRVersion{Label: "proposal", IsProposal: true}}
	if row := proposal.RenderListEntry(0, "proposal", false, 120); !strings.HasPrefix(row, "  Proposal  ") || strings.Contains(row, "#") {
		t.Errorf("the row of a proposal = %q, want Proposal with no number", row)
	}
}

// TestPRHistoryRow_stateWord checks that a version row words a state other than open, and no state for a version with no state or with open.
func TestPRHistoryRow_stateWord(t *testing.T) {
	for state, want := range map[review.PRState]string{"": "", review.PRStateOpen: "", review.PRStateClosed: "  closed", review.PRStateMerged: "  merged"} {
		row := prVersionItem{Version: review.PRVersion{Number: 1, State: state}}.RenderListEntry(0, "current", false, 120)
		if got := strings.TrimSuffix(strings.SplitN(row, "\n", 2)[0], " "); !strings.HasSuffix(got, "00:00"+want) {
			t.Errorf("the row of a version in state %q = %q, want it to end with %q", state, got, "00:00"+want)
		}
	}
}

// TestPRHistory_labelsOfTheLoaders checks the rows, the headings and the diff labels of a pull request with three versions and a proposal between the second and the third.
func TestPRHistory_labelsOfTheLoaders(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const owner, fork, branch = "https://example.invalid/owner/repo", "https://example.invalid/fork/repo", "gitmsg/review"
	header := func(edit string) string {
		return `GitMsg: ext="review"; type="pull-request"; state="open"; ` + edit + `v="0.1.0"`
	}
	edits := `edits="#commit:aaaaaaaaaaaa@gitmsg/review"; `
	rows := []cache.Commit{
		{Hash: "aaaaaaaaaaaa", RepoURL: owner, Message: "V1\n\n" + header("")},
		{Hash: "bbbbbbbbbbbb", RepoURL: owner, Message: "V2\n\n" + header(edits)},
		{Hash: "cccccccccccc", RepoURL: fork, Message: "P1\n\n" + header(`edits="`+owner+`#commit:aaaaaaaaaaaa@gitmsg/review"; `)},
		{Hash: "dddddddddddd", RepoURL: owner, Message: "V3\n\n" + header(edits)},
	}
	for i := range rows {
		rows[i].Branch, rows[i].AuthorName, rows[i].Timestamp = branch, "A", time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions() error = %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: owner, Hash: "aaaaaaaaaaaa", Branch: branch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
	ref := owner + "#commit:aaaaaaaaaaaa@" + branch
	items, err := loadPRHistory(tuicore.HistoryLoadContext{Workspace: gitmsg.Workspace{RepoURL: owner}, Ref: ref})
	if err != nil {
		t.Fatalf("loadPRHistory() error = %v", err)
	}
	p := tuicore.NewVersionPicker()
	p.SetSize(120, 40)
	p.SetItems(items)
	list := strings.Join(regexp.MustCompile(`#\d+  \w+|Proposal(?: #\d+)?`).FindAllString(p.Render(), -1), ", ")
	if want := "#3  current, Proposal, #2  v2, #1  original"; list != want {
		t.Errorf("the rows of the pull request history = %q, want %q", list, want)
	}
	heading := regexp.MustCompile(`Version \d+ of \d+ \(\w+\)|Proposal`)
	p.HandleKey("enter")
	headings := make([]string, 0, len(items))
	for range items {
		headings = append(headings, heading.FindString(strings.SplitN(p.Render(), "\n", 2)[0]))
		p.HandleKey("right")
	}
	if got, want := strings.Join(headings, ", "), "Version 3 of 3 (current), Proposal, Version 2 of 3 (v2), Version 1 of 3 (original)"; got != want {
		t.Errorf("the headings of the pull request history = %q, want %q", got, want)
	}
	versions, err := loadPRHistoryVersions(t.TempDir(), map[string]string{"prID": ref})
	if err != nil {
		t.Fatalf("loadPRHistoryVersions() error = %v", err)
	}
	labels := make([]string, 0, len(versions))
	for _, v := range versions {
		labels = append(labels, v.Label)
	}
	if got, want := strings.Join(labels, " "), "original v2 proposal current"; got != want {
		t.Errorf("the labels of the pull request diff from the oldest row = %q, want %q", got, want)
	}
}
