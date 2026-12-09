// view_release_detail.go - Single release detail view with comments
package tuirelease

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// releaseDetailView displays a single release with comments.
type releaseDetailView struct {
	workdir       string
	width         int
	height        int
	loaded        bool
	rel           *release.Release
	comments      []social.Post
	sbomSummary   *release.SBOMSummary
	sbomLoading   bool
	artifactInfos map[string]release.ArtifactInfo
	showEmail     bool
	ws            gitmsg.Workspace // the value of the last load
	focusID       string
	showRaw       bool
	confirm       tuicore.ConfirmDialog
	sectionList   *tuicore.SectionList
	sourceIndex   int
	sourceTotal   int
}

// newReleaseDetailView creates a new release detail view.
func newReleaseDetailView(workdir string) *releaseDetailView {
	return &releaseDetailView{
		workdir:     workdir,
		sectionList: tuicore.NewSectionList(),
	}
}

// SetSize sets the view dimensions.
func (v *releaseDetailView) SetSize(w, h int) {
	v.width = w
	v.height = h - 3
	v.sectionList.SetSize(w, h-3)
}

// Activate loads the release.
func (v *releaseDetailView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	v.loaded = false
	v.confirm.Reset()
	v.rel = nil
	v.comments = nil
	v.sbomSummary = nil
	v.sbomLoading = false
	v.artifactInfos = nil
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
	v.focusID = state.Router.Location().Param("focusID")
	return v.loadRelease(state.Router.Location().Param("releaseID"))
}

// Refresh loads the release again and keeps the selected row and the scroll.
func (v *releaseDetailView) Refresh(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	return v.loadRelease(state.Router.Location().Param("releaseID"))
}

// loadRelease reads the release and its comments.
func (v *releaseDetailView) loadRelease(releaseID string) tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		res := release.GetSingleRelease(ws, releaseID)
		if !res.Success {
			return releaseDetailLoadedMsg{}
		}
		rel := res.Data
		branch := release.ReleaseBranch
		unpushed, _ := git.GetUnpushedCommits(workdir, branch)
		ref := protocol.ParseRef(rel.ID)
		if _, ok := unpushed[ref.Value]; ok {
			rel.IsUnpushed = true
		}
		var comments []social.Post
		commentsRes := release.GetReleaseComments(ws, rel.ID)
		if commentsRes.Success {
			comments = commentsRes.Data
		}
		return releaseDetailLoadedMsg{ws: ws, release: &rel, comments: comments}
	}
}

