// acceptances_test.go - Tests for the acceptance predicate
package cache

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestHasAcceptance asserts the predicate is false until RecordAcceptance, and only for the edit recorded.
func TestHasAcceptance(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://github.com/test/repo", "abc123def456"

	has, err := HasAcceptance(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("HasAcceptance() error = %v", err)
	}
	if has {
		t.Error("HasAcceptance() = true for an edit that was never accepted")
	}

	if err := RecordAcceptance(protocol.CommitKey{RepoURL: repoURL, Hash: hash}); err != nil {
		t.Fatalf("RecordAcceptance() error = %v", err)
	}
	has, err = HasAcceptance(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("HasAcceptance() error = %v", err)
	}
	if !has {
		t.Error("HasAcceptance() = false after RecordAcceptance")
	}

	other, err := HasAcceptance(protocol.CommitKey{RepoURL: repoURL, Hash: "999999999999"})
	if err != nil {
		t.Fatalf("HasAcceptance() error = %v", err)
	}
	if other {
		t.Error("HasAcceptance() = true for another edit in the same repository")
	}
}

// TestRecordEditMarker_existingRowStays checks that a marker row under another branch stays and matches the edit, and that a second record writes no second row, for an acceptance and a decline.
func TestRecordEditMarker_existingRowStays(t *testing.T) {
	setupTestDB(t)
	const repo, hash = "https://example.com/f/fork", "ab12cd34ef56"
	key := protocol.CommitKey{RepoURL: repo, Hash: hash}
	if err := InsertCommits([]Commit{{Hash: hash, RepoURL: repo, Branch: "main", Message: "A proposal", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	for table, record := range map[string]func(protocol.CommitKey) error{"core_edit_acceptances": RecordAcceptance, "core_edit_declines": RecordDecline} {
		if err := ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO `+table+` (edit_repo_url, edit_hash, edit_branch) VALUES (?, ?, 'old')`, repo, hash)
			return err
		}); err != nil {
			t.Fatalf("insert into %s: %v", table, err)
		}
		if err := record(key); err != nil {
			t.Fatalf("record into %s: %v", table, err)
		}
		branches, err := QueryLocked(func(db *sql.DB) ([]string, error) {
			rows, err := db.Query(`SELECT edit_branch FROM `+table+` WHERE edit_repo_url = ? AND edit_hash = ?`, repo, hash)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			var out []string
			for rows.Next() {
				var b string
				if err := rows.Scan(&b); err != nil {
					return nil, err
				}
				out = append(out, b)
			}
			return out, rows.Err()
		})
		if err != nil || len(branches) != 1 || branches[0] != "old" {
			t.Errorf("%s rows = %v, %v, want the one row under old", table, branches, err)
		}
		if found, err := hasEditMarker(table, key); err != nil || !found {
			t.Errorf("hasEditMarker(%s) = %v, %v, want the row under old to match", table, found, err)
		}
	}
}
