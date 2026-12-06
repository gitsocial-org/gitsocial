// push_lfs_test.go - tests for the LFS objects of the artifact refs in a push
package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

const artifactRef = "refs/gitmsg/release/1.0.0/artifacts"

// requireGitLFS skips the test when git-lfs is not on PATH, and fails it in the full tier.
func requireGitLFS(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git-lfs"); err != nil {
		if os.Getenv("GITSOCIAL_TEST_FULL") != "" {
			t.Fatal("git-lfs is not on PATH: the full tier needs it")
		}
		t.Skip("git-lfs is not on PATH")
	}
}

// bareRemote returns a new bare repository in the temp directory of the test.
func bareRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.EnsureBareRepo(dir); err != nil {
		t.Fatalf("init remote: %v", err)
	}
	return dir
}

// recordArtifact records one file of the given size as an artifact of the version and returns the sha256 of its content.
func recordArtifact(t *testing.T, ws gitmsg.Workspace, version string, size int) string {
	t.Helper()
	return recordNamedArtifact(t, ws, version, "app-"+version+".bin", size)
}

// recordNamedArtifact records one file with a name and a size as an artifact of the version and returns the sha256 of its content.
func recordNamedArtifact(t *testing.T, ws gitmsg.Workspace, version, name string, size int) string {
	t.Helper()
	data := []byte(strings.Repeat("a", size))
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	if res := release.AddArtifacts(ws, version, []string{path}); !res.Success {
		t.Fatalf("AddArtifacts(%s): %s", version, res.Error.Message)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// lfsWorkspace returns a workspace with an origin, a remote named backup and one artifact over 1 MiB, with the oid of the artifact.
func lfsWorkspace(t *testing.T) (gitmsg.Workspace, string, string, string) {
	t.Helper()
	testutil.OpenTempCache(t, "")
	origin, backup := bareRemote(t), bareRemote(t)
	work := setupWork(t, origin)
	if _, err := git.ExecGit(work, []string{"remote", "add", "backup", backup}); err != nil {
		t.Fatalf("add backup: %v", err)
	}
	ws := gitmsg.ReadWorkspace(work)
	return ws, origin, backup, recordArtifact(t, ws, "1.0.0", 1<<20+1)
}

// lfsObjectPath returns the place of an LFS object in a bare repository.
func lfsObjectPath(bare, oid string) string {
	return filepath.Join(bare, "lfs", "objects", oid[:2], oid[2:4], oid)
}

// lfsExecutor replaces the git executor: each git lfs call goes to onLFS, each other call to git.
func lfsExecutor(t *testing.T, onLFS func(args []string) (*git.ExecResult, error)) {
	t.Helper()
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		if len(args) > 0 && args[0] == "lfs" {
			return onLFS(args)
		}
		return git.DefaultExec(ctx, dir, args)
	})
	t.Cleanup(restore)
}

// noLFSExecutor fails the test on each git lfs call.
func noLFSExecutor(t *testing.T) {
	t.Helper()
	lfsExecutor(t, func(args []string) (*git.ExecResult, error) {
		t.Errorf("git %s started, want no git lfs call", strings.Join(args, " "))
		return nil, &git.GitError{Op: "git lfs", Err: git.ErrGitExec, Code: 1}
	})
}

