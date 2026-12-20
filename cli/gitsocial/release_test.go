// release_test.go - The latest.txt notice of release retract and release edit, the release artifacts latest command, and the repository of release list
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
)

// latestNoticeText is the part of the notice that names the repair command.
const latestNoticeText = "Run gitsocial release artifacts latest --update"

// stderrOf runs the CLI in the test process, fails on a non-zero exit, and returns stderr.
func stderrOf(t *testing.T, dir, cacheDir string, args ...string) string {
	t.Helper()
	stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
	if code != ExitSuccess {
		t.Fatalf("%v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stderr
}

// TestReleaseWrites_latestNotice: a retraction or an edit that changes the latest stable release prints the notice, and one that does not prints none.
func TestReleaseWrites_latestNotice(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "release", "init")
	// Each release takes one write, so two edits of one item in one second do not compete.
	ids := map[string]string{}
	for _, version := range []string{"1.0.0", "2.0.0", "3.0.0", "4.0.0"} {
		ids[version] = createdID(t, dir, cacheDir, "release", "create", "Release "+version, "--version", version, "--tag", "v"+version)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"edit of the body", []string{"release", "edit", ids["2.0.0"], "--body", "notes"}, ""},
		{"retraction of an older release", []string{"release", "retract", ids["1.0.0"]}, ""},
		{"edit to a prerelease", []string{"release", "edit", ids["4.0.0"], "--prerelease"}, "now 3.0.0 and artifacts/latest.txt can still name 4.0.0"},
		{"retraction of the latest release", []string{"release", "retract", ids["3.0.0"]}, "now 2.0.0 and artifacts/latest.txt can still name 3.0.0"},
	} {
		stderr := stderrOf(t, dir, cacheDir, tc.args...)
		if tc.want == "" && strings.Contains(stderr, latestNoticeText) {
			t.Errorf("%s: stderr = %q, want no notice", tc.name, stderr)
		}
		if tc.want != "" && (!strings.Contains(stderr, tc.want) || !strings.Contains(stderr, latestNoticeText)) {
			t.Errorf("%s: stderr = %q, want the notice %q", tc.name, stderr, tc.want)
		}
	}
}

