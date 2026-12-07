// needs_test.go - The need of a command: a repository, the items of the cache, or nothing
package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCLI_referenceAfterAPlainFetch: in a clone that plain git made, with a new cache, a reader and a writer of each extension find the item of a reference, and each list with no --repo shows the items, with no command before them.
func TestCLI_referenceAfterAPlainFetch(t *testing.T) {
	source, cacheDir := destructiveRepo(t), t.TempDir()
	for _, ext := range []string{"social", "pm", "release", "review"} {
		mustRunCLI(t, source, cacheDir, ext, "init")
	}
	mustRunCLI(t, source, cacheDir, "memo", "project", "init")
	hash := func(args ...string) string {
		return protocol.ParseRef(createdID(t, source, cacheDir, args...)).Value
	}
	issue := hash("pm", "issue", "create", "Plain fetch issue")
	hash("pm", "milestone", "create", "Plain fetch milestone")
	hash("pm", "sprint", "create", "Plain fetch sprint", "--start", "2026-01-01", "--end", "2026-01-14")
	mergePR := hash("review", "pr", "create", "Plain fetch merge", "--base", "main", "--head", "feature-merge")
	closePR := hash("review", "pr", "create", "Plain fetch close", "--base", "main", "--head", "feature-close")
	rel := hash("release", "create", "Plain fetch release", "--version", "1.0.0", "--tag", "v1.0.0")
	memoID := hash("memo", "create", "Plain fetch memo", "--scope", "project")
	post := hash("social", "post", "Plain fetch post")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "show", issue}, "Plain fetch issue"},
		{[]string{"show", issue}, "Plain fetch issue"},
		{[]string{"pm", "issue", "close", issue}, ""},
		{[]string{"review", "pr", "show", closePR}, "Head: #branch:feature-close"},
		{[]string{"review", "pr", "merge", mergePR}, ""},
		{[]string{"review", "pr", "close", closePR}, ""},
		{[]string{"release", "show", rel}, "Version: 1.0.0"},
		{[]string{"release", "retract", rel}, ""},
		{[]string{"memo", "show", memoID}, "Plain fetch memo"},
		{[]string{"memo", "edit", memoID, "--subject", "Edited memo"}, ""},
		{[]string{"social", "timeline"}, "Plain fetch post"},
		{[]string{"social", "comment", post, "a comment"}, ""},
		{[]string{"pm", "issue", "list"}, "Plain fetch issue"},
		{[]string{"pm", "milestone", "list"}, "Plain fetch milestone"},
		{[]string{"pm", "sprint", "list"}, "Plain fetch sprint"},
		{[]string{"review", "pr", "list"}, "Plain fetch merge"},
		{[]string{"release", "list"}, "Plain fetch release"},
	} {
		stdout, stderr, code := runInProcess(t, plainClone(t, source), t.TempDir(), tc.args...)
		if code != ExitSuccess || !strings.Contains(stdout, tc.want) {
			t.Errorf("%v in a plain clone with a new cache: exit %d, want %q\n%s%s", tc.args, code, tc.want, stdout, stderr)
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
		{"pm", "issue", "list"},
		{"pm", "milestone", "list"},
		{"pm", "sprint", "list"},
		{"review", "pr", "list"},
		{"release", "list"},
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

// nothingPaths are the commands that run outside a repository: the five lists with --repo and the memo commands check and sync in their own branch.
var nothingPaths = []string{
	"__git-remote-s3", "clone", "config credentials list", "config credentials remove", "config credentials set",
	"docs keybindings", "fork create", "id resolve",
	"memo create", "memo edit", "memo list", "memo personal init", "memo promote", "memo retract",
	"memo session gc", "memo session init", "memo session list", "memo session sync", "memo show",
	"mirror", "notify-wait", "personal init", "personal status", "personal sync",
	"pm issue list", "pm milestone list", "pm sprint list", "release list", "review pr list",
	"settings get", "settings list", "settings set",
}

// TestCommandTree_eachCommandDeclaresItsNeed: each runnable command declares nothing, repository or items, and only the listed commands declare nothing.
func TestCommandTree_eachCommandDeclaresItsNeed(t *testing.T) {
	t.Parallel()
	var nothing []string
	for path, cmd := range walkCommands(buildRootCmd()) {
		if !cmd.Runnable() {
			continue
		}
		switch cmd.Annotations[needsKey] {
		case needsNothing:
			nothing = append(nothing, path)
		case needsRepository, needsItems:
		default:
			t.Errorf("%s: needs %q, want %s, %s or %s", path, cmd.Annotations[needsKey], needsNothing, needsRepository, needsItems)
		}
	}
	sort.Strings(nothing)
	if !slices.Equal(nothing, nothingPaths) {
		t.Errorf("commands that need nothing = %q\nwant %q", nothing, nothingPaths)
	}
}

// TestCommandTree_needsARepository: each command that needs a repository or the items exits 5 in an empty directory, with arguments that its argument check takes.
func TestCommandTree_needsARepository(t *testing.T) {
	dir, cacheDir := t.TempDir(), t.TempDir()
	tree := walkCommands(buildRootCmd())
	for _, path := range commandPaths(t) {
		cmd := tree[path]
		if !cmd.Runnable() || cmd.Annotations[needsKey] == needsNothing {
			continue
		}
		var args []string
		for cmd.Args != nil && cmd.Args(cmd, args) != nil && len(args) < 4 {
			args = append(args, "x")
		}
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append(strings.Fields(path), args...)...)
		if code != ExitNotRepo || stdout != "" || stderr != "error: not a git repository\n" {
			t.Errorf("%s %v in an empty directory: exit %d, want %d and the one error line\n%s%s", path, args, code, ExitNotRepo, stdout, stderr)
		}
	}
}

// TestCLI_oneSyncForAList: a command that reads a list syncs the workspace one time; after a full sync, each sync lists the branches one time.
func TestCLI_oneSyncForAList(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "team")
	mustRunCLI(t, dir, cacheDir, "social", "timeline")
	var syncs atomic.Int32
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if len(args) > 1 && args[0] == "for-each-ref" && args[1] == "--format=%(refname) %(objectname) %(symref)" {
			syncs.Add(1)
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	for _, args := range [][]string{
		{"search", "x", "--scope", "list:team"},
		{"explore", "--list", "team"},
		{"social", "timeline", "--list", "team"},
	} {
		syncs.Store(0)
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitSuccess || syncs.Load() != 1 {
			t.Errorf("%v: exit %d, %d syncs of the workspace, want exit 0 and 1 sync\n%s%s", args, code, syncs.Load(), stdout, stderr)
		}
	}
}
