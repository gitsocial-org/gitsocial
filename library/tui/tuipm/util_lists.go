// util_lists.go - The scope, the keys and the "mine" rule that the pm lists share
package tuipm

import (
	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// pmListCard is the card of a row of a pm list.
var pmListCard = tuicore.CardOptions{MaxLines: 1, ShowStats: true, Separator: true}

// pmListScope gives the repository and the branch of the route, else those of the workspace.
func pmListScope(ws gitmsg.Workspace, route tuicore.Location) (protocol.RepoID, string) {
	if url := route.RepoParam("url"); url != "" {
		return url, route.Param("branch")
	}
	return ws.RepoURL, pm.PMBranch
}

// isRemoteRoute reports whether the route names a repository other than the workspace.
func isRemoteRoute(route tuicore.Location) bool {
	return route.Param("url") != ""
}

// isAuthorMine reports whether an author is the user; with no email of the user each row is mine.
func isAuthorMine(author, user string) bool {
	return user == "" || resolve.SamePerson(author, user)
}

// pmListKeys are the keys of a pm list: n opens the form of a new item, off for another repository.
func pmListKeys(newItem tuicore.Location) []tuicore.PagedKey {
	return []tuicore.PagedKey{
		{Key: "n", Label: "new", Action: tuicore.OpenAction(newItem), Hidden: isRemoteRoute},
		{Key: "F", Label: "filter", Action: (*tuicore.PagedList).ToggleAll},
		{Key: "m", Label: "mine", Action: (*tuicore.PagedList).ToggleMine},
		{Key: "r", Label: "refresh", Action: func(l *tuicore.PagedList) tea.Cmd { return l.Refresh(nil) }},
		{Key: "/", Label: "search", Action: (*tuicore.PagedList).OpenSearch},
		{Key: "p", Label: "push", Handler: tuicore.PushHandler},
	}
}
