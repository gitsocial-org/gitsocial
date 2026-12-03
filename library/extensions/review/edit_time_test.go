// edit_time_test.go - Tests of the author time of an edit of a pull request and a feedback
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestReviewEdits_lastWriteIsLatest writes two pull request edits, and a feedback edit and its retraction, with no wait in the test, 3 times: the last write is the latest version, and each version has a later second than the one before it and none is after the clock.
func TestReviewEdits_lastWriteIsLatest(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	branch := gitmsg.GetExtBranch(dir, "review")
	tip := func() int64 { return testutil.TipAuthorTime(t, dir, branch) }
	first, second := "First edit", "Second edit"
	approved := ReviewStateApproved
	for run := range 3 {
		pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "", CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})
		if !pr.Success {
			t.Fatalf("CreatePR: %s", pr.Error.Message)
		}
		prTimes := append(make([]int64, 0, 3), tip())
		fb := CreateFeedback(gitmsg.ReadWorkspace(dir), "A comment", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateChangesRequested})
		if !fb.Success {
			t.Fatalf("CreateFeedback: %s", fb.Error.Message)
		}
		feedbackTimes := append(make([]int64, 0, 3), tip())
		for _, subject := range []string{first, second} {
			if r := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Subject: &subject}); !r.Success {
				t.Fatalf("UpdatePR: %s", r.Error.Message)
			}
			prTimes = append(prTimes, tip())
		}
		if r := UpdateFeedback(gitmsg.ReadWorkspace(dir), fb.Data.ID, UpdateFeedbackOptions{ReviewState: &approved}); !r.Success {
			t.Fatalf("UpdateFeedback: %s", r.Error.Message)
		}
		feedbackTimes = append(feedbackTimes, tip())
		if r := RetractFeedback(gitmsg.ReadWorkspace(dir), fb.Data.ID); !r.Success {
			t.Fatalf("RetractFeedback: %s", r.Error.Message)
		}
		feedbackTimes = append(feedbackTimes, tip())
		if got := GetPR(gitmsg.ReadWorkspace(dir), pr.Data.ID); !got.Success || got.Data.Subject != second {
			t.Errorf("run %d: pull request subject = %q, want %q of the last edit", run, got.Data.Subject, second)
		}
		key := protocol.CommitKey{RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Hash: protocol.RefHash(pr.Data.ID)}
		if got := GetFeedbackForPR(gitmsg.ReadWorkspace(dir), key); !got.Success || len(got.Data) != 0 {
			t.Errorf("run %d: feedback of the pull request = %+v, want none after the retraction", run, got.Data)
		}
		testutil.CheckVersionTimes(t, "pull request", prTimes)
		testutil.CheckVersionTimes(t, "feedback", feedbackTimes)
	}
}

// TestMergePR_approvalAfterTwoFastUpdates counts an approval that is written after two edits and a tip update of the pull request in one second as an approval of the present version.
func TestMergePR_approvalAfterTwoFastUpdates(t *testing.T) {
	setupTestDB(t)
	dir, prID := gatePR(t, nil)
	moveHead(t, dir)
	for _, subject := range []string{"One", "Two"} {
		if r := UpdatePR(gitmsg.ReadWorkspace(dir), prID, UpdatePROptions{Subject: &subject}); !r.Success {
			t.Fatalf("UpdatePR: %s", r.Error.Message)
		}
	}
	if r := UpdatePRTips(gitmsg.ReadWorkspace(dir), prID); !r.Success {
		t.Fatalf("UpdatePRTips: %s", r.Error.Message)
	}
	reviewAs(t, dir, prID, "carol@test.com", ReviewStateApproved)
	if r := MergePR(gitmsg.ReadWorkspace(dir), prID, MergeStrategyFF); !r.Success {
		t.Errorf("MergePR after an approval of the present version = %s %s, want a merge", r.Error.Code, r.Error.Message)
	}
}

// TestTimeline_fastEditThenMergeHidesTheClose gives a merge that closes an issue one timeline entry when an edit of the pull request is in the same second before it.
func TestTimeline_fastEditThenMergeHidesTheClose(t *testing.T) {
	setupTestDB(t)
	dir, _ := pushedFeatureRepo(t)
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue: %s", issue.Error.Message)
	}
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature", Closes: []string{issue.Data.ID}})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	subject := "Renamed"
	if r := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Subject: &subject}); !r.Success {
		t.Fatalf("UpdatePR: %s", r.Error.Message)
	}
	if r := MergePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, MergeStrategyFF); !r.Success {
		t.Fatalf("MergePR: %s", r.Error.Message)
	}
	timeline := social.GetPosts(gitmsg.ReadWorkspace(dir), "timeline", &social.GetPostsOptions{SkipUnpushed: true})
	if !timeline.Success {
		t.Fatalf("timeline: %s", timeline.Error.Message)
	}
	actions := map[string]int{}
	for _, post := range timeline.Data {
		actions[post.Action]++
	}
	if actions["merged"] != 1 || actions["closed"] != 0 {
		t.Errorf("timeline actions = %v, want one merge and no close", actions)
	}
}
