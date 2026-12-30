// merge_test.go - The accept of a proposal as a merge of three versions: the baseline that the proposer saw, the proposal and the current version
package proposals

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// clock returns a function that gives the next commit an author and committer time one second after the time before.
func clock(t *testing.T) func() {
	n := 0
	return func() {
		n++
		stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second).Format(time.RFC3339)
		t.Setenv("GIT_AUTHOR_DATE", stamp)
		t.Setenv("GIT_COMMITTER_DATE", stamp)
	}
}

// mustOK returns the data of a successful result and stops the test on a failure.
func mustOK[T any](t *testing.T, what string, res result.Result[T]) T {
	t.Helper()
	if !res.Success {
		t.Fatalf("%s: %s (%s)", what, res.Error.Message, res.Error.Code)
	}
	return res.Data
}

// day returns the UTC time of a date in the form YYYY-MM-DD.
func day(text string) time.Time {
	d, _ := time.Parse(time.DateOnly, text)
	return d
}

// dueText returns the date of a due time, "" for none.
func dueText(due *time.Time) string {
	if due == nil {
		return ""
	}
	return due.Format(time.DateOnly)
}

// hashOf returns the hash of the item that a full reference names.
func hashOf(ref string) string {
	return protocol.ParseRef(ref).Value
}

// refHashes returns the hashes that a list of references of a message of repo names.
func refHashes(refs []string, repo protocol.RepoID) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		key, _ := resolve.RefKey(ref, repo)
		out = append(out, key.Hash)
	}
	return out
}

// resolvedHashes returns the hashes of a list of resolved references.
func resolvedHashes(refs []protocol.ResolvedRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ref.Hash)
	}
	return out
}

// branchTip returns the tip of a branch of a repository.
func branchTip(t *testing.T, dir, branch string) string {
	t.Helper()
	tip, err := git.ReadRef(dir, "refs/heads/"+branch)
	if err != nil {
		t.Fatalf("read %s: %v", branch, err)
	}
	return tip
}

// latestFields returns the fields of the latest version of an item that an edit can change, by versionFields.
func latestFields(t *testing.T, ref string) map[string]string {
	t.Helper()
	p := protocol.ParseRef(ref)
	canonical, err := cache.ResolveToCanonical(protocol.CommitKey{RepoURL: protocol.NormalizeURL(string(p.Repository)), Hash: p.Value})
	if err != nil {
		t.Fatalf("ResolveToCanonical: %v", err)
	}
	latest, err := cache.GetLatestVersion(canonical)
	if err != nil {
		t.Fatalf("GetLatestVersion: %v", err)
	}
	commit, err := cache.GetCommit(latest.CommitKey)
	if err != nil {
		t.Fatalf("GetCommit: %v", err)
	}
	parsed := protocol.ParseMessage(commit.Message)
	if parsed == nil {
		t.Fatalf("the latest version of %s has no header", ref)
	}
	return versionFields(parsed)
}

// rawProposal writes an edit of an item of an extension with the given fields and content in the repository of alice, as a proposal of another implementation, and syncs it into the cache.
func rawProposal(t *testing.T, alice, ext, itemRef, content string, fields map[string]string) {
	t.Helper()
	header := protocol.Header{Ext: ext, V: "0.1.0", Fields: map[string]string{"edits": itemRef}}
	for k, v := range fields {
		header.Fields[k] = v
	}
	if _, err := git.CreateCommitOnBranch(alice, git.BranchCommit{Branch: gitmsg.GetExtBranch(alice, ext), Message: testutil.Must(protocol.FormatMessage(content, header, nil)), Signing: git.Unsigned}); err != nil {
		t.Fatalf("CreateCommitOnBranch: %v", err)
	}
	if _, err := fetch.SyncWorkspaceLocal(gitmsg.ReadWorkspace(alice), []fetch.WorkspaceSyncFunc{pm.SyncWorkspaceBatch, review.SyncWorkspaceBatch, release.SyncWorkspaceBatch}); err != nil {
		t.Fatalf("SyncWorkspaceLocal: %v", err)
	}
}

// TestAccept_baselineAtTheTimeOfTheProposal checks that the accept compares the proposal with the version that the proposer saw: a subject that the owner changed before and after the proposal keeps the latest change of the owner.
func TestAccept_baselineAtTheTimeOfTheProposal(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	tick()
	ref := mustOK(t, "CreateIssue", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "A", "", pm.CreateIssueOptions{})).ID
	b, c := "B", "C"
	tick()
	mustOK(t, "edit B", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Subject: &b}))
	tick()
	mustOK(t, "proposal", pm.CloseIssue(gitmsg.ReadWorkspace(alice), ref))
	proposal := crossRepoProposal(t, ref)
	tick()
	mustOK(t, "edit C", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Subject: &c}))
	tick()
	mustOK(t, "Accept", Accept(gitmsg.ReadWorkspace(bob), proposal))
	got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref))
	if got.Subject != "C" || got.State != pm.StateClosed {
		t.Errorf("after the accept: subject %q state %q, want C and closed", got.Subject, got.State)
	}
}

