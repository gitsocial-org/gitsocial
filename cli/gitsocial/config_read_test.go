// config_read_test.go - Tests for the commands over a config ref that cannot be read
package main

import (
	"os"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// damageConfig puts a tip that is no JSON object on the config ref of an extension and returns that tip.
func damageConfig(t *testing.T, dir, ext string) string {
	t.Helper()
	ref := "refs/gitmsg/" + ext + "/config"
	parent, err := git.ReadRef(dir, ref)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := git.CreateCommitTree(dir, "no JSON object", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := git.WriteRef(dir, ref, hash); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(dir, ext)
	return configTip(t, dir, ext)
}

// configTip returns the tip of the config ref of an extension.
func configTip(t *testing.T, dir, ext string) string {
	t.Helper()
	tip, err := git.ReadRef(dir, "refs/gitmsg/"+ext+"/config")
	if err != nil {
		t.Fatal(err)
	}
	return tip
}

// TestConfigSet_refusesAnUnreadableConfig: config set and config site set over a config that cannot be read exit 1, print the error with the place of the repair and write nothing.
func TestConfigSet_refusesAnUnreadableConfig(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init", "--branch", "gitmsg/posts")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "A title")
	for _, tt := range []struct {
		ext  string
		args []string
	}{
		{"social", []string{"social", "config", "set", "note", "x"}},
		{"core", []string{"config", "set", "note", "x"}},
		{"core", []string{"config", "site", "set", "title", "Another title"}},
	} {
		tip := damageConfig(t, dir, tt.ext)
		ref := "refs/gitmsg/" + tt.ext + "/config"
		_, stderr, code := runInProcess(t, dir, cacheDir, tt.args...)
		if code != ExitError || !strings.Contains(stderr, ref) || !strings.Contains(stderr, "documentation/CLI.md") {
			t.Errorf("%v: exit %d, stderr %q, want exit 1 and the place of the repair", tt.args, code, stderr)
		}
		if after := configTip(t, dir, tt.ext); after != tip {
			t.Errorf("%v: the config ref moved from %s to %s", tt.args, tip, after)
		}
	}
}

// TestInit_refusesAnUnreadableConfig: each init over its config that cannot be read exits with an error that names the ref and writes nothing.
func TestInit_refusesAnUnreadableConfig(t *testing.T) {
	for _, tt := range []struct {
		ext  string
		args []string
	}{
		{"social", []string{"social", "init"}},
		{"pm", []string{"pm", "init"}},
		{"review", []string{"review", "init"}},
		{"release", []string{"release", "init"}},
		{"memo", []string{"memo", "project", "init"}},
	} {
		dir, cacheDir := initCLITestRepo(t), t.TempDir()
		mustRunCLI(t, dir, cacheDir, tt.args...)
		tip := damageConfig(t, dir, tt.ext)
		ref := "refs/gitmsg/" + tt.ext + "/config"
		_, stderr, code := runInProcess(t, dir, cacheDir, tt.args...)
		if code != ExitError || !strings.HasPrefix(stderr, "error: "+ref) || strings.Count(stderr, "\n") != 1 {
			t.Errorf("%v: exit %d, stderr %q, want one error line of the read that names %s, with no warn line before it", tt.args, code, stderr, ref)
		}
		if after := configTip(t, dir, tt.ext); after != tip {
			t.Errorf("%v: the config ref moved from %s to %s", tt.args, tip, after)
		}
	}
}

// TestConfigReaders_warnOverAnUnreadableConfig: config list and status over a config that cannot be read work with the default and print a warn line that names the ref; the warn line is one for each repository in a process, so each command has its own repository.
func TestConfigReaders_warnOverAnUnreadableConfig(t *testing.T) {
	for _, args := range [][]string{{"social", "config", "list"}, {"status"}} {
		dir, cacheDir := initCLITestRepo(t), t.TempDir()
		mustRunCLI(t, dir, cacheDir, "social", "init")
		damageConfig(t, dir, "social")
		_, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || !strings.Contains(stderr, "WARN") || !strings.Contains(stderr, "refs/gitmsg/social/config") {
			t.Errorf("%v: exit %d, stderr %q, want exit 0 and a warn line that names refs/gitmsg/social/config", args, code, stderr)
		}
	}
}

// TestReviewInit_refusesABrokenConfigRef: review init over an empty config ref file refuses at the read, names the ref and the repair, and writes no config.
func TestReviewInit_refusesABrokenConfigRef(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	out, err := git.ExecGit(dir, []string{"rev-parse", "--path-format=absolute", "--git-path", "refs/gitmsg/review/config"})
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(out.Stdout)
	if _, statErr := os.Stat(path); statErr != nil {
		t.Skip("the config ref is not a loose ref file")
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(dir, "review")
	_, stderr, code := runInProcess(t, dir, cacheDir, "review", "init")
	if code != ExitError || !strings.Contains(stderr, "refs/gitmsg/review/config") || !strings.Contains(stderr, "documentation/CLI.md") {
		t.Errorf("review init over a broken config ref: exit %d, stderr %q, want the refusal of the read with the place of the repair", code, stderr)
	}
	if data, _ := os.ReadFile(path); len(data) != 0 {
		t.Errorf("review init wrote the config ref: %q", data)
	}
}
