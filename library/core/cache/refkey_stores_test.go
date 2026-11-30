// refkey_stores_test.go - Tests that each store of an edits or accepts reference gives the columns of resolve.RefKey
package cache

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// versionColumns reads the canonical columns of the version row of an edit, empty when it has none.
func versionColumns(t *testing.T, editHash string) string {
	t.Helper()
	got, err := QueryLocked(func(db *sql.DB) (string, error) {
		var repo, hash, branch string
		err := db.QueryRow(`SELECT canonical_repo_url, canonical_hash, canonical_branch FROM core_commits_version WHERE edit_hash = ?`, editHash).Scan(&repo, &hash, &branch)
		if err == sql.ErrNoRows {
			return "", nil
		}
		return repo + " " + hash + " " + branch, err
	})
	if err != nil {
		t.Fatalf("read version of %s: %v", editHash, err)
	}
	return got
}

// TestVersionStores_refKey checks that the edits and accepts stores read a proposal reference whose hint ParseRef refuses, and keep the hint, or the branch of the edit when the reference has none.
func TestVersionStores_refKey(t *testing.T) {
	const own, fork, canonical, proposal = "https://example.com/team/repo", "https://example.com/team/fork", "c0ffee000001", "c0ffee000002"
	msg := func(fields string) string {
		return "Edit\n\nGitMsg: ext=\"social\"; type=\"post\"; " + fields + "; v=\"0.1.0\""
	}
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	insert := func(t *testing.T, repo, hash, branch, message string) {
		t.Helper()
		if err := InsertCommits([]Commit{{Hash: hash, RepoURL: protocol.RepoID(repo), Branch: branch, Message: message, Timestamp: at}}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", hash, err)
		}
	}
	cases := []struct {
		name, ref, want string
		store           func(t *testing.T, edit, message string)
	}{
		{"InsertCommits keeps a hint with +", fork + "#commit:" + canonical + "@feature+x", fork + " " + canonical + " feature+x", func(t *testing.T, edit, message string) {
			insert(t, fork, canonical, "main", "Original")
			insert(t, own, edit, "gitmsg/social", message)
		}},
		{"InsertCommits takes the branch of the edit for an empty hint", fork + "#commit:" + canonical + "@", fork + " " + canonical + " gitmsg/social", func(t *testing.T, edit, message string) {
			insert(t, fork, canonical, "main", "Original")
			insert(t, own, edit, "gitmsg/social", message)
		}},
		{"ProcessVersionFromHeader keeps a hint with +", fork + "#commit:" + canonical + "@feature+x", fork + " " + canonical + " feature+x", func(t *testing.T, edit, message string) {
			insert(t, fork, canonical, "main", "Original")
			ProcessVersionFromHeader(protocol.ParseMessage(message), RowKey{CommitKey: protocol.CommitKey{RepoURL: own, Hash: edit}, Branch: "gitmsg/social"})
		}},
		{"ReconcileVersions keeps a hint with +", fork + "#commit:" + canonical + "@feature+x", fork + " " + canonical + " feature+x", func(t *testing.T, edit, message string) {
			insert(t, own, edit, "gitmsg/social", message)
			insert(t, fork, canonical, "main", "Original")
			if _, err := ReconcileVersions(); err != nil {
				t.Fatalf("ReconcileVersions: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			const edit = "e0ffee000001"
			tc.store(t, edit, msg(`edits="`+tc.ref+`"`))
			if got := versionColumns(t, edit); got != tc.want {
				t.Errorf("version of the edit = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("ProcessVersionFromHeader records an accepts reference with a hint with +", func(t *testing.T) {
		setupTestDB(t)
		insert(t, own, canonical, "main", "Original")
		ProcessVersionFromHeader(protocol.ParseMessage(msg(`edits="#commit:`+canonical+`@main"; accepts="`+fork+`#commit:`+proposal+`@feature+x"`)), RowKey{CommitKey: protocol.CommitKey{RepoURL: own, Hash: "e0ffee000002"}, Branch: "main"})
		if accepted, err := HasAcceptance(protocol.CommitKey{RepoURL: fork, Hash: proposal}); err != nil || !accepted {
			t.Errorf("HasAcceptance() = %v, %v, want the acceptance of the proposal", accepted, err)
		}
	})
	t.Run("ProcessVersionFromHeader reads a relative accepts reference in the repository of the edit", func(t *testing.T) {
		setupTestDB(t)
		insert(t, own, canonical, "main", "Original")
		ProcessVersionFromHeader(protocol.ParseMessage(msg(`edits="#commit:`+canonical+`@main"; accepts="#commit:`+proposal+`@main"`)), RowKey{CommitKey: protocol.CommitKey{RepoURL: own, Hash: "e0ffee000003"}, Branch: "main"})
		if accepted, err := HasAcceptance(protocol.CommitKey{RepoURL: own, Hash: proposal}); err != nil || !accepted {
			t.Errorf("HasAcceptance() = %v, %v, want the acceptance under the repository of the edit", accepted, err)
		}
	})
}
