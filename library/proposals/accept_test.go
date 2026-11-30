// accept_test.go - Manual accept records an acceptance and clears the proposed-edit
// marker, and is idempotent (re-accepting is a no-op).
package proposals

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

func TestAccept_recordsAcceptanceAndClearsMarker(t *testing.T) {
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
		t.Fatal("pre-accept: want HasProposedEdits=true")
	}

	proposalRef := crossRepoProposal(t, issueRef)
	if out := Accept(gitmsg.ReadWorkspace(bob), proposalRef); !out.Success {
		t.Fatalf("Accept: %s (%s)", out.Error.Message, out.Error.Code)
	}

	got := pm.GetIssue(gitmsg.Workspace{}, issueRef)
	if got.Data.State != pm.StateClosed {
		t.Errorf("state = %q, want closed", got.Data.State)
	}
	if got.Data.HasProposedEdits {
		t.Error("post-accept: HasProposedEdits should clear once the proposal is accepted")
	}

	// Idempotent: re-accepting the same proposal is a no-op (no duplicate mirror).
	if out := Accept(gitmsg.ReadWorkspace(bob), proposalRef); out.Success || out.Error.Code != "ALREADY_ACCEPTED" {
		t.Errorf("re-Accept: want ALREADY_ACCEPTED, got success=%v code=%q", out.Success, out.Error.Code)
	}
}

// proposalOf returns a closed cross-repo proposal on a new issue of bob, as the reference text that the cache stores.
func proposalOf(t *testing.T, bob, alice, subject string) (string, string) {
	t.Helper()
	created := pm.CreateIssue(gitmsg.ReadWorkspace(bob), subject, "", pm.CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	if res := pm.CloseIssue(gitmsg.ReadWorkspace(alice), created.Data.ID); !res.Success {
		t.Fatalf("CloseIssue: %s", res.Error.Message)
	}
	return created.Data.ID, crossRepoProposal(t, created.Data.ID)
}

// markerRows counts the rows of an acceptance or decline table for the edit of a proposal reference.
func markerRows(t *testing.T, table, proposalRef string) int {
	t.Helper()
	p := protocol.ParseRef(proposalRef)
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE edit_repo_url = ? AND edit_hash = ?`, string(protocol.NormalizeURL(string(p.Repository))), p.Value).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// withBranch returns a proposal reference with another branch text, or with none.
func withBranch(proposalRef, branch string) string {
	p := protocol.ParseRef(proposalRef)
	return protocol.CreateRef(protocol.RefTypeCommit, p.Value, p.Repository, branch)
}

// TestAccept_referenceWithAnotherBranch checks that a proposal is accepted by the repository and the hash of its edit: a reference with @main and one with no branch are accepted, and two texts of one edit give one acceptance row and clear the marker.
func TestAccept_referenceWithAnotherBranch(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	for _, branch := range []string{"main", ""} {
		issueRef, proposalRef := proposalOf(t, bob, alice, "Crash "+branch)
		if out := Accept(gitmsg.ReadWorkspace(bob), withBranch(proposalRef, branch)); !out.Success {
			t.Errorf("Accept(@%s): %s (%s)", branch, out.Error.Message, out.Error.Code)
			continue
		}
		if out := Accept(gitmsg.ReadWorkspace(bob), proposalRef); out.Success || out.Error.Code != "ALREADY_ACCEPTED" {
			t.Errorf("Accept(@%s) then Accept of the stored text: want ALREADY_ACCEPTED, got success=%v", branch, out.Success)
		}
		if n := markerRows(t, "core_edit_acceptances", proposalRef); n != 1 {
			t.Errorf("acceptance rows after Accept(@%s) = %d, want 1", branch, n)
		}
		if got := pm.GetIssue(gitmsg.Workspace{}, issueRef); got.Data.HasProposedEdits || got.Data.State != pm.StateClosed {
			t.Errorf("after Accept(@%s): proposed=%v state=%q, want no marker and closed", branch, got.Data.HasProposedEdits, got.Data.State)
		}
	}
}

// TestDecline_referenceWithAnotherBranch checks that a proposal is declined by the repository and the hash of its edit: a reference with @main is declined, a second text of the edit is already declined, and one decline ref and one row exist.
func TestDecline_referenceWithAnotherBranch(t *testing.T) {
	setupCache(t)
	bob := cloneAs(t, initBareOrigin(t), "bob", "bob@test.com")
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	issueRef, proposalRef := proposalOf(t, bob, alice, "Crash")
	if out := Decline(gitmsg.ReadWorkspace(bob), withBranch(proposalRef, "main")); !out.Success {
		t.Fatalf("Decline(@main): %s (%s)", out.Error.Message, out.Error.Code)
	}
	for _, ref := range []string{proposalRef, withBranch(proposalRef, "")} {
		if out := Decline(gitmsg.ReadWorkspace(bob), ref); out.Success || out.Error.Code != "ALREADY_DECLINED" {
			t.Errorf("Decline(%s) after Decline(@main): want ALREADY_DECLINED, got success=%v", ref, out.Success)
		}
	}
	if n := markerRows(t, "core_edit_declines", proposalRef); n != 1 {
		t.Errorf("decline rows = %d, want 1", n)
	}
	if got := pm.GetIssue(gitmsg.Workspace{}, issueRef); got.Data.HasProposedEdits {
		t.Error("after Decline(@main): the proposed-edit marker stays")
	}
	refs, err := git.ExecGit(bob, []string{"for-each-ref", "--format=%(contents:subject)", gitmsg.DeclinesRefPrefix})
	if err != nil {
		t.Fatalf("for-each-ref: %v", err)
	}
	if subjects := strings.Fields(refs.Stdout); len(subjects) != 1 || subjects[0] != proposalRef {
		t.Errorf("decline refs = %v, want one with the subject %s", subjects, proposalRef)
	}
}
