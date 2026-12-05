// memo_test.go - The memo commands: the session of a command with no session ID
package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMemoList_twoCreatesInTheSessionOfTheDay: with no MEMO_SESSION_ID, two memo create commands write to one session, and memo list shows both.
func TestMemoList_twoCreatesInTheSessionOfTheDay(t *testing.T) {
	t.Setenv(cacheDirEnv, "")
	t.Setenv("MEMO_SESSION_DIR", "")
	t.Setenv("MEMO_SESSION_ID", "")
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	first := createdID(t, dir, cacheDir, "memo", "create", "First session memo")
	second := createdID(t, dir, cacheDir, "memo", "create", "Second session memo")
	listed := listedIDs(t, dir, cacheDir, "memo", "list")
	if len(listed) != 2 || !slices.Contains(listed, first) || !slices.Contains(listed, second) {
		t.Errorf("memo list = %v, want the two created memos %s and %s", listed, first, second)
	}
}

// TestMemoInheritAdd_refusesAnAddressWithAHash: inherit add of an address with a # fails with a message that names the #, and writes no inherit and no list member.
func TestMemoInheritAdd_refusesAnAddressWithAHash(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	typed := filepath.Join(t.TempDir(), "policies") + "#branch:main"
	_, errOut, code := runInProcess(t, dir, cacheDir, "memo", "inherit", "add", typed)
	if code == 0 || !strings.Contains(errOut, "the address has a #") {
		t.Errorf("memo inherit add %s: exit %d, stderr %q, want a failure that names the #", typed, code, errOut)
	}
	var inherits []string
	decodeCLIJSON(t, mustRunCLI(t, dir, cacheDir, "--json", "memo", "inherit", "list"), &inherits)
	if len(inherits) != 0 {
		t.Errorf("inherits after the refusal = %v, want none", inherits)
	}
	if out := mustRunCLI(t, dir, cacheDir, "social", "list", "ls"); strings.Contains(out, "policies") {
		t.Errorf("social list ls after the refusal:\n%s\nwant no member", out)
	}
}
