// view_milestones_test.go - The milestone list of the workspace reads the repository of the value
package tuipm

import (
	"os"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMilestonesLoad_repositoryOfTheValue checks that a load with no repository lists the milestones of the workspace only.
func TestMilestonesLoad_repositoryOfTheValue(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir, other := testutil.CopyRepo(t, template), testutil.CopyRepo(t, template)
	testutil.OpenTempCache(t, "")
	ids := map[string]string{}
	for _, dir := range []string{workdir, other} {
		res := pm.CreateMilestone(gitmsg.ReadWorkspace(dir), "v1 of "+dir, "", pm.CreateMilestoneOptions{})
		if !res.Success {
			t.Fatalf("CreateMilestone(%s) = %+v", dir, res.Error)
		}
		ids[dir] = res.Data.ID
	}
	view := newMilestonesView(workdir)
	state := newListState(view, tuicore.Location{Path: "/pm/milestones"})
	runList(view, state, view.Activate(state))
	if got := listIDs(view); len(got) != 1 || got[0] != ids[workdir] {
		t.Errorf("rows = %v, want the milestone of the workspace alone %s", got, ids[workdir])
	}
}
