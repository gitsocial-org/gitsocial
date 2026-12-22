// push_remote_test.go - Tests that PushWithProgress honors an explicit remote parameter.
package gitmsg

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// TestPush_explicitRemoteWins sets up a workspace with two s3-shaped remotes
// (the heuristic would prefer "origin") plus a configured gitsocial.pushRemote,
// then pushes with an explicit remote name. The explicit param must win over
// both: gitmsg/* branches land on the named remote and the tracking mirror is
// written under the named remote's tracking namespace, not the heuristic's or
// config's. Also covers a state ref nested under a pushed branch name
// (refs/gitmsg/release/config vs branch gitmsg/release), whose mirror the old
// refs/remotes/<remote>/gitmsg/* namespace could never hold (directory/file
// ref conflict with the branch tracking ref), leaving it counted as unpushed
// on every later preview.
func TestPush_explicitRemoteWins(t *testing.T) {
	originRemote := t.TempDir()
	backupRemote := t.TempDir()
	for _, r := range []string{originRemote, backupRemote} {
		if err := git.EnsureBareRepo(r); err != nil {
			t.Fatalf("init remote: %v", err)
		}
	}

	work := t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatalf("init work: %v", err)
	}
	for _, kv := range [][2]string{{"user.name", "Tester"}, {"user.email", "t@example.com"}} {
		git.ExecGit(work, []string{"config", kv[0], kv[1]})
	}
	git.CreateCommit(work, git.CommitOptions{Message: "init", AllowEmpty: true})
	if _, err := git.ExecGit(work, []string{"remote", "add", "origin", originRemote}); err != nil {
		t.Fatalf("add origin: %v", err)
	}
	if _, err := git.ExecGit(work, []string{"remote", "add", "backup", backupRemote}); err != nil {
		t.Fatalf("add backup: %v", err)
	}
	// Configure a different remote so we prove the explicit param beats config too.
	git.ExecGit(work, []string{"config", "gitsocial.pushRemote", "origin"})
	git.ExecGit(work, []string{"push", "origin", "main"})
	git.ExecGit(work, []string{"push", "backup", "main"})

	// Create a gitmsg/social commit and a list ref (a refs/gitmsg/* state ref).
	if _, err := git.CreateCommitOnBranch(work, git.BranchCommit{Branch: "gitmsg/social", Message: "a post", Signing: git.Unsigned}); err != nil {
		t.Fatalf("commit on branch: %v", err)
	}
	socialTip := fullHash(work, "refs/heads/gitmsg/social")
	stateRef := "refs/gitmsg/core/forks/deadbeef"
	if err := git.WriteRef(work, stateRef, socialTip); err != nil {
		t.Fatalf("write state ref: %v", err)
	}
	// A state ref nested under a pushed branch name: the branch push creates the
	// refs/remotes/backup/gitmsg/release tracking ref before the mirror step, so
	// the old namespace couldn't hold this ref's mirror (D/F conflict).
	if _, err := git.CreateCommitOnBranch(work, git.BranchCommit{Branch: "gitmsg/release", Message: "a release", Signing: git.Unsigned}); err != nil {
		t.Fatalf("commit on branch: %v", err)
	}
	nestedRef := "refs/gitmsg/release/config"
	if err := git.WriteRef(work, nestedRef, socialTip); err != nil {
		t.Fatalf("write nested state ref: %v", err)
	}

	result, err := PushWithProgress(work, false, nil, "backup", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress(backup): %v", err)
	}
	if result.Remote != "backup" {
		t.Errorf("result.Remote = %q, want backup", result.Remote)
	}
	if result.RemoteURL != backupRemote {
		t.Errorf("result.RemoteURL = %q, want %q", result.RemoteURL, backupRemote)
	}

	// gitmsg/social must have landed on backup, NOT origin.
	if tip := remoteRef(t, backupRemote, "refs/heads/gitmsg/social"); tip != socialTip {
		t.Errorf("backup gitmsg/social = %q, want %q", tip, socialTip)
	}
	if tip := remoteRef(t, originRemote, "refs/heads/gitmsg/social"); tip != "" {
		t.Errorf("origin gitmsg/social = %q, want empty (nothing pushed to origin)", tip)
	}

	// State refs must have landed on backup.
	if tip := remoteRef(t, backupRemote, stateRef); tip != socialTip {
		t.Errorf("backup state ref = %q, want %q", tip, socialTip)
	}

	// The tracking mirror must be written under backup's tracking namespace,
	// not origin's — including the ref nested under the pushed branch name.
	if tip := localRef(t, work, TrackingRefPrefix("backup")+"core/forks/deadbeef"); tip != socialTip {
		t.Errorf("tracking mirror under backup = %q, want %q", tip, socialTip)
	}
	if tip := localRef(t, work, TrackingRefPrefix("backup")+"release/config"); tip != socialTip {
		t.Errorf("nested tracking mirror under backup = %q, want %q", tip, socialTip)
	}
	if tip := localRef(t, work, TrackingRefPrefix("origin")+"core/forks/deadbeef"); tip != "" {
		t.Errorf("tracking mirror under origin = %q, want empty", tip)
	}

	// With every mirror written, the offline preview must count zero unpushed
	// state refs (branch counts are tracked separately, via fetch).
	preview, err := GetPushPreview(work, nil, "backup", false)
	if err != nil {
		t.Fatalf("GetPushPreview: %v", err)
	}
	if preview.Refs != 0 {
		t.Errorf("preview.Refs after push = %d, want 0", preview.Refs)
	}
}

// remoteRef reads a full ref hash from a bare repo, or "" if absent.
func remoteRef(t *testing.T, bareRepo, ref string) string {
	t.Helper()
	out, err := git.ExecGit(bareRepo, []string{"rev-parse", "--verify", "--quiet", ref})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out.Stdout)
}

// localRef reads a full ref hash from a working repo, or "" if absent.
func localRef(t *testing.T, workdir, ref string) string {
	t.Helper()
	out, err := git.ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", ref})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out.Stdout)
}
