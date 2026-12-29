// review_test.go - Tests for pull request CRUD and review config
package review

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetPR_ambiguousPrefix refuses a hash prefix that two pull requests share.
func TestGetPR_ambiguousPrefix(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/ambiguous"
	for _, hash := range []string{"a3b012345678", "a3b912345678"} {
		insertReviewTestCommit(t, repoURL, hash)
		if err := InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
			State: "open",
		}); err != nil {
			t.Fatalf("InsertReviewItem() failed: %v", err)
		}
	}
	res := GetPR(gitmsg.Workspace{}, "a3b")
	if res.Success || res.Error.Code != "NOT_FOUND" {
		t.Fatalf("GetPR() of an ambiguous prefix = %+v, want NOT_FOUND", res)
	}
	if !strings.Contains(res.Error.Message, "ambiguous") {
		t.Errorf("the message should name the ambiguity, got %q", res.Error.Message)
	}
	if res := GetPR(gitmsg.Workspace{}, "a3b0"); !res.Success {
		t.Errorf("GetPR() of a prefix matching one pull request failed: %s", res.Error.Message)
	}
}

// TestGetPR_mirrorHashResolvesByRepository resolves a hash shared by two repository URLs to the row the ref names.
func TestGetPR_mirrorHashResolvesByRepository(t *testing.T) {
	setupTestDB(t)
	const hash = "0a1b2c3d4e5f"
	for _, repoURL := range []string{"https://github.com/test/upstream", "https://github.com/test/fork"} {
		insertReviewTestCommit(t, repoURL, hash)
		if err := InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
			State: "open",
		}); err != nil {
			t.Fatalf("InsertReviewItem() failed: %v", err)
		}
	}
	for _, repoURL := range []string{"https://github.com/test/upstream", "https://github.com/test/fork"} {
		res := GetPR(gitmsg.Workspace{}, repoURL+"#commit:"+hash)
		if !res.Success {
			t.Fatalf("GetPR(gitmsg.Workspace{}, %s) failed: %s", repoURL, res.Error.Message)
		}
		if res.Data.Repository != protocol.RepoID(repoURL) {
			t.Errorf("GetPR(gitmsg.Workspace{}, %s) resolved to %q, want its own row", repoURL, res.Data.Repository)
		}
	}
}

// TestReviewRetract_readsRetractedWithoutSync reads a pull request and its
// feedback back with no fetch and no workspace sync.
func TestReviewRetract_readsRetractedWithoutSync(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Retract me", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	feedback := CreateFeedback(gitmsg.ReadWorkspace(dir), "Looks good to me", CreateFeedbackOptions{
		PullRequest: created.Data.ID,
		ReviewState: ReviewStateApproved,
	})
	if !feedback.Success {
		t.Fatalf("CreateFeedback() failed: %s", feedback.Error.Message)
	}
	if res := RetractFeedback(gitmsg.ReadWorkspace(dir), feedback.Data.ID); !res.Success {
		t.Fatalf("RetractFeedback() failed: %s", res.Error.Message)
	}
	if res := RetractPR(gitmsg.ReadWorkspace(dir), created.Data.ID); !res.Success {
		t.Fatalf("RetractPR() failed: %s", res.Error.Message)
	}

	if single := GetPR(gitmsg.Workspace{}, created.Data.ID); single.Success {
		t.Errorf("GetPR() serves the retracted pull request %s", created.Data.ID)
	}
	listed := GetPullRequests(gitmsg.Workspace{}, reviewTestRepoURL, reviewTestBranch, nil, "", 10)
	if !listed.Success {
		t.Fatalf("GetPullRequests() failed: %s", listed.Error.Message)
	}
	for _, pr := range listed.Data {
		if pr.ID == created.Data.ID {
			t.Errorf("GetPullRequests() serves the retracted pull request %s", created.Data.ID)
		}
	}
	prRef := protocol.ParseRef(created.Data.ID)
	reviews := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: prRef.Repository, Hash: prRef.Value})
	if !reviews.Success {
		t.Fatalf("GetFeedbackForPR() failed: %s", reviews.Error.Message)
	}
	if len(reviews.Data) != 0 {
		t.Errorf("GetFeedbackForPR() serves %d retracted feedback items, want none", len(reviews.Data))
	}
}

