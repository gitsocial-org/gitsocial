// view_memo_detail.go - Memo detail view with sectionList (memo card + comments)
package tuimemo

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// memoDetailView displays a single memo plus its comments, mirroring the post
// detail layout so navigation, search, and key handling stay consistent.
type memoDetailView struct {
	workdir     string
	ws          gitmsg.Workspace // the value of the last load
	width       int
	height      int
	loaded      bool
	memo        *memo.Memo
	comments    []social.Post
	showEmail   bool
	showRaw     bool
	confirm     tuicore.ConfirmDialog
	promote     tuicore.ChoiceDialog
	sectionList *tuicore.SectionList
	sourceIndex int
	sourceTotal int
}

// ShowRawView toggles between rendered body and the full commit message.
func (v *memoDetailView) ShowRawView() tea.Cmd {
	v.showRaw = !v.showRaw
	v.buildSections()
	return func() tea.Msg { return nil }
}

// newMemoDetailView creates a new memo detail view.
func newMemoDetailView(workdir string) *memoDetailView {
	return &memoDetailView{
		workdir:     workdir,
		sectionList: tuicore.NewSectionList(),
	}
}

// Title mirrors the post detail header: icon, author, full timestamp, scope, ref.
func (v *memoDetailView) Title() string {
	if v.memo == nil {
		return "Memo"
	}
	m := v.memo
	name := text.WithoutBadge(m.Author.Name)
	if name == "" {
		name = "Anonymous"
	}
	if v.showEmail && m.Author.Email != "" {
		name += " <" + m.Author.Email + ">"
	}
	title := protocol.TypeGlyph("memo", "") + "  " + name
	if !m.Timestamp.IsZero() {
		title += " · " + tuicore.FormatFullTime(m.Timestamp)
	}
	if m.Tier != "" {
		title += " · [" + string(m.Tier) + "]"
	}
	isWorkspace := v.ws.RepoURL != "" && m.Repository == v.ws.RepoURL
	if ref := tuicore.BuildRef(m.ID, m.Repository, m.Branch, isWorkspace); ref != "" {
		title += " · " + ref
	}
	return title
}

// HeaderInfo returns position info for left/right list navigation.
func (v *memoDetailView) HeaderInfo() (int, string) {
	if v.sourceTotal > 0 {
		return v.sourceIndex + 1, fmt.Sprintf("%d", v.sourceTotal)
	}
	return 0, ""
}

// SetSize sets the panel dimensions.
func (v *memoDetailView) SetSize(w, h int) {
	v.width = w
	v.height = h
	v.sectionList.SetSize(w, h-2)
}

// Activate (re)loads the memo and its comments for the current route.
func (v *memoDetailView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	v.confirm.Reset()
	v.promote.Reset()
	v.loaded = false
	v.memo = nil
	v.comments = nil
	v.showRaw = false
	v.sectionList.Reset()
	if state.DetailSource != nil {
		v.sourceIndex = state.DetailSource.Index
		v.sourceTotal = state.DetailSource.Total
	} else {
		v.sourceIndex = 0
		v.sourceTotal = 0
	}
	return v.loadMemo(state.Router.Location().Params["memoID"])
}

// Refresh loads the memo again and keeps the selected row and the scroll.
func (v *memoDetailView) Refresh(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	return v.loadMemo(state.Router.Location().Params["memoID"])
}

// loadMemo reads the memo and its comments; an empty ID loads nothing.
func (v *memoDetailView) loadMemo(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		res := memo.GetSingleMemo(ws, id, memo.ListInherits(ws))
		if !res.Success {
			return memoDetailLoadedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		m := res.Data
		var comments []social.Post
		if c := memo.GetMemoComments(ws, m.ID); c.Success {
			comments = c.Data
		}
		return memoDetailLoadedMsg{ws: ws, memo: &m, comments: comments}
	}
}

// IsInputActive surfaces section-list search input so global keys defer.
func (v *memoDetailView) IsInputActive() bool {
	return v.sectionList.IsInputActive()
}

