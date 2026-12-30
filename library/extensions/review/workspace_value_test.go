// workspace_value_test.go - The fields of the workspace value that the review readers and writers use
package review

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// TestIsHeadUnpushed_workspaceBranch: the head of a pull request of the workspace whose tip is not on origin is unpushed, read in the workspace directory.
func TestIsHeadUnpushed_workspaceBranch(t *testing.T) {
	setupTestDB(t)
	alice, _, _, _ := forkPRFixture(t)
	pushBranch(t, alice, "topic")
	if _, err := git.CreateCommit(alice, git.CommitOptions{Message: "unpushed topic work", AllowEmpty: true}); err != nil {
		t.Fatalf("commit on topic: %v", err)
	}
	ws := gitmsg.ReadWorkspace(alice)
	created := CreatePR(ws, "Topic", "", CreatePROptions{Base: "main", Head: "topic"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if err := refreshOpenPRBranches(ws); err != nil {
		t.Fatalf("refreshOpenPRBranches: %v", err)
	}
	pr := GetPR(ws, created.Data.ID).Data
	if !IsHeadUnpushed(ws, pr) {
		t.Errorf("IsHeadUnpushed = false for the head tip %s that origin does not have", pr.HeadTip)
	}
}

// TestForkAddress_readersUseTheAddress: a fork whose address is not its identity is read at the address by the tip reader, the head fetch and the diff.
func TestForkAddress_readersUseTheAddress(t *testing.T) {
	setupTestDB(t)
	upstreamOrigin := initBareOrigin(t)
	forkBare := filepath.Join(t.TempDir(), "fork.git.git")
	if _, err := git.ExecGit(t.TempDir(), []string{"clone", "--bare", upstreamOrigin, forkBare}); err != nil {
		t.Fatalf("clone the fork origin: %v", err)
	}
	address := "file://" + forkBare
	alice := cloneAs(t, upstreamOrigin, "alice", "alice@test.com")
	bob := cloneAs(t, address, "bob", "bob@test.com")
	forkURL := gitmsg.ReadWorkspace(bob).RepoURL
	if forkURL == protocol.RepoID(address) {
		t.Fatalf("the identity %q is the address", forkURL)
	}
	if _, err := git.ExecGit(alice, []string{"ls-remote", string(forkURL)}); err == nil {
		t.Fatalf("the identity %q is reachable, want only the address to be", forkURL)
	}
	pushBranch(t, bob, "feature")
	tip, err := git.ExecGit(bob, []string{"rev-parse", "refs/heads/feature"})
	if err != nil {
		t.Fatalf("read the feature tip: %v", err)
	}
	want := tip.Stdout
	createForkPR(t, bob, "Fix the bug", string(gitmsg.ReadWorkspace(alice).RepoURL+"#branch:main"))
	if err := gitmsg.AddFork(alice, address); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	ws := gitmsg.ReadWorkspace(alice)

	if tip, err := resolveBranchTip(ws, forkURL, "feature"); err != nil || tip != want {
		t.Errorf("resolveBranchTip = %q, %v; want %s", tip, err, want)
	}
	cacheDir := t.TempDir()
	FetchMissingForkHeads(ws, cacheDir, []protocol.RepoID{forkURL})
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		t.Fatalf("EnsureForkRepository: %v", err)
	}
	if got := forkHeadSHA(forkDir, forkURL, "feature"); got != want {
		t.Errorf("head after FetchMissingForkHeads = %q, want %s", got, want)
	}
	ctx := ResolveDiffContext(ws, t.TempDir(), "#branch:main", string(forkURL+"#branch:feature"))
	if ctx.Error != "" || ctx.Head == "" {
		t.Errorf("ResolveDiffContext = %+v, want both sides", ctx)
	}
}

// TestPublish_noRemoteDoesNothing: with no remote, a push publishes no code branch and the merged base is not pushed.
func TestPublish_noRemoteDoesNothing(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	if _, err := git.ExecGit(dir, []string{"remote", "remove", "origin"}); err != nil {
		t.Fatalf("remove origin: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"checkout", "-b", "open-head"}); err != nil {
		t.Fatalf("checkout open-head: %v", err)
	}
	commitFile(t, dir, "open.txt", "one\n", "open head work")
	ws := gitmsg.ReadWorkspace(dir)
	if ws.Address != "" {
		t.Fatalf("Address = %q, want none", ws.Address)
	}
	created := CreatePR(ws, "Open work", "", CreatePROptions{Base: "main", Head: "open-head"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if branches, err := CodeBranchesToPush(ws, "origin"); branches != nil || err != nil {
		t.Errorf("CodeBranchesToPush = %v, %v; want nothing", branches, err)
	}
	if err := PushMergedBase(ws, PullRequest{Base: "#branch:main"}); err != nil {
		t.Errorf("PushMergedBase = %v, want nothing to do", err)
	}
}

// TestResolvePRDiff_workspaceHoldsTheCommits: when the fork repository cannot fetch a pull request of another repository, the merge record and a commit diff read in the workspace.
func TestResolvePRDiff_workspaceHoldsTheCommits(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	mBase, err := git.ReadRef(dir, "main")
	if err != nil {
		t.Fatalf("read main: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"checkout", "feature"}); err != nil {
		t.Fatalf("checkout feature: %v", err)
	}
	mHead := commitFile(t, dir, "feature.txt", "one\n", "feature work")
	ws := gitmsg.ReadWorkspace(dir)
	prURL := protocol.NormalizeURL(filepath.Join(t.TempDir(), "missing"))
	const canonHash, editHash = "ab0123456789", "ab0234567890"
	at := time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC)
	merge := "Merged PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="merged"; merge-base="` + mBase + `"; merge-head="` + mHead + `"; edits="#commit:` + canonHash + `@gitmsg/review"; v="0.1.0"`
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: canonHash, RepoURL: prURL, Branch: reviewTestBranch, AuthorName: "Author", AuthorEmail: "author@test.com", Message: "Original PR", Timestamp: at},
		{Hash: editHash, RepoURL: prURL, Branch: reviewTestBranch, AuthorName: "Merger", AuthorEmail: "merger@test.com", Message: merge, Timestamp: at.Add(time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []ReviewItem{
		{RepoURL: prURL, Hash: canonHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"},
		{RepoURL: prURL, Hash: editHash, Branch: reviewTestBranch, Type: "pull-request", State: "merged"},
	} {
		if err := InsertReviewItem(item); err != nil {
			t.Fatal(err)
		}
	}
	cache.InsertVersion(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: prURL, Hash: editHash}, Branch: reviewTestBranch}, protocol.ResolvedRef{RepoURL: prURL, Hash: canonHash, Branch: reviewTestBranch}, false)
	pr := &PullRequest{ItemHead: resolve.ItemHead{ID: protocol.CreateRef(protocol.RefTypeCommit, canonHash, prURL, reviewTestBranch), Repository: prURL}, State: PRStateMerged, Base: "#branch:main", Head: "#branch:feature"}

	if ctx := ResolvePRDiff(ws, t.TempDir(), pr, ""); ctx.DiffDir != dir || ctx.Head != mHead || ctx.Error != "" {
		t.Errorf("merged diff = %+v, want the merge record in the workspace %s", ctx, dir)
	}
	if ctx := ResolvePRDiff(ws, t.TempDir(), pr, mHead); ctx.DiffDir != dir {
		t.Errorf("commit diff = %+v, want the workspace %s that holds the commit", ctx, dir)
	}
}
