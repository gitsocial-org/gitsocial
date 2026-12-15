// redirect_env_test.go - the git redirect variables of the environment do not move a call of gitsocial to another repository
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// runCLIEnv runs the binary in dir with the environment env and a cache directory of the test, and returns stdout, stderr and the exit code.
func runCLIEnv(t *testing.T, dir string, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", t.TempDir()}, args...)...)
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), code
}

// mustRunCLIEnv is runCLIEnv that fails the test on a non-zero exit and returns stdout.
func mustRunCLIEnv(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	stdout, stderr, code := runCLIEnv(t, dir, env, args...)
	if code != 0 {
		t.Fatalf("gitsocial %v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stdout
}

// personalEnv returns the environment of the test process with a personal repository of the test.
func personalEnv(t *testing.T) []string {
	t.Helper()
	return append(os.Environ(), "GITSOCIAL_PERSONAL_REPO="+filepath.Join(t.TempDir(), "personal"))
}

// TestCLI_personalSettingWithARelativeGitDir: with the GIT_DIR=.git that git gives a hook in a work tree, settings get gives the personal value.
func TestCLI_personalSettingWithARelativeGitDir(t *testing.T) {
	dir := initCLITestRepo(t)
	env := personalEnv(t)
	mustRunCLIEnv(t, dir, env, "settings", "set", "s3.concurrency", "3")
	if got := strings.TrimSpace(mustRunCLIEnv(t, dir, append(env, "GIT_DIR=.git"), "settings", "get", "s3.concurrency")); got != "3" {
		t.Errorf("settings get s3.concurrency with GIT_DIR=.git = %q, want the personal value 3", got)
	}
}

// TestCLI_personalSettingWithAnAbsoluteGitDir: with an absolute GIT_DIR of another repository, settings get and set use the personal repository, and the config ref of the other repository does not change.
func TestCLI_personalSettingWithAnAbsoluteGitDir(t *testing.T) {
	dir, other := initCLITestRepo(t), initCLITestRepo(t)
	env := personalEnv(t)
	mustRunCLIEnv(t, dir, env, "settings", "set", "s3.concurrency", "3")
	redirected := append(append([]string(nil), env...), "GIT_DIR="+filepath.Join(other, ".git"))
	if got := strings.TrimSpace(mustRunCLIEnv(t, dir, redirected, "settings", "get", "s3.concurrency")); got != "3" {
		t.Errorf("settings get s3.concurrency with an absolute GIT_DIR = %q, want the personal value 3", got)
	}
	mustRunCLIEnv(t, dir, redirected, "settings", "set", "s3.concurrency", "5")
	if got := strings.TrimSpace(mustRunCLIEnv(t, dir, env, "settings", "get", "s3.concurrency")); got != "5" {
		t.Errorf("settings get s3.concurrency after a set with an absolute GIT_DIR = %q, want 5", got)
	}
	if out, err := exec.Command("git", "-C", other, "rev-parse", "--verify", "-q", "refs/gitmsg/core/config").CombinedOutput(); err == nil {
		t.Errorf("the other repository has refs/gitmsg/core/config %s, want none", out)
	}
}

// TestS3Helper_readsThePersonalSettings: the helper that a plain git push starts in a work tree reads the personal log.level=debug, so its stderr has debug lines.
func TestS3Helper_readsThePersonalSettings(t *testing.T) {
	fullTierOnly(t)
	src, env, _, remote := pushTestRepo(t)
	env = append(env, "GITSOCIAL_PERSONAL_REPO="+filepath.Join(t.TempDir(), "personal"))
	mustRunCLIEnv(t, src, env, "settings", "set", "log.level", "debug")
	if out := gitIn(t, src, env, "push", remote, "main"); !strings.Contains(out, "level=DEBUG") {
		t.Errorf("the output of the push has no debug line of the helper:\n%s", out)
	}
}

// TestCLI_siteGitUsesTheDirectoryWithAnAbsoluteGitDir: push --site-only with -C of a repository and an absolute GIT_DIR of another repository reads the tags of the site in the -C repository, through the git process that core/site starts.
func TestCLI_siteGitUsesTheDirectoryWithAnAbsoluteGitDir(t *testing.T) {
	fullTierOnly(t)
	dir, cacheDir, fixture, env := newPushBucket(t)
	other := initCLITestRepo(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	runGit(t, dir, "tag", "v1.0.0")
	pushToBucket(t, dir, env, "--no-site", "bucket")
	out, err := runPush(t, dir, append(append([]string(nil), env...), "GIT_DIR="+filepath.Join(other, ".git")), "--site-only", "bucket")
	if err != nil || !strings.Contains(out, "Site: published") {
		t.Fatalf("push --site-only with an absolute GIT_DIR of another repository: %v\n%s", err, out)
	}
	data, ok := fixture.object("repo/.gitsocial/site/tags.json")
	if !ok {
		t.Fatalf("the site has no tags.json\n%s", out)
	}
	tags, err := objstore.BrotliDecompress(data)
	if err != nil || !strings.Contains(string(tags), `"v1.0.0"`) {
		t.Errorf("tags.json = %s, %v; want the tag v1.0.0 of the -C repository", tags, err)
	}
}
