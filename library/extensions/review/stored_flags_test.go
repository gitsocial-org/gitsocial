// stored_flags_test.go - The stored form of the draft and the suggestion of a review row
package review

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// TestReviewRows_draftAndSuggestionAreIntegers: the columns draft and suggestion of a review row hold the integer 1 for a draft pull request and a suggestion and 0 for the others, and the readers give them as true and false.
func TestReviewRows_draftAndSuggestionAreIntegers(t *testing.T) {
	ws, prID := feedbackTextFixture(t)
	draft := CreatePR(ws, "A draft", "", CreatePROptions{Base: "main", Head: "feature", Draft: true, AllowUnpublishedHead: true})
	if !draft.Success {
		t.Fatalf("CreatePR: %s", draft.Error.Message)
	}
	suggestion := CreateFeedback(ws, "```suggestion\nnew\n```", CreateFeedbackOptions{PullRequest: prID, Commit: "abc123456789", File: "a.txt", NewLine: 1, Suggestion: true})
	if !suggestion.Success {
		t.Fatalf("CreateFeedback: %s", suggestion.Error.Message)
	}
	stored := func(id string) (string, string) {
		var draftType, suggestionType string
		if err := cache.ExecLocked(func(db *sql.DB) error {
			return db.QueryRow(`SELECT typeof(draft) || ':' || draft, typeof(suggestion) || ':' || suggestion FROM review_items WHERE repo_url = ? AND hash = ?`, ws.RepoURL, protocol.RefHash(id)).Scan(&draftType, &suggestionType)
		}); err != nil {
			t.Fatalf("read the row of %s: %v", id, err)
		}
		return draftType, suggestionType
	}
	for _, row := range []struct{ name, id, draft, suggestion string }{
		{"an open pull request", prID, "integer:0", "integer:0"},
		{"a draft pull request", draft.Data.ID, "integer:1", "integer:0"},
		{"a suggestion", suggestion.Data.ID, "integer:0", "integer:1"},
	} {
		if gotDraft, gotSuggestion := stored(row.id); gotDraft != row.draft || gotSuggestion != row.suggestion {
			t.Errorf("%s: stored draft %s and suggestion %s, want %s and %s", row.name, gotDraft, gotSuggestion, row.draft, row.suggestion)
		}
	}
	if pr := GetPR(ws, draft.Data.ID); !pr.Success || !pr.Data.IsDraft {
		t.Errorf("the reader of the draft pull request gives IsDraft %v", pr.Data.IsDraft)
	}
	if pr := GetPR(ws, prID); !pr.Success || pr.Data.IsDraft {
		t.Errorf("the reader of the open pull request gives IsDraft %v", pr.Data.IsDraft)
	}
	if fb := GetFeedback(ws, suggestion.Data.ID); !fb.Success || !fb.Data.Suggestion {
		t.Errorf("the reader of the suggestion gives Suggestion %v", fb.Data.Suggestion)
	}
}

// TestBranchObservation_existsIsAnInteger: the column branch_exists of an observation holds the integer 1 for a branch that exists and 0 for one that does not.
func TestBranchObservation_existsIsAnInteger(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/observed")
	rows := []branchObservation{{RepoURL: repo, Branch: "there", Tip: "aaaaaaaaaaaa", Exists: true}, {RepoURL: repo, Branch: "gone"}}
	if err := upsertBranchObservations(rows); err != nil {
		t.Fatalf("upsertBranchObservations: %v", err)
	}
	for branch, want := range map[string]string{"there": "integer:1", "gone": "integer:0"} {
		var got string
		if err := cache.ExecLocked(func(db *sql.DB) error {
			return db.QueryRow(`SELECT typeof(branch_exists) || ':' || branch_exists FROM review_branch_observations WHERE repo_url = ? AND branch = ?`, repo, branch).Scan(&got)
		}); err != nil {
			t.Fatalf("read the observation of %s: %v", branch, err)
		}
		if got != want {
			t.Errorf("stored branch_exists of %s = %s, want %s", branch, got, want)
		}
		if obs, err := getBranchObservation(repo, branch); err != nil || obs.Exists != (want == "integer:1") {
			t.Errorf("the reader of %s gives Exists %v, error %v", branch, obs, err)
		}
	}
}

// TestPullRequest_blankLabelsAreNone: a pull request row and a feedback row whose labels column is blank give no labels, as each other value does.
func TestPullRequest_blankLabelsAreNone(t *testing.T) {
	for _, column := range []string{"", " ", "kind/fix, area/ui"} {
		want := text.SplitCSV(column)
		for name, got := range map[string][]string{
			"a pull request": ReviewItemToPullRequest(ReviewItem{Type: "pull-request", Labels: column}).Labels,
			"a feedback":     reviewItemToFeedback(ReviewItem{Type: "feedback", Labels: column}).Labels,
		} {
			if (got == nil) != (want == nil) || !slices.Equal(got, want) {
				t.Errorf("labels of %s with the column %q = %#v, want %#v", name, column, got, want)
			}
		}
	}
}
