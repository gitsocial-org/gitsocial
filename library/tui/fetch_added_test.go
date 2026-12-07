// fetch_added_test.go - The fetch of a repository that was just added to a list
package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// TestFetchRepository_newMemberAtItsAddress fetches a new list member from the address of its member ref, not from its identity.
func TestFetchRepository_newMemberAtItsAddress(t *testing.T) {
	testutil.OpenTempCache(t, "")
	source := t.TempDir()
	if err := git.Init(source, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, args := range [][]string{{"config", "user.email", "t@t.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(source, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if _, err := git.CreateCommit(source, git.CommitOptions{Message: "first", AllowEmpty: true}); err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	address := filepath.Join(t.TempDir(), "member.git.git")
	if _, err := git.ExecGit(source, []string{"clone", "-q", "--bare", source, address}); err != nil {
		t.Fatalf("clone the member: %v", err)
	}
	identity := protocol.NormalizeURL(address)
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	cacheDir := t.TempDir()
	m := Model{workdir: workdir, cacheDir: cacheDir}
	msg, ok := m.fetchAddedRepo(address + "#branch:main")().(tuisocial.RepoFetchedAfterAddMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("fetchAddedRepo() = %+v, want a fetch at the address", msg)
	}
	upstream, err := git.ExecGit(storage.GetStorageDir(cacheDir, identity), []string{"config", "--get", "remote.upstream.url"})
	if err != nil {
		t.Fatalf("read remote.upstream.url: %v", err)
	}
	if got := strings.TrimSpace(upstream.Stdout); got != address {
		t.Errorf("remote.upstream.url = %q, want the address %q", got, address)
	}
}

// TestFetchAddedRepo_noAnswerIsAnError: the fetch after an add of a member whose remote does not answer after an earlier fetch is an error.
func TestFetchAddedRepo_noAnswerIsAnError(t *testing.T) {
	testutil.OpenTempCache(t, "")
	source := t.TempDir()
	if err := git.Init(source, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, args := range [][]string{{"config", "user.email", "t@t.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(source, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if _, err := git.CreateCommit(source, git.CommitOptions{Message: "first", AllowEmpty: true}); err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	m := Model{workdir: workdir, cacheDir: t.TempDir()}
	if msg := m.fetchAddedRepo(source + "#branch:main")().(tuisocial.RepoFetchedAfterAddMsg); msg.Err != nil {
		t.Fatalf("first fetchAddedRepo() = %+v", msg)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	if msg := m.fetchAddedRepo(source + "#branch:main")().(tuisocial.RepoFetchedAfterAddMsg); msg.Err == nil || !strings.Contains(msg.Err.Error(), "the remote did not answer") {
		t.Errorf("fetchAddedRepo() with no answer = %+v, want an error", msg)
	}
}
