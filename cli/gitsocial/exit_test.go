// exit_test.go - In-process runs of a failing command through the exit seam
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{"unknown flag", []string{"status", "--no-such-flag"}, ExitError, "unknown flag: --no-such-flag"},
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

// TestCLI_exitCodeOfARefusal holds a library INVALID_ARGUMENT to exit 2 in each extension, with its text, and a library NOT_FOUND to exit 1.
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
		{[]string{"pm", "issue", "show", "ffffffffffff"}, ExitError, "issue not found"},
	}
	for _, c := range cases {
		_, stderr, code := runInProcess(t, dir, cacheDir, c.args...)
		if code != c.wantCode || !strings.Contains(stderr, "error: "+c.wantLine) {
			t.Errorf("%v: exit %d, stderr %q, want exit %d and %q", c.args, code, stderr, c.wantCode, c.wantLine)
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
