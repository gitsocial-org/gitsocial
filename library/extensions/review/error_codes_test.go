// error_codes_test.go - Error codes the PR merge, stack, version and suggestion paths return at the Result boundary
package review

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// writeRawPR writes and caches a pull request message as given, such as one of an older writer with no base, and returns its hash.
func writeRawPR(t *testing.T, dir, subject string, opts CreatePROptions) string {
	t.Helper()
	ws := gitmsg.ReadWorkspace(dir)
	branch := ReviewBranch
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: testutil.Must(buildPRContentWithState(subject, "", opts, "", PRStateOpen, nil)), Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("write the pull request: %v", err)
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatalf("cache the pull request: %v", err)
	}
	return hash
}

// initConflictingPRRepo builds a repo whose `conflict-head` branch and `main` change the same line.
func initConflictingPRRepo(t *testing.T) string {
	t.Helper()
	dir := initTestRepo(t)
	commitFile(t, dir, "shared.txt", "base\n", "shared base")
	publish(t, dir, "main")
	git.ExecGit(dir, []string{"checkout", "-b", "conflict-head"})
	commitFile(t, dir, "shared.txt", "head side\n", "head rewrites the line")
	publish(t, dir, "conflict-head")
	git.ExecGit(dir, []string{"checkout", "main"})
	commitFile(t, dir, "shared.txt", "trunk side\n", "trunk rewrites the line")
	publish(t, dir, "main")
	return dir
}

// TestMergePR_draft asserts DRAFT_PR when the pull request is still a draft.
func TestMergePR_draft(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Draft work", "", CreatePROptions{Base: "main", Head: "feature", Draft: true})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
	if res.Success || res.Error.Code != "DRAFT_PR" {
		t.Errorf("MergePR() on a draft = %+v, want DRAFT_PR", res)
	}
	if pr := GetPR(gitmsg.Workspace{}, created.Data.ID); pr.Success && pr.Data.State == PRStateMerged {
		t.Error("draft PR was flipped to merged")
	}
}

// TestMergePR_unmergedDependency asserts UNMET_DEPENDENCY when a depends-on target is still open.
func TestMergePR_unmergedDependency(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	dependency := CreatePR(gitmsg.ReadWorkspace(dir), "Lower PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if !dependency.Success {
		t.Fatalf("CreatePR(dependency) failed: %s", dependency.Error.Message)
	}
	dependent := CreatePR(gitmsg.ReadWorkspace(dir), "Upper PR", "", CreatePROptions{
		Base: "main", Head: "feature", DependsOn: []string{dependency.Data.ID},
	})
	if !dependent.Success {
		t.Fatalf("CreatePR(dependent) failed: %s", dependent.Error.Message)
	}
	res := MergePR(gitmsg.ReadWorkspace(dir), dependent.Data.ID, MergeStrategyFF)
	if res.Success || res.Error.Code != "UNMET_DEPENDENCY" {
		t.Errorf("MergePR() above an open dependency = %+v, want UNMET_DEPENDENCY", res)
	}
}

// TestMergePR_incompleteMergeRecord asserts MERGE_INCOMPLETE where merge-base or merge-head cannot be recorded.
func TestMergePR_incompleteMergeRecord(t *testing.T) {
	setupTestDB(t)

	t.Run("base is not a branch ref", func(t *testing.T) {
		dir := initTestRepo(t)
		res := MergePR(gitmsg.ReadWorkspace(dir), writeRawPR(t, dir, "No base", CreatePROptions{Head: "#branch:feature"}), MergeStrategyFF)
		if res.Success || res.Error.Code != "MERGE_INCOMPLETE" {
			t.Errorf("MergePR() without a base branch = %+v, want MERGE_INCOMPLETE", res)
		}
	})

	t.Run("state=merged edit carries no merge-base", func(t *testing.T) {
		dir := initTestRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Direct edit", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR() failed: %s", created.Error.Message)
		}
		merged := PRStateMerged
		res := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{State: &merged})
		if res.Success || res.Error.Code != "MERGE_INCOMPLETE" {
			t.Errorf("UpdatePR() to merged without merge-base = %+v, want MERGE_INCOMPLETE", res)
		}
	})
}

// TestMergePR_missingBaseBranch asserts BASE_NOT_FOUND when the base branch is gone locally.
func TestMergePR_missingBaseBranch(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Onto a ghost", "", CreatePROptions{Base: "no-such-base", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
	if res.Success || res.Error.Code != "BASE_NOT_FOUND" {
		t.Errorf("MergePR() onto a missing base = %+v, want BASE_NOT_FOUND", res)
	}
}

