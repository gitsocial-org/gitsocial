// util_adapters.go - Adapters bridging social types to tuicore interfaces
package tuisocial

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// PostResolver resolves a post ID to a Post
type PostResolver func(postID string) (social.Post, bool)

// PostToCardOptions configures how a Post is converted to a Card
type PostToCardOptions struct {
	FullTime   bool   // Use full timestamp instead of relative
	SkipNested bool   // Don't include nested cards (for nested cards themselves)
	ShowEmail  bool   // Show <email> after name in header
	UserEmail  string // Current user's email for own post detection
	Detail     bool   // A detail card: a verified author and a verified editor show the email for each value of ShowEmail
}

// unpushedHeadBadge is the badge of a pull request post whose head is not pushed.
const unpushedHeadBadge = "⚠ unpushed head"

// MarkUnpushedHeads gives each pull request post of a load whose head is not pushed its badge, read by one review.UnpushedHeadsOf, so that a card render runs no git.
func MarkUnpushedHeads(ws gitmsg.Workspace, posts []social.Post) {
	var ids []string
	for _, post := range posts {
		if post.HeaderExt == "review" && post.HeaderType == "pull-request" {
			ids = append(ids, post.ID)
		}
	}
	unpushed := review.UnpushedHeadsOf(ws, ids)
	for i, post := range posts {
		if unpushed[post.ID] {
			posts[i].Display.Badge = unpushedHeadBadge
		}
	}
}

// nestedPostCard renders the original or the parent inside a card; it shows no badge of its own, as a nested card got no unpushed head check.
func nestedPostCard(post social.Post, cardOpts PostToCardOptions) tuicore.Card {
	post.Display.Badge = ""
	return PostToCardWithOptions(post, nil, PostToCardOptions{UserEmail: cardOpts.UserEmail, ShowEmail: cardOpts.ShowEmail})
}

// refText gives the reference text of a post reference, "" for none.
func refText(ref *protocol.ResolvedRef) string {
	if ref == nil {
		return ""
	}
	return protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
}

