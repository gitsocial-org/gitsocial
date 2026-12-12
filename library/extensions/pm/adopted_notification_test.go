// adopted_notification_test.go - Who gets a notification of an act on an adopted issue, with which actor and time
package pm

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// adoptedIssueMessage is a copy of the issue of Bob in his fork, adopted with Bob as the assignee.
const adoptedIssueMessage = "Crash on startup\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm\"; assignees=\"bob@example.test\"; state=\"open\"; v=\"0.1.0\"\n" +
	"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Bob\"; email=\"bob@example.test\"; time=\"2025-01-20T10:00:00Z\"; ref=\"https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm\"; v=\"0.1.0\"\n > Crash on startup"

// adoptTime is the git time of the adoption, after the time of the original.
var adoptTime = time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

// storeAdoptedIssue writes the copy that the maintainer adopted into the cache.
func storeAdoptedIssue(t *testing.T) {
	t.Helper()
	setupTestDB(t)
	const repoURL, hash = "https://example.test/team/up", "c0b000000001"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
		Message: adoptedIssueMessage, Timestamp: adoptTime}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open", Assignees: "bob@example.test"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
}

// TestAssignedNotification_adoptedCopy: the maintainer adopts the issue of Bob and assigns Bob, so Bob gets issue-assigned from the maintainer.
func TestAssignedNotification_adoptedCopy(t *testing.T) {
	storeAdoptedIssue(t)
	got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: "bob@example.test"}, false, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("getAssignedIssueNotifications() = %d, %v, want 1", len(got), err)
	}
	if got[0].Actor.Email != "maint@example.test" || got[0].Actor.Name != "Maintainer" {
		t.Errorf("actor = %+v, want the maintainer", got[0].Actor)
	}
}

// TestNotification_timeOfTheActOnAnAdoptedCopy: an assign on an adopted copy has the time of the adoption, not that of the original.
func TestNotification_timeOfTheActOnAnAdoptedCopy(t *testing.T) {
	storeAdoptedIssue(t)
	got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: "bob@example.test"}, false, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("getAssignedIssueNotifications() = %d, %v, want 1", len(got), err)
	}
	if !got[0].Timestamp.Equal(adoptTime) {
		t.Errorf("time = %v, want %v", got[0].Timestamp, adoptTime)
	}
}

// TestAssignedNotification_selfOnAnAdoptedCopy: the maintainer adopts the issue of Bob and assigns himself, so he gets no notification of his own act.
func TestAssignedNotification_selfOnAnAdoptedCopy(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://example.test/team/up", "c0b000000001"
	message := strings.Replace(adoptedIssueMessage, `assignees="bob@example.test"`, `assignees="maint@example.test"`, 1)
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test", Message: message, Timestamp: adoptTime}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open", Assignees: "maint@example.test"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: "maint@example.test"}, false, 0)
	if err != nil || len(got) != 0 {
		t.Errorf("getAssignedIssueNotifications() = %+v, %v, want none", got, err)
	}
}

// TestAssignedNotification_adoptedCopyOfAnImport: the maintainer adopts an imported issue of a fork, so an assignee gets issue-assigned from the maintainer at the time of the copy, and the maintainer gets none for the copy.
func TestAssignedNotification_adoptedCopyOfAnImport(t *testing.T) {
	const origin = `origin-author-email="carol@example.test"; origin-author-name="Carol"; origin-time="2024-01-01T00:00:00Z"; state="open"`
	for _, assignee := range []string{"bob@example.test", "maint@example.test"} {
		t.Run(assignee, func(t *testing.T) {
			setupTestDB(t)
			const repoURL, hash = "https://example.test/team/up", "c0b000000001"
			message := strings.Replace(strings.Replace(adoptedIssueMessage, `state="open"`, origin, 1), `assignees="bob@example.test"`, `assignees="`+assignee+`"`, 1)
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test", Message: message, Timestamp: adoptTime}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open", Assignees: assignee}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
			got, err := getAssignedIssueNotifications(gitmsg.Workspace{Email: assignee}, false, 0)
			if assignee == "maint@example.test" {
				if err != nil || len(got) != 0 {
					t.Errorf("getAssignedIssueNotifications() = %+v, %v, want none", got, err)
				}
				return
			}
			if err != nil || len(got) != 1 {
				t.Fatalf("getAssignedIssueNotifications() = %d, %v, want 1", len(got), err)
			}
			if got[0].Actor.Email != "maint@example.test" || got[0].Actor.Name != "Maintainer" || !got[0].Timestamp.Equal(adoptTime) {
				t.Errorf("actor = %+v at %v, want the maintainer at %v", got[0].Actor, got[0].Timestamp, adoptTime)
			}
		})
	}
}