// TestMergePR_conflictingBranches asserts MERGE_FAILED when the merge itself conflicts.
func TestMergePR_conflictingBranches(t *testing.T) {
	setupTestDB(t)
	dir := initConflictingPRRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Conflicting work", "", CreatePROptions{Base: "main", Head: "conflict-head"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	mainTip, err := git.ReadRef(dir, "main")
	if err != nil {
		t.Fatalf("read main: %v", err)
	}
	res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
	if res.Success || res.Error.Code != "MERGE_FAILED" {
		t.Errorf("MergePR() over a conflict = %+v, want MERGE_FAILED", res)
	}
	if got, _ := git.ReadRef(dir, "main"); got != mainTip {
		t.Errorf("main = %s after the failed merge, want it untouched at %s", got, mainTip)
	}
}

// TestMarkReady_notDraft asserts NOT_DRAFT when the pull request is already ready.
func TestMarkReady_notDraft(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Ready already", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := MarkReady(gitmsg.ReadWorkspace(dir), created.Data.ID)
	if res.Success || res.Error.Code != "NOT_DRAFT" {
		t.Errorf("MarkReady() on a ready PR = %+v, want NOT_DRAFT", res)
	}
}

// TestConvertToDraft_alreadyDraft asserts ALREADY_DRAFT when the pull request is a draft.
func TestConvertToDraft_alreadyDraft(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Draft already", "", CreatePROptions{Base: "main", Head: "feature", Draft: true})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := ConvertToDraft(gitmsg.ReadWorkspace(dir), created.Data.ID)
	if res.Success || res.Error.Code != "ALREADY_DRAFT" {
		t.Errorf("ConvertToDraft() on a draft = %+v, want ALREADY_DRAFT", res)
	}
}

// TestUpdatePRTips_deletedBase asserts BASE_UNRESOLVED when the base branch no longer resolves.
func TestUpdatePRTips_deletedBase(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	if _, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "doomed-base", Message: "doomed base branch", Signing: git.Unsigned}); err != nil {
		t.Fatalf("CreateCommitOnBranch: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(dir), "Onto a doomed base", "", CreatePROptions{Base: "doomed-base", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	if _, err := git.ExecGit(dir, []string{"update-ref", "-d", "refs/heads/doomed-base"}); err != nil {
		t.Fatalf("update-ref -d: %v", err)
	}
	res := UpdatePRTips(gitmsg.ReadWorkspace(dir), created.Data.ID)
	if res.Success || res.Error.Code != "BASE_UNRESOLVED" {
		t.Errorf("UpdatePRTips() with a deleted base = %+v, want BASE_UNRESOLVED", res)
	}
}

// TestSyncPRBranch_unsetRefs asserts INVALID_REFS when the pull request has no base branch.
func TestSyncPRBranch_unsetRefs(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	res := SyncPRBranch(gitmsg.ReadWorkspace(dir), writeRawPR(t, dir, "No base to sync from", CreatePROptions{Head: "#branch:feature"}), "rebase")
	if res.Success || res.Error.Code != "INVALID_REFS" {
		t.Errorf("SyncPRBranch() without a base = %+v, want INVALID_REFS", res)
	}
}

// TestSyncPRBranch_conflictingBranches asserts SYNC_FAILED when the sync itself conflicts.
func TestSyncPRBranch_conflictingBranches(t *testing.T) {
	setupTestDB(t)
	dir := initConflictingPRRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Conflicting work", "", CreatePROptions{Base: "main", Head: "conflict-head"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	headTip, err := git.ReadRef(dir, "conflict-head")
	if err != nil {
		t.Fatalf("read conflict-head: %v", err)
	}
	res := SyncPRBranch(gitmsg.ReadWorkspace(dir), created.Data.ID, "rebase")
	if res.Success || res.Error.Code != "SYNC_FAILED" {
		t.Errorf("SyncPRBranch() over a conflict = %+v, want SYNC_FAILED", res)
	}
	if got, _ := git.ReadRef(dir, "conflict-head"); got != headTip {
		t.Errorf("conflict-head = %s after the failed sync, want it untouched at %s", got, headTip)
	}

	merged := SyncPRBranch(gitmsg.ReadWorkspace(dir), created.Data.ID, "merge")
	if merged.Success || merged.Error.Code != "SYNC_FAILED" {
		t.Errorf("SyncPRBranch(merge) over a conflict = %+v, want SYNC_FAILED", merged)
	}
}

