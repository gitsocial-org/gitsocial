// unpushed_items_test.go - The test of the unpushed mark of an item of the workspace
package gitmsg

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestUnpushedItems_commitsThatOriginDoesNotHave: a commit of the workspace on the branch is unpushed when no branch of origin has it, each commit of a branch that was never pushed is unpushed, a commit of another repository is not, and git is read one time for the commits of the workspace and not for the others.
func TestUnpushedItems_commitsThatOriginDoesNotHave(t *testing.T) {
	const branch = "gitmsg/pm"
	dir := initTestRepo(t)
	ws := ReadWorkspace(dir)
	commit := func(message string) protocol.CommitKey {
		hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: message, Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("commit on %s: %v", branch, err)
		}
		return protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash[:12]}
	}
	first := commit("first")
	if !UnpushedItems(ws, branch)(first) {
		t.Error("a commit of a branch that was never pushed is not unpushed")
	}
	testutil.MarkPushed(t, dir, branch)
	second := commit("second")
	other := protocol.CommitKey{RepoURL: "https://forge.example/other/app", Hash: second.Hash}
	var got [3]bool
	reads := testutil.UnpushedReads(func() {
		unpushed := UnpushedItems(ws, branch)
		got = [3]bool{unpushed(first), unpushed(second), unpushed(other)}
	})
	if want := [3]bool{false, true, false}; got != want || reads != 1 {
		t.Errorf("a pushed commit, a new commit and the new commit in another repository = %v with %d reads of git, want %v with 1 read", got, reads, want)
	}
	if reads := testutil.UnpushedReads(func() { UnpushedItems(ws, branch)(other) }); reads != 0 {
		t.Errorf("a commit of another repository reads git %d times, want 0", reads)
	}
	if UnpushedItems(ws, "gitmsg/none")(second) {
		t.Error("a commit is unpushed on a branch that does not exist")
	}
}
