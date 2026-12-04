// feedback_test.go - Tests for feedback CRUD and review summary
package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestFeedbackOperations(t *testing.T) {
	t.Parallel()

	t.Run("CreateFeedback_reviewState", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "Test PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Looks good to me", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !res.Success {
			t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
		}
		if res.Data.ReviewState != ReviewStateApproved {
			t.Errorf("ReviewState = %q, want approved", res.Data.ReviewState)
		}
	})

	t.Run("CreateFeedback_inline", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "feature"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Feature commit", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		pr := CreatePR(gitmsg.ReadWorkspace(dir), "Test PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Fix this line", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			Commit:      "abc123",
			File:        "main.go",
			NewLine:     42,
		})
		if !res.Success {
			t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
		}
		if res.Data.File != "main.go" {
			t.Errorf("File = %q, want main.go", res.Data.File)
		}
		if res.Data.NewLine != 42 {
			t.Errorf("NewLine = %d, want 42", res.Data.NewLine)
		}
	})

	t.Run("validationError_noLocationOrState", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Comment without location or state", CreateFeedbackOptions{
			PullRequest: "#commit:pr123@gitmsg/review",
		})
		if res.Success {
			t.Error("should fail without location or review-state")
		}
		if res.Error.Code != "VALIDATION_ERROR" {
			t.Errorf("Error.Code = %q, want VALIDATION_ERROR", res.Error.Code)
		}
	})

	t.Run("validationError_incompleteInline", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Incomplete inline", CreateFeedbackOptions{
			PullRequest: "#commit:pr123@gitmsg/review",
			File:        "main.go",
		})
		if res.Success {
			t.Error("should fail with incomplete inline fields")
		}
		if res.Error.Code != "VALIDATION_ERROR" {
			t.Errorf("Error.Code = %q, want VALIDATION_ERROR", res.Error.Code)
		}
	})

	t.Run("GetFeedback", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR for feedback", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Nice work", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		res := GetFeedback(gitmsg.Workspace{}, created.Data.ID)
		if !res.Success {
			t.Fatalf("GetFeedback() failed: %s", res.Error.Message)
		}
	})

	t.Run("UpdateFeedback", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Initial feedback", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateChangesRequested,
		})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		newContent := "Updated feedback content"
		newState := ReviewStateApproved
		res := UpdateFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdateFeedbackOptions{
			Content:     &newContent,
			ReviewState: &newState,
		})
		if !res.Success {
			t.Fatalf("UpdateFeedback() failed: %s", res.Error.Message)
		}
	})

	t.Run("UpdateFeedback_notFound", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := UpdateFeedback(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review", UpdateFeedbackOptions{})
		if res.Success {
			t.Error("should fail for non-existent feedback")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})

	t.Run("RetractFeedback", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Retractable", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		res := RetractFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if !res.Success {
			t.Fatalf("RetractFeedback() failed: %s", res.Error.Message)
		}
		if !res.Data {
			t.Error("RetractFeedback() should return true")
		}
	})

	t.Run("RetractFeedback_notFound", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := RetractFeedback(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review")
		if res.Success {
			t.Error("should fail for non-existent feedback")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})
}

func TestCreateFeedback_commitFailed(t *testing.T) {
	setupTestDB(t)
	res := CreateFeedback(gitmsg.ReadWorkspace(t.TempDir()), "Feedback", CreateFeedbackOptions{ReviewState: ReviewStateApproved})
	if res.Success {
		t.Error("should fail for non-git directory")
	}
	if res.Error.Code != "COMMIT_FAILED" {
		t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
	}
}

func TestGetFeedback_notFound(t *testing.T) {
	setupTestDB(t)
	res := GetFeedback(gitmsg.Workspace{}, "nonexistent")
	if res.Success {
		t.Error("GetFeedback() should fail for non-existent feedback")
	}
	if res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
	}
}

