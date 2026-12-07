// repo_flag_test.go - Tests of the --repo form of the list commands of pm, review and release on one cache
package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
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

// TestCLI_repoListOffline: the --repo list of each extension lists the items of the last fetch with one stderr line, and exit code 0, when the remote does not answer.
func TestCLI_repoListOffline(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	src, srcCache := destructiveRepo(t), t.TempDir()
	for _, ext := range []string{"pm", "release", "review"} {
		mustRunCLI(t, src, srcCache, ext, "init")
	}
	mustRunCLI(t, src, srcCache, "pm", "issue", "create", "Source issue")
	mustRunCLI(t, src, srcCache, "pm", "milestone", "create", "Source milestone")
	mustRunCLI(t, src, srcCache, "pm", "sprint", "create", "Source sprint", "--start", "2026-01-01", "--end", "2026-01-14")
	mustRunCLI(t, src, srcCache, "review", "pr", "create", "Source pull request", "--base", "main", "--head", "feature-merge")
	mustRunCLI(t, src, srcCache, "release", "create", "Source release", "--version", "1.0.0", "--tag", "v1.0.0")
	address := "file://" + src
	lists := []struct {
		title string
		args  []string
	}{
		{"Source issue", []string{"pm", "issue", "list"}},
		{"Source milestone", []string{"pm", "milestone", "list"}},
		{"Source sprint", []string{"pm", "sprint", "list"}},
		{"Source pull request", []string{"review", "pr", "list"}},
		{"Source release", []string{"release", "list"}},
	}
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, l := range lists {
		mustRunCLI(t, dir, cacheDir, append(l.args, "--repo", address)...)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	want := "gitsocial: " + string(protocol.NormalizeURL(address)) + " did not answer: the list is from the last fetch\n"
	for _, l := range lists {
		out, errOut, code := runInProcess(t, dir, cacheDir, append(l.args, "--repo", address)...)
		if code != 0 || !strings.Contains(out, l.title) || strings.Count(errOut, want) != 1 || strings.Count(errOut, "did not answer") != 1 {
			t.Errorf("%v offline: exit %d\nstdout: %s\nstderr: %q, want exit 0, %q and the line %q", l.args, code, out, errOut, l.title, want)
		}
		out, errOut, code = runInProcess(t, dir, cacheDir, append([]string{"--json"}, append(l.args, "--repo", address)...)...)
		if code != 0 || !strings.Contains(out, l.title) || strings.Contains(out, "did not answer") || strings.Count(errOut, want) != 1 {
			t.Errorf("%v --json offline: exit %d\nstdout: %s\nstderr: %q, want exit 0, the list and the line %q", l.args, code, out, errOut, want)
		}
	}
}
