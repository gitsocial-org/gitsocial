// items_db_test.go - Tests for release item database operations
package release

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

const releaseTestBranch = "gitmsg/release"

func insertReleaseTestCommit(t *testing.T, repoURL, hash string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     protocol.RepoID(repoURL),
		Branch:      releaseTestBranch,
		AuthorName:  "Test User",
		AuthorEmail: "test@test.com",
		Message:     "test commit",
		Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

func TestInsertReleaseItem(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "ins123456789"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)

	err := InsertReleaseItem(ReleaseItem{
		RepoURL:    protocol.RepoID(repoURL),
		Hash:       hash,
		Branch:     branch,
		Tag:        "v1.0.0",
		Version:    "1.0.0",
		Prerelease: false,
	})
	if err != nil {
		t.Fatalf("InsertReleaseItem() error = %v", err)
	}
}

func TestInsertReleaseItem_upsert(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "ups123456789"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)

	item := ReleaseItem{
		RepoURL: protocol.RepoID(repoURL),
		Hash:    hash,
		Branch:  branch,
		Tag:     "v1.0.0",
		Version: "1.0.0",
	}
	if err := InsertReleaseItem(item); err != nil {
		t.Fatalf("first InsertReleaseItem() error = %v", err)
	}
	item.Version = "1.0.1"
	if err := InsertReleaseItem(item); err != nil {
		t.Fatalf("second InsertReleaseItem() error = %v", err)
	}
}

func TestGetReleaseItem_notFound(t *testing.T) {
	setupTestDB(t)
	_, err := GetReleaseItem(protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: "nonexistent12"})
	if err == nil {
		t.Error("GetReleaseItem() should return error for non-existent item")
	}
}

func TestGetReleaseItems_filterByRepo(t *testing.T) {
	setupTestDB(t)
	branch := releaseTestBranch
	repo1 := "https://github.com/user/repo1"
	repo2 := "https://github.com/user/repo2"
	insertReleaseTestCommit(t, repo1, "r1hash123456")
	insertReleaseTestCommit(t, repo2, "r2hash123456")
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repo1), Hash: "r1hash123456", Branch: branch, Tag: "v1.0", Version: "1.0"})
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repo2), Hash: "r2hash123456", Branch: branch, Tag: "v2.0", Version: "2.0"})

	items, err := GetReleaseItems(protocol.RepoID(repo1), "", "", 0)
	if err != nil {
		t.Fatalf("GetReleaseItems() error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 item for repo1, got %d", len(items))
	}
}

func TestGetReleaseItems_limit(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	branch := releaseTestBranch
	hashes := []string{"lim1_1234567", "lim2_1234567", "lim3_1234567"}
	for _, hash := range hashes {
		insertReleaseTestCommit(t, repoURL, hash)
		InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch})
	}

	items, err := GetReleaseItems(protocol.RepoID(repoURL), branch, "", 2)
	if err != nil {
		t.Fatalf("GetReleaseItems() error = %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items with limit=2, got %d", len(items))
	}
}

func TestGetReleases_result(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "relres123456"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{
		RepoURL: protocol.RepoID(repoURL),
		Hash:    hash,
		Branch:  branch,
		Tag:     "v1.0.0",
		Version: "1.0.0",
	})

	result := GetReleases(gitmsg.Workspace{}, protocol.RepoID(repoURL), branch, "", 10)
	if !result.Success {
		t.Fatalf("GetReleases() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Fatalf("expected 1 release, got %d", len(result.Data))
	}
	if result.Data[0].Tag != "v1.0.0" {
		t.Errorf("Tag = %q, want v1.0.0", result.Data[0].Tag)
	}
}

func TestGetReleaseItemByRef(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "aef0e1234567"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch, Tag: "v1.0.0"})

	refStr := "https://github.com/test/repo#commit:" + hash + "@gitmsg/release"
	item, err := GetReleaseItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if err != nil {
		t.Fatalf("GetReleaseItemByRef() error = %v", err)
	}
	if item == nil {
		t.Fatal("GetReleaseItemByRef() returned nil")
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

func TestGetReleaseItems_viewError(t *testing.T) {
	setupTestDB(t)
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS release_items_resolved")
		return nil
	})
	_, err := GetReleaseItems("", "", "", 10)
	if err == nil {
		t.Error("should fail when view is dropped")
	}
}