func TestPROperations(t *testing.T) {
	t.Parallel()

	t.Run("CreatePR", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := CreatePR(gitmsg.ReadWorkspace(dir), "Add login feature", "Implements OAuth2", CreatePROptions{
			Base:      "main",
			Head:      "feature",
			Reviewers: []string{"bob@test.com"},
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		if res.Data.Subject != "Add login feature" {
			t.Errorf("Subject = %q", res.Data.Subject)
		}
		if res.Data.Body != "Implements OAuth2" {
			t.Errorf("Body = %q", res.Data.Body)
		}
		if res.Data.State != PRStateOpen {
			t.Errorf("State = %q, want open", res.Data.State)
		}
		if len(res.Data.Reviewers) != 1 {
			t.Errorf("len(Reviewers) = %d, want 1", len(res.Data.Reviewers))
		}
	})

	t.Run("GetPR", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Test PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		res := GetPR(gitmsg.Workspace{}, created.Data.ID)
		if !res.Success {
			t.Fatalf("GetPR() failed: %s", res.Error.Message)
		}
		if res.Data.Subject != "Test PR" {
			t.Errorf("Subject = %q", res.Data.Subject)
		}
	})

	t.Run("CreatePR_ignoresConfiguredBranch", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		if err := gitmsg.SetExtConfigValue(dir, "review", "branch", "gitmsg/pr"); err != nil {
			t.Fatalf("SetExtConfigValue() failed: %v", err)
		}
		created := CreatePR(gitmsg.ReadWorkspace(dir), "PR on the fixed branch", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		if created.Data.Branch != ReviewBranch {
			t.Errorf("Branch = %q, want %q", created.Data.Branch, ReviewBranch)
		}
		hash := protocol.ParseRef(created.Data.ID).Value
		if res := GetPR(gitmsg.Workspace{}, hash); !res.Success {
			t.Errorf("GetPR() of the full hash failed: %s", res.Error.Message)
		}
		if res := GetPR(gitmsg.Workspace{}, hash[:8]); !res.Success {
			t.Errorf("GetPR() of an eight-character prefix failed: %s", res.Error.Message)
		}
		versions := GetPRVersions(gitmsg.ReadWorkspace(dir), hash)
		if !versions.Success {
			t.Fatalf("GetPRVersions() failed: %s", versions.Error.Message)
		}
		if len(versions.Data) != 1 {
			t.Errorf("GetPRVersions() returned %d versions, want 1", len(versions.Data))
		}
	})

	t.Run("GetPR_byBareHash", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Prefix PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		res := GetPR(gitmsg.Workspace{}, protocol.ParseRef(created.Data.ID).Value)
		if !res.Success {
			t.Fatalf("GetPR() with a bare hash failed: %s", res.Error.Message)
		}
		if res.Data.ID != created.Data.ID {
			t.Errorf("GetPR() = %q, want %q", res.Data.ID, created.Data.ID)
		}
	})

	t.Run("GetPR_byRawHashPrefix", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Hash PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		parsed := protocol.ParseRef(created.Data.ID)
		prefix := parsed.Value[:6]
		res := GetPR(gitmsg.Workspace{}, prefix)
		if !res.Success {
			t.Fatalf("GetPR() by raw hash prefix failed: %s", res.Error.Message)
		}
		if res.Data.Subject != "Hash PR" {
			t.Errorf("Subject = %q", res.Data.Subject)
		}
	})

	t.Run("UpdatePR", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Original PR", "Original body", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		newSubject := "Updated PR"
		newBody := "Updated body"
		newReviewers := []string{"alice@test.com", "bob@test.com"}
		res := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{
			Subject:   &newSubject,
			Body:      &newBody,
			Reviewers: &newReviewers,
		})
		if !res.Success {
			t.Fatalf("UpdatePR() failed: %s", res.Error.Message)
		}
	})

	t.Run("UpdatePR_notFound", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := UpdatePR(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review", UpdatePROptions{})
		if res.Success {
			t.Error("UpdatePR() should fail for non-existent PR")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})

	t.Run("UpdatePR_allFields", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR failed: %s", created.Error.Message)
		}
		state := PRStateMerged
		base := "develop"
		head := "hotfix"
		closes := []string{"https://github.com/other/repo#commit:abcdef123456"}
		reviewers := []string{"alice@test.com"}
		subject := "New Subject"
		body := "New Body"
		mergeBase := "aaa111"
		mergeHead := "bbb222"
		res := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{
			State: &state, Base: &base, Head: &head, Closes: &closes,
			Reviewers: &reviewers, Subject: &subject, Body: &body,
			MergeBase: &mergeBase, MergeHead: &mergeHead,
		})
		if !res.Success {
			t.Fatalf("UpdatePR() failed: %s", res.Error.Message)
		}
	})

	t.Run("ClosePR", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Closeable PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		res := ClosePR(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if !res.Success {
			t.Fatalf("ClosePR() failed: %s", res.Error.Message)
		}
		if res.Data.State != PRStateClosed {
			t.Errorf("State = %q, want closed", res.Data.State)
		}
	})

	t.Run("ClosePR_invalidState", func(t *testing.T) {
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "PR to close twice", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		first := ClosePR(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if !first.Success {
			t.Fatalf("first ClosePR() failed: %s", first.Error.Message)
		}
		res := ClosePR(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if res.Success {
			t.Error("should fail when closing an already closed PR")
		}
		if res.Error.Code != "INVALID_STATE" {
			t.Errorf("Error.Code = %q, want INVALID_STATE", res.Error.Code)
		}
	})

	t.Run("ClosePR_notFound", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := ClosePR(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review")
		if res.Success {
			t.Error("should fail for non-existent PR")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})

	t.Run("RetractPR", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Retractable PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		res := RetractPR(gitmsg.ReadWorkspace(dir), created.Data.ID)
		if !res.Success {
			t.Fatalf("RetractPR() failed: %s", res.Error.Message)
		}
		if !res.Data {
			t.Error("RetractPR() should return true")
		}
	})

	t.Run("RetractPR_notFound", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := RetractPR(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review")
		if res.Success {
			t.Error("should fail for non-existent PR")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})

	t.Run("CreatePR_withCloses", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		res := CreatePR(gitmsg.ReadWorkspace(dir), "Fix bugs", "", CreatePROptions{
			Base:   "main",
			Head:   "feature",
			Closes: []string{"https://github.com/other/repo#commit:aabb11223344@gitmsg/pm"},
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		if len(res.Data.Closes) != 1 {
			t.Errorf("len(Closes) = %d, want 1", len(res.Data.Closes))
		}
	})

	t.Run("CacheReviewFromCommit_nonReview", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/review", Message: "Just a plain commit", Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch() error = %v", err)
		}
		err = cacheReviewFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/review"}, git.Unsigned)
		if err != nil {
			t.Fatalf("cacheReviewFromCommit() error = %v", err)
		}
		count, qErr := cache.QueryLocked(func(db *sql.DB) (int, error) {
			var c int
			err := db.QueryRow(`SELECT COUNT(*) FROM review_items WHERE hash = ?`, hash).Scan(&c)
			return c, err
		})
		if qErr != nil {
			t.Fatalf("query error = %v", qErr)
		}
		if count != 0 {
			t.Errorf("expected 0 review_items for non-review commit, got %d", count)
		}
	})

	t.Run("CacheReviewFromCommit_gitError", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		err := cacheReviewFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: "nonexistenthash"}, Branch: "gitmsg/review"}, git.Unsigned)
		if err == nil {
			t.Error("should fail with invalid hash")
		}
	})

	t.Run("CacheReviewFromCommit_reviewCommit", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		content := "Test PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`
		hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/review", Message: content, Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch() error = %v", err)
		}
		err = cacheReviewFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/review"}, git.Unsigned)
		if err != nil {
			t.Fatalf("cacheReviewFromCommit() error = %v", err)
		}
		count, qErr := cache.QueryLocked(func(db *sql.DB) (int, error) {
			var c int
			err := db.QueryRow(`SELECT COUNT(*) FROM review_items WHERE hash = ?`, hash).Scan(&c)
			return c, err
		})
		if qErr != nil {
			t.Fatalf("query error = %v", qErr)
		}
		if count < 1 {
			t.Errorf("expected at least 1 review item, got %d", count)
		}
	})
}

