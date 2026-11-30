// artifacts_push_test.go - Tests for pushing release artifacts to an s3 remote:
// the latest.txt advance rules, effective site URL derivation, and an
// integration run of PushArtifacts against an in-process S3 stub (mirroring
// the locals3 server's PUT/GET surface).
package release

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"

	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// advanceCases are the contents of latest.txt and the pushed versions of the latest rule.
var advanceCases = []struct {
	name    string
	current string
	version string
	want    bool
}{
	{"missing current", "", "1.0.0", true},
	{"unparsable current", "not-a-version", "1.0.0", true},
	{"newer patch", "1.4.1", "1.4.2", true},
	{"newer minor with two digits", "1.9.0", "1.10.0", true},
	{"newer major", "1.9.9", "2.0.0", true},
	{"older", "1.4.2", "1.4.1", false},
	{"equal", "1.4.2", "1.4.2", false},
	{"prerelease never advances", "1.4.2", "2.0.0-rc1", false},
	{"prerelease over missing never advances", "", "1.0.0-beta.1", false},
	{"unparsable pushed version", "1.0.0", "latest", false},
	{"current with trailing newline", "1.4.1\n", "1.4.2", true},
	{"build metadata is ignored", "1.4.1", "1.4.2+build.5", true},
	{"equal apart from build metadata", "1.4.2+a", "1.4.2+b", false},
	{"an empty prerelease suffix never advances", "1.0.0", "2.0.0-", false},
}

// TestAdvancesLatest: the artifact writer advances latest.txt to a higher stable version through resolve.LatestRelease, and never to a release that its record marks as a prerelease.
func TestAdvancesLatest(t *testing.T) {
	for _, tt := range advanceCases {
		t.Run(tt.name, func(t *testing.T) {
			if got := advancesLatest(tt.current, tt.version, false); got != tt.want {
				t.Errorf("advancesLatest(%q, %q) = %v, want %v", tt.current, tt.version, got, tt.want)
			}
		})
	}
	if advancesLatest("1.0.0", "2.0.0", true) || advancesLatest("", "2.0.0", true) {
		t.Error("a release with the prerelease mark advanced latest.txt")
	}
}

func TestEffectiveSiteURL(t *testing.T) {
	workdir := initTestRepo(t)
	if url := effectiveSiteURL(gitmsg.ReadWorkspace(workdir), "origin"); url != "" {
		t.Fatalf("unconfigured site url = %q, want empty", url)
	}
	if err := site.WriteWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir), site.SiteCustomization{URL: "https://example.org"}); err != nil {
		t.Fatalf("WriteWorkspaceSiteCustomization: %v", err)
	}
	if url := effectiveSiteURL(gitmsg.ReadWorkspace(workdir), "origin"); url != "https://example.org/" {
		t.Fatalf("workspace site url = %q, want normalized https://example.org/", url)
	}
	git.ExecGit(workdir, []string{"config", "remote.origin." + objstore.SiteOverrideURLKey, "https://next.example.org"})
	if url := effectiveSiteURL(gitmsg.ReadWorkspace(workdir), "origin"); url != "https://next.example.org/" {
		t.Fatalf("override site url = %q, want https://next.example.org/", url)
	}
	git.ExecGit(workdir, []string{"config", "remote.origin." + objstore.SiteOverrideURLKey, "not a url"})
	if url := effectiveSiteURL(gitmsg.ReadWorkspace(workdir), "origin"); url != "https://example.org/" {
		t.Fatalf("invalid override site url = %q, want workspace fallback", url)
	}
}

// artifactStub is a minimal S3 stub for PushArtifacts: unauthenticated
// path-style GET/PUT over an in-memory key space (the subset locals3 serves
// that this flow touches).
type artifactStub struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (s *artifactStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		s.objs[key] = body
		w.WriteHeader(200)
	case http.MethodGet:
		body, ok := s.objs[key]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(body)
	default:
		w.WriteHeader(405)
	}
}

// object returns a stored object under the stub lock.
func (s *artifactStub) object(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.objs[key]
	return string(body), ok
}