// PostToCardWithOptions converts a social.Post to a Card with configuration options.
func PostToCardWithOptions(post social.Post, resolver PostResolver, cardOpts PostToCardOptions) tuicore.Card {
	name := post.Author.Name
	if name == "" {
		name = "Anonymous"
	}
	name = tuicore.NameWithEmail(name, post.Author.Email, cardOpts.ShowEmail || cardOpts.Detail && post.Display.IsVerified)

	var subtitleParts []tuicore.HeaderPart
	if post.Origin != nil {
		if b := tuicore.FormatOriginBadge(post.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
	}
	if cardOpts.FullTime {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatFullTime(post.Timestamp)})
	} else {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(post.Timestamp)})
	}
	// Show state for cross-extension items (PRs, issues) right after time; an action entry names it in its text
	if post.Action == "" && post.HeaderState != "" && post.HeaderExt != "" && post.HeaderExt != "social" {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: post.HeaderState})
	}
	if post.Interactions.Comments > 0 {
		loc := tuicore.LocDetail(post.ID)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{
			Text: fmt.Sprintf("↩ %d", post.Interactions.Comments),
			Link: &loc,
		})
	}
	totalReposts := post.Interactions.Reposts + post.Interactions.Quotes
	if totalReposts > 0 {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: fmt.Sprintf("↻ %d", totalReposts)})
	}
	originURL := ""
	if post.Origin != nil {
		originURL = post.Origin.URL
	}
	if repoRef := tuicore.BuildRef(post.ID, post.Repository, post.Branch, post.Display.IsWorkspacePost); repoRef != "" {
		var repoLoc *tuicore.Location
		if !post.Display.IsWorkspacePost && post.Repository != "" {
			loc := tuicore.LocRepository(post.Repository, post.Branch)
			repoLoc = &loc
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: repoRef, Link: repoLoc})
	}

	// Title link: search by author across all repos
	var titleLink *tuicore.Location
	authorEmail := post.Author.Email
	if authorEmail != "" {
		loc := tuicore.LocSearchQuery("author:" + authorEmail)
		titleLink = &loc
	}

	// Resolve relative URLs for non-workspace posts (workspace posts open files locally)
	content := post.Content
	var repoForLinks protocol.RepoID
	if !post.Display.IsWorkspacePost {
		repoForLinks = post.Repository
		content = tuicore.ResolveContentURLs(content, repoForLinks, "")
	}
	if post.Action != "" {
		content = social.ActionText(post)
	}

	if originURL != "" {
		loc := tuicore.Location{Path: originURL}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: "↗", Link: &loc})
	}

	var editor resolve.Author
	if post.Editor != nil {
		editor = *post.Editor
	}
	editedBy := tuicore.NameWithEmail(editor.Name, editor.Email, cardOpts.ShowEmail || cardOpts.Detail && post.Display.IsEditorVerified)
	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Title:            name,
			TitleLink:        titleLink,
			Subtitle:         subtitleParts,
			Icon:             postGlyph(post),
			IsEdited:         post.IsEdited,
			HasProposedEdits: post.HasProposedEdits,
			EditedBy:         editedBy,
			IsRetracted:      post.IsRetracted,
			IsStale:          post.IsStale,
		},
		Content: tuicore.CardContent{
			Text: content,
		},
		ContentLinks: tuicore.ExtractContentLinks(content, repoForLinks, ""),
	}

	for _, l := range post.Labels {
		loc := tuicore.LocFacet("label", l)
		card.Stats = append(card.Stats, tuicore.CardStat{Text: l, Link: &loc})
	}

	// Handle post type-specific nested content
	switch post.Type {
	case social.PostTypeRepost:
		card.Content.Text = "" // Reposts have no content of their own
		if !cardOpts.SkipNested && resolver != nil && post.Original != nil {
			if original, ok := resolver(refText(post.Original)); ok {
				originalCard := nestedPostCard(original, cardOpts)
				card.Nested = append(card.Nested, tuicore.NestedCard{
					Card:     originalCard,
					Position: "after",
				})
			}
		}

	case social.PostTypeQuote:
		if !cardOpts.SkipNested && resolver != nil && post.Original != nil {
			if original, ok := resolver(refText(post.Original)); ok {
				originalCard := nestedPostCard(original, cardOpts)
				card.Nested = append(card.Nested, tuicore.NestedCard{
					Card:     originalCard,
					Position: "after",
					MaxLines: 5,
				})
			}
		}

	case social.PostTypeComment:
		if !cardOpts.SkipNested && resolver != nil {
			parentID := refText(post.ReplyTo)
			if parentID == "" {
				parentID = refText(post.Original)
			}
			if parentID != "" {
				if parent, ok := resolver(parentID); ok {
					parentCard := nestedPostCard(parent, cardOpts)
					card.Nested = append(card.Nested, tuicore.NestedCard{
						Card:     parentCard,
						Position: "after",
						MaxLines: 5,
					})
				}
			}
		}
	}

	switch post.Action {
	case "approved":
		card.Header.Icon = "✓"
	case "changes-requested":
		card.Header.Icon = "✗"
	}

	// Custom badge from Display (e.g., the unpushed head of a pull request)
	if post.Display.Badge != "" && card.Header.Badge == "" {
		card.Header.Badge = post.Display.Badge
	}

	// Unpushed indicator
	if post.Display.IsUnpushed {
		if card.Header.Badge != "" {
			card.Header.Badge += " · ⇡"
		} else {
			card.Header.Badge = "⇡"
		}
	}

	// Mutual follow: they follow you AND you follow them (timeline posts are from repos you follow)
	if post.Display.FollowsYou && !post.Display.IsWorkspacePost {
		card.Header.IsMutualFollow = true
	}

	// Me: author email matches current user's email
	if cardOpts.UserEmail != "" && resolve.SamePerson(authorEmail, cardOpts.UserEmail) {
		card.Header.IsMe = true
	}

	// Own repo: post is from the workspace repository
	if post.Display.IsWorkspacePost {
		card.Header.IsOwnRepo = true
	}

	// Verified: precomputed at post-load time so render never blocks on the cache.
	if post.Display.IsVerified {
		card.Header.VerifiedEmail = post.Author.Email
	}
	if post.Display.IsEditorVerified && post.Editor != nil {
		card.Header.EditorVerifiedEmail = post.Editor.Email
	}
	card.Header.ForgeSignedHost = post.Display.ForgeSignedHost

	return card
}

// postGlyph returns the glyph of the item a post carries: a pm, review, release or memo header, else the post type.
func postGlyph(post social.Post) string {
	switch post.HeaderExt {
	case "pm", "review":
		if g := protocol.TypeGlyph(post.HeaderType, post.HeaderState); g != "" {
			return g
		}
	case "release", "memo":
		return protocol.TypeGlyph(post.HeaderExt, "")
	}
	if g := protocol.TypeGlyph(string(post.Type), ""); g != "" {
		return g
	}
	return protocol.TypeGlyph("post", "")
}

