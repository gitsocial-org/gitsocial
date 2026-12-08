// acceptances_test.go - Tests of the state of a proposal and of the has_proposed column
package cache

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestProposalState_acceptHasPriority: an edit is pending with no marker, declined after RecordDecline, accepted after RecordAcceptance also when it was declined, and a marker of one edit leaves another edit pending.
func TestProposalState_acceptHasPriority(t *testing.T) {
	setupTestDB(t)
	key := protocol.CommitKey{RepoURL: "https://example.com/test/repo", Hash: "abc123def456"}
	other := protocol.CommitKey{RepoURL: key.RepoURL, Hash: "999999999999"}
	steps := []struct {
		record func(protocol.CommitKey) error
		want   string
	}{{nil, ProposalPending}, {RecordDecline, ProposalDeclined}, {RecordAcceptance, ProposalAccepted}}
	for _, step := range steps {
		if step.record != nil {
			if err := step.record(key); err != nil {
				t.Fatalf("record: %v", err)
			}
		}
		if got := ProposalState(key); got != step.want {
			t.Errorf("ProposalState = %q, want %q", got, step.want)
		}
	}
	if got := ProposalState(other); got != ProposalPending {
		t.Errorf("ProposalState of another edit = %q, want pending", got)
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

// TestHasProposedColumn_equalsProposalState: for each state of the edits of an item, the has_proposed column on core_commits is true when ProposalState gives pending, and only then, for an edit of another repository.
func TestHasProposedColumn_equalsProposalState(t *testing.T) {
	const own, fork = "https://example.com/team/repo", "https://example.com/fork/repo"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		marks []string // the marks of each proposal: "", "decline", "accept" or "decline accept"
		want  bool
	}{{"no row", nil, false}, {"a proposal", []string{""}, true}, {"declined", []string{"decline"}, false}, {"accepted", []string{"accept"}, false},
		{"declined then accepted", []string{"decline accept"}, false}, {"two proposals with one accepted", []string{"accept", ""}, true}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupTestDB(t)
			const item = "cc0000000001"
			commits := []Commit{{Hash: item, RepoURL: own, Branch: "main", Message: "Item", Timestamp: at}}
			edits := make([]protocol.CommitKey, len(c.marks))
			for i := range c.marks {
				edits[i] = protocol.CommitKey{RepoURL: fork, Hash: fmt.Sprintf("ee000000000%d", i)}
				commits = append(commits, Commit{Hash: edits[i].Hash, RepoURL: fork, Branch: "main", Message: "Proposal", Timestamp: at.Add(time.Duration(i+1) * time.Second)})
			}
			if err := InsertCommits(commits); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			pending := false
			for i, edit := range edits {
				if err := InsertVersion(RowKey{CommitKey: edit, Branch: "main"}, protocol.ResolvedRef{RepoURL: own, Hash: item, Branch: "main"}, false); err != nil {
					t.Fatalf("InsertVersion: %v", err)
				}
				for _, mark := range strings.Fields(c.marks[i]) {
					record := map[string]func(protocol.CommitKey) error{"decline": RecordDecline, "accept": RecordAcceptance}[mark]
					if err := record(edit); err != nil {
						t.Fatalf("%s: %v", mark, err)
					}
				}
				pending = pending || ProposalState(edit) == ProposalPending
			}
			column, err := QueryLocked(func(db *sql.DB) (bool, error) {
				var has bool
				err := db.QueryRow(`SELECT `+HasProposedColumn("c")+` FROM core_commits c WHERE c.repo_url = ? AND c.hash = ?`, own, item).Scan(&has)
				return has, err
			})
			if err != nil || column != pending || pending != c.want {
				t.Errorf("has_proposed = %v, %v, pending of ProposalState = %v, want both %v", column, err, pending, c.want)
			}
		})
	}
}
