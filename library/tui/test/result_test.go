// result_test.go - A result of a command reaches its view only while the view shows the location of the command
package test

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// push is the navigation that opens a location.
func push(loc tuicore.Location) tuicore.NavigateMsg {
	return tuicore.NavigateMsg{Location: loc, Action: tuicore.NavPush}
}

// TestResults_lateResultOfThePostBefore: a refresh of post A in flight, then post B: B shows, with no error of a post not found.
func TestResults_lateResultOfThePostBefore(t *testing.T) {
	f := SetupFixture(t)
	postB := social.CreatePost(gitmsg.ReadWorkspace(f.Workdir), "Second post of the result test", nil)
	if !postB.Success {
		t.Fatal("seed: post")
	}
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocDetail(f.PostID))
	refreshA := h.hold(tuisocial.FetchCompletedMsg{Auto: true})
	h.NavigateTo(tuicore.LocDetail(postB.Data.ID))
	h.processCmds(refreshA, 0)
	out := rendered(h)
	if strings.Contains(out, "not found in thread") || !strings.Contains(out, "Second post of the result test") {
		t.Errorf("post B after the late refresh of post A:\n%s", out)
	}
}

// TestResults_lateResultOfTheIssueBefore: the late load of issue A does not show in the view of issue B, so close acts on B.
func TestResults_lateResultOfTheIssueBefore(t *testing.T) {
	f := SetupFixture(t)
	issueB := pm.CreateIssue(gitmsg.ReadWorkspace(f.Workdir), "Second issue of the result test", "", pm.CreateIssueOptions{})
	if !issueB.Success {
		t.Fatal("seed: issue")
	}
	h := New(t, f.Workdir, f.CacheDir)
	loadA := h.hold(push(tuicore.LocPMIssueDetail(f.IssueID)))
	h.NavigateTo(tuicore.LocPMIssueDetail(issueB.Data.ID))
	h.processCmds(loadA, 0)
	if out := frameOfTheView(h.Rendered()); !strings.Contains(out, "Second issue of the result test") {
		t.Fatalf("issue B after the late load of issue A:\n%s", out)
	}
	h.SendKeys("C", "y")
	if got := pm.GetIssue(gitmsg.Workspace{}, issueB.Data.ID); got.Data.State != pm.StateClosed {
		t.Errorf("state of issue B after close = %q, want closed", got.Data.State)
	}
	if got := pm.GetIssue(gitmsg.Workspace{}, f.IssueID); got.Data.State == pm.StateClosed {
		t.Error("close acted on issue A")
	}
}

// TestResults_eachViewShowsTheLastLocation holds the load of location A and of location B of each view, gives them in each order, and finds the frame of B.
func TestResults_eachViewShowsTheLastLocation(t *testing.T) {
	fullTierOnly(t)
	f := SetupFixture(t)
	ws := gitmsg.ReadWorkspace(f.Workdir)
	issueB := pm.CreateIssue(ws, "Second issue of the result table", "", pm.CreateIssueOptions{})
	milestoneB := pm.CreateMilestone(ws, "Second milestone of the result table", "", pm.CreateMilestoneOptions{})
	sprintB := pm.CreateSprint(ws, "Second sprint of the result table", "", pm.CreateSprintOptions{State: pm.SprintStatePlanned})
	releaseB := release.CreateRelease(ws, "Second release of the result table", "", release.CreateReleaseOptions{Tag: "v5.0.0", Version: "5.0.0"})
	memoB := memo.CreateMemo(ws, "Second memo of the result table", "", memo.CreateMemoOptions{Tier: memo.TierProject})
	prB := review.CreatePR(ws, "Second pull request of the result table", "", review.CreatePROptions{Base: "main", Head: "main"})
	postB := social.CreatePost(ws, "Second post of the result table", nil)
	if !issueB.Success || !milestoneB.Success || !sprintB.Success || !releaseB.Success || !memoB.Success || !prB.Success || !postB.Success {
		t.Fatal("seed")
	}
	rows := []struct {
		name string
		a, b tuicore.Location
	}{
		{"issue", tuicore.LocPMIssueDetail(f.IssueID), tuicore.LocPMIssueDetail(issueB.Data.ID)},
		{"milestone", tuicore.LocPMMilestoneDetail(f.MilestoneID), tuicore.LocPMMilestoneDetail(milestoneB.Data.ID)},
		{"sprint", tuicore.LocPMSprintDetail(f.SprintID), tuicore.LocPMSprintDetail(sprintB.Data.ID)},
		{"release", tuicore.LocReleaseDetail(f.ReleaseID), tuicore.LocReleaseDetail(releaseB.Data.ID)},
		{"memo", tuicore.LocMemoDetail(f.MemoID), tuicore.LocMemoDetail(memoB.Data.ID)},
		{"pull request", tuicore.LocReviewPRDetail(f.PRID), tuicore.LocReviewPRDetail(prB.Data.ID)},
		{"post", tuicore.LocDetail(f.PostID), tuicore.LocDetail(postB.Data.ID)},
		{"history", tuicore.LocPMIssueHistory(f.IssueID), tuicore.LocMemoHistory(f.MemoID)},
		{"analytics", tuicore.LocAnalytics, tuicore.LocAnalyticsRepo(fixtureForkURL)},
		{"repository", tuicore.LocRepository(fixtureForkURL, ""), tuicore.LocMyRepo},
		{"branches", tuicore.LocRepoBranches(""), tuicore.LocRepoBranches(fixtureForkURL)},
		{"tags", tuicore.LocRepoTags(fixtureForkURL), tuicore.LocRepoTags("")},
		{"explore", tuicore.LocExploreRelated(fixtureForkURL), tuicore.Location{Path: "/social/explore"}},
		{"session memos", tuicore.LocMemoSessionItems(fixtureSessionID), tuicore.LocMemoSessionItems("no-such-session")},
		{"search", tuicore.LocSearchQuery("dark mode support"), tuicore.LocSearchQuery("result table second")},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fresh := New(t, f.Workdir, f.CacheDir)
			fresh.NavigateTo(row.b)
			want := frameOfTheView(fresh.Rendered())
			for _, aFirst := range []bool{true, false} {
				h := New(t, f.Workdir, f.CacheDir)
				loadA := h.hold(push(row.a))
				loadB := h.hold(push(row.b))
				if aFirst {
					h.processCmds(loadA, 0)
					h.processCmds(loadB, 0)
				} else {
					h.processCmds(loadB, 0)
					h.processCmds(loadA, 0)
				}
				if got := frameOfTheView(h.Rendered()); got != want {
					t.Errorf("A first %v: the frame differs from B first\nlines that it adds:\n%s\nlines that it drops:\n%s",
						aFirst, strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
				}
			}
		})
	}
}

