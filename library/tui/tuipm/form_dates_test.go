// form_dates_test.go - The date fields of the milestone form and the sprint form, and the refusal of a value of the issue form
package tuipm

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// formRepo gives a workspace and a cache for a form that writes.
func formRepo(t *testing.T) string {
	t.Helper()
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	testutil.OpenTempCache(t, "")
	return workdir
}

// pmTip reads the tip of the pm branch, empty when it has none.
func pmTip(workdir string) string {
	tip, _ := git.ReadRef(workdir, pm.PMBranch)
	return tip
}

// TestMilestoneForm_dates refuses a due date that is no calendar date and a cleared due date, with a message and no write, and writes a valid date.
func TestMilestoneForm_dates(t *testing.T) {
	workdir := formRepo(t)
	due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	ms := pm.CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1", "", pm.CreateMilestoneOptions{Due: &due})
	if !ms.Success {
		t.Fatal(ms.Error.Message)
	}
	edits := []struct{ due, want string }{
		{"", "due date cannot be cleared"},
		{"next friday", "invalid due date"},
		{"2026-02-30", "invalid due date"},
	}
	for _, tc := range edits {
		f := newMilestoneEditForm(workdir, ms.Data)
		f.data.Due = tc.due
		before := pmTip(workdir)
		msg := f.updateMilestoneFromForm()().(milestoneUpdatedMsg)
		if msg.Err == nil || !strings.Contains(msg.Err.Error(), tc.want) {
			t.Errorf("edit due %q: err = %v, want %q", tc.due, msg.Err, tc.want)
		}
		if after := pmTip(workdir); after != before {
			t.Errorf("edit due %q wrote a commit", tc.due)
		}
	}
	for _, bad := range []string{"next friday", "2026-02-30"} {
		f := newMilestoneForm(workdir)
		f.data.Title, f.data.Due = "v2", bad
		before := pmTip(workdir)
		msg := f.createMilestoneFromForm()().(milestoneCreatedMsg)
		if msg.Err == nil || !strings.Contains(msg.Err.Error(), "invalid due date") {
			t.Errorf("create due %q: err = %v, want invalid due date", bad, msg.Err)
		}
		if after := pmTip(workdir); after != before {
			t.Errorf("create due %q wrote a commit", bad)
		}
	}
	f := newMilestoneEditForm(workdir, ms.Data)
	f.data.Due = "2026-04-15"
	if msg := f.updateMilestoneFromForm()().(milestoneUpdatedMsg); msg.Err != nil || msg.Milestone.Due == nil || msg.Milestone.Due.Format(time.DateOnly) != "2026-04-15" {
		t.Errorf("edit due 2026-04-15 = %+v, want the new due date", msg)
	}
	c := newMilestoneForm(workdir)
	c.data.Title = "v3"
	if msg := c.createMilestoneFromForm()().(milestoneCreatedMsg); msg.Err != nil || msg.Milestone.Due != nil {
		t.Errorf("create with no due date = %+v, want a milestone with no due date", msg)
	}
	plain := pm.CreateMilestone(gitmsg.ReadWorkspace(workdir), "v4", "", pm.CreateMilestoneOptions{})
	if !plain.Success {
		t.Fatal(plain.Error.Message)
	}
	e := newMilestoneEditForm(workdir, plain.Data)
	e.data.Body = "more text"
	if msg := e.updateMilestoneFromForm()().(milestoneUpdatedMsg); msg.Err != nil {
		t.Errorf("edit of a milestone with no due date = %v, want a write", msg.Err)
	}
}

