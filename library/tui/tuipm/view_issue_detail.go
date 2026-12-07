// view_issue_detail.go - Issue detail view with metadata and comments
package tuipm

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// issueDetailView displays a single issue with metadata and comments.
type issueDetailView struct {
	workdir          string
	ws               gitmsg.Workspace // the value of the last load
	width            int
	height           int
	issueID          string
	issue            *pm.Issue
	adoptable        bool // a registered fork's issue, read once per load since the check reads the fork registry
	milestone        *pm.Milestone
	sprint           *pm.Sprint
	parent           *pm.Issue
	children         []pm.Issue
	comments         []social.Post
	trailerRefs      []cache.TrailerRef
	linked           map[protocol.CommitKey]pm.PMItem // the item of each link, from the last load
	loaded           bool
	userEmail        string
	showEmail        bool
	workspaceURL     protocol.RepoID
	focusID          string
	contributorNames map[string]string
	showRaw          bool
	confirm          tuicore.ConfirmDialog
	sectionList      *tuicore.SectionList
	sourceIndex      int
	sourceTotal      int
}

// newIssueDetailView creates a new issue detail view.
func newIssueDetailView(workdir string) *issueDetailView {
	return &issueDetailView{
		workdir:     workdir,
		sectionList: tuicore.NewSectionList(),
	}
}

// SetSize sets the view dimensions.
func (v *issueDetailView) SetSize(w, h int) {
	v.width = w
	v.height = h - 3
	v.sectionList.SetSize(w, h-3)
}

// Activate loads the issue data.
func (v *issueDetailView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	v.confirm.Reset()
	v.issueID = state.Router.Location().Param("issueID")
	v.focusID = state.Router.Location().Param("focusID")
	v.loaded = false
	v.issue = nil
	v.milestone = nil
	v.sprint = nil
	v.parent = nil
	v.children = nil
	v.comments = nil
	v.showRaw = false
	v.sectionList.Reset()
	if state.DetailSource != nil {
		v.sourceIndex = state.DetailSource.Index
		v.sourceTotal = state.DetailSource.Total
		if state.DetailSource.SearchQuery != "" {
			v.sectionList.SetHighlightQuery(tuicore.ExtractSearchTerms(state.DetailSource.SearchQuery))
		}
	} else {
		v.sourceIndex = 0
		v.sourceTotal = 0
		v.sectionList.SetHighlightQuery("")
	}
	return v.loadIssue()
}

// Refresh loads the issue again and keeps the selected row and the scroll.
func (v *issueDetailView) Refresh(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	return v.loadIssue()
}

// loadIssue fetches the issue with its comments, milestone, sprint, parent and sub-issues.
func (v *issueDetailView) loadIssue() tea.Cmd {
	issueID := v.issueID
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := pm.GetIssue(ws, issueID)
		if !result.Success {
			return issueDetailLoadedMsg{Err: fmt.Errorf("issue not found: %s", issueID)}
		}
		issue := result.Data
		branch := pm.PMBranch
		unpushed, _ := git.GetUnpushedCommits(workdir, branch)
		ref := protocol.ParseRef(issue.ID)
		if _, ok := unpushed[ref.Value]; ok {
			issue.IsUnpushed = true
		}
		commentsResult := pm.GetItemComments(ws, issue.ID)
		var comments []social.Post
		if commentsResult.Success {
			comments = commentsResult.Data
		}
		var milestone *pm.Milestone
		var sprint *pm.Sprint
		if issue.Milestone != nil {
			mRef := protocol.CreateRef(protocol.RefTypeCommit, issue.Milestone.Hash, issue.Milestone.RepoURL, issue.Milestone.Branch)
			if res := pm.GetMilestone(ws, mRef); res.Success {
				milestone = &res.Data
			}
		}
		if issue.Sprint != nil {
			sRef := protocol.CreateRef(protocol.RefTypeCommit, issue.Sprint.Hash, issue.Sprint.RepoURL, issue.Sprint.Branch)
			if res := pm.GetSprint(ws, sRef); res.Success {
				sprint = &res.Data
			}
		}
		parent := resolveParentIssue(&issue)
		var children []pm.Issue
		iref := protocol.ParseRef(issue.ID)
		if res := pm.GetChildIssues(protocol.CommitKey{RepoURL: issue.Repository, Hash: iref.Value}); res.Success {
			children = res.Data
		}
		contributorNames := buildContributorNameMap(ws.RepoURL)
		trailerRefs, _ := cache.GetTrailerRefsTo(protocol.CommitKey{RepoURL: iref.Repository, Hash: iref.Value}) // no rows on a read error, as before the links
		return issueDetailLoadedMsg{Workspace: ws, Issue: &issue, Comments: comments, Milestone: milestone, Sprint: sprint, Parent: parent, Children: children, ContributorNames: contributorNames, TrailerRefs: trailerRefs, Linked: linkedItems(&issue)}
	}
}

