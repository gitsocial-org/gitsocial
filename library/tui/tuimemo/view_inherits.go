// view_inherits.go - Manage refs/gitmsg/memo/inherits/* (binding memo sources)
package tuimemo

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// inheritsView lets the user view, add, and remove inherited (binding) memo
// source URLs for the workspace.
type inheritsView struct {
	workdir   string
	urls      []protocol.RepoID
	cursor    int
	width     int
	height    int
	addForm   *huh.Form
	addURL    string
	inputMode bool
	confirm   tuicore.ConfirmDialog
	loaded    bool
}

// newInheritsView creates a new inherits-management view.
func newInheritsView(workdir string) *inheritsView {
	return &inheritsView{workdir: workdir}
}

// Title returns the panel header for the view.
func (v *inheritsView) Title() string {
	return fmt.Sprintf("%s  Inherited Sources · %d", protocol.TypeGlyph("memo", ""), len(v.urls))
}

// HeaderInfo returns the position indicator for the title bar.
func (v *inheritsView) HeaderInfo() (int, string) {
	if len(v.urls) == 0 {
		return 0, ""
	}
	return v.cursor + 1, fmt.Sprintf("%d", len(v.urls))
}

// SetSize stores panel dimensions.
func (v *inheritsView) SetSize(w, h int) { v.width, v.height = w, h }

// Activate (re)loads the URL list. Cursor is preserved across navigation
// (clamped to new bounds when the list shrinks).
func (v *inheritsView) Activate(state *tuicore.State) tea.Cmd {
	v.loaded = false
	v.inputMode = false
	v.addForm = nil
	v.addURL = ""
	return v.load()
}

// Refresh lists the sources again and keeps the cursor and an open form.
func (v *inheritsView) Refresh(_ *tuicore.State) tea.Cmd {
	return v.load()
}

// load returns the command that lists the inherited sources of the workspace.
func (v *inheritsView) load() tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		return inheritsLoadedMsg{urls: memo.ListInherits(gitmsg.ReadWorkspace(workdir))}
	}
}

// inheritsLoadedMsg carries the inherited sources of the workspace.
type inheritsLoadedMsg struct {
	urls []protocol.RepoID
}

// setURLs keeps the loaded sources and the cursor on a row.
func (v *inheritsView) setURLs(urls []protocol.RepoID) {
	v.urls = urls
	if v.cursor >= len(v.urls) {
		v.cursor = len(v.urls) - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	v.loaded = true
}

// IsInputActive reports whether the URL input is taking text input.
func (v *inheritsView) IsInputActive() bool { return v.inputMode }

// Bindings returns the view's keybindings.
func (v *inheritsView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "n", Label: "add", Contexts: []tuicore.Context{tuicore.MemoInherits}, Handler: noop},
		{Key: "d", Label: "remove", Contexts: []tuicore.Context{tuicore.MemoInherits}, Handler: noop},
		{Key: "j", Label: "down", Contexts: []tuicore.Context{tuicore.MemoInherits}, Handler: noop},
		{Key: "k", Label: "up", Contexts: []tuicore.Context{tuicore.MemoInherits}, Handler: noop},
	}
}

// Update handles input mode, confirm dialog, and key dispatch.
func (v *inheritsView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	if m, ok := msg.(inheritsLoadedMsg); ok {
		v.setURLs(m.urls)
		return nil
	}
	if v.inputMode {
		return v.updateInput(msg)
	}
	switch m := msg.(type) {
	case inheritsErrMsg:
		state.SetMessage(m.err.Error(), tuicore.MessageTypeError)
		return nil
	case inheritsNoticeMsg:
		state.SetMessage(m.text, tuicore.MessageTypeWarning)
		return nil
	case inheritsRemovedMsg:
		state.SetMessage(string("Removed "+m.url), tuicore.MessageTypeSuccess)
		return v.load()
	case tea.KeyPressMsg:
		if handled, cmd := v.confirm.HandleKey(m.String()); handled {
			return cmd
		}
		switch m.String() {
		case "n":
			return v.startAdd()
		case "d", "X":
			if v.cursor < 0 || v.cursor >= len(v.urls) {
				return nil
			}
			url := v.urls[v.cursor]
			v.confirm.Show("Remove "+string(url)+"?", true, func() tea.Cmd { return v.doRemove(url) })
			return nil
		case "j", "down":
			if v.cursor < len(v.urls)-1 {
				v.cursor++
			}
		case "k", "up":
			if v.cursor > 0 {
				v.cursor--
			}
		case "g", "home":
			v.cursor = 0
		case "G", "end":
			v.cursor = len(v.urls) - 1
		}
	}
	return nil
}

