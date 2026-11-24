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
