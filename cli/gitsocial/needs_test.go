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
	} {
		stdout, stderr, code := runInProcess(t, t.TempDir(), t.TempDir(), args...)
		if code != ExitNotRepo || stdout != "" || stderr != "error: not a git repository\n" {
			t.Errorf("%v outside a repository: exit %d, stdout %q, stderr %q, want exit %d and the one error line", args, code, stdout, stderr, ExitNotRepo)
		}
	}
}
