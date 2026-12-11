// merge_gate_test.go - Tests for the approvals that the require-review gate of pr merge counts
package review

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// gatePR gives a workspace with require-review on and an open pull request of the pushed feature branch with the reviewers.
func gatePR(t *testing.T, reviewers []string) (dir, prID string) {
	t.Helper()
	dir, _ = pushedFeatureRepo(t)
	if err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{RequireReview: true}); err != nil {
		t.Fatalf("SaveReviewConfig: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature", Reviewers: reviewers})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	return dir, created.Data.ID
}

// reviewAs writes a feedback with the review state as the reviewer of the email.
func reviewAs(t *testing.T, dir, prID, email string, state ReviewState) {
	t.Helper()
	if _, err := git.ExecGit(dir, []string{"config", "user.email", email}); err != nil {
		t.Fatalf("config user.email: %v", err)
	}
	defer func() { _, _ = git.ExecGit(dir, []string{"config", "user.email", "test@test.com"}) }()
	if res := CreateFeedback(gitmsg.ReadWorkspace(dir), "review", CreateFeedbackOptions{PullRequest: prID, ReviewState: state}); !res.Success {
		t.Fatalf("CreateFeedback: %s", res.Error.Message)
	}
}

// moveHead pushes a new commit on the feature branch in a new second.
func moveHead(t *testing.T, dir string) {
	t.Helper()
	nextSecond()
	if _, err := git.ExecGit(dir, []string{"checkout", "feature"}); err != nil {
		t.Fatalf("checkout feature: %v", err)
	}
	commitFile(t, dir, "feature2.txt", "two\n", "feature two")
	publish(t, dir, "feature")
	if _, err := git.ExecGit(dir, []string{"checkout", "main"}); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
}

// recordTips runs pr update in a new second, and starts the next second for the writes after it.
func recordTips(t *testing.T, dir, prID string) {
	t.Helper()
	nextSecond()
	if res := UpdatePRTips(gitmsg.ReadWorkspace(dir), prID); !res.Success {
		t.Fatalf("UpdatePRTips: %s", res.Error.Message)
	}
	nextSecond()
}

// assertStaleRefusal checks a REVIEW_STALE refusal that names each email of want and no email of other, and that writes nothing.
func assertStaleRefusal(t *testing.T, dir, prID string, want, other []string) {
	t.Helper()
	before := mergeWriteState(t, dir)
	res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF)
	if res.Success || res.Error.Code != "REVIEW_STALE" {
		t.Fatalf("MergePR() with a stale approval = %+v, want REVIEW_STALE", res)
	}
	for _, email := range want {
		if !strings.Contains(res.Error.Message, email) {
			t.Errorf("message %q does not name %s", res.Error.Message, email)
		}
	}
	for _, email := range other {
		if strings.Contains(res.Error.Message, email) {
			t.Errorf("message %q names %s, whose verdict counts", res.Error.Message, email)
		}
	}
	if after := mergeWriteState(t, dir); after != before {
		t.Errorf("refs after the refusal = %q, want %q", after, before)
	}
	if pr := GetPR(gitmsg.Workspace{}, prID); !pr.Success || pr.Data.State != PRStateOpen {
		t.Errorf("pull request after the refusal = %+v, want open", pr)
	}
}

// mustMerge merges the pull request and fails the test on a refusal.
func mustMerge(t *testing.T, dir, prID string) {
	t.Helper()
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); !res.Success {
		t.Fatalf("MergePR: %s %s", res.Error.Code, res.Error.Message)
	}
}