// TestMergePR_foreignBase asserts INVALID_TARGET when the pull request targets another repository, and lets the author close it.
func TestMergePR_foreignBase(t *testing.T) {
	setupTestDB(t)

	upstream := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	fork := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	upstreamURL := gitmsg.ReadWorkspace(upstream).RepoURL

	if _, err := git.ExecGit(fork, []string{"checkout", "-b", "feature"}); err != nil {
		t.Fatalf("checkout feature: %v", err)
	}
	if _, err := git.CreateCommit(fork, git.CommitOptions{Message: "fork work", AllowEmpty: true}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := git.ExecGit(fork, []string{"push", "origin", "feature"}); err != nil {
		t.Fatalf("push feature: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(fork), "Upstream work", "", CreatePROptions{Base: string(upstreamURL + "#branch:main"), Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}

	res := MergePR(gitmsg.ReadWorkspace(fork), created.Data.ID, MergeStrategyFF)
	if res.Success || res.Error.Code != "INVALID_TARGET" {
		t.Errorf("MergePR() from the fork = %+v, want INVALID_TARGET", res)
	}
	if pr := GetPR(gitmsg.Workspace{}, created.Data.ID); pr.Success && pr.Data.State != PRStateOpen {
		t.Errorf("PR state = %q after the refused merge, want open", pr.Data.State)
	}
	closed := ClosePR(gitmsg.ReadWorkspace(fork), created.Data.ID)
	if !closed.Success || closed.Data.State != PRStateClosed {
		t.Errorf("ClosePR() by the author in the fork = %+v, want closed", closed)
	}
}

// TestGetStack_standalonePR asserts NOT_A_STACK when the pull request has no stack neighbors.
func TestGetStack_standalonePR(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "On its own", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := GetStack(gitmsg.Workspace{}, created.Data.ID)
	if res.Success || res.Error.Code != "NOT_A_STACK" {
		t.Errorf("GetStack() on a standalone PR = %+v, want NOT_A_STACK", res)
	}
}

// TestRebaseStack_conflictingDependent asserts REBASE_FAILED when a dependent cannot be rebased.
func TestRebaseStack_conflictingDependent(t *testing.T) {
	setupTestDB(t)
	dir := initConflictingPRRepo(t)

	lower := CreatePR(gitmsg.ReadWorkspace(dir), "Lower PR", "", CreatePROptions{Base: "main", Head: "feature"})
	if !lower.Success {
		t.Fatalf("CreatePR(lower) failed: %s", lower.Error.Message)
	}
	upper := CreatePR(gitmsg.ReadWorkspace(dir), "Upper PR", "", CreatePROptions{
		Base: "main", Head: "conflict-head", DependsOn: []string{lower.Data.ID},
	})
	if !upper.Success {
		t.Fatalf("CreatePR(upper) failed: %s", upper.Error.Message)
	}
	headTip, err := git.ReadRef(dir, "conflict-head")
	if err != nil {
		t.Fatalf("read conflict-head: %v", err)
	}

	res := RebaseStack(gitmsg.ReadWorkspace(dir), lower.Data.ID)
	if res.Success || res.Error.Code != "REBASE_FAILED" {
		t.Errorf("RebaseStack() over a conflicting dependent = %+v, want REBASE_FAILED", res)
	}
	if got, _ := git.ReadRef(dir, "conflict-head"); got != headTip {
		t.Errorf("conflict-head = %s after the failed stack rebase, want it untouched at %s", got, headTip)
	}
}

// TestGetPRVersions_cacheClosed asserts RESOLVE_FAILED when the version lookup has no cache to read.
func TestGetPRVersions_cacheClosed(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Versions without a cache", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	cache.Reset()

	res := GetPRVersions(gitmsg.Workspace{RepoURL: reviewTestRepoURL}, created.Data.ID)
	if res.Success || res.Error.Code != "RESOLVE_FAILED" {
		t.Errorf("GetPRVersions() over a closed cache = %+v, want RESOLVE_FAILED", res)
	}
}

// TestComparePRVersions_missingTips asserts MISSING_TIPS when a version records no base-tip.
func TestComparePRVersions_missingTips(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Onto a ghost base", "", CreatePROptions{Base: "no-such-base", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	res := ComparePRVersions(gitmsg.ReadWorkspace(dir), t.TempDir(), created.Data.ID, "1", "1")
	if res.Success || res.Error.Code != "MISSING_TIPS" {
		t.Errorf("ComparePRVersions() without a base-tip = %+v, want MISSING_TIPS", res)
	}
}

// TestComparePRVersions_tipsOutsideWorkdir asserts TIPS_UNAVAILABLE when the version tips are not local.
func TestComparePRVersions_tipsOutsideWorkdir(t *testing.T) {
	setupTestDB(t)
	dir, _, _ := initDivergedPRRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature.txt", "one\ntwo\n", "feature two")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "main"})
	if updated := UpdatePRTips(gitmsg.ReadWorkspace(dir), created.Data.ID); !updated.Success {
		t.Fatalf("UpdatePRTips() failed: %s", updated.Error.Message)
	}
	versions := GetPRVersions(gitmsg.Workspace{RepoURL: reviewTestRepoURL}, created.Data.ID)
	if !versions.Success || len(versions.Data) < 2 {
		t.Fatalf("GetPRVersions() = %+v, want at least two versions", versions)
	}

	elsewhere := initTestRepo(t)
	res := ComparePRVersions(gitmsg.ReadWorkspace(elsewhere), t.TempDir(), created.Data.ID, "1", strconv.Itoa(len(versions.Data)))
	if res.Success || res.Error.Code != "TIPS_UNAVAILABLE" {
		t.Errorf("ComparePRVersions() from a repository without the tips = %+v, want TIPS_UNAVAILABLE", res)
	}
}

// removeTreeObject deletes rev's loose tree object, so the commit still resolves and its patch cannot be read.
func removeTreeObject(t *testing.T, dir, rev string) {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"rev-parse", rev + "^{tree}"})
	if err != nil {
		t.Fatalf("rev-parse %s^{tree}: %v", rev, err)
	}
	tree := strings.TrimSpace(out.Stdout)
	if len(tree) < 3 {
		t.Fatalf("rev-parse %s^{tree} = %q", rev, tree)
	}
	if err := os.Remove(filepath.Join(dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatalf("remove the tree object: %v", err)
	}
}

// TestComparePRVersions_rangeDiffFailed asserts RANGE_DIFF_FAILED when a version tip is present but its tree is gone.
func TestComparePRVersions_rangeDiffFailed(t *testing.T) {
	setupTestDB(t)
	dir, _, _ := initDivergedPRRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR() failed: %s", created.Error.Message)
	}
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature.txt", "one\ntwo\n", "feature two")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "main"})
	if updated := UpdatePRTips(gitmsg.ReadWorkspace(dir), created.Data.ID); !updated.Success {
		t.Fatalf("UpdatePRTips() failed: %s", updated.Error.Message)
	}
	versions := GetPRVersions(gitmsg.Workspace{RepoURL: reviewTestRepoURL}, created.Data.ID)
	if !versions.Success || len(versions.Data) < 2 {
		t.Fatalf("GetPRVersions() = %+v, want at least two versions", versions)
	}
	latest := len(versions.Data) - 1
	removeTreeObject(t, dir, versions.Data[latest].HeadTip)

	res := ComparePRVersions(gitmsg.ReadWorkspace(dir), t.TempDir(), created.Data.ID, "1", strconv.Itoa(len(versions.Data)))
	if res.Success || res.Error.Code != "RANGE_DIFF_FAILED" {
		t.Errorf("ComparePRVersions() over a tip whose tree is gone = %+v, want RANGE_DIFF_FAILED", res)
	}
}

// TestApplySuggestion_writeFailed asserts WRITE_ERROR when the target file is read-only.
func TestApplySuggestion_writeFailed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores the file mode that blocks the write")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o400); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	res := ApplySuggestion(gitmsg.ReadWorkspace(dir), Feedback{
		Suggestion: true,
		File:       "main.go",
		NewLine:    2,
		Content:    "```suggestion\nreplacement\n```",
	})
	if res.Success || res.Error.Code != "WRITE_ERROR" {
		t.Errorf("ApplySuggestion() over a read-only file = %+v, want WRITE_ERROR", res)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "line2") {
		t.Errorf("the file changed after the refused write: %q err=%v", data, err)
	}
}

