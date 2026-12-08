// component_history.go - Generic edit/version history view shared by all extensions.
package tuicore

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// ProposalActionFn applies a cross-repo proposal (accept or decline) to the
// given ref and reports the normalized outcome. Injected by the extension view
// so tuicore stays free of the proposals package (which imports extensions).
type ProposalActionFn func(workdir, ref string) (ok bool, errMsg, canonicalRef string)

// HistoryLoadContext carries everything a loader needs to fetch and wrap versions.
type HistoryLoadContext struct {
	Workspace gitmsg.Workspace // the value of the load
	Ref       string
	ShowEmail bool
	Owned     bool
}

// HistoryExtraKey is an extra keybinding a specific history view adds on top of
// the shared d/A/X set (e.g. the PR view's interdiff and push).
type HistoryExtraKey struct {
	Key     string
	Label   string
	OnPress func(v *HistoryView, state *State) tea.Cmd // handled in Update; nil = not update-handled
	Handler handler                                    // registry handler for the footer binding; nil = display-only
}

// HistoryConfig parameterizes the shared history view for one extension.
type HistoryConfig struct {
	ParamName  string                                          // route param holding the canonical ref
	Context    Context                                         // footer/binding context
	TitleLabel string                                          // header label ("History", "Version History", ...)
	Load       func(HistoryLoadContext) ([]VersionItem, error) // fetch + wrap versions
	DiffLoc    func(id, fromID, toID string) Location          // nil = no version diff ('d')
	Detail     func(canonicalRef string) Location              // nil = no proposals (no 'A'/'X')
	Accept     ProposalActionFn                                // applies an accepted proposal (set with Detail)
	Decline    ProposalActionFn                                // publishes a decline (set with Detail)
	ExtraKeys  []HistoryExtraKey
}

// HistoryView is the shared version-history picker used by every extension.
type HistoryView struct {
	cfg       HistoryConfig
	picker    *VersionPicker
	workdir   string
	ws        gitmsg.Workspace // the value of the last load
	showEmail bool
}

// historyLoadedMsg delivers loaded versions, tagged by param so a stale load
// arriving after navigation is ignored by whatever history view is now active.
type historyLoadedMsg struct {
	param string
	ws    gitmsg.Workspace
	items []VersionItem
	err   error
}

// NewHistoryView creates a history view from a config.
func NewHistoryView(workdir string, cfg HistoryConfig) *HistoryView {
	return &HistoryView{
		cfg:     cfg,
		workdir: workdir,
		picker:  NewVersionPicker(),
	}
}

// SetSize sets the view dimensions.
func (v *HistoryView) SetSize(width, height int) {
	v.picker.SetSize(width, height)
}

// Activate loads the history for the ref on the current route.
func (v *HistoryView) Activate(state *State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	ref := state.Router.Location().Param(v.cfg.ParamName)
	if ref == "" {
		return nil
	}
	v.picker.SetLoading(true)
	return v.load(ref)
}

// Refresh loads the history again and keeps the cursor on the selected version.
func (v *HistoryView) Refresh(state *State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	ref := state.Router.Location().Param(v.cfg.ParamName)
	if ref == "" {
		return nil
	}
	return v.load(ref)
}

// load returns the command that reads the versions of the ref.
func (v *HistoryView) load(ref string) tea.Cmd {
	load := v.cfg.Load
	param := v.cfg.ParamName
	workdir, showEmail := v.workdir, v.showEmail
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		items, err := load(HistoryLoadContext{Workspace: ws, Ref: ref, ShowEmail: showEmail, Owned: ownsCanonical(ref, ws.RepoURL)})
		return historyLoadedMsg{param: param, ws: ws, items: items, err: err}
	}
}

// Update handles messages and returns commands.
func (v *HistoryView) Update(msg tea.Msg, state *State) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		if handled, cmd := v.picker.HandleMouse(msg); handled {
			return cmd
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "d" && v.cfg.DiffLoc != nil {
			return openHistoryDiff(v.picker, state, v.cfg.ParamName, v.cfg.DiffLoc, 1, nil)
		}
		if v.cfg.Detail != nil {
			switch key {
			case "A":
				return v.runProposal(v.cfg.Accept, false, "accept")
			case "X":
				return v.runProposal(v.cfg.Decline, true, "decline")
			}
		}
		for _, ek := range v.cfg.ExtraKeys {
			if ek.Key == key && ek.OnPress != nil {
				return ek.OnPress(v, state)
			}
		}
		if handled, cmd := v.picker.HandleKey(key); handled {
			return cmd
		}
	case historyLoadedMsg:
		if msg.param != v.cfg.ParamName {
			return nil
		}
		v.ws = msg.ws
		if msg.err != nil {
			v.picker.SetLoading(false)
			state.SetMessage(msg.err.Error(), MessageTypeError)
			return nil
		}
		v.picker.SetItems(msg.items)
	}
	return nil
}

