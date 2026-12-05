// mention_write_test.go - Tests of the mention rows of a local review write
package review

import (
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_storesTheMentions checks that a new pull request and a new feedback store their mentions at the write, with no sync.
func TestLocalWrite_storesTheMentions(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "For @amy@example.com", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	if got := testutil.MentionEmails(t, pr.Data.ID); !slices.Equal(got, []string{"amy@example.com"}) {
		t.Errorf("mentions of the pull request = %v, want [amy@example.com]", got)
	}
	feedback := CreateFeedback(gitmsg.ReadWorkspace(dir), "Ask @bob@example.com", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !feedback.Success {
		t.Fatalf("CreateFeedback() failed: %s", feedback.Error.Message)
	}
	if got := testutil.MentionEmails(t, feedback.Data.ID); !slices.Equal(got, []string{"bob@example.com"}) {
		t.Errorf("mentions of the feedback = %v, want [bob@example.com]", got)
	}
}
