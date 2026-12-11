// exit_test.go - In-process runs of a failing command through the exit seam
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCLI_inProcessFailure_exitCodes runs failing commands in the test process
// and reads the exit code and the error line off the command tree.
func TestCLI_inProcessFailure_exitCodes(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantLine string
	}{
		{"not a repository", []string{"pm", "init"}, ExitNotRepo, "error: not a git repository"},
		{"unknown flag", []string{"status", "--no-such-flag"}, ExitInvalidArgs, "unknown flag: --no-such-flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, errOut, code := runInProcess(t, t.TempDir(), t.TempDir(), c.args...)
			if code != c.wantCode {
				t.Fatalf("exit code = %d, want %d", code, c.wantCode)
			}
			if line := out + errOut; !strings.Contains(line, c.wantLine) {
				t.Errorf("output = %q, want %q", line, c.wantLine)
			}
		})
	}
}

// TestCLI_exitCodeOfARefusal holds a library INVALID_ARGUMENT to exit 2 in each extension, with its text, a refused list ID, empty comment or quote, memo label and feedback field among them, and a library NOT_FOUND to exit 1.
func TestCLI_exitCodeOfARefusal(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	artifact := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(artifact, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args     []string
		wantCode int
		wantLine string
	}{
		{[]string{"social", "post", "P", "--labels", `a"b`}, ExitInvalidArgs, "field labels has a quote"},
		{[]string{"pm", "issue", "create", "L", "--labels", `a"b`}, ExitInvalidArgs, "field labels has a quote"},
		{[]string{"review", "pr", "create", "S", "--head", "main"}, ExitInvalidArgs, "field base is empty"},
		{[]string{"memo", "inherit", "add", filepath.Join(t.TempDir(), "x") + "#branch:main"}, ExitInvalidArgs, "the address has a #"},
		{[]string{"memo", "create", " "}, ExitInvalidArgs, "memo subject cannot be empty"},
		{[]string{"release", "artifacts", "push", "1.0.0", artifact, artifact}, ExitInvalidArgs, `duplicate artifact filename "a.txt"`},
		{[]string{"social", "list", "create", "bad id!"}, ExitInvalidArgs, "list ID must match"},
		{[]string{"social", "comment", "ffffffffffff", " "}, ExitInvalidArgs, "comment content is empty"},
		{[]string{"social", "quote", "ffffffffffff", " "}, ExitInvalidArgs, "quote content is empty"},
		{[]string{"memo", "create", "S", "--body", "b", "--labels", "expires/tomorrow"}, ExitInvalidArgs, `label "expires/tomorrow"`},
		{[]string{"memo", "edit", "ffffffffffff", "--labels", "expires/next-week"}, ExitInvalidArgs, `label "expires/next-week"`},
		{[]string{"review", "feedback", "comment", "C", "--pr", "ffffffffffff"}, ExitInvalidArgs, "feedback must include code location fields"},
		{[]string{"review", "feedback", "comment", "C", "--pr", "ffffffffffff", "--file", "a.go"}, ExitInvalidArgs, "inline feedback must include file"},
		{[]string{"review", "feedback", "comment", "C", "--pr", "ffffffffffff", "--file", "a.go", "--commit", "0123456789ab", "--new-line", "1", "--suggest"}, ExitInvalidArgs, "a suggestion must include"},
		{[]string{"pm", "issue", "show", "ffffffffffff"}, ExitError, "issue not found"},
	}
	for _, c := range cases {
		_, stderr, code := runInProcess(t, dir, cacheDir, c.args...)
		if code != c.wantCode || !strings.Contains(stderr, "error: "+c.wantLine) {
			t.Errorf("%v: exit %d, stderr %q, want exit %d and %q", c.args, code, stderr, c.wantCode, c.wantLine)
		}
	}
}

