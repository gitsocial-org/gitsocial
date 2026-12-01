// util_register.go - Release extension view and message handler registration
package tuirelease

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// init registers the release views, message handler, nav target and card renderer with tuicore.
func init() {
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/list", Context: tuicore.ReleaseList, Title: "Releases", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "CardList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/detail", Context: tuicore.ReleaseDetail, Title: "Release Detail", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/new", Context: tuicore.ReleaseDetail, Title: "New Release", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/edit", Context: tuicore.ReleaseDetail, Title: "Edit Release", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/sbom", Context: tuicore.ReleaseSBOM, Title: "SBOM", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/history", Context: tuicore.ReleaseHistory, Title: "Release History", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release", Component: "VersionPicker"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/release/history/diff", Context: tuicore.ReleaseHistoryDiff, Title: "Release Diff", Icon: protocol.TypeGlyph("release", ""), NavItemID: "release"})
	tuicore.RegisterMessageHandler(handleReleaseMessages)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "release", Type: "release"},
		func(id string) tuicore.Location { return tuicore.LocReleaseDetail(id) },
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "release", Type: "release"},
		releaseCardRenderer,
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "release", Type: "new-release"},
		releaseNotificationCardRenderer,
	)
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "release", Type: "release"},
		releaseDimmedChecker,
	)
}

// releaseItemData wraps a release with display context for card rendering
type releaseItemData struct {
	Release      release.Release
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL protocol.RepoID
}

// releaseCardRenderer renders a release to a Card.
func releaseCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case releaseItemData:
		return releaseToCardWithOptions(d.Release, releaseToCardOptions{ShowEmail: d.ShowEmail, UserEmail: d.UserEmail, WorkspaceURL: d.WorkspaceURL})
	case release.Release:
		return releaseToCardWithOptions(d, releaseToCardOptions{})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid release"}}
}

// releaseDimmedChecker checks if a release should be dimmed.
func releaseDimmedChecker(data any) bool {
	switch d := data.(type) {
	case releaseItemData:
		return d.Release.IsRetracted
	case release.Release:
		return d.IsRetracted
	}
	return false
}

// releaseNotificationCardRenderer renders a release notification (new-release) to a Card.
func releaseNotificationCardRenderer(data any, _ tuicore.ItemResolver) tuicore.Card {
	rn, ok := data.(release.ReleaseNotification)
	if !ok {
		return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid notification"}}
	}
	title := rn.Subject
	if rn.Version != "" {
		title = rn.Version + " " + title
	}
	var subtitleParts []tuicore.HeaderPart
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(rn.Timestamp)})
	if rn.RepoURL != "" {
		repo := tuicore.LocRepository(rn.RepoURL, "")
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: protocol.GetFullDisplayName(string(rn.RepoURL)), Link: &repo})
	}
	if rn.Tag != "" {
		loc := tuicore.LocTag(rn.RepoURL, rn.Tag)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: rn.Tag, Link: &loc})
	}
	badge := "new release"
	if rn.Prerelease {
		badge = "pre-release"
	}
	return tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:     protocol.TypeGlyph("release", ""),
			Title:    rn.ActorName,
			Subtitle: subtitleParts,
			Badge:    badge,
		},
		Content: tuicore.CardContent{Text: title},
	}
}

// releaseToCardOptions configures how a Release is converted to a Card
type releaseToCardOptions struct {
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL protocol.RepoID
}

