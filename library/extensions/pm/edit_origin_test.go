// edit_origin_test.go - Tests that a local edit of an imported item writes no origin field
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// importOrigin is the origin of an item that an import wrote.
var importOrigin = protocol.Origin{AuthorEmail: "carol@example.test", AuthorName: "Carol", Platform: "github", Time: "2024-01-01T00:00:00Z", URL: "https://forge.example.test/o/r/issues/1"}

// shownItem is the shown author, time and origin of an item.
type shownItem struct {
	author resolve.Author
	time   time.Time
	origin *protocol.Origin
}

// TestPMUpdate_writesNoOrigin: two local edits of an imported issue, milestone and sprint write no origin field, and the item keeps its shown author, time and origin.
func TestPMUpdate_writesNoOrigin(t *testing.T) {
	start, end := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 14, 0, 0, 0, 0, time.UTC)
	for _, kind := range []struct {
		name   string
		create func(ws gitmsg.Workspace) (string, string)
		edit   func(ws gitmsg.Workspace, id string, n int) string
		read   func(ws gitmsg.Workspace, id string) shownItem
	}{
		{"issue",
			func(ws gitmsg.Workspace) (string, string) {
				r := CreateIssue(ws, "An issue", "", CreateIssueOptions{Origin: &importOrigin})
				return r.Data.ID, r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string, n int) string {
				r := CloseIssue(ws, id)
				if n == 1 {
					r = ReopenIssue(ws, id)
				}
				return r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string) shownItem {
				r := GetIssue(ws, id)
				return shownItem{r.Data.Author, r.Data.Timestamp, r.Data.Origin}
			}},
		{"milestone",
			func(ws gitmsg.Workspace) (string, string) {
				r := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{Origin: &importOrigin})
				return r.Data.ID, r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string, n int) string {
				r := CloseMilestone(ws, id)
				if n == 1 {
					r = ReopenMilestone(ws, id)
				}
				return r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string) shownItem {
				r := GetMilestone(ws, id)
				return shownItem{r.Data.Author, r.Data.Timestamp, r.Data.Origin}
			}},
		{"sprint",
			func(ws gitmsg.Workspace) (string, string) {
				r := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: start, End: end, Origin: &importOrigin})
				return r.Data.ID, r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string, n int) string {
				r := ActivateSprint(ws, id)
				if n == 1 {
					r = CompleteSprint(ws, id)
				}
				return r.Error.Text()
			},
			func(ws gitmsg.Workspace, id string) shownItem {
				r := GetSprint(ws, id)
				return shownItem{r.Data.Author, r.Data.Timestamp, r.Data.Origin}
			}},
	} {
		t.Run(kind.name, func(t *testing.T) {
			workdir := initWorkspace(t)
			ws := gitmsg.ReadWorkspace(workdir)
			id, msg := kind.create(ws)
			if msg != "" {
				t.Fatalf("create: %s", msg)
			}
			for n := range 2 {
				if msg := kind.edit(gitmsg.ReadWorkspace(workdir), id, n); msg != "" {
					t.Fatalf("edit %d: %s", n+1, msg)
				}
				if got := protocol.ExtractOrigin(&headerOfLatest(t, workdir).Header); got != nil {
					t.Errorf("edit %d wrote the origin fields %+v, want none", n+1, got)
				}
				item := kind.read(gitmsg.ReadWorkspace(workdir), id)
				if item.author.Name != "Carol" || item.author.Email != "carol@example.test" || !item.time.Equal(start) {
					t.Errorf("after edit %d the item shows %+v at %s, want Carol at %s", n+1, item.author, item.time, start)
				}
				if item.origin == nil || *item.origin != importOrigin {
					t.Errorf("after edit %d the origin is %+v, want %+v", n+1, item.origin, importOrigin)
				}
			}
		})
	}
}

