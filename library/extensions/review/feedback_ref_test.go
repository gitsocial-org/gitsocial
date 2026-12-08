// feedback_ref_test.go - Tests of the pull request that the feedback writer names
package review

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCreateFeedback_pullRequestOfAUserRef reads the pull request of a feedback as a reference from a user: a short prefix gives a verdict that the summary counts, and a hash of no item, of an issue or of a feedback is refused with no commit.
func TestCreateFeedback_pullRequestOfAUserRef(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "The body", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{})
	if !pr.Success || !issue.Success {
		t.Fatalf("create: %+v %+v", pr.Error, issue.Error)
	}
	hash := protocol.RefHash(pr.Data.ID)
	approved := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: hash[:7], ReviewState: ReviewStateApproved})
	if !approved.Success {
		t.Fatalf("CreateFeedback with a prefix: %s", approved.Error.Message)
	}
	key := protocol.CommitKey{RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Hash: hash}
	if summary := GetReviewSummary(gitmsg.ReadWorkspace(dir), key, nil); summary.Approved != 1 {
		t.Errorf("summary after an approval by a prefix = %+v, want one approval", summary)
	}
	branch := ReviewBranch
	tip, _ := git.ReadRef(dir, branch)
	for _, ref := range []string{"abcdefabcdef", protocol.RefHash(issue.Data.ID), protocol.RefHash(approved.Data.ID)} {
		if r := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: ref, ReviewState: ReviewStateApproved}); r.Success || r.Error.Code != "NOT_FOUND" {
			t.Errorf("CreateFeedback with %s = %+v, want NOT_FOUND", ref, r)
		}
	}
	if now, _ := git.ReadRef(dir, branch); now != tip {
		t.Error("a refused feedback wrote a commit")
	}
}

// TestCreateFeedback_quotesTheSubjectOfThePullRequest writes the subject of the pull request in the reference section so that a reader of the section reads it back.
func TestCreateFeedback_quotesTheSubjectOfThePullRequest(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "The body", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	if r := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved}); !r.Success {
		t.Fatalf("CreateFeedback: %s", r.Error.Message)
	}
	tip, _ := git.ReadRef(dir, ReviewBranch)
	commit, err := git.GetCommit(dir, tip)
	if err != nil {
		t.Fatalf("read the feedback: %v", err)
	}
	msg := protocol.ParseMessage(commit.Message)
	if msg == nil || len(msg.References) != 1 || protocol.UnquoteContent(msg.References[0].Metadata) != "Add feature" {
		t.Errorf("the reference section of %q, want the subject of the pull request", strings.TrimSpace(commit.Message))
	}
}

// TestCreateFeedback_sectionTimeInUTC: the reference section of a feedback gives the instant of the time of its pull request in UTC, also when the cache row has an offset.
func TestCreateFeedback_sectionTimeInUTC(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET timestamp = '2025-03-01T12:00:00+02:00' WHERE hash = ?`, protocol.ParseRef(pr.Data.ID).Value)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved}); !r.Success {
		t.Fatalf("CreateFeedback: %s", r.Error.Message)
	}
	msg := protocol.ParseMessage(testutil.TipMessage(t, dir, ReviewBranch))
	if msg == nil || len(msg.References) != 1 || msg.References[0].Time != "2025-03-01T10:00:00Z" {
		t.Errorf("the reference section of the feedback = %+v, want the time 2025-03-01T10:00:00Z", msg)
	}
}
