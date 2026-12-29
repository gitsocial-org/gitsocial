// fork_pr_lifecycle_test.go - The fork pull request lifecycle over two repositories
package review

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// pushBranch creates a branch with one commit, pushes it to origin and refreshes tracking refs.
func pushBranch(t *testing.T, workdir, name string) {
	t.Helper()
	if _, err := git.ExecGit(workdir, []string{"checkout", "-b", name}); err != nil {
		t.Fatalf("checkout %s: %v", name, err)
	}
	if _, err := git.CreateCommit(workdir, git.CommitOptions{Message: name + " work", AllowEmpty: true}); err != nil {
		t.Fatalf("commit on %s: %v", name, err)
	}
	if _, err := git.ExecGit(workdir, []string{"push", "origin", name}); err != nil {
		t.Fatalf("push %s: %v", name, err)
	}
	if _, err := git.ExecGit(workdir, []string{"fetch", "origin"}); err != nil {
		t.Fatalf("fetch after pushing %s: %v", name, err)
	}
}

// forkPRFixture builds an upstream clone and a fork clone, sharing history, whose `feature` branch is pushed.
func forkPRFixture(t *testing.T) (upstream, fork, upstreamURL, forkURL string) {
	t.Helper()
	upstreamOrigin := initBareOrigin(t)
	forkOrigin := t.TempDir()
	if _, err := git.ExecGit(forkOrigin, []string{"clone", "--bare", upstreamOrigin, "."}); err != nil {
		t.Fatalf("clone the fork origin: %v", err)
	}
	upstream = cloneAs(t, upstreamOrigin, "alice", "alice@test.com")
	fork = cloneAs(t, forkOrigin, "bob", "bob@test.com")
	upstreamURL = string(gitmsg.ReadWorkspace(upstream).RepoURL)
	forkURL = string(gitmsg.ReadWorkspace(fork).RepoURL)
	if upstreamURL == forkURL {
		t.Fatalf("upstream and fork must have distinct repo_urls: %q", upstreamURL)
	}
	pushBranch(t, fork, "feature")
	return upstream, fork, upstreamURL, forkURL
}

// TestForkPR_baseByAnotherSpelling lists and notifies a fork pull request whose base spells the upstream differently.
func TestForkPR_baseByAnotherSpelling(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{
		Base: upstreamURL + ".git/#branch:main",
		Head: "feature",
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}

	branch := ReviewBranch
	listed := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(upstreamURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, branch, nil, "", 0)
	if !listed.Success {
		t.Fatalf("GetPullRequestsWithForks: %s", listed.Error.Message)
	}
	if len(listed.Data) != 1 || listed.Data[0].Repository != protocol.RepoID(forkURL) {
		t.Fatalf("want 1 pull request on the fork, got %+v", listed.Data)
	}

	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	provider := &reviewNotificationProvider{}
	notifs, err := provider.GetNotifications(gitmsg.ReadWorkspace(alice), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications: %v", err)
	}
	if !hasNotifType(notifs, "fork-pr") {
		t.Errorf("fork-pr notification missing; got %v", notifTypes(notifs))
	}
}