// TestAdoptIssue_copyKeepsTheOrigin: the copy of an imported fork issue, by an adoption, by a first change or by a first change with an origin of its caller, keeps the origin fields of its original, and a later edit of the copy writes none.
func TestAdoptIssue_copyKeepsTheOrigin(t *testing.T) {
	given := protocol.Origin{AuthorEmail: "gus@example.test", AuthorName: "Gus", Platform: "github", Time: "2025-01-01T00:00:00Z", URL: "https://forge.example.test/o/r/issues/2"}
	for _, mode := range []struct {
		name  string
		adopt func(ws gitmsg.Workspace, ref string) Result[Issue]
	}{
		{"adopt", AdoptIssue},
		{"close", CloseIssue},
		{"given origin", func(ws gitmsg.Workspace, ref string) Result[Issue] {
			closed := StateClosed
			return UpdateIssue(ws, ref, UpdateIssueOptions{State: &closed, Origin: &given})
		}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			workdir := initWorkspace(t)
			fork := otherAuthorRepo(t, "Forker", "forker@test.com")
			issue := newIssue(t, fork, "Crash", CreateIssueOptions{Origin: &importOrigin})
			if err := gitmsg.AddFork(workdir, string(gitmsg.ReadWorkspace(fork).RepoURL)); err != nil {
				t.Fatalf("AddFork: %v", err)
			}
			res := mode.adopt(gitmsg.ReadWorkspace(workdir), issue.ID)
			if !res.Success {
				t.Fatalf("%s: %s", mode.name, res.Error.Message)
			}
			if headerOfLatest(t, workdir).Header.Fields["adopts"] == "" {
				t.Fatalf("%s wrote no copy", mode.name)
			}
			if got := protocol.ExtractOrigin(&headerOfLatest(t, workdir).Header); got == nil || *got != importOrigin {
				t.Errorf("the copy has the origin fields %+v, want %+v", got, importOrigin)
			}
			if res.Data.Origin == nil || *res.Data.Origin != importOrigin {
				t.Errorf("the copy has the origin %+v, want %+v", res.Data.Origin, importOrigin)
			}
			if r := ReopenIssue(gitmsg.ReadWorkspace(workdir), res.Data.ID); !r.Success {
				t.Fatalf("ReopenIssue: %s", r.Error.Message)
			}
			if got := protocol.ExtractOrigin(&headerOfLatest(t, workdir).Header); got != nil {
				t.Errorf("the edit of the copy wrote the origin fields %+v, want none", got)
			}
		})
	}
}

// TestIssueClosed_localCloseOfAnImport: the user who closes an imported issue gets no notification of that close, and another assignee gets one from the user at the time of the close.
func TestIssueClosed_localCloseOfAnImport(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	issue := newIssue(t, workdir, "An issue", CreateIssueOptions{Origin: &importOrigin, Assignees: []string{ws.Email, "dana@example.test"}})
	before := time.Now().Add(-time.Second)
	if r := CloseIssue(gitmsg.ReadWorkspace(workdir), issue.ID); !r.Success {
		t.Fatalf("CloseIssue: %s", r.Error.Message)
	}
	closedFor := func(email string) []notifications.Notification {
		reader := gitmsg.ReadWorkspace(workdir)
		reader.Email = email
		ns, err := (&pmNotificationProvider{}).GetNotifications(reader, notifications.Filter{})
		if err != nil {
			t.Fatalf("GetNotifications(%s): %v", email, err)
		}
		var closed []notifications.Notification
		for _, n := range ns {
			if n.Type == "issue-closed" {
				closed = append(closed, n)
			}
		}
		return closed
	}
	if own := closedFor(ws.Email); len(own) != 0 {
		t.Errorf("the closer got %d issue-closed notifications, want none: %+v", len(own), own)
	}
	other := closedFor("dana@example.test")
	if len(other) != 1 || other[0].Actor.Email != ws.Email || other[0].Timestamp.Before(before) {
		t.Errorf("the other assignee got %+v, want one issue-closed by %s after %s", other, ws.Email, before)
	}
}

// TestIssueClosed_closeThatAdoptsAnImport: a close of an imported fork issue writes the copy and the close in one commit, so the closer gets no notification of it and another assignee gets each notification of it from the closer.
func TestIssueClosed_closeThatAdoptsAnImport(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	fork := otherAuthorRepo(t, "Forker", "forker@test.com")
	issue := newIssue(t, fork, "Crash", CreateIssueOptions{Origin: &importOrigin, Assignees: []string{ws.Email, "dana@example.test"}})
	if err := gitmsg.AddFork(workdir, string(gitmsg.ReadWorkspace(fork).RepoURL)); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	before := time.Now().Add(-time.Second)
	res := CloseIssue(gitmsg.ReadWorkspace(workdir), issue.ID)
	if !res.Success {
		t.Fatalf("CloseIssue: %s", res.Error.Message)
	}
	ofTheCopy := func(email string) []notifications.Notification {
		reader := gitmsg.ReadWorkspace(workdir)
		reader.Email = email
		ns, err := (&pmNotificationProvider{}).GetNotifications(reader, notifications.Filter{})
		if err != nil {
			t.Fatalf("GetNotifications(%s): %v", email, err)
		}
		var out []notifications.Notification
		for _, n := range ns {
			if n.RepoURL == ws.RepoURL {
				out = append(out, n)
			}
		}
		return out
	}
	if own := ofTheCopy(ws.Email); len(own) != 0 {
		t.Errorf("the closer got %+v, want none", own)
	}
	other := ofTheCopy("dana@example.test")
	if len(other) == 0 {
		t.Fatalf("the other assignee got no notification of the copy")
	}
	for _, n := range other {
		if n.Actor.Email != ws.Email || n.Timestamp.Before(before) {
			t.Errorf("the other assignee got %s by %+v at %v, want one by %s after %v", n.Type, n.Actor, n.Timestamp, ws.Email, before)
		}
	}
}
