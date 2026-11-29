// root_test.go - the cache directory resolution and the s3 alias of the root command
package main

import (
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

func TestResolveCacheDir(t *testing.T) {
	t.Setenv(cacheDirEnv, "")
	if got, err := resolveCacheDir("/flag"); err != nil || got != "/flag" {
		t.Errorf("flag: got %q, %v", got, err)
	}
	t.Setenv(cacheDirEnv, "/env")
	if got, err := resolveCacheDir(""); err != nil || got != "/env" {
		t.Errorf("env: got %q, %v", got, err)
	}
	if got, err := resolveCacheDir("/flag"); err != nil || got != "/flag" {
		t.Errorf("flag over env: got %q, %v", got, err)
	}
	t.Setenv(cacheDirEnv, "")
	got, err := resolveCacheDir("")
	if err != nil || filepath.Base(got) != "gitsocial" || filepath.Base(filepath.Dir(got)) != ".cache" {
		t.Errorf("default: got %q, %v", got, err)
	}
}

// TestEnsureWorkspaceS3Alias_onlyForAnS3Origin checks that a workspace with an s3 origin gets the helper alias and one with another origin gets none.
func TestEnsureWorkspaceS3Alias_onlyForAnS3Origin(t *testing.T) {
	for _, tt := range []struct {
		origin string
		want   bool
	}{
		{"s3://s3.example.com/bucket/repo", true},
		{"https://example.com/owner/repo", false},
	} {
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", tt.origin}} {
			if _, err := git.ExecGit(dir, args); err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
		}
		ensureWorkspaceS3Alias(gitmsg.ReadWorkspace(dir))
		_, err := git.ExecGit(dir, []string{"config", "--local", "--get", s3AliasKey})
		if got := err == nil; got != tt.want {
			t.Errorf("origin %s: alias set = %v, want %v", tt.origin, got, tt.want)
		}
	}
}