func TestCreatePR_cacheFailed(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	dir := initTestRepo(t)

	res := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if res.Success {
		t.Error("should fail with cache not open")
	}
	if res.Error.Code != "CACHE_FAILED" {
		t.Errorf("Error.Code = %q, want CACHE_FAILED", res.Error.Code)
	}
}

func TestGetPR_notFound(t *testing.T) {
	setupTestDB(t)
	res := GetPR(gitmsg.Workspace{}, "nonexistent")
	if res.Success {
		t.Error("GetPR() should fail for non-existent PR")
	}
	if res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
	}
}

func TestGetPR_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	res := GetPR(gitmsg.Workspace{}, "anything")
	if res.Success {
		t.Error("should fail when cache is not open")
	}
}

func TestCacheReviewFromCommit_cacheError(t *testing.T) {
	dir := initTestRepo(t)
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/review", Message: "Test commit", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}

	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	err = cacheReviewFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/review"}, git.Unsigned)
	if err == nil {
		t.Error("should fail with cache not open")
	}
}

func TestCommitFailedPaths(t *testing.T) {
	setupTestDB(t)

	t.Run("CreatePR_commitFailed", func(t *testing.T) {
		t.Parallel()
		res := CreatePR(gitmsg.ReadWorkspace(t.TempDir()), "PR", "", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
		if res.Success {
			t.Error("should fail for non-git directory")
		}
		if res.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
		}
	})

	t.Run("UpdatePR_commitFailed", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR failed: %s", created.Error.Message)
		}
		os.RemoveAll(filepath.Join(dir, ".git", "objects"))
		res := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{})
		if res.Success {
			t.Error("should fail with corrupted git repo")
		}
		if res.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
		}
	})

	t.Run("RetractPR_commitFailed", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		ws := gitmsg.ReadWorkspace(dir)
		created := CreatePR(ws, "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR failed: %s", created.Error.Message)
		}
		os.RemoveAll(filepath.Join(dir, ".git", "objects"))
		res := RetractPR(ws, created.Data.ID)
		if res.Success {
			t.Error("should fail with corrupted git repo")
		}
		if res.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
		}
	})

	t.Run("MergePR_mergeFailed", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "conflict"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Conflict commit", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})
		res := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "conflict"})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		os.RemoveAll(filepath.Join(dir, ".git", "refs", "heads", "conflict"))
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), res.Data.ID, MergeStrategyFF)
		if mergeRes.Success {
			t.Error("should fail when merge fails")
		}
	})

	t.Run("CacheReviewFromCommit_gitGetCommitError", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		err := cacheReviewFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: "abc123456789"}, Branch: "gitmsg/review"}, git.Unsigned)
		if err == nil {
			t.Error("should fail when workdir is not a git repo")
		}
	})
}