// TestReleaseArtifactsLatest_command: the command shows both values, writes, deletes and refuses with --update, gives JSON, and stops with no bucket read when the workspace sync fails.
func TestReleaseArtifactsLatest_command(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	bucket := membucket.New()
	srv := httptest.NewServer(bucket)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	if out, err := exec.Command("git", "-C", dir, "remote", "add", "site", "s3://"+strings.TrimPrefix(srv.URL, "http://")+"/bucket/repo").CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v\n%s", err, out)
	}
	const latestKey = "repo/artifacts/latest.txt"
	run := func(wantCode int, args ...string) (string, string) {
		t.Helper()
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"release", "artifacts", "latest", "--remote", "site"}, args...)...)
		if code != wantCode {
			t.Fatalf("latest %v: exit %d, want %d\n%s%s", args, code, wantCode, stdout, stderr)
		}
		return stdout, stderr
	}
	wantFile := func(want string) {
		t.Helper()
		if body, ok := bucket.Object(latestKey); body != want || ok != (want != "") {
			t.Fatalf("latest.txt = %q, %v, want %q", body, ok, want)
		}
	}
	mustRunCLI(t, dir, cacheDir, "release", "init")
	ids := map[string]string{}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		ids[version] = createdID(t, dir, cacheDir, "release", "create", "Release "+version, "--version", version, "--tag", "v"+version)
	}
	bucket.Seed("repo/artifacts/1.0.0/app.tar.gz", []byte("binary"))
	bucket.Seed(latestKey, []byte("1.0.0\n"))

	stdout, stderr := run(ExitSuccess)
	if !strings.Contains(stdout, "latest.txt: 1.0.0") || !strings.Contains(stdout, "records:    1.0.0") || stderr != "" {
		t.Errorf("show of a correct file: stdout %q, stderr %q, want both 1.0.0 and no stderr", stdout, stderr)
	}
	bucket.Seed("repo/artifacts/2.0.0/app.tar.gz", []byte("binary"))
	stdout, stderr = run(ExitSuccess)
	if !strings.Contains(stdout, "latest.txt: 1.0.0") || !strings.Contains(stdout, "records:    2.0.0") || !strings.Contains(stderr, "differ") {
		t.Errorf("show of an old file: stdout %q, stderr %q, want 1.0.0, 2.0.0 and the line that they differ", stdout, stderr)
	}
	stdout, _ = run(ExitSuccess, "--json")
	var shown struct{ Current, Latest string }
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil || shown.Current != "1.0.0" || shown.Latest != "2.0.0" {
		t.Errorf("--json = %q (%v), want Current 1.0.0 and Latest 2.0.0", stdout, err)
	}
	if stdout, _ = run(ExitSuccess, "--update"); !strings.Contains(stdout, "1.0.0 → 2.0.0") {
		t.Errorf("--update stdout = %q, want the write 1.0.0 → 2.0.0", stdout)
	}
	wantFile("2.0.0\n")
	if stdout, _ = run(ExitSuccess, "--update"); !strings.Contains(stdout, "is correct: 2.0.0") {
		t.Errorf("second --update stdout = %q, want is correct", stdout)
	}
	for _, version := range []string{"2.0.0", "1.0.0"} {
		mustRunCLI(t, dir, cacheDir, "release", "retract", ids[version])
	}
	if stdout, _ = run(ExitSuccess, "--update"); !strings.Contains(stdout, "Deleted latest.txt") {
		t.Errorf("--update with no release stdout = %q, want the delete", stdout)
	}
	wantFile("")

	bucket.Seed("repo/artifacts/3.0.0/app.tar.gz", []byte("binary"))
	bucket.Seed(latestKey, []byte("3.0.0\n"))
	if _, stderr = run(ExitSuccess); !strings.Contains(stderr, "no release record of 3.0.0") {
		t.Errorf("show of an unrecorded version: stderr %q, want the line that the cache has no record", stderr)
	}
	puts := bucket.PutCount(latestKey)
	if _, stderr = run(ExitError, "--update"); !strings.Contains(stderr, "gitsocial fetch") {
		t.Errorf("--update of an unrecorded version: stderr %q, want the refusal that names gitsocial fetch", stderr)
	}
	wantFile("3.0.0\n")
	if n := bucket.PutCount(latestKey); n != puts {
		t.Errorf("latest.txt PUT count after the refusal = %d, want %d", n, puts)
	}

	// A branch ref to an object that is not in the repository makes the workspace sync fail.
	if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "broken"), []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatalf("write the broken ref: %v", err)
	}
	gets, lists := bucket.GetCount(latestKey), bucket.ListCount()
	if _, stderr = run(ExitError, "--update"); !strings.Contains(stderr, "sync workspace") {
		t.Errorf("--update after a failed sync: stderr %q, want the sync error", stderr)
	}
	if bucket.GetCount(latestKey) != gets || bucket.ListCount() != lists {
		t.Errorf("the bucket was read after the failed sync")
	}
	wantFile("3.0.0\n")
}

// TestReleaseShow_sbomOfTheWorkdir: release show and show read the SBOM summary in the workdir of -C, with the process directory outside it, on a cache with no summary.
func TestReleaseShow_sbomOfTheWorkdir(t *testing.T) {
	dir := initCLITestRepo(t)
	mustRunCLI(t, dir, t.TempDir(), "release", "init")
	sbom := filepath.Join(t.TempDir(), "sbom.spdx.json")
	if err := os.WriteFile(sbom, []byte(`{"spdxVersion": "SPDX-2.3", "packages": [{"name": "libfoo", "licenseConcluded": "MIT"}, {"name": "libbar", "licenseConcluded": "MIT"}]}`), 0o644); err != nil {
		t.Fatalf("write sbom: %v", err)
	}
	mustRunCLI(t, dir, t.TempDir(), "release", "artifacts", "record", "9.8.7", sbom)
	id := createdID(t, dir, t.TempDir(), "release", "create", "Release 9.8.7", "--version", "9.8.7", "--sbom", "sbom.spdx.json")
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"release", "show", id}, {"show", id}} {
		cacheDir := t.TempDir()
		mustRunCLI(t, dir, cacheDir, "release", "list")
		if out := mustRunCLI(t, dir, cacheDir, args...); !strings.Contains(out, "SBOM: sbom.spdx.json (SPDX-2.3) · 2 packages") {
			t.Errorf("%v: stdout = %q, want the SBOM summary of the workdir", args, out)
		}
	}
}

