// release_test.go - Tests for release public API
package release

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestBuildReleaseContent_minimal(t *testing.T) {
	content := testutil.Must(buildReleaseContent("Release v1.0", "", CreateReleaseOptions{}, "", nil))
	if !strings.Contains(content, "Release v1.0") {
		t.Error("content should contain subject")
	}
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	if msg.Header.Ext != "release" {
		t.Errorf("ext = %q, want release", msg.Header.Ext)
	}
	if msg.Header.Fields["type"] != "release" {
		t.Errorf("type = %q, want release", msg.Header.Fields["type"])
	}
}

func TestBuildReleaseContent_allFields(t *testing.T) {
	opts := CreateReleaseOptions{
		Tag:         "v1.0.0",
		Version:     "1.0.0",
		Prerelease:  true,
		Artifacts:   []string{"app-linux", "app-darwin"},
		ArtifactURL: "https://releases.example.com/v1.0.0",
		Checksums:   "sha256:abc123",
		SignedBy:    "release@example.com",
	}
	content := testutil.Must(buildReleaseContent("Release v1.0.0", "Changelog here", opts, "", nil))
	if !strings.Contains(content, "Changelog here") {
		t.Error("content should contain body")
	}
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	if msg.Header.Fields["tag"] != "v1.0.0" {
		t.Errorf("tag = %q", msg.Header.Fields["tag"])
	}
	if msg.Header.Fields["version"] != "1.0.0" {
		t.Errorf("version = %q", msg.Header.Fields["version"])
	}
	if msg.Header.Fields["prerelease"] != "true" {
		t.Errorf("prerelease = %q", msg.Header.Fields["prerelease"])
	}
	if msg.Header.Fields["artifacts"] != "app-linux,app-darwin" {
		t.Errorf("artifacts = %q", msg.Header.Fields["artifacts"])
	}
	if msg.Header.Fields["artifact-url"] != "https://releases.example.com/v1.0.0" {
		t.Errorf("artifact-url = %q", msg.Header.Fields["artifact-url"])
	}
	if msg.Header.Fields["checksums"] != "sha256:abc123" {
		t.Errorf("checksums = %q", msg.Header.Fields["checksums"])
	}
	if msg.Header.Fields["signed-by"] != "release@example.com" {
		t.Errorf("signed-by = %q", msg.Header.Fields["signed-by"])
	}
}

func TestBuildReleaseContent_withEdits(t *testing.T) {
	content := testutil.Must(buildReleaseContent("Updated release", "", CreateReleaseOptions{Tag: "v1.0.0"}, "#commit:abc123456789", nil))
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	if msg.Header.Fields["edits"] != "#commit:abc123456789" {
		t.Errorf("edits = %q", msg.Header.Fields["edits"])
	}
}

func TestBuildReleaseContent_withBody(t *testing.T) {
	content := testutil.Must(buildReleaseContent("Title", "Body text", CreateReleaseOptions{}, "", nil))
	if !strings.Contains(content, "Title") || !strings.Contains(content, "Body text") {
		t.Error("content should contain subject and body")
	}
}

func TestCreateRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	res := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v1.0.0", "First stable release", CreateReleaseOptions{
		Tag:     "v1.0.0",
		Version: "1.0.0",
	})
	if !res.Success {
		t.Fatalf("CreateRelease() failed: %s", res.Error.Message)
	}
	if res.Data.Tag != "v1.0.0" {
		t.Errorf("Tag = %q, want v1.0.0", res.Data.Tag)
	}
	if res.Data.Version != "1.0.0" {
		t.Errorf("Version = %q, want 1.0.0", res.Data.Version)
	}
	if res.Data.Subject != "Release v1.0.0" {
		t.Errorf("Subject = %q", res.Data.Subject)
	}
	if res.Data.Body != "First stable release" {
		t.Errorf("Body = %q", res.Data.Body)
	}
}

func TestCreateRelease_allOptions(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	res := CreateRelease(gitmsg.ReadWorkspace(dir), "Beta Release", "Testing", CreateReleaseOptions{
		Tag:         "v2.0.0-beta.1",
		Version:     "2.0.0-beta.1",
		Prerelease:  true,
		Artifacts:   []string{"app-linux", "app-darwin"},
		ArtifactURL: "https://releases.example.com/v2.0.0-beta.1",
		Checksums:   "sha256:def456",
		SignedBy:    "dev@example.com",
	})
	if !res.Success {
		t.Fatalf("CreateRelease() failed: %s", res.Error.Message)
	}
	if !res.Data.Prerelease {
		t.Error("Prerelease should be true")
	}
	if len(res.Data.Artifacts) != 2 {
		t.Errorf("len(Artifacts) = %d, want 2", len(res.Data.Artifacts))
	}
	if res.Data.ArtifactURL != "https://releases.example.com/v2.0.0-beta.1" {
		t.Errorf("ArtifactURL = %q", res.Data.ArtifactURL)
	}
	if res.Data.Checksums != "sha256:def456" {
		t.Errorf("Checksums = %q", res.Data.Checksums)
	}
	if res.Data.SignedBy != "dev@example.com" {
		t.Errorf("SignedBy = %q", res.Data.SignedBy)
	}
}

func TestEditRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v1.0.0", "Original", CreateReleaseOptions{
		Tag:     "v1.0.0",
		Version: "1.0.0",
	})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}

	newSubject := "Release v1.0.0 (updated)"
	newBody := "Updated body"
	edited := EditRelease(gitmsg.ReadWorkspace(dir), created.Data.ID, EditReleaseOptions{
		Subject: &newSubject,
		Body:    &newBody,
	})
	if !edited.Success {
		t.Fatalf("EditRelease() failed: %s", edited.Error.Message)
	}
	if edited.Data.Tag != "v1.0.0" {
		t.Errorf("Tag = %q, want v1.0.0", edited.Data.Tag)
	}
}

func TestEditRelease_allFields(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v1.0.0", "", CreateReleaseOptions{
		Tag:     "v1.0.0",
		Version: "1.0.0",
	})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}

	newTag := "v1.0.1"
	newVersion := "1.0.1"
	prerelease := true
	artifacts := []string{"new-binary"}
	artifactURL := "https://example.com/v1.0.1"
	checksums := "sha256:new123"
	signedBy := "signer@example.com"

	edited := EditRelease(gitmsg.ReadWorkspace(dir), created.Data.ID, EditReleaseOptions{
		Tag:         &newTag,
		Version:     &newVersion,
		Prerelease:  &prerelease,
		Artifacts:   &artifacts,
		ArtifactURL: &artifactURL,
		Checksums:   &checksums,
		SignedBy:    &signedBy,
	})
	if !edited.Success {
		t.Fatalf("EditRelease() failed: %s", edited.Error.Message)
	}
}

func TestCreateRelease_commitFailed(t *testing.T) {
	setupTestDB(t)
	res := CreateRelease(gitmsg.ReadWorkspace(t.TempDir()), "Release", "", CreateReleaseOptions{})
	if res.Success {
		t.Error("should fail for non-git directory")
	}
	if res.Error.Code != "COMMIT_FAILED" {
		t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
	}
}

func TestCreateRelease_cacheFailed(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	dir := initTestRepo(t)

	res := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{})
	if res.Success {
		t.Error("should fail with cache not open")
	}
	if res.Error.Code != "CACHE_FAILED" {
		t.Errorf("Error.Code = %q, want CACHE_FAILED", res.Error.Code)
	}
}

func TestEditRelease_commitFailed(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease failed: %s", created.Error.Message)
	}

	os.RemoveAll(filepath.Join(dir, ".git", "objects"))
	res := EditRelease(gitmsg.ReadWorkspace(dir), created.Data.ID, EditReleaseOptions{})
	if res.Success {
		t.Error("should fail with corrupted git repo")
	}
	if res.Error.Code != "COMMIT_FAILED" {
		t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
	}
}

func TestEditRelease_notFound(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	res := EditRelease(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/release", EditReleaseOptions{})
	if res.Success {
		t.Error("EditRelease() should fail for non-existent release")
	}
	if res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
	}
}

func TestRetractRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v1.0.0", "", CreateReleaseOptions{
		Tag:     "v1.0.0",
		Version: "1.0.0",
	})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}

	res := RetractRelease(gitmsg.ReadWorkspace(dir), created.Data.ID)
	if !res.Success {
		t.Fatalf("RetractRelease() failed: %s", res.Error.Message)
	}
	if !res.Data {
		t.Error("RetractRelease() should return true")
	}
}

// TestRetractRelease_readsRetractedWithoutSync reads the release back with no
// fetch and no workspace sync.
func TestRetractRelease_readsRetractedWithoutSync(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v2.0.0", "", CreateReleaseOptions{
		Tag:     "v2.0.0",
		Version: "2.0.0",
	})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}
	if res := RetractRelease(gitmsg.ReadWorkspace(dir), created.Data.ID); !res.Success {
		t.Fatalf("RetractRelease() failed: %s", res.Error.Message)
	}

	if single := GetSingleRelease(gitmsg.Workspace{}, created.Data.ID); single.Success {
		t.Errorf("GetSingleRelease() serves the retracted release %s", created.Data.ID)
	}
	listed := GetReleases(gitmsg.Workspace{}, "", "", "", 10)
	if !listed.Success {
		t.Fatalf("GetReleases() failed: %s", listed.Error.Message)
	}
	for _, rel := range listed.Data {
		if rel.ID == created.Data.ID {
			t.Errorf("GetReleases() serves the retracted release %s", created.Data.ID)
		}
	}
}