func TestMergeOperations(t *testing.T) {
	t.Run("MergePR", func(t *testing.T) {
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "feature"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Feature commit", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		res := CreatePR(gitmsg.ReadWorkspace(dir), "Merge feature", "Merge it", CreatePROptions{
			Base: "main",
			Head: "feature",
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), res.Data.ID, MergeStrategyFF)
		if !mergeRes.Success {
			t.Fatalf("MergePR() failed: %s", mergeRes.Error.Message)
		}
		if mergeRes.Data.State != PRStateMerged {
			t.Errorf("State = %q, want merged", mergeRes.Data.State)
		}
	})

	t.Run("MergePR_requireReview", func(t *testing.T) {
		dir := initTestRepo(t)
		if err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{RequireReview: true}); err != nil {
			t.Fatalf("SaveReviewConfig() failed: %v", err)
		}
		git.ExecGit(dir, []string{"checkout", "-b", "feature"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Feature commit", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		created := CreatePR(gitmsg.ReadWorkspace(dir), "Needs a review", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
		if res.Success || res.Error.Code != "REVIEW_REQUIRED" {
			t.Fatalf("MergePR() without a verdict = %+v, want REVIEW_REQUIRED", res)
		}

		approved := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{
			PullRequest: created.Data.ID,
			ReviewState: ReviewStateApproved,
		})
		if !approved.Success {
			t.Fatalf("CreateFeedback() failed: %s", approved.Error.Message)
		}
		if res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF); !res.Success {
			t.Fatalf("MergePR() after approval failed: %s", res.Error.Message)
		}
	})

	t.Run("MergePR_invalidState", func(t *testing.T) {
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "PR", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		ClosePR(gitmsg.ReadWorkspace(dir), created.Data.ID)
		res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
		if res.Success {
			t.Error("should fail when merging a closed PR")
		}
		if res.Error.Code != "INVALID_STATE" {
			t.Errorf("Error.Code = %q, want INVALID_STATE", res.Error.Code)
		}
	})

	t.Run("MergePR_notFound", func(t *testing.T) {
		dir := initTestRepo(t)
		res := MergePR(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/review", MergeStrategyFF)
		if res.Success {
			t.Error("should fail for non-existent PR")
		}
		if res.Error.Code != "NOT_FOUND" {
			t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
		}
	})

	t.Run("MergePR_withPMCloses", func(t *testing.T) {
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "feature2"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Feature 2", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		res := CreatePR(gitmsg.ReadWorkspace(dir), "Closes issue", "", CreatePROptions{
			Base:   "main",
			Head:   "feature2",
			Closes: []string{"https://github.com/other/repo#commit:aabb11223344@gitmsg/pm"},
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), res.Data.ID, MergeStrategyFF)
		if !mergeRes.Success {
			t.Fatalf("MergePR() failed: %s", mergeRes.Error.Message)
		}
	})

	t.Run("MergePR_closesASprint", func(t *testing.T) {
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "feature3"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Feature 3", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})
		sprint := pm.CreateSprint(gitmsg.ReadWorkspace(dir), "A sprint", "", pm.CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
		if !sprint.Success {
			t.Fatalf("CreateSprint() failed: %s", sprint.Error.Message)
		}
		// The writer refuses a closes of a sprint, so the message is written as an older writer did.
		ws := gitmsg.ReadWorkspace(dir)
		branch := ReviewBranch
		content := testutil.Must(buildPRContentWithState("Closes a sprint", "", CreatePROptions{Base: "#branch:main", Head: "#branch:feature3", Closes: []string{protocol.LocalizeRef(sprint.Data.ID, ws.RepoURL)}}, "", PRStateOpen, nil))
		hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: content, Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("write the pull request: %v", err)
		}
		if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
			t.Fatalf("cache the pull request: %v", err)
		}
		if mergeRes := MergePR(gitmsg.ReadWorkspace(dir), hash, MergeStrategyFF); !mergeRes.Success {
			t.Fatalf("MergePR() failed: %s", mergeRes.Error.Message)
		}
		if got := pm.GetSprint(gitmsg.ReadWorkspace(dir), sprint.Data.ID); !got.Success || got.Data.State != pm.SprintStatePlanned {
			t.Errorf("the sprint after the merge = %+v, want planned", got)
		}
	})

	t.Run("MergePR_remoteHead", func(t *testing.T) {
		dir := initTestRepo(t)
		res := CreatePR(gitmsg.ReadWorkspace(dir), "Remote head PR", "", CreatePROptions{
			Base:                 "#branch:main",
			Head:                 filepath.Join(t.TempDir(), "absent-remote") + "#branch:feature",
			AllowUnpublishedHead: true, // remote URL intentionally unreachable
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), res.Data.ID, MergeStrategyFF)
		if mergeRes.Success {
			t.Error("should fail when cannot fetch remote head")
		}
		if mergeRes.Error.Code != "HEAD_NOT_FOUND" {
			t.Errorf("Error.Code = %q, want HEAD_NOT_FOUND", mergeRes.Error.Code)
		}
	})
}

