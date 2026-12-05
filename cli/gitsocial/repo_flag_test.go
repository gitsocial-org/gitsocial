// repo_flag_test.go - Tests of the --repo form of the list commands of pm, review and release on one cache
package main

import (
	"slices"
	"strings"
	"testing"
)

// TestCLI_repoListOfEachExtensionOnOneCache checks that the --repo list of each extension lists the items of its repository after the --repo list of another extension on the same cache, in each order.
func TestCLI_repoListOfEachExtensionOnOneCache(t *testing.T) {
	src, srcCache := destructiveRepo(t), t.TempDir()
	for _, ext := range []string{"pm", "release", "review"} {
		mustRunCLI(t, src, srcCache, ext, "init")
	}
	mustRunCLI(t, src, srcCache, "pm", "issue", "create", "Source issue")
	mustRunCLI(t, src, srcCache, "review", "pr", "create", "Source pull request", "--base", "main", "--head", "feature-merge")
	mustRunCLI(t, src, srcCache, "release", "create", "Source release", "--version", "1.0.0", "--tag", "v1.0.0")
	lists := map[string][]string{
		"Source issue":        {"pm", "issue", "list"},
		"Source pull request": {"review", "pr", "list"},
		"Source release":      {"release", "list"},
	}
	titles := []string{"Source issue", "Source pull request", "Source release"}
	reverse := slices.Clone(titles)
	slices.Reverse(reverse)
	for _, order := range [][]string{titles, reverse} {
		dir, cacheDir := initCLITestRepo(t), t.TempDir()
		for _, title := range order {
			stdout := mustRunCLI(t, dir, cacheDir, append(lists[title], "--repo", "file://"+src)...)
			if !strings.Contains(stdout, title) {
				t.Errorf("%v after %v lists no %q:\n%s", lists[title], order, title, stdout)
			}
		}
	}
}
