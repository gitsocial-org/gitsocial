// view_prs.go - Pull request list view
package tuireview

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// prsView displays a list of pull requests.
type prsView struct{ *tuicore.PagedList }

// newPRsView creates a new pull requests view.
func newPRsView(workdir string) *prsView {
	return &prsView{tuicore.NewPagedList(tuicore.PagedListSpec{
		Context:   tuicore.ReviewPRs,
		Path:      "/review/prs",
		Glyph:     protocol.TypeGlyph("pull-request", ""),
		Noun:      "Pull Requests",
		OpenWord:  "Open",
		EmptyOpen: "No open pull requests",
		EmptyAll:  "No pull requests",
		Card:      tuicore.CardOptions{MaxLines: 2, Separator: true},
		Load:      func(q tuicore.PagedQuery) tuicore.PagedPage { return loadPRs(workdir, q) },
		Open:      tuicore.LocReviewPRDetail,
		Keys: []tuicore.PagedKey{
			{Key: "n", Label: "new", Action: tuicore.OpenAction(tuicore.LocReviewNewPR)},
			{Key: "F", Label: "filter", Action: (*tuicore.PagedList).ToggleAll},
			{Key: "m", Label: "mine", Action: (*tuicore.PagedList).ToggleMine},
			{Key: "K", Label: "forks", Action: tuicore.OpenAction(tuicore.LocForks)},
			{Key: "r", Label: "refresh", Action: (*tuicore.PagedList).Reload},
			{Key: "/", Label: "search", Action: (*tuicore.PagedList).OpenSearch},
			{Key: "p", Label: "push", Handler: tuicore.PushHandler},
		},
	})}
}

// prStates returns the states of the list: open, or each state for "show all".
func prStates(showAll bool) []string {
	if showAll {
		return []string{"open", "merged", "closed"}
	}
	return []string{"open"}
}

// loadPRs reads a page of the pull requests of the workspace and its forks, with their review summaries and unpushed heads.
func loadPRs(workdir string, q tuicore.PagedQuery) tuicore.PagedPage {
	ws := gitmsg.ReadWorkspace(workdir)
	states := prStates(q.ShowAll)
	res := review.GetPullRequestsWithForks(ws, review.ReviewBranch, states, q.Cursor, q.Limit+1)
	if !res.Success {
		return tuicore.PagedPage{Err: fmt.Errorf("%s", res.Error.Text())}
	}
	prs, hasMore := tuicore.TrimPage(res.Data, q.Limit)
	keys := make([]review.PRKey, len(prs))
	commits := make([]protocol.CommitKey, len(prs))
	for i, pr := range prs {
		commits[i] = protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.RefHash(pr.ID)}
		keys[i] = review.PRKey{CommitKey: commits[i], Reviewers: pr.Reviewers}
	}
	summaries := review.GetBatchReviewSummaries(ws, keys)
	for i := range prs {
		if s, ok := summaries[protocol.RefHash(prs[i].ID)]; ok {
			prs[i].ReviewSummary = s
		}
	}
	unpushed := review.UnpushedHeads(ws, prs)
	marks := identity.VerifiedItemBatch(commits)
	page := tuicore.PagedPage{Rows: make([]tuicore.PagedRow, len(prs)), HasMore: hasMore}
	for i, pr := range prs {
		item := tuicore.NewItem(pr.ID, "review", "pull-request", pr.Timestamp, prItemData{PR: pr, ShowEmail: q.ShowEmail, UserEmail: ws.Email, WorkspaceURL: ws.RepoURL, HeadUnpushed: unpushed[pr.ID]})
		item.VerifiedEmail, item.EditorVerifiedEmail = marks[commits[i]].Author, marks[commits[i]].Editor
		if pr.Adopter != nil {
			item.AdopterName, item.AdopterVerifiedEmail = tuicore.NameWithEmail(pr.Adopter.Name, pr.Adopter.Email, q.ShowEmail), marks[commits[i]].Adopter
		}
		page.Rows[i] = tuicore.PagedRow{Item: item, Texts: []string{pr.Subject}, Mine: ws.Email == "" || resolve.SamePerson(pr.Author.Email, ws.Email)}
	}
	if len(prs) > 0 {
		last := prs[len(prs)-1]
		page.Cursor = cache.PageCursor(last.Timestamp, protocol.RefHash(last.ID))
	}
	if q.Cursor == "" {
		page.Total = review.CountPRsWithForks(ws, review.ReviewBranch, states)
	}
	return page
}
