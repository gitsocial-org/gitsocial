// branch_owner_test.go - A relative base or head names the repository of the message, and a pull request is for the repository of its base
package review

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// workspaceList returns the hashes of the pull requests that the workspace lists with its registered forks.
func workspaceList(t *testing.T, workdir string) []string {
	t.Helper()
	res := GetPullRequestsWithForks(gitmsg.ReadWorkspace(workdir), ReviewBranch, nil, "", 0)
	if !res.Success {
		t.Fatalf("GetPullRequestsWithForks: %s", res.Error.Message)
	}
	hashes := make([]string, len(res.Data))
	for i, pr := range res.Data {
		hashes[i] = protocol.RefHash(pr.ID)
	}
	return hashes
}

// reviewTip returns the message of the tip of the review branch of a clone.
func reviewTip(t *testing.T, workdir string) string {
	t.Helper()
	tip, err := git.ReadRef(workdir, ReviewBranch)
	if err != nil {
		t.Fatalf("read the review branch: %v", err)
	}
	return headerOf(t, workdir, "#commit:"+tip)
}

// TestForkPR_relativeBaseIsForTheFork keeps a pull request of a registered fork with a relative base out of the list, the notifications, the adoption and the fork area of the workspace.
func TestForkPR_relativeBaseIsForTheFork(t *testing.T) {
	setupTestDB(t)
	alice, bob, _, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Own work", "", CreatePROptions{Base: "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if got := workspaceList(t, alice); len(got) != 0 {
		t.Errorf("the workspace lists %v, want none: the pull request is for the fork", got)
	}
	if got := workspaceList(t, bob); len(got) != 1 {
		t.Errorf("the fork lists %v, want its own pull request", got)
	}
	notifs, err := (&reviewNotificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(alice), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications: %v", err)
	}
	if hasNotifType(notifs, "fork-pr") {
		t.Errorf("notifications %v, want no fork-pr", notifTypes(notifs))
	}
	if res := AdoptPR(gitmsg.ReadWorkspace(alice), created.Data.ID); res.Success || res.Error.Code != "NOT_A_FORK" {
		t.Errorf("AdoptPR: want NOT_A_FORK, got success=%v %+v", res.Success, res.Error)
	}
	pulls, err := openForkPulls(gitmsg.ReadWorkspace(alice))
	if err != nil {
		t.Fatalf("openForkPulls: %v", err)
	}
	if len(pulls) != 0 {
		t.Errorf("the fork area has %d pull requests, want none", len(pulls))
	}
}

// TestForkPR_urlBaseFullFlow creates in the fork with the URL of the workspace in base, lists, adopts and merges in the workspace, with the diff against the branch of the workspace.
func TestForkPR_urlBaseFullFlow(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	commitFile(t, alice, "upstream.txt", "upstream\n", "upstream only")
	if _, err := git.ExecGit(alice, []string{"push", "origin", "main"}); err != nil {
		t.Fatalf("push the upstream main: %v", err)
	}
	upstreamMain := fullRef(t, alice, "refs/heads/main")
	forkTip := forkMainDiffers(t, bob)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if created.Data.BaseTip != upstreamMain[:12] {
		t.Errorf("base-tip = %s, want the upstream main %s", created.Data.BaseTip, upstreamMain[:12])
	}
	if got := workspaceList(t, alice); len(got) != 1 || got[0] != protocol.RefHash(created.Data.ID) {
		t.Fatalf("the workspace lists %v, want the fork pull request", got)
	}
	adopted := AdoptPR(gitmsg.ReadWorkspace(alice), created.Data.ID)
	if !adopted.Success {
		t.Fatalf("AdoptPR: %s", adopted.Error.Message)
	}
	if got, want := protocol.ParseRef(adopted.Data.Head).Repository, forkURL; got != protocol.RepoID(want) {
		t.Errorf("the head of the copy names %q, want %q", got, want)
	}
	copied := adopted.Data
	ctx := ResolvePRDiff(gitmsg.ReadWorkspace(alice), t.TempDir(), &copied, "")
	if ctx.Error != "" || ctx.Head != forkTip[:12] {
		t.Fatalf("diff = %+v, want the head tip %s", ctx, forkTip[:12])
	}
	files, err := git.ExecGit(ctx.DiffDir, []string{"diff", "--name-only", ctx.Base, ctx.Head})
	if err != nil {
		t.Fatalf("diff the range: %v", err)
	}
	if strings.Contains(files.Stdout, "upstream.txt") || !strings.Contains(files.Stdout, "fork-main.txt") {
		t.Errorf("the diff has %q, want the change of the fork main and not the upstream change: the base is the upstream main", files.Stdout)
	}
	merged := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyMerge)
	if !merged.Success {
		t.Fatalf("MergePR: %s", merged.Error.Message)
	}
	out, err := git.ExecGit(alice, []string{"merge-base", "--is-ancestor", forkTip, "refs/heads/main"})
	if err != nil {
		t.Errorf("the upstream main does not hold the fork head: %v %s", err, out.Stderr)
	}
}

