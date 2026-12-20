// view_sessions.go - Session picker/manager: list sessions, navigate to one, gc, init.
package tuimemo

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// sessionsView lists every memo session with its id, age, and remote status,
// and lets the user open, init, or gc a session. The TUI never tracks a
// "current" session — selecting a row navigates to that session's memos.
type sessionsView struct {
	workdir   string
	ws        gitmsg.Workspace // the value of the last load, for the ages
	sessions  []memo.SessionInfo
	cursor    int
	width     int
	height    int
	loaded    bool
	newForm   *huh.Form
	newID     string
	inputMode bool
	confirm   tuicore.ConfirmDialog
}

// newSessionsView creates a new sessions list/picker view.
func newSessionsView(workdir string) *sessionsView {
	return &sessionsView{workdir: workdir}
}

// Title returns the panel header.
func (v *sessionsView) Title() string {
	return fmt.Sprintf("%s  Sessions · %d", protocol.TypeGlyph("memo", ""), len(v.sessions))
}

// HeaderInfo returns the position indicator for the title bar.
func (v *sessionsView) HeaderInfo() (int, string) {
	if len(v.sessions) == 0 {
		return 0, ""
	}
	return v.cursor + 1, fmt.Sprintf("%d", len(v.sessions))
}

// SetSize stores panel dimensions.
func (v *sessionsView) SetSize(w, h int) { v.width, v.height = w, h }

// Activate (re)loads the session list. Cursor is preserved across navigation:
// the previous cursor is clamped to the new list bounds.
func (v *sessionsView) Activate(state *tuicore.State) tea.Cmd {
	v.loaded = false
	v.inputMode = false
	v.newForm = nil
	v.newID = ""
	return v.load()
}

// Refresh lists the sessions again and keeps the cursor and an open form.
func (v *sessionsView) Refresh(_ *tuicore.State) tea.Cmd {
	return v.load()
}

// load returns the command that lists the sessions of the workspace.
func (v *sessionsView) load() tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		msg := sessionsLoadedMsg{ws: ws}
		if res := memo.ListSessions(ws); res.Success {
			msg.sessions, msg.ok = res.Data, true
		}
		return msg
	}
}

// sessionsLoadedMsg carries the sessions of the workspace; ok is false when the list could not be read.
type sessionsLoadedMsg struct {
	ws       gitmsg.Workspace
	sessions []memo.SessionInfo
	ok       bool
}

// setSessions keeps the loaded sessions and the cursor on a row.
func (v *sessionsView) setSessions(msg sessionsLoadedMsg) {
	v.ws = msg.ws
	if msg.ok {
		v.sessions = msg.sessions
	}
	if v.cursor >= len(v.sessions) {
		v.cursor = len(v.sessions) - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	v.loaded = true
}

// IsInputActive reports whether the new-session prompt is taking text input.
func (v *sessionsView) IsInputActive() bool { return v.inputMode }

// Bindings returns the view's keybindings.
func (v *sessionsView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "enter", Label: "open", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "n", Label: "new", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "f", Label: "fetch", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "d", Label: "gc", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "j", Label: "down", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
		{Key: "k", Label: "up", Contexts: []tuicore.Context{tuicore.MemoSessions}, Handler: noop},
	}
}