// TestCLI_failedResultOfEachCommand holds a failed library result of social, fetch, explore, related and log to its exit code and one error text, on stderr and as the JSON error.
func TestCLI_failedResultOfEachCommand(t *testing.T) {
	dir := initCLITestRepo(t)
	ref := filepath.Join(dir, ".git", "refs", "gitmsg", "social", "lists", "bad", "_meta")
	if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "none")
	const fetching = "Fetching all subscribed repositories...\n"
	for _, row := range []struct {
		args   []string
		code   int
		prefix string
		stdout string
	}{
		{[]string{"social", "post", "P", "--labels", `a"b`}, ExitInvalidArgs, "field labels has a quote", ""},
		{[]string{"social", "edit", "ffffffffffff", "new"}, ExitError, "target post not found: ffffffffffff", ""},
		{[]string{"social", "retract", "ffffffffffff"}, ExitError, "target post not found: ffffffffffff", ""},
		{[]string{"social", "list", "ls"}, ExitError, "enumerate lists: ", ""},
		{[]string{"social", "list", "create", "bad id!"}, ExitInvalidArgs, "list ID must match", ""},
		{[]string{"social", "fetch", missing}, ExitError, "fetch repository: fetch full: ", ""},
		{[]string{"social", "fetch"}, ExitError, "enumerate lists: ", fetching},
		{[]string{"fetch", missing}, ExitError, "fetch repository: fetch full: ", ""},
		{[]string{"fetch"}, ExitError, "enumerate lists: ", fetching},
		{[]string{"explore"}, ExitError, "enumerate lists: ", ""},
		{[]string{"related", "https://github.com/test/x"}, ExitError, "enumerate lists: ", ""},
		{[]string{"log", "--scope", "timeline"}, ExitError, "read commits: ", ""},
	} {
		stdout, stderr, code := runInProcess(t, dir, t.TempDir(), row.args...)
		text := strings.TrimSuffix(strings.TrimPrefix(stderr, "error: "), "\n")
		if code != row.code || stdout != row.stdout || stderr != "error: "+text+"\n" || strings.Contains(text, "\n") || !strings.HasPrefix(text, row.prefix) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want exit %d and one error line with %q", row.args, code, stdout, stderr, row.code, row.prefix)
			continue
		}
		stdout, stderr, code = runInProcess(t, dir, t.TempDir(), append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if code != row.code || stderr != "" || !jsonError(stdout) || json.Unmarshal([]byte(stdout), &got) != nil || got["error"] != text {
			t.Errorf("--json %v: exit %d, stdout %q, stderr %q, want exit %d and the JSON error %q", row.args, code, stdout, stderr, row.code, text)
		}
	}
}

// TestCLI_parentThatNamesNoIssue holds a --parent of pm issue create and edit that names no issue, names the issue itself or makes a cycle to exit 1 with its text, also with --json.
func TestCLI_parentThatNamesNoIssue(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	issue := createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	child := createdID(t, dir, cacheDir, "pm", "issue", "create", "A child", "--parent", issue)
	for _, row := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "create", "T", "--parent", "ffffffffffff"}, "parent issue not found: ffffffffffff"},
		{[]string{"pm", "issue", "edit", issue, "--parent", "ffffffffffff"}, "parent issue not found: ffffffffffff"},
		{[]string{"pm", "issue", "edit", issue, "--parent", issue}, "an issue cannot be its own parent"},
		{[]string{"pm", "issue", "edit", issue, "--parent", child}, "parent would create a hierarchy cycle"},
	} {
		_, stderr, code := runInProcess(t, dir, cacheDir, row.args...)
		if code != ExitError || !strings.Contains(stderr, "error: "+row.want) {
			t.Errorf("%v: exit %d, stderr %q, want exit %d and %q", row.args, code, stderr, ExitError, row.want)
		}
		stdout, _, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if code != ExitError || json.Unmarshal([]byte(stdout), &got) != nil || got["error"] != row.want {
			t.Errorf("--json %v: exit %d, stdout %q, want exit %d and the JSON error %q", row.args, code, stdout, ExitError, row.want)
		}
	}
}

