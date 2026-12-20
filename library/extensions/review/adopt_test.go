// adopt_test.go - Tests for adopting a registered fork's pull request (GITMSG.md 1.5)
package review

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// registeredForkPR opens a pull request from a fork the upstream registers, returning the upstream workdir and the pull request.
func registeredForkPR(t *testing.T, register bool) (string, PullRequest) {
	t.Helper()
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "the body", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if register {
		if err := gitmsg.AddFork(alice, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
	}
	return alice, created.Data
}

// adoptionCount counts the copies on the upstream's review branch that adopt a pull request.
func adoptionCount(t *testing.T, workdir string) int {
	t.Helper()
	out, err := git.ExecGit(workdir, []string{"log", ReviewBranch, "--format=%B"})
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	n := 0
	for _, line := range strings.Split(out.Stdout, "\n") {
		if strings.HasPrefix(line, "GitMsg: ") && strings.Contains(line, `adopts="`) {
			n++
		}
	}
	return n
}

// TestUpdatePR_AdoptsForkPR asserts the first change to a registered fork's pull request adopts it and lands on the copy.
func TestUpdatePR_AdoptsForkPR(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	labels := []string{"kind/bug"}
	res := UpdatePR(gitmsg.ReadWorkspace(alice), pr.ID, UpdatePROptions{Labels: &labels})
	if !res.Success {
		t.Fatalf("UpdatePR: %s", res.Error.Message)
	}
	if res.Data.Repository != gitmsg.ReadWorkspace(alice).RepoURL || len(res.Data.Labels) != 1 {
		t.Errorf("result = %s with labels %v, want the copy with its label in the upstream", res.Data.Repository, res.Data.Labels)
	}
	if res.Data.Author.Name != "bob" || res.Data.Adopter == nil {
		t.Errorf("copy author = %+v adopter = %+v, want bob and the adopter", res.Data.Author, res.Data.Adopter)
	}
	if n := adoptionCount(t, alice); n != 1 {
		t.Errorf("adopting copies = %d, want 1", n)
	}
}

// TestClosePR_ReusesAdoptedCopy asserts a close after an adoption, by either ref, reuses the copy and writes no second one.
func TestClosePR_ReusesAdoptedCopy(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	adopted := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !adopted.Success {
		t.Fatalf("AdoptPR: %s", adopted.Error.Message)
	}
	closed := ClosePR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !closed.Success || closed.Data.State != PRStateClosed || protocol.ParseRef(closed.Data.ID).Value != protocol.ParseRef(adopted.Data.ID).Value {
		t.Fatalf("ClosePR = %+v, %+v, want the adopted copy closed", closed.Data, closed.Error)
	}
	if again := ClosePR(gitmsg.ReadWorkspace(alice), pr.ID); again.Success {
		t.Error("a second close by the fork ref must see the closed copy and refuse")
	}
	if n := adoptionCount(t, alice); n != 1 {
		t.Errorf("adopting copies = %d, want 1", n)
	}
}

// TestAdoptPR asserts adopting writes an unchanged copy once, and a second call returns it.
func TestAdoptPR(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	first := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !first.Success || first.Data.Repository != gitmsg.ReadWorkspace(alice).RepoURL || first.Data.State != PRStateOpen || first.Data.Subject != pr.Subject {
		t.Fatalf("AdoptPR = %+v, %+v, want an unchanged open copy in the upstream", first.Data, first.Error)
	}
	if again := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID); !again.Success || again.Data.ID != first.Data.ID {
		t.Errorf("a second adoption returned %+v, want the first copy %s", again.Data, first.Data.ID)
	}
	if n := adoptionCount(t, alice); n != 1 {
		t.Errorf("adopting copies = %d, want 1", n)
	}
}