// Update handles input mode, confirm dialog, and key dispatch.
func (v *sessionsView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	if m, ok := msg.(sessionsLoadedMsg); ok {
		v.setSessions(m)
		return nil
	}
	if v.inputMode {
		return v.updateInput(msg)
	}
	switch m := msg.(type) {
	case sessionSyncMsg:
		if m.isErr {
			state.SetMessage(m.summary, tuicore.MessageTypeError)
		} else {
			state.SetMessage(m.summary, tuicore.MessageTypeSuccess)
		}
		return v.load()
	case sessionsReloadMsg:
		return v.load()
	case tea.KeyPressMsg:
		if handled, cmd := v.confirm.HandleKey(m.String()); handled {
			return cmd
		}
		switch m.String() {
		case "enter":
			if v.cursor < 0 || v.cursor >= len(v.sessions) {
				return nil
			}
			id := v.sessions[v.cursor].ID
			return func() tea.Msg {
				return tuicore.NavigateMsg{Location: tuicore.LocMemoSessionItems(id), Action: tuicore.NavPush}
			}
		case "n":
			return v.startNewSession()
		case "p":
			return v.syncSelected(state, "push")
		case "f":
			return v.syncSelected(state, "fetch")
		case "d", "X":
			if v.cursor < 0 || v.cursor >= len(v.sessions) {
				return nil
			}
			id := v.sessions[v.cursor].ID
			v.confirm.Show("Delete session "+id+"?", true, func() tea.Cmd { return v.doGC(id) })
			return nil
		case "j", "down":
			if v.cursor < len(v.sessions)-1 {
				v.cursor++
			}
		case "k", "up":
			if v.cursor > 0 {
				v.cursor--
			}
		case "g", "home":
			v.cursor = 0
		case "G", "end":
			v.cursor = len(v.sessions) - 1
		}
	}
	return nil
}

// startNewSession opens an inline huh form for the new session id.
func (v *sessionsView) startNewSession() tea.Cmd {
	v.inputMode = true
	v.newID = ""
	idField := huh.NewInput().
		Key("id").
		Title(tuicore.PadLabel("Session ID")).
		Placeholder("session-id").
		CharLimit(100).
		Value(&v.newID)
	v.newForm = huh.NewForm(huh.NewGroup(idField, tuicore.NewSubmitField())).
		WithTheme(tuicore.FormTheme()).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(tuicore.FormKeyMap())
	return v.newForm.Init()
}

// updateInput feeds the new-session form and opens the session it creates.
func (v *sessionsView) updateInput(msg tea.Msg) tea.Cmd {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok && keyMsg.String() == "esc" {
		v.inputMode = false
		v.newForm = nil
		return nil
	}
	if v.newForm == nil {
		return nil
	}
	form, cmd := v.newForm.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		v.newForm = f
	}
	if v.newForm.State == huh.StateCompleted {
		id := strings.TrimSpace(v.newID)
		v.inputMode = false
		v.newForm = nil
		res := memo.InitSession(gitmsg.ReadWorkspace(v.workdir), id)
		return func() tea.Msg {
			if !res.Success {
				return sessionSyncMsg{summary: "Create failed: " + res.Error.Text(), isErr: true}
			}
			return tuicore.NavigateMsg{Location: tuicore.LocMemoSessionItems(res.Data), Action: tuicore.NavPush}
		}
	}
	return cmd
}

// doGC deletes the session's repo and reloads the list.
func (v *sessionsView) doGC(id string) tea.Cmd {
	return func() tea.Msg {
		_ = memo.GCSession(id)
		return sessionsReloadMsg{}
	}
}

// syncSelected pushes or fetches the selected session's gitmsg/memo branch to
// its remote. Runs async (network) and reports via sessionSyncMsg; the missing
// remote / not-found cases surface as the result error so no pre-check is needed.
func (v *sessionsView) syncSelected(state *tuicore.State, action string) tea.Cmd {
	if v.cursor < 0 || v.cursor >= len(v.sessions) {
		return nil
	}
	id := v.sessions[v.cursor].ID
	if action == "push" {
		state.SetMessage("Pushing session "+id+"…", tuicore.MessageTypeSuccess)
		return func() tea.Msg {
			res := memo.PushSession(id)
			if !res.Success {
				return sessionSyncMsg{summary: "Push failed: " + res.Error.Text(), isErr: true}
			}
			return sessionSyncMsg{summary: "Pushed session " + id}
		}
	}
	state.SetMessage("Fetching session "+id+"…", tuicore.MessageTypeSuccess)
	return func() tea.Msg {
		res := memo.FetchSession(id)
		if !res.Success {
			return sessionSyncMsg{summary: "Fetch failed: " + res.Error.Text(), isErr: true}
		}
		return sessionSyncMsg{summary: "Fetched session " + id}
	}
}

