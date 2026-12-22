// transfer_hook_test.go - a transfer shows the output of a hook of the repository while it runs

package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestExecGitTransferContext_showsTheOutputOfAHook: the stdout of a pre-push hook goes to the stdout writer and its stderr to the stderr writer, and the result keeps the stdout of git.
func TestExecGitTransferContext_showsTheOutputOfAHook(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", remote).CombinedOutput(); err != nil {
		t.Fatalf("init the remote: %v: %s", err, out)
	}
	hooks := t.TempDir()
	hook := "#!/bin/sh\nprintf 'hook says out\\n'\nprintf 'hook says err\\n' >&2\n"
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	var errShown, outShown strings.Builder
	args := []string{"-c", "core.hooksPath=" + hooks, "push", "--porcelain", remote, "HEAD:refs/heads/hooked"}
	result, err := ExecGitTransferContext(context.Background(), dir, args, &errShown, &outShown)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if !strings.Contains(outShown.String(), "hook says out") || strings.Contains(outShown.String(), "hook says err") {
		t.Errorf("the stdout writer = %q, want the stdout line of the hook only", outShown.String())
	}
	if !strings.Contains(errShown.String(), "hook says err") || strings.Contains(errShown.String(), "hook says out") {
		t.Errorf("the stderr writer = %q, want the stderr line of the hook only", errShown.String())
	}
	if !strings.Contains(result.Stdout, "refs/heads/hooked") {
		t.Errorf("the result has no ref line of git: %q", result.Stdout)
	}
	quiet, err := ExecGitTransferContext(context.Background(), dir, append(slices.Clone(args[:4]), remote, "HEAD:refs/heads/quiet"), nil, nil)
	if both := quiet.Stdout + quiet.Stderr; err != nil || !strings.Contains(both, "hook says out") || !strings.Contains(both, "hook says err") {
		t.Errorf("with no writer the result = %q, %q, %v, want the lines of the hook", quiet.Stdout, quiet.Stderr, err)
	}
	if !strings.Contains(result.Stdout, "refs/heads/hooked") {
		t.Errorf("the result has no ref line of git: %q", result.Stdout)
	}
}