// TestCLI_editRefusesAnEmptySubject holds an edit that gives an empty subject or a subject of spaces to exit 2 with the text of its create, also with --json, and to write no commit.
func TestCLI_editRefusesAnEmptySubject(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	issue := createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	milestone := createdID(t, dir, cacheDir, "pm", "milestone", "create", "A milestone")
	sprint := createdID(t, dir, cacheDir, "pm", "sprint", "create", "A sprint", "--start", "2026-01-01", "--end", "2026-01-14")
	pr := createdID(t, dir, cacheDir, "review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge")
	memoID := createdID(t, dir, cacheDir, "memo", "create", "A memo", "--scope", "project", "--body", "text")
	commits := func() string {
		out, err := exec.Command("git", "-C", dir, "rev-list", "--all", "--count").Output()
		if err != nil {
			t.Fatalf("rev-list: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	before := commits()
	for _, row := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "edit", issue, "--subject", " "}, "issue subject cannot be empty"},
		{[]string{"pm", "milestone", "edit", milestone, "--title", " "}, "milestone title cannot be empty"},
		{[]string{"pm", "sprint", "edit", sprint, "--title", " "}, "sprint title cannot be empty"},
		{[]string{"review", "pr", "edit", pr, "--title", " "}, "pull request subject cannot be empty"},
		{[]string{"memo", "edit", memoID, "--subject", " "}, "memo subject cannot be empty"},
		{[]string{"pm", "issue", "edit", issue, "--subject", ""}, "issue subject cannot be empty"},
		{[]string{"pm", "milestone", "edit", milestone, "--title", ""}, "milestone title cannot be empty"},
		{[]string{"pm", "sprint", "edit", sprint, "--title", ""}, "sprint title cannot be empty"},
		{[]string{"review", "pr", "edit", pr, "--title", ""}, "pull request subject cannot be empty"},
		{[]string{"memo", "edit", memoID, "--subject", ""}, "memo subject cannot be empty"},
	} {
		_, stderr, code := runInProcess(t, dir, cacheDir, row.args...)
		if code != ExitInvalidArgs || !strings.Contains(stderr, "error: "+row.want+"\n") {
			t.Errorf("%v: exit %d, stderr %q, want exit %d and %q", row.args, code, stderr, ExitInvalidArgs, row.want)
		}
		stdout, _, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if code != ExitInvalidArgs || json.Unmarshal([]byte(stdout), &got) != nil || got["error"] != row.want {
			t.Errorf("--json %v: exit %d, stdout %q, want exit %d and the JSON error %q", row.args, code, stdout, ExitInvalidArgs, row.want)
		}
	}
	if after := commits(); after != before {
		t.Errorf("the refused edits made commits: %s before, %s after", before, after)
	}
}

// TestCLI_listReadErrorHasItsPrefixOnce holds social list show over a list ref that names a missing object to exit 1 with one copy of the prefix of its error.
func TestCLI_listReadErrorHasItsPrefixOnce(t *testing.T) {
	dir := initCLITestRepo(t)
	ref := filepath.Join(dir, ".git", "refs", "gitmsg", "social", "lists", "bad", "_meta")
	if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		args   []string
		prefix string
	}{
		{[]string{"social", "list", "show"}, "enumerate lists: "},
		{[]string{"social", "list", "show", "bad"}, "read list: "},
		{[]string{"social", "list", "repo", "https://github.com/test/cli-repo"}, "enumerate lists: "},
	} {
		_, stderr, code := runInProcess(t, dir, t.TempDir(), row.args...)
		if code != ExitError || !strings.HasPrefix(stderr, "error: "+row.prefix) || strings.Count(stderr, row.prefix) != 1 || !strings.Contains(stderr, "missing object") {
			t.Errorf("%v: exit %d, stderr %q, want exit %d and one %q with the cause", row.args, code, stderr, ExitError, row.prefix)
		}
	}
}

// TestCLI_quoteInALabel holds pm issue create with a quote in a label to exit 2, an error that names the field, and no issue.
func TestCLI_quoteInALabel(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	_, stderr, code := runInProcess(t, dir, cacheDir, "pm", "issue", "create", "L", "--labels", `a"b,kind/x`)
	if code != ExitInvalidArgs || !strings.Contains(stderr, "field labels has a quote or a line break") {
		t.Errorf("pm issue create: exit %d, stderr %q, want exit %d and the field name", code, stderr, ExitInvalidArgs)
	}
	if stdout, _, _ := runInProcess(t, dir, cacheDir, "pm", "issue", "list", "--state", "all"); strings.Contains(stdout, "L") {
		t.Errorf("pm issue list = %q, want no issue", stdout)
	}
}

// TestCLI_headerLineInTheBody holds pm issue create with a body line that starts with "GitMsg: " to exit 2, an error that names the line, and no issue.
func TestCLI_headerLineInTheBody(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	_, stderr, code := runInProcessStdin(t, dir, cacheDir, "Header\n\nIntro\nGitMsg: ext=\"social\"; v=\"0.1.0\"", "pm", "issue", "create", "-")
	if code != ExitInvalidArgs || !strings.Contains(stderr, `line 4 of the text starts with "GitMsg: "`) {
		t.Errorf("pm issue create: exit %d, stderr %q, want exit %d and the line", code, stderr, ExitInvalidArgs)
	}
	if stdout, _, _ := runInProcess(t, dir, cacheDir, "pm", "issue", "list", "--state", "all"); strings.Contains(stdout, "Header") {
		t.Errorf("pm issue list = %q, want no issue", stdout)
	}
}