func TestFeedbackCommitFailedPaths(t *testing.T) {
	setupTestDB(t)

	t.Run("UpdateFeedback_commitFailed", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Feedback", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		os.RemoveAll(filepath.Join(dir, ".git", "objects"))
		newContent := "Updated"
		res := UpdateFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdateFeedbackOptions{Content: &newContent})
		if res.Success {
			t.Error("should fail with corrupted git repo")
		}
		if res.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
		}
	})

	t.Run("RetractFeedback_commitFailed", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !pr.Success {
			t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
		}
		created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Feedback", CreateFeedbackOptions{
			PullRequest: pr.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !created.Success {
			t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
		}
		os.RemoveAll(filepath.Join(dir, ".git", "objects"))
		res := RetractFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if res.Success {
			t.Error("should fail with corrupted git repo")
		}
		if res.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
		}
	})
}

func TestGetReviewSummary(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	prHash := "summ_1234567"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	fb1Hash := "sfb1_1234567"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fb1Hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
		AuthorName: "Alice", AuthorEmail: "alice@test.com", Message: "Approved",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: fb1Hash, Branch: reviewTestBranch, Type: "feedback",
		PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
		ReviewStateField: "approved",
	})

	fb2Hash := "sfb2_1234567"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fb2Hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
		AuthorName: "Bob", AuthorEmail: "bob@test.com", Message: "Changes",
		Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: fb2Hash, Branch: reviewTestBranch, Type: "feedback",
		PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
		ReviewStateField: "changes-requested",
	})

	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}, []string{"alice@test.com", "bob@test.com", "carol@test.com"})
	if summary.Approved != 1 {
		t.Errorf("Approved = %d, want 1", summary.Approved)
	}
	if summary.ChangesRequested != 1 {
		t.Errorf("ChangesRequested = %d, want 1", summary.ChangesRequested)
	}
	if summary.Pending != 1 {
		t.Errorf("Pending = %d, want 1 (carol hasn't reviewed)", summary.Pending)
	}
	if !summary.IsBlocked {
		t.Error("IsBlocked should be true (has changes-requested)")
	}
	if summary.IsApproved {
		t.Error("IsApproved should be false (has changes-requested)")
	}
}

func TestGetReviewSummary_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: "url", Hash: "hash"}, nil)
	if summary.Approved != 0 {
		t.Error("should return empty summary when cache is not open")
	}
}

func TestGetReviewSummary_noFeedback(t *testing.T) {
	setupTestDB(t)
	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: "nonexistent"}, nil)
	if summary.Approved != 0 || summary.ChangesRequested != 0 || summary.Pending != 0 {
		t.Error("should be empty summary")
	}
}

func TestGetReviewSummary_allApproved(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/allapp"
	prHash := "appr_1234567"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	for i, email := range []string{"a@t.com", "b@t.com"} {
		hash := []string{"ap1_12345678", "ap2_12345678"}[i]
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
			AuthorName: "R", AuthorEmail: email, Message: "ok",
			Timestamp: time.Date(2025, 10, 21, 12+i, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
			PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
			ReviewStateField: "approved",
		})
	}

	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}, []string{"a@t.com", "b@t.com"})
	if !summary.IsApproved {
		t.Error("IsApproved should be true when all reviewers approved")
	}
	if summary.IsBlocked {
		t.Error("IsBlocked should be false")
	}
}

func TestGetFeedback_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	res := GetFeedback(gitmsg.Workspace{}, "anything")
	if res.Success {
		t.Error("should fail when cache is not open")
	}
}

func TestGetReviewSummary_feedbackWithNoReviewState(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/nors"
	prHash := "a0b012345678"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	fbHash := "a0c012345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Comment",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
	})

	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}, []string{"reviewer@test.com"})
	if summary.Approved != 0 {
		t.Errorf("Approved = %d, want 0 (no review-state feedback)", summary.Approved)
	}
	if summary.ChangesRequested != 0 {
		t.Errorf("ChangesRequested = %d, want 0", summary.ChangesRequested)
	}
	if summary.Pending != 1 {
		t.Errorf("Pending = %d, want 1 (reviewer has no review-state)", summary.Pending)
	}
}

