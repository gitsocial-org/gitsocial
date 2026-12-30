// commits_test.go - Tests for commit storage and retrieval
package cache

import (
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

func TestInsertCommits_empty(t *testing.T) {
	setupTestDB(t)
	if err := InsertCommits(nil); err != nil {
		t.Errorf("InsertCommits(nil) error = %v", err)
	}
}

func TestInsertCommits_basic(t *testing.T) {
	setupTestDB(t)

	commits := []Commit{
		{
			Hash:        "abc123456789",
			RepoURL:     "https://github.com/user/repo",
			Branch:      "main",
			AuthorName:  "Alice",
			AuthorEmail: "alice@example.com",
			Message:     "First commit",
			Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
		},
		{
			Hash:        "def456789abc",
			RepoURL:     "https://github.com/user/repo",
			Branch:      "main",
			AuthorName:  "Bob",
			AuthorEmail: "bob@example.com",
			Message:     "Second commit",
			Timestamp:   time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
		},
	}

	if err := InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}

	// Verify commits exist
	meta, err := GetRepositoryFetchMeta("https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetRepositoryFetchMeta() error = %v", err)
	}
	if meta.CommitCount != 2 {
		t.Errorf("CommitCount = %d, want 2", meta.CommitCount)
	}
}

// TestInsertCommits_emptyBranchFails pins the schema invariant: a commit with an empty branch fails the call, and no commit of the call is inserted.
func TestInsertCommits_emptyBranchFails(t *testing.T) {
	setupTestDB(t)
	err := InsertCommits([]Commit{
		{Hash: "abc123456789", RepoURL: "https://github.com/user/repo", Branch: "main", Message: "valid", Timestamp: time.Now().UTC()},
		{Hash: "def456789abc", RepoURL: "https://github.com/user/repo", Branch: "", Message: "no branch", Timestamp: time.Now().UTC()},
	})
	if err == nil {
		t.Fatal("InsertCommits() with an empty branch error = nil, want an error")
	}
	var n int
	if err := DB().QueryRow(`SELECT COUNT(*) FROM core_commits`).Scan(&n); err != nil {
		t.Fatalf("count core_commits: %v", err)
	}
	if n != 0 {
		t.Errorf("core_commits rows = %d, want 0", n)
	}
}

// TestSchema_rejectsEmptyBranch pins the schema invariant: a direct insert with an empty branch fails the CHECK in each table that has it.
func TestSchema_rejectsEmptyBranch(t *testing.T) {
	setupTestDB(t)
	inserts := map[string]string{
		"core_commits":           `INSERT INTO core_commits (repo_url, hash, branch, message, timestamp) VALUES ('https://github.com/user/repo', 'abc123456789', '', 'm', '2025-10-21T12:00:00Z')`,
		"core_list_repositories": `INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES ('/ws', 'reading', 'https://github.com/user/repo', '')`,
	}
	for table, insert := range inserts {
		_, err := DB().Exec(insert)
		if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("insert into %s with an empty branch error = %v, want the CHECK constraint", table, err)
		}
	}
}

func TestInsertCommits_duplicateIgnored(t *testing.T) {
	setupTestDB(t)

	commit := Commit{
		Hash:      "abc123456789",
		RepoURL:   "https://github.com/user/repo",
		Branch:    "main",
		Message:   "Original message",
		Timestamp: time.Now().UTC(),
	}

	InsertCommits([]Commit{commit})
	commit.Message = "Updated message"
	InsertCommits([]Commit{commit}) // should be ignored (INSERT OR IGNORE)

	meta, _ := GetRepositoryFetchMeta("https://github.com/user/repo")
	if meta.CommitCount != 1 {
		t.Errorf("Duplicate insert should be ignored, got count = %d", meta.CommitCount)
	}
}

func TestInsertCommits_notOpen(t *testing.T) {
	Reset()
	err := InsertCommits([]Commit{{Hash: "abc", RepoURL: "url", Branch: "main", Message: "msg", Timestamp: time.Now()}})
	if err != ErrNotOpen {
		t.Errorf("InsertCommits() error = %v, want ErrNotOpen", err)
	}
}

