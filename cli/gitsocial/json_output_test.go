// json_output_test.go - The one JSON document of a command with --json, and the lines that go to stderr: a failed step, a done step and a warning
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestPush_failedRemoteReason: with --json, a push to a remote that refuses it prints the same shape as before, exit 1, and its reason as one gitsocial: line on stderr.
func TestPush_failedRemoteReason(t *testing.T) {
	dir, cacheDir, _ := flagFixture(t)
	origin := strings.TrimSpace(gitOutput(t, dir, "remote", "get-url", "origin"))
	other := t.TempDir()
	runGit(t, other, "clone", "-q", "-b", "main", origin, ".")
	runGit(t, other, "-c", "user.email=b@example.com", "-c", "user.name=B", "commit", "-q", "--allow-empty", "-m", "ahead")
	runGit(t, other, "push", "-q", "origin", "main")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "behind")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "push")
	if code != ExitError || jsonDocuments(t, stdout) != 1 || !strings.HasPrefix(stderr, "gitsocial: push failed for origin: ") {
		t.Errorf("--json push to a remote that refuses it: exit %d, want %d, one document and the reason on stderr\nstdout: %s\nstderr: %s", code, ExitError, stdout, stderr)
	}
}

// TestRemoteAdd_doneStepsBeforeTheError: with --json, when --site fails after the remote is added, each done step is one gitsocial: line on stderr before the JSON error.
func TestRemoteAdd_doneStepsBeforeTheError(t *testing.T) {
	dir, cacheDir := initLocalOriginRepo(t), t.TempDir()
	tree := strings.TrimSpace(gitOutput(t, dir, "hash-object", "-t", "tree", "-w", os.DevNull))
	commit := strings.TrimSpace(gitOutput(t, dir, "commit-tree", tree, "-m", "no JSON object"))
	runGit(t, dir, "update-ref", "refs/gitmsg/core/config", commit)
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "remote", "add", "other", t.TempDir(), "--default", "--site")
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if code != ExitError || !jsonError(stdout) || len(lines) != 2 || !strings.HasPrefix(lines[0], `gitsocial: Added remote "other"`) || !strings.HasPrefix(lines[1], "gitsocial: Default push remote(s): ") {
		t.Errorf("--json remote add with a failed --site: exit %d, want %d, the two done steps on stderr and the JSON error\nstdout: %s\nstderr: %s", code, ExitError, stdout, stderr)
	}
}

// TestMirror_dryRunJSON: mirror --dry-run --json prints the plan as one JSON document and contacts no host.
func TestMirror_dryRunJSON(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "--json", "mirror", "--dry-run", "https://forge.example/org/repo", "s3://s3.example/bucket/repo")
	var plan map[string]any
	if code != ExitSuccess || jsonDocuments(t, stdout) != 1 || json.Unmarshal([]byte(stdout), &plan) != nil || plan["forge"] == nil || plan["buckets"] == nil {
		t.Errorf("--json mirror --dry-run: exit %d, want 0 and the plan as one document\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
}

// TestCLI_warningsWithJSON: a warning that the text form prints is one gitsocial: line on stderr with --json.
func TestCLI_warningsWithJSON(t *testing.T) {
	dir, cacheDir, _ := flagFixture(t)
	origin := strings.TrimSpace(gitOutput(t, dir, "remote", "get-url", "origin"))
	setGitIdentity(t)
	runGit(t, dir, "checkout", "-q", "feature-merge")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "unpushed")
	runGit(t, dir, "checkout", "-q", "main")
	for _, row := range []struct {
		args []string
		line string
	}{
		{[]string{"review", "pr", "create", "Warned", "--base", "main", "--head", "feature-merge"}, "gitsocial: local feature-merge is 1 commit(s) ahead of origin"},
		{[]string{"fork", "create", origin, t.TempDir() + "/fork", "--to", t.TempDir(), "--full"}, "gitsocial: --full has no effect on "},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, row.args...)...)
		if code != ExitSuccess || jsonDocuments(t, stdout) != 1 || !strings.Contains(stderr, row.line) {
			t.Errorf("--json %v: exit %d, want 0, one document and %q on stderr\nstdout: %s\nstderr: %s", row.args, code, row.line, stdout, stderr)
		}
	}
}

// setGitIdentity gives git an author and a committer, for a clone that has no user config.
func setGitIdentity(t *testing.T) {
	for key, value := range map[string]string{"GIT_AUTHOR_NAME": "A", "GIT_COMMITTER_NAME": "A", "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_EMAIL": "a@example.com"} {
		t.Setenv(key, value)
	}
}

// initLocalOriginRepo is a repository with one commit and a local bare origin.
func initLocalOriginRepo(t *testing.T) string {
	t.Helper()
	dir, origin := initCLITestRepo(t), t.TempDir()
	runGit(t, origin, "init", "-q", "--bare")
	runGit(t, dir, "remote", "set-url", "origin", origin)
	return dir
}