func TestForkPRClose_adoptsAndCollapses(t *testing.T) {
	setupTestDB(t)

	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{
		Base: upstreamURL + "#branch:main",
		Head: "feature",
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if created.Data.Repository != protocol.RepoID(forkURL) {
		t.Fatalf("PR should live on the fork: got %q want %q", created.Data.Repository, forkURL)
	}

	branch := ReviewBranch

	// Before close: Alice sees one open fork PR.
	before := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(upstreamURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, branch, nil, "", 0)
	if !before.Success {
		t.Fatalf("GetPullRequestsWithForks (before): %s", before.Error.Message)
	}
	if len(before.Data) != 1 || before.Data[0].State != PRStateOpen || before.Data[0].Repository != protocol.RepoID(forkURL) {
		t.Fatalf("before close: want 1 open PR on fork, got %+v", before.Data)
	}

	// Alice closes the fork PR: it is adopted onto her own review branch.
	closed := ClosePR(gitmsg.ReadWorkspace(alice), created.Data.ID)
	if !closed.Success {
		t.Fatalf("ClosePR: %s", closed.Error.Message)
	}
	if closed.Data.State != PRStateClosed {
		t.Errorf("closed PR state = %q, want closed", closed.Data.State)
	}
	if closed.Data.Repository != protocol.RepoID(upstreamURL) {
		t.Errorf("closed record should be adopted onto upstream: got %q want %q", closed.Data.Repository, upstreamURL)
	}

	// After close there is still one pull request: the adopted copy, with the original collapsed in.
	after := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(upstreamURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, branch, nil, "", 0)
	if !after.Success {
		t.Fatalf("GetPullRequestsWithForks (after): %s", after.Error.Message)
	}
	if len(after.Data) != 1 {
		t.Fatalf("after close: want 1 PR (original collapsed into adopted copy), got %d: %+v", len(after.Data), after.Data)
	}
	if after.Data[0].State != PRStateClosed || after.Data[0].Repository != protocol.RepoID(upstreamURL) {
		t.Errorf("after close: want closed PR on upstream, got state=%q repo=%q", after.Data[0].State, after.Data[0].Repository)
	}

	// The adopted copy links back to the fork original (author identity preserved).
	item, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(upstreamURL)}, after.Data[0].ID)
	if err != nil {
		t.Fatalf("GetReviewItemByRef adopted copy: %v", err)
	}
	linked := false
	for _, ref := range item.References {
		if protocol.ParseRef(ref.Ref).Repository == protocol.RepoID(forkURL) {
			linked = true
		}
	}
	if !linked {
		t.Error("adopted copy should carry a GitMsg-Ref back to the fork original")
	}

	// Reciprocal: the fork's own canonical is untouched (still open). Gating keeps
	// Alice's close self-contained; the fork reconciles via role/acceptance.
	forkCanonical := GetPR(gitmsg.Workspace{}, created.Data.ID)
	if !forkCanonical.Success {
		t.Fatalf("GetPR fork canonical: %s", forkCanonical.Error.Message)
	}
	if forkCanonical.Data.State != PRStateOpen {
		t.Errorf("fork canonical state = %q, want still open", forkCanonical.Data.State)
	}
}

// TestForkPRReadiness_authorOnly refuses a base owner draft, ready or retract on a fork pull request.
func TestForkPRReadiness_authorOnly(t *testing.T) {
	setupTestDB(t)

	alice, bob, upstreamURL, _ := forkPRFixture(t)

	created := CreatePR(gitmsg.ReadWorkspace(bob), "WIP fix", "", CreatePROptions{
		Base:  upstreamURL + "#branch:main",
		Head:  "feature",
		Draft: true,
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}

	if res := MarkReady(gitmsg.ReadWorkspace(alice), created.Data.ID); res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot mark a pull request owned by another repository as ready" {
		t.Errorf("MarkReady on fork PR: want INVALID_TARGET, got success=%v error=%+v", res.Success, res.Error)
	}
	if res := ConvertToDraft(gitmsg.ReadWorkspace(alice), created.Data.ID); res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot convert a pull request owned by another repository to a draft" {
		t.Errorf("ConvertToDraft on fork PR: want INVALID_TARGET, got success=%v error=%+v", res.Success, res.Error)
	}
	if res := RetractPR(gitmsg.ReadWorkspace(alice), created.Data.ID); res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot retract a pull request owned by another repository" {
		t.Errorf("RetractPR on fork PR: want INVALID_TARGET, got success=%v error=%+v", res.Success, res.Error)
	}
}

