// view_pr_history.go - Version history view for pull requests.
package tuireview

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuiproposal"
)

// prVersionItem wraps review.PRVersion to implement tuicore.VersionItem.
type prVersionItem struct {
	Version   review.PRVersion
	ShowEmail bool
	Proposal  string               // the ProposalState of the version
	History   resolve.HistoryLabel // the number and the label of the picker, from the newest row
}

// GetID returns the version's commit ref, matching the IDs the history-diff
// loader emits via gitmsg.GetHistory so the diff route resolves the pair.
func (v prVersionItem) GetID() string {
	return protocol.CreateRef(protocol.RefTypeCommit, v.Version.CommitHash, v.Version.RepoURL, v.Version.Branch)
}

// GetTimestamp returns the version's creation time.
func (v prVersionItem) GetTimestamp() time.Time { return v.Version.Timestamp }

// GetEditOf returns empty since PRVersions are a flat list.
func (v prVersionItem) GetEditOf() string { return "" }

// IsRetracted returns true if this version has been retracted.
func (v prVersionItem) IsRetracted() bool { return v.Version.IsRetracted }

// AuthorDisplay returns the author name, optionally with email.
func (v prVersionItem) AuthorDisplay(showEmail bool) string {
	name := v.Version.AuthorName
	if name == "" {
		name = "Anonymous"
	}
	if showEmail && v.Version.AuthorEmail != "" {
		name += " <" + v.Version.AuthorEmail + ">"
	}
	return name
}

// Row returns the row of the version that review.GetPRVersions read, or the live row of the cache for a version with no branch.
func (v prVersionItem) Row() cache.RowKey {
	key := protocol.CommitKey{RepoURL: v.Version.RepoURL, Hash: v.Version.CommitHash}
	if v.Version.Branch == "" {
		if row, ok, err := cache.LiveRow(key); err == nil && ok {
			return row
		}
	}
	return cache.RowKey{CommitKey: key, Branch: v.Version.Branch}
}

// ProposalState returns the proposal state that the load read.
func (v prVersionItem) ProposalState() string { return v.Proposal }

// IsProposal reports whether the reader marked this version as an edit of another repository.
func (v prVersionItem) IsProposal() bool { return v.Version.IsProposal }

// HistoryLabel returns the number and the label that loadPRHistory gave the row.
func (v prVersionItem) HistoryLabel() resolve.HistoryLabel { return v.History }

// RenderListEntry renders a compact table row for this version, with the number that review pr diff takes.
func (v prVersionItem) RenderListEntry(_ int, label string, selected bool, width int) string {
	baseTip := v.Version.BaseTip
	if baseTip == "" {
		baseTip = "—"
	}
	headTip := v.Version.HeadTip
	if headTip == "" {
		headTip = "—"
	}
	stateStr := ""
	if state := resolve.ItemState(string(v.Version.State)); state != string(review.PRStateOpen) {
		stateStr = "  " + state
	}
	heading := fmt.Sprintf("#%d  %s", v.Version.Number, label)
	if v.Version.IsProposal {
		heading = fmt.Sprintf("Proposal #%d", v.Version.Number)
	}
	header := fmt.Sprintf("%s  %s  %s  %s  %s%s",
		heading, baseTip, headTip, v.AuthorDisplay(v.ShowEmail),
		v.Version.Timestamp.Format("2006-01-02 15:04"), stateStr)
	var b strings.Builder
	if selected {
		b.WriteString(tuicore.Highlight.Render("▶ " + header))
	} else {
		b.WriteString("  " + header)
	}
	b.WriteString(tuicore.RenderProposalTag(v.Proposal, v.Version.RepoURL))
	b.WriteString("\n")
	if v.Version.IsRetracted {
		b.WriteString(tuicore.Dim.Render("    [deleted]"))
		b.WriteString("\n")
	}
	return b.String()
}