// TestPRWriters_refuseFeedback asserts that each pull request writer refuses the reference of a feedback with NOT_FOUND, writes no commit, and keeps the verdict of the feedback.
func TestPRWriters_refuseFeedback(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Reviewed work", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	fb := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !fb.Success {
		t.Fatalf("CreateFeedback() failed: %s", fb.Error.Message)
	}
	branch := ReviewBranch
	tip, _ := git.ReadRef(dir, branch)
	title := "Not a pull request"
	writers := []struct {
		name  string
		write func() (bool, string)
	}{
		{"UpdatePR", func() (bool, string) {
			r := UpdatePR(gitmsg.ReadWorkspace(dir), fb.Data.ID, UpdatePROptions{Subject: &title})
			return r.Success, errCode(r.Error)
		}},
		{"MergePR", func() (bool, string) {
			r := MergePR(gitmsg.ReadWorkspace(dir), fb.Data.ID, MergeStrategyFF)
			return r.Success, errCode(r.Error)
		}},
		{"ClosePR", func() (bool, string) {
			r := ClosePR(gitmsg.ReadWorkspace(dir), fb.Data.ID)
			return r.Success, errCode(r.Error)
		}},
		{"MarkReady", func() (bool, string) {
			r := MarkReady(gitmsg.ReadWorkspace(dir), fb.Data.ID)
			return r.Success, errCode(r.Error)
		}},
		{"ConvertToDraft", func() (bool, string) {
			r := ConvertToDraft(gitmsg.ReadWorkspace(dir), fb.Data.ID)
			return r.Success, errCode(r.Error)
		}},
		{"UpdatePRTips", func() (bool, string) {
			r := UpdatePRTips(gitmsg.ReadWorkspace(dir), fb.Data.ID)
			return r.Success, errCode(r.Error)
		}},
		{"SyncPRBranch", func() (bool, string) {
			r := SyncPRBranch(gitmsg.ReadWorkspace(dir), fb.Data.ID, "rebase")
			return r.Success, errCode(r.Error)
		}},
		{"RetractPR", func() (bool, string) {
			r := RetractPR(gitmsg.ReadWorkspace(dir), fb.Data.ID)
			return r.Success, errCode(r.Error)
		}},
	}
	for _, w := range writers {
		if ok, code := w.write(); ok || code != "NOT_FOUND" {
			t.Errorf("%s(feedback) = success %v, code %q, want NOT_FOUND", w.name, ok, code)
		}
		if now, _ := git.ReadRef(dir, branch); now != tip {
			t.Errorf("%s(feedback) wrote a commit on %s", w.name, branch)
			tip = now
		}
	}
	detail := GetPRDetail(gitmsg.Workspace{}, pr.Data.ID)
	if !detail.Success || detail.Data.ReviewSummary.Approved != 1 {
		t.Errorf("summary after the refused writes = %+v, want the approval kept", detail.Data.ReviewSummary)
	}
}