func TestGetReleaseItems_scanNullError(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/scan-null"
	hash := "a0b1c2d3e4f5"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch})

	// Replace view with one that returns NULL for is_virtual (scanned into plain int)
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS release_items_resolved")
		_, err := db.Exec(`CREATE VIEW release_items_resolved AS
			SELECT r.repo_url, r.hash, r.branch,
			       r.effective_author_name AS author_name,
			       r.effective_author_email AS author_email,
			       r.effective_message AS resolved_message,
			       r.effective_timestamp AS timestamp,
			       p.tag, p.version, p.prerelease, p.artifacts, p.artifact_url,
			       p.checksums, p.signed_by,
			       r.edits, NULL as is_virtual, r.is_retracted, r.has_edits,
			       r.is_edit_commit,
			       0 as comments
			FROM core_commits r
			INNER JOIN release_items p ON r.repo_url = p.repo_url AND r.hash = p.hash AND r.branch = p.branch`)
		return err
	})

	_, err := GetReleaseItems(protocol.RepoID(repoURL), branch, "", 10)
	if err == nil {
		t.Error("should fail when view returns NULL for int column")
	}
}

func TestGetReleaseItemByRef_emptyRef(t *testing.T) {
	setupTestDB(t)
	_, err := GetReleaseItemByRef(gitmsg.Workspace{RepoURL: "https://github.com/test/repo"}, "")
	if err == nil {
		t.Error("GetReleaseItemByRef() should return error for empty ref")
	}
}

