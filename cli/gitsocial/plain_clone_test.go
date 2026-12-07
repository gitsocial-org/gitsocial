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

// TestCLI_workspaceReadersOfAPlainClone: in a plain clone with a new cache, each reader of the items of the workspace shows them with no command before it.
func TestCLI_workspaceReadersOfAPlainClone(t *testing.T) {
	source := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, source, cacheDir, "social", "init")
	post := protocol.ParseRef(createdID(t, source, cacheDir, "social", "post", "a post of the user")).Value
	runGit(t, source, "config", "user.email", "other@test.com")
	mustRunCLI(t, source, cacheDir, "social", "comment", post, "a comment of another person")
	mustRunCLI(t, source, cacheDir, "social", "post", "@cli-test@test.com a mention of the user")
	for _, tc := range []struct {
		args    []string
		want    string
		without string
	}{
		{[]string{"status"}, "Social:", "Items: 0"},
		{[]string{"social", "status"}, "Items:", "Items: 0"},
		{[]string{"notifications"}, "a mention of the user", ""},
		{[]string{"notifications", "count"}, "unread", "0 unread"},
	} {
		stdout, stderr, code := runInProcess(t, plainClone(t, source), t.TempDir(), tc.args...)
		if code != ExitSuccess || !strings.Contains(stdout, tc.want) || (tc.without != "" && strings.Contains(stdout, tc.without)) {
			t.Errorf("%v in a plain clone with a new cache: exit %d, want %q and no %q\n%s%s", tc.args, code, tc.want, tc.without, stdout, stderr)
		}
	}
}