// TestFeedbackWriters_refusePullRequest refuses an edit and a retraction of a pull request through the feedback writers with NOT_FOUND, and writes no commit.
func TestFeedbackWriters_refusePullRequest(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Reviewed work", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	tip, _ := git.ReadRef(dir, ReviewBranch)
	text := "Not a feedback"
	if r := UpdateFeedback(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdateFeedbackOptions{Content: &text}); r.Success || errCode(r.Error) != "NOT_FOUND" {
		t.Errorf("UpdateFeedback(pull request) = success %v, code %q, want NOT_FOUND", r.Success, errCode(r.Error))
	}
	if r := RetractFeedback(gitmsg.ReadWorkspace(dir), pr.Data.ID); r.Success || errCode(r.Error) != "NOT_FOUND" {
		t.Errorf("RetractFeedback(pull request) = success %v, code %q, want NOT_FOUND", r.Success, errCode(r.Error))
	}
	if now, _ := git.ReadRef(dir, ReviewBranch); now != tip {
		t.Errorf("a feedback writer wrote a commit on %s for a pull request", ReviewBranch)
	}
}

// TestCreatePR_needsBaseAndHead refuses a new pull request with an empty base, an empty head or both, with INVALID_ARGUMENT that names the field, and writes no commit.
func TestCreatePR_needsBaseAndHead(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	branch := ReviewBranch
	tip, _ := git.ReadRef(dir, branch)
	for _, tc := range []struct {
		base, head, field string
	}{{"", "feature", "base"}, {"main", "", "head"}, {"", "", "base"}} {
		r := CreatePR(gitmsg.ReadWorkspace(dir), "No branch", "", CreatePROptions{Base: tc.base, Head: tc.head, AllowUnpublishedHead: true})
		if r.Success || r.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(r.Error.Message, "field "+tc.field) {
			t.Errorf("CreatePR with base %q and head %q = %+v, want INVALID_ARGUMENT that names %s", tc.base, tc.head, r, tc.field)
		}
	}
	if after, _ := git.ReadRef(dir, branch); after != tip {
		t.Errorf("a refused create moved %s from %s to %s", branch, tip, after)
	}
	older := writeRawPR(t, dir, "Older data", CreatePROptions{})
	subject := "Older data, edited"
	if r := UpdatePR(gitmsg.ReadWorkspace(dir), older, UpdatePROptions{Subject: &subject}); !r.Success {
		t.Errorf("UpdatePR of a pull request with no base or head = %+v, want the edit", r.Error)
	}
	if r := ClosePR(gitmsg.ReadWorkspace(dir), older); !r.Success {
		t.Errorf("ClosePR of a pull request with no base or head = %+v, want the close", r.Error)
	}
}

