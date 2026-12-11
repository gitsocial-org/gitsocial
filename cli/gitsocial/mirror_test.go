// mirror_test.go - Unit tests for the mirror command's resolution logic: URL
// classification, workspace origin matching, target-remote reuse, and the
// advisory lock.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/spf13/cobra"
)

// initMirrorTestRepo creates a git repo with an origin remote.
func initMirrorTestRepo(t *testing.T, originURL string) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("init: %v", err)
	}
	if originURL != "" {
		if _, err := git.ExecGit(dir, []string{"remote", "add", "origin", originURL}); err != nil {
			t.Fatalf("add origin: %v", err)
		}
	}
	return dir
}

func TestClassifyMirrorTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		arg      string
		wantKind string
		wantVal  string
		wantErr  bool
	}{
		{"https://github.com/octocat/Hello-World", "forge", "https://github.com/octocat/Hello-World", false},
		{"https://github.com/Octocat/Hello-World.git", "forge", "https://github.com/Octocat/Hello-World", false},
		{"https://gitlab.com/org/repo", "forge", "https://gitlab.com/org/repo", false},
		{"s3://127.0.0.1:9111/demo/hello", "s3", "s3://127.0.0.1:9111/demo/hello", false},
		{"s3://s3.us-east-1.amazonaws.com/bucket/repo", "s3", "s3://s3.us-east-1.amazonaws.com/bucket/repo", false},
		{"git@github.com:octocat/Hello-World.git", "", "", true},
		{"http://github.com/octocat/Hello-World", "", "", true},
		{"https://github.com/octocat", "", "", true},
		{"octocat/Hello-World", "", "", true},
		{"s3://hostonly", "", "", true},
	}
	for _, tt := range tests {
		kind, val, err := classifyMirrorTarget(tt.arg)
		if tt.wantErr {
			if err == nil {
				t.Errorf("classifyMirrorTarget(%q) = %q/%q, want error", tt.arg, kind, val)
			}
			continue
		}
		if err != nil {
			t.Errorf("classifyMirrorTarget(%q): %v", tt.arg, err)
			continue
		}
		if kind != tt.wantKind || val != tt.wantVal {
			t.Errorf("classifyMirrorTarget(%q) = %q/%q, want %q/%q", tt.arg, kind, val, tt.wantKind, tt.wantVal)
		}
	}
}

func TestClassifyMirrorArgs_orderFree(t *testing.T) {
	t.Parallel()
	forge, s3 := "https://github.com/octocat/Hello-World.git", "s3://127.0.0.1:9111/demo/hello"
	for _, args := range [][]string{{forge, s3}, {s3, forge}} {
		gotAddress, gotForge, gotS3, err := classifyMirrorArgs(args)
		if err != nil {
			t.Fatalf("classifyMirrorArgs(%v): %v", args, err)
		}
		if string(gotAddress) != forge || gotForge != string(protocol.NormalizeURL(forge)) || gotS3 != s3 {
			t.Errorf("classifyMirrorArgs(%v) = %q, %q, %q", args, gotAddress, gotForge, gotS3)
		}
	}
}

func TestClassifyMirrorArgs_duplicateKindRefused(t *testing.T) {
	t.Parallel()
	if _, _, _, err := classifyMirrorArgs([]string{"https://github.com/a/b", "https://github.com/c/d"}); err == nil {
		t.Error("two forge URLs should be refused")
	}
	if _, _, _, err := classifyMirrorArgs([]string{"s3://h:1/b/p", "s3://h:2/b/p"}); err == nil {
		t.Error("two s3 URLs should be refused")
	}
}