func TestRetractRelease_commitFailed(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease failed: %s", created.Error.Message)
	}

	ws := gitmsg.ReadWorkspace(dir)
	os.RemoveAll(filepath.Join(dir, ".git", "objects"))
	res := RetractRelease(ws, created.Data.ID)
	if res.Success {
		t.Error("should fail with corrupted git repo")
	}
	if res.Error.Code != "COMMIT_FAILED" {
		t.Errorf("Error.Code = %q, want COMMIT_FAILED", res.Error.Code)
	}
}

func TestRetractRelease_notFound(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	res := RetractRelease(gitmsg.ReadWorkspace(dir), "#commit:nonexistent00@gitmsg/release")
	if res.Success {
		t.Error("RetractRelease() should fail for non-existent release")
	}
	if res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
	}
}

func TestGetSingleRelease_byID(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/singlerel"
	hash := "5e1f1d123456"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch, Tag: "v1.0.0", Version: "1.0.0"})

	id := protocol.CreateRef(protocol.RefTypeCommit, hash, protocol.RepoID(repoURL), branch)
	res := GetSingleRelease(gitmsg.Workspace{}, id)
	if !res.Success {
		t.Fatalf("GetSingleRelease() failed: %s", res.Error.Message)
	}
	if res.Data.Tag != "v1.0.0" {
		t.Errorf("Tag = %q, want v1.0.0", res.Data.Tag)
	}
}

func TestGetSingleRelease_byTag(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/singletag"
	hash := "singletag123"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch, Tag: "v3.0.0", Version: "3.0.0"})

	res := GetSingleRelease(gitmsg.Workspace{}, "v3.0.0")
	if !res.Success {
		t.Fatalf("GetSingleRelease() failed: %s", res.Error.Message)
	}
	if res.Data.Tag != "v3.0.0" {
		t.Errorf("Tag = %q, want v3.0.0", res.Data.Tag)
	}
}

func TestGetSingleRelease_byVersion(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/singlever"
	hash := "singlever123"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch, Tag: "v4.0.0", Version: "4.0.0"})

	res := GetSingleRelease(gitmsg.Workspace{}, "4.0.0")
	if !res.Success {
		t.Fatalf("GetSingleRelease() failed: %s", res.Error.Message)
	}
	if res.Data.Version != "4.0.0" {
		t.Errorf("Version = %q, want 4.0.0", res.Data.Version)
	}
}

func TestGetSingleRelease_byRefWithoutBranch(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/singlepfx"
	hash := "5e1f9f123456"
	branch := releaseTestBranch
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch, Tag: "v5.0.0"})

	res := GetSingleRelease(gitmsg.Workspace{}, protocol.CreateRef(protocol.RefTypeCommit, hash, protocol.RepoID(repoURL), ""))
	if !res.Success {
		t.Fatalf("GetSingleRelease() failed: %s", res.Error.Message)
	}
}

// TestGetSingleRelease_ambiguousPrefix refuses a prefix that two releases share, unless a tag matches the ref.
func TestGetSingleRelease_ambiguousPrefix(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://example.com/test/ambiguous"
	hashes := []string{"a1b2c3d4e5f6", "a1f6e5d4c3b2"}
	for _, hash := range hashes {
		insertReleaseTestCommit(t, repoURL, hash)
		if err := InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: releaseTestBranch, Tag: "v-" + hash}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	res := GetSingleRelease(gitmsg.Workspace{}, "a1")
	if res.Success || res.Error.Code != "NOT_FOUND" {
		t.Fatalf("GetSingleRelease() of an ambiguous prefix = %+v, want NOT_FOUND", res)
	}
	for _, hash := range hashes {
		if !strings.Contains(res.Error.Message, hash) {
			t.Errorf("the message should name %s, got %q", hash, res.Error.Message)
		}
	}
	insertReleaseTestCommit(t, repoURL, "c0c0c0c0c0c0")
	if err := InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: "c0c0c0c0c0c0", Branch: releaseTestBranch, Tag: "a1"}); err != nil {
		t.Fatalf("InsertReleaseItem() error = %v", err)
	}
	if got := GetSingleRelease(gitmsg.Workspace{}, "a1"); !got.Success || got.Data.Tag != "a1" {
		t.Errorf("GetSingleRelease() of a tag that is also an ambiguous prefix = %+v, want tag a1", got)
	}
}

func TestGetSingleRelease_notFound(t *testing.T) {
	setupTestDB(t)
	res := GetSingleRelease(gitmsg.Workspace{}, "nonexistent")
	if res.Success {
		t.Error("GetSingleRelease() should fail for non-existent release")
	}
	if res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want NOT_FOUND", res.Error.Code)
	}
}