// TestPRWriters_refuseALineBreakInABranch refuses a base or a head that names no branch after the writer makes it a reference (a line break, a tab, a space, a "#", an empty "#branch:") in a create and an edit with INVALID_ARGUMENT that names the field, base first when both are wrong, and writes nothing.
func TestPRWriters_refuseALineBreakInABranch(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() = %+v", pr.Error)
	}
	branch := ReviewBranch
	tip, _ := git.ReadRef(dir, branch)
	for _, bad := range []string{"main\nx", "ma\tin", "ma in", "https://example.com/o/r#branch:ma\nin", "issue#12", "#branch:", "https://example.com/o/r#branch:issue#12"} {
		for _, field := range []string{"base", "head"} {
			opts := CreatePROptions{Base: "main", Head: "feature", AllowUnpublishedHead: true}
			update := UpdatePROptions{}
			if field == "base" {
				opts.Base, update.Base = bad, &bad
			} else {
				opts.Head, update.Head = bad, &bad
			}
			if r := CreatePR(gitmsg.ReadWorkspace(dir), "Bad branch", "", opts); r.Success || r.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(r.Error.Message, "field "+field) {
				t.Errorf("CreatePR with %s %q = %+v, want INVALID_ARGUMENT that names %s", field, bad, r, field)
			}
			if r := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, update); r.Success || r.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(r.Error.Message, "field "+field) {
				t.Errorf("UpdatePR with %s %q = %+v, want INVALID_ARGUMENT that names %s", field, bad, r, field)
			}
		}
	}
	badBase, badHead := "issue#12", "ma in"
	for range 5 {
		if r := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Base: &badBase, Head: &badHead}); r.Success || !strings.Contains(r.Error.Message, "field base") {
			t.Fatalf("UpdatePR with a wrong base and head = %+v, want the error of base", r)
		}
	}
	if after, _ := git.ReadRef(dir, branch); after != tip {
		t.Errorf("a refused writer moved %s from %s to %s", branch, tip, after)
	}
}

// errCode returns the code of a result error, "" for none.
func errCode(e *result.Error) string {
	if e == nil {
		return ""
	}
	return e.Code
}

// TestPRWriters_refuseReferenceOfAnotherType refuses a closes that names no issue and a depends-on that names no pull request, by a bare hash and by the URL of the workspace, in a create and an edit, and writes nothing.
func TestPRWriters_refuseReferenceOfAnotherType(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "A pull request", "", CreatePROptions{Base: "main", Head: "feature"})
	milestone := pm.CreateMilestone(gitmsg.ReadWorkspace(dir), "A milestone", "", pm.CreateMilestoneOptions{})
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{})
	if !pr.Success || !milestone.Success || !issue.Success {
		t.Fatalf("create: %+v %+v %+v", pr.Error, milestone.Error, issue.Error)
	}
	tips := func() string {
		review, _ := git.ReadRef(dir, ReviewBranch)
		pmTip, _ := git.ReadRef(dir, pm.PMBranch)
		return review + pmTip
	}
	before := tips()
	for _, tc := range []struct {
		field string
		ids   []string
	}{{"closes", []string{milestone.Data.ID, pr.Data.ID}}, {"depends-on", []string{issue.Data.ID, milestone.Data.ID}}} {
		for _, id := range tc.ids {
			for _, ref := range []string{id, protocol.RefHash(id)} {
				create, edit := CreatePROptions{Base: "main", Head: "feature"}, UpdatePROptions{}
				if tc.field == "closes" {
					create.Closes, edit.Closes = []string{ref}, &[]string{ref}
				} else {
					create.DependsOn, edit.DependsOn = []string{ref}, &[]string{ref}
				}
				if r := CreatePR(gitmsg.ReadWorkspace(dir), "Another", "", create); r.Success || r.Error.Code != "NOT_FOUND" || !strings.Contains(r.Error.Message, tc.field) {
					t.Errorf("CreatePR with %s %s = %+v, want NOT_FOUND that names the field", tc.field, ref, r)
				}
				if r := UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, edit); r.Success || r.Error.Code != "NOT_FOUND" {
					t.Errorf("UpdatePR with %s %s = %+v, want NOT_FOUND", tc.field, ref, r)
				}
			}
		}
	}
	if after := tips(); after != before {
		t.Error("a refused write wrote a commit")
	}
}