// TestSprintForm_dates refuses a sprint with no start or end and a date that is no calendar date, with a message and no write, and writes valid dates.
func TestSprintForm_dates(t *testing.T) {
	workdir := formRepo(t)
	cases := []struct{ start, end, want string }{
		{"", "", "start date is required"},
		{"2026-01-01", "", "end date is required"},
		{"1/2/2026", "2026-01-14", "invalid start date"},
		{"2026-01-01", "soon", "invalid end date"},
	}
	for _, tc := range cases {
		f := newSprintForm(workdir)
		f.data.Title, f.data.Start, f.data.End = "Sprint", tc.start, tc.end
		before := pmTip(workdir)
		msg := f.createSprintFromForm()().(sprintCreatedMsg)
		if msg.Err == nil || !strings.Contains(msg.Err.Error(), tc.want) {
			t.Errorf("create %q..%q: err = %v, want %q", tc.start, tc.end, msg.Err, tc.want)
		}
		if after := pmTip(workdir); after != before {
			t.Errorf("create %q..%q wrote a commit", tc.start, tc.end)
		}
	}
	good := newSprintForm(workdir)
	good.data.Title, good.data.Start, good.data.End = "Sprint 1", "2026-01-01", "2026-01-14"
	created := good.createSprintFromForm()().(sprintCreatedMsg)
	if created.Err != nil || created.Sprint.Start.Format(time.DateOnly) != "2026-01-01" || created.Sprint.End.Format(time.DateOnly) != "2026-01-14" {
		t.Fatalf("create with valid dates = %+v, want the dates", created)
	}
	for _, tc := range []struct{ start, end, want string }{
		{"", "2026-01-14", "start date is required"},
		{"2026-01-01", "", "end date is required"},
		{"2026-13-01", "2026-01-14", "invalid start date"},
	} {
		f := newSprintEditForm(workdir, created.Sprint)
		f.data.Start, f.data.End = tc.start, tc.end
		before := pmTip(workdir)
		msg := f.updateSprintFromForm()().(sprintUpdatedMsg)
		if msg.Err == nil || !strings.Contains(msg.Err.Error(), tc.want) {
			t.Errorf("edit %q..%q: err = %v, want %q", tc.start, tc.end, msg.Err, tc.want)
		}
		if after := pmTip(workdir); after != before {
			t.Errorf("edit %q..%q wrote a commit", tc.start, tc.end)
		}
	}
	f := newSprintEditForm(workdir, created.Sprint)
	f.data.End = "2026-01-21"
	if msg := f.updateSprintFromForm()().(sprintUpdatedMsg); msg.Err != nil || msg.Sprint.End.Format(time.DateOnly) != "2026-01-21" {
		t.Errorf("edit end 2026-01-21 = %+v, want the new end date", msg)
	}
	dateless := pm.CreateSprint(gitmsg.ReadWorkspace(workdir), "Dateless", "", pm.CreateSprintOptions{})
	if !dateless.Success {
		t.Fatal(dateless.Error.Message)
	}
	bad := newSprintEditForm(workdir, dateless.Data)
	bad.data.Start = "soon"
	before := pmTip(workdir)
	if msg := bad.updateSprintFromForm()().(sprintUpdatedMsg); msg.Err == nil || !strings.Contains(msg.Err.Error(), "invalid start date") {
		t.Errorf("edit of a sprint with no dates with start %q: err = %v, want invalid start date", "soon", msg.Err)
	}
	if after := pmTip(workdir); after != before {
		t.Error("the refused edit of a sprint with no dates wrote a commit")
	}
	renamed := newSprintEditForm(workdir, dateless.Data)
	renamed.data.Title = "Dateless renamed"
	if msg := renamed.updateSprintFromForm()().(sprintUpdatedMsg); msg.Err != nil || msg.Sprint.Subject != "Dateless renamed" || !msg.Sprint.Start.IsZero() || !msg.Sprint.End.IsZero() {
		t.Errorf("title edit of a sprint with no dates = %+v, want the new title and no dates", msg)
	}
}

// TestIssueForm_quoteInALabel gives the issue form the refusal of a label with a quote, with the field name and no write.
func TestIssueForm_quoteInALabel(t *testing.T) {
	workdir := formRepo(t)
	f := newIssueForm(workdir)
	f.data.Subject, f.data.Labels = "L", []string{`a"b`, "kind/x"}
	before := pmTip(workdir)
	msg := f.createIssueFromForm()().(issueCreatedMsg)
	if msg.Err == nil || !strings.Contains(msg.Err.Error(), "field labels has a quote or a line break") {
		t.Errorf("create with a quote in a label: err = %v, want the field name", msg.Err)
	}
	if after := pmTip(workdir); after != before {
		t.Errorf("create with a quote in a label wrote %s", after)
	}
}
