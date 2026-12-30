// version_item_issue.go - Issue-specific VersionItem rendering the real issue hero card.
package tuipm

import (
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// issueVersionItem is a version row that holds the issue of that version, which the load rebuilt.
type issueVersionItem struct {
	tuicore.MessageVersionItem
	issue            *pm.Issue
	milestone        *pm.Milestone
	sprint           *pm.Sprint
	parent           *pm.Issue
	linked           map[protocol.CommitKey]pm.PMItem
	contributorNames map[string]string
}

// reconstructIssueVersion rebuilds the issue at a version and reads its parent, milestone, sprint and links.
func reconstructIssueVersion(base tuicore.MessageVersionItem, contributorNames map[string]string) issueVersionItem {
	row := base.Row()
	msg := &protocol.Message{Header: protocol.Header{Ext: "pm", Fields: base.Version.Fields}}
	item := pm.MessageToPMItem(msg, row)
	item.Content = base.Version.Content
	item.AuthorName = base.Version.Author.Name
	item.AuthorEmail = base.Version.Author.Email
	item.Timestamp = base.Version.Timestamp
	item.IsRetracted = base.Version.IsRetracted
	issue := pm.PMItemToIssue(item)
	// Links come from the versioned header fields, not the live pm_links table
	// (which holds current state plus reverse edges the message never carried).
	issue.Blocks = pm.ParseRefList(base.Version.Fields["blocks"], row.RepoURL, row.Branch)
	issue.BlockedBy = pm.ParseRefList(base.Version.Fields["blocked-by"], row.RepoURL, row.Branch)
	issue.Related = pm.ParseRefList(base.Version.Fields["related"], row.RepoURL, row.Branch)
	v := issueVersionItem{MessageVersionItem: base, issue: &issue, linked: linkedItems(&issue), contributorNames: contributorNames}
	if issue.Milestone != nil {
		if it, err := pm.GetPMItem(protocol.CommitKey{RepoURL: issue.Milestone.RepoURL, Hash: issue.Milestone.Hash}); err == nil {
			m := pm.PMItemToMilestone(*it)
			v.milestone = &m
		}
	}
	if issue.Sprint != nil {
		if it, err := pm.GetPMItem(protocol.CommitKey{RepoURL: issue.Sprint.RepoURL, Hash: issue.Sprint.Hash}); err == nil {
			s := pm.PMItemToSprint(*it)
			v.sprint = &s
		}
	}
	// Parent/root are versioned header fields; resolve to the current issue for
	// a friendly subject (a direct child's root IS its parent, GITPM.md §1.7).
	v.parent = resolveParentIssue(&issue)
	return v
}

// RenderDetail renders this version through the real issue hero card in version mode.
func (i issueVersionItem) RenderDetail(width int) string {
	lines := renderIssueCard(i.issue, i.milestone, i.sprint, i.parent, i.contributorNames, width, false, "", nil, issueCardOptions{
		version:       true,
		versionAuthor: i.AuthorDisplay(i.ShowEmail),
		versionTime:   i.Version.Timestamp,
		linked:        i.linked,
	})
	return strings.Join(lines, "\n")
}

// loadIssueHistory fetches the issue edit history and rebuilds the issue at each version for the hero card (list entries stay generic).
func loadIssueHistory(ctx tuicore.HistoryLoadContext) ([]tuicore.VersionItem, error) {
	contributorNames := buildContributorNameMap(ctx.Workspace.RepoURL)
	return tuicore.LoadMessageHistory(ctx, "pm", func(base tuicore.MessageVersionItem) tuicore.VersionItem {
		return reconstructIssueVersion(base, contributorNames)
	})
}
