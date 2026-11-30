// typed_repository_test.go - A repository that a user types with .git names the repository of its identity
package main

import (
	"strings"
	"testing"
)

// TestCLI_typedRepositoryWithGitSuffix: search --repo, social timeline -r and related take a URL with .git and give what the identity of the URL names.
func TestCLI_typedRepositoryWithGitSuffix(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "post", "A post about parsers")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "reading")
	for _, member := range []string{"https://github.com/a/one", "https://github.com/a/two"} {
		mustRunCLI(t, dir, cacheDir, "social", "list", "add", "reading", member)
	}
	const workspace = "https://github.com/test/cli-repo.git"
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"search", "parsers", "--repo", workspace}, "A post about parsers"},
		{[]string{"social", "timeline", "-r", workspace}, "A post about parsers"},
		{[]string{"related", "https://github.com/a/one.git"}, "a/two"},
	}
	for _, tc := range cases {
		if stdout := mustRunCLI(t, dir, cacheDir, tc.args...); !strings.Contains(stdout, tc.want) {
			t.Errorf("%v:\n%s\nwant %q", tc.args, stdout, tc.want)
		}
	}
}