// startAdd opens the inline huh form for the new inherit URL.
func (v *inheritsView) startAdd() tea.Cmd {
	v.inputMode = true
	v.addURL = ""
	urlField := huh.NewInput().
		Key("url").
		Title(tuicore.PadLabel(tuicore.RequiredLabel("URL"))).
		Placeholder("https://example.com/owner/repo").
		CharLimit(200).
		Value(&v.addURL).
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("URL is required")
			}
			return nil
		})
	v.addForm = huh.NewForm(huh.NewGroup(urlField, tuicore.NewSubmitField())).
		WithTheme(tuicore.FormTheme()).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(tuicore.FormKeyMap())
	return v.addForm.Init()
}

// updateInput feeds the add-URL form and registers the source once it is submitted.
func (v *inheritsView) updateInput(msg tea.Msg) tea.Cmd {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok && keyMsg.String() == "esc" {
		v.inputMode = false
		v.addForm = nil
		return nil
	}
	if v.addForm == nil {
		return nil
	}
	form, cmd := v.addForm.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		v.addForm = f
	}
	if v.addForm.State == huh.StateCompleted {
		url := strings.TrimSpace(v.addURL)
		v.inputMode = false
		v.addForm = nil
		if url == "" {
			return nil
		}
		return v.doAdd(url)
	}
	return cmd
}

// doAdd registers the URL as an inherited source and puts the cursor on it.
func (v *inheritsView) doAdd(typed string) tea.Cmd {
	ws := gitmsg.ReadWorkspace(v.workdir)
	res, stripped := memo.AddInherit(ws, typed)
	if !res.Success {
		return func() tea.Msg { return inheritsErrMsg{err: fmt.Errorf("%s", res.Error.Text())} }
	}
	v.urls = memo.ListInherits(ws)
	for i, u := range v.urls {
		if u == protocol.NormalizeURL(typed) {
			v.cursor = i
			break
		}
	}
	if stripped {
		return func() tea.Msg { return inheritsNoticeMsg{text: protocol.CredentialsNotStored} }
	}
	return nil
}

// doRemove drops the URL from the inherited sources.
func (v *inheritsView) doRemove(url protocol.RepoID) tea.Cmd {
	return func() tea.Msg {
		res := memo.RemoveInherit(gitmsg.ReadWorkspace(v.workdir), string(url))
		if !res.Success {
			return inheritsErrMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		return inheritsRemovedMsg{url: url}
	}
}

// Render renders the URL list, the input prompt, and the footer.
func (v *inheritsView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	v.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())

	var lines []string
	if !v.loaded {
		lines = append(lines, "Loading...")
	} else if len(v.urls) == 0 {
		lines = append(lines, tuicore.Dim.Render("(no inherited sources — press 'n' to add)"))
	} else {
		for i, u := range v.urls {
			prefix := "  "
			styled := string(u)
			if i == v.cursor {
				prefix = tuicore.Title.Render("▏")
				styled = tuicore.Bold.Render(styled)
			}
			lines = append(lines, prefix+" "+styled)
		}
	}

	body := strings.Join(lines, "\n")

	var footer string
	switch {
	case v.confirm.IsActive():
		footer = v.confirm.Render()
	case v.inputMode && v.addForm != nil:
		footer = tuicore.FormFooter(false, v.addForm.Errors())
		body = body + "\n\n" + v.addForm.View()
	default:
		footer = tuicore.RenderFooter(state.Registry, tuicore.MemoInherits, nil)
	}
	return wrapper.Render(body, footer)
}

type inheritsErrMsg struct{ err error }
type inheritsNoticeMsg struct{ text string }
type inheritsRemovedMsg struct{ url protocol.RepoID }
