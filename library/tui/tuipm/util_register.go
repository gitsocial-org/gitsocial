// util_register.go - PM extension view and message handler registration
package tuipm

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// init registers the PM views, card renderers, dimmed checkers, nav targets and message handler.
func init() {
	// Register view metadata for PM paths (enables ESC→GoBack and correct keybinding context)
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/board", Context: tuicore.PMBoard, Title: "Board", Icon: "▦", NavItemID: "pm.board"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/issues", Context: tuicore.PMIssues, Title: "Issues", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues", Component: "CardList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/issue", Context: tuicore.PMIssueDetail, Title: "Issue Detail", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/issue/history", Context: tuicore.PMIssueHistory, Title: "Issue History", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues", Component: "VersionPicker"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/issue/history/diff", Context: tuicore.PMIssueHistoryDiff, Title: "Issue Diff", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/new-issue", Context: tuicore.PMIssueDetail, Title: "New Issue", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/edit-issue", Context: tuicore.PMIssueDetail, Title: "Edit Issue", Icon: protocol.TypeGlyph("issue", ""), NavItemID: "pm.issues", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/milestones", Context: tuicore.PMMilestones, Title: "Milestones", Icon: protocol.TypeGlyph("milestone", ""), NavItemID: "pm.milestones", Component: "CardList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/milestone", Context: tuicore.PMMilestoneDetail, Title: "Milestone Detail", Icon: protocol.TypeGlyph("milestone", ""), Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/milestone/history", Context: tuicore.PMMilestoneHistory, Title: "Milestone History", Icon: protocol.TypeGlyph("milestone", ""), NavItemID: "pm.milestones", Component: "VersionPicker"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/milestone/history/diff", Context: tuicore.PMMilestoneHistoryDiff, Title: "Milestone Diff", Icon: protocol.TypeGlyph("milestone", ""), NavItemID: "pm.milestones"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/new-milestone", Context: tuicore.PMMilestoneDetail, Title: "New Milestone", Icon: protocol.TypeGlyph("milestone", ""), NavItemID: "pm.milestones", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/edit-milestone", Context: tuicore.PMMilestoneDetail, Title: "Edit Milestone", Icon: protocol.TypeGlyph("milestone", ""), NavItemID: "pm.milestones", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/sprints", Context: tuicore.PMSprints, Title: "Sprints", Icon: protocol.TypeGlyph("sprint", ""), NavItemID: "pm.sprints", Component: "CardList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/sprint", Context: tuicore.PMSprintDetail, Title: "Sprint Detail", Icon: protocol.TypeGlyph("sprint", ""), Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/sprint/history", Context: tuicore.PMSprintHistory, Title: "Sprint History", Icon: protocol.TypeGlyph("sprint", ""), NavItemID: "pm.sprints", Component: "VersionPicker"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/sprint/history/diff", Context: tuicore.PMSprintHistoryDiff, Title: "Sprint Diff", Icon: protocol.TypeGlyph("sprint", ""), NavItemID: "pm.sprints"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/new-sprint", Context: tuicore.PMSprintDetail, Title: "New Sprint", Icon: protocol.TypeGlyph("sprint", ""), NavItemID: "pm.sprints", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/edit-sprint", Context: tuicore.PMSprintDetail, Title: "Edit Sprint", Icon: protocol.TypeGlyph("sprint", ""), NavItemID: "pm.sprints", Component: "SectionList"})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/pm/config", Context: tuicore.PMConfig, Title: "PM Config", Icon: protocol.TypeGlyph("issue", "")})

	tuicore.RegisterMessageHandler(handlePMMessages)
	// Register nav targets for PM types
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "pm", Type: "issue"},
		func(id string) tuicore.Location { return tuicore.LocPMIssueDetail(id) },
	)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "pm", Type: "milestone"},
		func(id string) tuicore.Location { return tuicore.LocPMMilestoneDetail(id) },
	)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "pm", Type: "sprint"},
		func(id string) tuicore.Location { return tuicore.LocPMSprintDetail(id) },
	)

	// Register card renderers for PM types
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "pm", Type: "issue"},
		issueCardRenderer,
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "pm", Type: "milestone"},
		milestoneCardRenderer,
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "pm", Type: "sprint"},
		sprintCardRenderer,
	)
	for _, t := range []string{"issue-assigned", "issue-closed", "issue-reopened", "fork-issue"} {
		tuicore.RegisterCardRenderer(
			tuicore.ItemType{Extension: "pm", Type: t},
			pmNotificationCardRenderer,
		)
	}
	for _, t := range []string{"issue-closed", "issue-reopened"} {
		tuicore.RegisterNavTarget(
			tuicore.ItemType{Extension: "pm", Type: t},
			stateChangeIssueNavTarget,
		)
	}
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "pm", Type: "issue"},
		issueDimmedChecker,
	)
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "pm", Type: "milestone"},
		milestoneDimmedChecker,
	)
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "pm", Type: "sprint"},
		sprintDimmedChecker,
	)

}