// forkMainDiffers adds a commit to the main of a fork that its upstream does not have, rebuilds feature on it, pushes both and returns the tip of feature.
func forkMainDiffers(t *testing.T, fork string) string {
	t.Helper()
	if _, err := git.ExecGit(fork, []string{"checkout", "main"}); err != nil {
		t.Fatalf("fork checkout main: %v", err)
	}
	commitFile(t, fork, "fork-main.txt", "fork\n", "fork main only")
	if _, err := git.ExecGit(fork, []string{"checkout", "-B", "feature", "main"}); err != nil {
		t.Fatalf("fork feature on main: %v", err)
	}
	tip := commitFile(t, fork, "feature.txt", "feature\n", "feature work")
	if _, err := git.ExecGit(fork, []string{"push", "-f", "origin", "main", "feature"}); err != nil {
		t.Fatalf("push the fork: %v", err)
	}
	if _, err := git.ExecGit(fork, []string{"fetch", "origin"}); err != nil {
		t.Fatalf("fetch the fork: %v", err)
	}
	return tip
}

// TestForkPR_diffOfAPullRequestThatIsNotAdopted diffs a fork pull request with the URL of the workspace in base against the branch of the workspace, not the main of the fork.
func TestForkPR_diffOfAPullRequestThatIsNotAdopted(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	commitFile(t, alice, "upstream.txt", "upstream\n", "upstream only")
	if _, err := git.ExecGit(alice, []string{"push", "origin", "main"}); err != nil {
		t.Fatalf("push the upstream main: %v", err)
	}
	forkTip := forkMainDiffers(t, bob)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	pr := GetPR(gitmsg.Workspace{}, created.Data.ID).Data
	ctx := ResolvePRDiff(gitmsg.ReadWorkspace(alice), t.TempDir(), &pr, "")
	if ctx.Error != "" || ctx.Head != forkTip[:12] {
		t.Fatalf("diff = %+v, want the head tip %s", ctx, forkTip[:12])
	}
	files, err := git.ExecGit(ctx.DiffDir, []string{"diff", "--name-only", ctx.Base, ctx.Head})
	if err != nil {
		t.Fatalf("diff the range: %v", err)
	}
	if got := strings.Fields(files.Stdout); strings.Join(got, ",") != "feature.txt,fork-main.txt" {
		t.Errorf("the diff has %v, want feature.txt and fork-main.txt: the base is the upstream main", got)
	}
}

// TestUpdatePRTips_headOfAForkRow reads the relative head of a fork pull request in the fork, not the branch of the same name in the workspace.
func TestUpdatePRTips_headOfAForkRow(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	pushBranch(t, alice, "feature")
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	forkTip := commitFile(t, bob, "more.txt", "more\n", "more work")
	if _, err := git.ExecGit(bob, []string{"push", "origin", "feature"}); err != nil {
		t.Fatalf("push the fork feature: %v", err)
	}
	res := UpdatePRTips(gitmsg.ReadWorkspace(alice), created.Data.ID)
	if !res.Success || res.Data.HeadTip != forkTip[:12] {
		t.Errorf("UpdatePRTips = %+v, want the head tip of the fork %s, not %s of the workspace", res, forkTip[:12], fullRef(t, alice, "refs/heads/feature")[:12])
	}
}

// TestForkPR_repairEditKeepsItem brings an old-form pull request into the list of the workspace with one edit of its base, and keeps the item.
func TestForkPR_repairEditKeepsItem(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Old form", "", CreatePROptions{Base: "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if got := workspaceList(t, alice); len(got) != 0 {
		t.Fatalf("before the repair the workspace lists %v, want none", got)
	}
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	upstreamMain := commitFile(t, alice, "upstream.txt", "upstream\n", "upstream only")
	if _, err := git.ExecGit(alice, []string{"push", "origin", "main"}); err != nil {
		t.Fatalf("push the upstream main: %v", err)
	}
	base := upstreamURL + "#branch:main"
	edited := UpdatePR(gitmsg.ReadWorkspace(bob), created.Data.ID, UpdatePROptions{Base: &base})
	if !edited.Success {
		t.Fatalf("UpdatePR: %s", edited.Error.Message)
	}
	if edited.Data.ID != created.Data.ID {
		t.Errorf("the edit gives %s, want the item %s", edited.Data.ID, created.Data.ID)
	}
	if edited.Data.BaseTip != upstreamMain[:12] {
		t.Errorf("base-tip = %s, want the tip of the new base %s", edited.Data.BaseTip, upstreamMain[:12])
	}
	if got := workspaceList(t, alice); len(got) != 1 || got[0] != protocol.RefHash(created.Data.ID) {
		t.Errorf("after the repair the workspace lists %v, want %s", got, protocol.RefHash(created.Data.ID))
	}
	pushBranch(t, bob, "second")
	head := "second"
	edited = UpdatePR(gitmsg.ReadWorkspace(bob), created.Data.ID, UpdatePROptions{Head: &head})
	if want := fullRef(t, bob, "refs/heads/second")[:12]; !edited.Success || edited.Data.HeadTip != want || edited.Data.BaseTip != upstreamMain[:12] {
		t.Errorf("after the head edit: %+v, want head-tip %s and the base-tip kept", edited, want)
	}
}

// TestMergePR_refusesOtherTarget refuses the merge of a pull request whose base is not of the workspace, and writes nothing.
func TestMergePR_refusesOtherTarget(t *testing.T) {
	setupTestDB(t)
	alice, bob, _, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Own work", "", CreatePROptions{Base: "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	own := CreatePR(gitmsg.ReadWorkspace(alice), "For the fork", "", CreatePROptions{Base: forkURL + "#branch:main", Head: "main"})
	if !own.Success {
		t.Fatalf("CreatePR in the workspace: %s", own.Error.Message)
	}
	mainBefore := fullRef(t, alice, "refs/heads/main")
	reviewBefore := fullRef(t, alice, "refs/heads/"+ReviewBranch)
	for _, id := range []string{created.Data.ID, own.Data.ID} {
		if res := MergePR(gitmsg.ReadWorkspace(alice), id, MergeStrategyMerge); res.Success || res.Error.Code != "INVALID_TARGET" {
			t.Errorf("MergePR %s: want INVALID_TARGET, got success=%v %+v", id, res.Success, res.Error)
		}
	}
	if got := fullRef(t, alice, "refs/heads/main"); got != mainBefore {
		t.Errorf("the upstream main moved to %s", got)
	}
	if got := fullRef(t, alice, "refs/heads/"+ReviewBranch); got != reviewBefore {
		t.Errorf("the review branch moved to %s", got)
	}
}

