// decline_test.go - Decline a cross-repo proposal: clears the proposed-edit marker
// without changing resolved state, publishes a durable marker, is idempotent and
// owner-only; accept takes precedence over a prior decline.
package proposals

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

func TestDecline_clearsMarkerPublishesIdempotent(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")

	created := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Crash", "", pm.CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	issueRef := created.Data.ID
	if res := pm.CloseIssue(gitmsg.ReadWorkspace(alice), issueRef); !res.Success {
		t.Fatalf("CloseIssue: %s", res.Error.Message)
	}
	if got := pm.GetIssue(gitmsg.Workspace{}, issueRef); !got.Data.HasProposedEdits {
		t.Fatal("pre-decline: want HasProposedEdits=true")
	}

	proposalRef := crossRepoProposal(t, issueRef)
	if out := Decline(gitmsg.ReadWorkspace(bob), proposalRef); !out.Success {
		t.Fatalf("Decline: %s (%s)", out.Error.Message, out.Error.Code)
	}

	// Decline clears the proposed-edit marker without changing resolved state.
	got := pm.GetIssue(gitmsg.Workspace{}, issueRef)
	if got.Data.HasProposedEdits {
		t.Error("post-decline: HasProposedEdits should clear")
	}
	if got.Data.State != pm.StateOpen {
		t.Errorf("post-decline: state = %q, want open (decline applies nothing)", got.Data.State)
	}

	// A durable marker is published under refs/gitmsg/core/declines/*.
	refs, err := git.ExecGit(bob, []string{"for-each-ref", "--format=%(refname)", gitmsg.DeclinesRefPrefix})
	if err != nil {
		t.Fatalf("for-each-ref: %v", err)
	}
	if strings.TrimSpace(refs.Stdout) == "" {
		t.Error("Decline should publish a marker under refs/gitmsg/core/declines/")
	}

	// Idempotent: re-declining is a no-op signaled by ALREADY_DECLINED.
	if out := Decline(gitmsg.ReadWorkspace(bob), proposalRef); out.Success || out.Error.Code != "ALREADY_DECLINED" {
		t.Errorf("re-Decline: want ALREADY_DECLINED, got success=%v code=%q", out.Success, out.Error.Code)
	}
}

func TestDecline_notOwner(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")

	created := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Bug", "", pm.CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	if res := pm.CloseIssue(gitmsg.ReadWorkspace(alice), created.Data.ID); !res.Success {
		t.Fatalf("CloseIssue: %s", res.Error.Message)
	}
	proposalRef := crossRepoProposal(t, created.Data.ID)

	// Alice is the proposer, not the canonical's owner, so she cannot decline it.
	if out := Decline(gitmsg.ReadWorkspace(alice), proposalRef); out.Success || out.Error.Code != "NOT_OWNER" {
		t.Errorf("Decline by non-owner: want NOT_OWNER, got success=%v code=%q", out.Success, out.Error.Code)
	}
}