// RenderCommentCard renders a social comment as an indented card with depth-based nesting.
func RenderCommentCard(comment social.Post, width int, selected bool, searchQuery, userEmail string, showEmail bool, anchors *tuicore.AnchorCollector) []string {
	card := PostToCardWithOptions(comment, nil, PostToCardOptions{
		SkipNested: true,
		UserEmail:  userEmail,
		ShowEmail:  showEmail,
	})
	depth := comment.Depth
	if depth > 8 {
		depth = 8
	}
	indent := ""
	if depth > 0 {
		indent = strings.Repeat("    ", depth)
	}
	cardWidth := width - len(indent)
	opts := tuicore.CardOptions{
		MaxLines:      -1,
		ShowStats:     true,
		Selected:      selected,
		Width:         cardWidth,
		Indent:        indent,
		Markdown:      true,
		WrapWidth:     cardWidth - 2,
		HighlightText: searchQuery,
		Anchors:       anchors,
	}
	rendered := tuicore.RenderCard(card, opts)
	return strings.Split(rendered, "\n")
}

// postsToItems converts []social.Post to []tuicore.DisplayItem using universal Item
func postsToItems(posts []social.Post, userEmail string, showEmail bool) []tuicore.DisplayItem {
	items := make([]tuicore.DisplayItem, len(posts))
	for i, p := range posts {
		// Store rendering options in the post's Display field
		p.Display.UserEmail = userEmail
		p.Display.ShowEmail = showEmail
		items[i] = timelineItem(p)
	}
	return items
}

// timelineItem converts a timeline post to an Item with the routing of its target, for the timeline and for an activity notification.
func timelineItem(p social.Post) tuicore.Item {
	item := tuicore.NewItem(p.ID, "social", string(p.Type), p.Timestamp, p)
	// Handle cross-extension routing (comments on PM items, etc.)
	// OriginalExt/OriginalType affect navigation routing via ItemType()
	// OriginalID ensures the target detail view receives the referenced item's ID
	if p.Type == social.PostTypeComment && p.OriginalExtension != "" {
		item.OriginalExt = p.OriginalExtension
		item.OriginalType = p.OriginalType
		item.OriginalID = refText(p.Original)
	} else if p.HeaderExt != "" && p.HeaderExt != "social" {
		// Non-social items (issues, milestones, sprints) stored in social cache:
		// Use OriginalExt/Type for navigation routing, keep Ext/Type as "social"
		// for correct card rendering (data is social.Post, not pm.Issue)
		item.OriginalExt = p.HeaderExt
		item.OriginalType = p.HeaderType
		// An action entry is an edit commit, and its detail view takes the item it edits.
		if p.Action != "" && p.EditOf != "" {
			target := protocol.ResolveRefWithDefaults(p.EditOf, p.Repository, p.Branch)
			item.OriginalID = protocol.CreateRef(protocol.RefTypeCommit, target.Hash, target.RepoURL, target.Branch)
		}
	}
	return item
}

// itemToPost extracts social.Post from a DisplayItem
func itemToPost(item tuicore.DisplayItem) (social.Post, bool) {
	if ui, ok := item.(tuicore.Item); ok {
		if p, ok := ui.Data.(social.Post); ok {
			return p, true
		}
	}
	return social.Post{}, false
}

// makeSearchFunc creates a SearchFunc that wraps core/search.Search.
func makeSearchFunc(showEmailFn func() bool) tuicore.SearchFunc {
	return func(workdir, query string, limit, offset int) (tuicore.SearchResult, error) {
		ws := gitmsg.ReadWorkspace(workdir)
		result, err := search.Search(ws, search.Params{
			Query:  query,
			Limit:  limit,
			Offset: offset,
		})
		if err != nil {
			return tuicore.SearchResult{}, err
		}
		found := make([]search.Item, len(result.Results))
		for i, si := range result.Results {
			found[i] = si.Item
		}
		return tuicore.SearchResult{
			Workspace:     ws,
			Items:         searchDisplayItems(ws, found, showEmailFn(), memo.ListInherits(ws)),
			Total:         result.Total,
			TotalSearched: result.TotalSearched,
			HasMore:       result.HasMore,
		}, nil
	}
}