// TestMergePR_staleApprovalDoesNotPermit checks that with require-review on, an approval of an older head-tip does not permit the merge after pr update, and that a new approval of the present head-tip does.
func TestMergePR_staleApprovalDoesNotPermit(t *testing.T) {
	setupTestDB(t)
	t.Run("flow", func(t *testing.T) {
		dir, prID := gatePR(t, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		moveHead(t, dir)
		if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "HEAD_MOVED" {
			t.Fatalf("MergePR() over a moved head = %+v, want HEAD_MOVED", res)
		}
		recordTips(t, dir, prID)
		assertStaleRefusal(t, dir, prID, []string{"carol@test.com"}, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		mustMerge(t, dir, prID)
	})
	t.Run("declaredReviewerBesideAFreshApproval", func(t *testing.T) {
		dir, prID := gatePR(t, []string{"carol@test.com"})
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		moveHead(t, dir)
		recordTips(t, dir, prID)
		reviewAs(t, dir, prID, "dave@test.com", ReviewStateApproved)
		assertStaleRefusal(t, dir, prID, []string{"carol@test.com"}, []string{"dave@test.com"})
	})
	t.Run("undeclaredStaleBesideAFreshApproval", func(t *testing.T) {
		dir, prID := gatePR(t, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		moveHead(t, dir)
		recordTips(t, dir, prID)
		reviewAs(t, dir, prID, "dave@test.com", ReviewStateApproved)
		mustMerge(t, dir, prID)
	})
}

// TestMergePR_staleChangeRequestStillBlocks checks that a change request of an older head-tip blocks the merge until its reviewer gives a new verdict.
func TestMergePR_staleChangeRequestStillBlocks(t *testing.T) {
	setupTestDB(t)
	dir, prID := gatePR(t, nil)
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateChangesRequested)
	moveHead(t, dir)
	recordTips(t, dir, prID)
	reviewAs(t, dir, prID, "dave@test.com", ReviewStateApproved)
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
		t.Fatalf("MergePR() with a stale change request = %+v, want REVIEW_REQUIRED", res)
	}
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
	mustMerge(t, dir, prID)
}

// TestMergePR_approvalOfThePresentTipPermits checks the cases of the gate on a pull request whose head moved: an approval of the present head-tip permits the merge, of the workspace, of a registered fork and in another case of a declared email, and a repository that is not trusted gives no verdict.
func TestMergePR_approvalOfThePresentTipPermits(t *testing.T) {
	setupTestDB(t)
	movedPR := func(t *testing.T, reviewers []string) (string, string) {
		dir, prID := gatePR(t, reviewers)
		moveHead(t, dir)
		recordTips(t, dir, prID)
		return dir, prID
	}
	t.Run("workspace", func(t *testing.T) {
		dir, prID := movedPR(t, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		mustMerge(t, dir, prID)
	})
	t.Run("registeredFork", func(t *testing.T) {
		dir, prID := movedPR(t, nil)
		const forkURL = "https://github.com/test/fork"
		if err := gitmsg.AddFork(dir, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		insertFeedbackAt(t, forkURL, forkURL, protocol.ParseRef(prID).Value, "0e1300000001", "fay@t.com", "approved", time.Now())
		mustMerge(t, dir, prID)
	})
	t.Run("emailCase", func(t *testing.T) {
		dir, prID := movedPR(t, []string{"Carol@Test.com"})
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		mustMerge(t, dir, prID)
	})
	t.Run("untrustedRepository", func(t *testing.T) {
		dir, prID := movedPR(t, nil)
		hash := protocol.ParseRef(prID).Value
		const followedURL = "https://github.com/test/followed"
		insertFeedbackAt(t, followedURL, followedURL, hash, "0e1300000002", "mallory@t.com", "approved", time.Now())
		if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_REQUIRED" {
			t.Fatalf("MergePR() with an approval of a repository that is not trusted = %+v, want REVIEW_REQUIRED", res)
		}
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		insertFeedbackAt(t, followedURL, followedURL, hash, "0e1300000003", "trent@t.com", "changes-requested", time.Now())
		mustMerge(t, dir, prID)
	})
}

// TestMergePR_approvalWithNoHeadTip checks a pull request with no head-tip: an approval counts while no version records a head-tip, and is stale when pr update records one after it.
func TestMergePR_approvalWithNoHeadTip(t *testing.T) {
	setupTestDB(t)
	noTipPR := func(t *testing.T) (string, string) {
		dir := initTestRepo(t)
		if err := SaveReviewConfig(gitmsg.ReadWorkspace(dir), ReviewConfig{RequireReview: true}); err != nil {
			t.Fatalf("SaveReviewConfig: %v", err)
		}
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Later work", "", CreatePROptions{Base: "main", Head: "later", AllowUnpublishedHead: true})
		if !created.Success || created.Data.HeadTip != "" {
			t.Fatalf("CreatePR = %+v, want a pull request with no head-tip", created)
		}
		reviewAs(t, dir, created.Data.ID, "carol@test.com", ReviewStateApproved)
		nextSecond()
		if _, err := git.ExecGit(dir, []string{"checkout", "-b", "later"}); err != nil {
			t.Fatalf("checkout later: %v", err)
		}
		commitFile(t, dir, "later.txt", "later\n", "later work")
		publish(t, dir, "later")
		if _, err := git.ExecGit(dir, []string{"checkout", "main"}); err != nil {
			t.Fatalf("checkout main: %v", err)
		}
		return dir, created.Data.ID
	}
	t.Run("noVersionRecordsAHeadTip", func(t *testing.T) {
		dir, prID := noTipPR(t)
		labels := []string{"kind/feature"}
		if res := UpdatePR(gitmsg.ReadWorkspace(dir), prID, UpdatePROptions{Labels: &labels}); !res.Success || res.Data.HeadTip != "" {
			t.Fatalf("UpdatePR = %+v, want a new version with no head-tip", res)
		}
		mustMerge(t, dir, prID)
	})
	t.Run("headTipRecordedAfterTheApproval", func(t *testing.T) {
		dir, prID := noTipPR(t)
		recordTips(t, dir, prID)
		assertStaleRefusal(t, dir, prID, []string{"carol@test.com"}, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		mustMerge(t, dir, prID)
	})
}

// gateForkURL is the repository of the proposals of the gate tests.
const gateForkURL = "https://forge.example/fay/app"

// insertProposal stores a proposal of the fork with the tips and the time that edits the pull request, and reconciles the versions.
func insertProposal(t *testing.T, ws gitmsg.Workspace, prID, hash, baseTip, headTip string, at time.Time) protocol.CommitKey {
	t.Helper()
	edits := string(ws.RepoURL) + "#commit:" + protocol.ParseRef(prID).Value + "@" + reviewTestBranch
	message := "Add feature\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:feature\"; base-tip=\"" + baseTip + "\"; head-tip=\"" + headTip + "\"; edits=\"" + edits + "\"; v=\"0.1.0\""
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: gateForkURL, Branch: reviewTestBranch, AuthorName: "Fay", AuthorEmail: "fay@test.com", Message: message, Timestamp: at}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	return protocol.CommitKey{RepoURL: gateForkURL, Hash: hash}
}

// TestMergePR_proposalIsNoVersionOfTheGate checks that a pending or declined proposal with another head-tip after an approval does not make the approval stale, in the gate and in the version-aware reviews.
func TestMergePR_proposalIsNoVersionOfTheGate(t *testing.T) {
	setupTestDB(t)
	for _, declined := range []bool{false, true} {
		dir, prID := gatePR(t, nil)
		reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
		ws := gitmsg.ReadWorkspace(dir)
		hash := "0e2100000001"
		if declined {
			hash = "0e2100000002"
		}
		proposal := insertProposal(t, ws, prID, hash, "0e21000000aa", "0e21000000bb", time.Now().Add(time.Minute))
		if declined {
			if err := cache.RecordDecline(proposal); err != nil {
				t.Fatalf("RecordDecline: %v", err)
			}
		}
		if versions := GetPRVersions(ws, prID); !versions.Success || len(versions.Data) != 2 || !versions.Data[1].IsProposal {
			t.Fatalf("GetPRVersions = %+v, want the pull request and the proposal", versions)
		}
		reviews := GetVersionAwareReviews(ws, prID)
		if !reviews.Success || len(reviews.Data) != 1 || reviews.Data[0].Stale {
			t.Errorf("declined %v: GetVersionAwareReviews = %+v, want one approval that is not stale", declined, reviews)
		}
		mustMerge(t, dir, prID)
	}
}

// TestMergePR_acceptedProposalIsAVersion checks that an accepted proposal with another head-tip makes an approval before it stale, and that a review after it is of the proposal, which has the label proposal and no number.
func TestMergePR_acceptedProposalIsAVersion(t *testing.T) {
	setupTestDB(t)
	dir, prID := gatePR(t, nil)
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
	nextSecond()
	ws := gitmsg.ReadWorkspace(dir)
	proposal := insertProposal(t, ws, prID, "0e2200000001", "0e22000000aa", "0e22000000bb", time.Now())
	if err := cache.RecordAcceptance(proposal); err != nil {
		t.Fatalf("RecordAcceptance: %v", err)
	}
	if res := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); res.Success || res.Error.Code != "REVIEW_STALE" {
		t.Fatalf("MergePR() with an approval before an accepted proposal = %+v, want REVIEW_STALE", res)
	}
	nextSecond()
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
	reviews := GetVersionAwareReviews(gitmsg.ReadWorkspace(dir), prID)
	if !reviews.Success || len(reviews.Data) != 1 || reviews.Data[0].ReviewedVersion != 0 || reviews.Data[0].ReviewedLabel != "proposal" || reviews.Data[0].CurrentVersion != 0 || reviews.Data[0].CurrentLabel != "proposal" || reviews.Data[0].Stale {
		t.Errorf("GetVersionAwareReviews = %+v, want one approval of the accepted proposal that is not stale", reviews)
	}
}

// TestMergePR_reviewAfterAPendingProposalIsOfTheVersionBefore checks that a review after a pending proposal is of the version of the owner before it, so a later version of the owner with the tips of the proposal makes the review stale.
func TestMergePR_reviewAfterAPendingProposalIsOfTheVersionBefore(t *testing.T) {
	setupTestDB(t)
	dir, prID := gatePR(t, nil)
	moveHead(t, dir)
	nextSecond()
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
	recordTips(t, dir, prID)
	ws := gitmsg.ReadWorkspace(dir)
	before := GetVersionAwareReviews(ws, prID)
	versions := GetPRVersions(ws, prID)
	if !before.Success || len(before.Data) != 1 || !versions.Success || len(versions.Data) != 2 {
		t.Fatalf("reviews = %+v, versions = %+v, want one review and two versions of the owner", before, versions)
	}
	latest := versions.Data[1]
	insertProposal(t, ws, prID, "0e2300000001", latest.BaseTip, latest.HeadTip, before.Data[0].ReviewedAt)
	if versions := GetPRVersions(ws, prID); !versions.Success || len(versions.Data) != 3 || !versions.Data[1].IsProposal {
		t.Fatalf("GetPRVersions = %+v, want the proposal between the two versions of the owner", versions)
	}
	reviews := GetVersionAwareReviews(ws, prID)
	if !reviews.Success || len(reviews.Data) != 1 || reviews.Data[0].ReviewedVersion != 1 || reviews.Data[0].ReviewedLabel != "original" || !reviews.Data[0].Stale {
		t.Errorf("GetVersionAwareReviews = %+v, want a stale review of the original", reviews)
	}
	assertStaleRefusal(t, dir, prID, []string{"carol@test.com"}, nil)
}
