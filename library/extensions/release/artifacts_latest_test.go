// artifacts_latest_test.go - Tests for the repair of artifacts/latest.txt from the release records against an in-memory bucket
package release

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const latestKey = "repo/artifacts/latest.txt"

// latestTestRemote adds the s3 remote "site" on an in-memory bucket to a workdir, with a site url, and returns the bucket.
func latestTestRemote(t *testing.T, workdir string) *membucket.Bucket {
	t.Helper()
	bucket := membucket.New()
	srv := httptest.NewServer(bucket)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	return bucket
}

// createLatestRelease creates a release of a version with the tag v<version> and fails the test on an error.
func createLatestRelease(t *testing.T, workdir, version string, prerelease bool) Release {
	t.Helper()
	res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v"+version, "", CreateReleaseOptions{Tag: "v" + version, Version: version, Prerelease: prerelease})
	if !res.Success {
		t.Fatalf("CreateRelease(%s): %s", version, res.Error.Message)
	}
	return res.Data
}

// seedArtifact stores one object under artifacts/<version>/ of the bucket.
func seedArtifact(bucket *membucket.Bucket, version string) {
	bucket.Seed("repo/artifacts/"+version+"/app.tar.gz", []byte("binary "+version))
}

// TestUpdateLatest_afterRetraction: after the retraction of the latest release, latest.txt still names it, and --update writes the next stable release that has artifacts.
func TestUpdateLatest_afterRetraction(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	bucket := latestTestRemote(t, workdir)
	path := writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")
	var second Release
	for _, version := range []string{"1.0.0", "2.0.0"} {
		// An artifact-url on the record keeps the push from an edit in the second of the retraction.
		res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v"+version, "", CreateReleaseOptions{Tag: "v" + version, Version: version, ArtifactURL: "http://localhost:8080/artifacts/" + version})
		if !res.Success {
			t.Fatalf("CreateRelease(%s): %s", version, res.Error.Message)
		}
		second = res.Data
		if push := PushArtifacts(gitmsg.ReadWorkspace(workdir), version, []string{path}, "site"); !push.Success || !push.Data.LatestAdvanced {
			t.Fatalf("PushArtifacts(%s) = %+v, want latest.txt advanced", version, push)
		}
	}
	if res := RetractRelease(gitmsg.ReadWorkspace(workdir), second.ID); !res.Success {
		t.Fatalf("RetractRelease: %s", res.Error.Message)
	}
	if body, _ := bucket.Object(latestKey); body != "2.0.0\n" {
		t.Fatalf("latest.txt after the retraction = %q, want the retracted 2.0.0 that no push changes", body)
	}
	read := ReadLatest(gitmsg.ReadWorkspace(workdir), "site")
	if !read.Success || read.Data.Current != "2.0.0" || read.Data.Latest != "1.0.0" || read.Data.Written {
		t.Fatalf("ReadLatest() = %+v, want current 2.0.0, latest 1.0.0, nothing written", read)
	}
	res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
	if !res.Success {
		t.Fatalf("UpdateLatest: %s", res.Error.Message)
	}
	if res.Data.Current != "2.0.0" || res.Data.Latest != "1.0.0" || !res.Data.Written {
		t.Errorf("UpdateLatest() = %+v, want 2.0.0 written as 1.0.0", res.Data)
	}
	if body, _ := bucket.Object(latestKey); body != "1.0.0\n" {
		t.Errorf("latest.txt = %q, want %q", body, "1.0.0\n")
	}
}