func TestForkMerge(t *testing.T) {
	setupTestDB(t)

	t.Run("forkPR", func(t *testing.T) {
		dir := initTestRepo(t)
		repoURL := "https://github.com/test/repo"
		forkURL := "https://github.com/fork/repo"

		git.ExecGit(dir, []string{"checkout", "-b", "feature3"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Fork feature", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		forkHash := "deadbeef0123"
		insertReviewTestCommit(t, forkURL, forkHash)
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(forkURL), Hash: forkHash, Branch: reviewTestBranch,
			Type: "pull-request", State: "open",
			Base: repoURL + "#branch:main",
			Head: repoURL + "#branch:feature3",
		})

		if err := gitmsg.AddFork(dir, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		forkRef := forkURL + "#commit:" + forkHash + "@" + reviewTestBranch
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), forkRef, MergeStrategyFF)
		if !mergeRes.Success {
			t.Fatalf("MergePR() for fork PR failed: %s", mergeRes.Error.Message)
		}
		if mergeRes.Data.State != PRStateMerged {
			t.Errorf("State = %q, want merged", mergeRes.Data.State)
		}
	})

	t.Run("forkPR_withCloses", func(t *testing.T) {
		dir := initTestRepo(t)
		repoURL := "https://github.com/test/repo"
		forkURL := "https://github.com/fork/closes"

		git.ExecGit(dir, []string{"checkout", "-b", "feature4"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Fork feature 4", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		forkHash := "deadbeef0124"
		insertReviewTestCommit(t, forkURL, forkHash)
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(forkURL), Hash: forkHash, Branch: reviewTestBranch,
			Type: "pull-request", State: "open",
			Base:   repoURL + "#branch:main",
			Head:   repoURL + "#branch:feature4",
			Closes: "#commit:aabb11223344@gitmsg/pm",
		})

		if err := gitmsg.AddFork(dir, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		forkRef := forkURL + "#commit:" + forkHash + "@" + reviewTestBranch
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), forkRef, MergeStrategyFF)
		if !mergeRes.Success {
			t.Fatalf("MergePR() for fork PR with closes failed: %s", mergeRes.Error.Message)
		}
	})

	t.Run("remoteHeadViaLocalBare", func(t *testing.T) {
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"checkout", "-b", "feature-remote"})
		git.CreateCommit(dir, git.CommitOptions{Message: "Remote feature", AllowEmpty: true})
		git.ExecGit(dir, []string{"checkout", "main"})

		bareDir := t.TempDir()
		git.ExecGit(bareDir, []string{"init", "--bare"})
		git.ExecGit(dir, []string{"push", bareDir, "feature-remote"})

		res := CreatePR(gitmsg.ReadWorkspace(dir), "Remote head via bare", "", CreatePROptions{
			Base: "#branch:main",
			Head: bareDir + "#branch:feature-remote",
		})
		if !res.Success {
			t.Fatalf("CreatePR() failed: %s", res.Error.Message)
		}
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), res.Data.ID, MergeStrategyFF)
		if !mergeRes.Success {
			t.Fatalf("MergePR() with local bare remote failed: %s", mergeRes.Error.Message)
		}
		if mergeRes.Data.State != PRStateMerged {
			t.Errorf("State = %q, want merged", mergeRes.Data.State)
		}
	})

	t.Run("forkPR_commitFailed", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("uid 0 writes to a read-only directory, so chmod cannot make the copy commit fail")
		}
		dir := initTestRepo(t)
		repoURL := "https://github.com/test/repo"
		forkURL := "https://github.com/fork/cfail"

		forkHash := "deadbeef0125"
		insertReviewTestCommit(t, forkURL, forkHash)
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(forkURL), Hash: forkHash, Branch: reviewTestBranch,
			Type: "pull-request", State: "open",
			Base: repoURL + "#branch:main",
			Head: repoURL + "#branch:feature5",
		})

		if err := gitmsg.AddFork(dir, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		if _, err := git.ExecGit(dir, []string{"branch", "feature5", "main"}); err != nil {
			t.Fatalf("branch feature5: %v", err)
		}
		// The object database is read-only, so the fork registration reads and the copy commit fails.
		objects := filepath.Join(dir, ".git", "objects")
		setMode := func(mode os.FileMode) {
			_ = filepath.WalkDir(objects, func(path string, d os.DirEntry, err error) error {
				if err == nil && d.IsDir() {
					_ = os.Chmod(path, mode)
				}
				return nil
			})
		}
		setMode(0o555)
		t.Cleanup(func() { setMode(0o755) })

		forkRef := forkURL + "#commit:" + forkHash + "@" + reviewTestBranch
		mergeRes := MergePR(gitmsg.ReadWorkspace(dir), forkRef, MergeStrategyFF)
		if mergeRes.Success {
			t.Error("should fail when fork copy commit fails")
		}
		if mergeRes.Error.Code != "COMMIT_FAILED" {
			t.Errorf("Error.Code = %q, want COMMIT_FAILED", mergeRes.Error.Code)
		}
	})
}

