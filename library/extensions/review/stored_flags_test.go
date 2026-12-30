// stored_flags_test.go - The stored form of the draft and the suggestion of a review row
package review

import (
	"database/sql"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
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