// issueCardRenderer renders a PM issue to a Card.
func issueCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case issueItemData:
		return issueToCardWithOptions(d.Issue, issueToCardOptions{ShowEmail: d.ShowEmail, UserEmail: d.UserEmail, ContributorNames: d.ContributorNames})
	case pm.Issue:
		return issueToCardWithOptions(d, issueToCardOptions{})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid issue"}}
}

// milestoneCardRenderer renders a PM milestone to a Card.
func milestoneCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case milestoneItemData:
		return milestoneToCardWithOptions(d.Milestone, milestoneToCardOptions{UserEmail: d.UserEmail, ShowEmail: d.ShowEmail, WorkspaceURL: d.WorkspaceURL})
	case pm.Milestone:
		return milestoneToCardWithOptions(d, milestoneToCardOptions{})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid milestone"}}
}

// sprintCardRenderer renders a PM sprint to a Card.
func sprintCardRenderer(data any, resolver tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case sprintItemData:
		return sprintToCardWithOptions(d.Sprint, sprintToCardOptions{UserEmail: d.UserEmail, ShowEmail: d.ShowEmail, WorkspaceURL: d.WorkspaceURL})
	case pm.Sprint:
		return sprintToCardWithOptions(d, sprintToCardOptions{})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid sprint"}}
}

// issueDimmedChecker checks if an issue should be dimmed.
func issueDimmedChecker(data any) bool {
	switch d := data.(type) {
	case issueItemData:
		return d.Issue.State == pm.StateClosed || resolve.IsCanceled(string(d.Issue.State))
	case pm.Issue:
		return d.State == pm.StateClosed || resolve.IsCanceled(string(d.State))
	}
	return false
}

// milestoneDimmedChecker checks if a milestone should be dimmed.
func milestoneDimmedChecker(data any) bool {
	milestone, ok := data.(pm.Milestone)
	if !ok {
		return false
	}
	return milestone.State == pm.StateClosed || resolve.IsCanceled(string(milestone.State))
}

// sprintDimmedChecker checks if a sprint should be dimmed.
func sprintDimmedChecker(data any) bool {
	sprint, ok := data.(pm.Sprint)
	if !ok {
		return false
	}
	return sprint.State == pm.SprintStateCompleted || resolve.IsCanceled(string(sprint.State))
}

// pmNotificationCardRenderer renders a PM notification (e.g. issue-assigned) to a Card.
func pmNotificationCardRenderer(data any, _ tuicore.ItemResolver) tuicore.Card {
	pn, ok := data.(pm.PMNotification)
	if !ok {
		return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid notification"}}
	}
	badge := "assigned you"
	switch pn.Type {
	case "fork-issue":
		badge = "fork issue"
	case "issue-closed":
		badge = "closed"
	case "issue-reopened":
		badge = "reopened"
	}
	var subtitleParts []tuicore.HeaderPart
	subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(pn.Timestamp)})
	if pn.RepoURL != "" {
		repo := tuicore.LocRepository(pn.RepoURL, "")
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: protocol.GetFullDisplayName(pn.RepoURL), Link: &repo})
	}
	if pn.State != "" {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: pn.State})
	}
	return tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:     protocol.TypeGlyph("issue", pn.State),
			Title:    pn.ActorName,
			Subtitle: subtitleParts,
			Badge:    badge,
		},
		Content: tuicore.CardContent{Text: pn.Subject},
	}
}