// TestUpdateLatest_skipsNotInstallable: --update names no prerelease, no retracted release, no release of another repository and no version with no object in the bucket.
func TestUpdateLatest_skipsNotInstallable(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	bucket := latestTestRemote(t, workdir)
	createLatestRelease(t, workdir, "1.0.0", false)
	createLatestRelease(t, workdir, "3.0.0", true)
	createLatestRelease(t, workdir, "4.0.0-rc1", false)
	retracted := createLatestRelease(t, workdir, "5.0.0", false)
	if res := RetractRelease(gitmsg.ReadWorkspace(workdir), retracted.ID); !res.Success {
		t.Fatalf("RetractRelease: %s", res.Error.Message)
	}
	createLatestRelease(t, workdir, "7.0.0", false)
	const followed = "https://example.com/other/repo"
	gc := git.Commit{Hash: "f0230000000a", Author: "Bob", Email: "bob@example.com", Timestamp: time.Unix(4000000000, 0),
		Message: "v6.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v6.0.0\"; version=\"6.0.0\"; v=\"0.1.0\""}
	if err := cache.InsertCommits([]cache.Commit{{Hash: gc.Hash, RepoURL: followed, Branch: ReleaseBranch, AuthorName: gc.Author, AuthorEmail: gc.Email, Message: gc.Message, Timestamp: gc.Timestamp}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	processReleaseCommit(gc, protocol.ParseMessage(gc.Message), followed, ReleaseBranch)
	for _, version := range []string{"1.0.0", "3.0.0", "4.0.0-rc1", "5.0.0", "6.0.0"} {
		seedArtifact(bucket, version)
	}
	res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
	if !res.Success {
		t.Fatalf("UpdateLatest: %s", res.Error.Message)
	}
	if res.Data.Latest != "1.0.0" || !res.Data.Written {
		t.Errorf("UpdateLatest() = %+v, want 1.0.0 written", res.Data)
	}
	if body, _ := bucket.Object(latestKey); body != "1.0.0\n" {
		t.Errorf("latest.txt = %q, want %q", body, "1.0.0\n")
	}
}

// TestUpdateLatest_noneDeletesTheFile: --update with no installable release deletes latest.txt.
func TestUpdateLatest_noneDeletesTheFile(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	bucket := latestTestRemote(t, workdir)
	only := createLatestRelease(t, workdir, "2.0.0", false)
	seedArtifact(bucket, "2.0.0")
	bucket.Seed(latestKey, []byte("2.0.0\n"))
	if res := RetractRelease(gitmsg.ReadWorkspace(workdir), only.ID); !res.Success {
		t.Fatalf("RetractRelease: %s", res.Error.Message)
	}
	res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
	if !res.Success {
		t.Fatalf("UpdateLatest: %s", res.Error.Message)
	}
	if res.Data.Current != "2.0.0" || res.Data.Latest != "" || !res.Data.Written {
		t.Errorf("UpdateLatest() = %+v, want 2.0.0 deleted", res.Data)
	}
	if body, ok := bucket.Object(latestKey); ok {
		t.Errorf("latest.txt = %q, want no file", body)
	}
	if again := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site"); !again.Success || again.Data.Written {
		t.Errorf("second UpdateLatest() = %+v, want nothing written", again)
	}
}

// TestUpdateLatest_noChange: --update with a correct latest.txt writes nothing, and a release with only a tag is read by its tag without the v.
func TestUpdateLatest_noChange(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	bucket := latestTestRemote(t, workdir)
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.2.0", "", CreateReleaseOptions{Tag: "v1.2.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	seedArtifact(bucket, "1.2.0")
	bucket.Seed(latestKey, []byte("1.2.0\n"))
	res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
	if !res.Success {
		t.Fatalf("UpdateLatest: %s", res.Error.Message)
	}
	if res.Data.Current != "1.2.0" || res.Data.Latest != "1.2.0" || res.Data.Written {
		t.Errorf("UpdateLatest() = %+v, want 1.2.0 and nothing written", res.Data)
	}
	if n := bucket.PutCount(latestKey); n != 0 {
		t.Errorf("latest.txt PUT count = %d, want 0", n)
	}
}

// TestReadLatest_nonS3Remote: the remote resolves as for the artifact push and must be an s3 remote.
func TestReadLatest_nonS3Remote(t *testing.T) {
	workdir := initTestRepo(t)
	if res := ReadLatest(gitmsg.ReadWorkspace(workdir), "origin"); res.Success || res.Error.Code != "NOT_S3" {
		t.Errorf("ReadLatest(origin) = %+v, want NOT_S3", res)
	}
	if res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "missing"); res.Success || res.Error.Code != "NOT_FOUND" {
		t.Errorf("UpdateLatest(missing) = %+v, want NOT_FOUND", res)
	}
}

