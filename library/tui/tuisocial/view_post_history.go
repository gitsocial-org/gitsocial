// view_post_history.go - Edit history view showing post versions with diff display.
package tuisocial

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// postVersionItem wraps social.Post to implement tuicore.VersionItem.
type postVersionItem struct {
	Post      social.Post
	ShowEmail bool
}

// GetID returns the post's unique identifier.
func (p postVersionItem) GetID() string { return p.Post.ID }

// GetTimestamp returns the post's creation time.
func (p postVersionItem) GetTimestamp() time.Time { return p.Post.Timestamp }

// GetEditOf returns the ID of the post this version edits.
func (p postVersionItem) GetEditOf() string { return p.Post.EditOf }

// IsRetracted returns true if this version has been retracted.
func (p postVersionItem) IsRetracted() bool { return p.Post.IsRetracted }

// AuthorDisplay returns the author name, optionally with email.
func (p postVersionItem) AuthorDisplay(showEmail bool) string {
	name := text.WithoutBadge(p.Post.Author.Name)
	if name == "" {
		name = "Anonymous"
	}
	if showEmail && p.Post.Author.Email != "" {
		name += " <" + p.Post.Author.Email + ">"
	}
	return name
}

// Row returns the row of the post version that social.GetEditHistoryPosts read, or the live row of the cache for a version with no branch.
func (p postVersionItem) Row() cache.RowKey {
	key := protocol.CommitKey{RepoURL: p.Post.Repository, Hash: protocol.RefHash(p.Post.ID)}
	if p.Post.Branch == "" {
		if row, ok, err := cache.LiveRow(key); err == nil && ok {
			return row
		}
	}
	return cache.RowKey{CommitKey: key, Branch: p.Post.Branch}
}

// ProposalState returns "": a post has no proposal flow.
func (p postVersionItem) ProposalState() string { return "" }

// IsProposal reports whether the reader marked this version as an edit of another repository.
func (p postVersionItem) IsProposal() bool { return p.Post.IsProposal }

// HistoryLabel returns the number and the label of the version that social.GetEditHistoryPosts gave.
func (p postVersionItem) HistoryLabel() resolve.HistoryLabel {
	return resolve.HistoryLabel{Number: p.Post.HistoryNumber, Label: p.Post.HistoryLabel}
}

// RenderListEntry renders a compact list entry for this version.
func (p postVersionItem) RenderListEntry(number int, label string, selected bool, width int) string {
	hash, _ := protocol.NormalizeHash(protocol.ParseRef(p.Post.ID).Value)
	name := p.AuthorDisplay(p.ShowEmail)
	if p.Post.Display.IsVerified {
		name = p.AuthorDisplay(true) + " " + tuicore.SafeIcon(text.Badge)
	}
	header := fmt.Sprintf("%s - %s - %s - %s", tuicore.VersionHeading(number, label), hash, name, p.Post.Timestamp.Format("2006-01-02 15:04:05"))
	var b strings.Builder
	if selected {
		b.WriteString(tuicore.Highlight.Render("▶ " + header))
	} else {
		b.WriteString("  " + header)
	}
	b.WriteString("\n")
	if p.Post.IsRetracted {
		b.WriteString(tuicore.Dim.Render("    [deleted]"))
	} else {
		content := strings.TrimSpace(p.Post.Content)
		content = tuicore.TruncateToWidth(content, 100)
		b.WriteString("    " + content)
	}
	b.WriteString("\n")
	return b.String()
}

// RenderDetail renders the full detail view for this version.
func (p postVersionItem) RenderDetail(width int) string {
	card := PostToCardWithOptions(p.Post, nil, PostToCardOptions{
		FullTime:   true,
		SkipNested: true,
		ShowEmail:  p.ShowEmail,
		Detail:     true,
	})
	opts := tuicore.CardOptions{
		MaxLines:  -1,
		ShowStats: true,
		Width:     width,
		WrapWidth: width - 5,
		Markdown:  true,
	}
	return tuicore.RenderCard(card, opts)
}

// loadPostHistory fetches and wraps the edit history for a post.
func loadPostHistory(ctx tuicore.HistoryLoadContext) ([]tuicore.VersionItem, error) {
	parsed := protocol.ParseRef(ctx.Ref)
	if parsed.Value == "" {
		return nil, fmt.Errorf("invalid ref: %s", ctx.Ref)
	}
	posts, err := social.GetEditHistoryPosts(ctx.Workspace, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})
	if err != nil {
		return nil, err
	}
	items := make([]tuicore.VersionItem, len(posts))
	for i, post := range posts {
		items[i] = postVersionItem{Post: post, ShowEmail: ctx.ShowEmail}
	}
	return items, nil
}

// newHistoryView creates the edit-history view for a post.
func newHistoryView(workdir string) *tuicore.HistoryView {
	return tuicore.NewHistoryView(workdir, tuicore.HistoryConfig{
		ParamName:  "postID",
		Context:    tuicore.History,
		TitleLabel: "History",
		Load:       loadPostHistory,
		DiffLoc:    tuicore.LocHistoryDiff,
	})
}