// searchDisplayItems converts a page of search results to display items, with the author mark of each item from one read for each repository.
func searchDisplayItems(ws gitmsg.Workspace, items []search.Item, showEmail bool, memoInherits []protocol.RepoID) []tuicore.DisplayItem {
	keys := make([]protocol.CommitKey, len(items))
	signed := make([]protocol.CommitKey, 0, len(items))
	for i, item := range items {
		keys[i] = protocol.CommitKey{RepoURL: item.RepoURL, Hash: protocol.RefHash(protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch))}
		if !strings.HasPrefix(string(item.RepoURL), "local:") {
			signed = append(signed, keys[i])
		}
	}
	marks := identity.VerifiedItemBatch(signed)
	out := make([]tuicore.DisplayItem, len(items))
	for i, item := range items {
		out[i] = searchItemToDisplayItem(ws, item, showEmail, memoInherits, identity.AuthorMarkWithNoEditor(marks[keys[i]]))
	}
	return out
}

// searchItemToDisplayItem converts a search.Item to the appropriate extension-specific DisplayItem with the author mark of the item.
// ws gives the user of a post and the tier of a memo.
func searchItemToDisplayItem(ws gitmsg.Workspace, item search.Item, showEmail bool, memoInherits []protocol.RepoID, mark string) tuicore.DisplayItem {
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	subject, body := protocol.SplitSubjectBody(item.Content)

	switch item.Extension {
	case "pm":
		return searchItemToPMDisplayItem(item, id, subject, body, mark)
	case "review":
		if item.Type == "pull-request" {
			return searchItemToReviewDisplayItem(item, id, subject, body, mark)
		}
	case "release":
		return searchItemToReleaseDisplayItem(item, id, subject, body, mark)
	case "memo":
		return searchItemToMemoDisplayItem(ws, item, id, subject, body, memoInherits, mark)
	}

	// Default: social post
	post := searchItemToPost(item)
	post.Display.UserEmail = ws.Email
	post.Display.ShowEmail = showEmail
	di := tuicore.NewItem(post.ID, "social", string(post.Type), post.Timestamp, post)
	if post.HeaderExt != "" && post.HeaderExt != "social" {
		di.OriginalExt = post.HeaderExt
		di.OriginalType = post.HeaderType
	}
	return di
}

// searchItemToPMDisplayItem creates a PM issue DisplayItem from a search result with its author mark.
func searchItemToPMDisplayItem(item search.Item, id, subject, body, mark string) tuicore.DisplayItem {
	issue := pm.Issue{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author:     resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
			Timestamp:  item.Timestamp,
			Subject:    subject,
			Body:       body,
			Labels:     text.SplitCSV(item.Labels),
			Origin:     item.Origin,
			IsEdited:   item.IsEdited,
		},
		State:            pm.State(item.State),
		Assignees:        text.SplitCSV(item.Assignees),
		Comments:         item.Comments,
		HasProposedEdits: item.HasProposedEdits,
		Adopts:           item.Adopts,
		Adopter:          item.Adopter,
	}
	if item.Due != "" {
		if t, err := time.Parse(time.RFC3339, item.Due); err == nil {
			issue.Due = &t
		} else if t, err := time.Parse("2006-01-02", item.Due); err == nil {
			issue.Due = &t
		}
	}
	di := tuicore.NewItem(id, "pm", item.Type, item.Timestamp, issue)
	di.VerifiedEmail = mark
	return di
}

// searchItemToReviewDisplayItem creates a review PR DisplayItem from a search result with its author mark.
func searchItemToReviewDisplayItem(item search.Item, id, subject, body, mark string) tuicore.DisplayItem {
	pr := review.PullRequest{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author:     resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
			Timestamp:  item.Timestamp,
			Subject:    subject,
			Body:       body,
			Labels:     text.SplitCSV(item.Labels),
			Origin:     item.Origin,
			IsEdited:   item.IsEdited,
		},
		State:            review.PRState(item.State),
		IsDraft:          item.Draft,
		Base:             item.Base,
		Head:             item.Head,
		Reviewers:        text.SplitCSV(item.Reviewers),
		Comments:         item.Comments,
		HasProposedEdits: item.HasProposedEdits,
		Adopts:           item.Adopts,
		Adopter:          item.Adopter,
	}
	di := tuicore.NewItem(id, "review", item.Type, item.Timestamp, pr)
	di.VerifiedEmail = mark
	return di
}