// TestUpdateLatest_refusesUnknownRelease: --update writes and deletes nothing when latest.txt names a version that has objects and no release record in the cache.
func TestUpdateLatest_refusesUnknownRelease(t *testing.T) {
	for _, tc := range []struct {
		name    string
		records []string
	}{
		{"empty cache", nil},
		{"newer release that is not fetched", []string{"1.0.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			workdir := initTestRepo(t)
			bucket := latestTestRemote(t, workdir)
			for _, version := range tc.records {
				createLatestRelease(t, workdir, version, false)
				seedArtifact(bucket, version)
			}
			seedArtifact(bucket, "2.0.0")
			bucket.Seed(latestKey, []byte("2.0.0\n"))
			read := ReadLatest(gitmsg.ReadWorkspace(workdir), "site")
			if !read.Success || read.Data.Current != "2.0.0" || !read.Data.Unrecorded || read.Data.Written {
				t.Errorf("ReadLatest() = %+v, want current 2.0.0 with no record and nothing written", read)
			}
			res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
			if res.Success || res.Error.Code != "NO_RECORD" || !strings.Contains(res.Error.Message, "gitsocial fetch") {
				t.Errorf("UpdateLatest() = %+v, want NO_RECORD that names gitsocial fetch", res)
			}
			if n := bucket.PutCount(latestKey); n != 0 {
				t.Errorf("latest.txt PUT count = %d, want 0", n)
			}
			if body, ok := bucket.Object(latestKey); !ok || body != "2.0.0\n" {
				t.Errorf("latest.txt = %q, %v, want %q kept", body, ok, "2.0.0\n")
			}
		})
	}
}

// TestUpdateLatest_versionOrTag: a record maps to the first of its version and its tag, each without a leading v, that has objects, so --update keeps the file that the push of the record wrote.
func TestUpdateLatest_versionOrTag(t *testing.T) {
	for _, tc := range []struct {
		name, tag, version, pushed string
	}{
		{"version with a leading v", "v1.2.3", "v1.2.3", "1.2.3"},
		{"tag and version differ", "v2.0.0", "1.5.0", "2.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			workdir := initTestRepo(t)
			bucket := latestTestRemote(t, workdir)
			if res := CreateRelease(gitmsg.ReadWorkspace(workdir), tc.tag, "", CreateReleaseOptions{Tag: tc.tag, Version: tc.version}); !res.Success {
				t.Fatalf("CreateRelease: %s", res.Error.Message)
			}
			seedArtifact(bucket, tc.pushed)
			bucket.Seed(latestKey, []byte(tc.pushed+"\n"))
			res := UpdateLatest(gitmsg.ReadWorkspace(workdir), "site")
			if !res.Success || res.Data.Latest != tc.pushed || res.Data.Written {
				t.Errorf("UpdateLatest() = %+v, want %s and nothing written", res, tc.pushed)
			}
			if body, ok := bucket.Object(latestKey); !ok || body != tc.pushed+"\n" {
				t.Errorf("latest.txt = %q, %v, want %q", body, ok, tc.pushed+"\n")
			}
		})
	}
}

// TestLatestStableVersion_versionOf: the latest stable release of the records reads each release through resolve.VersionOf, for a version with a v or outer spaces, for a tag with no version, and for a tag with no v.
func TestLatestStableVersion_versionOf(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields []string
		want   string
	}{
		{"a version with outer spaces", []string{`tag="v1.0.0"; version="1.0.0"`, `version=" 3.0.0 "`}, "3.0.0"},
		{"a version with a v", []string{`tag="v1.0.0"; version="1.0.0"`, `version="v3.1.0"`}, "3.1.0"},
		{"a tag with no version", []string{`tag="v1.0.0"; version="1.0.0"`, `tag="v2.0.0"`}, "2.0.0"},
		{"a tag with no v", []string{`tag="v1.0.0"; version="1.0.0"`, `tag="2.5.0"`}, "2.5.0"},
		{"a tag that gives no version", []string{`tag="v1.0.0"; version="1.0.0"`, `tag="vault"`}, "1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			workdir := initTestRepo(t)
			ws := gitmsg.ReadWorkspace(workdir)
			for _, fields := range tc.fields {
				hash, err := git.CreateCommitOnBranch(workdir, git.BranchCommit{Branch: ReleaseBranch, Message: "A release\n\nGitMsg: ext=\"release\"; type=\"release\"; " + fields + "; v=\"0.1.0\"", Signing: git.Unsigned})
				if err != nil {
					t.Fatalf("CreateCommitOnBranch() error = %v", err)
				}
				if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}, git.Unsigned); err != nil {
					t.Fatalf("cacheReleaseFromCommit() error = %v", err)
				}
			}
			if got := LatestStableVersion(ws.RepoURL); !got.Success || got.Data != tc.want {
				t.Errorf("LatestStableVersion() = %+v, want %q", got, tc.want)
			}
		})
	}
}