// reconstruct rebuilds the pull request at this version from its header fields.
func (v prVersionItem) reconstruct() *review.PullRequest {
	msg := &protocol.Message{Header: protocol.Header{Ext: "review", Fields: v.Version.Fields}}
	item := review.MessageToReviewItem(msg, v.Row())
	item.AuthorName = v.Version.AuthorName
	item.AuthorEmail = v.Version.AuthorEmail
	item.Timestamp = v.Version.Timestamp
	item.IsRetracted = v.Version.IsRetracted
	pr := review.ReviewItemToPullRequest(item)
	// Versions carry their subject/body pre-split; ReviewItemToPullRequest reads
	// them from an (empty) Content, so restore them from the version directly.
	pr.Subject = v.Version.Subject
	pr.Body = v.Version.Body
	// MessageToReviewItem doesn't carry labels, so restore them from the version header.
	pr.Labels = text.SplitCSV(v.Version.Fields["labels"])
	return &pr
}

// RenderDetail renders this version through the real PR hero card in version mode.
func (v prVersionItem) RenderDetail(width int) string {
	lines := renderPRCard(v.reconstruct(), width, false, "", nil, prCardOptions{
		version:       true,
		versionAuthor: v.AuthorDisplay(v.ShowEmail),
		versionTime:   v.Version.Timestamp,
	})
	return strings.Join(lines, "\n")
}

// loadPRHistory fetches and wraps a PR's version history. GetPRVersions returns
// ASC (oldest first), but the picker's labels and diff navigation assume DESC
// (newest first) like every other history view, so the newest goes to index 0.
func loadPRHistory(ctx tuicore.HistoryLoadContext) ([]tuicore.VersionItem, error) {
	res := review.GetPRVersions(ctx.Workspace, ctx.Ref)
	if !res.Success {
		return nil, fmt.Errorf("%s", res.Error.Text())
	}
	proposal := make([]bool, len(res.Data))
	for i, version := range res.Data {
		proposal[len(res.Data)-1-i] = version.IsProposal
	}
	labels := resolve.HistoryLabels(proposal, true)
	items := make([]tuicore.VersionItem, len(res.Data))
	for i, version := range res.Data {
		items[len(res.Data)-1-i] = prVersionItem{
			Version:   version,
			ShowEmail: ctx.ShowEmail,
			Proposal:  tuicore.ProposalState(ctx.Owned, ctx.Workspace.RepoURL, protocol.CommitKey{RepoURL: version.RepoURL, Hash: version.CommitHash}),
			History:   labels[len(res.Data)-1-i],
		}
	}
	return items, nil
}

// newPRHistoryView creates the version-history view for a pull request.
func newPRHistoryView(workdir string) *tuicore.HistoryView {
	return tuicore.NewHistoryView(workdir, tuicore.HistoryConfig{
		ParamName:  "prID",
		Context:    tuicore.ReviewPRHistory,
		TitleLabel: "Version History",
		Load:       loadPRHistory,
		DiffLoc:    tuicore.LocReviewPRHistoryDiff,
		Detail:     tuicore.LocReviewPRDetail,
		Accept:     tuiproposal.Accept,
		Decline:    tuiproposal.Decline,
		ExtraKeys: []tuicore.HistoryExtraKey{
			{Key: "i", Label: "interdiff", OnPress: openPRInterdiff},
			{Key: "p", Label: "push", Handler: pushPRHandler},
		},
	})
}

// openPRInterdiff navigates to the existing PR range-diff (interdiff) view.
func openPRInterdiff(_ *tuicore.HistoryView, state *tuicore.State) tea.Cmd {
	prID := state.Router.Location().Param("prID")
	return func() tea.Msg {
		return tuicore.NavigateMsg{Location: tuicore.LocReviewInterdiff(prID), Action: tuicore.NavPush}
	}
}

// pushPRHandler triggers a workspace push from the history footer.
func pushPRHandler(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
	if ctx.StartPush == nil {
		return false, nil
	}
	return true, ctx.StartPush()
}
