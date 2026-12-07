// export_address_test.go - The address that the export of an artifact of a followed repository gives to LFS
package tui

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestExportArtifact_followedAtItsAddress exports an artifact of a followed repository whose LFS object is not local: it is downloaded from the upstream address of the storage clone, not from the identity.
func TestExportArtifact_followedAtItsAddress(t *testing.T) {
	testutil.OpenTempCache(t, "")
	t.Setenv("HOME", t.TempDir())
	payload := []byte("app bytes")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/o/f.git.git/info/lfs/objects/batch":
			fmt.Fprintf(w, `{"objects":[{"actions":{"download":{"href":%q}}}]}`, srv.URL+"/download")
		case "/download":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	address := srv.URL + "/o/f.git.git"
	identity := protocol.NormalizeURL(address)
	source := t.TempDir()
	if err := git.Init(source, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, args := range [][]string{{"config", "user.email", "t@t.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(source, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	pointer := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(pointer, git.FormatLFSPointer(fmt.Sprintf("%x", sha256.Sum256(payload)), int64(len(payload))), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := release.AddArtifacts(gitmsg.ReadWorkspace(source), "1.0.0", []string{pointer}); !res.Success {
		t.Fatalf("AddArtifacts: %s", res.Error.Message)
	}
	cacheDir := t.TempDir()
	storageDir := storage.GetStorageDir(cacheDir, identity)
	if _, err := git.ExecGit(source, []string{"clone", "-q", "--bare", source, storageDir}); err != nil {
		t.Fatalf("clone the storage: %v", err)
	}
	for _, args := range [][]string{{"fetch", "-q", source, "refs/gitmsg/*:refs/gitmsg/*"}, {"remote", "add", "upstream", address}} {
		if _, err := git.ExecGit(storageDir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	m := Model{workdir: workdir, cacheDir: cacheDir}
	msg, ok := m.exportArtifact(tuicore.ExportArtifactMsg{RepoURL: identity, Version: "1.0.0", Filename: "app.tar.gz"})().(exportArtifactDoneMsg)
	if !ok || msg.err != nil {
		t.Fatalf("exportArtifact() = %+v, want the object of the upstream address", msg)
	}
	if got, err := os.ReadFile(msg.path); err != nil || string(got) != string(payload) {
		t.Errorf("exported artifact = %q, %v, want %q", got, err, payload)
	}
}

// TestExportArtifact_cloneOfTheCache: an artifact of a repository that is a workspace of the cache is read from its clone, with no store.
func TestExportArtifact_cloneOfTheCache(t *testing.T) {
	testutil.OpenTempCache(t, "")
	t.Setenv("HOME", t.TempDir())
	clone, origin := t.TempDir(), t.TempDir()
	if err := git.Init(clone, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, step := range []struct {
		dir  string
		args []string
	}{{origin, []string{"init", "--bare", "-q"}}, {clone, []string{"remote", "add", "origin", origin}}, {clone, []string{"config", "user.email", "t@t.com"}}, {clone, []string{"config", "user.name", "T"}}} {
		if _, err := git.ExecGit(step.dir, step.args); err != nil {
			t.Fatalf("git %v: %v", step.args, err)
		}
	}
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("release notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	cloneWs := gitmsg.ReadWorkspace(clone)
	if res := release.AddArtifacts(cloneWs, "1.0.0", []string{file}); !res.Success {
		t.Fatalf("AddArtifacts: %s", res.Error.Message)
	}
	if _, err := fetch.SyncWorkspaceLocal(cloneWs, nil); err != nil {
		t.Fatal(err)
	}
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	m := Model{workdir: workdir, cacheDir: t.TempDir()}
	msg, ok := m.exportArtifact(tuicore.ExportArtifactMsg{RepoURL: cloneWs.RepoURL, Version: "1.0.0", Filename: "notes.txt"})().(exportArtifactDoneMsg)
	if !ok || msg.err != nil {
		t.Fatalf("exportArtifact() = %+v, want the artifact of the clone", msg)
	}
	if got, err := os.ReadFile(msg.path); err != nil || string(got) != "release notes" {
		t.Errorf("exported artifact = %q, %v", got, err)
	}
	if _, err := os.Stat(storage.GetStorageDir(m.cacheDir, cloneWs.RepoURL)); !os.IsNotExist(err) {
		t.Errorf("a store of the clone exists: %v", err)
	}
}