// issueDetailLoadedMsg signals that the issue has been loaded.
type issueDetailLoadedMsg struct {
	Workspace        gitmsg.Workspace
	Issue            *pm.Issue
	Milestone        *pm.Milestone
	Sprint           *pm.Sprint
	Parent           *pm.Issue
	Children         []pm.Issue
	Comments         []social.Post
	ContributorNames map[string]string
	TrailerRefs      []cache.TrailerRef
	Linked           map[protocol.CommitKey]pm.PMItem
	Err              error
}

// resolveParentIssue resolves the display parent of an issue at current state:
// the explicit parent when nested, else the root (a direct child's root IS its
// parent, GITPM.md §1.7). Returns nil when the issue has no hierarchy. When the
// referenced issue can't be resolved, a stub carrying just the ref is returned
// so the card can fall back to a short-ref display with a working anchor.
func resolveParentIssue(issue *pm.Issue) *pm.Issue {
	var ref *protocol.ResolvedRef
	if issue.Parent != nil {
		ref = issue.Parent
	} else if issue.Root != nil {
		ref = issue.Root
	}
	if ref == nil {
		return nil
	}
	if it, err := pm.GetPMItem(protocol.CommitKey{RepoURL: ref.RepoURL, Hash: ref.Hash}); err == nil {
		p := pm.PMItemToIssue(*it)
		return &p
	}
	return &pm.Issue{
		ID:         protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch),
		Repository: ref.RepoURL,
		Branch:     ref.Branch,
	}
}