func TestCacheReleaseFromCommit_nonRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Just a plain commit", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}

	err = cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/release"}, git.Unsigned)
	if err != nil {
		t.Fatalf("cacheReleaseFromCommit() error = %v", err)
	}
	count := countReleaseItems(t)
	if count != 0 {
		t.Errorf("expected 0 release_items for non-release commit, got %d", count)
	}
}

func TestCacheReleaseFromCommit_cacheError(t *testing.T) {
	dir := initTestRepo(t)
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Test commit", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}

	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	err = cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/release"}, git.Unsigned)
	if err == nil {
		t.Error("should fail with cache not open")
	}
}

func TestCacheReleaseFromCommit_crossRepoEdit(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	repoURL := "https://github.com/test/repo"
	branch := "gitmsg/release"

	origContent := "Original\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; v="0.1.0"`
	origHash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: origContent, Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: origHash}, Branch: branch}, git.Unsigned)

	crossRepoRef := "https://github.com/other/repo#commit:" + origHash + "@" + branch
	editContent := "Edited\n\n" + `GitMsg: ext="release"; tag="v1.0.1"; edits="` + crossRepoRef + `"; v="0.1.0"`
	editHash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: branch, Message: editContent, Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if err := cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: editHash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatalf("cacheReleaseFromCommit() error = %v", err)
	}
}

func TestSaveReleaseConfig_storesTheVersion(t *testing.T) {
	dir := initTestRepo(t)

	err := SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{Version: "0.1.0"})
	if err != nil {
		t.Fatalf("SaveReleaseConfig() error = %v", err)
	}

	if v := gitmsg.ReadExtConfigOrNone(dir, "release")["version"]; v != "0.1.0" {
		t.Errorf("stored version = %v, want 0.1.0", v)
	}
	if !gitmsg.IsExtInitialized(dir, "release") {
		t.Error("a saved config should carry the version key IsExtInitialized reads")
	}
}

func TestSaveReleaseConfig_gitError(t *testing.T) {
	dir := initTestRepo(t)
	os.RemoveAll(filepath.Join(dir, ".git", "objects"))

	err := SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{Version: "0.1.0"})
	if err == nil {
		t.Error("should fail with corrupted git repo")
	}
}

func TestSaveReleaseConfig_defaultVersion(t *testing.T) {
	dir := initTestRepo(t)

	err := SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{})
	if err != nil {
		t.Fatalf("SaveReleaseConfig() error = %v", err)
	}
}

func TestSaveReleaseConfig_update(t *testing.T) {
	dir := initTestRepo(t)

	SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{Version: "0.1.0"})
	SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{Version: "0.2.0"})

	if v := gitmsg.ReadExtConfigOrNone(dir, "release")["version"]; v != "0.2.0" {
		t.Errorf("stored version = %v, want 0.2.0", v)
	}
}

func TestGetSingleRelease_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	res := GetSingleRelease(gitmsg.Workspace{}, "anything")
	if res.Success {
		t.Error("should fail when cache is not initialized")
	}
}

func TestGetReleases_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})
	res := GetReleases(gitmsg.Workspace{}, "", "", "", 10)
	if res.Success {
		t.Error("should fail when cache is not initialized")
	}
}

func TestGetReleaseComments_queryError(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/qerr-repo"
	hash := "a0a0a0123456"
	branch := "gitmsg/release"
	insertReleaseTestCommit(t, repoURL, hash)
	InsertReleaseItem(ReleaseItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: branch})

	// Reset cache so social query will fail
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	refStr := repoURL + "#commit:" + hash + "@" + branch
	res := GetReleaseComments(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if res.Success {
		t.Error("should fail when cache is reset")
	}
}

func TestCreateRelease_getFailed(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	// Drop the resolved view; table inserts still work but GetReleaseItem fails
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS release_items_resolved")
		return nil
	})

	res := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if res.Success {
		t.Error("should fail with GET_FAILED")
	}
	if res.Error.Code != "GET_FAILED" {
		t.Errorf("Error.Code = %q, want GET_FAILED", res.Error.Code)
	}
}