// TestAccept_versionInTheSecondOfTheProposal writes a version of the owner and at once a proposal and a later edit, 3 times; the two clones share one cache, so the proposal waits for the second after that version, which is then in the baseline, and the later change of the owner is no CONFLICT.
func TestAccept_versionInTheSecondOfTheProposal(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	b, c := "B", "C"
	for run := range 3 {
		ref := mustOK(t, "CreateIssue", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "A", "", pm.CreateIssueOptions{})).ID
		mustOK(t, "edit B", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Subject: &b}))
		mustOK(t, "proposal", pm.CloseIssue(gitmsg.ReadWorkspace(alice), ref))
		proposal := crossRepoProposal(t, ref)
		mustOK(t, "edit C", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Subject: &c}))
		if res := Accept(gitmsg.ReadWorkspace(bob), proposal); !res.Success {
			t.Errorf("run %d: Accept = %s (%s), want the close applied", run, res.Error.Message, res.Error.Code)
			continue
		}
		if got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref)); got.Subject != "C" || got.State != pm.StateClosed {
			t.Errorf("run %d: after the accept: subject %q state %q, want C and closed", run, got.Subject, got.State)
		}
	}
}

// TestAccept_keepsALaterEditOfTheOwner checks that an edit of the owner after the proposal stays in each field that the proposal did not change.
func TestAccept_keepsALaterEditOfTheOwner(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	tick()
	ref := mustOK(t, "CreateIssue", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Crash", "", pm.CreateIssueOptions{Labels: []pm.Label{{Scope: "kind", Value: "bug"}}})).ID
	first, second := day("2026-02-01"), day("2026-03-01")
	tick()
	mustOK(t, "due", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Due: &first}))
	tick()
	mustOK(t, "proposal", pm.CloseIssue(gitmsg.ReadWorkspace(alice), ref))
	proposal := crossRepoProposal(t, ref)
	labels := []pm.Label{{Scope: "kind", Value: "feature"}}
	tick()
	mustOK(t, "later edit", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Due: &second, Labels: &labels}))
	tick()
	mustOK(t, "Accept", Accept(gitmsg.ReadWorkspace(bob), proposal))
	got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref))
	if got.State != pm.StateClosed || dueText(got.Due) != "2026-03-01" || len(got.Labels) != 1 || got.Labels[0].Value != "feature" {
		t.Errorf("after the accept: state %q due %q labels %v, want closed, 2026-03-01 and kind/feature", got.State, dueText(got.Due), got.Labels)
	}
}

// TestAccept_conflictOnOneField checks that the accept refuses with CONFLICT and writes nothing when the owner and the proposal changed one field after the baseline, and accepts when both made the same change.
func TestAccept_conflictOnOneField(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	propose := func(proposed, owner string) (string, string) {
		tick()
		ref := mustOK(t, "CreateIssue", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "A", "", pm.CreateIssueOptions{})).ID
		tick()
		mustOK(t, "proposal", pm.UpdateIssue(gitmsg.ReadWorkspace(alice), ref, pm.UpdateIssueOptions{Subject: &proposed}))
		proposal := crossRepoProposal(t, ref)
		tick()
		mustOK(t, "owner edit", pm.UpdateIssue(gitmsg.ReadWorkspace(bob), ref, pm.UpdateIssueOptions{Subject: &owner}))
		tick()
		return ref, proposal
	}
	ref, proposal := propose("P", "O")
	tip := branchTip(t, bob, pm.PMBranch)
	out := Accept(gitmsg.ReadWorkspace(bob), proposal)
	if out.Success || out.Error.Code != "CONFLICT" || !strings.Contains(out.Error.Message, "subject") {
		t.Errorf("Accept = %+v, want CONFLICT that names the subject", out)
	}
	if after := branchTip(t, bob, pm.PMBranch); after != tip {
		t.Errorf("the refused accept wrote %s", after)
	}
	if got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref)); got.Subject != "O" || !got.HasProposedEdits {
		t.Errorf("after the refused accept: subject %q proposed %v, want O and a pending proposal", got.Subject, got.HasProposedEdits)
	}
	if n := markerRows(t, "core_edit_acceptances", proposal); n != 0 {
		t.Errorf("acceptance rows = %d, want 0", n)
	}
	ref, proposal = propose("S", "S")
	mustOK(t, "Accept of the same change", Accept(gitmsg.ReadWorkspace(bob), proposal))
	if got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref)); got.Subject != "S" || got.HasProposedEdits {
		t.Errorf("after the accept of the same change: subject %q proposed %v, want S and no pending proposal", got.Subject, got.HasProposedEdits)
	}
}