// TestPush_sendsTheLFSObjectsOfAnArtifact: the real git-lfs sends the object of an artifact to the remote of the push and not to origin.
func TestPush_sendsTheLFSObjectsOfAnArtifact(t *testing.T) {
	requireGitLFS(t)
	ws, origin, backup, oid := lfsWorkspace(t)

	res, err := Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if res.LFSObjects != 1 || res.LFSUnsent != 0 || res.LFSError != "" {
		t.Errorf("LFS outcome = %+v, want 1 object sent", res.LFSOutcome)
	}
	if _, err := os.Stat(lfsObjectPath(backup, oid)); err != nil {
		t.Errorf("the object is not on backup: %v", err)
	}
	if _, err := git.ReadRef(backup, artifactRef); err != nil {
		t.Errorf("the artifact ref is not on backup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(origin, "lfs")); err == nil {
		t.Error("origin got LFS objects from a push to backup")
	}
}

// TestPush_sendsAnArtifactWithANameThatGitQuotes: the real git-lfs sends the object of an artifact whose name git quotes.
func TestPush_sendsAnArtifactWithANameThatGitQuotes(t *testing.T) {
	requireGitLFS(t)
	testutil.OpenTempCache(t, "")
	backup := bareRemote(t)
	work := setupWork(t, bareRemote(t))
	if _, err := git.ExecGit(work, []string{"remote", "add", "backup", backup}); err != nil {
		t.Fatalf("add backup: %v", err)
	}
	ws := gitmsg.ReadWorkspace(work)
	oid := recordNamedArtifact(t, ws, "1.0.0", "app-\u00e4.bin", 1<<20+1)

	res, err := Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if res.LFSObjects != 1 || res.LFSUnsent != 0 {
		t.Errorf("LFS outcome = %+v, want 1 object sent", res.LFSOutcome)
	}
	if _, err := os.Stat(lfsObjectPath(backup, oid)); err != nil {
		t.Errorf("the object is not on backup: %v", err)
	}
}

// TestPush_linkedWorktreeSendsTheLFSObjects: an artifact recorded in a linked worktree is sent by a push from that worktree.
func TestPush_linkedWorktreeSendsTheLFSObjects(t *testing.T) {
	requireGitLFS(t)
	testutil.OpenTempCache(t, "")
	backup := bareRemote(t)
	work := setupWork(t, bareRemote(t))
	if _, err := git.ExecGit(work, []string{"remote", "add", "backup", backup}); err != nil {
		t.Fatalf("add backup: %v", err)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	if _, err := git.ExecGit(work, []string{"worktree", "add", "-b", "linked", linked}); err != nil {
		t.Fatalf("worktree add: %v", err)
	}
	ws := gitmsg.ReadWorkspace(linked)
	oid := recordArtifact(t, ws, "1.0.0", 1<<20+1)

	res, err := Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if res.LFSObjects != 1 || res.LFSUnsent != 0 {
		t.Errorf("LFS outcome = %+v, want 1 object sent", res.LFSOutcome)
	}
	if _, err := os.Stat(lfsObjectPath(backup, oid)); err != nil {
		t.Errorf("the object is not on backup: %v", err)
	}
}

// TestPush_worktreeObjectOfOlderCodeNeedsANewRecord: an object that older code stored in the git directory of a linked worktree is not sent, and a new record of the file sends it.
func TestPush_worktreeObjectOfOlderCodeNeedsANewRecord(t *testing.T) {
	requireGitLFS(t)
	testutil.OpenTempCache(t, "")
	backup := bareRemote(t)
	work := setupWork(t, bareRemote(t))
	if _, err := git.ExecGit(work, []string{"remote", "add", "backup", backup}); err != nil {
		t.Fatalf("add backup: %v", err)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	if _, err := git.ExecGit(work, []string{"worktree", "add", "-b", "linked", linked}); err != nil {
		t.Fatalf("worktree add: %v", err)
	}
	ws := gitmsg.ReadWorkspace(linked)
	oid := recordArtifact(t, ws, "1.0.0", 1<<20+1)
	oldPlace := lfsObjectPath(filepath.Join(work, ".git", "worktrees", "linked"), oid)
	if err := os.MkdirAll(filepath.Dir(oldPlace), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(lfsObjectPath(filepath.Join(work, ".git"), oid), oldPlace); err != nil {
		t.Fatalf("move the object to the place of older code: %v", err)
	}

	res, err := Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if res.LFSUnsent != 1 || !strings.Contains(res.LFSError, "(missing)") {
		t.Errorf("LFS outcome = %+v, want the object reported as missing", res.LFSOutcome)
	}
	recordArtifact(t, gitmsg.ReadWorkspace(work), "1.0.0", 1<<20+1)
	res, err = Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("second Push: %v", err)
	}
	if res.LFSUnsent != 0 {
		t.Errorf("LFS outcome after a new record = %+v, want the object sent", res.LFSOutcome)
	}
	if _, err := os.Stat(lfsObjectPath(backup, oid)); err != nil {
		t.Errorf("the object is not on backup: %v", err)
	}
}

// TestPushLFS_onlyArtifactRefs: one git lfs call sends the artifact refs that hold a pointer, and no other ref.
func TestPushLFS_onlyArtifactRefs(t *testing.T) {
	ws, _, _, _ := lfsWorkspace(t)
	recordArtifact(t, ws, "2.0.0", 10)
	pointer := git.FormatLFSPointer(strings.Repeat("b", 64), 5<<20)
	for _, ref := range []string{"refs/heads/assets", "refs/gitmsg/release/notes"} {
		if _, err := git.CommitFiles(ws.Dir, ref, "a pointer", map[string][]byte{"model.bin": pointer}); err != nil {
			t.Fatalf("commit %s: %v", ref, err)
		}
	}
	var calls []string
	lfsExecutor(t, func(args []string) (*git.ExecResult, error) {
		calls = append(calls, strings.Join(args, " "))
		return &git.ExecResult{}, nil
	})

	out := PushLFSObjects(ws, []string{"backup"})
	want := "lfs push backup " + artifactRef
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("git lfs calls = %q, want one call %q", calls, want)
	}
	if out != (LFSOutcome{LFSObjects: 1}) {
		t.Errorf("LFS outcome = %+v, want 1 object sent", out)
	}
}

// TestPush_withoutGitLFSKeepsTheDataPush: with no git-lfs the push sends the refs and gives the count of the objects that it did not send.
func TestPush_withoutGitLFSKeepsTheDataPush(t *testing.T) {
	ws, _, backup, _ := lfsWorkspace(t)
	lfsExecutor(t, func([]string) (*git.ExecResult, error) {
		return nil, &git.GitError{Op: "git lfs", Err: git.ErrGitExec, Stderr: "git: 'lfs' is not a git command. See 'git --help'.", Code: 1}
	})

	res, err := Push(ws, "backup", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if _, err := git.ReadRef(backup, artifactRef); err != nil {
		t.Errorf("the artifact ref is not on backup: %v", err)
	}
	if res.LFSObjects != 1 || res.LFSUnsent != 1 || !strings.Contains(res.LFSError, "git-lfs is not installed") {
		t.Errorf("LFS outcome = %+v, want 1 object not sent because git-lfs is not installed", res.LFSOutcome)
	}
}

// TestPushLFSObjects_failureTextOfGitLFS: a failed upload gives the last line of the output of git-lfs that is no hint and no progress.
func TestPushLFSObjects_failureTextOfGitLFS(t *testing.T) {
	ws, _, _, oid := lfsWorkspace(t)
	output := "Git LFS upload failed:\n  (missing) app-1.0.0.bin (" + oid + ")\nhint: Your push was rejected due to missing or corrupt local objects.\nUploading LFS objects:   0% (0/1), 0 B | 0 B/s, done."
	lfsExecutor(t, func(args []string) (*git.ExecResult, error) {
		if args[1] == "version" {
			return &git.ExecResult{Stdout: "git-lfs/3.8.1"}, nil
		}
		return nil, &git.GitError{Op: "git lfs push", Err: git.ErrGitExec, Stdout: output, Code: 2}
	})

	out := PushLFSObjects(ws, []string{"backup"})
	want := "(missing) app-1.0.0.bin (" + oid + ")"
	if out.LFSObjects != 1 || out.LFSUnsent != 1 || out.LFSError != want {
		t.Errorf("LFS outcome = %+v, want 1 object not sent with %q", out, want)
	}
}

// TestPush_s3RemoteStartsNoGitLFS: a remote with an s3 URL starts no git lfs and gives no LFS outcome.
func TestPush_s3RemoteStartsNoGitLFS(t *testing.T) {
	ws, _, _, _ := lfsWorkspace(t)
	if _, err := git.ExecGit(ws.Dir, []string{"remote", "add", "bucket", "s3://s3.example.com/b/p"}); err != nil {
		t.Fatalf("add bucket: %v", err)
	}
	noLFSExecutor(t)

	if out := PushLFSObjects(ws, []string{"bucket"}); out != (LFSOutcome{}) {
		t.Errorf("LFS outcome = %+v, want none for an s3 remote", out)
	}
}

// TestPush_dryRunAndSiteOnlyStartNoGitLFS: a dry run and a site-only push of a workspace with a pointer start no git lfs.
func TestPush_dryRunAndSiteOnlyStartNoGitLFS(t *testing.T) {
	ws, _, _, _ := lfsWorkspace(t)
	noLFSExecutor(t)

	res, err := Push(ws, "backup", Options{DryRun: true}, nil, nil)
	if err != nil {
		t.Fatalf("Push --dry-run: %v", err)
	}
	if res.LFSOutcome != (LFSOutcome{}) {
		t.Errorf("dry run LFS outcome = %+v, want none", res.LFSOutcome)
	}
	if _, err := Push(ws, "backup", Options{SiteOnly: true}, nil, nil); err == nil {
		t.Error("site-only push to a remote that is not s3 gave no error")
	}
}

// TestPushAll_scansTheArtifactRefsOneTime: a push to two remotes reads the pointers of the artifact refs one time.
func TestPushAll_scansTheArtifactRefsOneTime(t *testing.T) {
	ws, _, _, _ := lfsWorkspace(t)
	scans := 0
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		switch {
		case len(args) > 0 && args[0] == "lfs":
			return &git.ExecResult{}, nil
		case len(args) > 2 && args[0] == "for-each-ref" && args[2] == "refs/gitmsg/release/":
			scans++
		}
		return git.DefaultExec(ctx, dir, args)
	})
	t.Cleanup(restore)

	results, err := PushAll(ws, []string{"backup", "origin"}, Options{}, nil, nil, nil)
	if err != nil {
		t.Fatalf("PushAll: %v", err)
	}
	if len(results) != 2 || results[0].LFSObjects != 1 || results[1].LFSObjects != 1 {
		t.Errorf("results = %+v, want 1 LFS object for each remote", results)
	}
	if scans != 1 {
		t.Errorf("scans of the artifact refs = %d, want 1", scans)
	}
}

// TestPush_lfsProgressStep: the push names the LFS step in its progress before the upload starts.
func TestPush_lfsProgressStep(t *testing.T) {
	ws, _, _, _ := lfsWorkspace(t)
	var steps []string
	lfsExecutor(t, func([]string) (*git.ExecResult, error) {
		steps = append(steps, "upload")
		return &git.ExecResult{}, nil
	})

	onBranch := func(branch string, done, total int) {
		steps = append(steps, fmt.Sprintf("%s %d/%d", branch, done, total))
	}
	if _, err := Push(ws, "backup", Options{}, onBranch, nil); err != nil {
		t.Fatalf("Push: %v", err)
	}
	last := strings.Join(steps[len(steps)-2:], "|")
	if last != "LFS objects: sending 1 0/0|upload" {
		t.Errorf("steps = %q, want the LFS step just before the upload", steps)
	}
}

// TestLFSErrorText_timeout: an upload that reached its deadline gives the timeout as its cause.
func TestLFSErrorText_timeout(t *testing.T) {
	err := fmt.Errorf("lfs push backup: %w", context.DeadlineExceeded)
	if got := lfsErrorText(err); got != "the upload timed out after 15 minutes: push again" {
		t.Errorf("lfsErrorText() = %q, want the timeout", got)
	}
}

// TestPush_noPointerStartsNoGitLFS: a workspace with no pointer in an artifact ref starts no git lfs, and the JSON has zero counts and no error.
func TestPush_noPointerStartsNoGitLFS(t *testing.T) {
	testutil.OpenTempCache(t, "")
	work := setupWork(t, bareRemote(t))
	ws := gitmsg.ReadWorkspace(work)
	recordArtifact(t, ws, "1.0.0", 10)
	noLFSExecutor(t)

	res, err := Push(ws, "origin", Options{}, nil, nil)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if res.LFSOutcome != (LFSOutcome{}) {
		t.Errorf("LFS outcome = %+v, want none", res.LFSOutcome)
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"lfsObjects":0,"lfsUnsent":0`) || strings.Contains(string(data), "lfsError") {
		t.Errorf("JSON = %s, want lfsObjects and lfsUnsent and no lfsError", data)
	}
}