func TestGetReviewSummary_latestStateWins(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/latest"
	prHash := "ltst_1234567"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	for i, state := range []string{"changes-requested", "approved"} {
		hash := []string{"lt1_12345678", "lt2_12345678"}[i]
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
			AuthorName: "Alice", AuthorEmail: "alice@t.com", Message: "review",
			Timestamp: time.Date(2025, 10, 21, 12+i, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
			PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
			ReviewStateField: state,
		})
	}

	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}, []string{"alice@t.com"})
	if summary.Approved != 1 {
		t.Errorf("Approved = %d, want 1 (latest state wins)", summary.Approved)
	}
	if summary.ChangesRequested != 0 {
		t.Errorf("ChangesRequested = %d, want 0", summary.ChangesRequested)
	}
}

// TestApplyEdit_feedbackColumns checks that an edit of a feedback changes its feedback columns on the canonical row and keeps its pull request.
func TestApplyEdit_feedbackColumns(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/edited"
	prHash := "efpr12345678"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	feedbackRow := func(r ReviewItem) ReviewItem {
		r.RepoURL, r.Branch, r.Type = protocol.RepoID(repoURL), reviewTestBranch, "feedback"
		r.PullRequestRepoURL, r.PullRequestHash, r.PullRequestBranch = protocol.RepoID(repoURL), prHash, reviewTestBranch
		return r
	}
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "effb12345678", RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, AuthorName: "Alice", AuthorEmail: "alice@t.com",
		Message:   "Fix this\n\nGitMsg: ext=\"review\"; type=\"feedback\"; pull-request=\"#commit:" + prHash + "@gitmsg/review\"; review-state=\"changes-requested\"; v=\"0.1.0\"",
		Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(feedbackRow(ReviewItem{Hash: "effb12345678", ReviewStateField: "changes-requested"}))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "efed12345678", RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, AuthorName: "Alice", AuthorEmail: "alice@t.com",
		Message:   "Fixed\n\nGitMsg: ext=\"review\"; type=\"feedback\"; edits=\"#commit:effb12345678@gitmsg/review\"; pull-request=\"#commit:" + prHash + "@gitmsg/review\"; review-state=\"approved\"; file=\"main.go\"; new-line=\"7\"; v=\"0.1.0\"",
		Timestamp: time.Date(2025, 10, 21, 14, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(feedbackRow(ReviewItem{Hash: "efed12345678", ReviewStateField: "approved", File: "main.go", NewLine: 7}))
	cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: protocol.RepoID(repoURL), Hash: "efed12345678", Branch: reviewTestBranch}})

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: "effb12345678"})
	if err != nil {
		t.Fatalf("GetReviewItem() error = %v", err)
	}
	if got := item.ReviewStateField; got != "approved" {
		t.Errorf("review_state = %q, want approved from the edit", got)
	}
	if item.File != "main.go" || item.NewLine != 7 {
		t.Errorf("file = %q, new_line = %d, want main.go and 7 from the edit", item.File, item.NewLine)
	}
	if item.Type != "feedback" || item.PullRequestHash != prHash {
		t.Errorf("type = %q, pull request = %q, want feedback on %s", item.Type, item.PullRequestHash, prHash)
	}
}

// TestReviewSummary_editedVerdict checks that the review summary counts the verdict of the latest edit of a feedback.
func TestReviewSummary_editedVerdict(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	created := CreateFeedback(gitmsg.ReadWorkspace(dir), "Needs work", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateChangesRequested})
	if !created.Success {
		t.Fatalf("CreateFeedback() failed: %s", created.Error.Message)
	}
	approved := ReviewStateApproved
	if res := UpdateFeedback(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdateFeedbackOptions{ReviewState: &approved}); !res.Success {
		t.Fatalf("UpdateFeedback() failed: %s", res.Error.Message)
	}
	prHash := protocol.ParseRef(pr.Data.ID).Value
	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: pr.Data.Repository, Hash: prHash}, nil)
	if summary.Approved != 1 || summary.ChangesRequested != 0 {
		t.Errorf("summary = %+v, want one approval and no change request", summary)
	}
	batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: pr.Data.Repository, Hash: prHash}}})
	if got := batch[prHash]; got.Approved != 1 || got.ChangesRequested != 0 {
		t.Errorf("batch summary = %+v, want one approval and no change request", got)
	}
}

