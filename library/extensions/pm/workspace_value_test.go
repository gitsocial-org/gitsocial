// workspace_value_test.go - The fields of the workspace value that the pm readers use
package pm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const (
	valueWorkspaceURL = "https://github.com/value/ws"
	valueForkURL      = "https://github.com/value/fork"
)

// seedForkIssue caches one open issue of the fork.
func seedForkIssue(t *testing.T) {
	t.Helper()
	insertPMTestCommit(t, valueForkURL, "fe0000000001")
	if err := InsertPMItem(PMItem{RepoURL: valueForkURL, Hash: "fe0000000001", Branch: pmTestBranch, Type: "issue", State: "open"}); err != nil {
		t.Fatalf("InsertPMItem: %v", err)
	}
}

// TestIsRegisteredFork_address: a fork is registered under any address whose identity is in the forks of the value.
func TestIsRegisteredFork_address(t *testing.T) {
	ws := gitmsg.Workspace{Forks: []string{protocol.NormalizeURL("https://github.com/value/fork.git")}}
	if !IsRegisteredFork(ws, "https://github.com/value/fork.git") {
		t.Error("IsRegisteredFork(an address of a registered fork) = false, want true")
	}
	if IsRegisteredFork(ws, "https://github.com/value/other") {
		t.Error("IsRegisteredFork(another repository) = true, want false")
	}
}

// TestGetBoardViewByID_forkIssues: the board holds the issues of the registered forks of the value.
func TestGetBoardViewByID_forkIssues(t *testing.T) {
	setupTestDB(t)
	seedForkIssue(t)
	res := GetBoardViewByID(gitmsg.Workspace{Dir: t.TempDir(), RepoURL: valueWorkspaceURL, Forks: []string{valueForkURL}}, "")
	if !res.Success {
		t.Fatalf("GetBoardViewByID: %s", res.Error.Message)
	}
	count := 0
	for _, col := range res.Data.Columns {
		count += len(col.Issues)
	}
	if count != 1 {
		t.Errorf("board issues = %d, want the issue of the fork", count)
	}
}

// TestPMNotifications_noEmail: with no user email the provider gives no notification.
func TestPMNotifications_noEmail(t *testing.T) {
	setupTestDB(t)
	seedForkIssue(t)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: valueWorkspaceURL, Forks: []string{valueForkURL}}
	got, err := (&pmNotificationProvider{}).GetNotifications(ws, notifications.Filter{})
	if err != nil || len(got) != 0 {
		t.Errorf("GetNotifications with no email = %+v, %v; want none", got, err)
	}
	ws.Email = "me@example.com"
	if got, err := (&pmNotificationProvider{}).GetNotifications(ws, notifications.Filter{}); err != nil || len(got) != 1 {
		t.Errorf("GetNotifications with an email = %+v, %v; want the fork issue", got, err)
	}
}
