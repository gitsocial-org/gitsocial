// retract_test.go - The retract key of the pm and release detail views
package test

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestDetailViews_retractOnlyOwnItems checks that the issue, milestone, sprint and release detail views offer X and its prompt for an item of the workspace, and neither for an item of a registered fork.
func TestDetailViews_retractOnlyOwnItems(t *testing.T) {
	f := SetupFixture(t)
	fork := gitmsg.ReadWorkspace(f.ForkDir)
	issue := pm.CreateIssue(fork, "Fork issue to keep", "", pm.CreateIssueOptions{})
	milestone := pm.CreateMilestone(fork, "Fork milestone to keep", "", pm.CreateMilestoneOptions{})
	sprint := pm.CreateSprint(fork, "Fork sprint to keep", "", pm.CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	rel := release.CreateRelease(fork, "Fork release to keep", "", release.CreateReleaseOptions{Tag: "v77.0.0", Version: "77.0.0"})
	if !issue.Success || !milestone.Success || !sprint.Success || !rel.Success {
		t.Fatalf("create on the fork: %+v %+v %+v %+v", issue.Error, milestone.Error, sprint.Error, rel.Error)
	}
	if err := client.SyncWorkspace(gitmsg.ReadWorkspace(f.ForkDir)); err != nil {
		t.Fatalf("sync the fork: %v", err)
	}
	h := New(t, f.Workdir, f.CacheDir)
	cases := []struct {
		kind      string
		own, fork tuicore.Location
		forkText  string
	}{
		{"issue", tuicore.LocPMIssueDetail(f.IssueID), tuicore.LocPMIssueDetail(issue.Data.ID), "Fork issue to keep"},
		{"milestone", tuicore.LocPMMilestoneDetail(f.MilestoneID), tuicore.LocPMMilestoneDetail(milestone.Data.ID), "Fork milestone to keep"},
		{"sprint", tuicore.LocPMSprintDetail(f.SprintID), tuicore.LocPMSprintDetail(sprint.Data.ID), "Fork sprint to keep"},
		{"release", tuicore.LocReleaseDetail(f.ReleaseID), tuicore.LocReleaseDetail(rel.Data.ID), "Fork release to keep"},
	}
	for _, c := range cases {
		prompt := "Retract this " + c.kind + "? [y/n]"
		assertRendersItem(t, h, c.own, "X:retract")
		h.SendKey("X")
		assertContains(t, rendered(h), prompt)
		h.SendKey("n")
		assertRendersItem(t, h, c.fork, c.forkText)
		if out := rendered(h); strings.Contains(out, "X:retract") {
			t.Errorf("the footer of a fork %s offers X:retract", c.kind)
		}
		h.SendKey("X")
		if out := rendered(h); strings.Contains(out, prompt) {
			t.Errorf("X on a fork %s starts the prompt", c.kind)
		}
	}
}
