// address_test.go - Tests for the address and the identity that a command of one repository reads
package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
)

// TestRepoFlag_listsByIdentity: --repo with a .git address lists the issues, the pull requests and the releases of the repository, which the cache keys by the identity.
func TestRepoFlag_listsByIdentity(t *testing.T) {
	source := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, source, cacheDir, "pm", "issue", "create", "An issue of the source")
	mustRunCLI(t, source, cacheDir, "review", "init")
	mustRunCLI(t, source, cacheDir, "review", "pr", "create", "A pull request of the source", "--base", "main", "--head", "feature-merge")
	mustRunCLI(t, source, cacheDir, "release", "create", "A release of the source", "--tag", "v1.0.0", "--version", "1.0.0")
	bare := filepath.Join(t.TempDir(), "source.git")
	runGit(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	runGit(t, source, "push", "-q", bare, "refs/heads/*:refs/heads/*", "refs/gitmsg/*:refs/gitmsg/*")
	reader := initCLITestRepo(t)
	// One cache for each list: a fetch with the processors of one extension marks the commits as fetched for the others.
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "list", "--repo", bare}, "An issue of the source"},
		{[]string{"review", "pr", "list", "--repo", bare}, "A pull request of the source"},
		{[]string{"release", "list", "--repo", bare}, "A release of the source"},
	} {
		if out := mustRunCLI(t, reader, t.TempDir(), tt.args...); !strings.Contains(out, tt.want) {
			t.Errorf("%v:\n%s\nwant %q", tt.args, out, tt.want)
		}
	}
}

// lfsServerAt serves the LFS batch API of one repository path, and a 404 for each other path, so a request names the address that the client was given.
func lfsServerAt(t *testing.T, repoPath string, payload []byte) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case repoPath + "/info/lfs/objects/batch":
			fmt.Fprintf(w, `{"objects":[{"actions":{"download":{"href":%q}}}]}`, srv.URL+"/download")
		case "/download":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestReleaseArtifactsExport_fetchesAtTheOriginAddress: an artifact whose LFS object is not local is downloaded from the address of the origin, not from its identity.
func TestReleaseArtifactsExport_fetchesAtTheOriginAddress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	payload := []byte("app bytes")
	srv := lfsServerAt(t, "/o/r.git.git", payload)
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "set-url", "origin", srv.URL+"/o/r.git.git")
	pointer := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(pointer, git.FormatLFSPointer(fmt.Sprintf("%x", sha256.Sum256(payload)), int64(len(payload))), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := release.AddArtifacts(gitmsg.ReadWorkspace(dir), "1.0.0", []string{pointer}); !res.Success {
		t.Fatalf("AddArtifacts: %s", res.Error.Message)
	}
	out := mustRunCLI(t, dir, t.TempDir(), "release", "artifacts", "export", "1.0.0", "app.tar.gz")
	got, err := os.ReadFile(filepath.Join(git.DownloadsDir(), "app.tar.gz"))
	if err != nil || string(got) != string(payload) {
		t.Errorf("exported artifact = %q, %v, want the object of the origin address\n%s", got, err, out)
	}
}

// TestFetch_emptyArgument: fetch and social fetch with an empty argument are a usage error with a clear message, and contact nothing.
func TestFetch_emptyArgument(t *testing.T) {
	dir := initCLITestRepo(t)
	for _, args := range [][]string{{"fetch", ""}, {"social", "fetch", " "}} {
		_, stderr, code := runInProcess(t, dir, t.TempDir(), args...)
		if code != ExitInvalidArgs || !strings.Contains(stderr, "no repository URL") {
			t.Errorf("%q: exit %d, stderr %q, want exit %d with no repository URL", args, code, stderr, ExitInvalidArgs)
		}
	}
}