// TestDecline_acceptDominates: a declined proposal can still be accepted, and the
// accept wins (resolved state changes, the proposed-edit marker stays clear).
func TestDecline_acceptDominates(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")

	created := pm.CreateIssue(gitmsg.ReadWorkspace(bob), "Crash", "", pm.CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	issueRef := created.Data.ID
	if res := pm.CloseIssue(gitmsg.ReadWorkspace(alice), issueRef); !res.Success {
		t.Fatalf("CloseIssue: %s", res.Error.Message)
	}
	proposalRef := crossRepoProposal(t, issueRef)

	if out := Decline(gitmsg.ReadWorkspace(bob), proposalRef); !out.Success {
		t.Fatalf("Decline: %s", out.Error.Message)
	}
	if out := Accept(gitmsg.ReadWorkspace(bob), proposalRef); !out.Success {
		t.Fatalf("Accept after decline should still succeed: %s (%s)", out.Error.Message, out.Error.Code)
	}

	got := pm.GetIssue(gitmsg.Workspace{}, issueRef)
	if got.Data.State != pm.StateClosed {
		t.Errorf("accept must win over a prior decline: state = %q, want closed", got.Data.State)
	}
	if got.Data.HasProposedEdits {
		t.Error("accept-after-decline should leave the marker clear")
	}
}

// TestDecline_extensionOfTheItem checks that the outcome of a decline names the extension of the item, not its repository.
func TestDecline_extensionOfTheItem(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	_, proposalRef := openIssueProposal(t, bob, alice)
	out := Decline(gitmsg.ReadWorkspace(bob), proposalRef)
	if !out.Success || out.Data.Ext != "pm" {
		t.Errorf("Decline = %+v, want success with the extension pm", out)
	}
}

// TestDecline_workspaceSyncReadsTheDeclineRef checks that a new cache of the owner reads the decline ref of the workspace, so a declined proposal of a registered fork is not pending again.
func TestDecline_workspaceSyncReadsTheDeclineRef(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	aliceOrigin := initBareOrigin(t)
	alice := cloneAs(t, aliceOrigin, "alice", "alice@test.com")
	issueRef, proposalRef := proposalOf(t, bob, alice, "Crash")
	mustGit(t, alice, "push", "origin", "refs/heads/gitmsg/*:refs/heads/gitmsg/*")
	if err := gitmsg.AddFork(bob, aliceOrigin); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	if out := Decline(gitmsg.ReadWorkspace(bob), proposalRef); !out.Success {
		t.Fatalf("Decline: %s (%s)", out.Error.Message, out.Error.Code)
	}
	setupCache(t)
	ws := gitmsg.ReadWorkspace(bob)
	if stats := fetch.FetchForks(ws, t.TempDir(), pm.Processors(), nil, false); len(stats.Errors) > 0 {
		t.Fatalf("FetchForks: %+v", stats.Errors)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	if err := fetch.SyncWorkspace(ws, []fetch.WorkspaceSyncFunc{pm.SyncWorkspaceBatch}); err != nil {
		t.Fatalf("SyncWorkspace: %v", err)
	}
	got := pm.GetIssue(ws, issueRef)
	if !got.Success {
		t.Fatalf("GetIssue: %s", got.Error.Message)
	}
	if n := markerRows(t, "core_edit_declines", proposalRef); n != 1 || got.Data.HasProposedEdits {
		t.Errorf("after a new cache and the sync: decline rows = %d, proposed = %v, want 1 row and no marker", n, got.Data.HasProposedEdits)
	}
}

// TestDecline_fetchOfASecondCloneReadsTheDeclineRef checks that the fetch of a second clone of the owner reads a decline ref that came with it, when no branch moved.
func TestDecline_fetchOfASecondCloneReadsTheDeclineRef(t *testing.T) {
	setupCache(t)
	bobOrigin := initBareOrigin(t)
	bob := cloneAs(t, bobOrigin, "bob", "bob@test.com")
	aliceOrigin := initBareOrigin(t)
	alice := cloneAs(t, aliceOrigin, "alice", "alice@test.com")
	issueRef, proposalRef := proposalOf(t, bob, alice, "Crash")
	mustGit(t, alice, "push", "origin", "refs/heads/gitmsg/*:refs/heads/gitmsg/*")
	mustGit(t, bob, "push", "origin", "refs/heads/gitmsg/*:refs/heads/gitmsg/*")
	second := cloneAs(t, bobOrigin, "bob", "bob@test.com")
	if err := gitmsg.AddFork(second, aliceOrigin); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	setupCache(t)
	ws := gitmsg.ReadWorkspace(second)
	syncs := []fetch.WorkspaceSyncFunc{pm.SyncWorkspaceBatch}
	fetch.FetchForks(ws, t.TempDir(), pm.Processors(), nil, false)
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	if err := fetch.SyncWorkspace(ws, syncs); err != nil {
		t.Fatalf("SyncWorkspace: %v", err)
	}
	if got := pm.GetIssue(ws, issueRef); !got.Data.HasProposedEdits {
		t.Fatal("before the decline: want a pending proposal")
	}
	if err := gitmsg.AddDecline(bob, proposalRef); err != nil {
		t.Fatalf("AddDecline: %v", err)
	}
	mustGit(t, bob, "push", "origin", gitmsg.DeclinesRefPrefix+"*:"+gitmsg.DeclinesRefPrefix+"*")
	ws, _, _ = fetch.SyncWorkspaceOrigin(ws, &fetch.Options{WorkspaceSyncs: syncs}, nil)
	if got := pm.GetIssue(ws, issueRef); got.Data.HasProposedEdits {
		t.Error("after the fetch of the decline ref: the proposal is still pending")
	}
}