// TestAccept_eachField checks that the accept applies each field of the item of each extension, read by the reader of the extension, and refuses a field that it cannot apply with a message that names it and no write.
func TestAccept_eachField(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	owner := func() gitmsg.Workspace { tick(); return gitmsg.ReadWorkspace(bob) }
	bobURL := gitmsg.ReadWorkspace(bob).RepoURL
	milestone := mustOK(t, "milestone", pm.CreateMilestone(owner(), "M", "", pm.CreateMilestoneOptions{})).ID
	sprint := mustOK(t, "sprint", pm.CreateSprint(owner(), "S", "", pm.CreateSprintOptions{Start: day("2026-01-05"), End: day("2026-01-19")})).ID
	top := mustOK(t, "top issue", pm.CreateIssue(owner(), "Top", "", pm.CreateIssueOptions{})).ID
	child := mustOK(t, "child issue", pm.CreateIssue(owner(), "Child", "", pm.CreateIssueOptions{Parent: top})).ID
	other := mustOK(t, "other pull request", review.CreatePR(owner(), "Other", "", review.CreatePROptions{Base: "main", Head: "other", AllowUnpublishedHead: true})).ID
	milestone0 := mustOK(t, "milestone 0", pm.CreateMilestone(owner(), "M0", "", pm.CreateMilestoneOptions{})).ID
	sprint0 := mustOK(t, "sprint 0", pm.CreateSprint(owner(), "S0", "", pm.CreateSprintOptions{Start: day("2026-01-05"), End: day("2026-01-19")})).ID
	top0 := mustOK(t, "top issue 0", pm.CreateIssue(owner(), "Top0", "", pm.CreateIssueOptions{})).ID
	child0 := mustOK(t, "child issue 0", pm.CreateIssue(owner(), "Child0", "", pm.CreateIssueOptions{Parent: top0})).ID
	other0 := mustOK(t, "other pull request 0", review.CreatePR(owner(), "Other0", "", review.CreatePROptions{Base: "main", Head: "other0", AllowUnpublishedHead: true})).ID
	due0 := day("2026-05-05")
	issue := func() string {
		return mustOK(t, "issue", pm.CreateIssue(owner(), "Issue", "body", pm.CreateIssueOptions{
			Assignees: []string{"dave@test.com"}, Due: &due0, Milestone: milestone0, Sprint: sprint0, Parent: child0,
			Blocks: []string{top0}, BlockedBy: []string{top0}, Related: []string{top0}, Labels: []pm.Label{{Value: "x"}},
		})).ID
	}
	ms := func() string {
		return mustOK(t, "milestone", pm.CreateMilestone(owner(), "Milestone", "body", pm.CreateMilestoneOptions{AllowDuplicate: true, Due: &due0, Labels: []string{"q0"}})).ID
	}
	sp := func() string {
		return mustOK(t, "sprint", pm.CreateSprint(owner(), "Sprint", "body", pm.CreateSprintOptions{Start: day("2026-02-02"), End: day("2026-02-16"), Labels: []string{"team0"}})).ID
	}
	releases := 0
	rel := func() string {
		releases++
		tag := fmt.Sprintf("v%d.0.0", releases)
		return mustOK(t, "release", release.CreateRelease(owner(), "Release", "body", release.CreateReleaseOptions{
			Tag: tag, Version: tag[1:], Artifacts: []string{"z.zip"}, ArtifactURL: "https://example.invalid/old",
			Checksums: "OLD", SignedBy: "key0", SBOM: "old.json", Labels: []string{"old"},
		})).ID
	}
	pr := func() string {
		return mustOK(t, "pull request", review.CreatePR(owner(), "PR", "body", review.CreatePROptions{
			Base: "main", Head: "feature", AllowUnpublishedHead: true, Closes: []string{top0}, DependsOn: []string{other0},
			Reviewers: []string{"dave@test.com"}, Labels: []string{"old"},
		})).ID
	}
	text := func(s string) *string { return &s }
	strs := func(s ...string) *[]string { return &s }
	getIssue := func(ref string) pm.Issue { return mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, ref)) }
	getMilestone := func(ref string) pm.Milestone {
		return mustOK(t, "GetMilestone", pm.GetMilestone(gitmsg.Workspace{}, ref))
	}
	getSprint := func(ref string) pm.Sprint { return mustOK(t, "GetSprint", pm.GetSprint(gitmsg.Workspace{}, ref)) }
	getRelease := func(ref string) release.Release {
		return mustOK(t, "GetSingleRelease", release.GetSingleRelease(gitmsg.Workspace{}, ref))
	}
	getPR := func(ref string) review.PullRequest { return mustOK(t, "GetPR", review.GetPR(gitmsg.Workspace{}, ref)) }
	issueEdit := func(opts pm.UpdateIssueOptions) func(gitmsg.Workspace, string) bool {
		return func(ws gitmsg.Workspace, ref string) bool { return pm.UpdateIssue(ws, ref, opts).Success }
	}
	milestoneEdit := func(opts pm.UpdateMilestoneOptions) func(gitmsg.Workspace, string) bool {
		return func(ws gitmsg.Workspace, ref string) bool { return pm.UpdateMilestone(ws, ref, opts).Success }
	}
	sprintEdit := func(opts pm.UpdateSprintOptions) func(gitmsg.Workspace, string) bool {
		return func(ws gitmsg.Workspace, ref string) bool { return pm.UpdateSprint(ws, ref, opts).Success }
	}
	releaseEdit := func(opts release.EditReleaseOptions) func(gitmsg.Workspace, string) bool {
		return func(ws gitmsg.Workspace, ref string) bool { return release.EditRelease(ws, ref, opts).Success }
	}
	prEdit := func(opts review.UpdatePROptions) func(gitmsg.Workspace, string) bool {
		return func(ws gitmsg.Workspace, ref string) bool { return review.UpdatePR(ws, ref, opts).Success }
	}
	withField := func(ext, name string) func(gitmsg.Workspace, string) bool {
		return func(_ gitmsg.Workspace, ref string) bool {
			fields := latestFields(t, ref)
			content := fields["subject"] + "\n\n" + fields["body"]
			delete(fields, "subject")
			delete(fields, "body")
			fields[name] = "red"
			rawProposal(t, alice, ext, ref, content, fields)
			return true
		}
	}
	closed, active, closedPR := pm.StateClosed, pm.SprintStateActive, review.PRStateClosed
	due, start, end := day("2026-04-01"), day("2026-02-03"), day("2026-02-20")
	yes := true
	cases := []struct {
		name    string
		item    func() string
		propose func(gitmsg.Workspace, string) bool
		holds   func(string) bool
		code    string
	}{
		{"issue subject", issue, issueEdit(pm.UpdateIssueOptions{Subject: text("New")}), func(r string) bool { return getIssue(r).Subject == "New" }, ""},
		{"issue body", issue, issueEdit(pm.UpdateIssueOptions{Body: text("new body")}), func(r string) bool { return getIssue(r).Body == "new body" }, ""},
		{"issue state", issue, issueEdit(pm.UpdateIssueOptions{State: &closed}), func(r string) bool { return getIssue(r).State == closed }, ""},
		{"issue assignees", issue, issueEdit(pm.UpdateIssueOptions{Assignees: strs("carol@test.com")}), func(r string) bool { return slices.Equal(getIssue(r).Assignees, []string{"carol@test.com"}) }, ""},
		{"issue due", issue, issueEdit(pm.UpdateIssueOptions{Due: &due}), func(r string) bool { return dueText(getIssue(r).Due) == "2026-04-01" }, ""},
		{"issue milestone", issue, issueEdit(pm.UpdateIssueOptions{Milestone: &milestone}), func(r string) bool {
			m := getIssue(r).Milestone
			return m != nil && m.Hash == hashOf(milestone)
		}, ""},
		{"issue sprint", issue, issueEdit(pm.UpdateIssueOptions{Sprint: &sprint}), func(r string) bool {
			s := getIssue(r).Sprint
			return s != nil && s.Hash == hashOf(sprint)
		}, ""},
		{"issue root", issue, issueEdit(pm.UpdateIssueOptions{Parent: &top}), func(r string) bool {
			got := getIssue(r)
			return got.Root != nil && got.Root.Hash == hashOf(top) && got.Parent == nil
		}, ""},
		{"issue parent", issue, issueEdit(pm.UpdateIssueOptions{Parent: &child}), func(r string) bool {
			got := getIssue(r)
			return got.Parent != nil && got.Parent.Hash == hashOf(child) && got.Root != nil && got.Root.Hash == hashOf(top)
		}, ""},
		{"issue blocks", issue, issueEdit(pm.UpdateIssueOptions{Blocks: strs(top)}), func(r string) bool { return slices.Contains(resolvedHashes(getIssue(r).Blocks), hashOf(top)) }, ""},
		{"issue blocked-by", issue, issueEdit(pm.UpdateIssueOptions{BlockedBy: strs(top)}), func(r string) bool { return slices.Contains(resolvedHashes(getIssue(r).BlockedBy), hashOf(top)) }, ""},
		{"issue related", issue, issueEdit(pm.UpdateIssueOptions{Related: strs(top)}), func(r string) bool { return slices.Contains(resolvedHashes(getIssue(r).Related), hashOf(top)) }, ""},
		{"issue labels", issue, issueEdit(pm.UpdateIssueOptions{Labels: &[]pm.Label{{Scope: "kind", Value: "bug"}}}), func(r string) bool {
			l := getIssue(r).Labels
			return len(l) == 1 && l[0] == pm.Label{Scope: "kind", Value: "bug"}
		}, ""},
		{"milestone title", ms, milestoneEdit(pm.UpdateMilestoneOptions{Subject: text("New")}), func(r string) bool { return getMilestone(r).Subject == "New" }, ""},
		{"milestone body", ms, milestoneEdit(pm.UpdateMilestoneOptions{Body: text("new body")}), func(r string) bool { return getMilestone(r).Body == "new body" }, ""},
		{"milestone state", ms, milestoneEdit(pm.UpdateMilestoneOptions{State: &closed}), func(r string) bool { return getMilestone(r).State == closed }, ""},
		{"milestone due", ms, milestoneEdit(pm.UpdateMilestoneOptions{Due: &due}), func(r string) bool { return dueText(getMilestone(r).Due) == "2026-04-01" }, ""},
		{"milestone labels", ms, milestoneEdit(pm.UpdateMilestoneOptions{Labels: strs("q1")}), func(r string) bool { return slices.Equal(getMilestone(r).Labels, []string{"q1"}) }, ""},
		{"sprint title", sp, sprintEdit(pm.UpdateSprintOptions{Subject: text("New")}), func(r string) bool { return getSprint(r).Subject == "New" }, ""},
		{"sprint body", sp, sprintEdit(pm.UpdateSprintOptions{Body: text("new body")}), func(r string) bool { return getSprint(r).Body == "new body" }, ""},
		{"sprint state", sp, sprintEdit(pm.UpdateSprintOptions{State: &active}), func(r string) bool { return getSprint(r).State == active }, ""},
		{"sprint start", sp, sprintEdit(pm.UpdateSprintOptions{Start: &start}), func(r string) bool { return getSprint(r).Start.Equal(start) }, ""},
		{"sprint end", sp, sprintEdit(pm.UpdateSprintOptions{End: &end}), func(r string) bool { return getSprint(r).End.Equal(end) }, ""},
		{"sprint labels", sp, sprintEdit(pm.UpdateSprintOptions{Labels: strs("team")}), func(r string) bool { return slices.Equal(getSprint(r).Labels, []string{"team"}) }, ""},
		{"release subject", rel, releaseEdit(release.EditReleaseOptions{Subject: text("New")}), func(r string) bool { return getRelease(r).Subject == "New" }, ""},
		{"release body", rel, releaseEdit(release.EditReleaseOptions{Body: text("new body")}), func(r string) bool { return getRelease(r).Body == "new body" }, ""},
		{"release tag", rel, releaseEdit(release.EditReleaseOptions{Tag: text("v90.0.0")}), func(r string) bool { return getRelease(r).Tag == "v90.0.0" }, ""},
		{"release version", rel, releaseEdit(release.EditReleaseOptions{Version: text("91.0.0")}), func(r string) bool { return getRelease(r).Version == "91.0.0" }, ""},
		{"release prerelease", rel, releaseEdit(release.EditReleaseOptions{Prerelease: &yes}), func(r string) bool { return getRelease(r).Prerelease }, ""},
		{"release artifacts", rel, releaseEdit(release.EditReleaseOptions{Artifacts: strs("a.tar.gz", "b.zip")}), func(r string) bool {
			return slices.Equal(getRelease(r).Artifacts, []string{"a.tar.gz", "b.zip"})
		}, ""},
		{"release artifact-url", rel, releaseEdit(release.EditReleaseOptions{ArtifactURL: text("https://example.invalid/r")}), func(r string) bool { return getRelease(r).ArtifactURL == "https://example.invalid/r" }, ""},
		{"release checksums", rel, releaseEdit(release.EditReleaseOptions{Checksums: text("SHA256SUMS")}), func(r string) bool { return getRelease(r).Checksums == "SHA256SUMS" }, ""},
		{"release signed-by", rel, releaseEdit(release.EditReleaseOptions{SignedBy: text("key1")}), func(r string) bool { return getRelease(r).SignedBy == "key1" }, ""},
		{"release sbom", rel, releaseEdit(release.EditReleaseOptions{SBOM: text("sbom.json")}), func(r string) bool { return getRelease(r).SBOM == "sbom.json" }, ""},
		{"release labels", rel, releaseEdit(release.EditReleaseOptions{Labels: strs("lts")}), func(r string) bool { return slices.Equal(getRelease(r).Labels, []string{"lts"}) }, ""},
		{"pull request subject", pr, prEdit(review.UpdatePROptions{Subject: text("New")}), func(r string) bool { return getPR(r).Subject == "New" }, ""},
		{"pull request body", pr, prEdit(review.UpdatePROptions{Body: text("new body")}), func(r string) bool { return getPR(r).Body == "new body" }, ""},
		{"pull request base", pr, prEdit(review.UpdatePROptions{Base: text(string(bobURL) + "#branch:release"), BaseTip: text("")}), func(r string) bool { return getPR(r).Base == "#branch:release" }, ""},
		{"pull request head", pr, prEdit(review.UpdatePROptions{Head: text(string(bobURL) + "#branch:topic"), HeadTip: text("")}), func(r string) bool { return getPR(r).Head == "#branch:topic" }, ""},
		{"pull request base-tip", pr, prEdit(review.UpdatePROptions{BaseTip: text("abcdef123456")}), func(r string) bool { return getPR(r).BaseTip == "abcdef123456" }, ""},
		{"pull request head-tip", pr, prEdit(review.UpdatePROptions{HeadTip: text("123456abcdef")}), func(r string) bool { return getPR(r).HeadTip == "123456abcdef" }, ""},
		{"pull request depends-on", pr, prEdit(review.UpdatePROptions{DependsOn: strs(other)}), func(r string) bool {
			return slices.Equal(refHashes(getPR(r).DependsOn, bobURL), []string{hashOf(other)})
		}, ""},
		{"pull request closes", pr, prEdit(review.UpdatePROptions{Closes: strs(top)}), func(r string) bool { return slices.Equal(refHashes(getPR(r).Closes, bobURL), []string{hashOf(top)}) }, ""},
		{"pull request reviewers", pr, prEdit(review.UpdatePROptions{Reviewers: strs("carol@test.com")}), func(r string) bool { return slices.Equal(getPR(r).Reviewers, []string{"carol@test.com"}) }, ""},
		{"pull request labels", pr, prEdit(review.UpdatePROptions{Labels: strs("ready")}), func(r string) bool { return slices.Equal(getPR(r).Labels, []string{"ready"}) }, ""},
		{"state", pr, prEdit(review.UpdatePROptions{State: &closedPR}), nil, "UNSUPPORTED_FIELD"},
		{"draft", pr, prEdit(review.UpdatePROptions{Draft: &yes}), nil, "UNSUPPORTED_FIELD"},
		{"merge-base", pr, prEdit(review.UpdatePROptions{MergeBase: text("abcdef123456")}), nil, "UNSUPPORTED_FIELD"},
		{"merge-head", pr, prEdit(review.UpdatePROptions{MergeHead: text("123456abcdef")}), nil, "UNSUPPORTED_FIELD"},
		{"retracted", issue, func(_ gitmsg.Workspace, ref string) bool {
			rawProposal(t, alice, "pm", ref, "", map[string]string{"retracted": "true"})
			return true
		}, nil, "UNSUPPORTED_FIELD"},
		{"due", issue, func(_ gitmsg.Workspace, ref string) bool {
			rawProposal(t, alice, "pm", ref, "Issue\n\nbody", map[string]string{"type": "issue", "state": "open", "due": "soon"})
			return true
		}, nil, "UNSUPPORTED_FIELD"},
		{"color", issue, func(_ gitmsg.Workspace, ref string) bool {
			rawProposal(t, alice, "pm", ref, "Issue\n\nbody", map[string]string{"type": "issue", "state": "open", "color": "red"})
			return true
		}, nil, "UNSUPPORTED_FIELD"},
		{"milestone-color", ms, withField("pm", "milestone-color"), nil, "UNSUPPORTED_FIELD"},
		{"sprint-color", sp, withField("pm", "sprint-color"), nil, "UNSUPPORTED_FIELD"},
		{"release-color", rel, withField("release", "release-color"), nil, "UNSUPPORTED_FIELD"},
	}
	changes := map[string][]string{
		"issue root": {"parent", "root"}, "issue parent": {"parent", "root"}, "milestone title": {"subject"}, "sprint title": {"subject"},
		"pull request base": {"base", "base-tip"}, "pull request head": {"head", "head-tip"},
	}
	for _, tc := range cases {
		ref := tc.item()
		before := latestFields(t, ref)
		tick()
		if !tc.propose(gitmsg.ReadWorkspace(alice), ref) {
			t.Errorf("%s: the proposal failed", tc.name)
			continue
		}
		proposal := crossRepoProposal(t, ref)
		branch := protocol.ParseRef(ref).Branch
		tip := branchTip(t, bob, branch)
		tick()
		out := Accept(gitmsg.ReadWorkspace(bob), proposal)
		if tc.code != "" {
			if out.Success || out.Error.Code != tc.code || !strings.Contains(out.Error.Message, tc.name) {
				t.Errorf("%s: Accept = %+v, want %s that names the field", tc.name, out, tc.code)
			}
			if after := branchTip(t, bob, branch); after != tip {
				t.Errorf("%s: the refused accept wrote %s", tc.name, after)
			}
			continue
		}
		if !out.Success {
			t.Errorf("%s: Accept: %s (%s)", tc.name, out.Error.Message, out.Error.Code)
			continue
		}
		if !tc.holds(ref) {
			t.Errorf("%s: the reader does not show the proposed value after the accept", tc.name)
		}
		changed, ok := changes[tc.name]
		if !ok {
			words := strings.Fields(tc.name)
			changed = words[len(words)-1:]
		}
		after := latestFields(t, ref)
		names := maps.Clone(before)
		maps.Copy(names, after)
		for _, name := range slices.Sorted(maps.Keys(names)) {
			if !slices.Contains(changed, name) && before[name] != after[name] {
				t.Errorf("%s: the field %s is %q after the accept, want %q as before", tc.name, name, after[name], before[name])
			}
		}
	}
}

