// util_register.go - Review extension view and message handler registration
package tuireview

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// init registers the review views, card renderers, dimmed checker, nav targets and message handler.
func init() {
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/prs", Context: tuicore.ReviewPRs, Title: "Pull Requests", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "CardList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/pr", Context: tuicore.ReviewPRDetail, Title: "PR Detail", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/new-pr", Context: tuicore.ReviewPRDetail, Title: "New Pull Request", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/edit-pr", Context: tuicore.ReviewPRDetail, Title: "Edit Pull Request", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/feedback", Context: tuicore.ReviewPRDetail, Title: "Feedback", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/pr/history", Context: tuicore.ReviewPRHistory, Title: "PR History", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs", Component: "VersionPicker"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/pr/history/diff", Context: tuicore.ReviewPRHistoryDiff, Title: "PR Diff", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/diff", Context: tuicore.ReviewDiff, Title: "Files Changed", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/review/pr/interdiff", Context: tuicore.ReviewInterdiff, Title: "Interdiff", Icon: protocol.TypeGlyph("pull-request", ""), NavItemID: "review.prs"})
	tuicore.RegisterMessageHandler(handleReviewMessages)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "review", Type: "pull-request"},
		func(id string) tuicore.Location { return tuicore.LocReviewPRDetail(id) },
	)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "review", Type: "feedback"},
		func(id string) tuicore.Location {
			item, err := itemOfID(id)
			if err != nil || item.PullRequestHash == "" {
				return tuicore.LocDetail(id)
			}
			prRef := protocol.CreateRef(protocol.RefTypeCommit,
				item.PullRequestHash, item.PullRequestRepoURL, item.PullRequestBranch)
			loc := tuicore.LocReviewPRDetail(prRef)
			loc.Params["focusID"] = id
			return loc
		},
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "review", Type: "pull-request"},
		prCardRenderer,
	)
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "review", Type: "pull-request"},
		prDimmedChecker,
	)
	// Review notification card renderers
	for _, t := range []string{"fork-pr", "feedback", "approved", "changes-requested", "review-requested", "pr-merged", "pr-closed", "pr-ready"} {
		tuicore.RegisterCardRenderer(
			tuicore.ItemType{Extension: "review", Type: t},
			reviewNotificationCardRenderer,
		)
	}
	// Review notification nav targets
	for _, t := range []string{"fork-pr", "review-requested"} {
		tuicore.RegisterNavTarget(
			tuicore.ItemType{Extension: "review", Type: t},
			func(id string) tuicore.Location { return tuicore.LocReviewPRDetail(id) },
		)
	}
	for _, t := range []string{"feedback", "approved", "changes-requested"} {
		tuicore.RegisterNavTarget(
			tuicore.ItemType{Extension: "review", Type: t},
			feedbackNavTarget,
		)
	}
	for _, t := range []string{"pr-merged", "pr-closed", "pr-ready"} {
		tuicore.RegisterNavTarget(
			tuicore.ItemType{Extension: "review", Type: t},
			stateChangeNavTarget,
		)
	}
}

// prItemData wraps a pull request with display context for card rendering
type prItemData struct {
	PR           review.PullRequest
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL string
	Workdir      string
}

// prCardRenderer renders a pull request to a Card.
func prCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case prItemData:
		return prToCardWithOptions(d.PR, prToCardOptions{ShowEmail: d.ShowEmail, UserEmail: d.UserEmail, WorkspaceURL: d.WorkspaceURL, Workdir: d.Workdir})
	case review.PullRequest:
		return prToCardWithOptions(d, prToCardOptions{})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid pull request"}}
}

// prDimmedChecker checks if a pull request should be dimmed.
func prDimmedChecker(data any) bool {
	switch d := data.(type) {
	case prItemData:
		return d.PR.IsRetracted || d.PR.State == review.PRStateClosed
	case review.PullRequest:
		return d.IsRetracted || d.State == review.PRStateClosed
	}
	return false
}

