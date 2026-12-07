// social_timeline_test.go - The repository and the branch of social timeline
package main

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// timelineWorkspace makes a workspace and caches one post of each repository and branch that the map names, with the text of the post as the value.
func timelineWorkspace(t *testing.T, posts map[[2]string]string) (dir, cacheDir string) {
	t.Helper()
	dir, cacheDir = initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "timeline")
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	i := 0
	for key, text := range posts {
		message := text + "\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""
		hash := strings.Repeat(string(rune('a'+i)), 12)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.NormalizeURL(key[0]), Branch: key[1], AuthorName: "Other", AuthorEmail: "other@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		i++
	}
	cache.Reset()
	return dir, cacheDir
}

// TestSocialTimeline_repositoryWithAnAt: --repo takes an address with an @, the scp form and a URL with user information, and --branch takes the branch.
func TestSocialTimeline_repositoryWithAnAt(t *testing.T) {
	dir, cacheDir := timelineWorkspace(t, map[[2]string]string{
		{"https://github.com/at/scp", "gitmsg/social"}:      "post of the scp form",
		{"https://github.com/at/token", "gitmsg/social"}:    "post of the token form",
		{"https://github.com/at/branches", "gitmsg/social"}: "post on the social branch",
		{"https://github.com/at/branches", "main"}:          "post on main",
	})
	for _, tc := range []struct {
		args    []string
		want    string
		wantNot string
	}{
		{[]string{"--repo", "git@github.com:at/scp"}, "post of the scp form", ""},
		{[]string{"--repo", "https://user:tok@github.com/at/token"}, "post of the token form", ""},
		{[]string{"--repo", "https://github.com/at/branches", "--branch", "main"}, "post on main", "post on the social branch"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"social", "timeline"}, tc.args...)...)
		if code != ExitSuccess || !strings.Contains(stdout, tc.want) || (tc.wantNot != "" && strings.Contains(stdout, tc.wantNot)) {
			t.Errorf("timeline %v: exit %d\n%s%s\nwant %q and not %q", tc.args, code, stdout, stderr, tc.want, tc.wantNot)
		}
	}
}

// TestSocialTimeline_repositoryThatNamesNoIdentity: a --repo that names no repository and a --branch with no --repo are exit code 2.
func TestSocialTimeline_repositoryThatNamesNoIdentity(t *testing.T) {
	dir, cacheDir := timelineWorkspace(t, map[[2]string]string{{"https://github.com/at/other", "gitmsg/social"}: "post of another repository"})
	for _, args := range [][]string{{"--repo", "https://tok@"}, {"--branch", "main"}} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"social", "timeline"}, args...)...)
		if code != ExitInvalidArgs || strings.Contains(stdout, "post of another repository") {
			t.Errorf("timeline %v: exit %d\n%s%s\nwant exit %d and no post", args, code, stdout, stderr, ExitInvalidArgs)
		}
	}
}

// TestListOfText_unknownList: timeline --list, explore --list and search --scope list: take the ID or the name of a list, and an unknown list is LIST_NOT_FOUND.
func TestListOfText_unknownList(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, false)
	for _, args := range [][]string{
		{"social", "timeline", "--list", "team"},
		{"social", "timeline", "--list", "Mates"},
		{"explore", "--list", "team"},
		{"explore", "--list", "Mates"},
	} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, args...); code != ExitSuccess || !strings.Contains(stdout, "followed") {
			t.Errorf("%v: exit %d\n%s%s\nwant the member of the list", args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{
		{"social", "timeline", "--list", "nope"},
		{"explore", "--list", "nope"},
		{"search", "hello", "--scope", "list:nope"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitError || !strings.Contains(stderr, "list 'nope' not found") {
			t.Errorf("%v: exit %d\n%s%s\nwant exit %d and list 'nope' not found", args, code, stdout, stderr, ExitError)
		}
	}
}

// TestSocialTimeline_repositoryWithABranchSuffix: a --repo with @<branch> after a repository that the cache knows is exit code 2 with the form of --branch, and an identity with an @ that has rows reads its posts.
func TestSocialTimeline_repositoryWithABranchSuffix(t *testing.T) {
	dir, cacheDir := timelineWorkspace(t, map[[2]string]string{
		{"https://github.com/at/known", "gitmsg/social"}: "post of the known repository",
		{"ssh://git@github.com/at/ssh", "gitmsg/social"}: "post of the ssh repository",
	})
	for _, tc := range []struct{ repo, want string }{
		{"https://github.com/at/known@main", "--repo takes no @<branch>: use --repo https://github.com/at/known --branch main"},
		{"workspace@gitmsg/social", "--repo takes no @<branch>: use --repo workspace --branch gitmsg/social"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, "social", "timeline", "--repo", tc.repo)
		if code != ExitInvalidArgs || !strings.Contains(stderr, tc.want) {
			t.Errorf("timeline --repo %s: exit %d\n%s%s\nwant exit %d and %q", tc.repo, code, stdout, stderr, ExitInvalidArgs, tc.want)
		}
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "social", "timeline", "--repo", "ssh://git@github.com/at/ssh")
	if code != ExitSuccess || !strings.Contains(stdout, "post of the ssh repository") {
		t.Errorf("timeline --repo ssh://git@github.com/at/ssh: exit %d\n%s%s\nwant its post", code, stdout, stderr)
	}
}

// TestListOfText_newCache: on a new cache, timeline --list, explore --list and search --scope list: find a list by its name after the sync of the workspace.
func TestListOfText_newCache(t *testing.T) {
	dir, _ := searchScopeWorkspace(t, false)
	for _, args := range [][]string{
		{"social", "timeline", "--list", "Mates"},
		{"explore", "--list", "Mates"},
		{"search", "hello", "--scope", "list:Mates"},
	} {
		stdout, stderr, code := runInProcess(t, dir, t.TempDir(), args...)
		if code != ExitSuccess || strings.Contains(stderr, "not found") {
			t.Errorf("%v on a new cache: exit %d\n%s%s\nwant exit 0", args, code, stdout, stderr)
		}
	}
	if stdout := mustRunCLI(t, dir, t.TempDir(), "explore", "--list", "Mates"); !strings.Contains(stdout, "followed") {
		t.Errorf("explore --list Mates on a new cache:\n%s\nwant the member of the list", stdout)
	}
}