// stateChangeIssueNavTarget navigates a state-change notification to the canonical issue detail.
func stateChangeIssueNavTarget(id string) tuicore.Location {
	parsed := protocol.ParseRef(id)
	if parsed.Value == "" {
		return tuicore.LocPMIssueDetail(id)
	}
	canonRepo, canonHash, canonBranch, err := cache.ResolveToCanonical(parsed.Repository, parsed.Value, parsed.Branch)
	if err != nil || canonHash == parsed.Value {
		return tuicore.LocPMIssueDetail(id)
	}
	issueRef := protocol.CreateRef(protocol.RefTypeCommit, canonHash, canonRepo, canonBranch)
	return tuicore.LocPMIssueDetail(issueRef)
}

// Register registers all PM views with the host.
func Register(host tuicore.ViewHost) {
	state := host.State()
	board := newBoardView(state.Workdir)
	issues := newIssuesView(state.Workdir)
	issueDetail := newIssueDetailView(state.Workdir)
	issueHistory := newIssueHistoryView(state.Workdir)
	issueHistoryDiff := newIssueHistoryDiffView(state.Workdir)
	issueFormView := newIssueFormView(state.Workdir)
	issueEditForm := newIssueEditFormView(state.Workdir)
	config := newConfigView(state.Workdir)
	milestones := newMilestonesView(state.Workdir)
	milestoneDetail := newMilestoneDetailView(state.Workdir)
	milestoneHistory := newMilestoneHistoryView(state.Workdir)
	milestoneHistoryDiff := newMilestoneHistoryDiffView(state.Workdir)
	milestoneFormView := newMilestoneFormView(state.Workdir)
	milestoneEditForm := newMilestoneEditFormView(state.Workdir)
	sprints := newSprintsView(state.Workdir)
	sprintDetail := newSprintDetailView(state.Workdir)
	sprintHistory := newSprintHistoryView(state.Workdir)
	sprintHistoryDiff := newSprintHistoryDiffView(state.Workdir)
	sprintFormView := newSprintFormView(state.Workdir)
	sprintEditForm := newSprintEditFormView(state.Workdir)
	host.AddView("/pm/board", board)
	host.AddView("/pm/issues", issues)
	host.AddView("/pm/issue", issueDetail)
	host.AddView("/pm/issue/history", issueHistory)
	host.AddView("/pm/issue/history/diff", issueHistoryDiff)
	host.AddView("/pm/new-issue", issueFormView)
	host.AddView("/pm/edit-issue", issueEditForm)
	host.AddView("/pm/config", config)
	host.AddView("/pm/milestones", milestones)
	host.AddView("/pm/milestone", milestoneDetail)
	host.AddView("/pm/milestone/history", milestoneHistory)
	host.AddView("/pm/milestone/history/diff", milestoneHistoryDiff)
	host.AddView("/pm/new-milestone", milestoneFormView)
	host.AddView("/pm/edit-milestone", milestoneEditForm)
	host.AddView("/pm/sprints", sprints)
	host.AddView("/pm/sprint", sprintDetail)
	host.AddView("/pm/sprint/history", sprintHistory)
	host.AddView("/pm/sprint/history/diff", sprintHistoryDiff)
	host.AddView("/pm/new-sprint", sprintFormView)
	host.AddView("/pm/edit-sprint", sprintEditForm)
}

// Message handlers

func handlePMMessages(msg tea.Msg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case issueCreatedMsg:
		return handleIssueCreated(msg, ctx)
	case issueUpdatedMsg:
		return handleIssueUpdated(msg, ctx)
	case milestoneCreatedMsg:
		return handleMilestoneCreated(msg, ctx)
	case sprintCreatedMsg:
		return handleSprintCreated(msg, ctx)
	case issueClosedMsg:
		return handleStateChange(msg.Err, "Issue closed", "Close proposed (awaiting acceptance)", msg.Proposed, ctx)
	case issueAdoptedMsg:
		return handleStateChange(msg.Err, "Issue adopted", "", false, ctx)
	case milestoneClosedMsg:
		return handleStateChange(msg.Err, "Milestone closed", "Close proposed (awaiting acceptance)", msg.Proposed, ctx)
	case sprintCompletedMsg:
		return handleStateChange(msg.Err, "Sprint completed", "Completion proposed (awaiting acceptance)", msg.Proposed, ctx)
	case milestoneUpdatedMsg:
		return handleMilestoneUpdated(msg, ctx)
	case sprintUpdatedMsg:
		return handleSprintUpdated(msg, ctx)
	case pmConfigSavedMsg:
		return handlePMConfigSaved(msg, ctx)
	case issueRetractedMsg:
		return handleRetract(msg.Err, msg.Proposed, "Issue retracted", "Retraction proposed (awaiting acceptance)", ctx)
	case milestoneRetractedMsg:
		return handleRetract(msg.Err, msg.Proposed, "Milestone retracted", "Retraction proposed (awaiting acceptance)", ctx)
	case sprintRetractedMsg:
		return handleRetract(msg.Err, msg.Proposed, "Sprint retracted", "Retraction proposed (awaiting acceptance)", ctx)
	}
	return false, nil
}