// reviewNotificationCardRenderer renders a review notification to a Card.
func reviewNotificationCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	rn, ok := data.(review.ReviewNotification)
	if !ok {
		return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid notification"}}
	}
	icon := protocol.TypeGlyph("pull-request", "")
	badge := ""
	content := rn.PRSubject
	switch rn.Type {
	case "fork-pr":
		badge = "fork PR"
		content = rn.PRSubject
	case "approved":
		icon = "✓"
		badge = "approved"
		content = rn.Content
	case "changes-requested":
		icon = "✗"
		badge = "changes requested"
		content = rn.Content
	case "feedback":
		icon = protocol.TypeGlyph("feedback", "")
		badge = "feedback"
		content = rn.Content
	case "review-requested":
		badge = "review requested"
		content = rn.PRSubject
	case "pr-merged":
		icon = protocol.TypeGlyph("pull-request", string(review.PRStateMerged))
		badge = "merged"
		content = rn.PRSubject
	case "pr-closed":
		badge = "closed"
		content = rn.PRSubject
	case "pr-ready":
		badge = "ready for review"
		content = rn.PRSubject
	}
	var subtitleParts []tuicore.HeaderPart
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(rn.Timestamp)})
	if rn.RepoURL != "" {
		repo := tuicore.LocRepository(rn.RepoURL, "")
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: protocol.GetFullDisplayName(rn.RepoURL), Link: &repo})
	}
	return tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:     icon,
			Title:    rn.ActorName,
			Subtitle: subtitleParts,
			Badge:    badge,
		},
		Content:      tuicore.CardContent{Text: content},
		ContentLinks: tuicore.ExtractContentLinks(content, rn.RepoURL, ""),
	}
}

// itemOfID returns the review item that an item ID names by its repository and hash, through resolve.RefKey.
func itemOfID(id string) (*review.ReviewItem, error) {
	key, ok := resolve.RefKey(id, "")
	if !ok {
		return nil, sql.ErrNoRows
	}
	return review.GetReviewItem(protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash})
}

// feedbackNavTarget navigates a feedback notification to the parent PR detail.
func feedbackNavTarget(id string) tuicore.Location {
	item, err := itemOfID(id)
	if err != nil || item.PullRequestHash == "" {
		return tuicore.LocDetail(id)
	}
	prRef := protocol.CreateRef(protocol.RefTypeCommit,
		item.PullRequestHash, item.PullRequestRepoURL, item.PullRequestBranch)
	loc := tuicore.LocReviewPRDetail(prRef)
	loc.Params["focusID"] = id
	return loc
}

// stateChangeNavTarget navigates a state-change notification to the canonical PR detail.
func stateChangeNavTarget(id string) tuicore.Location {
	parsed := protocol.ParseRef(id)
	if parsed.Value == "" {
		return tuicore.LocReviewPRDetail(id)
	}
	prRef := cache.ResolveRefToCanonical(id)
	if protocol.ParseRef(prRef).Value == parsed.Value {
		return tuicore.LocReviewPRDetail(id)
	}
	return tuicore.LocReviewPRDetail(prRef)
}

// prToCardOptions configures how a PullRequest is converted to a Card
type prToCardOptions struct {
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL string
	Workdir      string // for IsHeadUnpushed lookup; empty skips the glyph
}

