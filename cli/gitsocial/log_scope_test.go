// log_scope_test.go - The scope of log
package main

import (
	"strings"
	"testing"
)

// TestLog_scopeWords: --scope repository: with my, workspace or the URL of this repository is the log of this repository, timeline is the timeline, a list or another repository is refused, and another text is exit code 2.
func TestLog_scopeWords(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "post", "A post of this repository")
	for _, scope := range []string{"repository:my", "repository:workspace", "repository:https://github.com/test/cli-repo.git", "timeline", ""} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, "log", "--scope", scope); code != ExitSuccess || !strings.Contains(stdout, "A post of this repository") {
			t.Errorf("log --scope %q: exit %d\n%s%s\nwant the post", scope, code, stdout, stderr)
		}
	}
	for _, tc := range []struct {
		scope string
		code  int
		text  string
	}{
		{"list:team", ExitError, "use gitsocial search"},
		{"repository:https://github.com/a/other", ExitError, "use gitsocial search"},
		{"bogus", ExitInvalidArgs, "invalid --scope"},
		{"repository:https://tok@", ExitInvalidArgs, "invalid --scope"},
	} {
		_, stderr, code := runInProcess(t, dir, cacheDir, "log", "--scope", tc.scope)
		if code != tc.code || !strings.Contains(stderr, tc.text) {
			t.Errorf("log --scope %q: exit %d, stderr %q, want %d and %q", tc.scope, code, stderr, tc.code, tc.text)
		}
	}
}
