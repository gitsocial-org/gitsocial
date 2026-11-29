// view_milestones_test.go - The milestone list of the workspace reads the repository of the value
package tuipm

import (
	"os"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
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
	for _, dir := range []string{workdir, other} {
		if res := pm.CreateMilestone(gitmsg.ReadWorkspace(dir), "v1 of "+dir, "", pm.CreateMilestoneOptions{}); !res.Success {
			t.Fatalf("CreateMilestone(%s) = %+v", dir, res.Error)
		}
	}
	msg, ok := newMilestonesView(workdir).loadMilestones()().(milestonesLoadedMsg)
	if !ok || msg.Err != nil || len(msg.Milestones) != 1 || msg.Milestones[0].Title != "v1 of "+workdir {
		t.Errorf("load = %+v, want the milestone of the workspace alone", msg)
	}
}
