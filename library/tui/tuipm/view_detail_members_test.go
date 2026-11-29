// view_detail_members_test.go - Tests for the members of the milestone and sprint detail views
package tuipm

import (
	"os"
	"testing"
	"time"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestMain initializes the bubblezone global manager the section list requires.
func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// TestDetailViews_listCanceledMember checks that the milestone detail and the sprint detail list a member in state canceled.
func TestDetailViews_listCanceledMember(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	testutil.OpenTempCache(t, "")
	milestone := pm.CreateMilestone(gitmsg.ReadWorkspace(workdir), "v1", "", pm.CreateMilestoneOptions{})
	sprint := pm.CreateSprint(gitmsg.ReadWorkspace(workdir), "Sprint 1", "", pm.CreateSprintOptions{Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)})
	if !milestone.Success || !sprint.Success {
		t.Fatalf("CreateMilestone() = %+v, CreateSprint() = %+v", milestone.Error, sprint.Error)
	}
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(workdir), "Dropped work", "", pm.CreateIssueOptions{Milestone: milestone.Data.ID, Sprint: sprint.Data.ID})
	if !issue.Success {
		t.Fatalf("CreateIssue() failed: %s", issue.Error.Message)
	}
	canceled := pm.StateCancelled
	if updated := pm.UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, pm.UpdateIssueOptions{State: &canceled}); !updated.Success {
		t.Fatalf("UpdateIssue() failed: %s", updated.Error.Message)
	}
	mv := newMilestoneDetailView(workdir)
	mv.milestoneID = milestone.Data.ID
	if msg, ok := mv.loadMilestone()().(milestoneDetailLoadedMsg); !ok || msg.Err != nil || len(msg.Issues) != 1 {
		t.Errorf("milestone detail members = %+v, want the canceled issue", msg)
	}
	sv := newSprintDetailView(workdir)
	sv.sprintID = sprint.Data.ID
	if msg, ok := sv.loadSprint()().(sprintDetailLoadedMsg); !ok || msg.Err != nil || len(msg.Issues) != 1 {
		t.Errorf("sprint detail members = %+v, want the canceled issue", msg)
	}
}