func TestNormalizedRepoURLEqual(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want bool
	}{
		{"https://github.com/octocat/Hello-World.git", "https://github.com/octocat/Hello-World", true},
		{"https://GitHub.com/Octocat/Hello-World", "https://github.com/octocat/hello-world", true},
		{"https://github.com/octocat/Hello-World/", "https://github.com/octocat/Hello-World", true},
		{"https://github.com/octocat/Hello-World", "https://github.com/octocat/Other", false},
		{"", "https://github.com/octocat/Hello-World", false},
	}
	for _, tt := range tests {
		if got := normalizedRepoURLEqual(tt.a, tt.b); got != tt.want {
			t.Errorf("normalizedRepoURLEqual(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestResolveMirrorWorkspace(t *testing.T) {
	t.Parallel()
	forge := "https://github.com/octocat/Hello-World"

	t.Run("absent dir clones", func(t *testing.T) {
		base := t.TempDir()
		dir, action, err := resolveMirrorWorkspace(base, "", forge)
		if err != nil {
			t.Fatalf("resolveMirrorWorkspace: %v", err)
		}
		if action != "clone" || dir != filepath.Join(base, "Hello-World") {
			t.Errorf("got %q/%q", dir, action)
		}
	})

	t.Run("matching origin fetches", func(t *testing.T) {
		repo := initMirrorTestRepo(t, forge+".git")
		dir, action, err := resolveMirrorWorkspace(filepath.Dir(repo), filepath.Base(repo), forge)
		if err != nil {
			t.Fatalf("resolveMirrorWorkspace: %v", err)
		}
		if action != "fetch" || dir != repo {
			t.Errorf("got %q/%q", dir, action)
		}
	})

	t.Run("foreign origin errors naming both", func(t *testing.T) {
		repo := initMirrorTestRepo(t, "https://github.com/other/repo")
		_, _, err := resolveMirrorWorkspace(filepath.Dir(repo), filepath.Base(repo), forge)
		if err == nil || !strings.Contains(err.Error(), "other/repo") || !strings.Contains(err.Error(), "Hello-World") {
			t.Errorf("want error naming both URLs, got %v", err)
		}
	})

	t.Run("non-repo dir errors", func(t *testing.T) {
		base := t.TempDir()
		if err := os.Mkdir(filepath.Join(base, "taken"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, err := resolveMirrorWorkspace(base, "taken", forge); err == nil {
			t.Error("non-repo directory should be refused")
		}
	})
}

func TestResolveMirrorTargets(t *testing.T) {
	t.Parallel()
	identity := "s3://127.0.0.1:9111/demo/hello"

	t.Run("fresh clone names s3", func(t *testing.T) {
		targets, err := resolveMirrorTargets("/nonexistent", identity, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(targets) != 1 || targets[0].name != "s3" || targets[0].exists {
			t.Errorf("targets = %+v", targets)
		}
	})

	t.Run("matching remote reused", func(t *testing.T) {
		repo := initMirrorTestRepo(t, "https://github.com/octocat/Hello-World")
		if _, err := git.ExecGit(repo, []string{"remote", "add", "bucket", identity}); err != nil {
			t.Fatal(err)
		}
		targets, err := resolveMirrorTargets(repo, identity, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(targets) != 1 || targets[0].name != "bucket" || !targets[0].exists {
			t.Errorf("targets = %+v", targets)
		}
	})

	t.Run("no match picks a free name", func(t *testing.T) {
		repo := initMirrorTestRepo(t, "https://github.com/octocat/Hello-World")
		if _, err := git.ExecGit(repo, []string{"remote", "add", "s3", "s3://other:9111/x/y"}); err != nil {
			t.Fatal(err)
		}
		targets, err := resolveMirrorTargets(repo, identity, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(targets) != 1 || targets[0].name != "s3-2" || targets[0].exists {
			t.Errorf("targets = %+v", targets)
		}
	})

	t.Run("refresh without s3 push remote errors", func(t *testing.T) {
		repo := initMirrorTestRepo(t, "https://github.com/octocat/Hello-World")
		if _, err := resolveMirrorTargets(repo, "", false); err == nil {
			t.Error("refresh form without an s3 remote should error")
		}
	})
}

func TestAcquireMirrorLock(t *testing.T) {
	t.Parallel()
	repo := initMirrorTestRepo(t, "")
	lockPath := func() string {
		out, err := git.ExecGit(repo, []string{"rev-parse", "--absolute-git-dir"})
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(strings.TrimSpace(out.Stdout), "gitsocial-mirror.lock")
	}()

	t.Run("acquire and release", func(t *testing.T) {
		release, err := acquireMirrorLock(repo)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		if _, err := os.Stat(lockPath); err != nil {
			t.Errorf("lock file missing: %v", err)
		}
		release()
		if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
			t.Error("release should remove the lock file")
		}
	})

	t.Run("live pid conflicts", func(t *testing.T) {
		release, err := acquireMirrorLock(repo)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		defer release()
		if _, err := acquireMirrorLock(repo); err == nil {
			t.Error("second acquire under a live pid should fail")
		}
	})

	t.Run("stale pid is taken over", func(t *testing.T) {
		if err := os.WriteFile(lockPath, []byte("1073741824\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		release, err := acquireMirrorLock(repo)
		if err != nil {
			t.Fatalf("stale lock should be taken over: %v", err)
		}
		release()
	})
}

// TestSyncMirrorBranches_defaultOnly: the default-only sync takes the known default branch, else the checked-out branch, and no other branch.
func TestSyncMirrorBranches_defaultOnly(t *testing.T) {
	run := func(t *testing.T, dir string, args ...[]string) {
		t.Helper()
		for _, a := range args {
			if _, err := git.ExecGit(dir, a); err != nil {
				t.Fatalf("git %v: %v", a, err)
			}
		}
	}
	clone := func(t *testing.T, head string, others ...string) (string, string) {
		t.Helper()
		upstream := initMirrorTestRepo(t, "")
		run(t, upstream, []string{"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "c1"}, []string{"branch", "-m", head})
		for _, name := range others {
			run(t, upstream, []string{"branch", name})
		}
		dir := filepath.Join(t.TempDir(), "mirror")
		run(t, filepath.Dir(dir), []string{"clone", "-q", upstream, dir})
		run(t, dir, []string{"config", "user.name", "T"}, []string{"config", "user.email", "t@example.com"})
		next, err := git.CreateCommitTree(dir, "c2", "HEAD")
		if err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		return dir, next
	}
	sync := func(t *testing.T, dir string) {
		t.Helper()
		if err := syncMirrorBranches(&cobra.Command{}, &Config{WorkDir: dir, JSONOutput: true}, true); err != nil {
			t.Fatalf("syncMirrorBranches() error = %v", err)
		}
	}
	t.Run("the known default branch", func(t *testing.T) {
		dir, next := clone(t, "main", "dev", "other")
		before, _ := git.ReadRef(dir, "refs/heads/main")
		run(t, dir, []string{"checkout", "-q", "-b", "dev", "origin/dev"}, []string{"update-ref", "refs/remotes/origin/main", next}, []string{"update-ref", "refs/remotes/origin/dev", next})
		if def, _ := git.DefaultBranch(dir); def != "main" {
			t.Fatalf("DefaultBranch() = %q, want main for this fixture", def)
		}
		sync(t, dir)
		if tip, _ := git.ReadRef(dir, "refs/heads/main"); tip == "" || !strings.HasPrefix(next, tip) {
			t.Errorf("main = %q, want the origin tip %s: the known default branch is synced, not the checkout", tip, next)
		}
		if tip, _ := git.ReadRef(dir, "refs/heads/dev"); tip != before {
			t.Errorf("dev = %q, want %q: the checked-out branch is not the default", tip, before)
		}
		if git.BranchExists(dir, "other") {
			t.Error("other was created, want only the default branch in a default-only sync")
		}
	})
	t.Run("no known default branch", func(t *testing.T) {
		dir, next := clone(t, "trunk", "dev")
		run(t, dir, []string{"symbolic-ref", "-d", "refs/remotes/origin/HEAD"}, []string{"update-ref", "refs/remotes/origin/trunk", next})
		if def, _ := git.DefaultBranch(dir); def != "" {
			t.Fatalf("DefaultBranch() = %q, want none for this fixture", def)
		}
		sync(t, dir)
		if tip, _ := git.ReadRef(dir, "refs/heads/trunk"); tip == "" || !strings.HasPrefix(next, tip) {
			t.Errorf("trunk = %q, want the origin tip %s: the checked-out branch stands in for the default", tip, next)
		}
		if git.BranchExists(dir, "dev") {
			t.Error("dev was created, want only the checked-out branch in a default-only sync")
		}
	})
}
