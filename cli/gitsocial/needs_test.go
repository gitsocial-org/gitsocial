// needs_test.go - The need of a command: a repository, the items of the cache, or nothing
package main

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCLI_referenceAfterAPlainFetch: in a clone that plain git made, with a new cache, each command that takes a reference finds the item with no command before it.
func TestCLI_referenceAfterAPlainFetch(t *testing.T) {
	source := initCLITestRepo(t)
	issue := protocol.ParseRef(createdID(t, source, t.TempDir(), "pm", "issue", "create", "Plain fetch issue")).Value
	clone := t.TempDir()
	runGit(t, clone, "clone", "-q", source, ".")
	for _, args := range [][]string{
		{"pm", "issue", "show", issue},
		{"show", issue},
	} {
		stdout, stderr, code := runInProcess(t, clone, t.TempDir(), args...)
		if code != ExitSuccess || !strings.Contains(stdout, "Plain fetch issue") {
			t.Errorf("%v in a new clone with a new cache: exit %d, want the issue\n%s%s", args, code, stdout, stderr)
		}
	}
}

// TestCLI_outsideARepository: a command that needs a repository exits 5 outside one with the one error line, and no warning, log line or usage before it.
func TestCLI_outsideARepository(t *testing.T) {
	for _, args := range [][]string{
		{"pm", "milestone", "list"},
		{"pm", "milestone", "show", "ffffffffffff"},
		{"pm", "sprint", "create", "S", "--start", "2026-01-01", "--end", "2026-01-02"},
		{"pm", "issue", "create", "I"},
		{"review", "feedback", "comment", "a comment"},
		{"review", "pr", "show", "ffffffffffff"},
		{"import", "--labels", "bogus"},
	} {
		stdout, stderr, code := runInProcess(t, t.TempDir(), t.TempDir(), args...)
		if code != ExitNotRepo || stdout != "" || stderr != "error: not a git repository\n" {
			t.Errorf("%v outside a repository: exit %d, stdout %q, stderr %q, want exit %d and the one error line", args, code, stdout, stderr, ExitNotRepo)
		}
	}
}

// TestCLI_memoOutsideARepository: a memo command outside a repository reads no inherit refs and runs no git process there.
func TestCLI_memoOutsideARepository(t *testing.T) {
	dir, cacheDir := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"memo", "create", "Outside"}, ExitSuccess},
		{[]string{"memo", "list"}, ExitSuccess},
		{[]string{"memo", "show", "ffffffffffff"}, ExitError},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, tc.args...)
		if code != tc.code || strings.Contains(stderr, "read memo inherits") || strings.Contains(stderr, "not a git repository") {
			t.Errorf("%v outside a repository: exit %d, want %d and no read of the inherit refs\n%s%s", tc.args, code, tc.code, stdout, stderr)
		}
	}
}
