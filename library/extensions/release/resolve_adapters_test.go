// resolve_adapters_test.go - The release readers and writers call the rules of resolve: the type of a release, the tag of a repository and the download link of an asset
package release

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCreateRelease_tagOfAnotherRepository: a live release of a followed repository with the same tag does not block a create, and one of the workspace does (GITRELEASE.md: one live release for each tag of a repository).
func TestCreateRelease_tagOfAnotherRepository(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	const followed = "https://example.com/other/repo"
	gc := git.Commit{Hash: "f0110000000a", Author: "Bob", Email: "bob@example.com", Message: "v1.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; version=\"1.0.0\"; v=\"0.1.0\"", Timestamp: time.Unix(1750000000, 0)}
	if err := cache.InsertCommits([]cache.Commit{{Hash: gc.Hash, RepoURL: followed, Branch: ReleaseBranch, AuthorName: gc.Author, AuthorEmail: gc.Email, Message: gc.Message, Timestamp: gc.Timestamp}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	processReleaseCommit(gc, protocol.ParseMessage(gc.Message), followed, ReleaseBranch)
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease() with the tag of a followed repository = %+v, want a release", res.Error)
	}
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); res.Success || res.Error.Code != "DUPLICATE" {
		t.Errorf("a second CreateRelease() with the tag of the workspace = %+v, want DUPLICATE", res)
	}
}

// TestProcessReleaseCommit_typeRule: a release message with no type is a release, one with another type is not, and an edit with no type applies.
func TestProcessReleaseCommit_typeRule(t *testing.T) {
	setupTestDB(t)
	for _, c := range []struct{ hash, fields string }{
		{"a01000000001", `type="release"; tag="v1.0.0"`},
		{"a01000000002", `tag="v1.1.0"`},
		{"a01000000003", `type="note"; tag="v9.0.0"`},
		{"a01000000004", `edits="#commit:a01000000001@gitmsg/release"; tag="v1.0.1"`},
	} {
		message := "subject\n\nGitMsg: ext=\"release\"; " + c.fields + "; v=\"0.1.0\""
		insertTestCommit(t, c.hash, message)
		processReleaseCommit(git.Commit{Hash: c.hash, Message: message}, protocol.ParseMessage(message), relSyncTestRepoURL, ReleaseBranch)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions() error = %v", err)
	}
	res := GetReleases(relSyncTestRepoURL, "", "", 0)
	if !res.Success {
		t.Fatalf("GetReleases() failed: %s", res.Error.Message)
	}
	tags := map[string]string{}
	for _, r := range res.Data {
		tags[protocol.ParseRef(r.ID).Value] = r.Tag
	}
	if len(tags) != 2 || tags["a01000000001"] != "v1.0.1" || tags["a01000000002"] != "v1.1.0" {
		t.Errorf("releases = %v, want the typed release with its edit and the typeless one", tags)
	}
}

// TestGetArtifactURL_assetRule: the download link of an asset strips every trailing slash of the artifact-url and is empty for a URL that is no fetchable target.
func TestGetArtifactURL_assetRule(t *testing.T) {
	for base, want := range map[string]string{
		"https://dl.example.com/v1//":   "https://dl.example.com/v1/a.tar.gz",
		"javascript:alert(1)":           "",
		"dl.example.com/v1":             "",
		"":                              "",
		"/artifacts/1.0.0/":             "/artifacts/1.0.0/a.tar.gz",
		"HTTPS://dl.example.com/v1?x=1": "HTTPS://dl.example.com/v1?x=1/a.tar.gz",
	} {
		if got := GetArtifactURL(Release{ArtifactURL: base}, "a.tar.gz"); got != want {
			t.Errorf("GetArtifactURL(%q) = %q, want %q", base, got, want)
		}
	}
	if res := exportExternalArtifact("ftp://dl.example.com", "a.tar.gz", t.TempDir()+"/a.tar.gz"); res.Success || res.Error.Code != "DOWNLOAD_FAILED" || !strings.Contains(res.Error.Message, "not an http or https URL") {
		t.Errorf("exportExternalArtifact() of an ftp URL = %+v, want DOWNLOAD_FAILED before any download", res)
	}
	if _, err := fetchSBOMHTTP("javascript:x", "sbom.json"); err == nil || !strings.Contains(err.Error(), "not an http or https URL") {
		t.Error("fetchSBOMHTTP() of a javascript URL did not fail")
	}
}

// TestCacheReleaseFromCommit_typeRule: the local write path caches a release message with no type as a release and one with another type as none.
func TestCacheReleaseFromCommit_typeRule(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	for _, fields := range []string{`tag="v1.0.0"`, `type="note"; tag="v9.0.0"`} {
		hash, err := git.CreateCommitOnBranch(workdir, ReleaseBranch, "subject\n\nGitMsg: ext=\"release\"; "+fields+"; v=\"0.1.0\"")
		if err != nil {
			t.Fatalf("CreateCommitOnBranch() error = %v", err)
		}
		if err := cacheReleaseFromCommit(gitmsg.ReadWorkspace(workdir), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: ReleaseBranch}); err != nil {
			t.Fatalf("cacheReleaseFromCommit() error = %v", err)
		}
	}
	res := GetReleases(repoURL, "", "", 0)
	if !res.Success || len(res.Data) != 1 || res.Data[0].Tag != "v1.0.0" {
		t.Errorf("GetReleases() = %+v, want the release with no type alone", res)
	}
}

// TestCacheReleaseFromCommit_refKey checks that the local write of a release edit stores its edits reference by resolve.RefKey: a proposal with a hint that ParseRef refuses has its version row with the hint.
func TestCacheReleaseFromCommit_refKey(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	const fork, canonical = "https://example.com/team/fork", "c0ffee000001"
	if err := cache.InsertCommits([]cache.Commit{{Hash: canonical, RepoURL: fork, Branch: ReleaseBranch, Message: "v1\n\nGitMsg: ext=\"release\"; tag=\"v1.0.0\"; v=\"0.1.0\"", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	hash, err := git.CreateCommitOnBranch(workdir, ReleaseBranch, "v1\n\nGitMsg: ext=\"release\"; edits=\""+fork+"#commit:"+canonical+"@feature+x\"; tag=\"v1.0.1\"; v=\"0.1.0\"")
	if err != nil {
		t.Fatalf("CreateCommitOnBranch: %v", err)
	}
	ws := gitmsg.ReadWorkspace(workdir)
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}); err != nil {
		t.Fatalf("cacheReleaseFromCommit: %v", err)
	}
	v, err := cache.GetCanonical(protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash})
	if err != nil || v == nil || v.CanonicalRepoURL != fork || v.CanonicalHash != canonical {
		t.Fatalf("GetCanonical() = %+v, %v, want the canonical of the fork", v, err)
	}
	got, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var b string
		err := db.QueryRow(`SELECT canonical_branch FROM core_commits_version WHERE edit_hash = ?`, hash).Scan(&b)
		return b, err
	})
	if err != nil || got != "feature+x" {
		t.Errorf("canonical_branch = %q, %v, want the hint feature+x", got, err)
	}
}