// TestAccept_clearedField checks that the accept clears each field that the proposal cleared, and refuses a cleared field that the item must have.
func TestAccept_clearedField(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	owner := func() gitmsg.Workspace { tick(); return gitmsg.ReadWorkspace(bob) }
	proposer := func() gitmsg.Workspace { tick(); return gitmsg.ReadWorkspace(alice) }
	accept := func(ref string) {
		t.Helper()
		proposal := crossRepoProposal(t, ref)
		tick()
		mustOK(t, "Accept", Accept(gitmsg.ReadWorkspace(bob), proposal))
	}
	due := day("2026-04-01")
	milestone := mustOK(t, "milestone", pm.CreateMilestone(owner(), "M", "", pm.CreateMilestoneOptions{Due: &due})).ID
	other := mustOK(t, "other issue", pm.CreateIssue(owner(), "Other", "", pm.CreateIssueOptions{})).ID
	issue := mustOK(t, "issue", pm.CreateIssue(owner(), "Issue", "", pm.CreateIssueOptions{
		Assignees: []string{"carol@test.com"}, Due: &due, Milestone: milestone, Related: []string{other},
		Labels: []pm.Label{{Scope: "kind", Value: "bug"}},
	})).ID
	none, noLabels, empty := []string{}, []pm.Label{}, ""
	mustOK(t, "issue proposal", pm.UpdateIssue(proposer(), issue, pm.UpdateIssueOptions{
		Assignees: &none, Due: &time.Time{}, Milestone: &empty, Related: &none, Labels: &noLabels,
	}))
	accept(issue)
	if got := mustOK(t, "GetIssue", pm.GetIssue(gitmsg.Workspace{}, issue)); len(got.Assignees)+len(got.Related)+len(got.Labels) != 0 || got.Due != nil || got.Milestone != nil {
		t.Errorf("issue after the accept = assignees %v due %v milestone %v related %v labels %v, want none", got.Assignees, got.Due, got.Milestone, got.Related, got.Labels)
	}
	mustOK(t, "milestone proposal", pm.UpdateMilestone(proposer(), milestone, pm.UpdateMilestoneOptions{Due: &time.Time{}}))
	accept(milestone)
	if got := mustOK(t, "GetMilestone", pm.GetMilestone(gitmsg.Workspace{}, milestone)); got.Due != nil {
		t.Errorf("milestone due after the accept = %v, want none", got.Due)
	}
	rel := mustOK(t, "release", release.CreateRelease(owner(), "Release", "", release.CreateReleaseOptions{
		Tag: "v1.0.0", Artifacts: []string{"a.tar.gz"}, Checksums: "SHA256SUMS", SignedBy: "key1", SBOM: "sbom.json", ArtifactURL: "https://example.invalid/r", Labels: []string{"lts"},
	})).ID
	mustOK(t, "release proposal", release.EditRelease(proposer(), rel, release.EditReleaseOptions{
		Artifacts: &none, Checksums: &empty, SignedBy: &empty, SBOM: &empty, ArtifactURL: &empty, Labels: &none,
	}))
	accept(rel)
	if got := mustOK(t, "GetSingleRelease", release.GetSingleRelease(gitmsg.Workspace{}, rel)); len(got.Artifacts)+len(got.Labels) != 0 || got.Checksums+got.SignedBy+got.SBOM+got.ArtifactURL != "" {
		t.Errorf("release after the accept = %+v, want no artifacts, checksums, signer, sbom, url or labels", got)
	}
	pr := mustOK(t, "pull request", review.CreatePR(owner(), "PR", "", review.CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true, Reviewers: []string{"carol@test.com"}, Labels: []string{"ready"}})).ID
	mustOK(t, "pull request proposal", review.UpdatePR(proposer(), pr, review.UpdatePROptions{Reviewers: &none, Labels: &none}))
	accept(pr)
	if got := mustOK(t, "GetPR", review.GetPR(gitmsg.Workspace{}, pr)); len(got.Reviewers)+len(got.Labels) != 0 {
		t.Errorf("pull request after the accept = reviewers %v labels %v, want none", got.Reviewers, got.Labels)
	}
	sprint := mustOK(t, "sprint", pm.CreateSprint(owner(), "Sprint", "", pm.CreateSprintOptions{Start: day("2026-02-02"), End: day("2026-02-16")})).ID
	tick()
	rawProposal(t, alice, "pm", sprint, "Sprint", map[string]string{"type": "sprint", "state": "planned", "end": "2026-02-16"})
	proposal := crossRepoProposal(t, sprint)
	tip := branchTip(t, bob, pm.PMBranch)
	tick()
	if out := Accept(gitmsg.ReadWorkspace(bob), proposal); out.Success || out.Error.Code != "UNSUPPORTED_FIELD" || !strings.Contains(out.Error.Message, "start") {
		t.Errorf("Accept of a cleared sprint start = %+v, want UNSUPPORTED_FIELD that names start", out)
	}
	if after := branchTip(t, bob, pm.PMBranch); after != tip {
		t.Errorf("the refused accept wrote %s", after)
	}
}