// searchItemToReleaseDisplayItem creates a release DisplayItem from a search result with its author mark.
func searchItemToReleaseDisplayItem(item search.Item, id, subject, body, mark string) tuicore.DisplayItem {
	rel := release.Release{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author:     resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
			Timestamp:  item.Timestamp,
			Subject:    subject,
			Body:       body,
			Labels:     text.SplitCSV(item.Labels),
			Origin:     item.Origin,
			IsEdited:   item.IsEdited,
		},
		Tag:              item.Tag,
		Version:          item.Version,
		Prerelease:       item.Prerelease,
		Comments:         item.Comments,
		HasProposedEdits: item.HasProposedEdits,
		SBOM:             item.SBOM,
	}
	di := tuicore.NewItem(id, "release", "release", item.Timestamp, rel)
	di.VerifiedEmail = mark
	return di
}

// searchItemToMemoDisplayItem creates a memo DisplayItem from a search result so
// memo cards in cross-extension search use the registered memo card renderer
// (and therefore the ☞ icon, tier badge, etc.). ws and memoInherits
// are required for accurate tier classification.
func searchItemToMemoDisplayItem(ws gitmsg.Workspace, item search.Item, id, subject, body string, memoInherits []protocol.RepoID, mark string) tuicore.DisplayItem {
	m := memo.Memo{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author:     resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
			Timestamp:  item.Timestamp,
			Subject:    subject,
			Body:       body,
			Labels:     text.SplitCSV(item.Labels),
			Origin:     item.Origin,
			IsEdited:   item.IsEdited,
		},
		Tier:      memo.TierForRepoURL(ws, item.RepoURL, memoInherits),
		IsVirtual: item.IsVirtual,
		IsStale:   item.IsStale,
	}
	di := tuicore.NewItem(id, "memo", "memo", item.Timestamp, m)
	di.VerifiedEmail = mark
	return di
}

// searchItemToPost converts a search.Item to a social.Post for card rendering.
func searchItemToPost(item search.Item) social.Post {
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	subject, body := protocol.SplitSubjectBody(item.Content)
	post := social.Post{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author:     resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
			Timestamp:  item.Timestamp,
			Subject:    subject,
			Body:       body,
			Labels:     text.SplitCSV(item.Labels),
			Origin:     item.Origin,
			IsEdited:   item.IsEdited,
		},
		Content:   item.Content,
		Type:      social.PostType(resolve.ItemType("social", item.Type)),
		IsVirtual: item.IsVirtual,
		IsStale:   item.IsStale,
		Display: social.Display{
			CommitHash: item.Hash,
		},
	}
	// Preserve actual extension/type/state for correct icons and navigation routing
	if item.Extension != "" && item.Extension != "unknown" {
		post.HeaderExt = item.Extension
		post.HeaderType = item.Type
		post.HeaderState = item.State
	}
	return post
}

