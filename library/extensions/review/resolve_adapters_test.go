// resolve_adapters_test.go - The review readers that call core/resolve: the key of the feedback of a pull request, a message with no type, the detail reader and the suggestion parse
package review

import (
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// insertKeyFeedback caches one feedback of repoURL whose pull-request reference names prRepo and prHash.
func insertKeyFeedback(t *testing.T, repoURL, prRepo, prHash, hash, email, state string) {
	t.Helper()
	insertFeedbackAt(t, repoURL, prRepo, prHash, hash, email, state, time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC))
}

// insertFeedbackAt caches one feedback as insertKeyFeedback does, with the author time at.
func insertFeedbackAt(t *testing.T, repoURL, prRepo, prHash, hash, email, state string, at time.Time) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, AuthorName: "R", AuthorEmail: email, Message: "review", Timestamp: at}}); err != nil {
		t.Fatal(err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest:      protocol.ResolvedRef{RepoURL: protocol.RepoID(prRepo), Hash: prHash, Branch: reviewTestBranch},
		ReviewStateField: state}); err != nil {
		t.Fatal(err)
	}
}

// TestGetFeedbackForPR_forkMirrorCountsOneCopy checks that a pull request and its feedback under a workspace URL and under a fork mirror URL give the feedback, the summary and the batch summary of one copy.
func TestGetFeedbackForPR_forkMirrorCountsOneCopy(t *testing.T) {
	setupTestDB(t)
	const mirrorURL, prHash = "https://github.com/test/mirror", "0e0c00000001"
	for _, repo := range []string{reviewTestRepoURL, mirrorURL} {
		insertReviewTestCommit(t, repo, prHash)
		if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repo), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
			t.Fatal(err)
		}
		insertKeyFeedback(t, repo, repo, prHash, "0e0c00000002", "alice@t.com", "approved")
		insertKeyFeedback(t, repo, repo, prHash, "0e0c00000003", "bob@t.com", "changes-requested")
	}
	reviewers := []string{"alice@t.com", "bob@t.com", "carol@t.com"}
	want := ReviewSummary{Approved: 1, ChangesRequested: 1, Pending: 1, IsBlocked: true}
	for _, repo := range []string{reviewTestRepoURL, mirrorURL} {
		if res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: prHash}); !res.Success || len(res.Data) != 2 {
			t.Errorf("GetFeedbackForPR(%s) = %d rows, want 2", repo, len(res.Data))
		}
		detail := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: prHash}, reviewers)
		batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: prHash}, Reviewers: reviewers}})[prHash]
		if detail != want || batch != want {
			t.Errorf("%s: detail = %+v, batch = %+v, want %+v", repo, detail, batch, want)
		}
	}
	const forkURL, followedURL, forkPR = "https://github.com/test/fork", "https://github.com/test/followed", "0e0c00000011"
	insertReviewTestCommit(t, reviewTestRepoURL, forkPR)
	if err := InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: forkPR, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatal(err)
	}
	insertTestVerdict(t, forkURL, forkPR, "0e0c00000012", "carol@t.com", "approved", time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC))
	insertTestVerdict(t, followedURL, forkPR, "0e0c00000012", "carol@t.com", "approved", time.Date(2025, 10, 21, 14, 0, 0, 0, time.UTC))
	trusted := []protocol.RepoID{reviewTestRepoURL, forkURL}
	if res := GetFeedbackForPR(trustedWorkspace(trusted), protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: forkPR}); !res.Success || len(res.Data) != 1 || res.Data[0].Repository != forkURL {
		t.Errorf("GetFeedbackForPR() of a feedback under a trusted and a followed URL = %+v, want the row of %s", res.Data, forkURL)
	}
	want = ReviewSummary{Approved: 1, IsApproved: true}
	detail := GetReviewSummary(trustedWorkspace(trusted), protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: forkPR}, nil)
	batch := GetBatchReviewSummaries(trustedWorkspace(trusted), []PRKey{{CommitKey: protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: forkPR}}})[forkPR]
	if detail != want || batch != want {
		t.Errorf("a feedback under a trusted and a followed URL: detail = %+v, batch = %+v, want %+v", detail, batch, want)
	}
}

// TestMergePR_foreignFeedbackDoesNotApprove checks that a feedback of an unrelated repository whose pull-request reference names a third repository by URL with the same hash is in no feedback list, no summary and not in the merge gate.
func TestMergePR_foreignFeedbackDoesNotApprove(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	repo, ref := gitmsg.ReadWorkspace(dir).RepoURL, protocol.ParseRef(prID)
	insertKeyFeedback(t, "https://github.com/test/foreign", "https://github.com/test/third", ref.Value, "0e0d00000001", "mallory@t.com", "approved")
	if res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: repo, Hash: ref.Value}); !res.Success || len(res.Data) != 0 {
		t.Errorf("GetFeedbackForPR = %+v, want no feedback", res.Data)
	}
	detail := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: repo, Hash: ref.Value}, nil)
	batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: repo, Hash: ref.Value}}})[ref.Value]
	if detail.Approved != 0 || batch.Approved != 0 {
		t.Errorf("detail = %+v, batch = %+v, want no approval", detail, batch)
	}
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
		t.Errorf("MergePR() with a foreign approval alone = %+v, want REVIEW_REQUIRED", res)
	}
}