func TestGetContributors(t *testing.T) {
	setupTestDB(t)

	commits := []Commit{
		{Hash: "aaa111222333", RepoURL: "https://github.com/user/repo", Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@example.com", Message: "m1", Timestamp: time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC)},
		{Hash: "bbb111222333", RepoURL: "https://github.com/user/repo", Branch: "main", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "m2", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
	}
	InsertCommits(commits)

	contributors, err := GetContributors("https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetContributors() error = %v", err)
	}
	if len(contributors) != 2 {
		t.Fatalf("len(contributors) = %d, want 2", len(contributors))
	}
	// Bob should be first (most recent)
	if contributors[0].Name != "Bob" {
		t.Errorf("contributors[0].Name = %q, want Bob", contributors[0].Name)
	}
}

func TestGetAllContributors(t *testing.T) {
	setupTestDB(t)

	commits := []Commit{
		{Hash: "aaa111222333", RepoURL: "https://github.com/user/repo1", Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@example.com", Message: "m1", Timestamp: time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC)},
		{Hash: "bbb111222333", RepoURL: "https://github.com/user/repo2", Branch: "main", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "m2", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
	}
	InsertCommits(commits)

	contributors, err := GetAllContributors()
	if err != nil {
		t.Fatalf("GetAllContributors() error = %v", err)
	}
	if len(contributors) != 2 {
		t.Errorf("len(contributors) = %d, want 2", len(contributors))
	}
}

func TestFilterUnfetchedCommits(t *testing.T) {
	setupTestDB(t)

	InsertCommits([]Commit{
		{Hash: "aaa111222333", RepoURL: "https://github.com/user/repo", Branch: "main", Message: "m1", Timestamp: time.Now().UTC()},
	})

	unfetched, err := FilterUnfetchedCommits("https://github.com/user/repo", "main", []string{"aaa111222333", "bbb222333444"})
	if err != nil {
		t.Fatalf("FilterUnfetchedCommits() error = %v", err)
	}
	if len(unfetched) != 1 {
		t.Fatalf("len(unfetched) = %d, want 1", len(unfetched))
	}
	if unfetched[0] != "bbb222333444" {
		t.Errorf("unfetched[0] = %q, want %q", unfetched[0], "bbb222333444")
	}
}

func TestFilterUnfetchedCommits_empty(t *testing.T) {
	setupTestDB(t)
	unfetched, err := FilterUnfetchedCommits("https://github.com/user/repo", "main", nil)
	if err != nil {
		t.Fatalf("FilterUnfetchedCommits() error = %v", err)
	}
	if unfetched != nil {
		t.Errorf("Expected nil for empty input, got %v", unfetched)
	}
}

func TestFilterUnfetchedCommits_notOpen(t *testing.T) {
	Reset()
	_, err := FilterUnfetchedCommits("https://github.com/user/repo", "main", []string{"abc"})
	if err != ErrNotOpen {
		t.Errorf("FilterUnfetchedCommits() error = %v, want ErrNotOpen", err)
	}
}

func TestGetContributors_notOpen(t *testing.T) {
	Reset()
	_, err := GetContributors("https://github.com/user/repo")
	if err != ErrNotOpen {
		t.Errorf("GetContributors() error = %v, want ErrNotOpen", err)
	}
}

func TestGetAllContributors_notOpen(t *testing.T) {
	Reset()
	_, err := GetAllContributors()
	if err != ErrNotOpen {
		t.Errorf("GetAllContributors() error = %v, want ErrNotOpen", err)
	}
}

func TestInsertCommits_withEditsAndCanonical(t *testing.T) {
	setupTestDB(t)

	// Insert canonical commit first
	InsertCommits([]Commit{
		{Hash: "aabb00112233", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message: "Original\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
	})

	// Insert edit with workspace-relative ref (no repo URL, no branch) to cover both fallbacks
	InsertCommits([]Commit{
		{Hash: "ccdd44556677", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message:   "Edited\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:aabb00112233\"; v=\"0.1.0\"",
			Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC)},
	})

	// Verify version record was created
	v, err := GetCanonical(protocol.CommitKey{RepoURL: "https://github.com/user/repo", Hash: "ccdd44556677"})
	if err != nil {
		t.Fatalf("GetCanonical() error = %v", err)
	}
	if v == nil || v.Canonical.Hash != "aabb00112233" {
		t.Errorf("GetCanonical() of the edit = %+v, want the canonical after InsertCommits with edits field", v)
	}
}

// TestInsertCommits_withEditsCanonicalMissing holds that an edit of a canonical with no row writes its own row and no version row.
func TestInsertCommits_withEditsCanonicalMissing(t *testing.T) {
	setupTestDB(t)
	err := InsertCommits([]Commit{
		{Hash: "ccdd44556677", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message:   "Edited\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:aabb00112233\"; v=\"0.1.0\"",
			Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	commits := tableRows(t, `SELECT repo_url || ' ' || hash || ' ' || branch || ' edits=' || COALESCE(edits, '') || ' edit=' || is_edit_commit || ' virtual=' || is_virtual || ' has_edits=' || has_edits || ' retracted=' || is_retracted || ' resolved=' || COALESCE(resolved_message, '') FROM core_commits ORDER BY repo_url, hash, branch`)
	want := []string{"https://github.com/user/repo ccdd44556677 main edits=#commit:aabb00112233 edit=1 virtual=0 has_edits=0 retracted=0 resolved="}
	if !reflect.DeepEqual(commits, want) {
		t.Errorf("core_commits = %q, want %q", commits, want)
	}
	if versions := tableRows(t, `SELECT edit_hash || ' ' || canonical_hash FROM core_commits_version`); len(versions) != 0 {
		t.Errorf("core_commits_version = %q, want no row when the canonical is not in the cache", versions)
	}
}

// tableRows returns the text of each row of a query that selects one text column.
func tableRows(t *testing.T, query string) []string {
	t.Helper()
	rows, err := DB().Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func TestInsertCommits_withNonGitMsgMessage(t *testing.T) {
	setupTestDB(t)

	// A plain commit without GitMsg header — no edits extraction
	InsertCommits([]Commit{
		{Hash: "plain1234567", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message: "Just a plain commit message without any header", Timestamp: time.Now().UTC()},
	})

	meta, _ := GetRepositoryFetchMeta("https://github.com/user/repo")
	if meta.CommitCount != 1 {
		t.Errorf("CommitCount = %d, want 1", meta.CommitCount)
	}
}

func TestFilterUnfetchedCommits_allFetched(t *testing.T) {
	setupTestDB(t)

	InsertCommits([]Commit{
		{Hash: "aaa111222333", RepoURL: "https://github.com/user/repo", Branch: "main", Message: "m1", Timestamp: time.Now().UTC()},
		{Hash: "bbb222333444", RepoURL: "https://github.com/user/repo", Branch: "main", Message: "m2", Timestamp: time.Now().UTC()},
	})

	unfetched, err := FilterUnfetchedCommits("https://github.com/user/repo", "main", []string{"aaa111222333", "bbb222333444"})
	if err != nil {
		t.Fatalf("FilterUnfetchedCommits() error = %v", err)
	}
	if len(unfetched) != 0 {
		t.Errorf("len(unfetched) = %d, want 0", len(unfetched))
	}
}

func TestGetContributors_queryError(t *testing.T) {
	setupTestDB(t)
	ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP TABLE core_commits"); return err })
	_, err := GetContributors("https://github.com/user/repo")
	if err == nil {
		t.Error("GetContributors() should fail when table is dropped")
	}
}

func TestGetAllContributors_queryError(t *testing.T) {
	setupTestDB(t)
	ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP TABLE core_commits"); return err })
	_, err := GetAllContributors()
	if err == nil {
		t.Error("GetAllContributors() should fail when table is dropped")
	}
}

func TestFilterUnfetchedCommits_queryError(t *testing.T) {
	setupTestDB(t)
	ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP TABLE core_commits"); return err })
	_, err := FilterUnfetchedCommits("https://github.com/user/repo", "main", []string{"abc"})
	if err == nil {
		t.Error("FilterUnfetchedCommits() should fail when table is dropped")
	}
}

func TestInsertCommits_prepareError(t *testing.T) {
	setupTestDB(t)
	ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP TABLE core_commits"); return err })
	err := InsertCommits([]Commit{{Hash: "abc", RepoURL: "url", Branch: "main", Message: "msg", Timestamp: time.Now()}})
	if err == nil {
		t.Error("InsertCommits() should fail when table is dropped")
	}
}

func TestGetRepositoryFetchMeta_queryError(t *testing.T) {
	setupTestDB(t)
	ExecLocked(func(db *sql.DB) error { _, err := db.Exec("DROP TABLE core_commits"); return err })
	_, err := GetRepositoryFetchMeta("https://github.com/user/repo")
	if err == nil {
		t.Error("GetRepositoryFetchMeta() should fail when table is dropped")
	}
}

func TestInsertCommits_withEditsRetracted(t *testing.T) {
	setupTestDB(t)

	// Insert canonical commit first
	InsertCommits([]Commit{
		{Hash: "aabb00112233", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message: "Original\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
	})

	// Insert retracted edit
	InsertCommits([]Commit{
		{Hash: "eeff88990011", RepoURL: "https://github.com/user/repo", Branch: "main",
			Message:   "Retracted\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:aabb00112233\"; retracted=\"true\"; v=\"0.1.0\"",
			Timestamp: time.Date(2025, 10, 21, 14, 0, 0, 0, time.UTC)},
	})

	// Verify version was created with retracted flag
	v, err := GetCanonical(protocol.CommitKey{RepoURL: "https://github.com/user/repo", Hash: "eeff88990011"})
	if err != nil {
		t.Fatalf("GetCanonical() error = %v", err)
	}
	if v == nil {
		t.Fatal("GetCanonical() returned nil, expected version record")
	}
	if !v.IsRetracted {
		t.Error("IsRetracted should be true")
	}
}

// staleByBranch returns, per branch, whether the row of a hash in the test repository is stale.
func staleByBranch(t *testing.T, hash string) map[string]bool {
	t.Helper()
	repoURL := "https://github.com/user/repo"
	stale, err := QueryLocked(func(db *sql.DB) (map[string]bool, error) {
		rows, err := db.Query("SELECT branch, stale_since IS NOT NULL FROM core_commits WHERE repo_url = ? AND hash = ?", repoURL, hash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make(map[string]bool)
		for rows.Next() {
			var branch string
			var isStale bool
			if err := rows.Scan(&branch, &isStale); err != nil {
				return nil, err
			}
			out[branch] = isStale
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("query stale rows: %v", err)
	}
	return stale
}

func TestMarkCommitsStaleByHome_rowIsLiveOnlyUnderItsHome(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	now := time.Now()
	if err := InsertCommits([]Commit{
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "feature/x", Message: "moved", Timestamp: now},
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "moved", Timestamp: now},
		{Hash: "bbb222222222", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "gone", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	staled, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{"aaa111111111": "main"}, nil)
	if err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	if staled != 2 {
		t.Errorf("staled = %d, want 2", staled)
	}
	moved := staleByBranch(t, "aaa111111111")
	if moved["main"] || !moved["feature/x"] {
		t.Errorf("stale by branch = %v, want main live and feature/x stale", moved)
	}
	if gone := staleByBranch(t, "bbb222222222"); !gone["main"] {
		t.Errorf("a commit with no home is not stale: %v", gone)
	}
	// The home moves back: the old row is live again and the other goes stale.
	if _, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{"aaa111111111": "feature/x"}, nil); err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	back := staleByBranch(t, "aaa111111111")
	if !back["main"] || back["feature/x"] {
		t.Errorf("stale by branch = %v, want feature/x live and main stale", back)
	}
}

// TestReadState_branchFree checks that the read state of a commit holds on each of its branch rows and on its copy in a second repository, that a row that was only sent is unread, and that a follow is read per repository.
func TestReadState_branchFree(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	now := time.Now()
	if err := InsertCommits([]Commit{
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "feature/x", Message: "moved", Timestamp: now},
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "moved", Timestamp: now},
		{Hash: "bbb111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "sent", Timestamp: now},
		{Hash: "aaa111111111", RepoURL: "https://github.com/fork/repo", Branch: "main", Message: "moved", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_notification_state (repo_url, hash, sent_at, read_at) VALUES
			(?, 'aaa111111111', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'), (?, 'bbb111111111', '2026-01-01T00:00:00Z', NULL),
			(?, 'follow', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, repoURL, repoURL, repoURL)
		return err
	}); err != nil {
		t.Fatalf("insert state: %v", err)
	}
	if _, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{"aaa111111111": "main", "bbb111111111": "main"}, nil); err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	got, err := QueryLocked(func(db *sql.DB) (map[string]bool, error) {
		rows, err := db.Query(`SELECT c.hash || '@' || c.branch || CASE WHEN c.repo_url = ?1 THEN '' ELSE '@fork' END, r.repo_url IS NOT NULL FROM core_commits c `+
			ReadStateJoin("r", "c.repo_url", "c.hash")+`
			UNION ALL SELECT 'follow@' || f.column1, r.repo_url IS NOT NULL FROM (VALUES (?1), ('https://github.com/fork/repo')) f `+
			ReadStateJoin("r", "f.column1", "'follow'"), repoURL)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		read := map[string]bool{}
		for rows.Next() {
			var key string
			var isRead bool
			if err := rows.Scan(&key, &isRead); err != nil {
				return nil, err
			}
			read[key] = isRead
		}
		return read, rows.Err()
	})
	if err != nil {
		t.Fatalf("query read state: %v", err)
	}
	want := map[string]bool{
		"aaa111111111@feature/x": true, "aaa111111111@main": true, "aaa111111111@main@fork": true, "bbb111111111@main": false,
		"follow@" + repoURL: true, "follow@https://github.com/fork/repo": false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read state = %v, want %v", got, want)
	}
}

// TestGetCommit_prefersLive checks that a lookup of a commit by repository and hash takes the live row before a stale one.
func TestGetCommit_prefersLive(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	now := time.Now()
	if err := InsertCommits([]Commit{
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "a-feature", Message: "moved", Timestamp: now},
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "moved", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{"aaa111111111": "main"}, nil); err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	got, err := GetCommit(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: "aaa111111111"})
	if err != nil {
		t.Fatalf("GetCommit() error = %v", err)
	}
	if got.Branch != "main" {
		t.Errorf("branch = %q, want the live row under main", got.Branch)
	}
}

// TestLiveRow_liveFirst: the live row before a stale one, a virtual row that is not stale before a stale row, a fetched row before a virtual row of the same staleness, the lower branch name of two rows of one rank, a lone virtual row, a lone stale row, and no row for an unknown commit.
func TestLiveRow_liveFirst(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	now := time.Now()
	if err := InsertCommits([]Commit{
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "a-feature", Message: "moved", Timestamp: now},
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "moved", Timestamp: now},
		{Hash: "bbb222222222", RepoURL: protocol.RepoID(repoURL), Branch: "b-gone", Message: "gone", Timestamp: now},
		{Hash: "eee555555555", RepoURL: protocol.RepoID(repoURL), Branch: "e-gone", Message: "gone", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{"aaa111111111": "main"}, nil); err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	if err := InsertCommits([]Commit{
		{Hash: "fff666666666", RepoURL: protocol.RepoID(repoURL), Branch: "z-fetched", Message: "fetched", Timestamp: now},
		{Hash: "999777777777", RepoURL: protocol.RepoID(repoURL), Branch: "b-two", Message: "two", Timestamp: now},
		{Hash: "999777777777", RepoURL: protocol.RepoID(repoURL), Branch: "a-one", Message: "two", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := ExecLocked(func(db *sql.DB) error {
		if _, err := UpsertVirtualCommit(db, VirtualCommit{RepoURL: protocol.RepoID(repoURL), Hash: "ccc333333333", Branch: "gitmsg/social", Message: "snapshot", Timestamp: now}); err != nil {
			return err
		}
		for _, row := range [][2]string{{"bbb222222222", "a-virtual"}, {"fff666666666", "a-virtual"}} {
			if _, err := db.Exec(`INSERT INTO core_commits (repo_url, hash, branch, author_name, author_email, message, timestamp, is_virtual) VALUES (?, ?, ?, '', '', '', ?, 1)`,
				repoURL, row[0], row[1], now.Format(time.RFC3339)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write virtual rows: %v", err)
	}
	cases := []struct {
		hash, branch string
		ok           bool
	}{
		{"aaa111111111", "main", true},
		{"bbb222222222", "a-virtual", true},
		{"ccc333333333", "gitmsg/social", true},
		{"eee555555555", "e-gone", true},
		{"fff666666666", "z-fetched", true},
		{"999777777777", "a-one", true},
		{"ddd444444444", "", false},
	}
	for _, tc := range cases {
		key := protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: tc.hash}
		row, ok, err := LiveRow(key)
		if err != nil {
			t.Fatalf("LiveRow(%s) error = %v", tc.hash, err)
		}
		if ok != tc.ok || row.Branch != tc.branch || (ok && row.CommitKey != key) {
			t.Errorf("LiveRow(%s) = %+v, %v, want branch %q, %v", tc.hash, row, ok, tc.branch, tc.ok)
		}
	}
}

func TestMarkCommitsStaleByHome_settledBranchIsNotRead(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	now := time.Now()
	if err := InsertCommits([]Commit{
		{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "old history", Timestamp: now},
		{Hash: "bbb222222222", RepoURL: protocol.RepoID(repoURL), Branch: "feature/x", Message: "gone", Timestamp: now},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := MarkCommitsStaleByHome(protocol.RepoID(repoURL), map[string]string{}, []string{"main"}); err != nil {
		t.Fatalf("MarkCommitsStaleByHome() error = %v", err)
	}
	if staleByBranch(t, "aaa111111111")["main"] {
		t.Error("a row of a settled branch went stale")
	}
	if !staleByBranch(t, "bbb222222222")["feature/x"] {
		t.Error("a row with no home under a branch that is not settled stayed live")
	}
}

// TestUpsertVirtualCommit_skipsWhenRowExists pins invariant 9: no virtual row is written for a hash that has a row in the repository.
func TestUpsertVirtualCommit_skipsWhenRowExists(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/user/repo"
	if err := InsertCommits([]Commit{{Hash: "aaa111111111", RepoURL: protocol.RepoID(repoURL), Branch: "main", Message: "real", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	cases := []struct {
		hash, branch string
		want         bool
	}{
		{"aaa111111111", "feature/x", false},
		{"aaa111111111", "main", false},
		{"bbb222222222", "feature/x", true},
		{"bbb222222222", "main", false},
	}
	for _, tc := range cases {
		var inserted bool
		err := ExecLocked(func(db *sql.DB) error {
			var err error
			inserted, err = UpsertVirtualCommit(db, VirtualCommit{RepoURL: protocol.RepoID(repoURL), Hash: tc.hash, Branch: tc.branch, Message: "snapshot", Timestamp: time.Now()})
			return err
		})
		if err != nil {
			t.Fatalf("UpsertVirtualCommit(%s@%s) error = %v", tc.hash, tc.branch, err)
		}
		if inserted != tc.want {
			t.Errorf("UpsertVirtualCommit(%s@%s) = %v, want %v", tc.hash, tc.branch, inserted, tc.want)
		}
	}
	if rows := staleByBranch(t, "aaa111111111"); len(rows) != 1 {
		t.Errorf("rows of a fetched hash = %v, want only the fetched row", rows)
	}
}

// TestUpsertVirtualCommit_timeInUTC: a virtual row from a section time with an offset stores the instant in UTC, as a fetched row does, so the text compare of the timestamp column orders it.
func TestUpsertVirtualCommit_timeInUTC(t *testing.T) {
	setupTestDB(t)
	at := time.Date(2025, 3, 1, 12, 0, 0, 0, time.FixedZone("", 2*3600))
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := UpsertVirtualCommit(db, VirtualCommit{RepoURL: "https://example.test/o/r", Hash: "ddd444444444", Branch: "main", Message: "snapshot", Timestamp: at})
		return err
	}); err != nil {
		t.Fatalf("UpsertVirtualCommit() error = %v", err)
	}
	ts, err := QueryLocked(func(db *sql.DB) (string, error) {
		var ts string
		return ts, db.QueryRow("SELECT timestamp FROM core_commits WHERE hash = 'ddd444444444'").Scan(&ts)
	})
	if err != nil || ts != "2025-03-01T10:00:00Z" {
		t.Errorf("timestamp of the virtual row = %q, %v, want 2025-03-01T10:00:00Z", ts, err)
	}
}

// TestDetectExtension_liveFirst pins invariant 12: the live, fetched row of a hash is the first hit, by full hash or by prefix.
func TestDetectExtension_liveFirst(t *testing.T) {
	schemaMu.Lock()
	extensionSchemas["memo"] = `CREATE TABLE IF NOT EXISTS memo_items (repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL, type TEXT, PRIMARY KEY (repo_url, hash, branch));`
	schemaMu.Unlock()
	t.Cleanup(func() {
		schemaMu.Lock()
		delete(extensionSchemas, "memo")
		schemaMu.Unlock()
	})
	setupTestDBWithAllSchemas(t)
	repoURL := "https://github.com/user/repo"
	const hash = "abcdef123456"
	if err := ExecLocked(func(db *sql.DB) error {
		for _, row := range []struct {
			branch     string
			virtual    int
			staleSince interface{}
		}{
			{"a-virtual", 1, nil},
			{"b-stale", 0, "2025-10-21T00:00:00Z"},
			{"main", 0, nil},
		} {
			if _, err := db.Exec(`INSERT INTO core_commits (repo_url, hash, branch, message, timestamp, is_virtual, stale_since) VALUES (?, ?, ?, 'm', '2025-10-20T12:00:00Z', ?, ?)`,
				repoURL, hash, row.branch, row.virtual, row.staleSince); err != nil {
				return err
			}
			if _, err := db.Exec(`INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, ?, 'post')`, repoURL, hash, row.branch); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	hits, err := DetectExtension(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: hash})
	if err != nil {
		t.Fatalf("DetectExtension() error = %v", err)
	}
	if len(hits) != 3 || hits[0].Branch != "main" {
		t.Errorf("DetectExtension() = %+v, want 3 hits with the live row under main first", hits)
	}
}

// TestHashPrefixMatch pins invariant 4: a full hash matches by equality, a prefix by a range, both in lowercase.
func TestHashPrefixMatch(t *testing.T) {
	cond, args := HashPrefixMatch("hash", "ABCDEF123456")
	if cond != "hash = ?" || len(args) != 1 || args[0] != "abcdef123456" {
		t.Errorf("HashPrefixMatch(full) = %q %v, want an equality on the lowercase hash", cond, args)
	}
	cond, args = HashPrefixMatch("c.hash", "AbC")
	if cond != "c.hash >= ? AND c.hash < ?" || len(args) != 2 || args[0] != "abc" || args[1] != "abcg" {
		t.Errorf("HashPrefixMatch(prefix) = %q %v, want a range from abc to abcg", cond, args)
	}
	if cond, args = HashPrefixMatch("hash", ""); cond != "hash = ?" || len(args) != 1 || args[0] != "" {
		t.Errorf("HashPrefixMatch(empty) = %q %v, want a term that matches no hash", cond, args)
	}
}

// TestInsertCommits_upgradesVirtualRow pins invariant 6: a fetched commit takes over its virtual row with its real fields, its labels and one FTS row.
func TestInsertCommits_upgradesVirtualRow(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://github.com/user/virtual", "f1a700000001"
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := UpsertVirtualCommit(db, VirtualCommit{RepoURL: repoURL, Hash: hash, Branch: "main", AuthorName: "Snapshot", AuthorEmail: "s@test.com", Message: "snapshot words", Timestamp: time.Now()})
		return err
	}); err != nil {
		t.Fatalf("UpsertVirtualCommit() error = %v", err)
	}
	real := "Real words\n\nGitMsg: ext=\"pm\"; type=\"issue\"; labels=\"bug\"; v=\"0.1.0\""
	if err := InsertCommits([]Commit{{Hash: hash, RepoURL: repoURL, Branch: "main", AuthorName: "Real", AuthorEmail: "real@test.com", Message: real, Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}

	var isVirtual, labelRows, ftsRows int
	var message, labels string
	if err := DB().QueryRow(`SELECT is_virtual, message, COALESCE(labels, ''),
			(SELECT COUNT(*) FROM core_labels l WHERE l.repo_url = c.repo_url AND l.hash = c.hash AND l.branch = c.branch AND l.label = 'bug'),
			(SELECT COUNT(*) FROM core_fts f WHERE f.rowid = c.rowid AND core_fts MATCH 'Real')
		FROM core_commits c WHERE repo_url = ? AND hash = ?`, repoURL, hash).Scan(&isVirtual, &message, &labels, &labelRows, &ftsRows); err != nil {
		t.Fatalf("read the row: %v", err)
	}
	if isVirtual != 0 || message != real || labels != "bug" || labelRows != 1 || ftsRows != 1 {
		t.Errorf("row after the fetch = virtual %d, labels %q, label rows %d, fts rows %d, message %q; want a real row with its labels and one FTS row", isVirtual, labels, labelRows, ftsRows, message)
	}
	var snapshotHits int
	if err := DB().QueryRow(`SELECT COUNT(*) FROM core_fts WHERE core_fts MATCH 'snapshot'`).Scan(&snapshotHits); err != nil || snapshotHits != 0 {
		t.Errorf("the snapshot text matches %d FTS rows, %v; want none", snapshotHits, err)
	}
}

func TestInsertCommits_originTimeInUTC(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/user/offset"
	msg := "Imported\n\nGitMsg: ext=\"social\"; type=\"post\"; origin-time=\"2025-10-21T14:00:00+02:00\"; v=\"0.1.0\""
	if err := InsertCommits([]Commit{
		{Hash: "0ff000000001", RepoURL: repoURL, Branch: "main", Message: msg, Timestamp: time.Date(2025, 10, 22, 0, 0, 0, 0, time.UTC)},
		{Hash: "0ff000000002", RepoURL: repoURL, Branch: "main", Message: "Plain", Timestamp: time.Date(2025, 10, 21, 12, 30, 0, 0, time.UTC)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	var originTime, first string
	if err := DB().QueryRow(`SELECT origin_time FROM core_commits WHERE hash = '0ff000000001'`).Scan(&originTime); err != nil {
		t.Fatalf("read origin_time: %v", err)
	}
	if originTime != "2025-10-21T12:00:00Z" {
		t.Errorf("origin_time = %q, want 2025-10-21T12:00:00Z", originTime)
	}
	if err := DB().QueryRow(`SELECT hash FROM core_commits WHERE repo_url = ? ORDER BY effective_timestamp LIMIT 1`, repoURL).Scan(&first); err != nil {
		t.Fatalf("read the first row: %v", err)
	}
	if first != "0ff000000001" {
		t.Errorf("first row by effective_timestamp = %s, want the imported 0ff000000001", first)
	}
}

// TestInsertCommits_unparsableOriginTime: an origin-time that does not parse is skipped, as resolve.DisplayTime skips it, so the effective time is the git time.
func TestInsertCommits_unparsableOriginTime(t *testing.T) {
	setupTestDB(t)
	msg := "Imported\n\nGitMsg: ext=\"social\"; type=\"post\"; origin-time=\"2024-06-01\"; v=\"0.1.0\""
	if err := InsertCommits([]Commit{{Hash: "0ff000000003", RepoURL: "https://github.com/user/bad", Branch: "main", Message: msg, Timestamp: time.Date(2025, 10, 22, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	var effective string
	if err := DB().QueryRow(`SELECT effective_timestamp FROM core_commits WHERE hash = '0ff000000003'`).Scan(&effective); err != nil {
		t.Fatalf("read effective_timestamp: %v", err)
	}
	if effective != "2025-10-22T00:00:00Z" {
		t.Errorf("effective_timestamp = %q, want the git time 2025-10-22T00:00:00Z", effective)
	}
}

// TestDeleteRepository_removesFTSRows pins invariant 7: the FTS rows of a deleted repository go with it, so an old text does not match a commit that reuses the rowid.
func TestDeleteRepository_removesFTSRows(t *testing.T) {
	setupTestDB(t)
	const oldRepo, newRepo = "https://github.com/user/old", "https://github.com/user/new"
	if err := InsertCommits([]Commit{{Hash: "01d000000001", RepoURL: oldRepo, Branch: "main", Message: "ancient words", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits(old) error = %v", err)
	}
	var oldRowid int64
	if err := DB().QueryRow(`SELECT rowid FROM core_commits WHERE repo_url = ?`, oldRepo).Scan(&oldRowid); err != nil {
		t.Fatalf("read the old rowid: %v", err)
	}
	if err := DeleteRepository(oldRepo); err != nil {
		t.Fatalf("DeleteRepository() error = %v", err)
	}
	if err := InsertCommits([]Commit{{Hash: "4e3000000001", RepoURL: newRepo, Branch: "main", Message: "fresh words", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits(new) error = %v", err)
	}
	var newRowid int64
	if err := DB().QueryRow(`SELECT rowid FROM core_commits WHERE repo_url = ?`, newRepo).Scan(&newRowid); err != nil {
		t.Fatalf("read the new rowid: %v", err)
	}
	if newRowid != oldRowid {
		t.Fatalf("the new commit took rowid %d, want the reused %d", newRowid, oldRowid)
	}
	var ancient, fresh int
	if err := DB().QueryRow(`SELECT (SELECT COUNT(*) FROM core_fts WHERE core_fts MATCH 'ancient'), (SELECT COUNT(*) FROM core_fts WHERE core_fts MATCH 'fresh')`).Scan(&ancient, &fresh); err != nil {
		t.Fatalf("query fts: %v", err)
	}
	if ancient != 0 || fresh != 1 {
		t.Errorf("FTS matches: ancient %d, fresh %d; want 0 and 1", ancient, fresh)
	}
}

// TestFilterUnfetchedCommits_virtualRowIsUnfetched pins invariant 6: a hash with only a virtual row is still unfetched, so the fetch reaches InsertCommits.
func TestFilterUnfetchedCommits_virtualRowIsUnfetched(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://github.com/user/virtual-filter", "f1a700000002"
	if err := ExecLocked(func(db *sql.DB) error {
		_, err := UpsertVirtualCommit(db, VirtualCommit{RepoURL: repoURL, Hash: hash, Branch: "main", Message: "snapshot", Timestamp: time.Now()})
		return err
	}); err != nil {
		t.Fatalf("UpsertVirtualCommit() error = %v", err)
	}
	if got, err := FilterUnfetchedCommits(repoURL, "main", []string{hash}); err != nil || len(got) != 1 {
		t.Errorf("FilterUnfetchedCommits() = %v, %v, want the hash", got, err)
	}
	if got, err := FilterUnfetchedCommitsByRepo(repoURL, []string{hash}); err != nil || len(got) != 1 {
		t.Errorf("FilterUnfetchedCommitsByRepo() = %v, %v, want the hash", got, err)
	}
	if err := InsertCommits([]Commit{{Hash: hash, RepoURL: repoURL, Branch: "main", Message: "real", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if got, err := FilterUnfetchedCommits(repoURL, "main", []string{hash}); err != nil || len(got) != 0 {
		t.Errorf("FilterUnfetchedCommits() after the fetch = %v, %v, want none", got, err)
	}
}

// TestContributors_oneForEachKey checks that two spellings of one email are one contributor, with the email of the latest commit, in a repository, across all repositories and in the analytics.
func TestContributors_oneForEachKey(t *testing.T) {
	setupTestDBWithAllSchemas(t)
	const repo = "https://github.com/user/case"
	now := time.Now().UTC()
	InsertCommits([]Commit{
		{Hash: "aaa111222334", RepoURL: repo, Branch: "main", AuthorName: "Bob", AuthorEmail: "Bob@Example.com", Message: "m1", Timestamp: now.Add(-2 * time.Hour)},
		{Hash: "bbb111222334", RepoURL: repo, Branch: "main", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "m2", Timestamp: now.Add(-time.Hour)},
		{Hash: "ccc111222334", RepoURL: repo, Branch: "main", AuthorName: "Carol", AuthorEmail: "carol@example.com", Message: "m3", Timestamp: now.Add(-3 * time.Hour)},
	})
	for name, read := range map[string]func() ([]resolve.Author, error){
		"GetContributors":    func() ([]resolve.Author, error) { return GetContributors(repo) },
		"GetAllContributors": GetAllContributors,
	} {
		got, err := read()
		if err != nil || len(got) != 2 || got[0].Email != "bob@example.com" || got[1].Email != "carol@example.com" {
			t.Errorf("%s() = %+v, %v, want bob@example.com, then carol@example.com", name, got, err)
		}
	}
	data, err := GetAnalytics(repo, now)
	if err != nil {
		t.Fatalf("GetAnalytics() error = %v", err)
	}
	if data.TotalContributors != 2 || len(data.Contributors) != 2 || data.Contributors[0].Count != 2 || data.Contributors[0].Email != "Bob@Example.com" {
		t.Errorf("analytics contributors = %d, %+v, want 2, the first Bob@Example.com with 2 commits", data.TotalContributors, data.Contributors)
	}
}

// TestInsertCommits_originNameOfAnAdoptedImport: the copy of an imported item keeps the origin name in origin_author_name and is the act of the adopter.
func TestInsertCommits_originNameOfAnAdoptedImport(t *testing.T) {
	setupTestDB(t)
	const ref = "https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm"
	message := "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; origin-time=\"2024-01-01T00:00:00Z\"; v=\"0.1.0\"\n" +
		"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Carol\"; email=\"carol@example.test\"; time=\"2024-01-01T00:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash"
	if err := InsertCommits([]Commit{{Hash: "c0b000000001", RepoURL: "https://example.test/team/up", Branch: "gitmsg/pm", AuthorName: "Maintainer", AuthorEmail: "maint@example.test", Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	var origin, actor, shown string
	if err := DB().QueryRow(`SELECT origin_author_name, actor_author_name, effective_author_name FROM core_commits WHERE hash = 'c0b000000001'`).Scan(&origin, &actor, &shown); err != nil {
		t.Fatalf("read the row: %v", err)
	}
	if origin != "Carol" || actor != "Maintainer" || shown != "Carol" {
		t.Errorf("origin %q, actor %q, shown %q, want Carol, Maintainer, Carol", origin, actor, shown)
	}
}
