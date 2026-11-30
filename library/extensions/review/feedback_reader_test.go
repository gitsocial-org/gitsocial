// feedback_reader_test.go - The reader of a feedback gives the key of the pull request that it names
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestGetFeedback_pullRequestKey: GetFeedback gives the repository and the hash of the pull request of a feedback, as the cache holds them.
func TestGetFeedback_pullRequestKey(t *testing.T) {
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	pr := CreatePR(ws, "Test PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	created := CreateFeedback(ws, "Looks good", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !created.Success {
		t.Fatalf("CreateFeedback: %s", created.Error.Message)
	}
	got := GetFeedback(ws, created.Data.ID)
	if !got.Success {
		t.Fatalf("GetFeedback: %s", got.Error.Message)
	}
	if want := protocol.ParseRef(pr.Data.ID); got.Data.PullRequest.RepoURL != ws.RepoURL || got.Data.PullRequest.Hash != want.Value {
		t.Errorf("the pull request of the feedback = %+v, want %s#commit:%s", got.Data.PullRequest, ws.RepoURL, want.Value)
	}
}
