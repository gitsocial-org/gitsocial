// search_scope_test.go - Tests of the scope, the repository and the list of a search in the CLI
package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const (
	scopeWorkspace = "https://github.com/test/cli-repo"
	scopeFollowed  = "https://github.com/a/followed"
	scopeElsewhere = "https://github.com/a/elsewhere"
	scopeFork      = "https://github.com/aaa/fork"
)

// searchScopeWorkspace makes a workspace with a post, the list team (name Mates) of a followed repository, the list other of a second one, a post in each in the cache, and a registered fork when fork is true.
func searchScopeWorkspace(t *testing.T, fork bool) (dir, cacheDir string) {
	t.Helper()
	dir, cacheDir = initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "post", "hello from workspace")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "team", "--name", "Mates")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "team", scopeFollowed)
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "other")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "other", scopeElsewhere)
	mustRunCLI(t, dir, cacheDir, "social", "timeline")
	if fork {
		mustRunCLI(t, dir, cacheDir, "fork", "add", scopeFork)
	}
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	for i, repo := range []protocol.RepoID{scopeFollowed, scopeElsewhere, scopeFork} {
		message := "hello from " + string(repo) + "\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""
		hash := strings.Repeat(string(rune('a'+i)), 12)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	cache.Reset()
	return dir, cacheDir
}

// searchRepositories runs search with --json and returns the sorted repositories of its results, or fails on an exit that is not zero.
func searchRepositories(t *testing.T, dir, cacheDir string, args ...string) []string {
	t.Helper()
	stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json", "search"}, args...)...)
	var result struct {
		Results []struct {
			RepoURL string `json:"repo_url"`
		}
	}
	if code != ExitSuccess || json.Unmarshal([]byte(stdout), &result) != nil {
		t.Fatalf("search %v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	repos := make([]string, 0, len(result.Results))
	for _, r := range result.Results {
		repos = append(repos, r.RepoURL)
	}
	slices.Sort(repos)
	return slices.Compact(repos)
}

// TestSearch_cliFilterWithARegisteredFork: --repo workspace, repo:my, --repo of a followed repository and list:team find their items when the workspace has a registered fork.
func TestSearch_cliFilterWithARegisteredFork(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, true)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"hello", "--repo", "workspace"}, []string{scopeWorkspace}},
		{[]string{"hello repo:my"}, []string{scopeWorkspace}},
		{[]string{"hello", "--repo", scopeFollowed}, []string{scopeFollowed}},
		{[]string{"hello list:team"}, []string{scopeFollowed}},
		{[]string{"hello"}, []string{scopeFork, scopeFollowed, scopeElsewhere, scopeWorkspace}},
	} {
		want := slices.Sorted(slices.Values(tc.want))
		if got := searchRepositories(t, dir, cacheDir, tc.args...); !slices.Equal(got, want) {
			t.Errorf("search %v = %v, want %v", tc.args, got, want)
		}
	}
}

// TestSearchScope_readsEachForm: --scope list: takes an ID or a name, repository: takes another spelling of the identity, and a scope and a filter of another kind are an intersection.
func TestSearchScope_readsEachForm(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, false)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"hello", "--scope", "list:team"}, []string{scopeFollowed}},
		{[]string{"hello", "--scope", "list:Mates"}, []string{scopeFollowed}},
		{[]string{"hello", "--scope", "repository:https://GitHub.com/test/cli-repo.git/"}, []string{scopeWorkspace}},
		{[]string{"hello", "--repo", "https://GitHub.com/a/followed.git/"}, []string{scopeFollowed}},
		{[]string{"hello", "--scope", "repository:my"}, []string{scopeWorkspace}},
		{[]string{"hello", "--scope", "timeline"}, []string{scopeElsewhere, scopeFollowed, scopeWorkspace}},
		{[]string{"hello", "--scope", "list:team", "--repo", scopeFollowed}, []string{scopeFollowed}},
		{[]string{"hello", "--scope", "list:team", "--repo", "workspace"}, nil},
		{[]string{"hello list:team", "--scope", "repository:" + scopeFollowed}, []string{scopeFollowed}},
	} {
		if got := searchRepositories(t, dir, cacheDir, tc.args...); !slices.Equal(got, tc.want) {
			t.Errorf("search %v = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// TestSearchScope_filterOfTheSameKind: a flag wins over an inline filter of the same kind, and an inline filter that names no repository gives no row.
func TestSearchScope_filterOfTheSameKind(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, false)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"hello list:team", "--scope", "list:other"}, []string{scopeElsewhere}},
		{[]string{"hello", "--scope", "repository:" + scopeElsewhere, "--repo", "workspace"}, []string{scopeWorkspace}},
		{[]string{"hello repo:" + scopeFollowed, "--repo", "workspace"}, []string{scopeWorkspace}},
		{[]string{"hello repo:" + scopeFollowed, "--scope", "repository:workspace"}, []string{scopeWorkspace}},
		{[]string{"hello repo:https://tok@"}, nil},
	} {
		if got := searchRepositories(t, dir, cacheDir, tc.args...); !slices.Equal(got, tc.want) {
			t.Errorf("search %v = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// TestSearchScope_tier: the repositories of --tier replace --scope and win over an inline repo:, an inline list: is an intersection with them, and --tier with --repo is exit 2.
func TestSearchScope_tier(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, false)
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "own")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "own", scopeWorkspace)
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	mustRunCLI(t, dir, cacheDir, "memo", "create", "hello memo", "--scope", "project", "--body", "text")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"hello", "--type", "memo", "--tier", "project"}, []string{scopeWorkspace}},
		{[]string{"hello repo:" + scopeFollowed, "--type", "memo", "--tier", "project"}, []string{scopeWorkspace}},
		{[]string{"hello list:own", "--type", "memo", "--tier", "project"}, []string{scopeWorkspace}},
		{[]string{"hello list:team", "--type", "memo", "--tier", "project"}, nil},
		{[]string{"hello", "--type", "memo", "--tier", "project", "--scope", "list:team"}, []string{scopeWorkspace}},
	} {
		if got := searchRepositories(t, dir, cacheDir, tc.args...); !slices.Equal(got, tc.want) {
			t.Errorf("search %v = %v, want %v", tc.args, got, tc.want)
		}
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "search", "hello", "--type", "memo", "--tier", "project", "--repo", "workspace")
	if code != ExitInvalidArgs || !strings.Contains(stderr, "--tier is not valid with --repo") {
		t.Errorf("search --tier --repo: exit %d, want %d with the --repo text\n%s%s", code, ExitInvalidArgs, stdout, stderr)
	}
}

// TestSearchScope_unknownText: an unknown --scope, the repos: form, a scope with no value and a repository text with no identity are exit 2 with an error that names the accepted forms.
func TestSearchScope_unknownText(t *testing.T) {
	dir, cacheDir := searchScopeWorkspace(t, false)
	for _, args := range [][]string{
		{"--scope", "bogus"},
		{"--scope", "repos:" + scopeFollowed + "," + scopeElsewhere},
		{"--scope", "list:"},
		{"--scope", "repository:"},
		{"--scope", "repository:https://tok@"},
		{"--repo", "https://tok@"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"search", "hello"}, args...)...)
		if code != ExitInvalidArgs {
			t.Errorf("search %v: exit %d, want %d\n%s%s", args, code, ExitInvalidArgs, stdout, stderr)
			continue
		}
		if args[0] == "--scope" && !strings.Contains(stderr, "timeline, list:<name> or repository:<url>") {
			t.Errorf("search %v: stderr %q does not name the accepted scopes", args, stderr)
		}
	}
}
