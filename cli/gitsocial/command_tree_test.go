// command_tree_test.go - Walks the cobra command tree: the usage metadata, --help, the count of the arguments and one JSON document with --json
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// walkCommands returns every command below root keyed by its full path, with
// cobra's generated help and completion commands left out.
func walkCommands(root *cobra.Command) map[string]*cobra.Command {
	found := map[string]*cobra.Command{}
	var visit func(cmd *cobra.Command, prefix string)
	visit = func(cmd *cobra.Command, prefix string) {
		for _, sub := range cmd.Commands() {
			if sub.Name() == "help" || sub.Name() == cobra.ShellCompRequestCmd {
				continue
			}
			path := strings.TrimSpace(prefix + " " + sub.Name())
			found[path] = sub
			visit(sub, path)
		}
	}
	visit(root, "")
	return found
}

// commandPaths returns the sorted paths of every command in the tree.
func commandPaths(t *testing.T) []string {
	t.Helper()
	paths := make([]string, 0, 200)
	for path := range walkCommands(buildRootCmd()) {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func TestCommandTreeMetadata(t *testing.T) {
	t.Parallel()
	for path, cmd := range walkCommands(buildRootCmd()) {
		if strings.TrimSpace(cmd.Use) == "" {
			t.Errorf("%s: empty Use", path)
		}
		if strings.TrimSpace(cmd.Short) == "" {
			t.Errorf("%s: empty Short", path)
		}
	}
}

// TestCommandTree_noRPCCommand holds the tree to no command named rpc at any level.
func TestCommandTree_noRPCCommand(t *testing.T) {
	t.Parallel()
	for path, cmd := range walkCommands(buildRootCmd()) {
		if cmd.Name() == "rpc" {
			t.Errorf("%s: a command named rpc", path)
		}
	}
}

func TestCommandTreeHelp(t *testing.T) {
	t.Parallel()
	for _, path := range commandPaths(t) {
		t.Run(path, func(t *testing.T) {
			// A fresh tree per case: each tree carries its own flag values.
			root := buildRootCmd()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(append(strings.Fields(path), "--help"))
			// main exits with exitCode(err), so a nil error here is an exit code of 0.
			if err := root.Execute(); err != nil {
				t.Fatalf("--help returned %v\n%s", err, out.String())
			}
			if !strings.Contains(out.String(), "Usage:") {
				t.Errorf("--help printed no usage block:\n%s", out.String())
			}
		})
	}
}

// TestCommandTree_eachRunnableCommandHasArgs: each runnable command names the count of its arguments, so a stray word is exit 2 with the usage and not ignored.
func TestCommandTree_eachRunnableCommandHasArgs(t *testing.T) {
	var missing []string
	for path, cmd := range walkCommands(buildRootCmd()) {
		if cmd.Runnable() && cmd.Args == nil {
			missing = append(missing, path)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d runnable commands have no Args: %s", len(missing), strings.Join(missing, ", "))
	}
}

// jsonGateSkips names the runnable commands that the JSON gate runs only with an unknown flag, with the reason.
var jsonGateSkips = map[string]string{
	"tui":                      "takes over the terminal",
	"serve":                    "owns a port until Ctrl-C",
	"mirror":                   "reaches a forge and a bucket",
	"import":                   "reaches a forge",
	"import all":               "reaches a forge",
	"import pm":                "reaches a forge",
	"import release":           "reaches a forge",
	"import review":            "reaches a forge",
	"import social":            "reaches a forge",
	"import avatars":           "reaches a forge",
	"id resolve":               "reaches the DNS",
	"id verify":                "is exit code 1 for a commit that a forge does not attest, and the fixture reaches no forge",
	"remote put":               "reaches a bucket",
	"release artifacts push":   "reaches a bucket",
	"release artifacts latest": "reaches a bucket",
	"pm issue adopt":           "needs an issue of another repository in the cache",
	"review pr adopt":          "needs a pull request of another repository in the cache",
	"proposal accept":          "needs a proposal of another repository in the cache, TestProposal_jsonOutcome",
	"proposal decline":         "needs a proposal of another repository in the cache, TestProposal_jsonOutcome",
	"__git-remote-s3":          "speaks the helper protocol to git",
	"notify-wait":              "shows a desktop message",
}

// jsonGateRows gives a run of a command that can succeed in the fixture, in the order that the writes need.
func jsonGateRows(t *testing.T, dir string, ids map[string]string) [][]string {
	tmp := t.TempDir()
	runGit(t, tmp, "init", "-q", "--bare", "other.git")
	other := filepath.Join(tmp, "other.git")
	artifact := filepath.Join(tmp, "a.txt")
	if err := os.WriteFile(artifact, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sbom := filepath.Join(tmp, "sbom.spdx.json")
	if err := os.WriteFile(sbom, []byte(`{"spdxVersion": "SPDX-2.3", "packages": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	origin := strings.TrimSpace(gitOutput(t, dir, "remote", "get-url", "origin"))
	return [][]string{
		{"push"}, {"clone", origin, filepath.Join(tmp, "clone")},
		{"fork", "create", origin, filepath.Join(tmp, "fork"), "--to", filepath.Join(tmp, "fork.git")},
		{"config", "set", "foo", "bar"}, {"config", "get", "foo"},
		{"config", "site", "set", "url", "https://example.invalid"}, {"config", "site", "get", "url"},
		{"fork", "add", other}, {"fork", "remove", other},
		{"history", ids["issue"]}, {"show", ids["issue"]}, {"search", "Flag"},
		{"related", origin},
		{"memo", "config", "set", "foo", "bar"}, {"memo", "config", "get", "foo"},
		{"memo", "create", "M", "--scope", "project", "--body", "z"}, {"memo", "show", ids["memo"]},
		{"memo", "edit", ids["memo"], "--body", "new"}, {"memo", "inherit", "add", other}, {"memo", "inherit", "remove", other},
		{"memo", "session", "init", "s1"}, {"memo", "session", "gc", "s1"},
		{"pm", "config", "set", "framework", "scrum"}, {"pm", "config", "get", "framework"},
		{"pm", "issue", "create", "I"}, {"pm", "issue", "show", ids["issue"]}, {"pm", "issue", "edit", ids["issue"], "--labels", "x"},
		{"pm", "issue", "comment", ids["issue"], "hello"}, {"pm", "issue", "comments", ids["issue"]},
		{"pm", "issue", "close", ids["issue"]}, {"pm", "issue", "reopen", ids["issue"]},
		{"pm", "milestone", "create", "M"}, {"pm", "milestone", "show", ids["milestone"]}, {"pm", "milestone", "edit", ids["milestone"], "--title", "T"},
		{"pm", "milestone", "close", ids["milestone"]}, {"pm", "milestone", "reopen", ids["milestone"]}, {"pm", "milestone", "cancel", ids["milestone"]},
		{"pm", "milestone", "delete", ids["milestone"]},
		{"pm", "sprint", "create", "S", "--start", "2026-03-01", "--end", "2026-03-14"}, {"pm", "sprint", "show", ids["sprint"]},
		{"pm", "sprint", "edit", ids["sprint"], "--title", "T"}, {"pm", "sprint", "start", ids["sprint"]}, {"pm", "sprint", "complete", ids["sprint"]},
		{"pm", "sprint", "cancel", ids["sprint"]}, {"pm", "sprint", "delete", ids["sprint"]},
		{"release", "create", "R", "--version", "1.0.0"}, {"release", "show", "1.0.0"}, {"release", "edit", "1.0.0", "--body", "new"},
		{"release", "artifacts", "record", "1.0.0", artifact}, {"release", "artifacts", "list", "1.0.0"}, {"release", "artifacts", "export", "1.0.0"},
		{"release", "retract", "1.0.0"},
		{"remote", "add", "other", other, "--default", "--site"}, {"remote", "default", "origin"},
		{"review", "config", "set", "foo", "bar"}, {"review", "config", "get", "foo"},
		{"review", "pr", "create", "P", "--base", "main", "--head", "feature-merge"}, {"review", "pr", "show", ids["pr"]},
		{"review", "pr", "edit", ids["pr"], "--title", "T"}, {"review", "pr", "update", ids["pr"]}, {"review", "pr", "draft", ids["pr"]},
		{"review", "pr", "ready", ids["pr"]}, {"review", "pr", "diff", ids["pr"]},
		{"review", "feedback", "approve", ids["pr"]}, {"review", "feedback", "request-changes", ids["pr"], "-m", "change"}, {"review", "feedback", "edit", ids["feedback"], "--message", "x"},
		{"review", "feedback", "retract", ids["feedback"]}, {"review", "fork", "add", other}, {"review", "fork", "remove", other},
		{"review", "pr", "stack", ids["stack"]}, {"review", "pr", "sync-stack", ids["stack"]}, {"review", "pr", "rebase-stack", ids["pr"]},
		{"review", "pr", "merge", ids["pr"]},
		{"settings", "set", "log.level", "info"}, {"settings", "get", "log.level"},
		{"social", "config", "set", "foo", "bar"}, {"social", "config", "get", "foo"},
		{"social", "post", "P"}, {"social", "list", "create", "l2"}, {"social", "list", "add", "l2", other}, {"social", "list", "show", "l2"},
		{"social", "list", "repo", other}, {"social", "list", "remove", "l2", other}, {"social", "list", "delete", "l2"},
		{"status"}, {"doctor"}, {"log"}, {"explore"}, {"fetch"}, {"id", "entry"}, {"docs", "keybindings"}, {"fork", "list"}, {"settings", "list"},
		{"config", "list"}, {"config", "site", "list"}, {"config", "credentials", "list"}, {"config", "credentials", "remove", "creds.example:9000"},
		{"memo", "list"}, {"memo", "status"}, {"memo", "config", "list"}, {"memo", "inherit", "list"}, {"memo", "session", "list"},
		{"memo", "project", "init"}, {"memo", "personal", "init"}, {"memo", "promote", ids["personalMemo"], "--to", "project"}, {"memo", "retract", ids["memo2"]},
		{"memo", "session", "sync", "s2", "--fetch-only"},
		{"notifications"}, {"notifications", "count"}, {"notifications", "level", origin, "all"},
		{"notifications", "read", origin + "#commit:" + ids["issue"]}, {"notifications", "unread", origin + "#commit:" + ids["issue"]},
		{"notifications", "read-all"}, {"notifications", "unread-all"},
		{"personal", "init"}, {"personal", "status"}, {"personal", "sync", "--push-only"},
		{"pm", "init"}, {"pm", "board"}, {"pm", "status"}, {"pm", "config", "list"}, {"pm", "issue", "list"}, {"pm", "milestone", "list"}, {"pm", "sprint", "list"},
		{"release", "init"}, {"release", "list"}, {"release", "status"}, {"release", "config", "set", "foo", "bar"}, {"release", "config", "get", "foo"},
		{"release", "config", "list"}, {"release", "create", "R2", "--version", "2.0.0", "--sbom", "sbom.spdx.json"}, {"release", "artifacts", "record", "2.0.0", sbom}, {"release", "sbom", "2.0.0"},
		{"review", "init"}, {"review", "status"}, {"review", "config", "list"}, {"review", "fork", "list"}, {"review", "pr", "list"},
		{"review", "pr", "sync", ids["pr2"]}, {"review", "pr", "close", ids["pr2"]}, {"review", "pr", "retract", ids["pr2"]},
		{"review", "feedback", "comment", "inline", "--pr", ids["pr"], "--file", "feature-merge.txt", "--commit", ids["head"], "--new-line", "1"},
		{"social", "init"}, {"social", "status"}, {"social", "timeline"}, {"social", "list", "ls"}, {"social", "config", "list"},
		{"social", "fetch"}, {"social", "followers"},
		{"social", "comment", ids["post"], "c"}, {"social", "edit", ids["post"], "e"}, {"social", "quote", ids["post"], "q"},
		{"social", "repost", ids["post"]}, {"social", "retract", ids["post"]},
	}
}

// jsonDocuments counts the JSON documents of the text, or gives -1 when the text has bytes outside them.
func jsonDocuments(t *testing.T, text string) int {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	count := 0
	for {
		var value any
		if err := decoder.Decode(&value); err == io.EOF {
			return count
		} else if err != nil {
			return -1
		}
		count++
	}
}

// TestCommandTree_oneJSONDocument: with --json, each runnable command prints one JSON document on stdout and nothing else: on a success, on a failure, and on an error of cobra.
func TestCommandTree_oneJSONDocument(t *testing.T) {
	fullTierOnly(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	setGitIdentity(t)
	dir, cacheDir, ids := flagFixture(t)
	runGit(t, dir, "checkout", "-q", "-b", "feature-stack", "feature-merge")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "stacked")
	runGit(t, dir, "checkout", "-q", "main")
	runGit(t, dir, "push", "-q", "origin", "feature-close", "feature-stack")
	hash := func(args ...string) string { return protocol.RefHash(createdID(t, dir, cacheDir, args...)) }
	ids["head"] = strings.TrimSpace(gitOutput(t, dir, "rev-parse", "--short=12", "feature-stack"))
	ids["post"] = hash("social", "post", "Gate post")
	ids["memo2"] = hash("memo", "create", "Gate memo", "--scope", "project", "--body", "y")
	ids["pr2"] = hash("review", "pr", "create", "Gate PR", "--base", "main", "--head", "feature-close")
	ids["stack"] = hash("review", "pr", "create", "Stacked PR", "--base", "feature-merge", "--head", "feature-stack", "--stack")
	ids["suggestion"] = hash("review", "feedback", "comment", "```suggestion\na change on suggested\n```", "--pr", ids["stack"], "--file", "feature-merge.txt", "--commit", ids["head"], "--new-line", "1", "--suggest")
	personal := t.TempDir()
	runGit(t, personal, "init", "-q", "--bare")
	mustRunCLI(t, dir, cacheDir, "personal", "init", "--remote", personal)
	ids["personalMemo"] = hash("memo", "create", "Personal memo", "--scope", "personal", "--body", "p")
	mustRunCLI(t, dir, cacheDir, "memo", "session", "init", "s2")
	keyFile := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", keyFile).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen for the row of id entry: %v\n%s", err, out)
	}
	runGit(t, dir, "config", "gpg.format", "ssh")
	runGit(t, dir, "config", "user.signingkey", keyFile)
	runGit(t, filepath.Join(cacheDir, "memo", "session", "s2"), "remote", "add", "origin", filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "gitsocial", "personal"))
	check := func(args []string, success bool) {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
		if n := jsonDocuments(t, stdout); n != 1 || code < ExitSuccess || code > ExitNotRepo || success && (code != ExitSuccess || jsonError(stdout)) {
			t.Errorf("--json %v: exit %d, %d JSON documents on stdout, want 1 and nothing else (a success: %v)\nstdout: %s\nstderr: %s", args, code, n, success, stdout, stderr)
		}
	}
	tree := walkCommands(buildRootCmd())
	covered := map[string]bool{"config credentials set": true}
	if stdout, stderr, code := runInProcessStdin(t, dir, cacheDir, "KEY\nsecret\n", "--json", "config", "credentials", "set", "creds.example:9000"); code != ExitSuccess || jsonDocuments(t, stdout) != 1 || jsonError(stdout) {
		t.Errorf("--json config credentials set: exit %d, want 0 and one document\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	for _, args := range jsonGateRows(t, dir, ids) {
		covered[rowPath(tree, args)] = true
		check(args, true)
	}
	// A suggestion applies to the work tree, so it runs last on the head of its pull request.
	runGit(t, dir, "checkout", "-q", "-f", "feature-stack")
	check([]string{"review", "suggestion", "apply", ids["suggestion"]}, true)
	covered["review suggestion apply"] = true
	for _, path := range commandPaths(t) {
		cmd := tree[path]
		if !cmd.Runnable() {
			continue
		}
		if _, skip := jsonGateSkips[path]; !skip && !covered[path] {
			t.Errorf("%s: no success row in jsonGateRows and no reason in jsonGateSkips", path)
		}
		check(append(strings.Fields(path), "--no-such-flag"), false)
		if _, skip := jsonGateSkips[path]; skip {
			continue
		}
		var args []string
		for cmd.Args(cmd, args) != nil && len(args) < 4 {
			args = append(args, "ffffffffffff")
		}
		check(append(strings.Fields(path), args...), false)
	}
}

// rowPath gives the longest command path that starts the arguments of a row.
func rowPath(tree map[string]*cobra.Command, args []string) string {
	for n := len(args); n > 0; n-- {
		if path := strings.Join(args[:n], " "); tree[path] != nil {
			return path
		}
	}
	return ""
}