// TestRetractFeedback_authorOnly refuses a retraction of a feedback of a registered fork with INVALID_TARGET and no commit, and retracts the own feedback.
func TestRetractFeedback_authorOnly(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	bobs := CreateFeedback(gitmsg.ReadWorkspace(bob), "Looks right", CreateFeedbackOptions{PullRequest: created.Data.ID, ReviewState: ReviewStateApproved})
	own := CreateFeedback(gitmsg.ReadWorkspace(alice), "Needs a test", CreateFeedbackOptions{PullRequest: created.Data.ID, ReviewState: ReviewStateChangesRequested})
	if !bobs.Success || !own.Success {
		t.Fatalf("CreateFeedback: %+v %+v", bobs.Error, own.Error)
	}
	tip, _ := git.ReadRef(alice, ReviewBranch)
	if res := RetractFeedback(gitmsg.ReadWorkspace(alice), bobs.Data.ID); res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot retract a feedback owned by another repository" {
		t.Errorf("RetractFeedback of a fork feedback = success %v, error %+v, want INVALID_TARGET", res.Success, res.Error)
	}
	if now, _ := git.ReadRef(alice, ReviewBranch); now != tip {
		t.Errorf("a refused retraction wrote a commit on %s", ReviewBranch)
	}
	if res := RetractFeedback(gitmsg.ReadWorkspace(alice), own.Data.ID); !res.Success {
		t.Fatalf("RetractFeedback of the own feedback: %+v", res.Error)
	}
	listed := GetFeedbackForPR(gitmsg.ReadWorkspace(alice), protocol.CommitKey{RepoURL: protocol.RepoID(forkURL), Hash: protocol.RefHash(created.Data.ID)})
	if !listed.Success || len(listed.Data) != 1 || strings.TrimSpace(listed.Data[0].Content) != "Looks right" {
		t.Errorf("feedback after the retraction = %+v, want only the feedback of the fork", listed.Data)
	}
}

// TestUpdateFeedback_authorOnly checks that UpdateFeedback refuses a feedback of a registered fork with INVALID_TARGET and writes no commit, and edits the own feedback.
func TestUpdateFeedback_authorOnly(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	bobs := CreateFeedback(gitmsg.ReadWorkspace(bob), "Looks right", CreateFeedbackOptions{PullRequest: created.Data.ID, ReviewState: ReviewStateApproved})
	own := CreateFeedback(gitmsg.ReadWorkspace(alice), "Needs a test", CreateFeedbackOptions{PullRequest: created.Data.ID, ReviewState: ReviewStateChangesRequested})
	if !bobs.Success || !own.Success {
		t.Fatalf("CreateFeedback: %+v %+v", bobs.Error, own.Error)
	}
	text := "New text"
	tip, _ := git.ReadRef(alice, ReviewBranch)
	res := UpdateFeedback(gitmsg.ReadWorkspace(alice), bobs.Data.ID, UpdateFeedbackOptions{Content: &text})
	if res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot edit a feedback owned by another repository" {
		t.Errorf("UpdateFeedback of a fork feedback = success %v, error %+v, want INVALID_TARGET", res.Success, res.Error)
	}
	if now, _ := git.ReadRef(alice, ReviewBranch); now != tip {
		t.Errorf("a refused edit wrote a commit on %s", ReviewBranch)
	}
	if res := UpdateFeedback(gitmsg.ReadWorkspace(alice), own.Data.ID, UpdateFeedbackOptions{Content: &text}); !res.Success || strings.TrimSpace(res.Data.Content) != text {
		t.Errorf("UpdateFeedback of the own feedback = %+v, want the new text", res)
	}
}