func TestEditRelease_cacheFailed(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease failed: %s", created.Error.Message)
	}

	// Block new inserts to core_commits; lookup still works, commit creation still works
	cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TRIGGER block_commit_inserts
			BEFORE INSERT ON core_commits
			BEGIN
				SELECT RAISE(ABORT, 'blocked by test');
			END`)
		return err
	})

	newTag := "v1.0.1"
	res := EditRelease(gitmsg.ReadWorkspace(dir), created.Data.ID, EditReleaseOptions{Tag: &newTag})
	if res.Success {
		t.Error("should fail with CACHE_FAILED")
	}
	if res.Error.Code != "CACHE_FAILED" {
		t.Errorf("Error.Code = %q, want CACHE_FAILED", res.Error.Code)
	}
}

func TestEditRelease_getFailed(t *testing.T) {
	// A SQLite trigger sabotages the version records mid-edit, so the release
	// reads back as retracted. This was skipped while a materialized resolved
	// table raced the trigger; resolution now runs off the effective_* generated
	// columns, so the outcome is deterministic again.
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease failed: %s", created.Error.Message)
	}

	// Trigger marks original as retracted when version is inserted during edit
	cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TRIGGER mark_retracted_on_version
			AFTER INSERT ON core_commits_version
			BEGIN
				UPDATE core_commits_version SET is_retracted = 1
				WHERE edit_hash = NEW.edit_hash AND edit_branch = NEW.edit_branch;
				UPDATE core_commits SET is_retracted = 1
				WHERE repo_url = NEW.canonical_repo_url AND hash = NEW.canonical_hash AND branch = NEW.canonical_branch;
			END`)
		return err
	})

	// EditRelease re-reads the release after writing the edit and sees it
	// retracted, so it fails rather than returning an edited release.
	newTag := "v1.0.1"
	res := EditRelease(gitmsg.ReadWorkspace(dir), created.Data.ID, EditReleaseOptions{Tag: &newTag})
	if res.Success {
		t.Fatal("should fail: release should be retracted by trigger")
	}
	// Accept either GET_FAILED or NOT_FOUND depending on when the trigger fires
	if res.Error.Code != "GET_FAILED" && res.Error.Code != "NOT_FOUND" {
		t.Errorf("Error.Code = %q, want GET_FAILED or NOT_FOUND", res.Error.Code)
	}
}

// releaseTip returns the commit at the tip of the release branch, "" when the branch has none.
func releaseTip(t *testing.T, dir string) string {
	t.Helper()
	tip, _ := git.ReadRef(dir, "refs/heads/"+ReleaseBranch)
	return tip
}

// TestCreateRelease_versionForm: create stores --version v1.0.0 as 1.0.0 and refuses a version that is not of the spec form with no write.
func TestCreateRelease_versionForm(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	for text, want := range map[string]string{"v1.0.0": "1.0.0", " v1.1.0 ": "1.1.0", "2.0.0-rc.1": "2.0.0-rc.1"} {
		res := CreateRelease(ws, "Release "+text, "", CreateReleaseOptions{Version: text})
		if !res.Success || res.Data.Version != want {
			t.Errorf("CreateRelease(--version %q) = %+v, want the version %q", text, res, want)
		}
	}
	for _, text := range []string{"banana", "1.0", "1.0.0.1", "1.0.0+build.5", "V1.0.0", "vault", "1.0.0-", "01.0.0x"} {
		before := releaseTip(t, dir)
		res := CreateRelease(ws, "Release "+text, "", CreateReleaseOptions{Version: text})
		if res.Success || res.Error.Code != "INVALID_ARGUMENT" {
			t.Errorf("CreateRelease(--version %q) = %+v, want INVALID_ARGUMENT", text, res)
		}
		if after := releaseTip(t, dir); after != before {
			t.Errorf("CreateRelease(--version %q) wrote %s, want no write", text, after)
		}
	}
}

// TestEditRelease_versionForm: edit stores --version v1.0.1 as 1.0.1, refuses a version that is not of the spec form with no write, and keeps a version that it does not change.
func TestEditRelease_versionForm(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	created := CreateRelease(ws, "Release v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}
	version := "v1.0.1"
	if res := EditRelease(ws, created.Data.ID, EditReleaseOptions{Version: &version}); !res.Success || res.Data.Version != "1.0.1" {
		t.Errorf("EditRelease(--version v1.0.1) = %+v, want the version 1.0.1", res)
	}
	bad := "banana"
	before := releaseTip(t, dir)
	if res := EditRelease(ws, created.Data.ID, EditReleaseOptions{Version: &bad}); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
		t.Errorf("EditRelease(--version banana) = %+v, want INVALID_ARGUMENT", res)
	}
	if after := releaseTip(t, dir); after != before {
		t.Errorf("EditRelease(--version banana) wrote %s, want no write", after)
	}
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: ReleaseBranch, Message: "Nightly\n\nGitMsg: ext=\"release\"; type=\"release\"; version=\"nightly\"; v=\"0.1.0\"", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}, git.Unsigned); err != nil {
		t.Fatalf("cacheReleaseFromCommit() error = %v", err)
	}
	body, same := "Notes", "nightly"
	if res := EditRelease(ws, hash, EditReleaseOptions{Body: &body, Version: &same}); !res.Success || res.Data.Version != "nightly" {
		t.Errorf("EditRelease(--body) of a release with the version nightly = %+v, want the version kept", res)
	}
}