// handlePMConfigSaved refreshes the PM nav items after a saved config and leaves the message to the config view.
func handlePMConfigSaved(msg pmConfigSavedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err == "" {
		pm.UpdatePMNavItems(gitmsg.ReadWorkspace(ctx.Workdir()), ctx.Nav().Registry())
	}
	// Pass through to configView
	return false, nil
}

// handleIssueCreated reports the new issue, refreshing the board or list in place and otherwise opening its detail view.
func handleIssueCreated(msg issueCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Created: %s", msg.Issue.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	path := ctx.Router().Location().Path
	if path == "/pm/board" || path == "/pm/issues" {
		// Forward to active view so board/issues can refresh inline
		viewCmd := ctx.Host().Update(msg)
		return true, tea.Batch(msgCmd, viewCmd)
	}
	// Navigate to issue detail (board/issues will reload via Activate on back-navigation)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMIssueDetail(msg.Issue.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleMilestoneCreated reports the new milestone, refreshing the list in place and otherwise opening its detail view.
func handleMilestoneCreated(msg milestoneCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Created: %s", msg.Milestone.Title),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	if ctx.Router().Location().Path == "/pm/milestones" {
		// Forward to the active view so the list refreshes inline
		viewCmd := ctx.Host().Update(msg)
		return true, tea.Batch(msgCmd, viewCmd)
	}
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMMilestoneDetail(msg.Milestone.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleSprintCreated reports the new sprint, refreshing the list in place and otherwise opening its detail view.
func handleSprintCreated(msg sprintCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Created: %s", msg.Sprint.Title),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	if ctx.Router().Location().Path == "/pm/sprints" {
		// Forward to the active view so the list refreshes inline
		viewCmd := ctx.Host().Update(msg)
		return true, tea.Batch(msgCmd, viewCmd)
	}
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMSprintDetail(msg.Sprint.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleIssueUpdated reports the edit and reopens the issue detail view.
func handleIssueUpdated(msg issueUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Updated: %s", msg.Issue.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMIssueDetail(msg.Issue.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleMilestoneUpdated reports the edit and reopens the milestone detail view.
func handleMilestoneUpdated(msg milestoneUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Updated: %s", msg.Milestone.Title),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMMilestoneDetail(msg.Milestone.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleSprintUpdated reports the edit and reopens the sprint detail view.
func handleSprintUpdated(msg sprintUpdatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Updated: %s", msg.Sprint.Title),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocPMSprintDetail(msg.Sprint.ID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleStateChange shows a footer message for a close/complete action:
// appliedText when applied (own item), proposedText when it was a cross-repo
// proposal (fork item, inert until accepted).
func handleStateChange(err error, appliedText, proposedText string, proposed bool, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if err != nil {
		ctx.Host().SetMessage(err.Error(), tuicore.MessageTypeError)
		return true, nil
	}
	text := appliedText
	if proposed {
		text = proposedText
	}
	return true, ctx.Host().SetMessageWithTimeout(text, tuicore.MessageTypeSuccess, 5*time.Second)
}

// handleRetract shows footer feedback for a retract. An applied retract (own
// item) removes it, so we navigate back; a proposed retract (fork item) leaves
// the item in place and the view reloads itself, so we only show the message.
func handleRetract(err error, proposed bool, appliedText, proposedText string, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if err != nil {
		ctx.Host().SetMessage(err.Error(), tuicore.MessageTypeError)
		return true, nil
	}
	if proposed {
		return true, ctx.Host().SetMessageWithTimeout(proposedText, tuicore.MessageTypeSuccess, 5*time.Second)
	}
	msgCmd := ctx.Host().SetMessageWithTimeout(appliedText, tuicore.MessageTypeSuccess, 5*time.Second)
	return true, tea.Batch(msgCmd, func() tea.Msg {
		return tuicore.NavigateMsg{Action: tuicore.NavBack}
	})
}