// Render renders the sessions list with metadata.
func (v *sessionsView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	v.SetSize(wrapper.ContentWidth(), wrapper.ContentHeight())

	var lines []string
	if !v.loaded {
		lines = append(lines, "Loading...")
	} else if len(v.sessions) == 0 {
		lines = append(lines, tuicore.Dim.Render("(no sessions — press 'n' to create)"))
	} else {
		// Per session: top line is id + meta, followed by up to 3 subjects
		// (dimmed, truncated). The selection bar spans every line so the
		// visual selection is unambiguous.
		//
		// Column alignment: every column-2 of every line aligns to the same
		// gutter. On subject rows that gutter holds the age column (6) +
		// 2-space gap + author column (16) + 2-space gap = 26 chars before
		// the subject. The id+padding above must fill the same 26 chars so
		// the meta string starts at the same column the subject does.
		ageCol := 6
		authorCol := 16
		gutter := ageCol + 2 + authorCol + 2 // = 26
		idColWidth := gutter                 // id padded to gutter so meta aligns with subject
		for i, s := range v.sessions {
			bar := " "
			id := s.ID
			if i == v.cursor {
				bar = tuicore.Title.Render("▏")
				id = tuicore.Bold.Render(s.ID)
			}
			count := fmt.Sprintf("%d memos", s.MemoCount)
			if s.MemoCount == 1 {
				count = "1 memo"
			}
			meta := []string{count, memo.FormatAge(v.ws, s.LastUsed)}
			if s.HasRemote {
				meta = append(meta, "remote")
			}
			pad := idColWidth - len(s.ID)
			if pad < 1 {
				pad = 1
			}
			top := fmt.Sprintf("%s   %s%s%s", bar, id, strings.Repeat(" ", pad), tuicore.Dim.Render(strings.Join(meta, " · ")))
			lines = append(lines, top)

			recents := s.RecentMemos
			if len(recents) == 0 {
				lines = append(lines, fmt.Sprintf("%s   %s", bar, tuicore.Dim.Render("(no memos)")))
			} else {
				maxSubjectWidth := v.width - 4 - gutter
				for _, rec := range recents {
					subj := strings.TrimSpace(rec.Subject)
					if subj == "" {
						continue
					}
					subj = truncateSubject(subj, maxSubjectWidth)
					age := memo.FormatAge(v.ws, rec.Timestamp)
					author := truncateSubject(text.WithoutBadge(rec.Author), authorCol)
					lines = append(lines, fmt.Sprintf("%s   %s",
						bar,
						tuicore.Dim.Render(fmt.Sprintf("%-*s  %-*s  %s", ageCol, age, authorCol, author, subj)),
					))
				}
			}
			if i < len(v.sessions)-1 {
				lines = append(lines, "")
			}
		}
	}
	body := strings.Join(lines, "\n")

	var footer string
	switch {
	case v.confirm.IsActive():
		footer = v.confirm.Render()
	case v.inputMode && v.newForm != nil:
		footer = tuicore.FormFooter(false, v.newForm.Errors())
		// Show form above footer too — it's a single-input form so render inline at bottom.
		body = body + "\n\n" + v.newForm.View()
	default:
		footer = tuicore.RenderFooter(state.Registry, tuicore.MemoSessions, nil)
	}
	return wrapper.Render(body, footer)
}

type sessionsReloadMsg struct{}

// sessionSyncMsg carries the result of a session push or fetch, or the error of a create.
type sessionSyncMsg struct {
	summary string
	isErr   bool
}

// truncateSubject shortens a subject to the given visible width, appending an
// ellipsis when the original exceeds the budget. A non-positive max returns
// the subject unchanged so callers don't have to guard their width math.
func truncateSubject(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	if max <= 1 {
		return s[:max]
	}
	return s[:max-1] + "…"
}