// Update routes messages: load events, key dispatch, confirm dialog, sectionList.
func (v *memoDetailView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case memoDetailLoadedMsg:
		v.loaded = true
		if msg.err != nil {
			state.SetMessage(msg.err.Error(), tuicore.MessageTypeError)
			return nil
		}
		v.ws = msg.ws
		v.memo = msg.memo
		v.comments = msg.comments
		v.buildSections()
		return nil
	case memoRetractedMsg:
		if msg.err != nil {
			state.SetMessage(msg.err.Error(), tuicore.MessageTypeError)
			return nil
		}
		return func() tea.Msg { return tuicore.NavigateMsg{Action: tuicore.NavBack} }
	case tea.KeyPressMsg, tea.MouseMsg:
		if key, ok := msg.(tea.KeyPressMsg); ok {
			if handled, cmd := v.promote.HandleKey(key.String()); handled {
				return cmd
			}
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
				return v.navigateSource(-1)
			case "right":
				return v.navigateSource(1)
			case "c":
				if v.memo != nil {
					id := v.memo.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocSocialPostForm("comment", id),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "e":
				if v.memo != nil {
					if v.memo.Tier == memo.TierExternal || v.memo.Tier == memo.TierInherited {
						return readOnlyMsg(state)
					}
					id := v.memo.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.Location{Path: "/memo/edit", Params: map[string]string{"memoID": id}},
							Action:   tuicore.NavPush,
						}
					}
				}
			case ">":
				if v.memo != nil {
					return v.startPromote(state)
				}
			case "X":
				if v.memo != nil {
					if v.memo.Tier == memo.TierExternal || v.memo.Tier == memo.TierInherited {
						return readOnlyMsg(state)
					}
					v.confirm.Show("Retract this memo?", false, func() tea.Cmd { return v.doRetract() })
					return nil
				}
			case "h":
				if v.memo != nil {
					id := v.memo.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{Location: tuicore.LocMemoHistory(id), Action: tuicore.NavPush}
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

// Bindings returns the view's keybindings.
func (v *memoDetailView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "c", Label: "comment", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "e", Label: "edit", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: ">", Label: "promote", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "X", Label: "retract", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "h", Label: "history", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "v", Label: "raw", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: tuicore.RawViewHandler},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "left", Label: "prev", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
		{Key: "right", Label: "next", Contexts: []tuicore.Context{tuicore.MemoDetail}, Handler: noop},
	}
}

// Render renders memo card + comments via the section list.
func (v *memoDetailView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	v.sectionList.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())

	var content string
	if !v.loaded {
		content = "Loading memo..."
	} else if v.memo == nil {
		content = tuicore.Dim.Render("memo not found")
	} else {
		content = v.sectionList.View()
	}

	exclude := map[string]bool{}
	var footer string
	if v.promote.IsActive() {
		footer = v.promote.Render()
	} else if v.confirm.IsActive() {
		footer = v.confirm.Render()
	} else if v.sectionList.IsSearchActive() {
		footer = v.sectionList.SearchFooter(wrapper.ContentWidth())
	} else {
		footer = tuicore.RenderFooterWithPosition(state.Registry, tuicore.MemoDetail, v.sourceIndex+1, v.sourceTotal, exclude, nil)
	}
	return wrapper.Render(content, footer)
}

