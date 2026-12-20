// subject_test.go - The accept of a proposal whose subject is empty is refused by the writer of the item
package proposals

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestApply_emptySubjectIsRefused: a proposal of another writer that empties the subject of an issue is refused at the accept with INVALID_ARGUMENT, and the issue keeps its subject.
func TestApply_emptySubjectIsRefused(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := gitmsg.ReadWorkspace(cloneAs(t, initBareOrigin(t), "alice", "alice@test.com"))
	created := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Crash", "", pm.CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	fields := map[string]string{"type": "issue", "state": "open", "edits": protocol.LocalizeRef(created.Data.ID, alice.RepoURL)}
	if _, err := git.CreateCommitOnBranch(alice.Dir, git.BranchCommit{Branch: pm.PMBranch, Message: testutil.Must(protocol.FormatMessage("", protocol.Header{Ext: "pm", V: "0.1.0", Fields: fields}, nil)), Signing: git.Unsigned}); err != nil {
		t.Fatalf("commit the proposal: %v", err)
	}
	if _, err := fetch.SyncWorkspaceLocal(alice, []fetch.WorkspaceSyncFunc{pm.SyncWorkspaceBatch}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	out := applyProposal(gitmsg.ReadWorkspace(bob), crossRepoProposal(t, created.Data.ID))
	if out.Success || out.Error.Code != result.InvalidArgument || out.Error.Message != "issue subject cannot be empty" {
		t.Errorf("applyProposal() = %+v, want INVALID_ARGUMENT for the empty subject", out)
	}
	if got := pm.GetIssue(gitmsg.Workspace{}, created.Data.ID); got.Data.Subject != "Crash" {
		t.Errorf("subject = %q, want Crash", got.Data.Subject)
	}
}
