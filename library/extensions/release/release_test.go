// release_test.go - Tests for release public API
package release

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestBuildReleaseContent_minimal(t *testing.T) {
	content := buildReleaseContent("Release v1.0", "", CreateReleaseOptions{}, "", nil)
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
	content := buildReleaseContent("Release v1.0.0", "Changelog here", opts, "", nil)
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
	content := buildReleaseContent("Updated release", "", CreateReleaseOptions{Tag: "v1.0.0"}, "#commit:abc123456789", nil)
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	if msg.Header.Fields["edits"] != "#commit:abc123456789" {
		t.Errorf("edits = %q", msg.Header.Fields["edits"])
	}
}

func TestBuildReleaseContent_withBody(t *testing.T) {
	content := buildReleaseContent("Title", "Body text", CreateReleaseOptions{}, "", nil)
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
	listed := GetReleases("", "", "", 10)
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

	os.RemoveAll(filepath.Join(dir, ".git", "objects"))
	res := RetractRelease(gitmsg.ReadWorkspace(dir), created.Data.ID)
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

	hash, err := git.CreateCommitOnBranch(dir, "gitmsg/release", "Just a plain commit")
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}

	err = cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/release"})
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
	hash, err := git.CreateCommitOnBranch(dir, "gitmsg/release", "Test commit")
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}

	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	err = cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/test/repo", Hash: hash}, Branch: "gitmsg/release"})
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
	origHash, err := git.CreateCommitOnBranch(dir, branch, origContent)
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: origHash}, Branch: branch})

	crossRepoRef := "https://github.com/other/repo#commit:" + origHash + "@" + branch
	editContent := "Edited\n\n" + `GitMsg: ext="release"; tag="v1.0.1"; edits="` + crossRepoRef + `"; v="0.1.0"`
	editHash, err := git.CreateCommitOnBranch(dir, branch, editContent)
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if err := cacheReleaseFromCommit(gitmsg.ReadWorkspace(dir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: editHash}, Branch: branch}); err != nil {
		t.Fatalf("cacheReleaseFromCommit() error = %v", err)
	}
}

func TestSaveAndGetReleaseConfig(t *testing.T) {
	dir := initTestRepo(t)

	err := SaveReleaseConfig(gitmsg.ReadWorkspace(dir), ReleaseConfig{
		Version:           "0.1.0",
		RequireSignature:  true,
		ChecksumAlgorithm: "sha256",
	})
	if err != nil {
		t.Fatalf("SaveReleaseConfig() error = %v", err)
	}

	config := GetReleaseConfig(gitmsg.ReadWorkspace(dir))
	if config.Version != "0.1.0" {
		t.Errorf("Version = %q, want 0.1.0", config.Version)
	}
	if !gitmsg.IsExtInitialized(dir, "release") {
		t.Error("a saved config should carry the version key IsExtInitialized reads")
	}
	if !config.RequireSignature {
		t.Error("RequireSignature should be true")
	}
	if config.ChecksumAlgorithm != "sha256" {
		t.Errorf("ChecksumAlgorithm = %q, want sha256", config.ChecksumAlgorithm)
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

	config := GetReleaseConfig(gitmsg.ReadWorkspace(dir))
	if config.Version != "0.2.0" {
		t.Errorf("Version = %q, want 0.2.0", config.Version)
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
	res := GetReleases("", "", "", 10)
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

func TestGetReleaseConfig_empty(t *testing.T) {
	dir := initTestRepo(t)

	config := GetReleaseConfig(gitmsg.ReadWorkspace(dir))
	if config.Version != "" {
		t.Errorf("Version = %q, want empty", config.Version)
	}
}