// buildSections lays out the memo card and any comments as section-list sections.
func (v *memoDetailView) buildSections() {
	if v.memo == nil {
		return
	}
	m := v.memo
	var sections []tuicore.Section
	sections = append(sections, tuicore.Section{
		Items: []tuicore.SectionItem{{
			Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
				return v.renderMemoCard(m, width, selected, searchQuery, anchors)
			},
			SearchText: func() string { return m.Subject + " " + m.Body },
			// Links lists the anchors of renderMemoCard in the order they are marked.
			Links: func() []tuicore.CardLink {
				links := tuicore.MentionLinks(m.Subject)
				for _, l := range m.Labels {
					links = append(links, tuicore.CardLink{Label: l, Location: tuicore.LocFacet("label", l)})
				}
				return append(links, tuicore.ExtractContentLinks(m.Body, m.Repository, "")...)
			},
		}},
	})
	if len(v.comments) > 0 {
		label := fmt.Sprintf(" Comments (%d)", len(v.comments))
		items := make([]tuicore.SectionItem, 0, len(v.comments))
		for i, c := range v.comments {
			c := c
			isLast := i == len(v.comments)-1
			nextDepth := 0
			if !isLast {
				nextDepth = v.comments[i+1].Depth
			}
			items = append(items, tuicore.SectionItem{
				Key: c.ID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					lines := tuisocial.RenderCommentCard(c, width, selected, searchQuery, v.ws.Email, v.showEmail, anchors)
					if !isLast {
						lines = append(lines, "", tuicore.RenderItemSeparator(width, nextDepth), "")
					}
					return lines
				},
				SearchText: func() string { return c.Content },
				Links: func() []tuicore.CardLink {
					card := tuisocial.PostToCardWithOptions(c, nil, tuisocial.PostToCardOptions{SkipNested: true, UserEmail: v.ws.Email, ShowEmail: v.showEmail})
					return card.AllLinks()
				},
				OnActivate: func() tea.Cmd {
					id := c.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{Location: tuicore.LocDetail(id), Action: tuicore.NavPush}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	v.sectionList.ReplaceSections(sections)
}

// renderMemoCard renders the hero memo card: title, body, labels. When the
// raw-view toggle is on, the rendered body is replaced with the full commit
// message (parsable trailer included) so users can inspect the protocol form.
// Anchors are threaded through so markdown links can register as clickable.
func (v *memoDetailView) renderMemoCard(m *memo.Memo, width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
	var lines []string
	bar := " "
	if selected {
		bar = tuicore.Title.Render("▏")
	}
	title := tuicore.MarkMentions(m.Subject, tuicore.Bold, searchQuery, anchors)
	lines = append(lines, bar+title)
	lines = append(lines, bar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	if len(m.Labels) > 0 {
		labels := make([]string, len(m.Labels))
		for i, l := range m.Labels {
			labels[i] = tuicore.MarkFacet(anchors, l, "label", l)
		}
		lines = append(lines, bar+strings.Join(labels, tuicore.Dim.Render(" · ")))
	}
	if m.IsEdited {
		lines = append(lines, bar+tuicore.Dim.Render("(edited)"))
	}
	if v.showRaw {
		lines = append(lines, bar)
		lines = append(lines, tuicore.RenderCommitMessage(m.ID, bar, width-3)...)
		return lines
	}
	if m.Body != "" {
		lines = append(lines, bar)
		rendered := tuicore.RenderMarkdownWithAnchors(m.Body, width-3, anchors)
		for _, line := range strings.Split(rendered, "\n") {
			if searchQuery != "" {
				line = tuicore.HighlightInText(line, searchQuery)
			}
			lines = append(lines, bar+line)
		}
	}
	return lines
}

// readOnlyMsg surfaces a "this memo is read-only" status when the user
// attempts to edit/retract an inherited- or external-tier memo.
func readOnlyMsg(state *tuicore.State) tea.Cmd {
	state.SetMessage("inherited and external memos are read-only", tuicore.MessageTypeWarning)
	return nil
}

// navigateSource moves to the prev/next memo in the source list (e.g., /memo/list).
func (v *memoDetailView) navigateSource(offset int) tea.Cmd {
	if v.sourceTotal == 0 {
		return nil
	}
	target := v.sourceIndex + offset
	if target < 0 || target >= v.sourceTotal {
		return nil
	}
	return func() tea.Msg {
		return tuicore.SourceNavigateMsg{Offset: offset, MakeLocation: tuicore.LocMemoDetail}
	}
}

// startPromote opens a tier picker for copying the current memo to a more
// durable tier. The source memo is left untouched — promotion writes a fresh
// commit on the target tier (no edit chain), so the same memo can live at
// multiple tiers. Valid moves: session→{personal,project}, personal→{project}.
func (v *memoDetailView) startPromote(state *tuicore.State) tea.Cmd {
	choices, keyTier := promotableTargets(v.memo.Tier)
	if len(choices) == 0 {
		state.SetMessage(string(v.memo.Tier)+"-tier memos cannot be promoted", tuicore.MessageTypeWarning)
		return nil
	}
	id := v.memo.ID
	workdir := v.workdir
	v.promote.Show("Promote to tier?", choices, func(key string) tea.Cmd {
		target, ok := keyTier[key]
		if !ok {
			return nil
		}
		return func() tea.Msg {
			res := memo.PromoteMemo(gitmsg.ReadWorkspace(workdir), id, target)
			if !res.Success {
				return memoPromotedMsg{Err: fmt.Errorf("%s", res.Error.Text())}
			}
			return memoPromotedMsg{Memo: res.Data, Tier: target}
		}
	})
	return nil
}

// promotableTargets returns the valid promotion targets for a source tier as
// choice-dialog options plus a key→tier lookup. Uses p/P keys so both options
// read naturally ([p]ersonal / [P]roject).
func promotableTargets(src memo.Tier) ([]tuicore.Choice, map[string]memo.Tier) {
	keyTier := map[string]memo.Tier{}
	var choices []tuicore.Choice
	add := func(key, label string, tier memo.Tier) {
		choices = append(choices, tuicore.Choice{Key: key, Label: label})
		keyTier[key] = tier
	}
	switch src {
	case memo.TierSession:
		add("p", "ersonal", memo.TierPersonal)
		add("P", "roject", memo.TierProject)
	case memo.TierPersonal:
		add("P", "roject", memo.TierProject)
	}
	return choices, keyTier
}

// doRetract calls memo.RetractMemo and emits a memoRetractedMsg.
func (v *memoDetailView) doRetract() tea.Cmd {
	if v.memo == nil {
		return nil
	}
	id := v.memo.ID
	workdir := v.workdir
	return func() tea.Msg {
		res := memo.RetractMemo(gitmsg.ReadWorkspace(workdir), id)
		if !res.Success {
			return memoRetractedMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		return memoRetractedMsg{}
	}
}

type memoDetailLoadedMsg struct {
	ws       gitmsg.Workspace
	memo     *memo.Memo
	comments []social.Post
	err      error
}

type memoRetractedMsg struct {
	err error
}

// memoPromotedMsg reports the result of a promote attempt.
type memoPromotedMsg struct {
	Memo memo.Memo
	Tier memo.Tier
	Err  error
}

// SectionList returns the section list the view renders, for the anchor order test.
func (v *memoDetailView) SectionList() *tuicore.SectionList {
	return v.sectionList
}