// Update handles messages.
func (v *issueDetailView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case issueDetailLoadedMsg:
		v.loaded = true
		if msg.Err != nil {
			v.issue = nil
		}
		if msg.Err == nil {
			v.ws, v.userEmail, v.workspaceURL = msg.Workspace, msg.Workspace.Email, msg.Workspace.RepoURL
			v.issue = msg.Issue
			v.adoptable = v.issue != nil && v.issue.Repository != v.workspaceURL && gitmsg.IsWorkspaceOrFork(v.ws, v.issue.Repository)
			v.milestone = msg.Milestone
			v.sprint = msg.Sprint
			v.parent = msg.Parent
			v.children = msg.Children
			for i := range msg.Comments {
				if msg.Comments[i].Repository == v.workspaceURL {
					msg.Comments[i].Display.IsWorkspacePost = true
				}
			}
			v.comments = msg.Comments
			v.contributorNames = msg.ContributorNames
			v.trailerRefs, v.linked = msg.TrailerRefs, msg.Linked
			v.buildSections()
			if v.focusID != "" {
				for i, c := range v.comments {
					if c.ID == v.focusID {
						v.sectionList.SetSelected(1 + i)
						break
					}
				}
				v.focusID = ""
			}
		}
		return nil
	case tea.KeyPressMsg, tea.MouseMsg:
		if key, ok := msg.(tea.KeyPressMsg); ok {
			if handled, cmd := v.confirm.HandleKey(key.String()); handled {
				return cmd
			}
		}
		consumed, cmd := v.sectionList.Update(msg)
		if consumed {
			return cmd
		}
		if key, ok := msg.(tea.KeyPressMsg); ok {
			switch key.String() {
			case "m":
				if v.milestone != nil {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocPMMilestoneDetail(v.milestone.ID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "s":
				if v.sprint != nil {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocPMSprintDetail(v.sprint.ID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "e":
				if v.issue != nil {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocPMEditIssue(v.issue.ID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "h":
				if v.issue != nil && (v.issue.IsEdited || v.issue.HasProposedEdits) {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocPMIssueHistory(v.issue.ID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "c":
				if v.issue != nil {
					issueID := v.issue.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocSocialPostForm("comment", issueID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "n":
				if v.issue != nil && v.issue.Repository == v.workspaceURL {
					issueID := v.issue.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocPMNewSubIssue(issueID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "C":
				if v.issue != nil && v.issue.State == pm.StateOpen {
					// A registered fork's issue is adopted by the close; any other repository's gets a proposal.
					foreign := v.issue.Repository != v.workspaceURL
					proposed := foreign && !gitmsg.IsWorkspaceOrFork(v.ws, v.issue.Repository)
					prompt := "Close this issue?"
					if proposed {
						prompt = "Propose closing this issue on " + protocol.GetDisplayName(string(v.issue.Repository)) + "?"
					} else if foreign {
						prompt = "Adopt and close this issue from " + protocol.GetDisplayName(string(v.issue.Repository)) + "?"
					}
					v.confirm.Show(prompt, false, func() tea.Cmd { return v.closeIssue(proposed) })
					return nil
				}
			case "A":
				if v.issue != nil && v.adoptable {
					v.confirm.Show("Adopt this issue from "+protocol.GetDisplayName(string(v.issue.Repository))+"?", false, v.adoptIssue)
					return nil
				}
			case "left":
				return v.navigateSource(state, -1)
			case "right":
				return v.navigateSource(state, 1)
			case "X":
				if v.issue != nil {
					proposed := v.issue.Repository != v.workspaceURL
					prompt := "Retract this issue?"
					if proposed {
						prompt = "Propose retracting this issue on " + protocol.GetDisplayName(string(v.issue.Repository)) + "?"
					}
					v.confirm.Show(prompt, false, func() tea.Cmd { return v.doRetract(proposed) })
					return nil
				}
			}
		}
	}
	if v.sectionList.IsInputActive() {
		return v.sectionList.UpdateSearchInput(msg)
	}
	return nil
}

// buildSections lays the view out as the issue card, then its sub-issues, then its comments.
func (v *issueDetailView) buildSections() {
	var sections []tuicore.Section
	// Hero section (no label) — the issue card
	issue := v.issue
	milestone := v.milestone
	sprint := v.sprint
	parent := v.parent
	contributorNames := v.contributorNames
	trailerRefs := v.trailerRefs
	linked := v.linked
	sections = append(sections, tuicore.Section{
		Items: []tuicore.SectionItem{{
			Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
				lines := renderIssueCard(issue, milestone, sprint, parent, contributorNames, width, selected, searchQuery, anchors, issueCardOptions{showRaw: v.showRaw, showEmail: v.showEmail, trailerRefs: trailerRefs, linked: linked})
				if issue.HasProposedEdits {
					banner := "✎  Proposed edits from another repo (press h to review)"
					if issue.Repository != v.workspaceURL {
						banner = "✎  Proposed edits not yet accepted by the owner (press h to view)"
					}
					lines = append([]string{
						tuicore.Warning.Render(banner),
						"",
					}, lines...)
				}
				return lines
			},
			SearchText: func() string { return issue.Subject + " " + issue.Body },
			// Links lists the anchors of renderIssueCard in the order they are marked.
			Links: func() []tuicore.CardLink {
				links := tuicore.MentionLinks(issue.Subject)
				if issue.Origin != nil && issue.Origin.URL != "" {
					links = append(links, tuicore.CardLink{Label: "Source", Location: tuicore.Location{Path: issue.Origin.URL}})
				}
				if issue.Adopts != "" {
					links = append(links, tuicore.CardLink{Label: "Adopted from", Location: tuicore.LocPMIssueDetail(issue.Adopts)})
				}
				for _, a := range issue.Assignees {
					links = append(links, tuicore.CardLink{Label: a, Location: tuicore.LocFacet("assignee", a)})
				}
				if parent != nil {
					links = append(links, tuicore.CardLink{Label: "parent", Location: tuicore.LocPMIssueDetail(parent.ID)})
				}
				if milestone != nil {
					links = append(links, tuicore.CardLink{Label: "milestone", Location: tuicore.LocPMMilestoneDetail(milestone.ID)})
				}
				if sprint != nil {
					links = append(links, tuicore.CardLink{Label: "sprint", Location: tuicore.LocPMSprintDetail(sprint.ID)})
				}
				for _, ref := range issue.Blocks {
					refID := protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
					links = append(links, tuicore.CardLink{Label: "blocks", Location: tuicore.LocPMIssueDetail(refID)})
				}
				for _, ref := range issue.BlockedBy {
					refID := protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
					links = append(links, tuicore.CardLink{Label: "blocked-by", Location: tuicore.LocPMIssueDetail(refID)})
				}
				for _, ref := range issue.Related {
					refID := protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
					links = append(links, tuicore.CardLink{Label: "related", Location: tuicore.LocPMIssueDetail(refID)})
				}
				for _, l := range issue.Labels {
					label := issueLabelToString(l)
					links = append(links, tuicore.CardLink{Label: label, Location: tuicore.LocFacet("label", label)})
				}
				links = append(links, tuicore.TrailerRefLinks(trailerRefs)...)
				links = append(links, tuicore.ExtractContentLinks(issue.Body, issue.Repository, "")...)
				return links
			},
		}},
	})
	// Sub-issues section (current-state children; absent in version mode, which
	// renders only the hero card).
	if len(v.children) > 0 {
		open, closed := 0, 0
		for _, ch := range v.children {
			if ch.State == pm.StateClosed {
				closed++
			} else {
				open++
			}
		}
		label := fmt.Sprintf(" Sub-issues (%d open, %d closed)", open, closed)
		items := make([]tuicore.SectionItem, 0, len(v.children))
		for _, child := range v.children {
			child := child
			childID := child.ID
			items = append(items, tuicore.SectionItem{
				Key: childID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					return renderChildRow(child, selected, searchQuery)
				},
				SearchText: func() string { return child.Subject },
				OnActivate: func() tea.Cmd {
					return func() tea.Msg {
						return tuicore.NavigateMsg{Location: tuicore.LocPMIssueDetail(childID), Action: tuicore.NavPush}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	// Comments section
	if len(v.comments) > 0 {
		label := fmt.Sprintf(" Comments (%d)", len(v.comments))
		items := make([]tuicore.SectionItem, 0, len(v.comments))
		for i, comment := range v.comments {
			comment := comment
			isLast := i == len(v.comments)-1
			nextDepth := 0
			if !isLast {
				nextDepth = v.comments[i+1].Depth
			}
			commentID := comment.ID
			items = append(items, tuicore.SectionItem{
				Key: commentID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					lines := tuisocial.RenderCommentCard(comment, width, selected, searchQuery, v.userEmail, v.showEmail, anchors)
					if !isLast {
						lines = append(lines, "", tuicore.RenderItemSeparator(width, nextDepth), "")
					}
					return lines
				},
				SearchText: func() string { return comment.Content },
				Links: func() []tuicore.CardLink {
					card := tuisocial.PostToCardWithOptions(comment, nil, tuisocial.PostToCardOptions{SkipNested: true, UserEmail: v.userEmail, ShowEmail: v.showEmail})
					return card.AllLinks()
				},
				OnActivate: func() tea.Cmd {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocDetail(commentID),
							Action:   tuicore.NavPush,
						}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	v.sectionList.ReplaceSections(sections)
}

// closeIssue closes the issue and reloads it, or opens the copy when the close adopted a fork's issue.
func (v *issueDetailView) closeIssue(proposed bool) tea.Cmd {
	issueID, workdir := v.issue.ID, v.workdir
	adopted := ""
	return tea.Sequence(
		func() tea.Msg {
			result := pm.CloseIssue(gitmsg.ReadWorkspace(workdir), issueID)
			if !result.Success {
				return issueClosedMsg{ID: issueID, Proposed: proposed, Err: fmt.Errorf("%s", result.Error.Text())}
			}
			if result.Data.ID != issueID {
				adopted = result.Data.ID
			}
			return issueClosedMsg{ID: result.Data.ID, Proposed: proposed}
		},
		func() tea.Msg {
			if adopted != "" {
				return tuicore.NavigateMsg{Location: tuicore.LocPMIssueDetail(adopted), Action: tuicore.NavReplace}
			}
			return v.loadIssue()()
		},
	)
}

// adoptIssue adopts a registered fork's issue and opens the workspace copy.
func (v *issueDetailView) adoptIssue() tea.Cmd {
	issueID, workdir := v.issue.ID, v.workdir
	adopted := ""
	return tea.Sequence(
		func() tea.Msg {
			result := pm.AdoptIssue(gitmsg.ReadWorkspace(workdir), issueID)
			if !result.Success {
				return issueAdoptedMsg{ID: issueID, Err: fmt.Errorf("%s", result.Error.Text())}
			}
			adopted = result.Data.ID
			return issueAdoptedMsg{ID: adopted}
		},
		func() tea.Msg {
			if adopted == "" {
				return nil
			}
			return tuicore.NavigateMsg{Location: tuicore.LocPMIssueDetail(adopted), Action: tuicore.NavReplace}
		},
	)
}

// doRetract retracts the issue, reloading it when the retraction is only a proposal.
func (v *issueDetailView) doRetract(proposed bool) tea.Cmd {
	issueID := v.issue.ID
	workdir := v.workdir
	retract := func() tea.Msg {
		result := pm.RetractIssue(gitmsg.ReadWorkspace(workdir), issueID)
		if !result.Success {
			return issueRetractedMsg{ID: issueID, Proposed: proposed, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return issueRetractedMsg{ID: issueID, Proposed: proposed}
	}
	if proposed {
		return tea.Sequence(retract, v.loadIssue())
	}
	return retract
}

// navigateSource navigates to adjacent items in the source list.
func (v *issueDetailView) navigateSource(state *tuicore.State, offset int) tea.Cmd {
	if state.DetailSource == nil {
		return nil
	}
	return func() tea.Msg {
		return tuicore.SourceNavigateMsg{Offset: offset, MakeLocation: tuicore.LocPMIssueDetail}
	}
}

// SectionList returns the section list the view renders, for the anchor order test.
func (v *issueDetailView) SectionList() *tuicore.SectionList {
	return v.sectionList
}

// IsInputActive returns true when confirmation or search input is active.
func (v *issueDetailView) IsInputActive() bool {
	return v.confirm.IsActive() || v.sectionList.IsInputActive()
}

// Render renders the issue detail view.
func (v *issueDetailView) Render(state *tuicore.State) string {
	if v.issue != nil && v.issue.IsRetracted {
		state.BorderVariant = "warning"
	}
	wrapper := tuicore.NewViewWrapper(state)
	var content string
	if !v.loaded {
		content = "Loading issue..."
	} else if v.issue == nil {
		content = tuicore.Dim.Render("  Issue not found")
	} else {
		content = v.sectionList.View()
	}
	exclude := map[string]bool{}
	if v.issue == nil || (!v.issue.IsEdited && !v.issue.HasProposedEdits) {
		exclude["h"] = true
	}
	if v.issue == nil || v.issue.Repository != v.workspaceURL {
		exclude["n"] = true
	}
	if v.milestone == nil {
		exclude["m"] = true
	}
	if v.sprint == nil {
		exclude["s"] = true
	}
	var footer string
	if v.sectionList.IsSearchActive() {
		footer = v.sectionList.SearchFooter(wrapper.ContentWidth())
	} else if v.confirm.IsActive() {
		footer = v.confirm.Render()
	} else {
		// A (adopt) is bound to a letter the footer hides, so force-show it where it applies.
		var include map[string]bool
		if v.adoptable {
			include = map[string]bool{"A": true}
		}
		footer = tuicore.RenderFooterWithPosition(state.Registry, tuicore.PMIssueDetail, v.sourceIndex+1, v.sourceTotal, exclude, include)
	}
	return wrapper.Render(content, footer)
}

// issueCardOptions carries view state (show-raw/show-email) plus version-mode
// settings into the shared issue hero-card renderer.
type issueCardOptions struct {
	showRaw       bool
	showEmail     bool
	trailerRefs   []cache.TrailerRef               // the commits that cite the issue; none in version mode
	linked        map[protocol.CommitKey]pm.PMItem // the item of each link, read by the load
	version       bool                             // render as a historical version (banner + version rules)
	versionAuthor string                           // version banner author display
	versionTime   time.Time                        // version banner timestamp
}

// renderIssueCard renders the issue hero card shared by the detail view and the
// version picker. In version mode it shows an edit banner and suppresses
// current-canonical chrome (origin rows, "Referenced by" trailer refs).
func renderIssueCard(issue *pm.Issue, milestone *pm.Milestone, sprint *pm.Sprint, parent *pm.Issue, contributorNames map[string]string, width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector, opts issueCardOptions) []string {
	var lines []string
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	if opts.version {
		lines = append(lines, tuicore.RenderVersionBanner(selectionBar, opts.versionAuthor, opts.versionTime, issue.IsRetracted)...)
	}
	title := tuicore.MarkMentions(issue.Subject, tuicore.Bold, searchQuery, anchors)
	lines = append(lines, selectionBar+title)
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	styles := tuicore.RowStylesWithWidths(14, 0)
	stateStr := string(issue.State)
	switch pm.State(stateOf(string(issue.State))) {
	case pm.StateOpen:
		stateStr = tuicore.Title.Render("open")
	case pm.StateClosed:
		stateStr = tuicore.Dim.Render("closed")
	case pm.StateCancelled:
		stateStr = tuicore.Dim.Render("canceled")
	}
	lines = append(lines, selectionBar+styles.Label.Render("State")+stateStr)
	if !opts.version {
		lines = append(lines, tuicore.RenderOriginRows(issue.Origin, styles, selectionBar, anchors, opts.showEmail)...)
	}
	if issue.Adopts != "" {
		adopted := protocol.ParseRef(issue.Adopts)
		lines = append(lines, selectionBar+styles.Label.Render("Adopted from")+anchors.MarkLink(string(adopted.Repository), protocol.CommitURL(string(adopted.Repository), adopted.Value), tuicore.LocPMIssueDetail(issue.Adopts)))
	}
	if len(issue.Assignees) > 0 {
		lines = append(lines, selectionBar+styles.Label.Render("Assignees")+formatAssignees(issue.Assignees, contributorNames, anchors))
	}
	if issue.Due != nil {
		lines = append(lines, selectionBar+styles.Label.Render("Due")+styles.Value.Render(issue.Due.Format("Jan 2, 2006")))
	}
	if parent != nil {
		display := parent.Subject
		if display == "" {
			display = protocol.FormatShortRef(parent.ID, "")
		} else if parent.State == pm.StateClosed {
			display += tuicore.Dim.Render(" [closed]")
		}
		parsed := protocol.ParseRef(parent.ID)
		commitURL := protocol.CommitURL(string(parsed.Repository), parsed.Value)
		parentDisplay := anchors.MarkLink(display, commitURL, tuicore.LocPMIssueDetail(parent.ID))
		lines = append(lines, selectionBar+styles.Label.Render("Parent")+parentDisplay)
	}
	if milestone != nil {
		milestoneStr := milestone.Title
		if milestone.Due != nil {
			milestoneStr += tuicore.Dim.Render("  due " + milestone.Due.Format("Jan 2, 2006"))
		}
		parsed := protocol.ParseRef(milestone.ID)
		commitURL := protocol.CommitURL(string(parsed.Repository), parsed.Value)
		milestoneDisplay := anchors.MarkLink(milestoneStr, commitURL, tuicore.LocPMMilestoneDetail(milestone.ID))
		lines = append(lines, selectionBar+styles.Label.Render("Milestone")+milestoneDisplay)
	}
	if sprint != nil {
		sprintStr := sprint.Title
		sprintStr += tuicore.Dim.Render("  " + sprint.Start.Format("Jan 2") + " - " + sprint.End.Format("Jan 2, 2006"))
		parsed := protocol.ParseRef(sprint.ID)
		commitURL := protocol.CommitURL(string(parsed.Repository), parsed.Value)
		sprintDisplay := anchors.MarkLink(sprintStr, commitURL, tuicore.LocPMSprintDetail(sprint.ID))
		lines = append(lines, selectionBar+styles.Label.Render("Sprint")+sprintDisplay)
	}
	lines = append(lines, renderLinkRows("Blocks", issue.Blocks, opts.linked, selectionBar, styles, anchors)...)
	lines = append(lines, renderLinkRows("Blocked by", issue.BlockedBy, opts.linked, selectionBar, styles, anchors)...)
	lines = append(lines, renderLinkRows("Related", issue.Related, opts.linked, selectionBar, styles, anchors)...)
	for i, l := range issue.Labels {
		label := issueLabelToString(l)
		rowLabel := "Labels"
		if i > 0 {
			rowLabel = ""
		}
		lines = append(lines, selectionBar+styles.Label.Render(rowLabel)+tuicore.MarkFacet(anchors, label, "label", label))
	}
	lines = append(lines, tuicore.TrailerRefRows(opts.trailerRefs, styles, selectionBar, anchors)...)
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	if opts.showRaw {
		lines = append(lines, tuicore.RenderCommitMessage(issue.ID, selectionBar, width-3)...)
	} else if issue.Body != "" {
		for _, line := range strings.Split(tuicore.RenderMarkdownWithAnchors(issue.Body, width-3, anchors), "\n") {
			if searchQuery != "" {
				line = tuicore.HighlightInText(line, searchQuery)
			}
			lines = append(lines, selectionBar+line)
		}
	} else {
		lines = append(lines, selectionBar+tuicore.Dim.Render("No description"))
	}
	return lines
}

// renderChildRow renders a single sub-issue row: state indicator, subject, and
// short ref. Navigation is wired via the section's OnActivate.
func renderChildRow(issue pm.Issue, selected bool, searchQuery string) []string {
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	icon, style := protocol.TypeGlyph("issue", string(issue.State)), tuicore.Title
	if issue.State == pm.StateClosed {
		style = tuicore.Dim
	}
	subject := issue.Subject
	if searchQuery != "" {
		subject = tuicore.HighlightInText(subject, searchQuery)
	}
	ref := tuicore.Dim.Render("  " + protocol.FormatShortRef(issue.ID, ""))
	return []string{selectionBar + style.Render(icon) + " " + subject + ref}
}

// linkedItems reads the item that each link of an issue names, for the subject and the state of its row.
func linkedItems(issue *pm.Issue) map[protocol.CommitKey]pm.PMItem {
	linked := map[protocol.CommitKey]pm.PMItem{}
	for _, refs := range [][]protocol.ResolvedRef{issue.Blocks, issue.BlockedBy, issue.Related} {
		for _, ref := range refs {
			key := protocol.CommitKey{RepoURL: ref.RepoURL, Hash: ref.Hash}
			if item, err := pm.GetPMItem(key); err == nil {
				linked[key] = *item
			}
		}
	}
	return linked
}

// renderLinkRows renders metadata rows for issue links (blocks, blocked-by, related).
func renderLinkRows(label string, refs []protocol.ResolvedRef, linked map[protocol.CommitKey]pm.PMItem, selectionBar string, styles tuicore.RowStyles, anchors *tuicore.AnchorCollector) []string {
	if len(refs) == 0 {
		return nil
	}
	var lines []string
	for i, ref := range refs {
		rowLabel := label
		if i > 0 {
			rowLabel = ""
		}
		refID := protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
		display := protocol.FormatShortRef(refID, "")
		if item, ok := linked[protocol.CommitKey{RepoURL: ref.RepoURL, Hash: ref.Hash}]; ok {
			subject, _ := protocol.SplitSubjectBody(protocol.ExtractCleanContent(item.Content))
			if subject != "" {
				stateIndicator := ""
				if item.State == string(pm.StateClosed) {
					stateIndicator = tuicore.Dim.Render(" [closed]")
				}
				display = subject + stateIndicator + tuicore.Dim.Render("  "+protocol.FormatShortRef(refID, ""))
			}
		}
		commitURL := protocol.CommitURL(string(ref.RepoURL), ref.Hash)
		styledDisplay := anchors.MarkLink(display, commitURL, tuicore.LocPMIssueDetail(refID))
		lines = append(lines, selectionBar+styles.Label.Render(rowLabel)+styledDisplay)
	}
	return lines
}

// ShowRawView toggles between rendered body and full commit message.
func (v *issueDetailView) ShowRawView() tea.Cmd {
	v.showRaw = !v.showRaw
	return func() tea.Msg { return nil }
}

// Title returns the view title.
func (v *issueDetailView) Title() string {
	if v.issue == nil {
		return protocol.TypeGlyph("issue", "") + "  Issue"
	}
	// An adopted copy names its original author, and an import origin names the author on the source platform.
	displayAuthor, displayTime := v.issue.Author, v.issue.Timestamp
	if v.issue.OriginalAuthor != nil {
		displayAuthor = *v.issue.OriginalAuthor
		if !v.issue.OriginalTime.IsZero() {
			displayTime = v.issue.OriginalTime
		}
	}
	author := displayAuthor.Name
	if v.showEmail && displayAuthor.Email != "" {
		author += " <" + displayAuthor.Email + ">"
	}
	if v.issue.Origin != nil {
		if a := tuicore.FormatOriginAuthorDisplay(v.issue.Origin, v.showEmail); a != "" {
			author = a
		}
	}
	timestamp := tuicore.FormatTime(displayTime)
	if v.issue.Origin != nil && v.issue.Origin.Time != "" {
		timestamp = tuicore.FormatOriginTime(v.issue.Origin.Time)
	}
	id := protocol.FormatShortRef(v.issue.ID, v.workspaceURL)
	icon := protocol.TypeGlyph("issue", string(v.issue.State))
	if v.issue.IsUnpushed {
		icon += "  ⇡"
	}
	return fmt.Sprintf("%s  %s · %s · %s · %s", icon, tuicore.TruncateToWidth(v.issue.Subject, 40), author, timestamp, id)
}

// Bindings returns keybindings for this view.
func (v *issueDetailView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "A", Label: "adopt", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "c", Label: "comment", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "n", Label: "sub-issue", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "e", Label: "edit", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "m", Label: "milestone", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "s", Label: "sprint", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "h", Label: "history", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "v", Label: "raw", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: tuicore.RawViewHandler},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "C", Label: "close", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "X", Label: "retract", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "left", Label: "prev", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "right", Label: "next", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.PMIssueDetail}, Handler: push},
	}
}

// buildContributorNameMap builds a map from the key of a person (resolve.PersonKey) to a name from all cached commits.
func buildContributorNameMap(repoURL protocol.RepoID) map[string]string {
	all, err := cache.GetAllContributors()
	if err != nil {
		return nil
	}
	m := make(map[string]string, len(all))
	for _, c := range all {
		if c.Name != "" {
			m[resolve.PersonKey(c.Email)] = c.Name
		}
	}
	if repo, err := cache.GetContributors(repoURL); err == nil {
		for _, c := range repo {
			if c.Name != "" {
				m[resolve.PersonKey(c.Email)] = c.Name
			}
		}
	}
	return m
}

// formatAssignees renders each assignee as a link to the assignee search, by name when the cache knows one, with the email beside it.
func formatAssignees(assignees []string, nameMap map[string]string, anchors *tuicore.AnchorCollector) string {
	parts := make([]string, len(assignees))
	for i, email := range assignees {
		if name, ok := nameMap[resolve.PersonKey(email)]; ok {
			parts[i] = tuicore.MarkFacet(anchors, name, "assignee", email) + "  " + tuicore.Dim.Render(email)
			continue
		}
		parts[i] = tuicore.MarkFacet(anchors, email, "assignee", email)
	}
	return strings.Join(parts, ", ")
}