// TestUpdatePR_carriesAStoredReferenceOfAnotherType carries a stored closes that names a milestone and a stored depends-on that names an issue, from older data, when an edit gives them again, as the TUI form does; a new one of another type is still refused.
func TestUpdatePR_carriesAStoredReferenceOfAnotherType(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	milestone := pm.CreateMilestone(ws, "A milestone", "", pm.CreateMilestoneOptions{})
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(dir), "An issue", "", pm.CreateIssueOptions{})
	if !milestone.Success || !issue.Success {
		t.Fatalf("create: %+v %+v", milestone.Error, issue.Error)
	}
	closes, dependsOn := protocol.LocalizeRef(milestone.Data.ID, ws.RepoURL), protocol.LocalizeRef(issue.Data.ID, ws.RepoURL)
	branch := ReviewBranch
	content := testutil.Must(buildPRContentWithState("Older data", "", CreatePROptions{Base: "#branch:main", Head: "#branch:feature", Closes: []string{closes}, DependsOn: []string{dependsOn}}, "", PRStateOpen, nil))
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: content, Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("write the pull request: %v", err)
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatalf("cache the pull request: %v", err)
	}
	subject := "Renamed"
	given := []string{milestone.Data.ID}
	givenDeps := []string{issue.Data.ID}
	if r := UpdatePR(gitmsg.ReadWorkspace(dir), hash, UpdatePROptions{Subject: &subject, Closes: &given, DependsOn: &givenDeps}); !r.Success {
		t.Fatalf("UpdatePR that gives the stored closes and depends-on again = %+v, want the edit", r.Error)
	}
	out, _ := git.ExecGit(dir, []string{"log", "-1", "--format=%B", branch})
	if !strings.Contains(out.Stdout, `closes="`+closes+`"`) || !strings.Contains(out.Stdout, `depends-on="`+dependsOn+`"`) {
		t.Errorf("the edit wrote %q, want the stored references as they are", out.Stdout)
	}
	other := pm.CreateMilestone(gitmsg.ReadWorkspace(dir), "Another milestone", "", pm.CreateMilestoneOptions{AllowDuplicate: true})
	changed := []string{other.Data.ID}
	if r := UpdatePR(gitmsg.ReadWorkspace(dir), hash, UpdatePROptions{Closes: &changed}); r.Success || r.Error.Code != "NOT_FOUND" {
		t.Errorf("UpdatePR with a new closes that names a milestone = %+v, want NOT_FOUND", r)
	}
}