func TestGetReleaseItemByRef_workspaceRelative(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "a0be01234567"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch})

	refStr := "#commit:" + hash + "@" + branch
	item, err := GetReleaseItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if err != nil {
		t.Fatalf("GetReleaseItemByRef() error = %v", err)
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

func TestGetReleaseItemByRef_noBranch(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/repo"
	hash := "a0be11234560"
	branch := "gitmsg/release"
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch})

	refStr := repoURL + "#commit:" + hash
	item, err := GetReleaseItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if err != nil {
		t.Fatalf("GetReleaseItemByRef() error = %v", err)
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

// markStale sets stale_since on one cached row.
func markStale(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND hash = ? AND branch = ?`, repoURL, hash, branch)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
}

// insertReleaseTestCommitOn caches one commit under the given branch.
func insertReleaseTestCommitOn(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch, AuthorName: "Test User", AuthorEmail: "test@test.com",
		Message: "test commit", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

// TestGetReleases_excludesStaleCommit pins invariant 1: the release list and its count leave out a stale row.
func TestGetReleases_excludesStaleCommit(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/stale-release"
	for i, hash := range []string{"5a1e00000001", "5a1e00000002"} {
		insertReleaseTestCommit(t, repoURL, hash)
		if err := InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: releaseTestBranch, Tag: "v1." + string(rune('0'+i))}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	markStale(t, repoURL, "5a1e00000002", releaseTestBranch)

	res := GetReleases(gitmsg.Workspace{}, protocol.RepoID(repoURL), releaseTestBranch, "", 0)
	if !res.Success || len(res.Data) != 1 || res.Data[0].Tag != "v1.0" {
		t.Errorf("GetReleases() = %+v, want the one live release", res)
	}
	if count, err := CountReleases(protocol.RepoID(repoURL), releaseTestBranch); err != nil || count != 1 {
		t.Errorf("CountReleases() = %d, %v, want 1", count, err)
	}
}

// TestGetReleaseItemByRef_liveFirst pins invariant 2: a prefix lookup opens the live row of a moved release, a prefix names it before a stale-only one, and the full hash still finds the stale-only one.
func TestGetReleaseItemByRef_liveFirst(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/prefix-release"
	const moved, gone = "11fe00000001", "11fe00000002"
	for _, row := range []struct{ hash, branch string }{{moved, "feature/x"}, {moved, releaseTestBranch}, {gone, "feature/x"}} {
		insertReleaseTestCommitOn(t, repoURL, row.hash, row.branch)
		if err := InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: row.hash, Branch: row.branch, Tag: "v" + row.hash}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	markStale(t, repoURL, moved, "feature/x")
	markStale(t, repoURL, gone, "feature/x")

	if item, err := GetReleaseItemByRef(gitmsg.Workspace{}, "11fe000000"); err != nil || item.Hash != moved || item.Branch != releaseTestBranch {
		t.Errorf("a prefix of the two = %+v, %v, want the live item before the item with only stale rows", item, err)
	}
	item, err := GetReleaseItemByRef(gitmsg.Workspace{}, moved)
	if err != nil || item.Branch != releaseTestBranch {
		t.Errorf("GetReleaseItemByRef(gitmsg.Workspace{}, moved) = %+v, %v, want the live row under %s", item, err, releaseTestBranch)
	}
	item, err = GetReleaseItemByRef(gitmsg.Workspace{}, gone)
	if err != nil || item.Branch != "feature/x" {
		t.Errorf("GetReleaseItemByRef(gitmsg.Workspace{}, gone) = %+v, %v, want the stale row", item, err)
	}
}

// TestReleaseTags maps a tag and a version to the hash of their release and leaves out a release of another repository.
func TestReleaseTags(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/test/release-tags"
	insertReleaseTestCommit(t, repo, "aa0012345678")
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repo), Hash: "aa0012345678", Branch: "gitmsg/release", Tag: "v1.0.0", Version: "1.0.0"})
	insertReleaseTestCommit(t, "https://github.com/test/other", "bb0012345678")
	InsertReleaseItem(ReleaseItem{RepoURL: "https://github.com/test/other", Hash: "bb0012345678", Branch: "gitmsg/release", Tag: "v2.0.0"})
	tags, err := ReleaseTags(protocol.RepoID(repo))
	if err != nil {
		t.Fatalf("ReleaseTags: %v", err)
	}
	if tags["v1.0.0"] != "aa0012345678" || tags["1.0.0"] != "aa0012345678" || len(tags) != 2 {
		t.Errorf("tags = %v, want v1.0.0 and 1.0.0 of this repository only", tags)
	}
	insertReleaseTestCommit(t, repo, "cc0012345678")
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repo), Hash: "cc0012345678", Branch: "gitmsg/release", Tag: "release-3", Version: "v3.0.0"})
	insertReleaseTestCommit(t, repo, "dd0012345678")
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repo), Hash: "dd0012345678", Branch: "gitmsg/release", Tag: "1.0.0"})
	tags, err = ReleaseTags(protocol.RepoID(repo))
	if err != nil {
		t.Fatalf("ReleaseTags: %v", err)
	}
	if tags["3.0.0"] != "cc0012345678" || tags["v3.0.0"] != "" || tags["1.0.0"] != "dd0012345678" {
		t.Errorf("tags = %v, want the version 3.0.0 by resolve.VersionOf, and the tag 1.0.0 over the version 1.0.0 of another release", tags)
	}
}

// TestReleaseTags_tagWinsInEachOrder: the tag 1.0.0 of one release wins over the version 1.0.0 of another release, with the hash of either release first.
func TestReleaseTags_tagWinsInEachOrder(t *testing.T) {
	for _, hashes := range [][2]string{{"aa0012345678", "bb0012345678"}, {"bb0012345678", "aa0012345678"}} {
		setupTestDB(t)
		repo := "https://github.com/test/release-tags"
		tagged, versioned := hashes[0], hashes[1]
		for _, item := range []ReleaseItem{{Hash: tagged, Tag: "1.0.0"}, {Hash: versioned, Tag: "release-one", Version: "1.0.0"}} {
			insertReleaseTestCommit(t, repo, item.Hash)
			item.RepoURL, item.Branch = protocol.RepoID(repo), releaseTestBranch
			if err := InsertReleaseItem(item); err != nil {
				t.Fatalf("InsertReleaseItem() error = %v", err)
			}
		}
		tags, err := ReleaseTags(protocol.RepoID(repo))
		if err != nil {
			t.Fatalf("ReleaseTags: %v", err)
		}
		if tags["1.0.0"] != tagged || tags["release-one"] != versioned {
			t.Errorf("tags = %v, want 1.0.0 to name the release with that tag, %s", tags, tagged)
		}
	}
}

// TestGetReleases_pagesOfOneTimestamp loads five releases of one timestamp in pages of two: each release is on one page, in the order of one load with no limit.
func TestGetReleases_pagesOfOneTimestamp(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/release-pages"
	for _, hash := range []string{"c00000000000", "a00000000000", "e00000000000", "b00000000000", "d00000000000"} {
		insertReleaseTestCommit(t, repoURL, hash)
		if err := InsertReleaseItem(ReleaseItem{RepoURL: repoURL, Hash: hash, Branch: releaseTestBranch, Tag: "v" + hash[:1]}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	all, paged := testutil.Pages(func(cursor string, limit int) ([]string, []string) {
		var ids []string
		var cursors []string
		for _, r := range GetReleases(gitmsg.Workspace{}, repoURL, "", cursor, limit).Data {
			ids, cursors = append(ids, r.ID), append(cursors, cache.PageCursor(r.Timestamp, protocol.RefHash(r.ID)))
		}
		return ids, cursors
	})
	if len(strings.Fields(all)) != 5 || paged != all || protocol.RefHash(strings.Fields(all)[0]) != "e00000000000" {
		t.Errorf("pages %q, want the one load %q of five releases, the highest hash first", paged, all)
	}
}