// Update handles messages.
func (v *releaseDetailView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case releaseDetailLoadedMsg:
		v.loaded = true
		v.ws = msg.ws
		v.rel = msg.release
		for i := range msg.comments {
			if msg.comments[i].Repository == v.ws.RepoURL {
				msg.comments[i].Display.IsWorkspacePost = true
			}
		}
		v.comments = msg.comments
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
		var cmds []tea.Cmd
		if v.rel != nil && v.rel.SBOM != "" && resolve.VersionOf(v.rel.Tag, v.rel.Version) != "" {
			v.sbomLoading = true
			rel, ws := v.rel, msg.ws
			cmds = append(cmds, func() tea.Msg {
				s, _ := release.GetSBOMSummary(ws, cmp.Or(rel.Repository, ws.RepoURL), resolve.VersionOf(rel.Tag, rel.Version), rel.Tag, rel.SBOM, rel.ArtifactURL)
				return releaseDetailSBOMMsg{summary: s}
			})
		}
		if v.rel != nil && len(v.rel.Artifacts) > 0 && v.rel.ArtifactURL == "" && resolve.VersionOf(v.rel.Tag, v.rel.Version) != "" {
			rel, ws := v.rel, msg.ws
			cmds = append(cmds, func() tea.Msg {
				res := release.ListArtifacts(ws, resolve.VersionOf(rel.Tag, rel.Version))
				if !res.Success {
					return releaseDetailArtifactInfoMsg{}
				}
				return releaseDetailArtifactInfoMsg{infos: res.Data}
			})
		}
		return tea.Batch(cmds...)
	case releaseDetailSBOMMsg:
		v.sbomLoading = false
		v.sbomSummary = msg.summary
		v.buildSections()
		return nil
	case releaseDetailArtifactInfoMsg:
		if len(msg.infos) > 0 {
			v.artifactInfos = make(map[string]release.ArtifactInfo, len(msg.infos))
			for _, info := range msg.infos {
				v.artifactInfos[info.Filename] = info
			}
			v.buildSections()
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
			case "left":
				return v.navigateSource(state, -1)
			case "right":
				return v.navigateSource(state, 1)
			case "e":
				if v.rel != nil {
					releaseID := v.rel.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReleaseEdit(releaseID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "c":
				if v.rel != nil {
					releaseID := v.rel.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocSocialPostForm("comment", releaseID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "s":
				if v.rel != nil && v.rel.SBOM != "" {
					releaseID := v.rel.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReleaseSBOM(releaseID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "X":
				if v.rel != nil && v.rel.Repository == v.ws.RepoURL {
					v.confirm.Show("Retract this release?", false, func() tea.Cmd { return v.doRetract() })
					return nil
				}
			case "h":
				if v.rel != nil && (v.rel.IsEdited || v.rel.HasProposedEdits) {
					releaseID := v.rel.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReleaseHistory(releaseID),
							Action:   tuicore.NavPush,
						}
					}
				}
			}
		}
	}
	if v.sectionList.IsInputActive() {
		return v.sectionList.UpdateSearchInput(msg)
	}
	return nil
}

// navigateSource navigates to adjacent items in the source list.
func (v *releaseDetailView) navigateSource(state *tuicore.State, offset int) tea.Cmd {
	if state.DetailSource == nil {
		return nil
	}
	return func() tea.Msg {
		return tuicore.SourceNavigateMsg{Offset: offset, MakeLocation: tuicore.LocReleaseDetail}
	}
}

// IsInputActive returns true when confirmation or search input is active.
func (v *releaseDetailView) IsInputActive() bool {
	return v.confirm.IsActive() || v.sectionList.IsInputActive()
}

// buildSections rebuilds the detail sections from the loaded release: the card, then the comment thread.
func (v *releaseDetailView) buildSections() {
	if v.rel == nil {
		return
	}
	var sections []tuicore.Section
	// Hero section (no label) — the release card
	rel := v.rel
	sections = append(sections, tuicore.Section{
		Items: []tuicore.SectionItem{{
			Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
				lines := renderReleaseCard(rel, width, selected, searchQuery, anchors, releaseCardOptions{
					showRaw:       v.showRaw,
					showEmail:     v.showEmail,
					artifactInfos: v.artifactInfos,
					sbomSummary:   v.sbomSummary,
					sbomLoading:   v.sbomLoading,
				})
				if rel.HasProposedEdits {
					banner := "✎  Proposed edits from another repo (press h to review)"
					if rel.Repository != v.ws.RepoURL {
						banner = "✎  Proposed edits not yet accepted by the owner (press h to view)"
					}
					lines = append([]string{
						tuicore.Warning.Render(banner),
						"",
					}, lines...)
				}
				return lines
			},
			SearchText: func() string { return rel.Subject + " " + rel.Body },
			// Links lists the anchors of renderReleaseCard in the order they are marked.
			Links: func() []tuicore.CardLink {
				links := tuicore.MentionLinks(rel.Subject)
				if rel.Tag != "" {
					links = append(links, tuicore.CardLink{Label: rel.Tag, Location: tuicore.LocTag(rel.Repository, rel.Tag)})
				}
				if rel.Origin != nil && rel.Origin.URL != "" {
					links = append(links, tuicore.CardLink{Label: "Source", Location: tuicore.Location{Path: rel.Origin.URL}})
				}
				for _, l := range rel.Labels {
					links = append(links, tuicore.CardLink{Label: l, Location: tuicore.LocFacet("label", l)})
				}
				if rel.ArtifactURL != "" {
					base := strings.TrimRight(rel.ArtifactURL, "/")
					for _, a := range rel.Artifacts {
						links = append(links, tuicore.CardLink{Label: a, Location: tuicore.Location{Path: base + "/" + a}})
					}
					links = append(links, tuicore.CardLink{Label: "Artifact URL", Location: tuicore.Location{Path: rel.ArtifactURL}})
					if rel.Checksums != "" {
						links = append(links, tuicore.CardLink{Label: rel.Checksums, Location: tuicore.Location{Path: base + "/" + rel.Checksums}})
					}
					if rel.SBOM != "" {
						links = append(links, tuicore.CardLink{Label: rel.SBOM, Location: tuicore.Location{Path: base + "/" + rel.SBOM}})
					}
				} else {
					for _, a := range rel.Artifacts {
						links = append(links, tuicore.CardLink{Label: a, Location: tuicore.Location{
							Path:   "/export-artifact",
							Params: map[string]string{"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": a},
						}})
					}
					if rel.Checksums != "" && resolve.VersionOf(rel.Tag, rel.Version) != "" {
						links = append(links, tuicore.CardLink{Label: rel.Checksums, Location: tuicore.Location{
							Path:   "/export-artifact",
							Params: map[string]string{"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": rel.Checksums},
						}})
					}
					if rel.SBOM != "" && resolve.VersionOf(rel.Tag, rel.Version) != "" {
						links = append(links, tuicore.CardLink{Label: rel.SBOM, Location: tuicore.Location{
							Path:   "/export-artifact",
							Params: map[string]string{"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": rel.SBOM},
						}})
					}
				}
				if strings.Contains(rel.SignedBy, "@") {
					links = append(links, tuicore.CardLink{Label: rel.SignedBy, Location: tuicore.LocFacet("author", rel.SignedBy)})
				}
				links = append(links, tuicore.ExtractContentLinks(rel.Body, rel.Repository, "")...)
				return links
			},
		}},
	})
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
			items = append(items, tuicore.SectionItem{
				Key: comment.ID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					lines := tuisocial.RenderCommentCard(comment, width, selected, searchQuery, v.ws.Email, v.showEmail, anchors)
					if !isLast {
						lines = append(lines, "", tuicore.RenderItemSeparator(width, nextDepth), "")
					}
					return lines
				},
				SearchText: func() string { return comment.Content },
				Links: func() []tuicore.CardLink {
					card := tuisocial.PostToCardWithOptions(comment, nil, tuisocial.PostToCardOptions{SkipNested: true, UserEmail: v.ws.Email, ShowEmail: v.showEmail})
					return card.AllLinks()
				},
				OnActivate: func() tea.Cmd {
					commentID := comment.ID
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

// doRetract retracts the shown release and delivers the outcome as a releaseRetractedMsg.
func (v *releaseDetailView) doRetract() tea.Cmd {
	releaseID := v.rel.ID
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		before := latestStable(ws)
		result := release.RetractRelease(ws, releaseID)
		if !result.Success {
			return releaseRetractedMsg{ID: releaseID, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return releaseRetractedMsg{ID: releaseID, Notice: release.LatestNotice(before, latestStable(ws))}
	}
}

// Render renders the view.
func (v *releaseDetailView) Render(state *tuicore.State) string {
	if v.rel != nil && v.rel.IsRetracted {
		state.BorderVariant = "warning"
	}
	wrapper := tuicore.NewViewWrapper(state)
	var content string
	if !v.loaded {
		content = tuicore.Dim.Render("  Loading release...")
	} else if v.rel == nil {
		content = tuicore.Dim.Render("  Release not found")
	} else {
		content = v.sectionList.View()
	}
	exclude := map[string]bool{"X": v.rel == nil || v.rel.Repository != v.ws.RepoURL}
	var footer string
	if v.sectionList.IsSearchActive() {
		footer = v.sectionList.SearchFooter(wrapper.ContentWidth())
	} else if v.confirm.IsActive() {
		footer = v.confirm.Render()
	} else {
		footer = tuicore.RenderFooterWithPosition(state.Registry, tuicore.ReleaseDetail, v.sourceIndex+1, v.sourceTotal, exclude, nil)
	}
	return wrapper.Render(content, footer)
}

// releaseCardOptions carries view state (show-raw/show-email, live artifact/SBOM
// enrichment) plus version-mode settings into the shared release hero-card renderer.
type releaseCardOptions struct {
	showRaw       bool
	showEmail     bool
	artifactInfos map[string]release.ArtifactInfo
	sbomSummary   *release.SBOMSummary
	sbomLoading   bool
	version       bool      // render as a historical version (banner + version rules)
	versionAuthor string    // version banner author display
	versionTime   time.Time // version banner timestamp
}

// renderReleaseCard renders the release hero card shared by the detail view and
// the version picker. In version mode it shows an edit banner and suppresses
// current-canonical chrome (origin rows). Live artifact sizes and the SBOM
// summary degrade automatically because version mode passes none.
func renderReleaseCard(rel *release.Release, width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector, opts releaseCardOptions) []string {
	var lines []string
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	if opts.version {
		lines = append(lines, tuicore.RenderVersionBanner(selectionBar, opts.versionAuthor, opts.versionTime, rel.IsRetracted)...)
	}
	title := tuicore.MarkMentions(rel.Subject, tuicore.Bold, searchQuery, anchors)
	lines = append(lines, selectionBar+title)
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	styles := tuicore.RowStylesWithWidths(14, 0)
	if rel.Version != "" {
		lines = append(lines, selectionBar+styles.Label.Render("Version")+styles.Value.Render(rel.Version))
	}
	if rel.Tag != "" {
		lines = append(lines, selectionBar+styles.Label.Render("Tag")+anchors.Mark(tuicore.LinkStyle(rel.Tag), tuicore.LocTag(rel.Repository, rel.Tag)))
	}
	if !opts.version {
		lines = append(lines, tuicore.RenderOriginRows(rel.Origin, styles, selectionBar, anchors, opts.showEmail)...)
	}
	if rel.Prerelease {
		lines = append(lines, selectionBar+styles.Label.Render("Pre-release")+styles.Value.Render("yes"))
	}
	for i, l := range rel.Labels {
		rowLabel := "Labels"
		if i > 0 {
			rowLabel = ""
		}
		lines = append(lines, selectionBar+styles.Label.Render(rowLabel)+tuicore.MarkFacet(anchors, l, "label", l))
	}
	if len(rel.Artifacts) > 0 {
		for i, a := range rel.Artifacts {
			label := "Artifacts"
			if i > 0 {
				label = ""
			}
			var val string
			if rel.ArtifactURL != "" {
				url := strings.TrimRight(rel.ArtifactURL, "/") + "/" + a
				val = anchors.MarkLink(a, url, tuicore.Location{Path: url})
			} else {
				loc := tuicore.Location{Path: "/export-artifact", Params: map[string]string{
					"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": a,
				}}
				styled := tuicore.LinkStyle(a)
				val = anchors.Mark(styled, loc)
			}
			if info, ok := opts.artifactInfos[a]; ok && info.Size > 0 {
				val += tuicore.Dim.Render(fmt.Sprintf(" (%s)", release.FormatSize(info.Size)))
			}
			lines = append(lines, selectionBar+styles.Label.Render(label)+val)
		}
	}
	if rel.ArtifactURL != "" {
		link := anchors.MarkLink(rel.ArtifactURL, rel.ArtifactURL, tuicore.Location{Path: rel.ArtifactURL})
		lines = append(lines, selectionBar+styles.Label.Render("Artifact URL")+link)
	}
	if rel.Checksums != "" {
		var val string
		if rel.ArtifactURL != "" {
			url := strings.TrimRight(rel.ArtifactURL, "/") + "/" + rel.Checksums
			val = anchors.MarkLink(rel.Checksums, url, tuicore.Location{Path: url})
		} else if resolve.VersionOf(rel.Tag, rel.Version) != "" {
			loc := tuicore.Location{Path: "/export-artifact", Params: map[string]string{
				"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": rel.Checksums,
			}}
			val = anchors.Mark(tuicore.LinkStyle(rel.Checksums), loc)
		} else {
			val = styles.Value.Render(rel.Checksums)
		}
		lines = append(lines, selectionBar+styles.Label.Render("Checksums")+val)
	}
	if rel.SBOM != "" {
		var sbomLink string
		if rel.ArtifactURL != "" {
			url := strings.TrimRight(rel.ArtifactURL, "/") + "/" + rel.SBOM
			sbomLink = anchors.MarkLink(rel.SBOM, url, tuicore.Location{Path: url})
		} else if resolve.VersionOf(rel.Tag, rel.Version) != "" {
			loc := tuicore.Location{Path: "/export-artifact", Params: map[string]string{
				"repoURL": string(rel.Repository), "version": resolve.VersionOf(rel.Tag, rel.Version), "filename": rel.SBOM,
			}}
			sbomLink = anchors.Mark(tuicore.LinkStyle(rel.SBOM), loc)
		} else {
			sbomLink = styles.Value.Render(rel.SBOM)
		}
		if opts.sbomSummary != nil {
			s := opts.sbomSummary
			lines = append(lines, selectionBar+styles.Label.Render("SBOM")+sbomLink+tuicore.Dim.Render(fmt.Sprintf(" (%s) · %d packages", s.Format, s.Packages)))
			if s.Generator != "" {
				lines = append(lines, selectionBar+styles.Label.Render("")+tuicore.Dim.Render("Generated by "+s.Generator))
			}
			if len(s.Licenses) > 0 {
				entries := release.SortedLicenses(s.Licenses)
				lines = append(lines, selectionBar+styles.Label.Render("")+tuicore.Dim.Render(fmt.Sprintf("Licenses: %d %s", entries[0].Count, entries[0].Name)))
				for _, e := range entries[1:] {
					lines = append(lines, selectionBar+styles.Label.Render("")+tuicore.Dim.Render(fmt.Sprintf("          %d %s", e.Count, e.Name)))
				}
			}
		} else if opts.sbomLoading {
			lines = append(lines, selectionBar+styles.Label.Render("SBOM")+tuicore.Dim.Render("Loading..."))
		} else {
			lines = append(lines, selectionBar+styles.Label.Render("SBOM")+sbomLink)
		}
	}
	if rel.SignedBy != "" {
		signer := styles.Value.Render(rel.SignedBy)
		if strings.Contains(rel.SignedBy, "@") {
			signer = tuicore.MarkFacet(anchors, rel.SignedBy, "author", rel.SignedBy)
		}
		lines = append(lines, selectionBar+styles.Label.Render("Signed by")+signer)
	}
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	if opts.showRaw {
		lines = append(lines, tuicore.RenderCommitMessage(rel.ID, selectionBar, width-3)...)
	} else if rel.Body != "" {
		for _, line := range strings.Split(tuicore.RenderMarkdownWithAnchors(rel.Body, width-3, anchors), "\n") {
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

// ShowRawView toggles between rendered body and full commit message.
func (v *releaseDetailView) ShowRawView() tea.Cmd {
	v.showRaw = !v.showRaw
	return func() tea.Msg { return nil }
}

// Title returns the view title.
func (v *releaseDetailView) Title() string {
	if v.rel == nil {
		return protocol.TypeGlyph("release", "") + "  Release"
	}
	rel := v.rel
	id := protocol.FormatShortRef(rel.ID, v.ws.RepoURL)
	icon := protocol.TypeGlyph("release", "")
	if rel.IsUnpushed {
		icon += "  ⇡"
	}
	relAuthor := rel.Author.Name
	if v.showEmail && rel.Author.Email != "" {
		relAuthor += " <" + rel.Author.Email + ">"
	}
	if rel.Origin != nil {
		if a := tuicore.FormatOriginAuthorDisplay(rel.Origin, v.showEmail); a != "" {
			relAuthor = a
		}
	}
	relTime := tuicore.FormatTime(rel.Timestamp)
	if rel.Origin != nil && rel.Origin.Time != "" {
		relTime = tuicore.FormatOriginTime(rel.Origin.Time)
	}
	title := tuicore.TruncateToWidth(rel.Subject, 40)
	if rel.Prerelease {
		title += " · pre-release"
	}
	return fmt.Sprintf("%s  %s · %s · %s · %s", icon, title, relAuthor, relTime, id)
}

// Bindings returns keybindings for this view.
func (v *releaseDetailView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	lfsPush := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartLFSPush == nil {
			return false, nil
		}
		return true, ctx.StartLFSPush()
	}
	return []tuicore.Binding{
		{Key: "s", Label: "sbom", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "e", Label: "edit", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "c", Label: "comment", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "h", Label: "history", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "v", Label: "raw", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: tuicore.RawViewHandler},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "X", Label: "retract", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "left", Label: "prev", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "right", Label: "next", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: push},
		{Key: "L", Label: "push lfs", Contexts: []tuicore.Context{tuicore.ReleaseDetail}, Handler: lfsPush},
	}
}

type releaseDetailLoadedMsg struct {
	ws       gitmsg.Workspace
	release  *release.Release
	comments []social.Post
}

type releaseDetailSBOMMsg struct {
	summary *release.SBOMSummary
}

type releaseDetailArtifactInfoMsg struct {
	infos []release.ArtifactInfo
}

// SectionList returns the section list the view renders, for the anchor order test.
func (v *releaseDetailView) SectionList() *tuicore.SectionList {
	return v.sectionList
}
