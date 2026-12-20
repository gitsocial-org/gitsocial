// version_item_message.go - Shared base and helpers for gitmsg version items.
package tuicore

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// MessageVersionItem is the shared base for gitmsg version items: it provides
// the VersionItem plumbing and the generic list entry. The extension version
// items embed it, adding a RenderDetail that reconstructs their real hero card.
type MessageVersionItem struct {
	Version   gitmsg.MessageVersion
	ShowEmail bool
	Proposal  string // the ProposalState of the version
}

// GetID returns the version's unique identifier.
func (v MessageVersionItem) GetID() string { return v.Version.ID }

// GetTimestamp returns the version's creation time.
func (v MessageVersionItem) GetTimestamp() time.Time { return v.Version.Timestamp }

// GetEditOf returns the ID of the item this version edits.
func (v MessageVersionItem) GetEditOf() string { return v.Version.EditOf }

// IsRetracted returns true if this version has been retracted.
func (v MessageVersionItem) IsRetracted() bool { return v.Version.IsRetracted }

// AuthorDisplay returns the author name, optionally with email.
func (v MessageVersionItem) AuthorDisplay(showEmail bool) string {
	name := text.WithoutBadge(v.Version.AuthorName)
	if name == "" {
		name = "Anonymous"
	}
	if showEmail && v.Version.AuthorEmail != "" {
		name += " <" + v.Version.AuthorEmail + ">"
	}
	return name
}

// Row returns the row of the version, as the load gave it.
func (v MessageVersionItem) Row() cache.RowKey {
	return cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: v.Version.RepoURL, Hash: v.Version.CommitHash}, Branch: v.Version.Branch}
}

// VersionOnItsRow gives a version with no branch the branch of the live row of the cache; a load calls it, never a render.
func VersionOnItsRow(version gitmsg.MessageVersion) gitmsg.MessageVersion {
	if version.Branch != "" {
		return version
	}
	if row, ok, err := cache.LiveRow(protocol.CommitKey{RepoURL: version.RepoURL, Hash: version.CommitHash}); err == nil && ok {
		version.Branch = row.Branch
	}
	return version
}

// ProposalState returns the proposal state that the load read.
func (v MessageVersionItem) ProposalState() string { return v.Proposal }

// IsProposal reports whether the reader marked this version as an edit of another repository.
func (v MessageVersionItem) IsProposal() bool { return v.Version.IsProposal }

// HistoryLabel returns the number and the label of the version that gitmsg.GetHistory gave.
func (v MessageVersionItem) HistoryLabel() resolve.HistoryLabel {
	return resolve.HistoryLabel{Number: v.Version.Number, Label: v.Version.Label}
}

// subject extracts the subject (first line) from the content.
func (v MessageVersionItem) subject() string {
	lines := strings.SplitN(v.Version.Content, "\n", 2)
	if len(lines) > 0 {
		return strings.TrimSpace(lines[0])
	}
	return ""
}

// RenderListEntry renders a compact list entry for this version.
func (v MessageVersionItem) RenderListEntry(number int, label string, selected bool, width int) string {
	hash := v.Version.CommitHash
	if len(hash) > 12 {
		hash = hash[:12]
	}
	header := fmt.Sprintf("%s - %s - %s - %s", VersionHeading(number, label), hash, v.AuthorDisplay(v.ShowEmail), v.Version.Timestamp.Format("2006-01-02 15:04:05"))
	var b strings.Builder
	if selected {
		b.WriteString(Highlight.Render("▶ " + header))
	} else {
		b.WriteString("  " + header)
	}
	b.WriteString(RenderProposalTag(v.Proposal, v.Version.RepoURL))
	b.WriteString("\n")
	if v.Version.IsRetracted {
		b.WriteString(Dim.Render("    [deleted]"))
	} else {
		subject := v.subject()
		subject = TruncateToWidth(subject, 80)
		b.WriteString("    " + subject)
	}
	b.WriteString("\n")
	return b.String()
}

// RenderVersionBanner renders the version-mode banner lines shared by the hero
// cards: a dim "edited by <author> · <time>" ("[deleted] · " prefix when
// retracted) followed by a spacer line.
func RenderVersionBanner(selectionBar, author string, t time.Time, retracted bool) []string {
	if author == "" {
		author = "Anonymous"
	}
	banner := "edited by " + author + " · " + FormatFullTime(t)
	if retracted {
		banner = "[deleted] · " + banner
	}
	return []string{selectionBar + Dim.Render(banner), selectionBar}
}

// LoadMessageHistory fetches the gitmsg edit history for ctx.Ref, defaulting the
// branch to extBranch's data branch, and wraps each version via wrap. Shared by
// the PM and release history loaders, which differ only in that wrapping.
func LoadMessageHistory(ctx HistoryLoadContext, extBranch string, wrap func(MessageVersionItem) VersionItem) ([]VersionItem, error) {
	parsed := protocol.ParseRef(ctx.Ref)
	if parsed.Value == "" {
		return nil, fmt.Errorf("invalid ref: %s", ctx.Ref)
	}
	branch := parsed.Branch
	if branch == "" {
		branch = gitmsg.GetExtBranch(ctx.Workspace.Dir, extBranch)
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, branch)
	versions, err := gitmsg.GetHistory(ref, ctx.Workspace.RepoURL)
	if err != nil {
		return nil, err
	}
	items := make([]VersionItem, len(versions))
	for i, version := range versions {
		items[i] = wrap(MessageVersionItem{
			Version:   VersionOnItsRow(version),
			ShowEmail: ctx.ShowEmail,
			Proposal:  ProposalState(ctx.Owned, ctx.Workspace.RepoURL, protocol.CommitKey{RepoURL: version.RepoURL, Hash: version.CommitHash}),
		})
	}
	return items, nil
}