// TestMergePR_untrustedRepositoryHasNoVerdict checks that with require-review on, an approval of a repository that is not trusted does not permit the merge, and a change request of it does not block.
func TestMergePR_untrustedRepositoryHasNoVerdict(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	ref := protocol.ParseRef(prID)
	const followedURL = "https://github.com/test/followed"
	insertKeyFeedback(t, followedURL, followedURL, ref.Value, "0e1000000001", "mallory@t.com", "approved")
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
		t.Fatalf("MergePR() with an approval of a repository that is not trusted = %+v, want REVIEW_REQUIRED", res)
	}
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	insertKeyFeedback(t, followedURL, followedURL, ref.Value, "0e1000000002", "trent@t.com", "changes-requested")
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); !res.Success {
		t.Errorf("MergePR() with an own approval and a change request of a repository that is not trusted = %+v, want a merge", res.Error)
	}
}

// TestMergePR_registeredForkApproves checks that with require-review on, an approval of a registered fork permits the merge.
func TestMergePR_registeredForkApproves(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	ref := protocol.ParseRef(prID)
	const forkURL = "https://github.com/test/fork"
	if err := gitmsg.AddFork(dir, forkURL); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	insertKeyFeedback(t, forkURL, forkURL, ref.Value, "0e1100000001", "fay@t.com", "approved")
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); !res.Success {
		t.Errorf("MergePR() with an approval of a registered fork = %+v, want a merge", res.Error)
	}
}

// TestMergePR_unregisteredForkCannotApproveItself checks that pr merge refuses a pull request of a fork that is not registered, that with require-review on the summary of the gate does not count the approval of that fork on its own pull request, and that the same feedback commit under the workspace URL counts.
func TestMergePR_unregisteredForkCannotApproveItself(t *testing.T) {
	alice, pr := registeredForkPR(t, false)
	if err := SaveReviewConfig(gitmsg.ReadWorkspace(alice), ReviewConfig{RequireReview: true}); err != nil {
		t.Fatal(err)
	}
	ref := protocol.ParseRef(pr.ID)
	insertKeyFeedback(t, string(pr.Repository), string(pr.Repository), ref.Value, "0e1200000001", "bob@test.com", "approved")
	if res := MergePR(gitmsg.ReadWorkspace(alice), pr.ID, MergeStrategyFF); res.Success || res.Error.Code != "NOT_A_FORK" {
		t.Fatalf("MergePR() of a pull request of an unregistered fork = %+v, want NOT_A_FORK", res)
	}
	ws := gitmsg.ReadWorkspace(alice).RepoURL
	gate := func() bool {
		feedback := feedbackForPR(gitmsg.ReadWorkspace(alice), protocol.CommitKey{RepoURL: pr.Repository, Hash: ref.Value}, ws)
		return feedback.Success && ComputeReviewSummary(gitmsg.ReadWorkspace(alice), feedback.Data, ws, pr.Reviewers).IsApproved
	}
	if gate() {
		t.Error("the summary of the gate counts the approval of an unregistered fork on its own pull request")
	}
	insertKeyFeedback(t, string(ws), string(pr.Repository), ref.Value, "0e1200000001", "bob@test.com", "approved")
	if !gate() {
		t.Error("the summary of the gate does not count the same approval under the workspace URL")
	}
}

// TestGetFeedbackForPR_ownURLCounts checks that a feedback that names the repository of the pull request by its full URL is listed from any repository, and that its verdict counts when its repository is trusted.
func TestGetFeedbackForPR_ownURLCounts(t *testing.T) {
	setupTestDB(t)
	const forkURL, prHash = "https://github.com/test/fork", "0e0e00000001"
	insertReviewTestCommit(t, reviewTestRepoURL, prHash)
	if err := InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatal(err)
	}
	insertKeyFeedback(t, forkURL, reviewTestRepoURL, prHash, "0e0e00000002", "alice@t.com", "approved")
	if res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: prHash}); !res.Success || len(res.Data) != 1 {
		t.Errorf("GetFeedbackForPR() = %+v, want the feedback that names the repository of the pull request", res.Data)
	}
	for _, c := range []struct {
		trusted []protocol.RepoID
		want    int
	}{{nil, 0}, {[]protocol.RepoID{reviewTestRepoURL, forkURL}, 1}} {
		if got := GetReviewSummary(trustedWorkspace(c.trusted), protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: prHash}, nil); got.Approved != c.want {
			t.Errorf("trusted %v: summary = %+v, want %d approvals", c.trusted, got, c.want)
		}
	}
}

