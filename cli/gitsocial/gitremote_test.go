// gitremote_test.go - the directory of the site hook of the remote helper
package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// TestHookDir_eachFormOfTheGitDir: each form of the git directory that git gives the helper gives a directory whose gitsocial.pushSite is that of the pushed repository.
func TestHookDir_eachFormOfTheGitDir(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, bare, linked, relative, outside := filepath.Join(root, "repo"), filepath.Join(root, "bare.git"), filepath.Join(root, "linked"), filepath.Join(root, "relative"), filepath.Join(root, "outside")
	runGit(t, root, "init", "-q", "-b", "main", repo)
	runGit(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	runGit(t, repo, "config", "gitsocial.pushSite", "false")
	runGit(t, repo, "worktree", "add", "-q", "-b", "linked", linked)
	runGit(t, repo, "worktree", "add", "-q", "-b", "relative", relative)
	runGit(t, root, "init", "-q", "--bare", bare)
	runGit(t, bare, "config", "gitsocial.pushSite", "false")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	relativeAdmin := filepath.Join(repo, ".git", "worktrees", "relative")
	if err := os.WriteFile(filepath.Join(relativeAdmin, "gitdir"), []byte("../../../../relative/.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, gitDir, workDir, want string
	}{
		{"no git directory", "", repo, repo},
		{"work tree", ".git", repo, repo},
		{"absolute .git", filepath.Join(repo, ".git"), outside, repo},
		{"relative .git from outside", "../repo/.git", outside, repo},
		{"bare repository", ".", bare, bare},
		{"bare repository from outside", "../bare.git", outside, bare},
		{"absolute bare repository", bare, outside, bare},
		{"linked worktree", filepath.Join(repo, ".git", "worktrees", "linked"), linked, linked},
		{"linked worktree from outside", filepath.Join(repo, ".git", "worktrees", "linked"), outside, linked},
		{"linked worktree with a relative gitdir file", relativeAdmin, outside, relative},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hookDir(c.gitDir, c.workDir)
			if got != c.want {
				t.Errorf("hookDir(%q, %q) = %q, want %q", c.gitDir, c.workDir, got, c.want)
			}
			if git.PushSiteEnabled(got) {
				t.Errorf("gitsocial.pushSite in %s is not the false of the pushed repository", got)
			}
		})
	}
}

// publishedRepo returns a repository with one post and site.publish, the environment of git and a bucket of its own.
func publishedRepo(t *testing.T) (string, []string, *s3Fixture, string) {
	t.Helper()
	src := initCLITestRepo(t)
	fixture := &s3Fixture{bucket: "hook-bucket", objects: map[string][]byte{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, append(os.Environ(), "HOME="+t.TempDir(), "GIT_CONFIG_NOSYSTEM=1"))
	cacheDir := t.TempDir()
	mustRunCLI(t, src, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, src, cacheDir, "social", "post", "a post")
	return src, env, fixture, s3FixtureRemote(server.URL, "hook-bucket/repo")
}

// TestS3Helper_pushSiteOfAGitDirPush: a plain git push with --git-dir of a bare repository from a directory outside it obeys the gitsocial.pushSite of that repository.
func TestS3Helper_pushSiteOfAGitDirPush(t *testing.T) {
	fullTierOnly(t)
	for _, pushSite := range []string{"true", "false"} {
		t.Run("pushSite="+pushSite, func(t *testing.T) {
			src, env, fixture, remote := publishedRepo(t)
			bare := filepath.Join(t.TempDir(), "pushed.git")
			gitIn(t, t.TempDir(), env, "clone", "-q", "--mirror", src, bare)
			gitIn(t, bare, env, "config", "gitsocial.pushSite", pushSite)
			cmd := exec.Command("git", "--git-dir="+bare, "push", remote, "main", "gitmsg/social", "refs/gitmsg/core/config")
			cmd.Dir, cmd.Env = t.TempDir(), env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git --git-dir push: %v\n%s", err, out)
			}
			if published := len(siteKeys(fixture)) > 0; published != (pushSite == "true") {
				t.Errorf("%d site keys after the push, want a site %v by gitsocial.pushSite=%s of the pushed repository", len(siteKeys(fixture)), pushSite == "true", pushSite)
			}
		})
	}
}

// TestS3Helper_pushFromALinkedWorktree: a plain git push from a linked worktree runs the site hook of the repository.
func TestS3Helper_pushFromALinkedWorktree(t *testing.T) {
	fullTierOnly(t)
	src, env, fixture, remote := publishedRepo(t)
	worktree := filepath.Join(t.TempDir(), "linked")
	gitIn(t, src, env, "worktree", "add", "-q", "-b", "linked", worktree)
	gitIn(t, worktree, env, "push", remote, "main", "gitmsg/social", "refs/gitmsg/core/config")
	if len(siteKeys(fixture)) == 0 {
		t.Error("a push from a linked worktree wrote no site key")
	}
}
