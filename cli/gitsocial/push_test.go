// push_test.go - the human-readable push report
package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// TestPush_forkPullsLine reports the fork pull request area on the site line when the key is on, and nothing about it otherwise.
func TestPush_forkPullsLine(t *testing.T) {
	push := &gitmsg.PushResult{Remote: "origin", RemoteURL: "s3://host/bucket/", Commits: 1}
	render := func(s client.SiteOutcome) string {
		var out bytes.Buffer
		printPushResult(&out, &bytes.Buffer{}, &client.Result{Push: push, Site: s}, false)
		return out.String()
	}
	on := render(client.SiteOutcome{Published: true, Complete: true, ForkPulls: &site.ForkPullArea{Count: 2, Bytes: 1363149}})
	if !strings.Contains(on, "Site: published (fork pull requests: 2, 1.3 MB)\n") {
		t.Errorf("site line with the key on:\n%s", on)
	}
	incomplete := render(client.SiteOutcome{Published: true, ForkPulls: &site.ForkPullArea{}})
	if !strings.Contains(incomplete, "Site: published (incomplete: a bootstrap is still in progress, push again to finish; fork pull requests: 0, 0.0 MB)\n") {
		t.Errorf("site line of an incomplete site:\n%s", incomplete)
	}
	off := render(client.SiteOutcome{Published: true, Complete: true})
	if !strings.Contains(off, "Site: published\n") || strings.Contains(off, "fork") {
		t.Errorf("site line with the key off:\n%s", off)
	}
}

// TestPush_lfsLines reports the LFS objects of a push on stdout, also with nothing else to push, and the objects not sent on stderr.
func TestPush_lfsLines(t *testing.T) {
	render := func(push *gitmsg.PushResult, lfs client.LFSOutcome) (string, string) {
		var out, errOut bytes.Buffer
		printPushResult(&out, &errOut, &client.Result{Push: push, Site: client.SiteOutcome{Skipped: "non-s3 remote"}, LFSOutcome: lfs}, false)
		return out.String(), errOut.String()
	}
	sent := &gitmsg.PushResult{Remote: "backup", RemoteURL: "/srv/backup.git", Refs: 1}
	out, errOut := render(sent, client.LFSOutcome{LFSObjects: 2})
	if !strings.Contains(out, "  Refs: 1\nLFS objects: 2\nSite: skipped (non-s3 remote)\n") || errOut != "" {
		t.Errorf("sent objects:\n%s\nstderr:\n%s", out, errOut)
	}
	nothing := &gitmsg.PushResult{Remote: "backup", RemoteURL: "/srv/backup.git"}
	out, errOut = render(nothing, client.LFSOutcome{LFSObjects: 2, LFSUnsent: 2, LFSError: "git-lfs is not installed: install it, then push again"})
	if !strings.Contains(out, "Nothing to push\nLFS objects: 2\n") {
		t.Errorf("nothing else to push:\n%s", out)
	}
	if errOut != "gitsocial: 2 LFS objects not sent to backup: git-lfs is not installed: install it, then push again\n" {
		t.Errorf("stderr = %q, want one line of the objects not sent", errOut)
	}
	out, errOut = render(sent, client.LFSOutcome{})
	if strings.Contains(out, "LFS") || errOut != "" {
		t.Errorf("no pointer:\n%s\nstderr:\n%s", out, errOut)
	}
}

// TestPush_lfsNotSentGivesOneStderrLine: with no git-lfs, push --json writes nothing on stderr, and the text form writes one line of the objects not sent.
func TestPush_lfsNotSentGivesOneStderrLine(t *testing.T) {
	work, backup, cacheDir := t.TempDir(), t.TempDir(), t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatal(err)
	}
	if err := git.EnsureBareRepo(backup); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"config", "user.name", "Tester"}, {"config", "user.email", "t@example.com"}, {"commit", "--allow-empty", "-m", "init"}, {"remote", "add", "backup", backup}} {
		if _, err := git.ExecGit(work, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	artifact := filepath.Join(t.TempDir(), "app.bin")
	if err := os.WriteFile(artifact, bytes.Repeat([]byte("a"), 1<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runInProcess(t, work, cacheDir, "release", "artifacts", "record", "1.0.0", artifact); code != 0 {
		t.Fatalf("artifacts record: %s", errOut)
	}
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		if len(args) > 0 && args[0] == "lfs" {
			return nil, &git.GitError{Op: "git lfs", Err: git.ErrGitExec, Stderr: "git: 'lfs' is not a git command.", Code: 1}
		}
		return git.DefaultExec(ctx, dir, args)
	})
	defer restore()

	out, errOut, code := runInProcess(t, work, cacheDir, "push", "backup", "--json")
	if code != 0 || errOut != "" || !strings.Contains(out, `"lfsUnsent": 1`) {
		t.Errorf("push --json = %d, stdout %s, stderr %q, want exit 0, lfsUnsent 1 and no stderr", code, out, errOut)
	}
	_, errOut, code = runInProcess(t, work, cacheDir, "push", "backup")
	if code != 0 || strings.Count(errOut, "not sent") != 1 || !strings.Contains(errOut, "gitsocial: 1 LFS objects not sent to backup: git-lfs is not installed: install it, then push again\n") {
		t.Errorf("push = %d, stderr %q, want exit 0 and one line of the objects not sent", code, errOut)
	}
}