// TestAccept_inheritedReferences checks that a reference, or an element of a list of references, with the text of the baseline is no change: the relative closes and depends-on of a proposal of the writer, and the relative fields of a proposal of an older writer, keep the repository of the owner.
func TestAccept_inheritedReferences(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	owner := func() gitmsg.Workspace { tick(); return gitmsg.ReadWorkspace(bob) }
	accept := func(ref string) {
		t.Helper()
		proposal := crossRepoProposal(t, ref)
		tick()
		mustOK(t, "Accept", Accept(gitmsg.ReadWorkspace(bob), proposal))
	}
	issue := mustOK(t, "issue", pm.CreateIssue(owner(), "Top", "", pm.CreateIssueOptions{})).ID
	milestone := mustOK(t, "milestone", pm.CreateMilestone(owner(), "M", "", pm.CreateMilestoneOptions{})).ID
	second := mustOK(t, "second issue", pm.CreateIssue(owner(), "Second", "", pm.CreateIssueOptions{})).ID
	other := mustOK(t, "other", review.CreatePR(owner(), "Other", "", review.CreatePROptions{Base: "main", Head: "other", AllowUnpublishedHead: true})).ID
	newPR := func() string {
		return mustOK(t, "pull request", review.CreatePR(owner(), "PR", "", review.CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true, Closes: []string{issue}, DependsOn: []string{other}})).ID
	}
	pr := newPR()
	before := mustOK(t, "GetPR", review.GetPR(gitmsg.Workspace{}, pr))
	title := "New"
	tick()
	mustOK(t, "proposal", review.UpdatePR(gitmsg.ReadWorkspace(alice), pr, review.UpdatePROptions{Subject: &title}))
	accept(pr)
	got := mustOK(t, "GetPR", review.GetPR(gitmsg.Workspace{}, pr))
	if got.Subject != "New" || !slices.Equal(got.Closes, before.Closes) || !slices.Equal(got.DependsOn, before.DependsOn) {
		t.Errorf("writer proposal: subject %q closes %v depends-on %v, want New, %v and %v", got.Subject, got.Closes, got.DependsOn, before.Closes, before.DependsOn)
	}
	pr = newPR()
	stored := latestFields(t, pr)
	tick()
	rawProposal(t, alice, "review", pr, "Old form", map[string]string{"type": "pull-request", "state": "open", "base": stored["base"], "base-tip": stored["base-tip"], "head": stored["head"], "closes": stored["closes"], "depends-on": stored["depends-on"]})
	accept(pr)
	if after := latestFields(t, pr); after["subject"] != "Old form" || after["base"] != stored["base"] || after["head"] != stored["head"] || after["closes"] != stored["closes"] || after["depends-on"] != stored["depends-on"] {
		t.Errorf("older proposal: the pull request after the accept = %v, want the subject Old form and the references of %v", after, stored)
	}
	item := mustOK(t, "issue", pm.CreateIssue(owner(), "Issue", "", pm.CreateIssueOptions{Milestone: milestone, Blocks: []string{issue}})).ID
	stored = latestFields(t, item)
	tick()
	rawProposal(t, alice, "pm", item, "Older issue", map[string]string{"type": "issue", "state": "open", "milestone": stored["milestone"], "blocks": stored["blocks"] + "," + second})
	accept(item)
	after := latestFields(t, item)
	if after["subject"] != "Older issue" || after["milestone"] != stored["milestone"] || !strings.HasPrefix(after["blocks"], stored["blocks"]+",") {
		t.Errorf("older issue proposal: %v, want the subject Older issue, the milestone %s and the blocks %s with one more", after, stored["milestone"], stored["blocks"])
	}
}