// TestProcessReviewCommit_typelessIsPullRequest checks that the fetch path reads a review message with no type as a pull request (resolve.DefaultType), lists one with no state as open, and that a feedback reference with a plus in its branch names its pull request.
func TestProcessReviewCommit_typelessIsPullRequest(t *testing.T) {
	setupTestDB(t)
	process := func(hash, content string) {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: reviewTestRepoURL, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@t.com", Message: content, Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
			t.Fatal(err)
		}
		processReviewCommit(git.Commit{Hash: hash, Message: content}, protocol.ParseMessage(content), reviewTestRepoURL, reviewTestBranch)
	}
	pr := "c1b2c3d4e5f6"
	process(pr, "No type\n\n"+`GitMsg: ext="review"; v="0.1.0"`)
	process("c2b2c3d4e5f6", "Ok\n\n"+`GitMsg: ext="review"; type="feedback"; pull-request="#commit:`+pr+`@feature+x"; review-state="approved"; v="0.1.0"`)
	open := GetPullRequests(gitmsg.Workspace{}, reviewTestRepoURL, "", []string{string(PRStateOpen)}, "", 0)
	if !open.Success || len(open.Data) != 1 || open.Data[0].State != PRStateOpen {
		t.Fatalf("GetPullRequests(open) = %+v, want the typeless message as one open pull request", open.Data)
	}
	if n, err := CountPullRequests(reviewTestRepoURL, []string{string(PRStateOpen)}); err != nil || n != 1 {
		t.Errorf("CountPullRequests(open) = %d, %v, want 1", n, err)
	}
	if got := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: pr}, nil); got.Approved != 1 {
		t.Errorf("summary = %+v, want the approval whose reference has a plus in its branch", got)
	}
}

// TestReviewItemToPullRequest_draftOnlyWhenOpen checks that a closed or merged pull request that kept the draft field is no draft (resolve.IsDraft), and that a pull request with no state is open (resolve.ItemState), the state that the merge gate reads.
func TestReviewItemToPullRequest_draftOnlyWhenOpen(t *testing.T) {
	for state, want := range map[string]bool{"open": true, "": true, "closed": false, "merged": false} {
		pr := ReviewItemToPullRequest(ReviewItem{Hash: "d1b2c3d4e5f6", Type: "pull-request", State: state, Draft: 1})
		if pr.IsDraft != want {
			t.Errorf("state %q: IsDraft = %v, want %v", state, pr.IsDraft, want)
		}
		if state == "" && pr.State != PRStateOpen {
			t.Errorf("no state: State = %q, want open", pr.State)
		}
	}
}

// TestGetPRDetail_summaryAndStateChange checks that the detail reader gives the review summary and the author of the merge.
func TestGetPRDetail_summaryAndStateChange(t *testing.T) {
	dir, prID := requireReviewPR(t, []string{"test@test.com", "carol@t.com"})
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	open := GetPRDetail(gitmsg.Workspace{}, prID)
	if !open.Success || open.Data.ReviewSummary != (ReviewSummary{Approved: 1, Pending: 1}) || open.Data.MergedBy != nil {
		t.Fatalf("GetPRDetail() of the open pull request = %+v, want one approval, one pending reviewer and no merge author", open.Data)
	}
	if err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{}); err != nil {
		t.Fatal(err)
	}
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); !res.Success {
		t.Fatalf("MergePR() failed: %s", res.Error.Message)
	}
	merged := GetPRDetail(gitmsg.Workspace{}, prID)
	if !merged.Success || merged.Data.MergedBy == nil || merged.Data.MergedBy.Email != "test@test.com" || merged.Data.MergedAt.IsZero() || merged.Data.MergeHead == "" || merged.Data.ClosedBy != nil {
		t.Errorf("GetPRDetail() of the merged pull request = %+v, want the merge author, its time and the merge record", merged.Data)
	}
}

// TestApplySuggestion_readsTheFence checks that ApplySuggestion takes the replacement of resolve.Suggestion and refuses a body with an info string after the fence.
func TestApplySuggestion_readsTheFence(t *testing.T) {
	dir := t.TempDir()
	file := dir + "/a.txt"
	for name, c := range map[string]struct {
		body string
		ok   bool
	}{"fence": {"Fix\n```suggestion\nTWO\n```", true}, "info string": {"Fix\n```suggestion js\nTWO\n```", false}} {
		if err := os.WriteFile(file, []byte("one\ntwo\nthree"), 0o644); err != nil {
			t.Fatal(err)
		}
		res := ApplySuggestion(gitmsg.ReadWorkspace(dir), Feedback{Suggestion: true, File: "a.txt", NewLine: 2, Content: c.body})
		if res.Success != c.ok {
			t.Errorf("%s: ApplySuggestion() = %+v, want success %v", name, res, c.ok)
		}
	}
}
