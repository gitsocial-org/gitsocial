// push_hook_test.go - gitsocial push shows what a pre-push hook prints

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPush_showsThePrePushHook: push copies the stdout of a pre-push hook to stderr for each transfer but that of the tags, and with --json its stdout stays one document.
func TestPush_showsThePrePushHook(t *testing.T) {
	dir := initCLIRepoWithBareRemote(t)
	hooks := t.TempDir()
	hook := "#!/bin/sh\nwhile read -r _ _ ref _; do printf 'hook saw %s\\n' \"$ref\"; done\n"
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"config", "core.hooksPath", hooks}, {"commit", "--allow-empty", "-m", "second"}, {"tag", "v0.0.1"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "push", "origin")
	if code != 0 || !strings.Contains(stderr, "hook saw refs/heads/main") || strings.Contains(stdout, "hook saw") {
		t.Fatalf("push = %d, stdout %q, stderr %q, want the line of the hook for main on stderr", code, stdout, stderr)
	}
	if strings.Contains(stderr, "hook saw refs/tags/") {
		t.Errorf("stderr has the stdout of the tags push: %q", stderr)
	}
	for _, args := range [][]string{{"commit", "--allow-empty", "-m", "third"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	stdout, stderr, code = runInProcess(t, dir, t.TempDir(), "--json", "push", "origin")
	var doc any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || code != 0 || !strings.Contains(stderr, "hook saw refs/heads/main") {
		t.Errorf("push --json = %d, %v, stdout %q, stderr %q, want one document and the line of the hook on stderr", code, err, stdout, stderr)
	}
}
