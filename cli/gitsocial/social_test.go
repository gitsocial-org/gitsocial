// social_test.go - The social list commands: the forms of an address
package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestSocialListAdd_refusesAnAddressWithAHash: list add of an address with a # exits with the code of an invalid argument, names the flags of a branch and adds no member.
func TestSocialListAdd_refusesAnAddressWithAHash(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "reading")
	typed := filepath.Join(t.TempDir(), "app") + "#branch:*"
	_, errOut, code := runInProcess(t, dir, cacheDir, "social", "list", "add", "reading", typed)
	if code != ExitInvalidArgs || !strings.Contains(errOut, "--branch") || !strings.Contains(errOut, "--all-branches") {
		t.Errorf("list add %s: exit %d, stderr %q, want %d and the flags --branch and --all-branches", typed, code, errOut, ExitInvalidArgs)
	}
	var lists []struct{ Repositories []string }
	decodeCLIJSON(t, mustRunCLI(t, dir, cacheDir, "--json", "social", "list", "ls"), &lists)
	if len(lists) != 1 || len(lists[0].Repositories) != 0 {
		t.Errorf("lists after the refusal = %+v, want one list with no member", lists)
	}
}