// TestCLI_runErrorHasNoUsage: an error of clone, fork create, import, import avatars, mirror and the remote helper is exit 1 with one error line and no usage, and the JSON error with --json.
func TestCLI_runErrorHasNoUsage(t *testing.T) {
	empty, noOrigin, cacheDir := t.TempDir(), t.TempDir(), t.TempDir()
	runGit(t, noOrigin, "init", "-q", "-b", "main")
	runGit(t, noOrigin, "-c", "user.email=a@example.com", "-c", "user.name=A", "commit", "-q", "--allow-empty", "-m", "init")
	for _, row := range []struct {
		dir  string
		args []string
		line string
	}{
		{empty, []string{"clone", filepath.Join(empty, "none"), filepath.Join(empty, "c")}, "does not exist"},
		{empty, []string{"fork", "create", "not-a-url"}, "cannot fork not-a-url automatically"},
		{empty, []string{"mirror", "--dir", filepath.Join(empty, "x")}, "--dir applies only with a forge URL"},
		{empty, []string{"__git-remote-s3", "origin", "notanurl"}, "GIT_DIR not set"},
		{noOrigin, []string{"import"}, "no URL given and no origin remote"},
		{noOrigin, []string{"import", "pm"}, "no URL given and no origin remote"},
		{noOrigin, []string{"import", "avatars"}, "no URL given and no origin remote"},
	} {
		stdout, stderr, code := runInProcess(t, row.dir, cacheDir, row.args...)
		if code != ExitError || stdout != "" || !strings.HasPrefix(stderr, "error: ") || strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, row.line) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want exit %d and one error line with %q", row.args, code, stdout, stderr, ExitError, row.line)
		}
		if row.args[0] == "__git-remote-s3" {
			continue
		}
		stdout, stderr, code = runInProcess(t, row.dir, cacheDir, append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if err := json.Unmarshal([]byte(stdout), &got); code != ExitError || err != nil || !strings.Contains(got["error"], row.line) || stderr != "" {
			t.Errorf("--json %v: exit %d, stdout %q, stderr %q, want exit %d and the JSON error", row.args, code, stdout, stderr, ExitError)
		}
	}
}

