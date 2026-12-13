// personal_test.go - Tests for the personal sync command
package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

func TestPersonalSync_localAheadConfig(t *testing.T) {
	personal := filepath.Join(t.TempDir(), "personal")
	t.Setenv("GITSOCIAL_PERSONAL_REPO", personal)
	remote := t.TempDir()
	if _, err := git.ExecGit(remote, []string{"init", "--bare"}); err != nil {
		t.Fatalf("init remote: %v", err)
	}
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "personal", "init", "--remote", remote); code != 0 {
		t.Fatalf("personal init: exit %d\n%s%s", code, stdout, stderr)
	}
	for _, kv := range [][]string{{"user.email", "cli-test@test.com"}, {"user.name", "CLI Test"}} {
		if _, err := git.ExecGit(personal, []string{"config", kv[0], kv[1]}); err != nil {
			t.Fatalf("config %s: %v", kv[0], err)
		}
	}
	writeConfig := func(value string) {
		t.Helper()
		if err := gitmsg.WriteExtConfig(personal, settings.PersonalConfigExt, map[string]interface{}{"test.key": value}); err != nil {
			t.Fatalf("WriteExtConfig() error = %v", err)
		}
	}
	writeConfig("first")
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "personal", "sync"); code != 0 {
		t.Fatalf("first personal sync: exit %d\n%s%s", code, stdout, stderr)
	}

	writeConfig("second")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "personal", "sync")

	if code != 0 {
		t.Fatalf("personal sync with an unpushed config: exit %d\n%s%s", code, stdout, stderr)
	}
	const ref = "refs/gitmsg/core/config"
	local, err := git.ExecGit(personal, []string{"rev-parse", ref})
	if err != nil {
		t.Fatalf("read local %s: %v", ref, err)
	}
	pushed, err := git.ExecGit(remote, []string{"rev-parse", ref})
	if err != nil {
		t.Fatalf("read remote %s: %v", ref, err)
	}
	if strings.TrimSpace(pushed.Stdout) != strings.TrimSpace(local.Stdout) {
		t.Errorf("remote %s = %q, want the local tip %q", ref, pushed.Stdout, local.Stdout)
	}
}

// TestPersonalInit_replacesTheOrigin checks that init with a remote adds the origin, and that a second init replaces it.
func TestPersonalInit_replacesTheOrigin(t *testing.T) {
	personal := filepath.Join(t.TempDir(), "personal")
	t.Setenv("GITSOCIAL_PERSONAL_REPO", personal)
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, remote := range []string{"https://example.invalid/first.git", "https://example.invalid/second.git"} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, "personal", "init", "--remote", remote); code != 0 {
			t.Fatalf("personal init --remote %s: exit %d\n%s%s", remote, code, stdout, stderr)
		}
		if got := gitOutput(t, personal, "config", "remote.origin.url"); got != remote {
			t.Errorf("after init --remote %s, remote.origin.url = %q", remote, got)
		}
	}
}

// TestPersonalSync_lineOfEachFailure checks the error line of sync with no origin and of a push of the state refs that fails, and the remote line of status with no origin.
func TestPersonalSync_lineOfEachFailure(t *testing.T) {
	personal := filepath.Join(t.TempDir(), "personal")
	t.Setenv("GITSOCIAL_PERSONAL_REPO", personal)
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "personal", "init"); code != 0 {
		t.Fatalf("personal init: exit %d\n%s", code, stderr)
	}
	if _, stderr, code := runInProcess(t, dir, cacheDir, "personal", "sync"); code != 1 || stderr != "error: personal repo has no origin remote: run gitsocial personal init --remote <url>\n" {
		t.Errorf("personal sync with no origin = exit %d, stderr %q", code, stderr)
	}
	if stdout, _, _ := runInProcess(t, dir, cacheDir, "personal", "status"); !strings.Contains(stdout, "remote:      (none") {
		t.Errorf("personal status with no origin = %q, want the remote line of no origin", stdout)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, stderr, code := runInProcess(t, dir, cacheDir, "personal", "init", "--remote", missing); code != 0 {
		t.Fatalf("personal init --remote: exit %d\n%s", code, stderr)
	}
	_, stderr, code := runInProcess(t, dir, cacheDir, "personal", "sync", "--push-only")
	if want := "error: push gitmsg refs: git push origin refs/gitmsg/*:refs/gitmsg/*: fatal: '" + missing + "' does not appear to be a git repository\n"; code != 1 || !strings.HasPrefix(stderr, want) {
		t.Errorf("personal sync --push-only to a missing remote = exit %d, stderr %q, want exit 1, stderr starting %q", code, stderr, want)
	}
}
