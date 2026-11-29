// view_detail_close_test.go - Tests for the close of a milestone and the completion of a sprint from the detail views
package tuipm

import (
	"os"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// firstOfSequence runs the first command of a tea.Sequence and returns its message.
func firstOfSequence(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	steps := reflect.ValueOf(cmd())
	if steps.Kind() != reflect.Slice || steps.Len() == 0 {
		t.Fatalf("command gives %T, want a sequence", steps.Interface())
	}
	return steps.Index(0).Interface().(tea.Cmd)()
}

// TestDetailViews_closeWritesToTheWorkdirOfTheView checks that the close of a milestone and the completion of a sprint write to the pm branch of the workdir of the view, with the process directory in a different repository.
func TestDetailViews_closeWritesToTheWorkdirOfTheView(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir, other := testutil.CopyRepo(t, template), testutil.CopyRepo(t, template)
	for _, dir := range []string{workdir, other} {
		if _, err := git.ExecGit(dir, []string{"remote", "add", "origin", "https://example.com/team/app.git"}); err != nil {
			t.Fatalf("git remote add: %v", err)
		}
	}
	testutil.OpenTempCache(t, "")
	milestone := pm.CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1", "", pm.CreateMilestoneOptions{})
	sprint := pm.CreateSprint(gitmsg.ReadWorkspace(workdir), "Sprint 1", "", pm.CreateSprintOptions{Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)})
	if !milestone.Success || !sprint.Success {
		t.Fatalf("CreateMilestone() = %+v, CreateSprint() = %+v", milestone.Error, sprint.Error)
	}
	before, err := git.CountCommits(workdir, pm.PMBranch, "")
	if err != nil {
		t.Fatalf("CountCommits() error = %v", err)
	}
	t.Chdir(other)
	mv := newMilestoneDetailView(workdir)
	mv.milestone = &milestone.Data
	if msg, ok := firstOfSequence(t, mv.closeMilestone(false)).(milestoneClosedMsg); !ok || msg.Err != nil {
		t.Errorf("close of the milestone = %+v, want no error", msg)
	}
	sv := newSprintDetailView(workdir)
	sv.sprint = &sprint.Data
	if msg, ok := firstOfSequence(t, sv.completeSprint(false)).(sprintCompletedMsg); !ok || msg.Err != nil {
		t.Errorf("completion of the sprint = %+v, want no error", msg)
	}
	if after, err := git.CountCommits(workdir, pm.PMBranch, ""); err != nil || after != before+2 {
		t.Errorf("commits on %s of the workdir = %d (%v), want %d", pm.PMBranch, after, err, before+2)
	}
	if tip, err := git.ReadRef(other, pm.PMBranch); err == nil {
		t.Errorf("the process directory has %s at %s, want no branch", pm.PMBranch, tip)
	}
}
