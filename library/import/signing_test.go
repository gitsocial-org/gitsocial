// signing_test.go - Tests that the writes of an import and the writes that stay on the machine or in the protocol refs have no signature
package importpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	releasepkg "github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signedCommits returns each commit of a repository that has a signature.
func signedCommits(t *testing.T, dir string) []string {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"rev-list", "--all"})
	if err != nil {
		t.Fatalf("rev-list in %s: %v", dir, err)
	}
	hashes := strings.Fields(out.Stdout)
	if len(hashes) == 0 {
		t.Fatalf("no commit in %s", dir)
	}
	raws, err := git.ReadRawCommits(dir, hashes)
	if err != nil {
		t.Fatalf("read the raw commits of %s: %v", dir, err)
	}
	var signed []string
	for _, raw := range raws {
		if raw.Kind != git.NoSignature {
			signed = append(signed, raw.Hash)
		}
	}
	return signed
}

// signingRepo makes a bare repository with an identity whose config signs each commit.
func signingRepo(t *testing.T, dir string) {
	t.Helper()
	if err := git.EnsureBareRepo(dir); err != nil {
		t.Fatalf("init %s: %v", dir, err)
	}
	for _, kv := range [][2]string{{"user.name", "Ann"}, {"user.email", "ann@example.test"}} {
		if _, err := git.ExecGit(dir, []string{"config", kv[0], kv[1]}); err != nil {
			t.Fatalf("git config %s: %v", kv[0], err)
		}
	}
	testutil.SSHSigner(t, dir, "")
}

// TestItems_neverSigned: with commit.gpgsign true, the writes of an import (the edits with no origin also), a session memo, a personal memo, a config, a list, a release artifact and the automatic merge of a sync have no signature.
func TestItems_neverSigned(t *testing.T) {
	opts := newRunOptions(t)
	testutil.SSHSigner(t, opts.Workspace.Dir, "")
	opts.Workspace = gitmsg.ReadWorkspace(opts.Workspace.Dir)
	if !opts.Workspace.Sign {
		t.Fatal("ws.Sign = false, want true")
	}
	a := stackedPlan()
	rich := richPlan()
	a.relPlan, a.socPlan = rich.relPlan, rich.socPlan
	if stats, _, err := Run(a, opts); err != nil || len(stats.Errors) != 0 {
		t.Fatalf("Run() = %+v, %v", stats.Errors, err)
	}
	a.pmPlan.Issues[1].Title = "Child renamed"
	a.pmPlan.Milestones[0].Title = "v1 renamed"
	a.revPlan.PRs[1].Title = "B renamed"
	a.relPlan.Releases[0].Body = "New release notes"
	a.socPlan.Posts[0].Content = "Hello again"
	stats, _, err := Run(a, nextRun(opts))
	if err != nil || len(stats.Errors) != 0 {
		t.Fatalf("update Run() = %+v, %v", stats.Errors, err)
	}
	if stats.UpdatedIssues+stats.UpdatedMilestones+stats.UpdatedPRs+stats.UpdatedReleases+stats.UpdatedPosts != 5 {
		t.Fatalf("update stats = %+v, want an edit of each extension", stats)
	}
	ws := gitmsg.ReadWorkspace(opts.Workspace.Dir)
	if err := gitmsg.WriteExtConfig(ws.Dir, "release", map[string]interface{}{"version": "0.1.0"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	if err := gitmsg.WriteList(ws.Dir, "social", "signing", gitmsg.ListData{Version: "0.1.0", ID: "signing", Name: "Signing"}); err != nil {
		t.Fatalf("WriteList() error = %v", err)
	}
	artifact := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(artifact, []byte("artifact"), 0o644); err != nil {
		t.Fatalf("write the artifact: %v", err)
	}
	if r := releasepkg.AddArtifacts(ws, "v1.0.0", []string{artifact}); !r.Success {
		t.Fatalf("AddArtifacts() = %+v", r.Error)
	}
	if signed := signedCommits(t, ws.Dir); len(signed) != 0 {
		t.Errorf("the workspace has the signed commits %v, want none", signed)
	}

	sessions, personal := t.TempDir(), filepath.Join(t.TempDir(), "personal")
	t.Setenv("MEMO_SESSION_DIR", sessions)
	t.Setenv("MEMO_SESSION_ID", "signing")
	t.Setenv("GITSOCIAL_PERSONAL_REPO", personal)
	signingRepo(t, filepath.Join(sessions, "signing"))
	signingRepo(t, personal)
	for _, tier := range []memo.Tier{memo.TierSession, memo.TierPersonal} {
		if r := memo.CreateMemo(ws, "A memo of the machine", "", memo.CreateMemoOptions{Tier: tier}); !r.Success {
			t.Fatalf("CreateMemo(%s) = %+v", tier, r.Error)
		}
	}
	for _, dir := range []string{filepath.Join(sessions, "signing"), personal} {
		if signed := signedCommits(t, dir); len(signed) != 0 {
			t.Errorf("the memo repository %s has the signed commits %v, want none", dir, signed)
		}
	}

	local, remote := filepath.Join(t.TempDir(), "local"), filepath.Join(t.TempDir(), "remote")
	signingRepo(t, local)
	signingRepo(t, remote)
	if _, err := git.ExecGit(local, []string{"remote", "add", "origin", remote}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	for _, dir := range []string{local, remote} {
		hash, err := git.CreateCommitTree(dir, "A note of "+filepath.Base(dir), "")
		if err != nil {
			t.Fatalf("CreateCommitTree() error = %v", err)
		}
		if err := git.WriteRef(dir, "refs/heads/gitmsg/notes", hash); err != nil {
			t.Fatalf("WriteRef() error = %v", err)
		}
	}
	if err := gitmsg.FetchAndMergeBranches(local, "origin"); err != nil {
		t.Fatalf("FetchAndMergeBranches() error = %v", err)
	}
	parents, err := git.ExecGit(local, []string{"rev-list", "--parents", "-n", "1", "refs/heads/gitmsg/notes"})
	if err != nil || len(strings.Fields(parents.Stdout)) != 3 {
		t.Fatalf("the tip after the sync = %q, %v, want a merge commit", parents.Stdout, err)
	}
	if signed := signedCommits(t, local); len(signed) != 0 {
		t.Errorf("the synced repository has the signed commits %v, want none", signed)
	}
}
