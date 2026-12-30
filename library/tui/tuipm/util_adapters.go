// util_adapters.go - Adapters bridging pm types to tuicore interfaces
package tuipm

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// labelStat is the stat of one label, linked to the label search.
func labelStat(label string) tuicore.CardStat {
	loc := tuicore.LocFacet("label", label)
	return tuicore.CardStat{Text: label, Link: &loc}
}

// issueToCardOptions configures how an Issue is converted to a Card
type issueToCardOptions struct {
	ShowEmail        bool
	UserEmail        string
	ContributorNames map[string]string
}

// issueItemData wraps an issue with user context for card rendering
type issueItemData struct {
	Issue            pm.Issue
	ShowEmail        bool
	UserEmail        string
	ContributorNames map[string]string
}

// stateOf returns a pm state, a canceled state in either spelling as canceled (resolve.IsCanceled).
func stateOf(state string) string {
	if resolve.IsCanceled(state) {
		return string(pm.StateCancelled)
	}
	return state
}

// issueToCardWithOptions converts a pm.Issue to a subject-first Card.
func issueToCardWithOptions(issue pm.Issue, opts issueToCardOptions) tuicore.Card {
	badge := ""
	switch pm.State(stateOf(string(issue.State))) {
	case pm.StateClosed:
		badge = "closed"
	case pm.StateCancelled:
		badge = "canceled"
	}
	isAssigned := false
	var stats []tuicore.CardStat
	for _, a := range issue.Assignees {
		label := a
		if opts.UserEmail != "" && resolve.SamePerson(a, opts.UserEmail) {
			isAssigned = true
			label = "me"
		} else if name, ok := opts.ContributorNames[resolve.PersonKey(a)]; ok {
			label = name
		}
		loc := tuicore.LocFacet("assignee", a)
		stats = append(stats, tuicore.CardStat{Text: "☛  " + label, Link: &loc})
	}
	if issue.Due != nil {
		stats = append(stats, tuicore.CardStat{Text: "due: " + issue.Due.Format("Jan 2")})
	}
	for _, l := range issue.Labels {
		stats = append(stats, labelStat(issueLabelToString(l)))
	}
	if issue.Comments > 0 {
		loc := tuicore.LocPMIssueDetail(issue.ID)
		stats = append(stats, tuicore.CardStat{Text: fmt.Sprintf("↩ %d", issue.Comments), Link: &loc})
	}
	if issue.IsUnpushed {
		if badge != "" {
			badge += " · ⇡"
		} else {
			badge = "⇡"
		}
	}
	// Build subtitle with origin info when present
	var subtitleParts []tuicore.HeaderPart
	if issue.Origin != nil {
		if b := tuicore.FormatOriginBadge(issue.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
		author := issue.Author.Name
		if opts.ShowEmail && issue.Author.Email != "" {
			author += " <" + issue.Author.Email + ">"
		}
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: author}, tuicore.HeaderPart{Text: tuicore.FormatTime(issue.Timestamp)})
	}
	if issue.Adopts != "" {
		adopted := "adopted from " + string(protocol.ParseRef(issue.Adopts).Repository)
		if issue.Author.Name != "" {
			adopted += " · " + issue.Author.Name
		}
		original := tuicore.LocPMIssueDetail(issue.Adopts)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: adopted, Link: &original})
	}
	if ref := tuicore.BuildRef(issue.ID, issue.Repository, issue.Branch, false); ref != "" {
		loc := tuicore.LocRepository(issue.Repository, issue.Branch)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: &loc})
	}
	var editor resolve.Author
	if issue.Editor != nil {
		editor = *issue.Editor
	}
	editedBy := tuicore.NameWithEmail(editor.Name, editor.Email, opts.ShowEmail)
	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Title:            issue.Subject,
			TitleIsSubject:   true,
			Subtitle:         subtitleParts,
			Badge:            badge,
			Icon:             protocol.TypeGlyph("issue", string(issue.State)),
			IsAssigned:       isAssigned,
			IsEdited:         issue.IsEdited,
			EditedBy:         editedBy,
			HasProposedEdits: issue.HasProposedEdits,
			IsRetracted:      issue.IsRetracted,
		},
		Stats: stats,
	}
	return card
}

