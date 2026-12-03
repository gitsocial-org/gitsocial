// reference_type_test.go - Tests of a reference flag that names an item of another type
package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestCLI_referenceOfAnotherType checks that a pm flag and --closes that name an item of another type exit with the error that names the field and the type, and write no commit.
func TestCLI_referenceOfAnotherType(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "pm", "init")
	mustRunCLI(t, dir, cacheDir, "review", "init")
	issue := protocol.RefHash(createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue"))
	milestone := protocol.RefHash(createdID(t, dir, cacheDir, "pm", "milestone", "create", "A milestone"))
	commits := func() string {
		out, err := exec.Command("git", "-C", dir, "rev-list", "--all", "--count").Output()
		if err != nil {
			t.Fatalf("rev-list: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	before := commits()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "create", "A child", "--milestone", issue}, "milestone: no milestone " + issue},
		{[]string{"review", "pr", "create", "A closer", "--base", "main", "--head", "feature-close", "--closes", milestone}, "closes: no issue " + milestone},
	} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, tc.args...); code == ExitSuccess || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want %q", tc.args, code, stdout, stderr, tc.want)
		}
	}
	if after := commits(); after != before {
		t.Errorf("the refused writes made commits: %s before, %s after", before, after)
	}
}