// TestCreateRelease_versionOfAnotherRelease: create and edit refuse a second live release of the repository with the same version, by resolve.VersionOf.
func TestCreateRelease_versionOfAnotherRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	if res := CreateRelease(ws, "Release v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease() failed: %s", res.Error.Message)
	}
	for _, opts := range []CreateReleaseOptions{{Tag: "v1.0.0-again", Version: "1.0.0"}, {Tag: "first", Version: "v1.0.0"}, {Tag: "1.0.0"}} {
		before := releaseTip(t, dir)
		if res := CreateRelease(ws, "Again", "", opts); res.Success || res.Error.Code != "DUPLICATE" || !strings.Contains(res.Error.Message, "version") {
			t.Errorf("CreateRelease(%+v) = %+v, want DUPLICATE of the version", opts, res)
		}
		if after := releaseTip(t, dir); after != before {
			t.Errorf("CreateRelease(%+v) wrote %s, want no write", opts, after)
		}
	}
	if res := CreateRelease(ws, "Again", "", CreateReleaseOptions{Tag: "v1.0.0-again", Version: "1.0.0", AllowDuplicate: true}); !res.Success {
		t.Errorf("CreateRelease(AllowDuplicate) = %+v, want a release", res.Error)
	}
	second := CreateRelease(ws, "Release v2.0.0", "", CreateReleaseOptions{Tag: "v2.0.0", Version: "2.0.0"})
	if !second.Success {
		t.Fatalf("CreateRelease() failed: %s", second.Error.Message)
	}
	taken, own := "v1.0.0", "2.0.0"
	if res := EditRelease(ws, second.Data.ID, EditReleaseOptions{Version: &taken}); res.Success || res.Error.Code != "DUPLICATE" {
		t.Errorf("EditRelease(--version v1.0.0) = %+v, want DUPLICATE", res)
	}
	if res := EditRelease(ws, second.Data.ID, EditReleaseOptions{Version: &own}); !res.Success {
		t.Errorf("EditRelease(--version 2.0.0) of the release of 2.0.0 = %+v, want an edit", res.Error)
	}
}

// TestReleaseEdit_byTagOrVersion: edit and retract take a reference, a tag or a version of a release of the workspace, and not of a followed repository.
func TestReleaseEdit_byTagOrVersion(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	for _, v := range []string{"1.0.0", "2.0.0"} {
		if res := CreateRelease(ws, "Release "+v, "", CreateReleaseOptions{Tag: "v" + v, Version: v}); !res.Success {
			t.Fatalf("CreateRelease(%s) failed: %s", v, res.Error.Message)
		}
	}
	const followed = "https://example.com/other/repo"
	message := "v3.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v3.0.0\"; version=\"3.0.0\"; v=\"0.1.0\""
	gc := git.Commit{Hash: "f0310000000a", Author: "Bob", Email: "bob@example.com", Message: message}
	if err := cache.InsertCommits([]cache.Commit{{Hash: gc.Hash, RepoURL: followed, Branch: ReleaseBranch, AuthorName: gc.Author, AuthorEmail: gc.Email, Message: gc.Message}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	processReleaseCommit(gc, protocol.ParseMessage(message), followed, ReleaseBranch)
	for _, text := range []string{"v1.0.0", "1.0.0", " v1.0.0 "} {
		body := "Notes of " + text
		if res := EditRelease(ws, text, EditReleaseOptions{Body: &body}); !res.Success || res.Data.Tag != "v1.0.0" {
			t.Errorf("EditRelease(%q) = %+v, want an edit of v1.0.0", text, res)
		}
	}
	body := "Not mine"
	if res := EditRelease(ws, "v3.0.0", EditReleaseOptions{Body: &body}); res.Success || res.Error.Code != "NOT_FOUND" {
		t.Errorf("EditRelease(v3.0.0) of a followed repository = %+v, want NOT_FOUND", res)
	}
	if res := RetractRelease(ws, "2.0.0"); !res.Success {
		t.Errorf("RetractRelease(2.0.0) = %+v, want a retraction", res.Error)
	}
	if res := GetSingleRelease(ws, "v2.0.0"); res.Success {
		t.Errorf("GetSingleRelease(v2.0.0) after the retraction = %+v, want none", res.Data)
	}
	if res := RetractRelease(ws, "3.0.0"); res.Success || res.Error.Code != "NOT_FOUND" {
		t.Errorf("RetractRelease(3.0.0) of a followed repository = %+v, want NOT_FOUND", res)
	}
}

// TestEditRelease_tagOfAnotherRelease: an edit that changes only the tag refuses the tag or the version of another live release with no write, and an edit that changes neither keeps a stored version that is not of the spec form.
func TestEditRelease_tagOfAnotherRelease(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	if res := CreateRelease(ws, "Release v2.0.0", "", CreateReleaseOptions{Tag: "v2.0.0", Version: "2.0.0"}); !res.Success {
		t.Fatalf("CreateRelease() failed: %s", res.Error.Message)
	}
	third := CreateRelease(ws, "Release v3.0.0", "", CreateReleaseOptions{Tag: "v3.0.0"})
	if !third.Success {
		t.Fatalf("CreateRelease() failed: %s", third.Error.Message)
	}
	for _, tag := range []string{"v2.0.0", "2.0.0"} {
		before := releaseTip(t, dir)
		if res := EditRelease(ws, third.Data.ID, EditReleaseOptions{Tag: &tag}); res.Success || res.Error.Code != "DUPLICATE" {
			t.Errorf("EditRelease(--tag %s) = %+v, want DUPLICATE", tag, res)
		}
		if after := releaseTip(t, dir); after != before {
			t.Errorf("EditRelease(--tag %s) wrote %s, want no write", tag, after)
		}
	}
	own := "v3.0.1"
	if res := EditRelease(ws, third.Data.ID, EditReleaseOptions{Tag: &own}); !res.Success || res.Data.Tag != own {
		t.Errorf("EditRelease(--tag v3.0.1) = %+v, want an edit", res)
	}
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: ReleaseBranch, Message: "Nightly\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"nightly\"; version=\"nightly\"; v=\"0.1.0\"", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}, git.Unsigned); err != nil {
		t.Fatalf("cacheReleaseFromCommit() error = %v", err)
	}
	body, tag, version := "Notes", "nightly", "nightly"
	if res := EditRelease(ws, hash, EditReleaseOptions{Body: &body, Tag: &tag, Version: &version}); !res.Success || res.Data.Version != "nightly" {
		t.Errorf("EditRelease(--body) of a release with the version nightly = %+v, want the version kept", res)
	}
}

