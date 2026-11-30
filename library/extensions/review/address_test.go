// address_test.go - The address that a merge and a diff give to git for another repository
package review

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// bareCopyAt clones origin bare into a directory of the given name and returns its path; a name with .git twice gives an identity that names no directory.
func bareCopyAt(t *testing.T, origin, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if _, err := git.ExecGit(filepath.Dir(dir), []string{"clone", "--bare", origin, dir}); err != nil {
		t.Fatalf("clone %s: %v", name, err)
	}
	return dir
}

// TestMergePR_fetchesTheForkAtItsAddress merges a pull request of a registered fork that no git remote has: the head is fetched from the address of the fork, not from its identity.
func TestMergePR_fetchesTheForkAtItsAddress(t *testing.T) {
	setupTestDB(t)
	upstreamOrigin := initBareOrigin(t)
	forkAddress := bareCopyAt(t, upstreamOrigin, "fork.git.git")
	alice := cloneAs(t, upstreamOrigin, "alice", "alice@test.com")
	bob := cloneAs(t, forkAddress, "bob", "bob@test.com")
	upstreamURL := gitmsg.ReadWorkspace(alice).RepoURL
	if forkURL := gitmsg.ReadWorkspace(bob).RepoURL; forkURL == protocol.RepoID(forkAddress) {
		t.Fatalf("the identity %q of the fork should differ from its address", forkURL)
	}
	pushBranch(t, bob, "feature")
	if err := gitmsg.AddFork(alice, forkAddress); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	forkTip, err := git.ReadRef(bob, "feature")
	if err != nil {
		t.Fatalf("read the fork feature tip: %v", err)
	}
	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: string(upstreamURL + "#branch:main"), Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	merged := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyFF)
	if !merged.Success {
		t.Fatalf("MergePR: %s", merged.Error.Message)
	}
	if mainTip, err := git.ReadRef(alice, "main"); err != nil || mainTip != forkTip {
		t.Errorf("upstream main = %s (%v), want the fork feature tip %s", mainTip, err, forkTip)
	}
}

// TestDiff_fetchesTheBaseAtTheOriginAddress resolves the diff of a pull request whose base is the workspace and whose head is in another repository: the base is fetched from the origin address, not from the identity.
func TestDiff_fetchesTheBaseAtTheOriginAddress(t *testing.T) {
	upstreamOrigin := initBareOrigin(t)
	originAddress := bareCopyAt(t, upstreamOrigin, "origin.git.git")
	ws := gitmsg.ReadWorkspace(cloneAs(t, originAddress, "alice", "alice@test.com"))
	if ws.RepoURL == protocol.RepoID(string(ws.Address)) {
		t.Fatalf("the identity %q of the workspace should differ from its address", ws.RepoURL)
	}
	cacheDir := t.TempDir()
	ctx := ResolveDiffContext(ws, cacheDir, "#branch:main", upstreamOrigin+"#branch:main")
	if want := fetch.ForkCodeRefPrefix + fetch.URLHash(ws.RepoURL) + "/main"; ctx.Base != want {
		t.Errorf("base = %q, want the fetched upstream ref %q", ctx.Base, want)
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		t.Fatalf("EnsureForkRepository: %v", err)
	}
	remote, err := git.ExecGit(forkDir, []string{"config", "--get", "remote.remote-" + fetch.URLHash(ws.RepoURL) + ".url"})
	if err != nil {
		t.Fatalf("read the base remote URL: %v", err)
	}
	if got := strings.TrimSpace(remote.Stdout); got != string(ws.Address) {
		t.Errorf("base remote URL = %q, want the origin address %q", got, ws.Address)
	}
}

// TestDiff_noRemoteWithNoOriginAddress resolves the diff of a pull request whose base is a workspace with no remote: no remote with an empty URL is added, and the base stays on the lent workspace branch.
func TestDiff_noRemoteWithNoOriginAddress(t *testing.T) {
	upstreamOrigin := initBareOrigin(t)
	dir := cloneAs(t, upstreamOrigin, "alice", "alice@test.com")
	if _, err := git.ExecGit(dir, []string{"remote", "remove", "origin"}); err != nil {
		t.Fatalf("remove origin: %v", err)
	}
	ws := gitmsg.ReadWorkspace(dir)
	if ws.Address != "" {
		t.Fatalf("Address = %q, want none", ws.Address)
	}
	cacheDir := t.TempDir()
	ctx := ResolveDiffContext(ws, cacheDir, "#branch:main", upstreamOrigin+"#branch:main")
	if ctx.Base != "refs/workspace/main" {
		t.Errorf("base = %q, want the lent workspace branch", ctx.Base)
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		t.Fatalf("EnsureForkRepository: %v", err)
	}
	if remotes, err := git.ExecGit(forkDir, []string{"remote"}); err != nil || strings.Contains(remotes.Stdout, "remote-"+fetch.URLHash(ws.RepoURL)) {
		t.Errorf("remotes of the fork repository = %q (%v), want none for the workspace", remotes.Stdout, err)
	}
}