func TestReviewConfig(t *testing.T) {
	t.Parallel()

	t.Run("GetReviewConfig_empty", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		config := GetReviewConfig(gitmsg.ReadWorkspace(dir))
		if config.Version != "" {
			t.Errorf("Version = %q, want empty", config.Version)
		}
	})

	t.Run("GetForks_empty", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		forks := gitmsg.ReadWorkspace(dir).Forks
		if len(forks) != 0 {
			t.Errorf("len(Forks) = %d, want 0", len(forks))
		}
	})

	t.Run("SaveAndGetReviewConfig", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{
			Version:       "0.1.0",
			RequireReview: true,
		})
		if err != nil {
			t.Fatalf("SaveReviewConfig() error = %v", err)
		}
		config := GetReviewConfig(gitmsg.ReadWorkspace(dir))
		if config.Version != "0.1.0" {
			t.Errorf("Version = %q, want 0.1.0", config.Version)
		}
		if !gitmsg.IsExtInitialized(dir, "review") {
			t.Error("a saved config should carry the version key IsExtInitialized reads")
		}
		if !config.RequireReview {
			t.Error("RequireReview should be true")
		}
	})

	t.Run("SaveReviewConfig_defaultVersion", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{})
		if err != nil {
			t.Fatalf("SaveReviewConfig() error = %v", err)
		}
	})

	t.Run("SaveReviewConfig_update", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.1.0"})
		SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.2.0"})
		config := GetReviewConfig(gitmsg.ReadWorkspace(dir))
		if config.Version != "0.2.0" {
			t.Errorf("Version = %q, want 0.2.0", config.Version)
		}
	})

	t.Run("ForksOfTheValue", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		gitmsg.AddFork(dir, "https://github.com/fork1/repo")
		gitmsg.AddFork(dir, "https://github.com/fork2/repo")
		forks := gitmsg.ReadWorkspace(dir).Forks
		if len(forks) != 2 {
			t.Errorf("len(Forks) = %d, want 2", len(forks))
		}
	})

	t.Run("AddFork", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.1.0"})
		if err := gitmsg.AddFork(dir, "https://github.com/fork/repo"); err != nil {
			t.Fatalf("AddFork() error = %v", err)
		}
		forks := gitmsg.ReadWorkspace(dir).Forks
		if len(forks) != 1 {
			t.Errorf("len(Forks) = %d, want 1", len(forks))
		}
	})

	t.Run("AddFork_duplicate", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.1.0"})
		gitmsg.AddFork(dir, "https://github.com/fork/repo")
		gitmsg.AddFork(dir, "https://github.com/fork/repo")
		forks := gitmsg.ReadWorkspace(dir).Forks
		if len(forks) != 1 {
			t.Errorf("len(Forks) = %d after duplicate add, want 1", len(forks))
		}
	})

	t.Run("RemoveFork", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.1.0"})
		gitmsg.AddFork(dir, "https://github.com/fork1/repo")
		gitmsg.AddFork(dir, "https://github.com/fork2/repo")
		if err := gitmsg.RemoveFork(dir, "https://github.com/fork1/repo"); err != nil {
			t.Fatalf("RemoveFork() error = %v", err)
		}
		forks := gitmsg.ReadWorkspace(dir).Forks
		if len(forks) != 1 {
			t.Errorf("len(Forks) = %d, want 1", len(forks))
		}
	})

	t.Run("SaveReviewConfig_gitError", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		os.RemoveAll(filepath.Join(dir, ".git", "objects"))
		err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{Version: "0.1.0"})
		if err == nil {
			t.Error("should fail with corrupted git repo")
		}
	})
}