// issuesToItems converts []pm.Issue to []tuicore.DisplayItem using universal Item
func issuesToItems(issues []pm.Issue, userEmail string, contributorNames map[string]string, showEmail bool) []tuicore.DisplayItem {
	items := make([]tuicore.DisplayItem, len(issues))
	keys := make([]protocol.CommitKey, len(issues))
	for i, issue := range issues {
		keys[i] = protocol.CommitKey{RepoURL: issue.Repository, Hash: protocol.RefHash(issue.ID)}
	}
	marks := identity.VerifiedItemBatch(keys)
	for i, issue := range issues {
		item := tuicore.NewItem(issue.ID, "pm", "issue", issue.Timestamp, issueItemData{
			Issue:            issue,
			ShowEmail:        showEmail,
			UserEmail:        userEmail,
			ContributorNames: contributorNames,
		})
		item.VerifiedEmail, item.EditorVerifiedEmail = marks[keys[i]].Author, marks[keys[i]].Editor
		if issue.Adopter != nil {
			item.AdopterName, item.AdopterVerifiedEmail = tuicore.NameWithEmail(issue.Adopter.Name, issue.Adopter.Email, showEmail), marks[keys[i]].Adopter
		}
		items[i] = item
	}
	return items
}

// milestoneToCardOptions configures how a Milestone is converted to a Card
type milestoneToCardOptions struct {
	FullTime     bool
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL protocol.RepoID
}

// milestoneToCardWithOptions converts a pm.Milestone to a Card with configuration options.
func milestoneToCardWithOptions(milestone pm.Milestone, opts milestoneToCardOptions) tuicore.Card {
	name := milestone.Author.Name
	if name == "" {
		name = "Anonymous"
	}
	if opts.ShowEmail && milestone.Author.Email != "" {
		name += " <" + milestone.Author.Email + ">"
	}
	var subtitleParts []tuicore.HeaderPart
	if milestone.Origin != nil {
		if b := tuicore.FormatOriginBadge(milestone.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
	}
	if opts.FullTime {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatFullTime(milestone.Timestamp)})
	} else {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(milestone.Timestamp)})
	}
	if ref := tuicore.BuildRef(milestone.ID, milestone.Repository, milestone.Branch, false); ref != "" {
		loc := tuicore.LocRepository(milestone.Repository, milestone.Branch)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: &loc})
	}
	badge := ""
	switch pm.State(stateOf(string(milestone.State))) {
	case pm.StateClosed:
		badge = "closed"
	case pm.StateCancelled:
		badge = "canceled"
	}
	var stats []tuicore.CardStat
	if milestone.Due != nil {
		stats = append(stats, tuicore.CardStat{Text: "due: " + milestone.Due.Format("2006-01-02")})
	}
	for _, l := range milestone.Labels {
		stats = append(stats, labelStat(l))
	}
	if milestone.IssueCount > 0 {
		stats = append(stats, tuicore.CardStat{Text: fmt.Sprintf("%d/%d issues", milestone.ClosedCount, milestone.IssueCount)})
	}
	if milestone.IsUnpushed {
		if badge != "" {
			badge += " · ⇡"
		} else {
			badge = "⇡"
		}
	}
	var titleLink *tuicore.Location
	if milestone.Author.Email != "" {
		loc := tuicore.LocSearchQuery("author:" + milestone.Author.Email)
		titleLink = &loc
	}
	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Title:            name,
			TitleLink:        titleLink,
			Subtitle:         subtitleParts,
			Badge:            badge,
			Icon:             protocol.TypeGlyph("milestone", string(milestone.State)),
			IsEdited:         milestone.IsEdited,
			HasProposedEdits: milestone.HasProposedEdits,
			IsRetracted:      milestone.IsRetracted,
		},
		Content: tuicore.CardContent{
			Text: milestone.Subject,
		},
		Stats: stats,
	}
	if opts.UserEmail != "" && resolve.SamePerson(milestone.Author.Email, opts.UserEmail) {
		card.Header.IsMe = true
	}
	if opts.WorkspaceURL != "" && milestone.Repository == opts.WorkspaceURL {
		card.Header.IsOwnRepo = true
	}
	return card
}

// milestoneItemData wraps a milestone with display context for card rendering
type milestoneItemData struct {
	Milestone    pm.Milestone
	UserEmail    string
	ShowEmail    bool
	WorkspaceURL protocol.RepoID
}

// milestonesToItems converts []pm.Milestone to []tuicore.DisplayItem using universal Item
func milestonesToItems(milestones []pm.Milestone, userEmail string, showEmail bool, workspaceURL protocol.RepoID) []tuicore.DisplayItem {
	items := make([]tuicore.DisplayItem, len(milestones))
	keys := make([]protocol.CommitKey, len(milestones))
	for i, m := range milestones {
		keys[i] = protocol.CommitKey{RepoURL: m.Repository, Hash: protocol.RefHash(m.ID)}
	}
	marks := identity.VerifiedItemBatch(keys)
	for i, m := range milestones {
		item := tuicore.NewItem(m.ID, "pm", "milestone", m.Timestamp, milestoneItemData{
			Milestone:    m,
			UserEmail:    userEmail,
			ShowEmail:    showEmail,
			WorkspaceURL: workspaceURL,
		})
		item.VerifiedEmail = identity.AuthorMarkWithNoEditor(marks[keys[i]])
		items[i] = item
	}
	return items
}

