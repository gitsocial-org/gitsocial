// form_subject_test.go - A subject of only space characters that a pm form passes gets the refusal of the library
package tuipm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// TestPMForms_spaceSubjectGetsTheLibraryRefusal: the field checks of the issue, milestone and sprint forms pass a subject of spaces, and the write shows the error of the library and writes nothing.
func TestPMForms_spaceSubjectGetsTheLibraryRefusal(t *testing.T) {
	workdir := formRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	issue := pm.CreateIssue(ws, "An issue", "", pm.CreateIssueOptions{})
	milestone := pm.CreateMilestone(ws, "A milestone", "", pm.CreateMilestoneOptions{})
	sprint := pm.CreateSprint(ws, "A sprint", "", pm.CreateSprintOptions{Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatal(issue.Error, milestone.Error, sprint.Error)
	}
	writes := []struct {
		name, want string
		write      func() error
	}{
		{"create issue", "issue subject cannot be empty", func() error {
			f := newIssueForm(workdir)
			f.data.Subject = "  "
			return f.createIssueFromForm()().(issueCreatedMsg).Err
		}},
		{"edit issue", "issue subject cannot be empty", func() error {
			f := newIssueEditForm(workdir, issue.Data)
			f.data.Subject = " "
			return f.updateIssueFromForm()().(issueUpdatedMsg).Err
		}},
		{"create milestone", "milestone title cannot be empty", func() error {
			f := newMilestoneForm(workdir)
			f.data.Title = " "
			return f.createMilestoneFromForm()().(milestoneCreatedMsg).Err
		}},
		{"edit milestone", "milestone title cannot be empty", func() error {
			f := newMilestoneEditForm(workdir, milestone.Data)
			f.data.Title = "  "
			return f.updateMilestoneFromForm()().(milestoneUpdatedMsg).Err
		}},
		{"create sprint", "sprint title cannot be empty", func() error {
			f := newSprintForm(workdir)
			f.data.Title, f.data.Start, f.data.End = "\t", "2026-01-01", "2026-01-14"
			return f.createSprintFromForm()().(sprintCreatedMsg).Err
		}},
		{"edit sprint", "sprint title cannot be empty", func() error {
			f := newSprintEditForm(workdir, sprint.Data)
			f.data.Title = " "
			return f.updateSprintFromForm()().(sprintUpdatedMsg).Err
		}},
	}
	for _, w := range writes {
		before := pmTip(workdir)
		if err := w.write(); err == nil || err.Error() != w.want {
			t.Errorf("%s: err = %v, want %q", w.name, err, w.want)
		}
		if after := pmTip(workdir); after != before {
			t.Errorf("%s wrote a commit", w.name)
		}
	}
}
