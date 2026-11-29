// declines_test.go - Tests for the decline predicate
package cache

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestHasDecline asserts the predicate is false until RecordDecline, and only for the edit recorded.
func TestHasDecline(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://github.com/test/repo", "abc123def456"

	has, err := HasDecline(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("HasDecline() error = %v", err)
	}
	if has {
		t.Error("HasDecline() = true for an edit that was never declined")
	}

	if err := RecordDecline(protocol.CommitKey{RepoURL: repoURL, Hash: hash}); err != nil {
		t.Fatalf("RecordDecline() error = %v", err)
	}
	has, err = HasDecline(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("HasDecline() error = %v", err)
	}
	if !has {
		t.Error("HasDecline() = false after RecordDecline")
	}

	other, err := HasDecline(protocol.CommitKey{RepoURL: repoURL, Hash: "999999999999"})
	if err != nil {
		t.Fatalf("HasDecline() error = %v", err)
	}
	if other {
		t.Error("HasDecline() = true for another edit in the same repository")
	}
}