// TestMergePR_refusesUnregisteredRepository refuses the merge of a pull request for the workspace from a repository that is not a registered fork, and writes nothing.
func TestMergePR_refusesUnregisteredRepository(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, _ := forkPRFixture(t)
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	mainBefore := fullRef(t, alice, "refs/heads/main")
	if res := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyMerge); res.Success || res.Error.Code != "NOT_A_FORK" {
		t.Errorf("MergePR: want NOT_A_FORK, got success=%v %+v", res.Success, res.Error)
	}
	if got := fullRef(t, alice, "refs/heads/main"); got != mainBefore {
		t.Errorf("the upstream main moved to %s", got)
	}
	if _, err := git.ReadRef(alice, "refs/heads/"+ReviewBranch); err == nil {
		t.Error("the refused merge wrote a commit on the review branch of the upstream")
	}
}

// TestClosePR_authorAndTarget lets the author close the own pull request for an upstream, and refuses the close of a fork pull request that is not for the workspace.
func TestClosePR_authorAndTarget(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	forUpstream := CreatePR(gitmsg.ReadWorkspace(bob), "For the upstream", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !forUpstream.Success {
		t.Fatalf("CreatePR: %s", forUpstream.Error.Message)
	}
	unregistered := cloneAs(t, initBareOrigin(t), "carol", "carol@test.com")
	pushBranch(t, unregistered, "feature")
	fromCarol := CreatePR(gitmsg.ReadWorkspace(unregistered), "From a repository that is not registered", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !fromCarol.Success {
		t.Fatalf("CreatePR: %s", fromCarol.Error.Message)
	}
	if res := ClosePR(gitmsg.ReadWorkspace(alice), fromCarol.Data.ID); res.Success || res.Error.Code != "NOT_A_FORK" {
		t.Errorf("ClosePR of a repository that is not registered: want NOT_A_FORK, got success=%v %+v", res.Success, res.Error)
	}
	closed := ClosePR(gitmsg.ReadWorkspace(bob), forUpstream.Data.ID)
	if !closed.Success {
		t.Fatalf("ClosePR by the author: %s", closed.Error.Message)
	}
	if closed.Data.State != PRStateClosed || closed.Data.Repository != protocol.RepoID(forkURL) {
		t.Errorf("closed = state %q in %q, want closed in the fork %q", closed.Data.State, closed.Data.Repository, forkURL)
	}
	forFork := CreatePR(gitmsg.ReadWorkspace(bob), "For the fork", "", CreatePROptions{Base: "#branch:main", Head: "feature"})
	if !forFork.Success {
		t.Fatalf("CreatePR: %s", forFork.Error.Message)
	}
	if res := ClosePR(gitmsg.ReadWorkspace(alice), forFork.Data.ID); res.Success || res.Error.Code != "INVALID_TARGET" {
		t.Errorf("ClosePR in the upstream: want INVALID_TARGET, got success=%v %+v", res.Success, res.Error)
	}
	if _, err := git.ReadRef(alice, "refs/heads/"+ReviewBranch); err == nil {
		t.Error("the refused close wrote a commit on the review branch of the upstream")
	}
}

// TestForkPR_relativeHeadIsInTheFork reads a relative head of a fork pull request in the fork: the tips, the observations and the branch notifications.
func TestForkPR_relativeHeadIsInTheFork(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	forkTip := fullRef(t, bob, "refs/heads/feature")
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", Reviewers: []string{"alice@test.com"}})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	pr := GetPR(gitmsg.Workspace{}, created.Data.ID).Data
	if pr.Head != "#branch:feature" {
		t.Errorf("head = %q, want the text of the message", pr.Head)
	}
	obs := ObserveLivePR(gitmsg.ReadWorkspace(alice), pr)
	if obs == nil || !obs.HeadExists || obs.HeadTip != forkTip[:12] {
		t.Errorf("ObserveLivePR = %+v, want the head of the fork %s", obs, forkTip[:12])
	}
	if err := refreshOpenPRBranches(gitmsg.ReadWorkspace(alice)); err != nil {
		t.Fatalf("refreshOpenPRBranches: %v", err)
	}
	if cached := PRObservationFromCache(pr); cached == nil || !cached.HeadExists || cached.HeadTip != forkTip[:12] {
		t.Errorf("PRObservationFromCache = %+v, want the head of the fork %s", cached, forkTip[:12])
	}
	notifs, err := (&reviewNotificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(alice), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications: %v", err)
	}
	if hasNotifType(notifs, "head-deleted") {
		t.Errorf("notifications %v, want no head-deleted", notifTypes(notifs))
	}
	if !hasNotifType(notifs, "fork-pr") {
		t.Errorf("notifications %v, want fork-pr", notifTypes(notifs))
	}
	if got := LocalKnownBranches(protocol.RepoID(forkURL)); len(got) != 1 || got[0] != "feature" {
		t.Errorf("LocalKnownBranches(fork) = %v, want [feature]", got)
	}
	if IsHeadUnpushed(gitmsg.ReadWorkspace(alice), pr) {
		t.Error("IsHeadUnpushed is true for a head that is on the fork")
	}
}

// TestUpdatePR_proposalQualifiesBranches writes the inherited base and head of a proposal with the URL of the repository of the item.
func TestUpdatePR_proposalQualifiesBranches(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	cases := []struct{ name, base, wantBase string }{
		{"old form", "#branch:main", forkURL + "#branch:main"},
		{"for the upstream", upstreamURL + "#branch:main", "#branch:main"},
	}
	for _, c := range cases {
		created := CreatePR(gitmsg.ReadWorkspace(bob), c.name, "", CreatePROptions{Base: c.base, Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR %s: %s", c.name, created.Error.Message)
		}
		subject := c.name + ", proposed"
		if res := UpdatePR(gitmsg.ReadWorkspace(alice), created.Data.ID, UpdatePROptions{Subject: &subject}); !res.Success {
			t.Fatalf("UpdatePR %s: %s", c.name, res.Error.Message)
		}
		msg := protocol.ParseMessage(reviewTip(t, alice))
		if msg == nil {
			t.Fatalf("%s: the proposal has no header", c.name)
		}
		if got := msg.Header.Fields["base"]; got != c.wantBase {
			t.Errorf("%s: base = %q, want %q", c.name, got, c.wantBase)
		}
		if got, want := msg.Header.Fields["head"], forkURL+"#branch:feature"; got != want {
			t.Errorf("%s: head = %q, want %q", c.name, got, want)
		}
	}
}

// TestUpdatePR_proposalQualifiesReferences writes the inherited depends-on and closes of a proposal with the URL of the repository of the item.
func TestUpdatePR_proposalQualifiesReferences(t *testing.T) {
	setupTestDB(t)
	alice, bob, _, forkURL := forkPRFixture(t)
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Bug", "", pm.CreateIssueOptions{})
	other := CreatePR(gitmsg.ReadWorkspace(bob), "Other", "", CreatePROptions{Base: "main", Head: "other", AllowUnpublishedHead: true})
	if !issue.Success || !other.Success {
		t.Fatalf("create: %+v %+v", issue.Error, other.Error)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix", "", CreatePROptions{Base: "main", Head: "feature", Closes: []string{issue.Data.ID}, DependsOn: []string{other.Data.ID}})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	subject := "Fix, proposed"
	if res := UpdatePR(gitmsg.ReadWorkspace(alice), created.Data.ID, UpdatePROptions{Subject: &subject}); !res.Success {
		t.Fatalf("UpdatePR: %s", res.Error.Message)
	}
	msg := protocol.ParseMessage(reviewTip(t, alice))
	if msg == nil {
		t.Fatal("the proposal has no header")
	}
	want := map[string]string{
		"closes":     forkURL + "#commit:" + protocol.RefHash(issue.Data.ID) + "@gitmsg/pm",
		"depends-on": forkURL + "#commit:" + protocol.RefHash(other.Data.ID) + "@gitmsg/review",
	}
	for field, value := range want {
		if got := msg.Header.Fields[field]; got != value {
			t.Errorf("%s = %q, want %q", field, got, value)
		}
	}
}

// TestAdoptPR_copyQualifiesReferences writes the depends-on and closes of a copy of a fork pull request with the URL of the fork, as a proposal edit does, and the merge closes the issue of the fork.
func TestAdoptPR_copyQualifiesReferences(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Bug", "", pm.CreateIssueOptions{})
	other := CreatePR(gitmsg.ReadWorkspace(bob), "Other", "", CreatePROptions{Base: "main", Head: "other", AllowUnpublishedHead: true})
	if !issue.Success || !other.Success {
		t.Fatalf("create: %+v %+v", issue.Error, other.Error)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", Closes: []string{issue.Data.ID}, DependsOn: []string{other.Data.ID}})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if res := AdoptPR(gitmsg.ReadWorkspace(alice), created.Data.ID); !res.Success {
		t.Fatalf("AdoptPR: %s", res.Error.Message)
	}
	msg := protocol.ParseMessage(reviewTip(t, alice))
	if msg == nil {
		t.Fatal("the copy has no header")
	}
	want := map[string]string{
		"closes":     forkURL + "#commit:" + protocol.RefHash(issue.Data.ID) + "@gitmsg/pm",
		"depends-on": forkURL + "#commit:" + protocol.RefHash(other.Data.ID) + "@gitmsg/review",
	}
	for field, value := range want {
		if got := msg.Header.Fields[field]; got != value {
			t.Errorf("%s = %q, want %q", field, got, value)
		}
	}
}

// TestMergePR_closesTheIssueOfTheFork closes, at the merge of a fork pull request, the issue of the fork that its relative closes names, through a copy of that issue.
func TestMergePR_closesTheIssueOfTheFork(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Bug", "", pm.CreateIssueOptions{})
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", Closes: []string{issue.Data.ID}})
	if !issue.Success || !created.Success {
		t.Fatalf("create: %+v %+v", issue.Error, created.Error)
	}
	if res := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyMerge); !res.Success {
		t.Fatalf("MergePR: %s", res.Error.Message)
	}
	list := pm.GetIssues(gitmsg.Workspace{}, gitmsg.ReadWorkspace(alice).RepoURL, pm.PMBranch, nil, "", 10)
	if !list.Success || len(list.Data) != 1 || list.Data[0].Subject != "Bug" || list.Data[0].State != pm.StateClosed {
		t.Errorf("issues of the workspace after the merge = %+v, want the closed copy of the issue of the fork", list.Data)
	}
}

// insertPRRow caches one open pull request of repoURL with this base and the head feature, n seconds after a fixed time.
func insertPRRow(t *testing.T, repoURL, hash, base string, n int) {
	t.Helper()
	when := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second)
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, AuthorName: "Test User",
		AuthorEmail: "test@test.com", Message: "pull request " + hash, Timestamp: when}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: base, Head: "#branch:feature"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
}

// TestFindPRByHead_repositoryOfTheWorkspace matches a head only in the repository of the workspace, not a fork pull request with the same relative head.
func TestFindPRByHead_repositoryOfTheWorkspace(t *testing.T) {
	setupTestDB(t)
	const ws, fork = "https://forge.example/team/app", "https://forge.example/fork/app"
	insertPRRow(t, fork, "f00000000000", ws+"#branch:main", 0)
	if got := FindPRByHead(gitmsg.Workspace{}, ws, "#branch:feature"); len(got) != 0 {
		t.Errorf("FindPRByHead = %+v, want none: the head is a branch of the fork", got)
	}
	insertPRRow(t, ws, "a00000000000", "#branch:main", 1)
	if got := FindPRByHead(gitmsg.Workspace{}, ws, "#branch:feature"); len(got) != 1 || protocol.RefHash(got[0].ID) != "a00000000000" {
		t.Errorf("FindPRByHead = %+v, want the pull request of the workspace", got)
	}
}

// TestSyncPRBranch_baseInAnotherRepository rebases on the tracking ref of the remote of base, and refuses with no such remote.
func TestSyncPRBranch_baseInAnotherRepository(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, _ := forkPRFixture(t)
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	upstreamTip := commitFile(t, alice, "upstream.txt", "upstream\n", "upstream only")
	if _, err := git.ExecGit(alice, []string{"push", "origin", "main"}); err != nil {
		t.Fatalf("push the upstream main: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	before := fullRef(t, bob, "refs/heads/feature")
	if res := SyncPRBranch(gitmsg.ReadWorkspace(bob), created.Data.ID, "rebase"); res.Success || res.Error.Code != "BASE_UNRESOLVED" {
		t.Errorf("SyncPRBranch with no remote of the base: want BASE_UNRESOLVED, got success=%v %+v", res.Success, res.Error)
	}
	if got := fullRef(t, bob, "refs/heads/feature"); got != before {
		t.Errorf("the refused sync moved feature to %s", got)
	}
	origin, err := git.ExecGit(alice, []string{"remote", "get-url", "origin"})
	if err != nil {
		t.Fatalf("read the upstream origin: %v", err)
	}
	for _, args := range [][]string{{"remote", "add", "upstream", strings.TrimSpace(origin.Stdout)}, {"fetch", "upstream"}} {
		if _, err := git.ExecGit(bob, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	res := SyncPRBranch(gitmsg.ReadWorkspace(bob), created.Data.ID, "rebase")
	if !res.Success {
		t.Fatalf("SyncPRBranch: %s", res.Error.Message)
	}
	if _, err := git.ExecGit(bob, []string{"merge-base", "--is-ancestor", upstreamTip, "refs/heads/feature"}); err != nil {
		t.Errorf("feature is not on the upstream main %s: %v", upstreamTip, err)
	}
	if res.Data.BaseTip != upstreamTip[:12] {
		t.Errorf("base-tip = %s, want the upstream main %s", res.Data.BaseTip, upstreamTip[:12])
	}
	if _, err := git.ReadRef(bob, "refs/heads/"+syncBaseBranch); err == nil {
		t.Errorf("the temporary branch %s stays", syncBaseBranch)
	}
}

// syncFixture builds a fork pull request for the upstream whose feature and the upstream main change the same file, with an upstream remote in the fork that is fetched.
func syncFixture(t *testing.T, sameFile bool) (fork, prID string) {
	t.Helper()
	alice, bob, upstreamURL, _ := forkPRFixture(t)
	if _, err := git.ExecGit(alice, []string{"checkout", "main"}); err != nil {
		t.Fatalf("alice checkout main: %v", err)
	}
	upstreamFile := "upstream.txt"
	if sameFile {
		upstreamFile = "shared.txt"
	}
	commitFile(t, alice, upstreamFile, "upstream\n", "upstream work")
	if _, err := git.ExecGit(alice, []string{"push", "origin", "main"}); err != nil {
		t.Fatalf("push the upstream main: %v", err)
	}
	commitFile(t, bob, "shared.txt", "fork\n", "fork work")
	if _, err := git.ExecGit(bob, []string{"push", "origin", "feature"}); err != nil {
		t.Fatalf("push the fork feature: %v", err)
	}
	origin, err := git.ExecGit(alice, []string{"remote", "get-url", "origin"})
	if err != nil {
		t.Fatalf("read the upstream origin: %v", err)
	}
	for _, args := range [][]string{{"remote", "add", "upstream", strings.TrimSpace(origin.Stdout)}, {"fetch", "upstream"}} {
		if _, err := git.ExecGit(bob, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	return bob, created.Data.ID
}

// TestSyncPRBranch_temporaryBranchAndBaseName refuses a sync on a base of another repository when a branch has the name of the temporary branch, and names the real base in the merge commit and in a conflict.
func TestSyncPRBranch_temporaryBranchAndBaseName(t *testing.T) {
	setupTestDB(t)
	t.Run("branch of the user", func(t *testing.T) {
		bob, id := syncFixture(t, false)
		own := fullRef(t, bob, "refs/heads/main")
		if err := git.WriteRef(bob, "refs/heads/"+syncBaseBranch, own); err != nil {
			t.Fatalf("write the branch: %v", err)
		}
		feature := fullRef(t, bob, "refs/heads/feature")
		res := SyncPRBranch(gitmsg.ReadWorkspace(bob), id, "merge")
		if res.Success || res.Error.Code != "SYNC_FAILED" || !strings.Contains(res.Error.Message, syncBaseBranch) {
			t.Errorf("SyncPRBranch: want SYNC_FAILED that names %s, got success=%v %+v", syncBaseBranch, res.Success, res.Error)
		}
		if got := fullRef(t, bob, "refs/heads/"+syncBaseBranch); got != own {
			t.Errorf("the branch of the user moved to %s", got)
		}
		if got := fullRef(t, bob, "refs/heads/feature"); got != feature {
			t.Errorf("the refused sync moved feature to %s", got)
		}
	})
	t.Run("merge commit", func(t *testing.T) {
		bob, id := syncFixture(t, false)
		if res := SyncPRBranch(gitmsg.ReadWorkspace(bob), id, "merge"); !res.Success {
			t.Fatalf("SyncPRBranch: %s", res.Error.Message)
		}
		subject, err := git.ExecGit(bob, []string{"log", "-1", "--format=%s", "refs/heads/feature"})
		if err != nil {
			t.Fatalf("read the merge commit: %v", err)
		}
		if got := strings.TrimSpace(subject.Stdout); got != "Merge branch 'upstream/main' into feature" {
			t.Errorf("merge commit subject = %q, want the base upstream/main", got)
		}
	})
	t.Run("conflict", func(t *testing.T) {
		bob, id := syncFixture(t, true)
		for _, strategy := range []string{"merge", "rebase"} {
			res := SyncPRBranch(gitmsg.ReadWorkspace(bob), id, strategy)
			if res.Success || strings.Contains(res.Error.Message, syncBaseBranch) || !strings.Contains(res.Error.Message, "upstream/main") {
				t.Errorf("SyncPRBranch %s: %+v, want an error that names upstream/main and not %s", strategy, res.Error, syncBaseBranch)
			}
		}
	})
}

// TestMessageToReviewItem_headIsTheText caches the head as the message writes it, and a row with a qualified head from an older binary reads the same.
func TestMessageToReviewItem_headIsTheText(t *testing.T) {
	setupTestDB(t)
	const forkRepo = "https://github.com/fork/repo"
	content := "Fork PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="https://github.com/upstream/repo#branch:main"; head="#branch:feature"; v="0.1.0"`
	item := MessageToReviewItem(protocol.ParseMessage(content), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: forkRepo, Hash: "aa0123456789"}, Branch: reviewTestBranch})
	if got := item.Head; got != "#branch:feature" {
		t.Errorf("head = %q, want the text of the message", got)
	}
	insertReviewTestCommit(t, forkRepo, "aa0123456789")
	insertReviewTestCommit(t, forkRepo, "bb0123456789")
	old := item
	old.Hash, old.Head = "bb0123456789", forkRepo+"#branch:feature"
	for _, it := range []ReviewItem{item, old} {
		if err := InsertReviewItem(it); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	read := func(hash string) PullRequest {
		got, err := GetReviewItem(protocol.CommitKey{RepoURL: forkRepo, Hash: hash})
		if err != nil {
			t.Fatalf("GetReviewItem %s: %v", hash, err)
		}
		return ReviewItemToPullRequest(*got)
	}
	current, older := read("aa0123456789"), read("bb0123456789")
	for _, side := range []func(PullRequest) string{
		func(pr PullRequest) string {
			repo, branch := resolve.BranchTarget(pr.Head, pr.Repository)
			return string(repo) + " " + branch
		},
		forkHeadBranch,
		func(pr PullRequest) string {
			_, head := qualifyPRRefs(gitmsg.ReadWorkspace(t.TempDir()), &pr)
			return head
		},
	} {
		if a, b := side(current), side(older); a != b || a == "" {
			t.Errorf("the text reads %q and the qualified row %q, want one non-empty value", a, b)
		}
	}
	if !TargetsRepository(current.Base, current.Repository, "https://github.com/upstream/repo") {
		t.Error("the pull request is not for the repository of its base")
	}
}

// TestRemoteBranchRef_identityOfTheRemote gives a <remote>:<branch> value the identity that a workspace with that remote as origin has, with no user information except for ssh, and the relative form for the origin of the workspace; an empty part, and a branch with a : or a space, are errors.
func TestRemoteBranchRef_identityOfTheRemote(t *testing.T) {
	withRemotes := func(remotes ...string) string {
		dir := t.TempDir()
		if _, err := git.ExecGit(dir, []string{"init", "-b", "main"}); err != nil {
			t.Fatalf("git init: %v", err)
		}
		for i := 0; i+1 < len(remotes); i += 2 {
			if _, err := git.ExecGit(dir, []string{"remote", "add", remotes[i], remotes[i+1]}); err != nil {
				t.Fatalf("git remote add %s: %v", remotes[i], err)
			}
		}
		return dir
	}
	const s3, scp, plain, ssh = "s3://s3.example.com/bucket/app", "git@forge.example:up/app.git", "https://forge.example/up/app.git", "ssh://git@forge.example/up/app.git"
	workdir := withRemotes("origin", "https://user:secret@forge.example/team/app.git", "s3", "s3://key:secret@s3.example.com/bucket/app",
		"scp", scp, "plain", plain, "token", "https://user:secret@forge.example/up/app.git", "ssh", ssh, "SSH", "SSH://git@forge.example/up/app.git",
		"root", "https://forge.example", "rootslash", "https://forge.example/", "bare", "https://forge.example/team/app")
	for _, c := range []struct{ value, address string }{{"s3:main", s3}, {"scp:main", scp}, {"plain:main", plain}, {"token:main", "https://user:secret@forge.example/up/app.git"}, {"token:main", plain}, {"ssh:main", ssh},
		{"SSH:main", "SSH://git@forge.example/up/app.git"}, {"root:main", "https://forge.example"}, {"rootslash:main", "https://forge.example"}} {
		res := RemoteBranchRef(gitmsg.ReadWorkspace(workdir), c.value)
		if want := gitmsg.ReadWorkspace(withRemotes("origin", c.address)).RepoURL + "#branch:main"; !res.Success || protocol.RepoID(res.Data) != want {
			t.Errorf("RemoteBranchRef(%q) = %+v, want %q", c.value, res, want)
		}
	}
	for value, want := range map[string]string{"origin:main": "#branch:main", "bare:main": "#branch:main", "main": "main", "feature/x": "feature/x", "plain:main#x": "plain:main#x", "#branch:a:b": "#branch:a:b"} {
		if res := RemoteBranchRef(gitmsg.ReadWorkspace(workdir), value); !res.Success || res.Data != want {
			t.Errorf("RemoteBranchRef(%q) = %+v, want %q", value, res, want)
		}
	}
	for value, want := range map[string]string{"nosuch:main": `no git remote "nosuch"`, "https://forge.example/up/app": `no git remote "https"`,
		":main": "empty", "origin:": "empty", "token:a:b": `"a:b"`, "token:feature/x y": `"feature/x y"`} {
		if res := RemoteBranchRef(gitmsg.ReadWorkspace(workdir), value); res.Success || !strings.Contains(res.Error.Message, want) || want == "empty" && strings.Contains(res.Error.Message, "no git remote") {
			t.Errorf("RemoteBranchRef(%q) = %+v, want an error with %s", value, res, want)
		}
	}
}

// TestGetPullRequestsWithForks_limitAfterTheTarget applies the limit after the target filter: newer fork pull requests that are not for the workspace take no place of the page, and the count equals the list.
func TestGetPullRequestsWithForks_limitAfterTheTarget(t *testing.T) {
	setupTestDB(t)
	const ws, fork, other = "https://forge.example/team/app", "https://forge.example/fork/app", "https://forge.example/other/app"
	insertPRRow(t, fork, "f00000000000", ws+"#branch:main", 0)
	insertPRRow(t, ws, "a00000000000", "#branch:main", 1)
	for i, base := range []string{"#branch:main", "main", "#branch:dev", other + "#branch:main", other + "#branch:dev", "  #branch:main"} {
		insertPRRow(t, fork, fmt.Sprintf("d%011d", i), base, 10+i)
	}
	open := []string{"open"}
	for limit, want := range map[int][]string{1: {"a00000000000"}, 2: {"a00000000000", "f00000000000"}, 3: {"a00000000000", "f00000000000"}, 0: {"a00000000000", "f00000000000"}} {
		res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{fork}}, reviewTestBranch, open, "", limit)
		var got []string
		for _, pr := range res.Data {
			got = append(got, protocol.RefHash(pr.ID))
		}
		if !res.Success || strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("limit %d: %v, want %v", limit, got, want)
		}
	}
	first := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{fork}}, reviewTestBranch, open, "", 1).Data
	if len(first) == 1 {
		next := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{fork}}, reviewTestBranch, open, first[0].Timestamp.Format(time.RFC3339), 1).Data
		if len(next) != 1 || protocol.RefHash(next[0].ID) != "f00000000000" {
			t.Errorf("the page after the cursor = %+v, want the fork pull request", next)
		}
	}
	if got := CountPRsWithForks(gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{fork}}, reviewTestBranch, open); got != 2 {
		t.Errorf("CountPRsWithForks = %d, want 2", got)
	}
}