// releaseToCardWithOptions converts a Release to a Card with configuration options.
func releaseToCardWithOptions(rel release.Release, opts releaseToCardOptions) tuicore.Card {
	icon := protocol.TypeGlyph("release", "")
	title := rel.Subject
	if rel.Version != "" {
		title = rel.Version + " " + title
	}

	authorName := rel.Author.Name
	if opts.ShowEmail && rel.Author.Email != "" {
		authorName += " <" + rel.Author.Email + ">"
	}
	if rel.Origin != nil {
		if a := tuicore.FormatOriginAuthorDisplay(rel.Origin, opts.ShowEmail); a != "" {
			authorName = a
		}
	}
	var subtitleParts []tuicore.HeaderPart
	if rel.Origin != nil {
		if b := tuicore.FormatOriginBadge(rel.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
	}
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: authorName})
	if rel.Origin != nil && rel.Origin.Time != "" {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatOriginTime(rel.Origin.Time)})
	} else if !rel.Timestamp.IsZero() {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(rel.Timestamp)})
	}
	if rel.Tag != "" {
		loc := tuicore.LocTag(rel.Repository, rel.Tag)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: rel.Tag, Link: &loc})
	}
	if rel.Comments > 0 {
		loc := tuicore.LocReleaseDetail(rel.ID)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{
			Text: fmt.Sprintf("↩ %d", rel.Comments),
			Link: &loc,
		})
	}

	if rel.SBOM != "" {
		sbomBadge := "SBOM"
		if strings.HasSuffix(rel.SBOM, ".spdx.json") || strings.HasSuffix(rel.SBOM, ".spdx") {
			sbomBadge = "SPDX"
		} else if strings.HasSuffix(rel.SBOM, ".cdx.json") || strings.HasSuffix(rel.SBOM, ".cdx.xml") || strings.HasSuffix(rel.SBOM, ".cdx") {
			sbomBadge = "CDX"
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: sbomBadge})
	}
	relOriginURL := ""
	if rel.Origin != nil {
		relOriginURL = rel.Origin.URL
	}
	isWorkspace := opts.WorkspaceURL != "" && rel.Repository == opts.WorkspaceURL
	if ref := tuicore.BuildRef(rel.ID, rel.Repository, rel.Branch, isWorkspace); ref != "" {
		var refLink *tuicore.Location
		if !isWorkspace && rel.Repository != "" {
			loc := tuicore.LocRepository(rel.Repository, rel.Branch)
			refLink = &loc
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: refLink})
	}
	badge := ""
	if rel.Prerelease {
		badge = "pre-release"
	}
	if relOriginURL != "" {
		loc := tuicore.Location{Path: relOriginURL}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: "↗", Link: &loc})
	}

	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:             icon,
			Title:            title,
			Subtitle:         subtitleParts,
			Badge:            badge,
			IsEdited:         rel.IsEdited,
			HasProposedEdits: rel.HasProposedEdits,
			IsRetracted:      rel.IsRetracted,
		},
		Content:      tuicore.CardContent{Text: rel.Body},
		ContentLinks: tuicore.ExtractContentLinks(rel.Body, rel.Repository, ""),
	}
	for _, l := range rel.Labels {
		loc := tuicore.LocFacet("label", l)
		card.Stats = append(card.Stats, tuicore.CardStat{Text: l, Link: &loc})
	}
	relEmail := rel.Author.Email
	if rel.Origin != nil && rel.Origin.AuthorEmail != "" {
		relEmail = rel.Origin.AuthorEmail
	}
	if opts.UserEmail != "" && resolve.SamePerson(relEmail, opts.UserEmail) {
		card.Header.IsMe = true
	}
	if opts.WorkspaceURL != "" && rel.Repository == opts.WorkspaceURL {
		card.Header.IsOwnRepo = true
	}
	if rel.Repository != "" && relEmail != "" {
		card.Header.IsVerified = identity.IsVerifiedCommit(protocol.CommitKey{RepoURL: rel.Repository, Hash: protocol.ParseRef(rel.ID).Value}, relEmail)
	}
	return card
}

// Register registers all release views with the host.
func Register(host tuicore.ViewHost) {
	state := host.State()
	host.AddView("/release/list", newReleasesView(state.Workdir))
	host.AddView("/release/detail", newReleaseDetailView(state.Workdir))
	host.AddView("/release/new", newReleaseFormView(state.Workdir))
	host.AddView("/release/edit", newReleaseEditFormView(state.Workdir))
	host.AddView("/release/sbom", newReleaseSBOMView(state.Workdir))
	host.AddView("/release/history", newReleaseHistoryView(state.Workdir))
	host.AddView("/release/history/diff", newReleaseHistoryDiffView(state.Workdir))
}

// releaseCreatedMsg is sent when a release is created.
type releaseCreatedMsg struct {
	Release release.Release
	Err     error
}

// releaseUpdatedMsg is sent when a release is updated.
type releaseUpdatedMsg struct {
	Release release.Release
	Notice  string
	Err     error
}

// releaseRetractedMsg is sent when a release is retracted.
type releaseRetractedMsg struct {
	ID     string
	Notice string
	Err    error
}

// latestStable returns the latest stable release of the workspace by its records.
func latestStable(ws gitmsg.Workspace) release.Result[string] {
	return release.LatestStableVersion(ws.RepoURL)
}

// resultMessage returns the toast of a release write and its type: a warning with the notice when the write changed the latest stable release.
func resultMessage(text, notice string) (string, tuicore.MessageType) {
	if notice != "" {
		return text + ": " + notice, tuicore.MessageTypeWarning
	}
	return text, tuicore.MessageTypeSuccess
}

// handleReleaseMessages dispatches the release result messages to their handlers.
func handleReleaseMessages(msg tea.Msg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case releaseCreatedMsg:
		return handleReleaseCreated(msg, ctx)
	case releaseUpdatedMsg:
		return handleReleaseUpdated(msg, ctx)
	case releaseRetractedMsg:
		return handleReleaseRetracted(msg, ctx)
	}
	return false, nil
}

// handleReleaseCreated toasts the outcome and, on success, replaces the form with the new release detail.
func handleReleaseCreated(msg releaseCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Created: %s", msg.Release.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReleaseDetail(msg.Release.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleReleaseUpdated toasts the outcome and, on success, replaces the form with the updated release detail.
func handleReleaseUpdated(msg releaseUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	text, kind := resultMessage(fmt.Sprintf("Updated: %s", msg.Release.Subject), msg.Notice)
	msgCmd := ctx.Host().SetMessageWithTimeout(text, kind, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReleaseDetail(msg.Release.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleReleaseRetracted toasts the outcome and, on success, navigates back from the detail view.
func handleReleaseRetracted(msg releaseRetractedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return true, nil
	}
	text, kind := resultMessage("Release retracted", msg.Notice)
	msgCmd := ctx.Host().SetMessageWithTimeout(text, kind, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{Action: tuicore.NavBack}
	})
}