// TestGetReviewConfig_stringTrue checks that the string "true" of an older config turns the gate on.
func TestGetReviewConfig_stringTrue(t *testing.T) {
	dir := initTestRepo(t)
	if err := gitmsg.WriteExtConfig(dir, "review", map[string]interface{}{"version": "0.1.0", "require-review": "true"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	if !GetReviewConfig(gitmsg.ReadWorkspace(dir)).RequireReview {
		t.Error("RequireReview = false, want true for the string \"true\"")
	}
}

// requireReviewPR creates a repository with require-review on and an open pull request of the feature branch with reviewers.
func requireReviewPR(t *testing.T, reviewers []string) (string, string) {
	t.Helper()
	setupTestDB(t)
	dir := initTestRepo(t)
	if err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{RequireReview: true}); err != nil {
		t.Fatalf("SaveReviewConfig() failed: %v", err)
	}
	git.ExecGit(dir, []string{"checkout", "-b", "feature"})
	git.CreateCommit(dir, git.CommitOptions{Message: "Feature commit", AllowEmpty: true})
	git.ExecGit(dir, []string{"checkout", "main"})
	created := CreatePR(gitmsg.ReadWorkspace(dir), "Needs a review", "", CreatePROptions{Base: "main", Head: "feature", Reviewers: reviewers})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	return dir, created.Data.ID
}

// TestMergePR_requireReviewEmailCase checks that an approval with a different case of the declared email allows the merge.
func TestMergePR_requireReviewEmailCase(t *testing.T) {
	dir, prID := requireReviewPR(t, []string{"Test@Test.com"})
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF)
	if !res.Success {
		t.Fatalf("MergePR() failed: %s", res.Error.Message)
	}
	if res.Data.State != PRStateMerged {
		t.Errorf("State = %q, want merged", res.Data.State)
	}
}