// writeArtifactFile writes a named test artifact and returns its path.
func writeArtifactFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func TestPushArtifacts_integration(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")

	remoteURL := "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"
	git.ExecGit(workdir, []string{"remote", "add", "site", remoteURL})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})

	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}

	dir := t.TempDir()
	binPath := writeArtifactFile(t, dir, "app-linux-amd64.tar.gz", "binary v1")
	sumPath := writeArtifactFile(t, dir, "checksums.txt", "abc  app-linux-amd64.tar.gz\n")

	res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{binPath, sumPath}, "site")
	if !res.Success {
		t.Fatalf("PushArtifacts: %s", res.Error.Message)
	}
	if res.Data.BaseURL != "http://localhost:8080/artifacts/1.0.0" {
		t.Errorf("BaseURL = %q", res.Data.BaseURL)
	}
	if !res.Data.LatestAdvanced {
		t.Error("first non-prerelease push should advance latest.txt")
	}
	if !res.Data.RecordUpdated {
		t.Error("record without artifact-url should be updated")
	}
	if body, ok := stub.object("bucket/repo/artifacts/1.0.0/app-linux-amd64.tar.gz"); !ok || body != "binary v1" {
		t.Errorf("artifact object = %q ok=%v", body, ok)
	}
	if body, _ := stub.object("bucket/repo/artifacts/latest.txt"); body != "1.0.0\n" {
		t.Errorf("latest.txt = %q, want %q", body, "1.0.0\n")
	}
	item, err := GetReleaseItemByTagOrVersion("", "1.0.0")
	if err != nil {
		t.Fatalf("GetReleaseItemByTagOrVersion: %v", err)
	}
	if item.ArtifactURL != "http://localhost:8080/artifacts/1.0.0" {
		t.Errorf("record artifact-url = %q", item.ArtifactURL)
	}

	t.Run("re-push same version is a silent overwrite", func(t *testing.T) {
		rebuilt := writeArtifactFile(t, t.TempDir(), "app-linux-amd64.tar.gz", "binary v1 rebuilt")
		res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{rebuilt}, "site")
		if !res.Success {
			t.Fatalf("re-push: %s", res.Error.Message)
		}
		if res.Data.LatestAdvanced {
			t.Error("equal version must not advance latest.txt")
		}
		if res.Data.RecordUpdated {
			t.Error("record with artifact-url set must not be edited again")
		}
		if body, _ := stub.object("bucket/repo/artifacts/1.0.0/app-linux-amd64.tar.gz"); body != "binary v1 rebuilt" {
			t.Errorf("re-pushed object = %q, want overwrite", body)
		}
	})

	t.Run("prerelease uploads but does not advance latest", func(t *testing.T) {
		rc := writeArtifactFile(t, t.TempDir(), "app-linux-amd64.tar.gz", "binary rc")
		res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.1.0-rc1", []string{rc}, "site")
		if !res.Success {
			t.Fatalf("prerelease push: %s", res.Error.Message)
		}
		if res.Data.LatestAdvanced {
			t.Error("prerelease must not advance latest.txt")
		}
		if body, ok := stub.object("bucket/repo/artifacts/1.1.0-rc1/app-linux-amd64.tar.gz"); !ok || body != "binary rc" {
			t.Errorf("prerelease object = %q ok=%v", body, ok)
		}
		if body, _ := stub.object("bucket/repo/artifacts/latest.txt"); body != "1.0.0\n" {
			t.Errorf("latest.txt = %q, want unchanged 1.0.0", body)
		}
	})

	t.Run("newer version advances latest", func(t *testing.T) {
		next := writeArtifactFile(t, t.TempDir(), "app-linux-amd64.tar.gz", "binary v1.0.1")
		res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.1", []string{next}, "site")
		if !res.Success {
			t.Fatalf("newer push: %s", res.Error.Message)
		}
		if !res.Data.LatestAdvanced {
			t.Error("newer non-prerelease should advance latest.txt")
		}
		if body, _ := stub.object("bucket/repo/artifacts/latest.txt"); body != "1.0.1\n" {
			t.Errorf("latest.txt = %q, want 1.0.1", body)
		}
	})

	t.Run("no site url fails with config hint", func(t *testing.T) {
		bare := writeArtifactFile(t, t.TempDir(), "x.tar.gz", "x")
		git.ExecGit(workdir, []string{"remote", "add", "nourl", remoteURL})
		res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.2", []string{bare}, "nourl")
		if res.Success || res.Error.Code != "NO_SITE_URL" {
			t.Fatalf("push without site url = %+v, want NO_SITE_URL failure", res)
		}
	})
}

// TestPushArtifacts_prereleaseRecordKeepsLatest: a release that its record marks as a prerelease does not advance latest.txt.
func TestPushArtifacts_prereleaseRecordKeepsLatest(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	path := writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	if res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{path}, "site"); !res.Success || !res.Data.LatestAdvanced {
		t.Fatalf("stable push = %+v, want latest.txt advanced", res)
	}
	if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v1.1.0", "", CreateReleaseOptions{Tag: "v1.1.0", Version: "1.1.0", Prerelease: true}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.1.0", []string{path}, "site")
	if !res.Success {
		t.Fatalf("PushArtifacts: %s", res.Error.Message)
	}
	if res.Data.LatestAdvanced {
		t.Error("a prerelease record advanced latest.txt")
	}
	if body, _ := stub.object("bucket/repo/artifacts/latest.txt"); body != "1.0.0\n" {
		t.Errorf("latest.txt = %q, want the stable 1.0.0", body)
	}
}

