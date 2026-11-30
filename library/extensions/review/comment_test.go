// comment_test.go - Tests for review comment integration with social extension
package review

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

func TestGetCommentsByKey_feedbackNoComments(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/fbcmt-repo"
	hash := "fc0e12345678"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
		ReviewStateField: "approved"})

	refStr := repoURL + "#commit:" + hash + "@" + reviewTestBranch
	res := GetCommentsByKey(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: hash}, refStr)
	if !res.Success {
		t.Fatalf("GetCommentsByKey() failed: %s", res.Error.Message)
	}
	if len(res.Data) != 0 {
		t.Errorf("expected 0 comments, got %d", len(res.Data))
	}
}

func TestGetCommentsByKey_feedbackQueryError(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/fbsqerr"
	hash := "fc4e42345678"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback"})

	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP TABLE IF EXISTS social_items")
		return nil
	})

	refStr := repoURL + "#commit:" + hash + "@" + reviewTestBranch
	res := GetCommentsByKey(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: hash}, refStr)
	if res.Success {
		t.Error("should fail when the social item table is dropped")
	}
	if res.Error.Code != "QUERY_FAILED" {
		t.Errorf("Error.Code = %q, want QUERY_FAILED", res.Error.Code)
	}
}

func TestGetCommentsByKey_feedbackWithComments(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/fbcmt-repo2"
	fbHash := "fc2e22345678"
	socialBranch := "gitmsg/social"
	insertReviewTestCommit(t, repoURL, fbHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		ReviewStateField: "approved"})

	commentHash := "fc3e32345678"
	cache.InsertCommits([]cache.Commit{{
		Hash: commentHash, RepoURL: protocol.RepoID(repoURL), Branch: socialBranch,
		AuthorName: "Reply", AuthorEmail: "reply@test.com",
		Message: "Thanks!", Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}})
	social.InsertSocialItem(social.SocialItem{
		RepoURL: protocol.RepoID(repoURL), Hash: commentHash, Branch: socialBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: protocol.RepoID(repoURL), Valid: true},
		OriginalHash:    fbHash,
		OriginalBranch:  reviewTestBranch,
	})

	refStr := repoURL + "#commit:" + fbHash + "@" + reviewTestBranch
	res := GetCommentsByKey(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: fbHash}, refStr)
	if !res.Success {
		t.Fatalf("GetCommentsByKey() failed: %s", res.Error.Message)
	}
	if len(res.Data) != 1 {
		t.Errorf("expected 1 comment, got %d", len(res.Data))
	}
}
