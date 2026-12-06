// view_issues.go - Issues list view for PM
package tuipm

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// issuesView displays a list of issues.
type issuesView struct{ *tuicore.PagedList }

// newIssuesView creates a new issues view.
func newIssuesView(workdir string) *issuesView {
	keys := slices.Insert(pmListKeys(tuicore.LocPMNewIssue), 3, tuicore.PagedKey{Key: "K", Label: "forks", Action: tuicore.OpenAction(tuicore.LocForks)})
	return &issuesView{tuicore.NewPagedList(tuicore.PagedListSpec{
		Context:   tuicore.PMIssues,
		Path:      "/pm/issues",
		Glyph:     protocol.TypeGlyph("issue", ""),
		Noun:      "Issues",
		OpenWord:  "Open",
		EmptyOpen: "No open issues",
		EmptyAll:  "No issues",
		Card:      pmListCard,
		Load:      func(q tuicore.PagedQuery) tuicore.PagedPage { return loadIssues(workdir, q) },
		Open:      tuicore.LocPMIssueDetail,
		Keys:      keys,
	})}
}

// Update loads the list from the top after a new issue, and gives each other message to the list.
func (v *issuesView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	if created, ok := msg.(issueCreatedMsg); ok {
		if created.Err != nil {
			return nil
		}
		return v.LoadFromTop()
	}
	return v.PagedList.Update(msg, state)
}

// issuesScope is the workspace with its forks, or the repository of the route with no fork when the route names one.
func issuesScope(ws gitmsg.Workspace, route tuicore.Location) gitmsg.Workspace {
	if url := route.RepoParam("url"); url != "" {
		ws.RepoURL, ws.Forks = url, nil
	}
	return ws
}

// issueStates is the state filter of the list: open, or no filter for "show all", as pm issue list --state all.
func issueStates(showAll bool) []string {
	if showAll {
		return nil
	}
	return []string{"open"}
}

// isAssignedToMe reports whether the user is an assignee of an issue; with no email of the user each issue is mine.
func isAssignedToMe(issue pm.Issue, user string) bool {
	return user == "" || resolve.HasPerson(issue.Assignees, user)
}

// loadIssues reads a page of the issues of the workspace and its forks, or of the repository of the route, with the names of the contributors.
func loadIssues(workdir string, q tuicore.PagedQuery) tuicore.PagedPage {
	ws := gitmsg.ReadWorkspace(workdir)
	scope := issuesScope(ws, q.Route)
	_, branch := pmListScope(ws, q.Route)
	states := issueStates(q.ShowAll)
	result := pm.GetIssuesWithForks(scope, states, q.Cursor, q.Limit+1)
	if !result.Success {
		return tuicore.PagedPage{Err: fmt.Errorf("%s", result.Error.Text())}
	}
	issues, hasMore := tuicore.TrimPage(result.Data, q.Limit)
	unpushed, _ := git.GetUnpushedCommits(workdir, branch)
	for i := range issues {
		_, issues[i].IsUnpushed = unpushed[protocol.ParseRef(issues[i].ID).Value]
	}
	page := tuicore.PagedPage{Rows: make([]tuicore.PagedRow, len(issues)), HasMore: hasMore}
	for i, item := range issuesToItems(issues, ws.Email, buildContributorNameMap(ws.RepoURL), q.ShowEmail) {
		page.Rows[i] = tuicore.PagedRow{Item: item, Texts: []string{issues[i].Subject}, Mine: isAssignedToMe(issues[i], ws.Email)}
	}
	if len(issues) > 0 {
		last := issues[len(issues)-1]
		page.Cursor = cache.PageCursor(last.Timestamp, protocol.RefHash(last.ID))
	}
	if q.Cursor == "" {
		page.Total = pm.CountIssuesWithForks(scope, states)
	}
	return page
}
