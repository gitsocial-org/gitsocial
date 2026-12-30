// edit_origin_test.go - Tests that a local edit of an imported pull request writes no origin field
package review

import (
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// importedPROrigin is the origin of a pull request that an import wrote.
var importedPROrigin = protocol.Origin{AuthorEmail: "paul@example.test", AuthorName: "Paul", Platform: "github", Time: "2023-06-01T00:00:00Z", URL: "https://forge.example.test/o/r/pull/2"}

// tipOrigin returns the origin fields of the header of the tip of a branch, nil for none.
func tipOrigin(t *testing.T, dir, branch string) *protocol.Origin {
	t.Helper()
	msg := protocol.ParseMessage(testutil.TipMessage(t, dir, branch))
	if msg == nil {
		t.Fatalf("the tip of %s has no GitMsg header", branch)
	}
	return protocol.ExtractOrigin(&msg.Header)
}

// TestReviewUpdate_writesNoOrigin: two local edits of an imported pull request write no origin field, and the pull request keeps its shown author, time and origin.
func TestReviewUpdate_writesNoOrigin(t *testing.T) {
	setupTestDB(t)
	dir, _ := pushedFeatureRepo(t)
	created := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature", Origin: &importedPROrigin})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	for n, label := range []string{"kind/bug", "kind/feature"} {
		labels := []string{label}
		if r := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{Labels: &labels}); !r.Success {
			t.Fatalf("UpdatePR %d: %s", n+1, r.Error.Message)
		}
		if got := tipOrigin(t, dir, ReviewBranch); got != nil {
			t.Errorf("edit %d wrote the origin fields %+v, want none", n+1, got)
		}
		pr := GetPR(gitmsg.ReadWorkspace(dir), created.Data.ID).Data
		if want := time.Date(2023, 6, 1, 0, 0, 0, 0, time.UTC); pr.Author.Name != "Paul" || pr.Author.Email != "paul@example.test" || !pr.Timestamp.Equal(want) {
			t.Errorf("after edit %d the pull request shows %+v at %s, want Paul at %s", n+1, pr.Author, pr.Timestamp, want)
		}
		if pr.Origin == nil || *pr.Origin != importedPROrigin {
			t.Errorf("after edit %d the origin is %+v, want %+v", n+1, pr.Origin, importedPROrigin)
		}
	}
}

// TestAdoptPR_copyOfAnImportKeepsTheOrigin: the copy of an imported fork pull request, by an adoption or by a close, keeps the origin fields of its original, and the close edit after the copy writes none.
func TestAdoptPR_copyOfAnImportKeepsTheOrigin(t *testing.T) {
	for _, mode := range []string{"adopt", "close"} {
		t.Run(mode, func(t *testing.T) {
			setupTestDB(t)
			alice, bob, upstreamURL, forkURL := forkPRFixture(t)
			created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", Origin: &importedPROrigin})
			if !created.Success {
				t.Fatalf("CreatePR: %s", created.Error.Message)
			}
			if err := gitmsg.AddFork(alice, forkURL); err != nil {
				t.Fatalf("AddFork: %v", err)
			}
			copyRev := ReviewBranch
			res := AdoptPR(gitmsg.ReadWorkspace(alice), created.Data.ID)
			if mode == "close" {
				copyRev = ReviewBranch + "~1"
				res = ClosePR(gitmsg.ReadWorkspace(alice), created.Data.ID)
				if got := tipOrigin(t, alice, ReviewBranch); got != nil {
					t.Errorf("the close edit wrote the origin fields %+v, want none", got)
				}
			}
			if !res.Success {
				t.Fatalf("%s: %s", mode, res.Error.Message)
			}
			if adoptionCount(t, alice) != 1 {
				t.Fatalf("%s wrote no copy", mode)
			}
			if got := tipOrigin(t, alice, copyRev); got == nil || *got != importedPROrigin {
				t.Errorf("the copy has the origin fields %+v, want %+v", got, importedPROrigin)
			}
			if res.Data.Origin == nil || *res.Data.Origin != importedPROrigin {
				t.Errorf("the copy has the origin %+v, want %+v", res.Data.Origin, importedPROrigin)
			}
		})
	}
}

// localMergeOfAnImport merges an imported pull request that closes an imported issue in the workspace, and returns the workspace, the pull request and the time before the merge.
func localMergeOfAnImport(t *testing.T) (gitmsg.Workspace, PullRequest, time.Time) {
	t.Helper()
	setupTestDB(t)
	dir, _ := pushedFeatureRepo(t)
	issueOrigin := protocol.Origin{AuthorEmail: "carol@example.test", AuthorName: "Carol", Platform: "github", Time: "2024-01-01T00:00:00Z", URL: "https://forge.example.test/o/r/issues/1"}
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{Origin: &issueOrigin})
	if !issue.Success {
		t.Fatalf("CreateIssue: %s", issue.Error.Message)
	}
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature", Closes: []string{issue.Data.ID}, Origin: &importedPROrigin})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	before := time.Now().Add(-time.Second)
	if r := MergePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, MergeStrategyFF); !r.Success {
		t.Fatalf("MergePR: %s", r.Error.Message)
	}
	return gitmsg.ReadWorkspace(dir), pr.Data, before
}

// TestGetStateChangeInfo_localMergeOfAnImport: the merge of an imported pull request in the workspace is by the user who merged it, at the time of the merge.
func TestGetStateChangeInfo_localMergeOfAnImport(t *testing.T) {
	ws, pr, before := localMergeOfAnImport(t)
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: ws.RepoURL, Hash: protocol.RefHash(pr.ID)}, PRStateMerged)
	if err != nil {
		t.Fatalf("GetStateChangeInfo: %v", err)
	}
	if info.Author.Email != ws.Email || info.Timestamp.Before(before) {
		t.Errorf("merged by %s <%s> at %s, want %s after %s", info.Author.Name, info.Author.Email, info.Timestamp, ws.Email, before)
	}
}

// TestTimeline_localMergeHidesTheCloseOfAnImport: the timeline has the merge of an imported pull request by the user and no close of the imported issue that the merge closes.
func TestTimeline_localMergeHidesTheCloseOfAnImport(t *testing.T) {
	ws, _, _ := localMergeOfAnImport(t)
	timeline := social.GetTimelinePosts(ws, &social.GetPostsOptions{SkipUnpushed: true})
	if !timeline.Success {
		t.Fatalf("timeline: %s", timeline.Error.Message)
	}
	var actions []string
	for _, p := range timeline.Data {
		if p.Action != "" {
			actions = append(actions, p.Action+" by "+p.Author.Email)
		}
	}
	if want := []string{"merged by " + ws.Email}; !slices.Equal(actions, want) {
		t.Errorf("timeline actions = %v, want %v", actions, want)
	}
}
