// view_sprint_days_test.go - The days left of a sprint count from the time of the load, not the clock of the render
package tuipm

import (
	"regexp"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSprintDetail_daysLeftAtTheTimeOfTheLoad loads an active sprint at a fixed time and finds the days left of that time.
func TestSprintDetail_daysLeftAtTheTimeOfTheLoad(t *testing.T) {
	now := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocPMSprintDetail("#commit:abcdef123456"))}
	v := newSprintDetailView("")
	v.SetSize(100, 40)
	v.Update(sprintDetailLoadedMsg{Workspace: gitmsg.Workspace{Now: now}, Sprint: pm.Sprint{ItemHead: resolve.ItemHead{ID: "#commit:abcdef123456"}, Subject: "Sprint of the fixed time", State: pm.SprintStateActive, Start: now.AddDate(0, 0, -2), End: now.AddDate(0, 0, 5)}}, state)
	out := regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(v.sectionList.View(), "")
	if !regexp.MustCompile(`Days left\s+5\b`).MatchString(out) {
		t.Errorf("the card of a sprint that ends 5 days after the load:\n%s", out)
	}
}
