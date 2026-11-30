// resolved_test.go - the message aliases every extension's resolved view projects
package cache

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestResolvedViews_projectRawMessage holds the five extension schemas to the raw_message alias ResolvedCommonColumns scans.
func TestResolvedViews_projectRawMessage(t *testing.T) {
	if !strings.Contains(ResolvedCommonColumns, "v.raw_message") {
		t.Fatalf("ResolvedCommonColumns selects no raw_message: %s", ResolvedCommonColumns)
	}
	for _, ext := range []string{"memo", "pm", "release", "review", "social"} {
		path := filepath.Join("..", "..", "extensions", ext, "schema.go")
		schema, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !strings.Contains(string(schema), "AS raw_message") {
			t.Errorf("%s: the resolved view projects no raw_message", path)
		}
		if strings.Contains(string(schema), "original_message") {
			t.Errorf("%s: the resolved view still projects original_message", path)
		}
	}
}

// TestItemCandidates_liveAndStale checks the split of ItemCandidates on real rows: a live row, a virtual row and an item with a live and a stale row are live, an item with only stale rows is stale, a retracted item is none, and an edit counts by its item.
func TestItemCandidates_liveAndStale(t *testing.T) {
	setupTestDB(t)
	const repo = "https://example.com/team/repo"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	rows := []struct{ hash, branch string }{
		{"aa0000000001", "main"}, {"aa0000000003", "old"}, {"aa0000000004", "main"}, {"aa0000000004", "old"},
		{"aa0000000005", "main"}, {"bb0000000001", "main"}, {"aa0000000006", "main"}, {"bb0000000002", "main"}, {"aa0000000007", "main"},
	}
	commits := make([]Commit, 0, len(rows))
	for _, row := range rows {
		commits = append(commits, Commit{Hash: row.hash, RepoURL: repo, Branch: row.branch, Message: "m", Timestamp: at})
	}
	if err := InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := UpsertVirtualCommit(db, VirtualCommit{RepoURL: repo, Hash: "aa0000000002", Branch: "main", Message: "v", Timestamp: at})
		return err
	}); err != nil {
		t.Fatalf("UpsertVirtualCommit: %v", err)
	}
	for _, edit := range []struct{ edit, item string }{{"aa0000000006", "bb0000000001"}, {"aa0000000007", "bb0000000002"}} {
		if err := InsertVersion(RowKey{CommitKey: protocol.CommitKey{RepoURL: repo, Hash: edit.edit}, Branch: "main"}, protocol.ResolvedRef{RepoURL: repo, Hash: edit.item, Branch: "main"}, false); err != nil {
			t.Fatalf("InsertVersion: %v", err)
		}
	}
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE branch = 'old'`)
		if err == nil {
			_, err = db.Exec(`UPDATE core_commits SET is_retracted = 1 WHERE hash IN ('aa0000000005', 'bb0000000002')`)
		}
		return err
	}); err != nil {
		t.Fatalf("mark rows: %v", err)
	}
	live, stale, err := ItemCandidates("core_commits", "", nil, "", "aa")
	if err != nil {
		t.Fatalf("ItemCandidates: %v", err)
	}
	hashes := func(keys []protocol.CommitKey) []string {
		out := make([]string, 0, len(keys))
		for _, key := range keys {
			out = append(out, key.Hash)
		}
		return out
	}
	if got, want := hashes(live), []string{"aa0000000001", "aa0000000002", "aa0000000004", "aa0000000006"}; !slices.Equal(got, want) {
		t.Errorf("live = %v, want %v", got, want)
	}
	if got, want := hashes(stale), []string{"aa0000000003"}; !slices.Equal(got, want) {
		t.Errorf("stale = %v, want %v", got, want)
	}
}

// TestItemCandidates_manyRepositories checks that ItemCandidates gives each repository of a hash that more than 50 repositories hold, and that a match count over the cap is an error, not a cut.
func TestItemCandidates_manyRepositories(t *testing.T) {
	setupTestDB(t)
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	commits := make([]Commit, 0, itemCandidateCap+1)
	for i := range itemCandidateCap + 1 {
		commits = append(commits, Commit{Hash: "cc0000000001", RepoURL: protocol.RepoID(fmt.Sprintf("https://example.com/r%04d/repo", i)), Branch: "main", Message: "m", Timestamp: at})
	}
	if err := InsertCommits(commits[:52]); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	live, _, err := ItemCandidates("core_commits", "", nil, "", "cc0000000001")
	if err != nil || len(live) != 52 || live[51].RepoURL != commits[51].RepoURL {
		t.Fatalf("ItemCandidates() = %d keys, %v, want the 52 repositories", len(live), err)
	}
	if err := InsertCommits(commits[52:]); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, _, err := ItemCandidates("core_commits", "", nil, "", "cc0000000001"); err == nil || !strings.Contains(err.Error(), "give a reference with a repository") {
		t.Errorf("ItemCandidates() over the cap = %v, want an error that asks for a repository", err)
	}
	if _, _, err := ItemCandidates("core_commits", "", nil, "", "cc"); err == nil || !strings.Contains(err.Error(), "use a longer prefix") {
		t.Errorf("ItemCandidates() of a prefix over the cap = %v, want an error that asks for a longer prefix", err)
	}
}