// insertTestVerdict caches one feedback of email with a review state on the pull request prHash.
func insertTestVerdict(t *testing.T, repoURL, prHash, hash, email, state string, ts time.Time) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, AuthorName: "R", AuthorEmail: email, Message: "review", Timestamp: ts}}); err != nil {
		t.Fatal(err)
	}
	if err := InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
		PullRequestRepoURL: protocol.RepoID(repoURL), PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
		ReviewStateField: state,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestGetBatchReviewSummaries_tieByHash checks that the list and the detail summary take the review with the higher hash on equal times, for each order of insertion.
func TestGetBatchReviewSummaries_tieByHash(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/tie"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for i, order := range [][2]string{{"approved", "changes-requested"}, {"changes-requested", "approved"}} {
		prHash := []string{"7e0e00000001", "7e0e00000002"}[i]
		insertReviewTestCommit(t, repoURL, prHash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
		hashes := map[string]string{"approved": "7e0a0000000" + prHash[11:], "changes-requested": "7e0b0000000" + prHash[11:]}
		for _, state := range order {
			insertTestVerdict(t, repoURL, prHash, hashes[state], "alice@t.com", state, ts)
		}
		detail := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}, nil)
		batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}}})[prHash]
		for name, got := range map[string]ReviewSummary{"detail": detail, "batch": batch} {
			if got.ChangesRequested != 1 || got.Approved != 0 || !got.IsBlocked {
				t.Errorf("order %v: %s summary = %+v, want the change request of the higher hash", order, name, got)
			}
		}
	}
}

// TestGetVersionAwareReviews_emailCase checks that two cases of one email give one row, with the latest verdict.
func TestGetVersionAwareReviews_emailCase(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/vacase"
	prHash := "0dacace00001"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	insertTestVerdict(t, repoURL, prHash, "0dacacef0001", "Alice@T.com", "changes-requested", time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC))
	insertTestVerdict(t, repoURL, prHash, "0dacacef0002", "alice@t.com", "approved", time.Date(2025, 10, 21, 14, 0, 0, 0, time.UTC))
	res := GetVersionAwareReviews(gitmsg.ReadWorkspace(t.TempDir()), repoURL+"#commit:"+prHash+"@"+reviewTestBranch)
	if !res.Success {
		t.Fatalf("GetVersionAwareReviews() failed: %s", res.Error.Message)
	}
	if len(res.Data) != 1 || res.Data[0].State != ReviewStateApproved || res.Data[0].ReviewerEmail != "alice@t.com" {
		t.Errorf("reviews = %+v, want one row with the approval of alice@t.com", res.Data)
	}
}

// TestGetVersionAwareReviews_orderOfTheKey checks that the reviews are in the order of the key of the person, in each call.
func TestGetVersionAwareReviews_orderOfTheKey(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/vaorder"
	prHash := "0da0de000001"
	insertReviewTestCommit(t, repoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	at := time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC)
	insertTestVerdict(t, repoURL, prHash, "0da0def00001", "zed@t.com", "approved", at)
	insertTestVerdict(t, repoURL, prHash, "0da0def00002", "Amy@t.com", "changes-requested", at.Add(time.Hour))
	insertTestVerdict(t, repoURL, prHash, "0da0def00003", "bob@t.com", "approved", at.Add(2*time.Hour))
	insertTestVerdict(t, repoURL, prHash, "0da0def00004", "kim@t.com", "approved", at.Add(3*time.Hour))
	want := "Amy@t.com bob@t.com kim@t.com zed@t.com"
	for i := 0; i < 30; i++ {
		res := GetVersionAwareReviews(gitmsg.ReadWorkspace(t.TempDir()), repoURL+"#commit:"+prHash+"@"+reviewTestBranch)
		if !res.Success {
			t.Fatalf("GetVersionAwareReviews() failed: %s", res.Error.Message)
		}
		got := make([]string, 0, len(res.Data))
		for _, r := range res.Data {
			got = append(got, r.ReviewerEmail)
		}
		if strings.Join(got, " ") != want {
			t.Fatalf("call %d: reviewers = %v, want %s", i, got, want)
		}
	}
}

