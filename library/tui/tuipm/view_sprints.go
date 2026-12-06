// view_sprints.go - Sprints list view for PM
package tuipm

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// sprintsView displays a list of sprints.
type sprintsView struct{ *tuicore.PagedList }

// newSprintsView creates a new sprints view.
func newSprintsView(workdir string) *sprintsView {
	return &sprintsView{tuicore.NewPagedList(tuicore.PagedListSpec{
		Context:   tuicore.PMSprints,
		Path:      "/pm/sprints",
		Glyph:     protocol.TypeGlyph("sprint", ""),
		Noun:      "Sprints",
		OpenWord:  "Active",
		EmptyOpen: "No active/planned sprints",
		EmptyAll:  "No sprints",
		Card:      pmListCard,
		Load:      func(q tuicore.PagedQuery) tuicore.PagedPage { return loadSprints(workdir, q) },
		Open:      tuicore.LocPMSprintDetail,
		Keys:      pmListKeys(tuicore.LocPMNewSprint),
	})}
}

// Update loads the list from the top after a new sprint, and gives each other message to the list.
func (v *sprintsView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	if created, ok := msg.(sprintCreatedMsg); ok {
		if created.Err != nil {
			return nil
		}
		return v.LoadFromTop()
	}
	return v.PagedList.Update(msg, state)
}

// loadSprints reads a page of the sprints of the route that are planned or active, or in each state for "show all".
func loadSprints(workdir string, q tuicore.PagedQuery) tuicore.PagedPage {
	ws := gitmsg.ReadWorkspace(workdir)
	repoURL, branch := pmListScope(ws, q.Route)
	var states []string
	if !q.ShowAll {
		states = []string{string(pm.SprintStatePlanned), string(pm.SprintStateActive)}
	}
	result := pm.GetSprints(repoURL, branch, states, q.Cursor, q.Limit+1)
	if !result.Success {
		return tuicore.PagedPage{Err: fmt.Errorf("%s", result.Error.Text())}
	}
	sprints, hasMore := tuicore.TrimPage(result.Data, q.Limit)
	unpushed, _ := git.GetUnpushedCommits(workdir, branch)
	for i := range sprints {
		_, sprints[i].IsUnpushed = unpushed[protocol.ParseRef(sprints[i].ID).Value]
	}
	page := tuicore.PagedPage{Rows: make([]tuicore.PagedRow, len(sprints)), HasMore: hasMore}
	for i, item := range sprintsToItems(sprints, ws.Email, q.ShowEmail, ws.RepoURL) {
		page.Rows[i] = tuicore.PagedRow{Item: item, Texts: []string{sprints[i].Title}, Mine: isAuthorMine(sprints[i].Author.Email, ws.Email)}
	}
	if len(sprints) > 0 {
		page.Cursor = pm.SprintCursor(sprints[len(sprints)-1])
	}
	if q.Cursor == "" {
		page.Total, _ = pm.GetPMItemsCount(ws, pm.PMQuery{Types: []string{string(pm.ItemTypeSprint)}, States: states, RepoURL: repoURL, Branch: branch})
	}
	return page
}
