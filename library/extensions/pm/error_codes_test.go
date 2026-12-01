// error_codes_test.go - Error codes the pm issue and milestone write paths return at the Result boundary
package pm

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// TestCloseIssue_retracted asserts RETRACTED when the issue was retracted before the close ran.
func TestCloseIssue_retracted(t *testing.T) {
	workdir := initWorkspace(t)

	created := CreateIssue(gitmsg.ReadWorkspace(workdir), "Crash on startup", "", CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	if res := RetractIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID); !res.Success {
		t.Fatalf("RetractIssue: %s", res.Error.Message)
	}

	res := CloseIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID)
	if res.Success || res.Error.Code != "RETRACTED" {
		t.Errorf("CloseIssue() on a retracted issue = %+v, want RETRACTED", res)
	}
}

// TestCreateMilestone_duplicate asserts DUPLICATE on a second milestone with the same title.
func TestCreateMilestone_duplicate(t *testing.T) {
	workdir := initWorkspace(t)

	if res := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "", CreateMilestoneOptions{}); !res.Success {
		t.Fatalf("CreateMilestone: %s", res.Error.Message)
	}
	res := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "again", CreateMilestoneOptions{})
	if res.Success || res.Error.Code != "DUPLICATE" {
		t.Errorf("CreateMilestone() with a taken title = %+v, want DUPLICATE", res)
	}

	allowed := CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1.0", "again", CreateMilestoneOptions{AllowDuplicate: true})
	if !allowed.Success {
		t.Errorf("CreateMilestone() with AllowDuplicate = %+v, want success", allowed)
	}
}

// TestUpdateIssue_linksFailed asserts LINKS_FAILED when the issue's declared links cannot be read.
func TestUpdateIssue_linksFailed(t *testing.T) {
	workdir := initWorkspace(t)

	blocked := CreateIssue(gitmsg.ReadWorkspace(workdir), "Ship the parser", "", CreateIssueOptions{})
	if !blocked.Success {
		t.Fatalf("CreateIssue: %s", blocked.Error.Message)
	}
	created := CreateIssue(gitmsg.ReadWorkspace(workdir), "Crash on startup", "", CreateIssueOptions{Blocks: []string{blocked.Data.ID}})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}

	// Dropping the link table leaves the item readable and its links unreadable.
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DROP TABLE pm_links`)
		return err
	}); err != nil {
		t.Fatalf("drop pm_links: %v", err)
	}

	subject := "Crash on empty config"
	res := UpdateIssue(gitmsg.ReadWorkspace(workdir), created.Data.ID, UpdateIssueOptions{Subject: &subject})
	if res.Success || res.Error.Code != "LINKS_FAILED" {
		t.Errorf("UpdateIssue() without the link table = %+v, want LINKS_FAILED", res)
	}
}

// TestPMWriters_refuseAnotherType: each issue, milestone and sprint writer refuses an item of another type with NOT_FOUND and writes no commit.
func TestPMWriters_refuseAnotherType(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
	}
	title := "Another title"
	codeOf := func(success bool, err *result.Error) string {
		if success || err == nil {
			return "success"
		}
		return err.Code
	}
	issueWriters := map[string]func(string) string{
		"UpdateIssue": func(ref string) string {
			r := UpdateIssue(ws, ref, UpdateIssueOptions{Subject: &title})
			return codeOf(r.Success, r.Error)
		},
		"CloseIssue":   func(ref string) string { r := CloseIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"ReopenIssue":  func(ref string) string { r := ReopenIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractIssue": func(ref string) string { r := RetractIssue(ws, ref); return codeOf(r.Success, r.Error) },
		"AdoptIssue":   func(ref string) string { r := AdoptIssue(ws, ref); return codeOf(r.Success, r.Error) },
	}
	milestoneWriters := map[string]func(string) string{
		"UpdateMilestone": func(ref string) string {
			r := UpdateMilestone(ws, ref, UpdateMilestoneOptions{Title: &title})
			return codeOf(r.Success, r.Error)
		},
		"CloseMilestone":   func(ref string) string { r := CloseMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"ReopenMilestone":  func(ref string) string { r := ReopenMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"CancelMilestone":  func(ref string) string { r := CancelMilestone(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractMilestone": func(ref string) string { r := RetractMilestone(ws, ref); return codeOf(r.Success, r.Error) },
	}
	sprintWriters := map[string]func(string) string{
		"UpdateSprint": func(ref string) string {
			r := UpdateSprint(ws, ref, UpdateSprintOptions{Title: &title})
			return codeOf(r.Success, r.Error)
		},
		"ActivateSprint": func(ref string) string { r := ActivateSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"CompleteSprint": func(ref string) string { r := CompleteSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"CancelSprint":   func(ref string) string { r := CancelSprint(ws, ref); return codeOf(r.Success, r.Error) },
		"RetractSprint":  func(ref string) string { r := RetractSprint(ws, ref); return codeOf(r.Success, r.Error) },
	}
	branch := gitmsg.GetExtBranch(workdir, "pm")
	tip, _ := git.ReadRef(workdir, branch)
	for _, group := range []struct {
		writers map[string]func(string) string
		others  []string
	}{
		{issueWriters, []string{milestone.Data.ID, sprint.Data.ID}},
		{milestoneWriters, []string{issue.Data.ID, sprint.Data.ID}},
		{sprintWriters, []string{issue.Data.ID, milestone.Data.ID}},
	} {
		for name, write := range group.writers {
			for _, ref := range group.others {
				if code := write(ref); code != "NOT_FOUND" {
					t.Errorf("%s(%s) = %s, want NOT_FOUND", name, ref, code)
				}
				if now, _ := git.ReadRef(workdir, branch); now != tip {
					t.Fatalf("%s(%s) wrote a commit", name, ref)
				}
			}
		}
	}
}