// TestBranchLabel names a branch of the repository of the pull request by its name, a branch of another repository by its identity with no scheme, and gives a reference that names no branch as it is.
func TestBranchLabel(t *testing.T) {
	const own = "https://forge.example/fork/app"
	for _, c := range []struct{ ref, want string }{
		{"#branch:main", "main"},
		{"feature/auth", "feature/auth"},
		{own + "#branch:dev", "dev"},
		{"https://forge.example/fork/app/#branch:dev", "dev"},
		{"https://forge.example/team/app#branch:main", "forge.example/team/app:main"},
		{"https://forge.example/team/app.git#branch:main", "forge.example/team/app:main"},
		{"https://other.example/team/app#branch:main", "other.example/team/app:main"},
		{"https://gitlab.com/group/sub/app#branch:main", "gitlab.com/group/sub/app:main"},
		{"https://gitlab.com/group/sub/deep/app#branch:main", "gitlab.com/group/sub/deep/app:main"},
		{"https://forge.example/solo#branch:main", "forge.example/solo:main"},
		{"HTTPS://Forge.Example/Fork/App#branch:dev", "forge.example/Fork/App:dev"},
		{"https://forge.example/team/app#branch:feature/x:y", "forge.example/team/app:feature/x:y"},
		{"git@forge.example:team/app.git#branch:main", "forge.example/team/app:main"},
		{"ssh://git@forge.example/team/app#branch:main", "git@forge.example/team/app:main"},
		{"local:/tmp/some/dir#branch:main", "local:/tmp/some/dir:main"},
		{"/tmp/some/dir#branch:main", "/tmp/some/dir:main"},
		{"/tmp/some/dir.git#branch:main", "/tmp/some/dir:main"},
		{"s3://s3.example.com/bucket/app#branch:main", "s3.example.com/bucket/app:main"},
		{"s3://bucket/prefix/app#branch:main", "s3://bucket/prefix/app#branch:main"},
		{"s3://bucket#branch:main", "s3://bucket#branch:main"},
		{"upstream:main", "upstream:main"},
		{"refs/heads/main", "refs/heads/main"},
		{"", ""},
		{"#branch:", "#branch:"},
		{"#commit:abc123456789", "#commit:abc123456789"},
		{"#branch:a b", "#branch:a b"},
	} {
		if got := BranchLabel(c.ref, own); got != c.want {
			t.Errorf("BranchLabel(%q) = %q, want %q", c.ref, got, c.want)
		}
	}
	if got := BranchLabel("#branch:main", "/tmp/some/dir"); got != "main" {
		t.Errorf("BranchLabel of a relative branch in a local repository = %q, want main", got)
	}
}

