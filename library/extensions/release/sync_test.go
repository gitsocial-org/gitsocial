// sync_test.go - Tests for release commit processing
package release

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var repoTemplate string
var testCacheDir string

func TestMain(m *testing.M) {
	dir, err := testutil.NewRepoTemplate()
	if err != nil {
		panic(err)
	}
	git.ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/test/repo.git"})
	repoTemplate = dir

	cacheDir, _ := os.MkdirTemp("", "release-test-cache-*")
	cache.Open(cacheDir)
	testCacheDir = cacheDir

	code := m.Run()
	cache.Reset()
	os.RemoveAll(cacheDir)
	os.RemoveAll(dir)
	os.Exit(code)
}

func setupTestDB(t *testing.T) {
	t.Helper()
	testutil.OpenTempCache(t, testCacheDir)
}

// syncWorkspace runs the batch workspace sync with this extension's sync func.
func syncWorkspace(workdir string) error {
	_, err := fetch.SyncWorkspaceLocal(gitmsg.ReadWorkspace(workdir), []fetch.WorkspaceSyncFunc{SyncWorkspaceBatch})
	return err
}

const relSyncTestRepoURL = "https://github.com/test/repo"
const relSyncTestBranch = "gitmsg/release"

func insertTestCommit(t *testing.T, hash, message string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     relSyncTestRepoURL,
		Branch:      relSyncTestBranch,
		AuthorName:  "Test User",
		AuthorEmail: "test@test.com",
		Message:     message,
		Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

// TestProcessReleaseCommit_otherBranch checks GITMSG.md 3.4: only gitmsg/release is scanned.
func TestProcessReleaseCommit_otherBranch(t *testing.T) {
	setupTestDB(t)
	hash := "r1a2b3c4d5e6"
	content := "Release v1.0.0\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; v="0.1.0"`
	insertTestCommit(t, hash, content)

	processReleaseCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, protocol.ParseMessage(content), relSyncTestRepoURL, "main")
	if count := countReleaseItems(t); count != 0 {
		t.Errorf("release_items = %d for a commit on main, want 0", count)
	}
}

func TestProcessReleaseCommit_nilMessage(t *testing.T) {
	setupTestDB(t)
	gc := git.Commit{Hash: "abc123456789"}
	processReleaseCommit(gc, nil, "https://github.com/test/repo", "gitmsg/release")
	count := countReleaseItems(t)
	if count != 0 {
		t.Errorf("expected 0 release_items, got %d", count)
	}
}

func TestProcessReleaseCommit_wrongExtension(t *testing.T) {
	setupTestDB(t)
	msg := &protocol.Message{
		Content: "A social post",
		Header:  protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}},
	}
	gc := git.Commit{Hash: "abc123456789"}
	processReleaseCommit(gc, msg, "https://github.com/test/repo", "gitmsg/release")
	count := countReleaseItems(t)
	if count != 0 {
		t.Errorf("expected 0 release_items for wrong ext, got %d", count)
	}
}

func TestProcessReleaseCommit_basicRelease(t *testing.T) {
	setupTestDB(t)
	repoURL := relSyncTestRepoURL
	hash := "rel123456789"
	branch := relSyncTestBranch
	content := "Release v1.0.0\n\nNew features and bug fixes\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; v="0.1.0"`
	insertTestCommit(t, hash, content)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReleaseCommit(gc, msg, protocol.RepoID(repoURL), branch)

	item := queryReleaseItem(t, repoURL, hash, branch)
	if item.Tag != "v1.0.0" {
		t.Errorf("Tag = %v, want v1.0.0", item.Tag)
	}
	if item.Version != "1.0.0" {
		t.Errorf("Version = %v, want 1.0.0", item.Version)
	}
}

func TestProcessReleaseCommit_prerelease(t *testing.T) {
	setupTestDB(t)
	repoURL := relSyncTestRepoURL
	hash := "pre123456789"
	branch := relSyncTestBranch
	content := "Beta release\n\n" + `GitMsg: ext="release"; tag="v2.0.0-beta.1"; version="2.0.0-beta.1"; prerelease="true"; v="0.1.0"`
	insertTestCommit(t, hash, content)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReleaseCommit(gc, msg, protocol.RepoID(repoURL), branch)

	item := queryReleaseItem(t, repoURL, hash, branch)
	if !item.Prerelease {
		t.Error("Prerelease should be true")
	}
}

func TestProcessReleaseCommit_withArtifacts(t *testing.T) {
	setupTestDB(t)
	repoURL := relSyncTestRepoURL
	hash := "art123456789"
	branch := relSyncTestBranch
	content := "Release with artifacts\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; artifacts="app-linux,app-darwin,app-windows"; artifact-url="https://releases.example.com/v1.0.0"; checksums="sha256:abc123"; signed-by="release@example.com"; v="0.1.0"`
	insertTestCommit(t, hash, content)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReleaseCommit(gc, msg, protocol.RepoID(repoURL), branch)

	item := queryReleaseItem(t, repoURL, hash, branch)
	if item.Artifacts != "app-linux,app-darwin,app-windows" {
		t.Errorf("Artifacts = %v", item.Artifacts)
	}
	if item.ArtifactURL != "https://releases.example.com/v1.0.0" {
		t.Errorf("ArtifactURL = %v", item.ArtifactURL)
	}
	if item.Checksums != "sha256:abc123" {
		t.Errorf("Checksums = %v", item.Checksums)
	}
	if item.SignedBy != "release@example.com" {
		t.Errorf("SignedBy = %v", item.SignedBy)
	}
}

