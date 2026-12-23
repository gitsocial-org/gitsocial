// push_tags_test.go - Tests for the tags step of a push.
package gitmsg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// TestPushTags_noTagsSkipsEmptyRemote: with no local tags, the tags step sends
// nothing and a dry run against a completely empty remote does not fail with
// git's "No refs in common and none specified".
func TestPushTags_noTagsSkipsEmptyRemote(t *testing.T) {
	remote := t.TempDir()
	if err := git.EnsureBareRepo(remote); err != nil {
		t.Fatalf("init remote: %v", err)
	}
	work := t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatalf("init work: %v", err)
	}
	for _, kv := range [][2]string{{"user.name", "Tester"}, {"user.email", "t@example.com"}} {
		git.ExecGit(work, []string{"config", kv[0], kv[1]})
	}
	git.CreateCommit(work, git.CommitOptions{Message: "init", AllowEmpty: true})
	if _, err := git.ExecGit(work, []string{"remote", "add", "origin", remote}); err != nil {
		t.Fatalf("add origin: %v", err)
	}

	count, err := pushTags(work, "origin", true, false, transfer{})
	if err != nil {
		t.Fatalf("pushTags dry run on an empty remote with no tags: %v", err)
	}
	if count != 0 {
		t.Errorf("pushTags count = %d, want 0", count)
	}

	// With a tag, the same dry run counts it and still succeeds.
	if _, err := git.ExecGit(work, []string{"tag", "v0.0.1-test"}); err != nil {
		t.Fatalf("tag: %v", err)
	}
	count, err = pushTags(work, "origin", true, false, transfer{})
	if err != nil {
		t.Fatalf("pushTags dry run with one tag: %v", err)
	}
	if count != 1 {
		t.Errorf("pushTags count = %d, want 1", count)
	}
}

// TestPushTags_hookLineIsNoTag: a line that a pre-push hook prints on stdout does not change the count of tags.
func TestPushTags_hookLineIsNoTag(t *testing.T) {
	remote := t.TempDir()
	if err := git.EnsureBareRepo(remote); err != nil {
		t.Fatalf("init remote: %v", err)
	}
	work := t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatalf("init work: %v", err)
	}
	for _, kv := range [][2]string{{"user.name", "Tester"}, {"user.email", "t@example.com"}} {
		git.ExecGit(work, []string{"config", kv[0], kv[1]})
	}
	git.CreateCommit(work, git.CommitOptions{Message: "init", AllowEmpty: true})
	if _, err := git.ExecGit(work, []string{"tag", "v0.0.1-test"}); err != nil {
		t.Fatalf("tag: %v", err)
	}
	if _, err := git.ExecGit(work, []string{"remote", "add", "origin", remote}); err != nil {
		t.Fatalf("add origin: %v", err)
	}
	hook := filepath.Join(work, ".git", "hooks", "pre-push")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatalf("hooks dir: %v", err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'checking refs/tags/v0.0.1-test'\ncat >/dev/null\n"), 0o755); err != nil {
		t.Fatalf("write hook: %v", err)
	}

	count, err := pushTags(work, "origin", false, false, transfer{})
	if err != nil {
		t.Fatalf("pushTags with a hook: %v", err)
	}
	if count != 1 {
		t.Errorf("pushTags count = %d, want 1", count)
	}
}

// TestPushTags_environmentRemote: a remote that only the environment defines, as serve defines its remote, gets its tags, because git.RemoteURL reads the config of each scope.
func TestPushTags_environmentRemote(t *testing.T) {
	remote := t.TempDir()
	if err := git.EnsureBareRepo(remote); err != nil {
		t.Fatalf("init remote: %v", err)
	}
	work := t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatalf("init work: %v", err)
	}
	for _, kv := range [][2]string{{"user.name", "Tester"}, {"user.email", "t@example.com"}} {
		git.ExecGit(work, []string{"config", kv[0], kv[1]})
	}
	git.CreateCommit(work, git.CommitOptions{Message: "init", AllowEmpty: true})
	if _, err := git.ExecGit(work, []string{"tag", "v0.0.1-test"}); err != nil {
		t.Fatalf("tag: %v", err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.envremote.url")
	t.Setenv("GIT_CONFIG_VALUE_0", remote)

	count, err := pushTags(work, "envremote", false, false, transfer{})
	if err != nil {
		t.Fatalf("pushTags to an environment remote: %v", err)
	}
	if count != 1 {
		t.Errorf("pushTags count = %d, want 1", count)
	}
	if out, err := git.ExecGit(remote, []string{"for-each-ref", "refs/tags"}); err != nil || out.Stdout == "" {
		t.Errorf("the remote holds no tag after the push: err=%v out=%q", err, out)
	}
}