// TestAdoptedPRReaders_hintThatParseRefRefuses collapses a fork original into the workspace copy whose adopts reference has a hint that protocol.ParseRef refuses, such as @feature+x.
func TestAdoptedPRReaders_hintThatParseRefRefuses(t *testing.T) {
	setupTestDB(t)
	const ws, fork = "https://forge.example/team/app", "https://forge.example/fork/app"
	insertPRRow(t, fork, "f00000000000", ws+"#branch:main", 0)
	if err := cache.InsertCommits([]cache.Commit{{Hash: "c00000000000", RepoURL: ws, Branch: reviewTestBranch, AuthorName: "Test User", AuthorEmail: "test@test.com",
		Message:   "Copy\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; adopts="` + fork + `#commit:f00000000000@feature+x"; v="0.1.0"`,
		Timestamp: time.Date(2025, 10, 21, 12, 0, 1, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: ws, Hash: "c00000000000", Branch: reviewTestBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: "#branch:feature"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	workspace := gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{fork}}
	prs := GetPullRequestsWithForks(workspace, reviewTestBranch, []string{"open"}, "", 0).Data
	got := make([]string, 0, len(prs))
	for _, pr := range prs {
		got = append(got, protocol.RefHash(pr.ID))
	}
	if strings.Join(got, ",") != "c00000000000" {
		t.Errorf("list = %v, want the copy alone", got)
	}
	if copied := adoptedPRCopy(workspace, protocol.CommitKey{RepoURL: fork, Hash: "f00000000000"}); copied == nil || copied.Hash != "c00000000000" {
		t.Errorf("adoptedPRCopy = %+v, want the copy c00000000000", copied)
	}
}

// TestGetPullRequestsWithForks_pagesOfOneTimestamp pages the pull requests of the workspace and two forks of one timestamp in pages of two: a hash of the workspace and a fork, a hash of two forks, a pull request for another repository and an adopted original are each on no page or one page, in the order of one load with no limit.
func TestGetPullRequestsWithForks_pagesOfOneTimestamp(t *testing.T) {
	setupTestDB(t)
	const ws, forkA, forkB = "https://forge.example/team/app", "https://forge.example/fork/app", "https://forge.example/fork2/app"
	for _, hash := range []string{"a10000000000", "a20000000000", "a30000000000"} {
		insertPRRow(t, ws, hash, "#branch:main", 0)
	}
	adopts := forkB + "#commit:e90000000000@" + reviewTestBranch
	if err := cache.InsertCommits([]cache.Commit{{Hash: "c00000000000", RepoURL: ws, Branch: reviewTestBranch, AuthorName: "Test User", AuthorEmail: "test@test.com",
		Message: "Copy\n\n" + `GitMsg: ext="review"; type="pull-request"; adopts="` + adopts + `"; v="0.1.0"`, Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: ws, Hash: "c00000000000", Branch: reviewTestBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: "#branch:feature"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	for _, hash := range []string{"a10000000000", "b10000000000", "b20000000000"} {
		insertPRRow(t, forkA, hash, ws+"#branch:main", 0)
	}
	insertPRRow(t, forkA, "d10000000000", "#branch:main", 0)
	for _, hash := range []string{"b20000000000", "e90000000000", "b30000000000"} {
		insertPRRow(t, forkB, hash, ws+"#branch:main", 0)
	}
	workspace := gitmsg.Workspace{RepoURL: ws, Forks: []protocol.RepoID{forkA, forkB}}
	all, paged := testutil.Pages(func(cursor string, limit int) ([]string, []string) {
		var ids []string
		var cursors []string
		for _, pr := range GetPullRequestsWithForks(workspace, reviewTestBranch, []string{"open"}, cursor, limit).Data {
			ids, cursors = append(ids, pr.ID), append(cursors, cache.PageCursor(pr.Timestamp, protocol.RefHash(pr.ID)))
		}
		return ids, cursors
	})
	hashes := map[string]bool{}
	for _, id := range strings.Fields(all) {
		hashes[protocol.RefHash(id)] = true
	}
	if len(hashes) != 7 || len(strings.Fields(all)) != 7 || hashes["e90000000000"] || hashes["d10000000000"] || paged != all {
		t.Errorf("pages %q, want the one load %q of seven pull requests", paged, all)
	}
}