// TestAdoptPR_storedValueWithALineBreak asserts that an adoption, an edit, a close and a merge of a fork pull request whose stored labels hold a carriage return refuse with INVALID_ARGUMENT and write no commit.
func TestAdoptPR_storedValueWithALineBreak(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	bws := gitmsg.ReadWorkspace(bob)
	branch := ReviewBranch
	hash, err := git.CreateCommitOnBranch(bob, git.BranchCommit{Branch: branch, Message: "Fix\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"" + upstreamURL + "#branch:main\"; head=\"feature\"; labels=\"kind/a\rb\"; v=\"0.1.0\"", Signing: git.Unsigned})
	if err != nil {
		t.Fatal(err)
	}
	if err := cacheReviewFromCommit(bws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: bws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatal(err)
	}
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatal(err)
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, hash[:12], bws.RepoURL, branch)
	ws := gitmsg.ReadWorkspace(alice)
	tip, _ := git.ReadRef(alice, ReviewBranch)
	labels := []string{"kind/x"}
	for name, res := range map[string]Result[PullRequest]{
		"AdoptPR":  AdoptPR(ws, ref),
		"UpdatePR": UpdatePR(ws, ref, UpdatePROptions{Labels: &labels}),
		"ClosePR":  ClosePR(ws, ref),
		"MergePR":  MergePR(ws, ref, ""),
	} {
		if res.Success || res.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(res.Error.Message, "field labels") {
			t.Errorf("%s = %+v, want INVALID_ARGUMENT that names the field", name, res.Error)
		}
	}
	if after, _ := git.ReadRef(alice, ReviewBranch); after != tip {
		t.Errorf("a refused writer moved the review branch from %q to %q", tip, after)
	}
}

// TestAdoptPR_Refusals asserts adoption refuses an unregistered fork and a workspace pull request, and a draft change stays the author's.
func TestAdoptPR_Refusals(t *testing.T) {
	alice, pr := registeredForkPR(t, false)
	if res := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID); res.Success || res.Error.Code != "NOT_A_FORK" {
		t.Errorf("adopting an unregistered fork's pull request = %+v, want NOT_A_FORK", res.Error)
	}
	labels := []string{"kind/bug"}
	if res := UpdatePR(gitmsg.ReadWorkspace(alice), pr.ID, UpdatePROptions{Labels: &labels}); !res.Success || res.Data.Repository == gitmsg.ReadWorkspace(alice).RepoURL {
		t.Errorf("a change to an unregistered fork's pull request must stay a proposal, got %+v, %+v", res.Data, res.Error)
	}
	if n := adoptionCount(t, alice); n != 0 {
		t.Errorf("adopting copies = %d, want 0", n)
	}
	if err := gitmsg.AddFork(alice, string(pr.Repository)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	if res := MarkReady(gitmsg.ReadWorkspace(alice), pr.ID); res.Success || res.Error.Code != "INVALID_TARGET" {
		t.Errorf("marking a fork's pull request ready = %+v, want INVALID_TARGET", res.Error)
	}
	own := CreatePR(gitmsg.ReadWorkspace(alice), "Own change", "", CreatePROptions{Base: "main", Head: "main"})
	if !own.Success {
		t.Fatalf("CreatePR: %s", own.Error.Message)
	}
	if res := AdoptPR(gitmsg.ReadWorkspace(alice), own.Data.ID); res.Success || res.Error.Code != "NOT_FOREIGN" {
		t.Errorf("adopting a workspace pull request = %+v, want NOT_FOREIGN", res.Error)
	}
}

// TestAdoptPR_KeepsState asserts the copy carries the original's draft flag, labels and closed state.
func TestAdoptPR_KeepsState(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	draft := CreatePR(gitmsg.ReadWorkspace(bob), "Work in progress", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", Draft: true, Labels: []string{"kind/bug"}})
	if !draft.Success {
		t.Fatalf("CreatePR: %s", draft.Error.Message)
	}
	copied := AdoptPR(gitmsg.ReadWorkspace(alice), draft.Data.ID)
	if !copied.Success || !copied.Data.IsDraft || len(copied.Data.Labels) != 1 {
		t.Errorf("adopted draft = %+v, %+v, want a draft copy keeping its label", copied.Data, copied.Error)
	}
	withdrawn := CreatePR(gitmsg.ReadWorkspace(bob), "Withdrawn", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	closed := PRStateClosed
	if res := UpdatePR(gitmsg.ReadWorkspace(bob), withdrawn.Data.ID, UpdatePROptions{State: &closed}); !res.Success {
		t.Fatalf("UpdatePR by its author: %s", res.Error.Message)
	}
	if res := AdoptPR(gitmsg.ReadWorkspace(alice), withdrawn.Data.ID); !res.Success || res.Data.State != PRStateClosed {
		t.Errorf("adopted closed pull request = %+v, %+v, want a closed copy", res.Data, res.Error)
	}
}

// TestUpdatePRTips_ChecksAdoptedCopy asserts a tips update by the fork ref sees the closed copy and refuses.
func TestUpdatePRTips_ChecksAdoptedCopy(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	if res := ClosePR(gitmsg.ReadWorkspace(alice), pr.ID); !res.Success {
		t.Fatalf("ClosePR: %s", res.Error.Message)
	}
	if res := UpdatePRTips(gitmsg.ReadWorkspace(alice), pr.ID); res.Success || res.Error.Code != "INVALID_STATE" {
		t.Errorf("UpdatePRTips on an adopted, closed pull request = %+v, want INVALID_STATE", res.Error)
	}
}

// TestGetReviewSummary_CountsAdoptedOriginal asserts an approval given on the fork original counts for the copy.
func TestGetReviewSummary_CountsAdoptedOriginal(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	if res := CreateFeedback(gitmsg.ReadWorkspace(alice), "Looks good", CreateFeedbackOptions{PullRequest: pr.ID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback: %s", res.Error.Message)
	}
	copied := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !copied.Success {
		t.Fatalf("AdoptPR: %s", copied.Error.Message)
	}
	ref := protocol.ParseRef(copied.Data.ID)
	if got := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: copied.Data.Repository, Hash: ref.Value}, nil); got.Approved != 1 {
		t.Errorf("copy approvals = %d, want the original's 1", got.Approved)
	}
}

// TestGetDependents_CollapsesAdopted asserts a dependent pull request and its adopted copy are found once.
func TestGetDependents_CollapsesAdopted(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	first := CreatePR(gitmsg.ReadWorkspace(bob), "First", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
	second := CreatePR(gitmsg.ReadWorkspace(bob), "Second", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature", DependsOn: []string{first.Data.ID}})
	if !first.Success || !second.Success {
		t.Fatalf("CreatePR: %+v %+v", first.Error, second.Error)
	}
	copied := AdoptPR(gitmsg.ReadWorkspace(alice), second.Data.ID)
	if !copied.Success {
		t.Fatalf("AdoptPR: %s", copied.Error.Message)
	}
	deps := getDependents(protocol.CommitKey{RepoURL: first.Data.Repository, Hash: protocol.ParseRef(first.Data.ID).Value})
	if len(deps) != 1 || deps[0].ID != copied.Data.ID {
		t.Errorf("dependents = %d (%v), want the copy alone", len(deps), deps)
	}
}

// adoptedWithApproval adopts a registered fork's pull request after an approval on the original, returning the reference of the copy.
func adoptedWithApproval(t *testing.T) protocol.ParsedRef {
	t.Helper()
	alice, pr := registeredForkPR(t, true)
	if res := CreateFeedback(gitmsg.ReadWorkspace(alice), "Looks good", CreateFeedbackOptions{PullRequest: pr.ID, ReviewState: ReviewStateApproved}); !res.Success {
		t.Fatalf("CreateFeedback: %s", res.Error.Message)
	}
	copied := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !copied.Success {
		t.Fatalf("AdoptPR: %s", copied.Error.Message)
	}
	return protocol.ParseRef(copied.Data.ID)
}

// TestGetFeedbackForPR_adoptedCountsForTheCopy asserts the feedback of an adopted original counts for the copy.
func TestGetFeedbackForPR_adoptedCountsForTheCopy(t *testing.T) {
	ref := adoptedWithApproval(t)
	res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value})
	if !res.Success || len(res.Data) != 1 || res.Data[0].ReviewState != ReviewStateApproved {
		t.Errorf("GetFeedbackForPR = %+v, %+v, want the approval of the original", res.Data, res.Error)
	}
}

// TestBatchSummary_equalsDetail asserts the list and the detail summary are equal for an adopted pull request, for a stale feedback, and for the feedback of a registered fork and of a followed repository, where the version-aware reviews agree.
func TestBatchSummary_equalsDetail(t *testing.T) {
	ref := adoptedWithApproval(t)
	detail := GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value}, nil)
	batch := GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value}}})[ref.Value]
	if detail.Approved != 1 || batch != detail {
		t.Errorf("adopted: detail = %+v, batch = %+v, want one approval in each", detail, batch)
	}
	const staleRepo, prHash = "https://github.com/test/stale-feedback", "5fb0aa000001"
	insertReviewTestCommit(t, staleRepo, prHash)
	InsertReviewItem(ReviewItem{RepoURL: staleRepo, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	ts := time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC)
	insertTestVerdict(t, staleRepo, prHash, "5fb0aa000002", "alice@t.com", "approved", ts)
	insertTestVerdict(t, staleRepo, prHash, "5fb0aa000003", "bob@t.com", "changes-requested", ts)
	markStale(t, staleRepo, "5fb0aa000003", reviewTestBranch)
	detail = GetReviewSummary(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: staleRepo, Hash: prHash}, nil)
	batch = GetBatchReviewSummaries(gitmsg.Workspace{}, []PRKey{{CommitKey: protocol.CommitKey{RepoURL: staleRepo, Hash: prHash}}})[prHash]
	if detail.Approved != 1 || detail.ChangesRequested != 0 || batch != detail {
		t.Errorf("stale: detail = %+v, batch = %+v, want one approval and no change request in each", detail, batch)
	}
	const forkURL, followedURL, trustPR = "https://github.com/test/trust-fork", "https://github.com/test/trust-followed", "5fb0bb000001"
	dir := initTestRepo(t)
	homeURL := gitmsg.ReadWorkspace(dir).RepoURL
	if err := gitmsg.AddFork(dir, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	trusted := gitmsg.WorkspaceAndForks(gitmsg.ReadWorkspace(dir))
	insertReviewTestCommit(t, string(homeURL), trustPR)
	InsertReviewItem(ReviewItem{RepoURL: homeURL, Hash: trustPR, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	insertTestVerdict(t, forkURL, trustPR, "5fb0bb000002", "alice@t.com", "approved", ts)
	insertTestVerdict(t, followedURL, trustPR, "5fb0bb000003", "mallory@t.com", "changes-requested", ts)
	detail = GetReviewSummary(gitmsg.ReadWorkspace(dir), protocol.CommitKey{RepoURL: homeURL, Hash: trustPR}, nil)
	batch = GetBatchReviewSummaries(gitmsg.ReadWorkspace(dir), []PRKey{{CommitKey: protocol.CommitKey{RepoURL: homeURL, Hash: trustPR}}})[trustPR]
	if want := (ReviewSummary{Approved: 1, IsApproved: true}); detail != want || batch != detail {
		t.Errorf("trusted %v: detail = %+v, batch = %+v, want %+v", trusted, detail, batch, want)
	}
	reviews := GetVersionAwareReviews(gitmsg.ReadWorkspace(dir), string(homeURL+"#commit:"+trustPR+"@"+reviewTestBranch))
	if !reviews.Success || len(reviews.Data) != 1 || reviews.Data[0].ReviewerEmail != "alice@t.com" || reviews.Data[0].State != ReviewStateApproved {
		t.Errorf("GetVersionAwareReviews() = %+v, %+v, want the approval of the registered fork alone", reviews.Data, reviews.Error)
	}
}

// TestBatchSummary_trustedForkCases asserts that the list and the detail summary are equal and count a verdict only with the fork in the trusted set: a feedback in the registered fork on the original of an adopted copy, and a feedback of the workspace on a pull request in the registered fork.
func TestBatchSummary_trustedForkCases(t *testing.T) {
	alice, pr := registeredForkPR(t, true)
	homeURL, forkURL, orig := gitmsg.ReadWorkspace(alice).RepoURL, pr.Repository, protocol.ParseRef(pr.ID)
	insertKeyFeedback(t, string(forkURL), string(forkURL), orig.Value, "5fb0cc000001", "bob@test.com", "approved")
	copied := AdoptPR(gitmsg.ReadWorkspace(alice), pr.ID)
	if !copied.Success {
		t.Fatalf("AdoptPR: %s", copied.Error.Message)
	}
	copyRef := protocol.ParseRef(copied.Data.ID)
	const forkPR = "5fb0cc000011"
	insertReviewTestCommit(t, string(forkURL), forkPR)
	InsertReviewItem(ReviewItem{RepoURL: forkURL, Hash: forkPR, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	insertKeyFeedback(t, string(homeURL), string(forkURL), forkPR, "5fb0cc000012", "alice@test.com", "approved")
	for _, c := range []struct {
		name string
		key  PRKey
	}{{"the fork feedback on the original of a copy", PRKey{CommitKey: protocol.CommitKey{RepoURL: copyRef.Repository, Hash: copyRef.Value}}}, {"the workspace feedback on a pull request in the fork", PRKey{CommitKey: protocol.CommitKey{RepoURL: forkURL, Hash: forkPR}}}} {
		for _, trusted := range [][]protocol.RepoID{gitmsg.WorkspaceAndForks(gitmsg.ReadWorkspace(alice)), {homeURL}, nil} {
			want := 0
			if len(trusted) == 2 {
				want = 1
			}
			detail := GetReviewSummary(trustedWorkspace(trusted), c.key.CommitKey, nil)
			batch := GetBatchReviewSummaries(trustedWorkspace(trusted), []PRKey{c.key})[c.key.Hash]
			if detail.Approved != want || batch != detail {
				t.Errorf("%s, trusted %v: detail = %+v, batch = %+v, want %d approvals in each", c.name, trusted, detail, batch, want)
			}
		}
	}
}

// TestBatchSummary_twoOriginalsWithOneHash asserts that the list summary gives a feedback to the copy whose original it names by repository, when two copies adopt originals with one hash from two forks.
func TestBatchSummary_twoOriginalsWithOneHash(t *testing.T) {
	setupTestDB(t)
	const workspace, forkA, forkB, original = "https://github.com/test/home", "https://github.com/test/fork-a", "https://github.com/test/fork-b", "0f0000000001"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for copyHash, fork := range map[string]string{"c0a000000001": forkA, "c0b000000001": forkB} {
		message := testutil.Must(protocol.FormatMessage("Copy", protocol.Header{Ext: "review", V: "0.1.0", Fields: map[string]string{"type": "pull-request", "state": "open", "adopts": fork + "#commit:" + original + "@gitmsg/review"}}, nil))
		if err := cache.InsertCommits([]cache.Commit{{Hash: copyHash, RepoURL: workspace, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@t.com", Message: message, Timestamp: ts}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{RepoURL: workspace, Hash: copyHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	}
	insertTestVerdict(t, workspace, original, "fb0000000009", "bob@t.com", "approved", ts)
	cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE review_items SET pull_request_repo_url = ? WHERE hash = 'fb0000000009'`, forkB)
		return err
	})
	keys := []PRKey{{CommitKey: protocol.CommitKey{RepoURL: workspace, Hash: "c0a000000001"}}, {CommitKey: protocol.CommitKey{RepoURL: workspace, Hash: "c0b000000001"}}}
	batch := GetBatchReviewSummaries(gitmsg.Workspace{}, keys)
	for _, k := range keys {
		if detail := GetReviewSummary(gitmsg.Workspace{}, k.CommitKey, nil); batch[k.Hash] != detail {
			t.Errorf("copy %s: batch = %+v, detail = %+v, want them equal", k.Hash, batch[k.Hash], detail)
		}
	}
	if batch["c0a000000001"].Approved != 0 || batch["c0b000000001"].Approved != 1 {
		t.Errorf("batch = %+v, want the approval for the copy of the fork it names alone", batch)
	}
}