// TestResults_loadOfAViewUnderAForm: the load of an issue reaches the issue view while the edit form of the issue is open.
func TestResults_loadOfAViewUnderAForm(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	load := h.hold(push(tuicore.LocPMIssueDetail(f.IssueID)))
	h.NavigateTo(tuicore.LocPMEditIssue(f.IssueID))
	h.processCmds(load, 0)
	host := h.model.Host().(*tui.Host)
	if out := stripANSI(host.ViewAt("/pm/issue").Render(host.State())); strings.Contains(out, "Loading issue") {
		t.Errorf("the issue view after its load under the form:\n%s", out)
	}
}

// TestResults_navigationOfAViewThatLeftItsLocation: a navigation that a key of a view starts is no result, so it acts after the view left its location.
func TestResults_navigationOfAViewThatLeftItsLocation(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocDetail(f.PostID))
	comment := h.hold(keyToMsg("c"))
	h.NavigateTo(tuicore.LocHelp)
	h.processCmds(comment, 0)
	if got := h.CurrentPath(); got != "/social/post-form" {
		t.Errorf("path after the late navigation of the post view = %q, want /social/post-form", got)
	}
}

// TestResults_navigationOfAResultOfAViewThatIsNotActive: a result that reaches a view under another view does not move the user, and the active view still navigates after its own result.
func TestResults_navigationOfAResultOfAViewThatIsNotActive(t *testing.T) {
	f := SetupFixture(t)
	memoB := memo.CreateMemo(gitmsg.ReadWorkspace(f.Workdir), "Second memo of the navigation test", "", memo.CreateMemoOptions{Tier: memo.TierProject})
	if !memoB.Success {
		t.Fatal("seed: memo")
	}
	t.Run("the retraction of a memo that the user left", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.NavigateTo(tuicore.LocTimeline)
		h.NavigateTo(tuicore.LocMemoDetail(f.MemoID))
		h.SendKey("X")
		retract := h.hold(keyToMsg("y"))
		h.NavigateTo(tuicore.LocHelp)
		h.processCmds(retract, 0)
		if got := h.CurrentPath(); got != "/help" {
			t.Errorf("the late retraction moved the user from /help to %s", got)
		}
	})
	t.Run("the load error of an edit form that the user left", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		load := h.hold(push(tuicore.LocPMEditIssue("https://github.com/user/repo#commit:000000000000@gitmsg/pm")))
		h.NavigateTo(tuicore.LocHelp)
		h.processCmds(load, 0)
		if got := h.CurrentPath(); got != "/help" {
			t.Errorf("the late load error moved the user from /help to %s", got)
		}
	})
	t.Run("the retraction in the active memo view", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.NavigateTo(tuicore.LocTimeline)
		h.NavigateTo(tuicore.LocMemoDetail(memoB.Data.ID))
		h.SendKeys("X", "y")
		if got := h.CurrentPath(); got != "/social/timeline" {
			t.Errorf("path after the retraction = %q, want /social/timeline", got)
		}
	})
}
