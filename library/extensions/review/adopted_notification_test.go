// adopted_notification_test.go - Who gets a notification of an act on an adopted pull request
package review

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// adoptedPRRepo and adoptedPRHash are the repository and the hash of the copy that the maintainer adopted.
const adoptedPRRepo, adoptedPRHash = "https://example.test/team/up", "c0b000000002"

// adoptedPRMessage is a copy of the pull request of Bob in his fork, adopted with the maintainer as a reviewer.
func adoptedPRMessage(state, edits string) string {
	return "Fix the crash\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; adopts=\"https://example.test/bob/fork#commit:b0b000000002@gitmsg/review\"; " + edits +
		"reviewers=\"maint@example.test\"; state=\"" + state + "\"; v=\"0.1.0\"\n" +
		"GitMsg-Ref: ext=\"review\"; type=\"pull-request\"; author=\"Bob\"; email=\"bob@example.test\"; time=\"2025-01-20T10:00:00Z\"; ref=\"https://example.test/bob/fork#commit:b0b000000002@gitmsg/review\"; v=\"0.1.0\"\n > Fix the crash"
}

// storeAdoptedPR writes the copy that the maintainer adopted, and its merge by the maintainer when merged is true.
func storeAdoptedPR(t *testing.T, merged bool) {
	t.Helper()
	setupTestDB(t)
	adopted := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	rows := []struct{ hash, state, edits string }{{adoptedPRHash, "open", ""}}
	if merged {
		rows = append(rows, struct{ hash, state, edits string }{"c0b000000003", "merged", "edits=\"#commit:" + adoptedPRHash + "@" + reviewTestBranch + "\"; "})
	}
	for i, r := range rows {
		if err := cache.InsertCommits([]cache.Commit{{Hash: r.hash, RepoURL: adoptedPRRepo, Branch: reviewTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
			Message: adoptedPRMessage(r.state, r.edits), Timestamp: adopted.Add(time.Duration(i) * time.Hour)}}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", r.hash, err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: adoptedPRRepo, Hash: r.hash, Branch: reviewTestBranch, Type: "pull-request", State: r.state, Reviewers: "maint@example.test"}); err != nil {
			t.Fatalf("InsertReviewItem(%s) error = %v", r.hash, err)
		}
	}
}

// TestReviewRequested_adoptedCopy: the maintainer adopts the pull request of Bob and puts himself in the reviewers, so he gets no notification of his own act.
func TestReviewRequested_adoptedCopy(t *testing.T) {
	storeAdoptedPR(t, false)
	got, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "maint@example.test"}, false)
	if err != nil || len(got) != 0 {
		t.Errorf("getReviewRequestedNotifications() = %+v, %v, want none", got, err)
	}
}

// TestPRMerged_adoptedCopyGoesToTheOriginalAuthor: a merge of an adopted copy gives pr-merged to the author of the original, with the maintainer as the actor.
func TestPRMerged_adoptedCopyGoesToTheOriginalAuthor(t *testing.T) {
	storeAdoptedPR(t, true)
	got, err := getPRStateChangeNotifications(gitmsg.Workspace{Email: "bob@example.test"}, false)
	if err != nil || len(got) != 1 || got[0].Type != "pr-merged" {
		t.Fatalf("getPRStateChangeNotifications() = %+v, %v, want one pr-merged", got, err)
	}
	if got[0].Actor.Email != "maint@example.test" {
		t.Errorf("actor = %+v, want the maintainer", got[0].Actor)
	}
}

// TestReviewRequested_adoptedCopyNamesTheAdopter: the maintainer adopts the pull request of Bob with Bob as a reviewer, so Bob gets review-requested from the maintainer at the time of the adoption.
func TestReviewRequested_adoptedCopyNamesTheAdopter(t *testing.T) {
	setupTestDB(t)
	adopted := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	message := strings.Replace(adoptedPRMessage("open", ""), `reviewers="maint@example.test"`, `reviewers="bob@example.test"`, 1)
	if err := cache.InsertCommits([]cache.Commit{{Hash: adoptedPRHash, RepoURL: adoptedPRRepo, Branch: reviewTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test", Message: message, Timestamp: adopted}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: adoptedPRRepo, Hash: adoptedPRHash, Branch: reviewTestBranch, Type: "pull-request", State: "open", Reviewers: "bob@example.test"}); err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
	got, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "bob@example.test"}, false)
	if err != nil || len(got) != 1 {
		t.Fatalf("getReviewRequestedNotifications() = %d, %v, want 1", len(got), err)
	}
	if got[0].Actor.Email != "maint@example.test" || !got[0].Timestamp.Equal(adopted) {
		t.Errorf("actor %+v at %v, want the maintainer at %v", got[0].Actor, got[0].Timestamp, adopted)
	}
}