// TestReleaseSBOM_versionByTheRule: release sbom and the SBOM line of release show read the artifact ref of the version by resolve.VersionOf, for a stored version v7.0.0 and for a tag v8.0.0 with no version.
func TestReleaseSBOM_versionByTheRule(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "release", "init")
	sbom := filepath.Join(t.TempDir(), "sbom.spdx.json")
	if err := os.WriteFile(sbom, []byte(`{"spdxVersion": "SPDX-2.3", "packages": [{"name": "libfoo", "licenseConcluded": "MIT"}, {"name": "libbar", "licenseConcluded": "MIT"}]}`), 0o644); err != nil {
		t.Fatalf("write sbom: %v", err)
	}
	for _, tc := range []struct{ version, fields string }{{"7.0.0", `version="v7.0.0"`}, {"8.0.0", `tag="v8.0.0"`}} {
		mustRunCLI(t, dir, cacheDir, "release", "artifacts", "record", tc.version, sbom)
		hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Release " + tc.version + "\n\nGitMsg: ext=\"release\"; type=\"release\"; sbom=\"sbom.spdx.json\"; " + tc.fields + "; v=\"0.1.0\"", Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch() error = %v", err)
		}
		if out := mustRunCLI(t, dir, cacheDir, "release", "sbom", hash); !strings.Contains(out, "Packages: 2") {
			t.Errorf("release sbom of %s: stdout = %q, want the SBOM of the version %s", tc.fields, out, tc.version)
		}
		if out := mustRunCLI(t, dir, cacheDir, "release", "show", hash); !strings.Contains(out, "SBOM: sbom.spdx.json (SPDX-2.3) · 2 packages") {
			t.Errorf("release show of %s: stdout = %q, want the SBOM summary of the version %s", tc.fields, out, tc.version)
		}
	}
}

// TestReleaseSBOM_rawOverTheArtifactURL: release sbom --raw of a release with an artifact-url and no artifact ref reads the SBOM over the URL, as the summary does.
func TestReleaseSBOM_rawOverTheArtifactURL(t *testing.T) {
	const sbom = `{"spdxVersion": "SPDX-2.3", "packages": [{"name": "libfoo", "licenseConcluded": "MIT"}]}`
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = w.Write([]byte(sbom))
	}))
	defer srv.Close()
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "release", "init")
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/release", Message: "Release 9.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; artifact-url=\"" + srv.URL + "/dl\"; sbom=\"sbom.spdx.json\"; tag=\"v9.0.0\"; version=\"9.0.0\"; v=\"0.1.0\"", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "release", "sbom", "--raw", hash); code != ExitSuccess || stdout != sbom {
		t.Errorf("release sbom --raw: exit %d, stdout %q, stderr %q, want the SBOM of the artifact-url", code, stdout, stderr)
	}
	if len(paths) != 1 || paths[0] != "/dl/sbom.spdx.json" {
		t.Errorf("requests = %v, want one of /dl/sbom.spdx.json", paths)
	}
}

// TestReleaseList_workspaceByDefault: with no --repo, release list prints the releases of the workspace only, not a release of another repository in the cache, and release status counts them.
func TestReleaseList_workspaceByDefault(t *testing.T) {
	source := destructiveRepo(t)
	sourceCache := t.TempDir()
	mustRunCLI(t, source, sourceCache, "release", "create", "A release of the source", "--tag", "v1.0.0", "--version", "1.0.0")
	bare := filepath.Join(t.TempDir(), "source.git")
	runGit(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	runGit(t, source, "push", "-q", bare, "refs/heads/*:refs/heads/*", "refs/gitmsg/*:refs/gitmsg/*")
	reader := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if out := mustRunCLI(t, reader, cacheDir, "release", "list", "--repo", bare); !strings.Contains(out, "A release of the source") {
		t.Fatalf("release list --repo:\n%s\nwant the release of the source", out)
	}
	if out := mustRunCLI(t, reader, cacheDir, "release", "list"); strings.TrimSpace(out) != "No releases found" {
		t.Errorf("release list in a workspace with no release:\n%s\nwant none", out)
	}
	if out := mustRunCLI(t, reader, cacheDir, "--json", "release", "list"); strings.Contains(out, "A release of the source") || strings.TrimSpace(out) != "[]" {
		t.Errorf("release list --json in a workspace with no release:\n%s\nwant an empty list", out)
	}
	if out := mustRunCLI(t, reader, cacheDir, "release", "status"); !strings.Contains(out, "Releases: 0\n") {
		t.Errorf("release status in a workspace with no release:\n%s\nwant 0 releases", out)
	}
	if out := mustRunCLI(t, reader, cacheDir, "--json", "release", "status"); !strings.Contains(out, `"releases": 0`) {
		t.Errorf("release status --json in a workspace with no release:\n%s\nwant 0 releases", out)
	}
}