// TestWriters_refuseAQuoteInAValue holds each review writer to INVALID_ARGUMENT with the field name, and no commit, for a quote or a line break in a value.
func TestWriters_refuseAQuoteInAValue(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Reviewed work", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	fb := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !fb.Success {
		t.Fatalf("CreateFeedback() failed: %s", fb.Error.Message)
	}
	labels := []string{`a"b`, "kind/x"}
	state := ReviewState("approved\n")
	writers := map[string]func() *result.Error{
		"CreatePR": func() *result.Error {
			return CreatePR(gitmsg.ReadWorkspace(dir), "Another", "", CreatePROptions{Base: "main", Head: "feature", Labels: labels}).Error
		},
		"UpdatePR": func() *result.Error {
			return UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Labels: &labels}).Error
		},
		"CreateFeedback": func() *result.Error {
			return CreateFeedback(gitmsg.ReadWorkspace(dir), "Fix", CreateFeedbackOptions{PullRequest: pr.Data.ID, Commit: "abc123456789", File: `a"b.go`, NewLine: 1}).Error
		},
		"UpdateFeedback": func() *result.Error {
			return UpdateFeedback(gitmsg.ReadWorkspace(dir), fb.Data.ID, UpdateFeedbackOptions{ReviewState: &state}).Error
		},
	}
	branch := ReviewBranch
	tip, _ := git.ReadRef(dir, branch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, "field ") {
			t.Errorf("%s with a quote = %+v, want INVALID_ARGUMENT that names the field", name, err)
		}
	}
	if after, _ := git.ReadRef(dir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestWriters_refuseAHeaderLine holds each review writer to INVALID_ARGUMENT that names the line, and no commit, for a text with a line that starts with "GitMsg: ".
func TestWriters_refuseAHeaderLine(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Reviewed work", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	fb := CreateFeedback(gitmsg.ReadWorkspace(dir), "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !fb.Success {
		t.Fatalf("CreateFeedback() failed: %s", fb.Error.Message)
	}
	body := "Intro\nGitMsg: ext=\"social\"; v=\"0.1.0\""
	writers := map[string]func() *result.Error{
		"CreatePR": func() *result.Error {
			return CreatePR(gitmsg.ReadWorkspace(dir), "Another", body, CreatePROptions{Base: "main", Head: "feature"}).Error
		},
		"UpdatePR": func() *result.Error {
			return UpdatePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, UpdatePROptions{Body: &body}).Error
		},
		"CreateFeedback": func() *result.Error {
			return CreateFeedback(gitmsg.ReadWorkspace(dir), body, CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved}).Error
		},
		"UpdateFeedback": func() *result.Error {
			return UpdateFeedback(gitmsg.ReadWorkspace(dir), fb.Data.ID, UpdateFeedbackOptions{Content: &body}).Error
		},
	}
	tip, _ := git.ReadRef(dir, ReviewBranch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, `starts with "GitMsg: "`) {
			t.Errorf("%s with a header line = %+v, want INVALID_ARGUMENT that names the line", name, err)
		}
	}
	if after, _ := git.ReadRef(dir, ReviewBranch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestWriters_refuseAnItemThatLeftItsBranch holds each review writer that changes an item to NOT_FOUND and no commit when each row of the item is stale; the retraction is written.
func TestWriters_refuseAnItemThatLeftItsBranch(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	pr := CreatePR(ws, "Reviewed work", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR() failed: %s", pr.Error.Message)
	}
	fb := CreateFeedback(ws, "LGTM", CreateFeedbackOptions{PullRequest: pr.Data.ID, ReviewState: ReviewStateApproved})
	if !fb.Success {
		t.Fatalf("CreateFeedback() failed: %s", fb.Error.Message)
	}
	testutil.MarkStale(t, pr.Data.ID)
	testutil.MarkStale(t, fb.Data.ID)
	subject, content := "New", "Edited"
	writers := map[string]func() *result.Error{
		"UpdatePR":       func() *result.Error { return UpdatePR(ws, pr.Data.ID, UpdatePROptions{Subject: &subject}).Error },
		"ClosePR":        func() *result.Error { return ClosePR(ws, pr.Data.ID).Error },
		"ConvertToDraft": func() *result.Error { return ConvertToDraft(ws, pr.Data.ID).Error },
		"MergePR":        func() *result.Error { return MergePR(ws, pr.Data.ID, MergeStrategyFF).Error },
		"SyncPRBranch":   func() *result.Error { return SyncPRBranch(ws, pr.Data.ID, "merge").Error },
		"UpdateFeedback": func() *result.Error {
			return UpdateFeedback(ws, fb.Data.ID, UpdateFeedbackOptions{Content: &content}).Error
		},
	}
	tip, _ := git.ReadRef(dir, ReviewBranch)
	heads := map[string]string{}
	for _, b := range []string{"main", "feature"} {
		heads[b], _ = git.ReadRef(dir, "refs/heads/"+b)
	}
	for name, write := range writers {
		if err := write(); err == nil || err.Code != "NOT_FOUND" || !strings.Contains(err.Message, "left its branch") {
			t.Errorf("%s of an item with only stale rows = %+v, want NOT_FOUND that says that the item left its branch", name, err)
		}
	}
	if after, _ := git.ReadRef(dir, ReviewBranch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
	for b, before := range heads {
		if after, _ := git.ReadRef(dir, "refs/heads/"+b); after != before {
			t.Errorf("a refused writer moved %s from %s to %s", b, before, after)
		}
	}
	if r := RetractPR(ws, pr.Data.ID); !r.Success {
		t.Errorf("RetractPR of a pull request with only stale rows = %+v, want a retraction", r.Error)
	}
}
