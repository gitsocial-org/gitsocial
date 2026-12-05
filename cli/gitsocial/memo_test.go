// memo_test.go - The memo commands: the session of a command with no session ID
package main

import (
	"slices"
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
