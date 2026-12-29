// view_releases.go - Release list view
package tuirelease

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// releasesView displays a list of releases.
type releasesView struct{ *tuicore.PagedList }

// newReleasesView creates a new releases view.
func newReleasesView(workdir string) *releasesView {
	return &releasesView{tuicore.NewPagedList(tuicore.PagedListSpec{
		Context:   tuicore.ReleaseList,
		Path:      "/release/list",
		Glyph:     protocol.TypeGlyph("release", ""),
		Noun:      "Releases",
		EmptyOpen: "No releases found",
		EmptyAll:  "No releases found",
		Card:      tuicore.CardOptions{MaxLines: 2, Separator: true},
		Load:      func(q tuicore.PagedQuery) tuicore.PagedPage { return loadReleases(workdir, q) },
		Open:      tuicore.LocReleaseDetail,
		Keys: []tuicore.PagedKey{
			{Key: "n", Label: "new", Action: tuicore.OpenAction(tuicore.LocReleaseNew)},
			{Key: "r", Label: "refresh", Action: (*tuicore.PagedList).Reload},
			{Key: "/", Label: "search", Action: (*tuicore.PagedList).OpenSearch},
			{Key: "p", Label: "push", Handler: tuicore.PushHandler},
			{Key: "L", Label: "push lfs", Handler: lfsPushHandler},
		},
	})}
}

// lfsPushHandler is the handler of the key that sends the LFS objects.
func lfsPushHandler(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
	if ctx.StartLFSPush == nil {
		return false, nil
	}
	return true, ctx.StartLFSPush()
}

// loadReleases reads a page of the releases of the workspace; the search reads the subject, the version and the tag.
func loadReleases(workdir string, q tuicore.PagedQuery) tuicore.PagedPage {
	ws := gitmsg.ReadWorkspace(workdir)
	res := release.GetReleases(ws, ws.RepoURL, release.ReleaseBranch, q.Cursor, q.Limit+1)
	if !res.Success {
		return tuicore.PagedPage{Err: fmt.Errorf("%s", res.Error.Text())}
	}
	releases, hasMore := tuicore.TrimPage(res.Data, q.Limit)
	keys := make([]protocol.CommitKey, len(releases))
	for i, rel := range releases {
		keys[i] = protocol.CommitKey{RepoURL: rel.Repository, Hash: protocol.RefHash(rel.ID)}
	}
	marks := identity.VerifiedItemBatch(keys)
	page := tuicore.PagedPage{Rows: make([]tuicore.PagedRow, len(releases)), HasMore: hasMore}
	for i, rel := range releases {
		item := tuicore.NewItem(rel.ID, "release", "release", rel.Timestamp, releaseItemData{Release: rel, ShowEmail: q.ShowEmail, UserEmail: ws.Email, WorkspaceURL: ws.RepoURL})
		item.VerifiedEmail = identity.AuthorMarkWithNoEditor(marks[keys[i]])
		page.Rows[i] = tuicore.PagedRow{Item: item, Texts: []string{rel.Subject, rel.Version, rel.Tag}}
	}
	if len(releases) > 0 {
		last := releases[len(releases)-1]
		page.Cursor = cache.PageCursor(last.Timestamp, protocol.RefHash(last.ID))
	}
	if q.Cursor == "" {
		page.Total, _ = release.CountReleases(ws.RepoURL, release.ReleaseBranch)
	}
	return page
}