// TestAccept_writesOnlyWhatIsLeft checks that a field that the accept cannot apply is no refusal when the current version has the proposed value: the owner closed the pull request, so the title of the proposal applies.
func TestAccept_writesOnlyWhatIsLeft(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	tick()
	pr := mustOK(t, "pull request", review.CreatePR(gitmsg.ReadWorkspace(bob), "PR", "", review.CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true})).ID
	closed, title := review.PRStateClosed, "New"
	tick()
	mustOK(t, "proposal", review.UpdatePR(gitmsg.ReadWorkspace(alice), pr, review.UpdatePROptions{State: &closed, Subject: &title}))
	proposal := crossRepoProposal(t, pr)
	tick()
	mustOK(t, "ClosePR", review.ClosePR(gitmsg.ReadWorkspace(bob), pr))
	tick()
	mustOK(t, "Accept", Accept(gitmsg.ReadWorkspace(bob), proposal))
	if got := mustOK(t, "GetPR", review.GetPR(gitmsg.Workspace{}, pr)); got.Subject != "New" || got.State != review.PRStateClosed {
		t.Errorf("after the accept: subject %q state %q, want New and closed", got.Subject, got.State)
	}
}

// TestAccept_carriesAStoredLinkToARetractedIssue accepts a proposal that adds a link to an issue whose stored link names an issue that the owner retracted: the stored link is carried with no lookup.
func TestAccept_carriesAStoredLinkToARetractedIssue(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	tick()
	b := mustOK(t, "B", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "B", "", pm.CreateIssueOptions{}))
	tick()
	a := mustOK(t, "A", pm.CreateIssue(gitmsg.ReadWorkspace(bob), "A", "", pm.CreateIssueOptions{Blocks: []string{b.ID}}))
	tick()
	mustOK(t, "retract B", pm.RetractIssue(gitmsg.ReadWorkspace(bob), b.ID))
	tick()
	c := mustOK(t, "C", pm.CreateIssue(gitmsg.ReadWorkspace(alice), "C", "", pm.CreateIssueOptions{}))
	tick()
	rawProposal(t, alice, "pm", a.ID, "A", map[string]string{"type": "issue", "state": "open", "blocks": b.ID + "," + c.ID})
	proposal := crossRepoProposal(t, a.ID)
	tick()
	if res := Accept(gitmsg.ReadWorkspace(bob), proposal); !res.Success {
		t.Fatalf("Accept = %s (%s), want the link of the proposal added", res.Error.Message, res.Error.Code)
	}
	if blocks := latestFields(t, a.ID)["blocks"]; !strings.Contains(blocks, protocol.RefHash(b.ID)) || !strings.Contains(blocks, protocol.RefHash(c.ID)) {
		t.Errorf("blocks after the accept = %q, want the stored link and the new one", blocks)
	}
}