func TestProcessReleaseCommit_withEditsRef(t *testing.T) {
	setupTestDB(t)
	repoURL := relSyncTestRepoURL
	branch := relSyncTestBranch
	canonicalHash := "ca001e234567"
	editHash := "edithash12345"

	canonContent := "Original release\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; v="0.1.0"`
	insertTestCommit(t, canonicalHash, canonContent)
	msg := protocol.ParseMessage(canonContent)
	gc := git.Commit{Hash: canonicalHash, Timestamp: time.Now()}
	processReleaseCommit(gc, msg, protocol.RepoID(repoURL), branch)

	editContent := "Updated release\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; edits="#commit:ca001e234567@gitmsg/release"; v="0.1.0"`
	insertTestCommit(t, editHash, editContent)
	editMsg := protocol.ParseMessage(editContent)
	editGc := git.Commit{Hash: editHash, Timestamp: time.Now()}
	processReleaseCommit(editGc, editMsg, protocol.RepoID(repoURL), branch)

	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits_version WHERE edit_hash = ? AND canonical_hash = ?`,
			editHash, canonicalHash).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("query error = %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 version row, got %d", count)
	}
}

func TestSyncWorkspace(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Release v1.0.0\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; version="1.0.0"; v="0.1.0"`, Signing: git.Unsigned})
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Release v2.0.0\n\n" + `GitMsg: ext="release"; tag="v2.0.0"; version="2.0.0"; v="0.1.0"`, Signing: git.Unsigned})

	if err := syncWorkspace(dir); err != nil {
		t.Fatalf("syncWorkspace() error = %v", err)
	}

	res := GetReleases(gitmsg.Workspace{}, "https://github.com/test/repo", "gitmsg/release", "", 10)
	if !res.Success {
		t.Fatalf("GetReleases() failed: %s", res.Error.Message)
	}
	if len(res.Data) < 2 {
		t.Errorf("expected at least 2 releases, got %d", len(res.Data))
	}
}

func TestProcessReleaseCommit_dbError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	content := "Release v1.0\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; v="0.1.0"`
	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: "abc123456789", Timestamp: time.Now()}
	processReleaseCommit(gc, msg, "https://github.com/test/repo", "gitmsg/release")
}

func TestProcessReleaseCommit_crossRepoEdit(t *testing.T) {
	setupTestDB(t)
	repoURL := relSyncTestRepoURL
	branch := relSyncTestBranch
	canonHash := "c0a01e234567"
	editHash := "c0a02e234567"

	insertTestCommit(t, canonHash, "Original")
	insertTestCommit(t, editHash, "Edited")

	editContent := "Edited\n\n" + `GitMsg: ext="release"; tag="v1.0.1"; edits="https://github.com/other/repo#commit:` + canonHash + `@` + branch + `"; v="0.1.0"`
	msg := protocol.ParseMessage(editContent)
	gc := git.Commit{Hash: editHash, Timestamp: time.Now()}
	processReleaseCommit(gc, msg, protocol.RepoID(repoURL), branch)
}

// Helper functions

func initTestRepo(t *testing.T) string {
	t.Helper()
	return testutil.CopyRepo(t, repoTemplate)
}

func countReleaseItems(t *testing.T) int {
	t.Helper()
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM release_items`).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("countReleaseItems query error = %v", err)
	}
	return count
}

func queryReleaseItem(t *testing.T, repoURL, hash, branch string) ReleaseItem {
	t.Helper()
	item, err := cache.QueryLocked(func(db *sql.DB) (ReleaseItem, error) {
		var r ReleaseItem
		var prerelease int
		err := db.QueryRow(`SELECT repo_url, hash, branch, COALESCE(tag, ''), COALESCE(version, ''), prerelease,
			COALESCE(artifacts, ''), COALESCE(artifact_url, ''), COALESCE(checksums, ''), COALESCE(signed_by, '')
			FROM release_items WHERE repo_url = ? AND hash = ? AND branch = ?`,
			repoURL, hash, branch).Scan(
			&r.RepoURL, &r.Hash, &r.Branch, &r.Tag, &r.Version, &prerelease,
			&r.Artifacts, &r.ArtifactURL, &r.Checksums, &r.SignedBy,
		)
		r.Prerelease = prerelease == 1
		return r, err
	})
	if err != nil {
		t.Fatalf("queryReleaseItem error = %v", err)
	}
	return item
}

func TestSyncWorkspace_editSurvivesResync(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v3.0.0", "", CreateReleaseOptions{Tag: "v3.0.0", Version: "3.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	item, err := GetReleaseItemByTagOrVersion("", "3.0.0")
	if err != nil {
		t.Fatalf("lookup canonical: %v", err)
	}
	url := "https://cdn.example.com/3.0.0"
	ref := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	if res := EditRelease(gitmsg.ReadWorkspace(workdir), ref, EditReleaseOptions{ArtifactURL: &url}); !res.Success {
		t.Fatalf("EditRelease: %s", res.Error.Message)
	}
	// A fresh sync re-processes the branch newest-first (edit before its
	// canonical); the canonical's propagated fields must survive it.
	if err := syncWorkspace(workdir); err != nil {
		t.Fatalf("syncWorkspace: %v", err)
	}
	resynced, err := GetReleaseItemByTagOrVersion("", "3.0.0")
	if err != nil {
		t.Fatalf("lookup after resync: %v", err)
	}
	if resynced.ArtifactURL != url {
		t.Fatalf("artifact-url after resync = %q, want %q (edit clobbered by resync)", resynced.ArtifactURL, url)
	}
}