// prToCardWithOptions converts a PullRequest to a Card with configuration options.
func prToCardWithOptions(pr review.PullRequest, opts prToCardOptions) tuicore.Card {
	icon := protocol.TypeGlyph("pull-request", string(pr.State))
	stateStr := string(pr.State)
	if pr.IsDraft {
		stateStr = "draft"
	}

	cardAuthor := pr.Author
	cardTime := pr.Timestamp
	if pr.OriginalAuthor != nil {
		cardAuthor = *pr.OriginalAuthor
		if !pr.OriginalTime.IsZero() {
			cardTime = pr.OriginalTime
		}
	}
	authorName := cardAuthor.Name
	if opts.ShowEmail && cardAuthor.Email != "" {
		authorName += " <" + cardAuthor.Email + ">"
	}
	if pr.Origin != nil {
		if a := tuicore.FormatOriginAuthorDisplay(pr.Origin, opts.ShowEmail); a != "" {
			authorName = a
		}
	}
	var subtitleParts []tuicore.HeaderPart
	if pr.Origin != nil {
		if b := tuicore.FormatOriginBadge(pr.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
	}
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: authorName})
	if pr.Origin != nil && pr.Origin.Time != "" {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatOriginTime(pr.Origin.Time)})
	} else if !cardTime.IsZero() {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(cardTime)})
	}
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: stateStr})

	if len(pr.DependsOn) > 0 {
		stacked := dependencyLocation(pr.DependsOn[0], pr.Repository)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: "stacked", Link: &stacked})
	}

	baseShort := shortenBranchRef(pr.Base)
	headShort := shortenBranchRef(pr.Head)
	if baseShort != "" && headShort != "" {
		subtitleParts = append(subtitleParts,
			tuicore.HeaderPart{Text: baseShort + " ←", Link: branchRefLocation(pr.Base, pr.Repository)},
			tuicore.HeaderPart{Text: headShort, Link: branchRefLocation(pr.Head, pr.Repository)})
	}
	if opts.Workdir != "" && review.IsHeadUnpushed(gitmsg.ReadWorkspace(opts.Workdir), pr) {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: "⚠ unpushed head"})
	}

	if pr.Comments > 0 {
		loc := tuicore.LocReviewPRDetail(pr.ID)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{
			Text: fmt.Sprintf("↩ %d", pr.Comments),
			Link: &loc,
		})
	}

	// Add review summary to subtitle
	summary := pr.ReviewSummary
	if summary.Approved > 0 || summary.ChangesRequested > 0 {
		parts := []string{}
		if summary.Approved > 0 {
			parts = append(parts, fmt.Sprintf("✓%d", summary.Approved))
		}
		if summary.ChangesRequested > 0 {
			parts = append(parts, fmt.Sprintf("✗%d", summary.ChangesRequested))
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: fmt.Sprintf("[%s]", strings.Join(parts, " "))})
	}
	prOriginURL := ""
	if pr.Origin != nil {
		prOriginURL = pr.Origin.URL
	}
	isWorkspace := opts.WorkspaceURL != "" && pr.Repository == opts.WorkspaceURL
	if ref := tuicore.BuildRef(pr.ID, pr.Repository, pr.Branch, isWorkspace); ref != "" {
		var refLink *tuicore.Location
		if !isWorkspace && pr.Repository != "" {
			loc := tuicore.LocRepository(pr.Repository, pr.Branch)
			refLink = &loc
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: refLink})
	}

	if prOriginURL != "" {
		loc := tuicore.Location{Path: prOriginURL}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: "↗", Link: &loc})
	}

	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:             icon,
			Title:            pr.Subject,
			Subtitle:         subtitleParts,
			IsEdited:         pr.IsEdited,
			HasProposedEdits: pr.HasProposedEdits,
			IsRetracted:      pr.IsRetracted,
		},
		Content:      tuicore.CardContent{Text: pr.Body},
		ContentLinks: tuicore.ExtractContentLinks(pr.Body, pr.Repository, ""),
	}
	for _, l := range pr.Labels {
		loc := tuicore.LocFacet("label", l)
		card.Stats = append(card.Stats, tuicore.CardStat{Text: l, Link: &loc})
	}
	prEmail := cardAuthor.Email
	if pr.Origin != nil && pr.Origin.AuthorEmail != "" {
		prEmail = pr.Origin.AuthorEmail
	}
	if opts.UserEmail != "" && strings.EqualFold(prEmail, opts.UserEmail) {
		card.Header.IsMe = true
	}
	if opts.WorkspaceURL != "" && pr.Repository == opts.WorkspaceURL {
		card.Header.IsOwnRepo = true
	}
	if pr.Repository != "" && prEmail != "" {
		card.Header.IsVerified = identity.IsVerifiedCommit(protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.ParseRef(pr.ID).Value}, prEmail)
	}
	return card
}

// feedbackCodeLocation is the Code view at the lines a feedback anchors to: a new line at the commit the feedback names, else the head tip, and an old line at the base tip. A commit opens in the workspace, whose object database holds the fetched head; a branch opens in its repository, a relative one in the repository of the pull request.
func feedbackCodeLocation(fb review.Feedback, pr *review.PullRequest) *tuicore.Location {
	if pr == nil || fb.File == "" {
		return nil
	}
	ref, at, line, end := pr.Head, fb.Commit, fb.NewLine, fb.NewLineEnd
	if at == "" {
		at = pr.HeadTip
	}
	if line <= 0 {
		ref, at, line, end = pr.Base, pr.BaseTip, fb.OldLine, fb.OldLineEnd
	}
	repoURL, branch := resolve.BranchTarget(ref, pr.Repository)
	if line <= 0 || branch == "" {
		return nil
	}
	if at != "" {
		loc := tuicore.LocRepoCode("", at, fb.File, line, end)
		return &loc
	}
	loc := tuicore.LocRepoCode(repoURL, branch, fb.File, line, end)
	return &loc
}