// TestWriters_refuseAQuoteInAValue holds each release writer to INVALID_ARGUMENT with the field name, and no commit, for a quote or a line break in a value.
func TestWriters_refuseAQuoteInAValue(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	created := CreateRelease(ws, "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	tag, signer := `a"b`, "key\nid"
	before := releaseTip(t, dir)
	for name, err := range map[string]*result.Error{
		"CreateRelease": CreateRelease(ws, "Another", "", CreateReleaseOptions{Tag: tag}).Error,
		"EditRelease":   EditRelease(ws, created.Data.ID, EditReleaseOptions{SignedBy: &signer}).Error,
	} {
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, "field ") {
			t.Errorf("%s with a quote = %+v, want INVALID_ARGUMENT that names the field", name, err)
		}
	}
	if after := releaseTip(t, dir); after != before {
		t.Errorf("a refused writer moved the branch from %s to %s", before, after)
	}
}

// badAssetNames are names of an artifact that are no plain filename.
var badAssetNames = []string{"../escape.txt", "a/b", `a\b`, ".", "..", "", "a%2Fb", "a?b", "a#b", "a,b", "a\tb", "a\x7fb", " a", "a ", "  "}

// TestCreateRelease_artifactNames refuses each artifacts, checksums and sbom name that is no plain filename and each artifact-url that is no link, with no write.
func TestCreateRelease_artifactNames(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	var cases []CreateReleaseOptions
	for _, name := range badAssetNames {
		cases = append(cases, CreateReleaseOptions{Artifacts: []string{"ok.tar.gz", name}})
		if name != "" {
			cases = append(cases, CreateReleaseOptions{Checksums: name}, CreateReleaseOptions{SBOM: name})
		}
	}
	for _, url := range []string{"javascript:alert(1)", "ftp://dl.example.com", "dl.example.com/v1", "//evil.example/x", `/\evil.example/x`} {
		cases = append(cases, CreateReleaseOptions{ArtifactURL: url})
	}
	for i, opts := range cases {
		before := releaseTip(t, dir)
		opts.Tag = fmt.Sprintf("v0.0.%d", i)
		if res := CreateRelease(ws, "Release", "", opts); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
			t.Errorf("CreateRelease(%+v) = %+v, want INVALID_ARGUMENT", opts, res)
		}
		if after := releaseTip(t, dir); after != before {
			t.Errorf("CreateRelease(%+v) wrote %s, want no write", opts, after)
		}
	}
	ok := CreateRelease(ws, "Release", "", CreateReleaseOptions{Tag: "v1.0.0", Artifacts: []string{"a.tar.gz", "b c.zip"}, Checksums: "SHA256SUMS", SBOM: "sbom.spdx.json", ArtifactURL: "/artifacts/1.0.0"})
	if !ok.Success {
		t.Errorf("CreateRelease() with plain names = %+v, want success", ok.Error)
	}
}

// TestEditRelease_artifactNames refuses a changed name that is no plain filename and a changed artifact-url that is no link, with no write, and keeps a stored value that the edit does not change.
func TestEditRelease_artifactNames(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	created := CreateRelease(ws, "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	artifacts, name, url := []string{"../escape.txt"}, "../S", "javascript:alert(1)"
	for _, opts := range []EditReleaseOptions{{Artifacts: &artifacts}, {Checksums: &name}, {SBOM: &name}, {ArtifactURL: &url}} {
		before := releaseTip(t, dir)
		if res := EditRelease(ws, created.Data.ID, opts); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
			t.Errorf("EditRelease(%+v) = %+v, want INVALID_ARGUMENT", opts, res)
		}
		if after := releaseTip(t, dir); after != before {
			t.Errorf("EditRelease(%+v) wrote %s, want no write", opts, after)
		}
	}
	old := "Release\n\nGitMsg: ext=\"release\"; type=\"release\"; artifact-url=\"javascript:x\"; artifacts=\"../x\"; checksums=\"../S\"; sbom=\"a/b\"; tag=\"v2.0.0\"; v=\"0.1.0\""
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: ReleaseBranch, Message: old, Signing: git.Unsigned})
	if err != nil {
		t.Fatal(err)
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}, git.Unsigned); err != nil {
		t.Fatal(err)
	}
	subject, same, sameURL := "Edited", []string{"../x"}, "javascript:x"
	res := EditRelease(ws, hash[:12], EditReleaseOptions{Subject: &subject, Artifacts: &same, ArtifactURL: &sameURL})
	if !res.Success || res.Data.Subject != "Edited" || len(res.Data.Artifacts) != 1 || res.Data.Artifacts[0] != "../x" || res.Data.SBOM != "a/b" {
		t.Errorf("EditRelease() of an older record = %+v, want the edit with the stored names kept", res)
	}
}

// TestWriters_refuseAHeaderLine holds each release writer to INVALID_ARGUMENT that names the line, and no commit, for a text with a line that starts with "GitMsg: ".
func TestWriters_refuseAHeaderLine(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	created := CreateRelease(ws, "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	body := "Notes\nGitMsg: ext=\"social\"; v=\"0.1.0\""
	before := releaseTip(t, dir)
	for name, err := range map[string]*result.Error{
		"CreateRelease": CreateRelease(ws, "Another", body, CreateReleaseOptions{Tag: "v2.0.0"}).Error,
		"EditRelease":   EditRelease(ws, created.Data.ID, EditReleaseOptions{Body: &body}).Error,
	} {
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, `starts with "GitMsg: "`) {
			t.Errorf("%s with a header line = %+v, want INVALID_ARGUMENT that names the line", name, err)
		}
	}
	if after := releaseTip(t, dir); after != before {
		t.Errorf("a refused writer moved the branch from %s to %s", before, after)
	}
}

// TestEditRelease_itemThatLeftItsBranch holds the release edit to NOT_FOUND and no commit when each row of the release is stale; the retraction is written.
func TestEditRelease_itemThatLeftItsBranch(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	created := CreateRelease(ws, "Release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	testutil.MarkStale(t, created.Data.ID)
	body := "Notes"
	before := releaseTip(t, dir)
	if r := EditRelease(ws, created.Data.ID, EditReleaseOptions{Body: &body}); r.Success || r.Error.Code != "NOT_FOUND" || !strings.Contains(r.Error.Message, "left its branch") {
		t.Errorf("EditRelease of a release with only stale rows = %+v, want NOT_FOUND that says that the item left its branch", r.Error)
	}
	if after := releaseTip(t, dir); after != before {
		t.Errorf("a refused writer moved the branch from %s to %s", before, after)
	}
	if r := RetractRelease(ws, created.Data.ID); !r.Success {
		t.Errorf("RetractRelease of a release with only stale rows = %+v, want a retraction", r.Error)
	}
}

// TestRetract_refusesAnItemOfAnotherRepository checks that RetractRelease refuses a release of another repository with INVALID_TARGET and writes no commit.
func TestRetract_refusesAnItemOfAnotherRepository(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	const followed = "https://example.com/other/repo"
	gc := git.Commit{Hash: "f0110000000a", Author: "Bob", Email: "bob@example.com", Message: "v1.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; version=\"1.0.0\"; v=\"0.1.0\"", Timestamp: time.Unix(1750000000, 0)}
	if err := cache.InsertCommits([]cache.Commit{{Hash: gc.Hash, RepoURL: followed, Branch: ReleaseBranch, AuthorName: gc.Author, AuthorEmail: gc.Email, Message: gc.Message, Timestamp: gc.Timestamp}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	processReleaseCommit(gc, protocol.ParseMessage(gc.Message), followed, ReleaseBranch)
	tip := releaseTip(t, dir)
	res := RetractRelease(gitmsg.ReadWorkspace(dir), protocol.CreateRef(protocol.RefTypeCommit, gc.Hash, followed, ReleaseBranch))
	if res.Success || res.Error.Code != "INVALID_TARGET" || res.Error.Message != "cannot retract a release owned by another repository" {
		t.Errorf("RetractRelease of a release of another repository = success %v, error %+v, want INVALID_TARGET", res.Success, res.Error)
	}
	if now := releaseTip(t, dir); now != tip {
		t.Errorf("a refused retraction wrote a commit on %s", ReleaseBranch)
	}
}