// TestPushArtifacts_recordOfAnotherRepository: a newer prerelease record of a followed repository under the same tag neither keeps latest.txt nor gets the artifact-url, and the artifact names of a followed record are not the list of the workspace.
func TestPushArtifacts_recordOfAnotherRepository(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	const followed = "https://example.com/other/repo"
	for _, gc := range []git.Commit{
		{Hash: "f0220000000a", Message: "v1.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; version=\"1.0.0\"; prerelease=\"true\"; v=\"0.1.0\""},
		{Hash: "f0220000000b", Message: "v3.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v3.0.0\"; version=\"3.0.0\"; artifacts=\"other.tar.gz\"; artifact-url=\"https://dl.example.com/other\"; v=\"0.1.0\""},
	} {
		gc.Author, gc.Email, gc.Timestamp = "Bob", "bob@example.com", time.Unix(4000000000, 0)
		if err := cache.InsertCommits([]cache.Commit{{Hash: gc.Hash, RepoURL: followed, Branch: ReleaseBranch, AuthorName: gc.Author, AuthorEmail: gc.Email, Message: gc.Message, Timestamp: gc.Timestamp}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		processReleaseCommit(gc, protocol.ParseMessage(gc.Message), followed, ReleaseBranch)
	}
	if list := ListArtifacts(gitmsg.ReadWorkspace(workdir), "3.0.0"); list.Success {
		t.Errorf("ListArtifacts() = %+v, want no artifacts: the record of another repository is not read", list.Data)
	}
	if exp := ExportArtifact(workdir, gitmsg.ReadWorkspace(workdir).RepoURL, "", "3.0.0", "other.tar.gz", filepath.Join(t.TempDir(), "other.tar.gz")); exp.Success || exp.Error.Code != "NOT_FOUND" {
		t.Errorf("ExportArtifact() = %+v, want NOT_FOUND: the record of another repository is not read", exp)
	}
	res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")}, "site")
	if !res.Success {
		t.Fatalf("PushArtifacts: %s", res.Error.Message)
	}
	if !res.Data.LatestAdvanced || res.Data.RecordUpdated {
		t.Errorf("push = %+v, want latest.txt advanced and no record edited", res.Data)
	}
	if item, err := GetReleaseItem(protocol.CommitKey{RepoURL: followed, Hash: "f0220000000a"}); err != nil || item.ArtifactURL != "" {
		t.Errorf("record of the followed repository = %+v, %v, want no artifact-url", item, err)
	}
}

func TestArtifacts_externalStorageFallback(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	stub.mu.Lock()
	stub.objs["bucket/repo/artifacts/2.0.0/app.tar.gz"] = []byte("external bytes")
	stub.mu.Unlock()

	baseURL := srv.URL + "/bucket/repo/artifacts/2.0.0"
	res := CreateRelease(gitmsg.ReadWorkspace(workdir), "v2.0.0", "", CreateReleaseOptions{
		Tag: "v2.0.0", Version: "2.0.0", Artifacts: []string{"app.tar.gz"}, ArtifactURL: baseURL,
	})
	if !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}

	list := ListArtifacts(gitmsg.ReadWorkspace(workdir), "2.0.0")
	if !list.Success {
		t.Fatalf("ListArtifacts: %s", list.Error.Message)
	}
	if len(list.Data) != 1 || list.Data[0].Filename != "app.tar.gz" {
		t.Fatalf("ListArtifacts = %+v, want the record's filename", list.Data)
	}

	dest := filepath.Join(t.TempDir(), "app.tar.gz")
	exp := ExportArtifact(workdir, "", "", "2.0.0", "app.tar.gz", dest)
	if !exp.Success {
		t.Fatalf("ExportArtifact: %s", exp.Error.Message)
	}
	data, err := os.ReadFile(exp.Data)
	if err != nil || string(data) != "external bytes" {
		t.Fatalf("exported content = %q err=%v", data, err)
	}

	if missing := ExportArtifact(workdir, "", "", "2.0.0", "nope.tar.gz", dest); missing.Success || missing.Error.Code != "DOWNLOAD_FAILED" {
		t.Fatalf("missing external artifact = %+v, want DOWNLOAD_FAILED", missing)
	}
}

func TestPushArtifacts_nonS3Remote(t *testing.T) {
	workdir := initTestRepo(t)
	path := writeArtifactFile(t, t.TempDir(), "x.tar.gz", "x")
	res := PushArtifacts(gitmsg.ReadWorkspace(workdir), "1.0.0", []string{path}, "origin")
	if res.Success || res.Error.Code != "NOT_S3" {
		t.Fatalf("push to non-s3 remote = %+v, want NOT_S3 failure", res)
	}
}

// TestPushArtifacts_keyOfTheVersion: a push of a release whose tag is not its version writes the key of the version, and the record names that key in place of an older key of the same bucket; an artifact-url of another host stays.
func TestPushArtifacts_keyOfTheVersion(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	ws := gitmsg.ReadWorkspace(workdir)
	for _, opts := range []CreateReleaseOptions{
		{Tag: "v2", Version: "2.0.0", ArtifactURL: "http://localhost:8080/artifacts/2"},
		{Tag: "v3", Version: "3.0.0", ArtifactURL: "https://dl.example.com/v3"},
	} {
		if res := CreateRelease(ws, opts.Tag, "", opts); !res.Success {
			t.Fatalf("CreateRelease(%s): %s", opts.Tag, res.Error.Message)
		}
	}
	path := writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")
	for _, tc := range []struct{ text, version, url string }{
		{"v2", "2.0.0", "http://localhost:8080/artifacts/2.0.0"},
		{"v3", "3.0.0", "https://dl.example.com/v3"},
	} {
		res := PushArtifacts(ws, tc.text, []string{path}, "site")
		if !res.Success || res.Data.Version != tc.version {
			t.Fatalf("PushArtifacts(%s) = %+v, want the version %s", tc.text, res, tc.version)
		}
		if _, ok := stub.object("bucket/repo/artifacts/" + tc.version + "/app.tar.gz"); !ok {
			t.Errorf("PushArtifacts(%s) wrote no object under artifacts/%s/", tc.text, tc.version)
		}
		item, err := GetReleaseItemByTagOrVersion(ws.RepoURL, tc.text)
		if err != nil || item.ArtifactURL != tc.url {
			t.Errorf("the record of %s after the push = %+v, %v, want the artifact-url %s", tc.text, item, err, tc.url)
		}
	}
}

// TestReleaseWrites_textOfTwoReleases: edit, retract, record and push by a tag or a version that two live releases have stop with AMBIGUOUS, name the reference of each and write nothing; show takes the first.
func TestReleaseWrites_textOfTwoReleases(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	stub := &artifactStub{objs: map[string][]byte{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	git.ExecGit(workdir, []string{"remote", "add", "site", "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/bucket/repo"})
	git.ExecGit(workdir, []string{"config", "remote.site." + objstore.SiteOverrideURLKey, "http://localhost:8080/"})
	ws := gitmsg.ReadWorkspace(workdir)
	hashes := make([]string, 0, 2)
	for _, subject := range []string{"First", "Second"} {
		res := CreateRelease(ws, subject, "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0", AllowDuplicate: true})
		if !res.Success {
			t.Fatalf("CreateRelease(%s): %s", subject, res.Error.Message)
		}
		hashes = append(hashes, protocol.ParseRef(res.Data.ID).Value)
	}
	path := writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")
	body := "notes"
	for _, text := range []string{"v1.0.0", "1.0.0"} {
		tip, _ := git.ReadRef(workdir, "refs/heads/"+ReleaseBranch)
		for name, err := range map[string]*result.Error{
			"edit":    EditRelease(ws, text, EditReleaseOptions{Body: &body}).Error,
			"retract": RetractRelease(ws, text).Error,
			"record":  AddArtifacts(ws, text, []string{path}).Error,
			"push":    PushArtifacts(ws, text, []string{path}, "site").Error,
		} {
			if err == nil || err.Code != "AMBIGUOUS" || !strings.Contains(err.Message, "#commit:"+hashes[0]) || !strings.Contains(err.Message, "#commit:"+hashes[1]) {
				t.Errorf("%s %s = %+v, want AMBIGUOUS with the reference of each release", name, text, err)
			}
		}
		if after, _ := git.ReadRef(workdir, "refs/heads/"+ReleaseBranch); after != tip {
			t.Errorf("a write by %s wrote %s, want no write", text, after)
		}
		if refExists(workdir, "refs/gitmsg/release/1.0.0/artifacts") {
			t.Errorf("record %s wrote the artifact ref, want no write", text)
		}
		if _, ok := stub.object("bucket/repo/artifacts/1.0.0/app.tar.gz"); ok {
			t.Errorf("push %s wrote an object, want no write", text)
		}
		if show := GetSingleRelease(ws, text); !show.Success {
			t.Errorf("GetSingleRelease(%s) = %+v, want the first release", text, show)
		}
	}
}