// makeGetNotificationsFunc creates a GetNotificationsFunc that wraps core notifications.GetAll.
func makeGetNotificationsFunc(showEmailFn func() bool) tuicore.GetNotificationsFunc {
	return func(workdir string, unreadOnly bool) (tuicore.NotificationsResult, error) {
		filter := notifications.Filter{UnreadOnly: unreadOnly}
		ws := gitmsg.ReadWorkspace(workdir)
		all, err := notifications.GetAll(ws, filter)
		if err != nil {
			return tuicore.NotificationsResult{}, err
		}
		showEmail := showEmailFn()
		items := make([]tuicore.DisplayItem, 0, len(all))
		meta := make([]tuicore.NotificationMeta, 0, len(all))
		for _, n := range all {
			switch n.Source {
			case "social":
				sn, ok := n.Item.(social.Notification)
				if !ok {
					continue
				}
				if sn.Item == nil {
					item := tuicore.NewItem(sn.ID, "social", "follow", n.Timestamp, sn)
					items = append(items, item)
					meta = append(meta, tuicore.NotificationMeta{
						RepoURL:   n.ActorRepo,
						Hash:      sn.Hash,
						Branch:    sn.Branch,
						Type:      n.Type,
						ActorRepo: n.ActorRepo,
						IsRead:    n.IsRead,
					})
				} else {
					post := *sn.Item
					post.Display.IsNotificationRead = n.IsRead
					post.Display.UserEmail = ws.Email
					post.Display.ShowEmail = showEmail
					item := tuicore.NewItem(post.ID, "social", string(post.Type), post.Timestamp, post)
					if sn.Type == social.NotificationTypeActivity {
						item = timelineItem(post)
					}
					items = append(items, item)
					hash := protocol.ParseRef(sn.Item.ID).Value
					meta = append(meta, tuicore.NotificationMeta{
						RepoURL:   sn.Item.Repository,
						Hash:      hash,
						Branch:    sn.Item.Branch,
						Type:      n.Type,
						ActorRepo: n.ActorRepo,
						IsRead:    n.IsRead,
					})
				}
			case "review":
				rn, ok := n.Item.(review.ReviewNotification)
				if !ok {
					continue
				}
				item := tuicore.NewItem(rn.ID, "review", rn.Type, rn.Timestamp, rn)
				items = append(items, item)
				meta = append(meta, tuicore.NotificationMeta{
					RepoURL:   rn.RepoURL,
					Hash:      rn.Hash,
					Branch:    rn.Branch,
					Type:      rn.Type,
					ActorRepo: n.ActorRepo,
					IsRead:    n.IsRead,
				})
			case "pm":
				pn, ok := n.Item.(pm.PMNotification)
				if !ok {
					continue
				}
				item := tuicore.NewItem(pn.ID, "pm", pn.Type, pn.Timestamp, pn)
				items = append(items, item)
				meta = append(meta, tuicore.NotificationMeta{
					RepoURL:   pn.RepoURL,
					Hash:      pn.Hash,
					Branch:    pn.Branch,
					Type:      pn.Type,
					ActorRepo: n.ActorRepo,
					IsRead:    n.IsRead,
				})
			case "release":
				rn, ok := n.Item.(release.ReleaseNotification)
				if !ok {
					continue
				}
				item := tuicore.NewItem(rn.ID, "release", rn.Type, rn.Timestamp, rn)
				items = append(items, item)
				meta = append(meta, tuicore.NotificationMeta{
					RepoURL:   rn.RepoURL,
					Hash:      rn.Hash,
					Branch:    rn.Branch,
					Type:      rn.Type,
					ActorRepo: n.ActorRepo,
					IsRead:    n.IsRead,
				})
			default:
				// Core mentions and other providers — include branch so the
				// nav target (e.g., editNavTarget's ResolveToCanonical lookup)
				// can find the right core_commits_version row.
				id := protocol.CreateRef(protocol.RefTypeCommit, n.Hash, n.RepoURL, n.Branch)
				item := tuicore.NewItem(id, n.Source, n.Type, n.Timestamp, n)
				items = append(items, item)
				meta = append(meta, tuicore.NotificationMeta{
					RepoURL:   n.RepoURL,
					Hash:      n.Hash,
					Branch:    n.Branch,
					Type:      n.Type,
					ActorRepo: n.ActorRepo,
					IsRead:    n.IsRead,
				})
			}
			// The row carries the key of the event, which is not always the item that the row shows.
			row := &meta[len(meta)-1]
			row.RepoURL, row.Hash, row.Condition = n.RepoURL, n.Hash, n.Condition
		}
		return tuicore.NotificationsResult{Workspace: ws, Items: items, Meta: meta}, nil
	}
}

// makeMarkReadFunc creates a MarkReadFunc that wraps notifications.MarkAsRead.
func makeMarkReadFunc() tuicore.MarkReadFunc {
	return notifications.MarkAsRead
}

// makeMarkUnreadFunc creates a MarkUnreadFunc that wraps notifications.MarkAsUnread.
func makeMarkUnreadFunc() tuicore.MarkUnreadFunc {
	return notifications.MarkAsUnread
}

// makeMarkAllReadFunc creates a MarkAllReadFunc that wraps notifications.MarkAllAsRead.
func makeMarkAllReadFunc() tuicore.MarkAllReadFunc {
	return func(workdir string) error { return notifications.MarkAllAsRead(gitmsg.ReadWorkspace(workdir)) }
}

// makeMarkAllUnreadFunc creates a MarkAllUnreadFunc that wraps notifications.MarkAllAsUnread.
func makeMarkAllUnreadFunc() tuicore.MarkAllUnreadFunc {
	return func(workdir string) error { return notifications.MarkAllAsUnread(gitmsg.ReadWorkspace(workdir)) }
}

// makeResolveItemFunc creates a ResolveItemFunc that wraps social.GetPost.
func makeResolveItemFunc() tuicore.ResolveItemFunc {
	return func(ws gitmsg.Workspace, itemID string) (tuicore.DisplayItem, bool) {
		result := social.GetPost(ws, itemID)
		if result.Success {
			post := result.Data
			post.Display.UserEmail = ws.Email
			return tuicore.NewItem(post.ID, "social", string(post.Type), post.Timestamp, post), true
		}
		return nil, false
	}
}