// TestMergePR_unknownStateKeepsBlock checks that a later feedback with an unknown review state does not remove a change request.
func TestMergePR_unknownStateKeepsBlock(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	git.ExecGit(dir, []string{"config", "user.email", "other@test.com"})
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	git.ExecGit(dir, []string{"config", "user.email", "test@test.com"})
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Needs work", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateChangesRequested}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	nextSecond()
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "A note", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewState("commented")}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
		t.Fatalf("MergePR() with a change request = %+v, want REVIEW_REQUIRED", res)
	}
}

// TestMergePR_feedbackWithOtherBranchBlocks checks that a change request whose reference names another branch blocks the merge.
func TestMergePR_feedbackWithOtherBranchBlocks(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	git.ExecGit(dir, []string{"config", "user.email", "other@test.com"})
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	git.ExecGit(dir, []string{"config", "user.email", "test@test.com"})
	otherBranch := "#commit:" + protocol.ParseRef(prID).Value + "@other-branch"
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "Needs work", CreateFeedbackOptions{PullRequest: otherBranch, ReviewState: ReviewStateChangesRequested}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
		t.Fatalf("MergePR() with a change request on another branch = %+v, want REVIEW_REQUIRED", res)
	}
}

// TestUpdatePR_mergedKeepsMergeFields checks that an edit of a merged pull request succeeds and carries its merge record.
func TestUpdatePR_mergedKeepsMergeFields(t *testing.T) {
	dir, prID := requireReviewPR(t, nil)
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: prID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback() failed: %s", res.Error.Message)
	}
	merged := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF)
	if !merged.Success {
		t.Fatalf("MergePR() failed: %s", merged.Error.Message)
	}
	ref := protocol.ParseRef(prID)
	atMerge, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Hash: ref.Value}, PRStateMerged)
	if err != nil {
		t.Fatalf("GetStateChangeInfo() after the merge: %v", err)
	}
	labels := []string{"kind/bug"}
	edited := UpdatePR(gitmsg.ReadWorkspace(dir), prID, UpdatePROptions{Labels: &labels})
	if !edited.Success {
		t.Fatalf("UpdatePR() of a merged pull request failed: %s", edited.Error.Message)
	}
	if edited.Data.State != PRStateMerged || len(edited.Data.Labels) != 1 || edited.Data.Labels[0] != "kind/bug" {
		t.Errorf("after the edit: state %q, labels %v, want merged with kind/bug", edited.Data.State, edited.Data.Labels)
	}
	if edited.Data.MergeBase == "" || edited.Data.MergeHead == "" {
		t.Errorf("after the edit: merge-base %q, merge-head %q, want the merge record", edited.Data.MergeBase, edited.Data.MergeHead)
	}
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Hash: ref.Value}, PRStateMerged)
	if err != nil || info.MergeBase != edited.Data.MergeBase || info.MergeHead != edited.Data.MergeHead {
		t.Errorf("GetStateChangeInfo() = %+v, %v, want the same merge record", info, err)
	}
	if err == nil && !info.Timestamp.Equal(atMerge.Timestamp) {
		t.Errorf("merge time after the edit = %s, want the time of the merge %s", info.Timestamp, atMerge.Timestamp)
	}
}
