// root_test.go - the cache directory resolution and the s3 alias of the root command
package main

import (
	"os"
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

// TestEnsureWorkspaceS3Alias_onlyForAnS3Origin checks that a workspace whose origin has an s3 fetch URL as git gives it, also by insteadOf and as the first of two url values, gets the helper alias, and one with another origin gets none.
func TestEnsureWorkspaceS3Alias_onlyForAnS3Origin(t *testing.T) {
	for _, tt := range []struct {
		origin string
		more   []string
		want   bool
	}{
		{"s3://s3.example.com/bucket/repo", nil, true},
		{"https://example.com/owner/repo", nil, false},
		{"bucket:repo", []string{"config", "url.s3://s3.example.com/bucket/.insteadOf", "bucket:"}, true},
		{"s3://s3.example.com/bucket/repo", []string{"config", "--add", "remote.origin.url", "https://example.com/owner/repo"}, true},
		{"https://example.com/owner/repo", []string{"config", "--add", "remote.origin.url", "s3://s3.example.com/bucket/repo"}, false},
	} {
		dir := t.TempDir()
		steps := [][]string{{"init", "-q"}, {"remote", "add", "origin", tt.origin}}
		if tt.more != nil {
			steps = append(steps, tt.more)
		}
		for _, args := range steps {
			if _, err := git.ExecGit(dir, args); err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
		}
		ensureWorkspaceS3Alias(gitmsg.ReadWorkspace(dir))
		_, err := git.ExecGit(dir, []string{"config", "--local", "--get", s3AliasKey})
		if got := err == nil; got != tt.want {
			t.Errorf("origin %s %v: alias set = %v, want %v", tt.origin, tt.more, got, tt.want)
		}
	}
}

// TestMemoSession_underTheCacheDir checks that a session memo of a command with --cache-dir is under the memo/session directory of that cache, and not in the default place.
func TestMemoSession_underTheCacheDir(t *testing.T) {
	t.Setenv(cacheDirEnv, "")
	t.Setenv("MEMO_SESSION_DIR", "")
	t.Setenv("MEMO_SESSION_ID", "cache-dir-session")
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "memo", "create", "A session memo", "--scope", "session")
	if !git.BareRepoExists(filepath.Join(cacheDir, "memo", "session", "cache-dir-session")) {
		t.Errorf("no session repository under the memo/session directory of --cache-dir %s", cacheDir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache", "gitsocial", "memo", "session", "cache-dir-session")); !os.IsNotExist(err) {
		t.Errorf("the default session directory has the session of a command with --cache-dir: %v", err)
	}
}
