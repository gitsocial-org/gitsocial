// view_milestones.go - Milestones list view for PM
package tuipm

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// milestonesView displays a list of milestones.
type milestonesView struct{ *tuicore.PagedList }

// newMilestonesView creates a new milestones view.
func newMilestonesView(workdir string) *milestonesView {
	return &milestonesView{tuicore.NewPagedList(tuicore.PagedListSpec{
		Context:   tuicore.PMMilestones,
		Path:      "/pm/milestones",
		Glyph:     protocol.TypeGlyph("milestone", ""),
		Noun:      "Milestones",
		OpenWord:  "Open",
		EmptyOpen: "No open milestones",
		EmptyAll:  "No milestones",
		Card:      pmListCard,
		Load:      func(q tuicore.PagedQuery) tuicore.PagedPage { return loadMilestones(workdir, q) },
		Open:      tuicore.LocPMMilestoneDetail,
		Keys:      pmListKeys(tuicore.LocPMNewMilestone),
	})}
}

// milestoneCreatedMsg signals that a milestone was created.
type milestoneCreatedMsg struct {
	Milestone pm.Milestone
	Err       error
}

// Update loads the list from the top after a new milestone, and gives each other message to the list.
func (v *milestonesView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	if created, ok := msg.(milestoneCreatedMsg); ok {
		if created.Err != nil {
			return nil
		}
		return v.LoadFromTop()
	}
	return v.PagedList.Update(msg, state)
}

// loadMilestones reads a page of the milestones of the route in the open states, or in each state for "show all".
func loadMilestones(workdir string, q tuicore.PagedQuery) tuicore.PagedPage {
	ws := gitmsg.ReadWorkspace(workdir)
	repoURL, branch := pmListScope(ws, q.Route)
	var states []string
	if !q.ShowAll {
		states = []string{string(pm.StateOpen)}
	}
	result := pm.GetMilestones(repoURL, branch, states, q.Cursor, q.Limit+1)
	if !result.Success {
		return tuicore.PagedPage{Err: fmt.Errorf("%s", result.Error.Text())}
	}
	milestones, hasMore := tuicore.TrimPage(result.Data, q.Limit)
	unpushed, _ := git.GetUnpushedCommits(workdir, branch)
	for i := range milestones {
		_, milestones[i].IsUnpushed = unpushed[protocol.ParseRef(milestones[i].ID).Value]
	}
	page := tuicore.PagedPage{Rows: make([]tuicore.PagedRow, len(milestones)), HasMore: hasMore}
	for i, item := range milestonesToItems(milestones, ws.Email, q.ShowEmail, ws.RepoURL) {
		page.Rows[i] = tuicore.PagedRow{Item: item, Texts: []string{milestones[i].Title}, Mine: isAuthorMine(milestones[i].Author.Email, ws.Email)}
	}
	if len(milestones) > 0 {
		last := milestones[len(milestones)-1]
		page.Cursor = cache.PageCursor(last.Timestamp, protocol.RefHash(last.ID))
	}
	if q.Cursor == "" {
		page.Total, _ = pm.GetPMItemsCount(ws, pm.PMQuery{Types: []string{string(pm.ItemTypeMilestone)}, States: states, RepoURL: repoURL, Branch: branch})
	}
	return page
}