// feedbackToCard converts a review.Feedback to a Card for display; codeLoc, when set, links its file and lines.
func feedbackToCard(fb review.Feedback, userEmail string, isWorkspace bool, showEmail bool, codeLoc *tuicore.Location) tuicore.Card {
	icon := protocol.TypeGlyph("feedback", "")
	badge := ""
	switch fb.ReviewState {
	case review.ReviewStateApproved:
		icon = "✓"
		badge = "approved"
	case review.ReviewStateChangesRequested:
		icon = "✗"
		badge = "requested changes"
	}
	if fb.Suggestion {
		if badge != "" {
			badge += " [suggestion]"
		} else {
			badge = "[suggestion]"
		}
	}
	var subtitleParts []tuicore.HeaderPart
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(fb.Timestamp)})
	if fb.Comments > 0 {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: fmt.Sprintf("↩ %d", fb.Comments)})
	}
	if fb.File != "" {
		location := fb.File
		if fb.NewLine > 0 {
			location += fmt.Sprintf(":%d", fb.NewLine)
			if fb.NewLineEnd > 0 {
				location += fmt.Sprintf("-%d", fb.NewLineEnd)
			}
		} else if fb.OldLine > 0 {
			location += fmt.Sprintf(":%d (old)", fb.OldLine)
			if fb.OldLineEnd > 0 {
				location += fmt.Sprintf("-%d", fb.OldLineEnd)
			}
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: location, Link: codeLoc})
	}
	if ref := tuicore.BuildRef(fb.ID, fb.Repository, fb.Branch, isWorkspace); ref != "" {
		var refLink *tuicore.Location
		if !isWorkspace && fb.Repository != "" {
			loc := tuicore.LocRepository(fb.Repository, fb.Branch)
			refLink = &loc
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: refLink})
	}
	name := fb.Author.Name
	if showEmail && fb.Author.Email != "" {
		name += " <" + fb.Author.Email + ">"
	}
	var titleLink *tuicore.Location
	if fb.Author.Email != "" {
		loc := tuicore.LocSearchQuery("author:" + fb.Author.Email)
		titleLink = &loc
	}
	return tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:        icon,
			Title:       name,
			TitleLink:   titleLink,
			Subtitle:    subtitleParts,
			Badge:       badge,
			IsEdited:    fb.IsEdited,
			IsRetracted: fb.IsRetracted,
			IsMe:        userEmail != "" && strings.EqualFold(fb.Author.Email, userEmail),
			IsOwnRepo:   isWorkspace,
		},
		Content:      tuicore.CardContent{Text: fb.Content},
		ContentLinks: tuicore.ExtractContentLinks(fb.Content, fb.Repository, ""),
	}
}

// Register registers all review views with the host.
func Register(host tuicore.ViewHost) {
	state := host.State()
	host.AddView("/review/prs", newPRsView(state.Workdir))
	host.AddView("/review/pr", newPRDetailView(state.Workdir))
	host.AddView("/review/new-pr", newPRFormView(state.Workdir))
	host.AddView("/review/edit-pr", newPREditFormView(state.Workdir))
	host.AddView("/review/feedback", newFeedbackFormView(state.Workdir))
	host.AddView("/review/pr/history", newPRHistoryView(state.Workdir))
	host.AddView("/review/pr/history/diff", newPRHistoryDiffView(state.Workdir))
	host.AddView("/review/diff", newDiffView(state.Workdir))
	host.AddView("/review/pr/interdiff", newInterdiffView(state.Workdir))
}

// prCreatedMsg is sent when a pull request is created.
type prCreatedMsg struct {
	PR  review.PullRequest
	Err error
}

// prUpdatedMsg is sent when a pull request is updated. Warn carries a
// non-fatal follow-up problem (e.g. merged locally but the base push failed).
type prUpdatedMsg struct {
	PR      review.PullRequest
	Warn    string
	Err     error
	Adopted bool // the change adopted a registered fork's pull request
}

// prRetractedMsg is sent when a pull request is retracted.
type prRetractedMsg struct {
	ID  string
	Err error
}

// prStackUpdatedMsg is sent when a stack maintenance op (rebase-stack /
// sync-stack) finishes. Count is the number of PRs touched; PRID is the PR the
// op was launched from, so the detail view can reload after the change.
type prStackUpdatedMsg struct {
	Action string
	Count  int
	PRID   string
	Err    error
}

// feedbackCreatedMsg is sent when feedback is created on a pull request.
type feedbackCreatedMsg struct {
	Feedback review.Feedback
	PRID     string
	Err      error
}

// handleReviewMessages routes each review message to the handler that reports it.
func handleReviewMessages(msg tea.Msg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case prCreatedMsg:
		return handlePRCreated(msg, ctx)
	case prUpdatedMsg:
		return handlePRUpdated(msg, ctx)
	case prRetractedMsg:
		return handlePRRetracted(msg, ctx)
	case prStackUpdatedMsg:
		return handlePRStackUpdated(msg, ctx)
	case feedbackCreatedMsg:
		return handleFeedbackCreated(msg, ctx)
	case suggestionAppliedMsg:
		return handleSuggestionApplied(msg, ctx)
	}
	return false, nil
}