// TestReviewSummary_editedVerdictKeepsTime checks that an edited review keeps the time of its first version.
func TestReviewSummary_editedVerdictKeepsTime(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	first := CreateFeedback(gitmsg.ReadWorkspace(dir), "Needs work", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateChangesRequested})
	if !first.Success {
		t.Fatalf("CreateFeedback() failed: %s", first.Error.Message)
	}
	nextSecond()
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Still needs work", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateChangesRequested}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	nextSecond()
	approved := ReviewStateApproved
	if res := UpdateFeedback(gitmsg.ReadWorkspace(dir), first.Data.ID, UpdateFeedbackOptions{ReviewState: &approved}); !res.Success {
		t.Fatalf("UpdateFeedback() failed: %s", res.Error.Message)
	}
	prHash := protocol.ParseRef(pr.Data.ID).Value
	summary := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: pr.Data.Repository, Hash: prHash}, nil)
	if !summary.IsBlocked || summary.Approved != 0 {
		t.Errorf("summary = %+v, want the later review of the first version time to block", summary)
	}
	batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: pr.Data.Repository, Hash: prHash}}})
	if got := batch[prHash]; !got.IsBlocked || got.Approved != 0 {
		t.Errorf("batch summary = %+v, want blocked", got)
	}
}

// TestGetFeedbackForPR_oneRowPerHash checks that a feedback that the cache has under two repository URLs is returned one time.
func TestGetFeedbackForPR_oneRowPerHash(t *testing.T) {
	setupTestDB(t)
	const mirrorURL, prHash, fbHash = "https://github.com/test/mirror", "0e0a00000001", "0e0a00000002"
	insertReviewTestCommit(t, reviewTestRepoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	for _, repoURL := range []string{reviewTestRepoURL, mirrorURL} {
		insertReviewTestCommit(t, repoURL, fbHash)
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(repoURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
			PullRequestRepoURL: reviewTestRepoURL, PullRequestHash: prHash, PullRequestBranch: reviewTestBranch,
			ReviewStateField: "approved",
		})
	}
	if res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: prHash}); !res.Success || len(res.Data) != 1 {
		t.Errorf("GetFeedbackForPR = %d rows (%+v), want 1", len(res.Data), res.Error)
	}
}

// TestGetFeedbackForPR_matchesByHash checks that a feedback under another repository URL with a relative reference to the same hash is listed.
func TestGetFeedbackForPR_matchesByHash(t *testing.T) {
	setupTestDB(t)
	const otherURL, prHash, fbHash = "https://github.com/test/other", "0e0b00000001", "0e0b00000002"
	insertReviewTestCommit(t, reviewTestRepoURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	insertTestVerdict(t, otherURL, prHash, fbHash, "alice@t.com", "approved", time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC))
	res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: prHash})
	if !res.Success || len(res.Data) != 1 || res.Data[0].Repository != otherURL {
		t.Errorf("GetFeedbackForPR = %+v, %+v, want the feedback of %s", res.Data, res.Error, otherURL)
	}
}

// trustedWorkspace gives the workspace value whose trusted set is trusted; with none it gives the zero value, whose set [""] admits what nil admits.
func trustedWorkspace(trusted []protocol.RepoID) gitmsg.Workspace {
	if len(trusted) == 0 {
		return gitmsg.Workspace{}
	}
	return gitmsg.Workspace{RepoURL: trusted[0], Forks: trusted[1:]}
}
