// clone_test.go - Tests for gitsocial clone: the clone, its error line and the local s3 alias
package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEnsureLocalS3Alias_localScope checks that the alias goes into the local config when it is absent there, also when another scope has it, that a local alias stays, and the error line outside a repository.
func TestEnsureLocalS3Alias_localScope(t *testing.T) {
	fresh, custom, included := initForkUpstream(t), initForkUpstream(t), initForkUpstream(t)
	runGit(t, custom, "config", "--local", s3AliasKey, "!custom-helper")
	file := filepath.Join(t.TempDir(), "included")
	if err := os.WriteFile(file, []byte("[alias]\n\tremote-s3 = !other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, included, "config", "include.path", file)
	for dir, want := range map[string]string{fresh: s3AliasValue, custom: "!custom-helper", included: s3AliasValue} {
		if err := ensureLocalS3Alias(dir); err != nil {
			t.Fatalf("ensureLocalS3Alias() error = %v", err)
		}
		if got := gitOutput(t, dir, "config", "--local", "--get", s3AliasKey); got != want {
			t.Errorf("local %s = %q, want %q", s3AliasKey, got, want)
		}
	}
	notRepo := t.TempDir()
	if err := ensureLocalS3Alias(notRepo); err == nil || err.Error() != "set alias.remote-s3 in "+notRepo+": git config --local alias.remote-s3 !gitsocial __git-remote-s3: fatal: --local can only be used inside a git repository" {
		t.Errorf("ensureLocalS3Alias() outside a repository = %v", err)
	}
}
