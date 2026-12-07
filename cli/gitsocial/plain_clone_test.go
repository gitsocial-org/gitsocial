// plain_clone_test.go - Commands in a clone that plain git made, with a new cache and no command before them
package main

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// plainClone clones source with git alone, with the refs of the protocol, and gives the clone the user of the source.
func plainClone(t *testing.T, source string) string {
	t.Helper()
	clone := t.TempDir()
	runGit(t, clone, "clone", "-q", source, ".")
	runGit(t, clone, "fetch", "-q", "origin", "refs/gitmsg/*:refs/gitmsg/*")
	runGit(t, clone, "config", "user.email", "cli-test@test.com")
	return clone
}

// TestCLI_memoOfAPlainClone: in a plain clone with a new cache, each memo command that takes a reference finds a project memo; a project memo has no more durable tier, so its promote is exit 2.
func TestCLI_memoOfAPlainClone(t *testing.T) {
	source := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, source, cacheDir, "memo", "project", "init")
	memoID := protocol.ParseRef(createdID(t, source, cacheDir, "memo", "create", "Plain clone memo", "--scope", "project")).Value
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"memo", "show", memoID}, ExitSuccess},
		{[]string{"memo", "edit", memoID, "--subject", "Edited memo"}, ExitSuccess},
		{[]string{"memo", "retract", memoID}, ExitSuccess},
		{[]string{"memo", "promote", memoID, "--to", "personal"}, ExitInvalidArgs},
	} {
		stdout, stderr, code := runInProcess(t, plainClone(t, source), t.TempDir(), tc.args...)
		if code != tc.code || strings.Contains(stderr, "not found") {
			t.Errorf("%v in a plain clone with a new cache: exit %d, want %d and the memo\n%s%s", tc.args, code, tc.code, stdout, stderr)
		}
	}
}