// TestForkPRMerge_relativeHead merges a fork PR written in the relative form of the fork-discovery flow, its head naming the fork.
func TestForkPRMerge_relativeHead(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}

	// The upstream has a branch of the same name, which must not be merged.
	pushBranch(t, alice, "feature")
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	decoyTip, err := git.ReadRef(alice, "feature")
	if err != nil {
		t.Fatalf("read the upstream feature tip: %v", err)
	}
	forkTip, err := git.ReadRef(bob, "feature")
	if err != nil {
		t.Fatalf("read the fork feature tip: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{
		Base: upstreamURL + "#branch:main",
		Head: "feature",
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if created.Data.Head != "#branch:feature" {
		t.Fatalf("the fork PR should keep a relative head, got %q", created.Data.Head)
	}

	merged := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyFF)
	if !merged.Success {
		t.Fatalf("MergePR: %s", merged.Error.Message)
	}
	if merged.Data.Repository != protocol.RepoID(upstreamURL) {
		t.Errorf("merge record repository = %q, want %q", merged.Data.Repository, upstreamURL)
	}
	if got := protocol.ParseRef(merged.Data.Head).Repository; got != protocol.RepoID(forkURL) {
		t.Errorf("homed copy head = %q, want a head naming %s", merged.Data.Head, forkURL)
	}
	mainTip, err := git.ReadRef(alice, "main")
	if err != nil {
		t.Fatalf("read the upstream main tip: %v", err)
	}
	if mainTip != forkTip {
		t.Errorf("upstream main = %s, want the fork's feature tip %s", mainTip, forkTip)
	}
	if mainTip == decoyTip {
		t.Error("upstream main took the upstream's own feature branch")
	}
}

// TestForkPRClose_relativeHead closes a fork PR whose head is relative.
func TestForkPRClose_relativeHead(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	closed := ClosePR(gitmsg.ReadWorkspace(alice), created.Data.ID)
	if !closed.Success {
		t.Fatalf("ClosePR: %s", closed.Error.Message)
	}
	if closed.Data.State != PRStateClosed || closed.Data.Repository != protocol.RepoID(upstreamURL) {
		t.Errorf("closed record = state %q repo %q, want closed on %s", closed.Data.State, closed.Data.Repository, upstreamURL)
	}
	if got := protocol.ParseRef(closed.Data.Head).Repository; got != protocol.RepoID(forkURL) {
		t.Errorf("homed copy head = %q, want a head naming %s", closed.Data.Head, forkURL)
	}
}

// TestCountPullRequests_matchesList counts only the repository the list shows.
func TestCountPullRequests_matchesList(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, _ := forkPRFixture(t)

	pushBranch(t, alice, "feature")
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	if res := CreatePR(gitmsg.ReadWorkspace(alice), "Upstream work", "", CreatePROptions{Base: "#branch:main", Head: "feature"}); !res.Success {
		t.Fatalf("CreatePR upstream: %s", res.Error.Message)
	}
	for _, subject := range []string{"Fork one", "Fork two"} {
		if res := CreatePR(gitmsg.ReadWorkspace(bob), subject, "", CreatePROptions{Base: "#branch:main", Head: "feature"}); !res.Success {
			t.Fatalf("CreatePR %s: %s", subject, res.Error.Message)
		}
	}

	branch := ReviewBranch
	listed := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(upstreamURL), branch, []string{"open"}, "", 0)
	if !listed.Success {
		t.Fatalf("GetPullRequests: %s", listed.Error.Message)
	}
	count, err := CountPullRequests(protocol.RepoID(upstreamURL), []string{"open"})
	if err != nil {
		t.Fatalf("CountPullRequests: %v", err)
	}
	if count != len(listed.Data) {
		t.Errorf("count = %d, want %d, the length of the list it totals", count, len(listed.Data))
	}
	if count != 1 {
		t.Errorf("count = %d, want 1, the workspace's own pull request", count)
	}
}