// sprintToCardOptions configures how a Sprint is converted to a Card
type sprintToCardOptions struct {
	FullTime     bool
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL protocol.RepoID
}

// sprintToCardWithOptions converts a pm.Sprint to a Card with configuration options.
func sprintToCardWithOptions(sprint pm.Sprint, opts sprintToCardOptions) tuicore.Card {
	name := sprint.Author.Name
	if name == "" {
		name = "Anonymous"
	}
	if opts.ShowEmail && sprint.Author.Email != "" {
		name += " <" + sprint.Author.Email + ">"
	}
	var subtitleParts []tuicore.HeaderPart
	if sprint.Origin != nil {
		if b := tuicore.FormatOriginBadge(sprint.Origin); b != "" {
			subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: b})
		}
	}
	if opts.FullTime {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatFullTime(sprint.Timestamp)})
	} else {
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: tuicore.FormatTime(sprint.Timestamp)})
	}
	if ref := tuicore.BuildRef(sprint.ID, sprint.Repository, sprint.Branch, false); ref != "" {
		loc := tuicore.LocRepository(sprint.Repository, sprint.Branch)
		subtitleParts = append(subtitleParts, tuicore.HeaderPart{Text: ref, Link: &loc})
	}
	badge := ""
	switch pm.SprintState(stateOf(string(sprint.State))) {
	case pm.SprintStateActive:
		badge = "active"
	case pm.SprintStateCompleted:
		badge = "completed"
	case pm.SprintStateCancelled:
		badge = "canceled"
	}
	var stats []tuicore.CardStat
	dateRange := fmt.Sprintf("%s - %s", sprint.Start.Format("Jan 2, 2006"), sprint.End.Format("Jan 2, 2006"))
	stats = append(stats, tuicore.CardStat{Text: dateRange})
	for _, l := range sprint.Labels {
		stats = append(stats, labelStat(l))
	}
	if sprint.IssueCount > 0 {
		stats = append(stats, tuicore.CardStat{Text: fmt.Sprintf("%d/%d issues", sprint.ClosedCount, sprint.IssueCount)})
	}
	if sprint.IsUnpushed {
		if badge != "" {
			badge += " · ⇡"
		} else {
			badge = "⇡"
		}
	}
	var titleLink *tuicore.Location
	if sprint.Author.Email != "" {
		loc := tuicore.LocSearchQuery("author:" + sprint.Author.Email)
		titleLink = &loc
	}
	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Title:            name,
			TitleLink:        titleLink,
			Subtitle:         subtitleParts,
			Badge:            badge,
			Icon:             protocol.TypeGlyph("sprint", string(sprint.State)),
			IsEdited:         sprint.IsEdited,
			HasProposedEdits: sprint.HasProposedEdits,
			IsRetracted:      sprint.IsRetracted,
		},
		Content: tuicore.CardContent{
			Text: sprint.Subject,
		},
		Stats: stats,
	}
	if opts.UserEmail != "" && resolve.SamePerson(sprint.Author.Email, opts.UserEmail) {
		card.Header.IsMe = true
	}
	if opts.WorkspaceURL != "" && sprint.Repository == opts.WorkspaceURL {
		card.Header.IsOwnRepo = true
	}
	return card
}

// sprintItemData wraps a sprint with display context for card rendering
type sprintItemData struct {
	Sprint       pm.Sprint
	UserEmail    string
	ShowEmail    bool
	WorkspaceURL protocol.RepoID
}

// sprintsToItems converts []pm.Sprint to []tuicore.DisplayItem using universal Item
func sprintsToItems(sprints []pm.Sprint, userEmail string, showEmail bool, workspaceURL protocol.RepoID) []tuicore.DisplayItem {
	items := make([]tuicore.DisplayItem, len(sprints))
	keys := make([]protocol.CommitKey, len(sprints))
	for i, s := range sprints {
		keys[i] = protocol.CommitKey{RepoURL: s.Repository, Hash: protocol.RefHash(s.ID)}
	}
	marks := identity.VerifiedItemBatch(keys)
	for i, s := range sprints {
		item := tuicore.NewItem(s.ID, "pm", "sprint", s.Timestamp, sprintItemData{
			Sprint:       s,
			UserEmail:    userEmail,
			ShowEmail:    showEmail,
			WorkspaceURL: workspaceURL,
		})
		item.VerifiedEmail = identity.AuthorMarkWithNoEditor(marks[keys[i]])
		items[i] = item
	}
	return items
}