// runProposal applies the selected cross-repo proposed edit via the injected
// action (accept or decline) and reports the result. Accept authors the owner's
// authoritative same-repo mirror; decline publishes a durable decline marker.
func (v *HistoryView) runProposal(action ProposalActionFn, declined bool, verb string) tea.Cmd {
	sel := v.picker.SelectedItem()
	if sel == nil {
		return nil
	}
	row := sel.Row()
	if row.RepoURL == v.ws.RepoURL {
		return func() tea.Msg {
			return proposalAcceptedMsg{Err: fmt.Errorf("select a proposed edit from another repo to %s", verb)}
		}
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, row.Hash, row.RepoURL, row.Branch)
	workdir, detail := v.workdir, v.cfg.Detail
	return func() tea.Msg {
		ok, errMsg, canonicalRef := action(workdir, ref)
		if !ok {
			return proposalAcceptedMsg{Err: fmt.Errorf("%s", errMsg)}
		}
		return proposalAcceptedMsg{Declined: declined, Location: detail(canonicalRef)}
	}
}

// proposalKeys returns the footer keys of the proposals: A for a pending or declined proposal of an owned item, and X only for a pending one.
func (v *HistoryView) proposalKeys() (exclude, include map[string]bool) {
	include = map[string]bool{}
	for _, it := range v.picker.Items() {
		switch it.ProposalState() {
		case cache.ProposalPending:
			include["A"], include["X"] = true, true
		case cache.ProposalDeclined:
			include["A"] = true
		}
	}
	if !include["X"] {
		exclude = map[string]bool{"X": true}
	}
	return exclude, include
}

// Render renders the history view to a string.
func (v *HistoryView) Render(state *State) string {
	wrapper := NewViewWrapper(state)
	content := v.picker.Render()
	var footer string
	if v.cfg.Detail != nil {
		exclude, include := v.proposalKeys()
		footer = RenderFooterInclude(state.Registry, v.cfg.Context, exclude, include)
	} else {
		footer = RenderFooter(state.Registry, v.cfg.Context, nil)
	}
	return wrapper.Render(content, footer)
}

// IsInputActive returns false since the history view has no text input.
func (v *HistoryView) IsInputActive() bool {
	return false
}

// Title returns the header title showing the canonical version's author and ref.
func (v *HistoryView) Title() string {
	items := v.picker.Items()
	if len(items) == 0 {
		return v.cfg.TitleLabel
	}
	canonical := items[len(items)-1]
	title := v.cfg.TitleLabel + " · " + canonical.AuthorDisplay(v.showEmail)
	title += " · " + FormatFullTime(canonical.GetTimestamp())
	row := canonical.Row()
	if ref := buildRef(row.RepoURL, row.Hash, row.Branch, row.RepoURL == v.ws.RepoURL); ref != "" {
		title += " · " + ref
	}
	return title
}

// Bindings returns the view's key bindings, derived from the config.
func (v *HistoryView) Bindings() []Binding {
	noop := func(*HandlerContext) (bool, tea.Cmd) { return false, nil }
	var b []Binding
	if v.cfg.DiffLoc != nil {
		b = append(b, Binding{Key: "d", Label: "version diff", Contexts: []Context{v.cfg.Context}, Handler: noop})
	}
	if v.cfg.Detail != nil {
		b = append(b,
			Binding{Key: "A", Label: "accept", Contexts: []Context{v.cfg.Context}, Handler: noop},
			Binding{Key: "X", Label: "decline", Contexts: []Context{v.cfg.Context}, Handler: noop},
		)
	}
	for _, ek := range v.cfg.ExtraKeys {
		handler := ek.Handler
		if handler == nil {
			handler = noop
		}
		b = append(b, Binding{Key: ek.Key, Label: ek.Label, Contexts: []Context{v.cfg.Context}, Handler: handler})
	}
	return b
}