// TestSyncPRBranch_forkHeadRefused keeps `pr sync` off a branch the workspace does not own.
func TestSyncPRBranch_forkHeadRefused(t *testing.T) {
	setupTestDB(t)
	alice, bob, _, _ := forkPRFixture(t)

	pushBranch(t, alice, "feature")
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	before, err := git.ReadRef(alice, "feature")
	if err != nil {
		t.Fatalf("read the upstream feature tip: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}

	res := SyncPRBranch(gitmsg.ReadWorkspace(alice), created.Data.ID, "rebase")
	if res.Success || res.Error.Code != "INVALID_TARGET" {
		t.Fatalf("SyncPRBranch on a fork head: want INVALID_TARGET, got success=%v error=%+v", res.Success, res.Error)
	}
	after, err := git.ReadRef(alice, "feature")
	if err != nil {
		t.Fatalf("read the upstream feature tip after sync: %v", err)
	}
	if after != before {
		t.Errorf("the upstream feature branch moved: %s to %s", before, after)
	}
}

// TestRebaseStack_forkDependentRefused reports the dependent a refused sync names.
func TestRebaseStack_forkDependentRefused(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, _ := forkPRFixture(t)

	pushBranch(t, alice, "middleware")
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	root := CreatePR(gitmsg.ReadWorkspace(alice), "Add middleware", "", CreatePROptions{Base: "#branch:main", Head: "middleware"})
	if !root.Success {
		t.Fatalf("CreatePR root: %s", root.Error.Message)
	}
	dependent := CreatePR(gitmsg.ReadWorkspace(bob), "Add routes", "", CreatePROptions{
		Base:      upstreamURL + "#branch:middleware",
		Head:      "feature",
		DependsOn: []string{root.Data.ID},
	})
	if !dependent.Success {
		t.Fatalf("CreatePR dependent: %s", dependent.Error.Message)
	}

	res := RebaseStack(gitmsg.ReadWorkspace(alice), root.Data.ID)
	if res.Success || res.Error.Code != "REBASE_FAILED" {
		t.Fatalf("RebaseStack over a fork dependent: want REBASE_FAILED, got success=%v error=%+v", res.Success, res.Error)
	}
	if !strings.Contains(res.Error.Message, "Add routes") {
		t.Errorf("the error should name the dependent, got %q", res.Error.Message)
	}
}

// TestMergePR_mergedHeadRef_forkPR keys the merged ref by the adopted copy and points it at the fork's head tip.
func TestMergePR_mergedHeadRef_forkPR(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	forkTip := fullRef(t, bob, "refs/heads/feature")

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	merged := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategySquash)
	if !merged.Success {
		t.Fatalf("MergePR: %s", merged.Error.Message)
	}
	if merged.Data.Repository != protocol.RepoID(upstreamURL) {
		t.Fatalf("merge record repository = %q, want the adopted copy on %s", merged.Data.Repository, upstreamURL)
	}
	copyHash := protocol.RefHash(merged.Data.ID)
	if copyHash == protocol.RefHash(created.Data.ID) {
		t.Error("the merged ref is keyed by the fork's hash, want the adopted copy")
	}
	if got := fullRef(t, alice, MergedHeadRefPrefix+copyHash); got != forkTip {
		t.Errorf("merged ref = %s, want the fork's head tip %s", got, forkTip)
	}
	if _, err := git.ExecGit(bob, []string{"rev-parse", "--verify", "--quiet", MergedHeadRefPrefix + copyHash}); err == nil {
		t.Error("the fork got a merged ref; only the merging repository writes one")
	}
}

// TestForkPRClose_openFilterCollapsesAdopted keeps a fork original out of the open list after its adopted copy closed.
func TestForkPRClose_openFilterCollapsesAdopted(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if res := ClosePR(gitmsg.ReadWorkspace(alice), created.Data.ID); !res.Success {
		t.Fatalf("ClosePR: %s", res.Error.Message)
	}
	branch := ReviewBranch
	open := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(upstreamURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, branch, []string{"open"}, "", 0)
	if !open.Success {
		t.Fatalf("GetPullRequestsWithForks: %s", open.Error.Message)
	}
	if len(open.Data) != 0 {
		t.Errorf("open list = %+v, want none: the adopted copy is closed and the original collapses into it", open.Data)
	}
}
