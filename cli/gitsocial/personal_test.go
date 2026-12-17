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
	for _, kv := range [][]string{{"user.email", "cli-test@test.com"}, {"user.name", "CLI Test"}} {
		gitOutput(t, personal, "config", kv[0], kv[1])
	}
	if err := gitmsg.WriteExtConfig(personal, settings.PersonalConfigExt, map[string]interface{}{"test.key": "value"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	_, stderr, code := runInProcess(t, dir, cacheDir, "personal", "sync", "--push-only")
	if want := "error: push gitmsg refs: git push origin refs/gitmsg/*:refs/gitmsg/*: fatal: '" + missing + "' does not appear to be a git repository\n"; code != 1 || !strings.HasPrefix(stderr, want) {
		t.Errorf("personal sync --push-only to a missing remote = exit %d, stderr %q, want exit 1, stderr starting %q", code, stderr, want)
	}
}

// personalMachine is one machine of a user: its personal repository and its cache directory.
type personalMachine struct{ repo, cacheDir string }

// newPersonalMachine makes a machine whose personal repository has remote as its origin.
func newPersonalMachine(t *testing.T, dir, remote string) personalMachine {
	t.Helper()
	m := personalMachine{repo: filepath.Join(t.TempDir(), "personal"), cacheDir: t.TempDir()}
	m.run(t, dir, "personal", "init", "--remote", remote)
	for _, kv := range [][]string{{"user.email", "cli-test@test.com"}, {"user.name", "CLI Test"}} {
		gitOutput(t, m.repo, "config", kv[0], kv[1])
	}
	return m
}

// run runs a command that must succeed on the machine and returns its stdout.
func (m personalMachine) run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	t.Setenv("GITSOCIAL_PERSONAL_REPO", m.repo)
	stdout, stderr, code := runInProcess(t, dir, m.cacheDir, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stdout
}

// newBareRemote makes an empty bare repository.
func newBareRemote(t *testing.T) string {
	t.Helper()
	remote := t.TempDir()
	gitOutput(t, remote, "init", "--bare", "-q")
	return remote
}

// TestPersonalSync_emptyRemote: the first sync to an empty remote succeeds with nothing to push, and then pushes a memo with no --push-only before it.
func TestPersonalSync_emptyRemote(t *testing.T) {
	dir := initCLITestRepo(t)
	t.Run("nothing to push", func(t *testing.T) {
		m := newPersonalMachine(t, dir, newBareRemote(t))
		for _, flag := range [][]string{nil, {"--fetch-only"}, {"--push-only"}} {
			m.run(t, dir, append([]string{"personal", "sync"}, flag...)...)
		}
	})
	t.Run("a memo", func(t *testing.T) {
		remote := newBareRemote(t)
		m := newPersonalMachine(t, dir, remote)
		m.run(t, dir, "memo", "create", "A personal memo", "--scope", "personal", "--body", "x")
		m.run(t, dir, "personal", "sync")
		if got, want := gitOutput(t, remote, "rev-parse", "gitmsg/memo"), gitOutput(t, m.repo, "rev-parse", "gitmsg/memo"); got != want {
			t.Errorf("gitmsg/memo of the remote = %s, want %s", got, want)
		}
	})
}

// TestPersonalSync_secondMachine: the first sync of a machine with no memo gets the memos of the remote, and memo list shows them.
func TestPersonalSync_secondMachine(t *testing.T) {
	dir, remote := initCLITestRepo(t), newBareRemote(t)
	first, second := newPersonalMachine(t, dir, remote), newPersonalMachine(t, dir, remote)
	first.run(t, dir, "memo", "create", "A personal memo", "--scope", "personal", "--body", "x")
	first.run(t, dir, "personal", "sync", "--push-only")
	second.run(t, dir, "personal", "sync")
	if got := second.run(t, dir, "memo", "list", "--tier", "personal"); !strings.Contains(got, "A personal memo") {
		t.Errorf("memo list of the second machine = %q, want the memo of the first", got)
	}
}

// TestPersonalSync_originOnly: with gitsocial.pushRemote set, the memos and the settings both go to origin and come from it.
func TestPersonalSync_originOnly(t *testing.T) {
	dir, origin, backup := initCLITestRepo(t), newBareRemote(t), newBareRemote(t)
	m := newPersonalMachine(t, dir, origin)
	gitOutput(t, m.repo, "remote", "add", "backup", backup)
	gitOutput(t, m.repo, "config", "gitsocial.pushRemote", "backup")
	m.run(t, dir, "memo", "create", "A personal memo", "--scope", "personal", "--body", "x")
	if err := gitmsg.WriteExtConfig(m.repo, settings.PersonalConfigExt, map[string]interface{}{"test.key": "value"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	m.run(t, dir, "personal", "sync", "--push-only")
	other := newPersonalMachine(t, dir, origin)
	other.run(t, dir, "personal", "sync")
	other.run(t, dir, "memo", "create", "A memo of another machine", "--scope", "personal", "--body", "x")
	other.run(t, dir, "personal", "sync")
	m.run(t, dir, "personal", "sync", "--fetch-only")
	if got := m.run(t, dir, "memo", "list", "--tier", "personal"); !strings.Contains(got, "A memo of another machine") {
		t.Errorf("memo list after the fetch = %q, want the memo that only origin has", got)
	}
	if got := gitOutput(t, origin, "for-each-ref", "--format=%(refname)"); got != "refs/gitmsg/core/config\nrefs/heads/gitmsg/memo" {
		t.Errorf("refs of origin = %q, want the settings and the memos", got)
	}
	if got := gitOutput(t, backup, "for-each-ref"); got != "" {
		t.Errorf("refs of the other remote = %q, want none", got)
	}
}