// TestCLI_errorOfCobra: an unknown flag, a wrong count of arguments, an unknown command and a word after a command that takes none are exit 2 with the error and the usage, and with --json the JSON error on stdout and the usage on stderr; --help is exit 0.
func TestCLI_errorOfCobra(t *testing.T) {
	dir := initCLITestRepo(t)
	for _, row := range []struct {
		args []string
		code int
		line string
	}{
		{[]string{"status", "--no-such-flag"}, ExitInvalidArgs, "unknown flag: --no-such-flag"},
		{[]string{"pm", "issue", "show"}, ExitInvalidArgs, "accepts 1 arg(s), received 0"},
		{[]string{"pm", "issue", "list", "--limit", "abc"}, ExitInvalidArgs, `invalid argument "abc"`},
		{[]string{"bogus-command"}, ExitInvalidArgs, `unknown command "bogus-command"`},
		{[]string{"status", "x"}, ExitInvalidArgs, `unknown command "x" for "gitsocial status"`},
		{[]string{"pm", "issue", "list", "x"}, ExitInvalidArgs, `unknown command "x" for "gitsocial pm issue list"`},
		{[]string{"status", "--help"}, ExitSuccess, "Usage:"},
	} {
		stdout, stderr, code := runInProcess(t, dir, t.TempDir(), row.args...)
		if code != row.code || !strings.Contains(stdout+stderr, row.line) || !strings.Contains(stdout+stderr, "Usage:") {
			t.Errorf("%v: exit %d, want %d with %q and the usage\n%s%s", row.args, code, row.code, row.line, stdout, stderr)
		}
		if row.code == ExitSuccess {
			continue
		}
		stdout, stderr, code = runInProcess(t, dir, t.TempDir(), append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if code != row.code || !jsonError(stdout) || json.Unmarshal([]byte(stdout), &got) != nil || !strings.Contains(got["error"], row.line) || !strings.Contains(stderr, "Usage:") || strings.Contains(stderr, row.line) {
			t.Errorf("--json %v: exit %d, want %d with the JSON error %q on stdout and the usage on stderr\n%s%s", row.args, code, row.code, row.line, stdout, stderr)
		}
	}
}

// TestJSONArgument: the text of the arguments before a "--" sets --json, the last value wins, and a value that is no bool is the text form.
func TestJSONArgument(t *testing.T) {
	for _, row := range []struct {
		args []string
		want bool
	}{
		{[]string{"status", "--json"}, true},
		{[]string{"--json=true", "status"}, true},
		{[]string{"--json", "--json=false", "status"}, false},
		{[]string{"--json=bogus", "status"}, false},
		{[]string{"social", "post", "--", "--json"}, false},
		{[]string{"status"}, false},
		{[]string{"review", "feedback", "approve", "x", "-m", "--json", "--nope"}, false},
		{[]string{"review", "feedback", "approve", "x", "--message", "--json", "--nope"}, false},
		{[]string{"--cache-dir", "--json", "status", "--nope"}, false},
		{[]string{"review", "feedback", "approve", "x", "-m", "ok", "--json", "--nope"}, true},
		{[]string{"social", "list", "--json", "--nope"}, true},
	} {
		cmd, _, _ := buildRootCmd().Find(row.args)
		if got := jsonArgument(cmd, row.args); got != row.want {
			t.Errorf("jsonArgument(%q) = %v, want %v", row.args, got, row.want)
		}
	}
}

// TestCLI_rootHookError: an error of the root hook (no home for the cache, a cache that does not open) is exit 1 with one error line and no usage, and the JSON error on stdout with --json.
func TestCLI_rootHookError(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(cacheFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runInProcess(t, t.TempDir(), cacheFile, "status")
	if code != ExitError || stdout != "" || !strings.HasPrefix(stderr, "error: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("status with a cache that does not open: exit %d, stdout %q, stderr %q, want exit %d and one error line", code, stdout, stderr, ExitError)
	}
	stdout, stderr, code = runInProcess(t, t.TempDir(), cacheFile, "--json", "status")
	if !jsonError(stdout) || stderr != "" || code != ExitError {
		t.Errorf("--json status with a cache that does not open: exit %d, stdout %q, stderr %q, want exit %d and the JSON error", code, stdout, stderr, ExitError)
	}
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "HOME=") && !strings.HasPrefix(entry, cacheDirEnv+"=") {
			env = append(env, entry)
		}
	}
	noHome := exec.Command(cliBinary(t), "-C", t.TempDir(), "--json", "status")
	var out, errOut bytes.Buffer
	noHome.Env, noHome.Stdout, noHome.Stderr = env, &out, &errOut
	err := noHome.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != ExitError || !jsonError(out.String()) || errOut.Len() != 0 {
		t.Errorf("--json status with no home: %v, stdout %q, stderr %q, want exit %d and the JSON error", err, out.String(), errOut.String(), ExitError)
	}
}

// jsonError reports whether the text is one JSON object with a non-empty error.
func jsonError(text string) bool {
	var got map[string]string
	return json.Unmarshal([]byte(text), &got) == nil && got["error"] != "" && len(got) == 1
}

// TestCLI_prEditOfAMergeWithNoRecord: pr edit of a merged pull request whose message has no merge-base is MERGE_INCOMPLETE, exit 1, because the refusal reads the stored state of the item.
func TestCLI_prEditOfAMergeWithNoRecord(t *testing.T) {
	dir := initCLITestRepo(t)
	message, err := protocol.FormatMessage("Merged", protocol.Header{Ext: "review", V: "0.1.0", Fields: map[string]string{"type": "pull-request", "state": "merged", "base": "#branch:main", "head": "#branch:feature"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", dir, "commit-tree", "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "-m", message).Output()
	if err != nil {
		t.Fatalf("git commit-tree: %v", err)
	}
	hash := strings.TrimSpace(string(out))
	runGit(t, dir, "update-ref", "refs/heads/gitmsg/review", hash)
	_, stderr, code := runInProcess(t, dir, t.TempDir(), "review", "pr", "edit", hash[:12], "--title", "T")
	if code != ExitError || !strings.Contains(stderr, "error: cannot record state=merged without merge-base") {
		t.Errorf("pr edit: exit %d, stderr %q, want exit %d and the merge-base text", code, stderr, ExitError)
	}
}