// handleSuggestionApplied reports which file the suggestion was written to, or logs the failure.
func handleSuggestionApplied(msg suggestionAppliedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityError, "Apply suggestion: "+msg.Err.Error(), "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
		return true, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Suggestion applied to %s", msg.File),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, msgCmd
}

// handlePRCreated reports the new pull request and opens its detail view.
func handlePRCreated(msg prCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityError, "PR create: "+msg.Err.Error(), "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(prCreatedText(msg.PR), tuicore.MessageTypeSuccess, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewPRDetail(msg.PR.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// prCreatedText is the status line of a new pull request, with the repository that it is for, as pr create prints it.
func prCreatedText(pr review.PullRequest) string {
	if repo, _ := resolve.BranchTarget(pr.Base, pr.Repository); repo != "" {
		return fmt.Sprintf("Created: %s, for %s", pr.Subject, repo)
	}
	return "Created: " + pr.Subject
}

// handlePRUpdated reports the update as created, merged or closed and reopens the detail view.
func handlePRUpdated(msg prUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityError, "PR update: "+msg.Err.Error(), "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	verb := "Updated"
	switch {
	case msg.Adopted:
		verb = "Adopted"
	case msg.PR.State == review.PRStateMerged:
		verb = "Merged"
	case msg.PR.State == review.PRStateClosed:
		verb = "Closed"
	}
	var msgCmd tea.Cmd
	if msg.Warn != "" {
		warnMsg := fmt.Sprintf("%s: %s (%s)", verb, msg.PR.Subject, msg.Warn)
		msgCmd = ctx.Host().SetMessageWithTimeout(warnMsg, tuicore.MessageTypeWarning, 8*time.Second)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityWarn, warnMsg, "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
	} else {
		msgCmd = ctx.Host().SetMessageWithTimeout(
			fmt.Sprintf("%s: %s", verb, msg.PR.Subject),
			tuicore.MessageTypeSuccess,
			5*time.Second,
		)
	}
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewPRDetail(msg.PR.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handlePRRetracted reports the retraction and navigates back.
func handlePRRetracted(msg prRetractedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return true, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout("Pull request retracted", tuicore.MessageTypeSuccess, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{Action: tuicore.NavBack}
	})
}

// handlePRStackUpdated reports how many stacked pull requests the operation touched.
func handlePRStackUpdated(msg prStackUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityError, "Stack: "+msg.Err.Error(), "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
		return true, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("%s %d PR(s) in stack", msg.Action, msg.Count),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewPRDetail(msg.PRID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleFeedbackCreated reports the feedback as submitted, approved or changes-requested and reopens the pull request.
func handleFeedbackCreated(msg feedbackCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		ctx.Host().State().AddLogEntry(tuicore.LogSeverityError, "Feedback: "+msg.Err.Error(), "review")
		ctx.Nav().SetErrorLogCount(ctx.Host().State().ErrorLogCount())
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	label := "Feedback submitted"
	switch msg.Feedback.ReviewState {
	case review.ReviewStateApproved:
		label = "Pull request approved"
	case review.ReviewStateChangesRequested:
		label = "Changes requested"
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(label, tuicore.MessageTypeSuccess, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewPRDetail(msg.PRID),
			Action:   tuicore.NavReplace,
		}
	})
}

// shortenBranchRef extracts the branch name from a local ref (#branch:main → main).
// Remote refs (url#branch:name) are returned as-is.
func shortenBranchRef(ref string) string {
	parsed := protocol.ParseRef(ref)
	if parsed.Type == protocol.RefTypeBranch && parsed.Repository == "" {
		return parsed.Value
	}
	return ref
}

// branchRefLocation resolves a base or head field of a pull request of prRepo to a navigable repository location.
func branchRefLocation(ref, prRepo string) *tuicore.Location {
	repoURL, branch := resolve.BranchTarget(ref, prRepo)
	if repoURL == "" || branch == "" {
		return nil
	}
	loc := tuicore.LocRepository(repoURL, branch)
	return &loc
}

// refreshCacheSize returns a command that recalculates cache size.
func refreshCacheSize(cacheDir string) tea.Cmd {
	return func() tea.Msg {
		if stats, err := cache.GetStats(cacheDir); err == nil {
			return tuicore.CacheSizeMsg{Size: cache.FormatBytes(stats.TotalBytes)}
		}
		return nil
	}
}