// TestAccept_newReferenceThatNamesNoItem checks that a reference that a proposal adds with the URL of the workspace and that names no item of the type of its field is refused by the writer with NOT_FOUND and the field, with no write and the proposal still pending; a real item is accepted, and a relative reference, which names the repository of the proposer, is written with no lookup.
func TestAccept_newReferenceThatNamesNoItem(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	tick := clock(t)
	owner := func() gitmsg.Workspace { tick(); return gitmsg.ReadWorkspace(bob) }
	workspace := owner().RepoURL
	milestone := mustOK(t, "milestone", pm.CreateMilestone(owner(), "M", "", pm.CreateMilestoneOptions{})).ID
	propose := func(field, value string) (string, string) {
		t.Helper()
		issue := mustOK(t, "issue", pm.CreateIssue(owner(), "Issue", "", pm.CreateIssueOptions{})).ID
		tick()
		rawProposal(t, alice, "pm", issue, "Issue", map[string]string{"type": "issue", "state": "open", field: value})
		return issue, crossRepoProposal(t, issue)
	}
	absent := protocol.CreateRef(protocol.RefTypeCommit, "0123456789ab", workspace, "gitmsg/pm")
	for _, field := range []string{"milestone", "parent", "blocks"} {
		_, proposal := propose(field, absent)
		before := branchTip(t, bob, "gitmsg/pm")
		tick()
		res := Accept(gitmsg.ReadWorkspace(bob), proposal)
		want := map[string]string{"milestone": "NOT_FOUND", "parent": "INVALID_PARENT", "blocks": "NOT_FOUND"}[field]
		if res.Success || res.Error.Code != want || !strings.Contains(res.Error.Message, field) {
			t.Errorf("Accept of a new %s that names no item = %+v, want NOT_FOUND that names the field", field, res.Error)
		}
		if after := branchTip(t, bob, "gitmsg/pm"); after != before {
			t.Errorf("the refused accept of %s wrote %s", field, after)
		}
		if n := markerRows(t, "core_edit_acceptances", proposal); n != 0 {
			t.Errorf("the refused accept of %s recorded %d acceptances, want the proposal pending", field, n)
		}
	}
	issue, proposal := propose("milestone", milestone)
	tick()
	mustOK(t, "Accept of a real milestone", Accept(gitmsg.ReadWorkspace(bob), proposal))
	if got := latestFields(t, issue)["milestone"]; hashOf(got) != hashOf(milestone) {
		t.Errorf("milestone after the accept = %q, want %s", got, milestone)
	}
	issue, proposal = propose("milestone", "#commit:0123456789ab@gitmsg/pm")
	tick()
	mustOK(t, "Accept of a relative milestone", Accept(gitmsg.ReadWorkspace(bob), proposal))
	if key, _ := resolve.RefKey(latestFields(t, issue)["milestone"], workspace); key.RepoURL != gitmsg.ReadWorkspace(alice).RepoURL || key.Hash != "0123456789ab" {
		t.Errorf("relative milestone after the accept = %+v, want the hash in the repository of the proposer", key)
	}
}
