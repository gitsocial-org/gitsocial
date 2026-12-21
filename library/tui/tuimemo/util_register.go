// util_register.go - Memo extension TUI registration: views, card renderer, nav target
package tuimemo

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// init registers the memo views, card renderer, dimmed checker, nav target and message handler.
func init() {
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/list",
		Context:   tuicore.MemoList,
		Title:     "Memos",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
		Component: "CardList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/project",
		Context:   tuicore.MemoList,
		Title:     "Project Memos",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.project",
		Component: "CardList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/inherited",
		Context:   tuicore.MemoInheritedList,
		Title:     "Inherited Memos",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.inherited",
		Component: "CardList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/personal",
		Context:   tuicore.MemoPersonalList,
		Title:     "Personal Memos",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.personal",
		Component: "CardList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/session",
		Context:   tuicore.MemoSessions,
		Title:     "Sessions",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.session",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/session/items",
		Context:   tuicore.MemoList,
		Title:     "Session Memos",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.session",
		Component: "CardList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/inherits",
		Context:   tuicore.MemoInherits,
		Title:     "Inherited Sources",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo.inherited",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/detail",
		Context:   tuicore.MemoDetail,
		Title:     "Memo Detail",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
		Component: "SectionList",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/history",
		Context:   tuicore.MemoHistory,
		Title:     "Memo History",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
		Component: "VersionPicker",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/history/diff",
		Context:   tuicore.MemoHistoryDiff,
		Title:     "Memo Diff",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/edit",
		Context:   tuicore.MemoDetail,
		Title:     "Edit Memo",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
	})
	tuicore.RegisterViewMeta(tuicore.ViewMeta{
		Path:      "/memo/new",
		Context:   tuicore.MemoDetail,
		Title:     "New Memo",
		Icon:      protocol.TypeGlyph("memo", ""),
		NavItemID: "memo",
	})
	tuicore.RegisterMessageHandler(handleMemoMessages)
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "memo", Type: "memo"},
		func(id string) tuicore.Location { return tuicore.LocMemoDetail(id) },
	)
	tuicore.RegisterCardRenderer(
		tuicore.ItemType{Extension: "memo", Type: "memo"},
		memoCardRenderer,
	)
	tuicore.RegisterDimmedChecker(
		tuicore.ItemType{Extension: "memo", Type: "memo"},
		memoDimmedChecker,
	)
}

// Register adds memo views to the host.
func Register(host tuicore.ViewHost) {
	state := host.State()
	host.AddView("/memo/list", newMemosView(state.Workdir))
	host.AddView("/memo/project", newProjectMemosView(state.Workdir))
	host.AddView("/memo/inherited", newInheritedMemosView(state.Workdir))
	host.AddView("/memo/personal", newPersonalMemosView(state.Workdir))
	host.AddView("/memo/session", newSessionsView(state.Workdir))
	host.AddView("/memo/session/items", newSessionItemsView(state.Workdir))
	host.AddView("/memo/inherits", newInheritsView(state.Workdir))
	host.AddView("/memo/detail", newMemoDetailView(state.Workdir))
	host.AddView("/memo/history", newMemoHistoryView(state.Workdir))
	host.AddView("/memo/history/diff", newMemoHistoryDiffView(state.Workdir))
	host.AddView("/memo/edit", newMemoFormView(state.Workdir))
	host.AddView("/memo/new", newMemoCreateFormView(state.Workdir))
}

// memoItemData wraps a memo with display context for card rendering.
type memoItemData struct {
	Memo         memo.Memo
	ShowEmail    bool
	UserEmail    string
	WorkspaceURL protocol.RepoID
	Today        string // the UTC date YYYY-MM-DD the expired badge is read on
}

// memoCardRenderer renders a memo as a Card.
func memoCardRenderer(data any, _ tuicore.ItemResolver) tuicore.Card {
	switch d := data.(type) {
	case memoItemData:
		return memoToCard(d)
	case memo.Memo:
		return memoToCard(memoItemData{Memo: d, Today: time.Now().UTC().Format(time.DateOnly)})
	}
	return tuicore.Card{Header: tuicore.CardHeader{Title: "Invalid memo"}}
}

// memoDimmedChecker dims retracted or stale memos.
func memoDimmedChecker(data any) bool {
	switch d := data.(type) {
	case memoItemData:
		return d.Memo.IsRetracted
	case memo.Memo:
		return d.IsRetracted
	}
	return false
}

// memoToCard converts a memo into the standard Card display unit.
func memoToCard(d memoItemData) tuicore.Card {
	m := d.Memo
	authorName := m.Author.Name
	if d.ShowEmail && m.Author.Email != "" {
		authorName += " <" + m.Author.Email + ">"
	}
	if authorName == "" {
		authorName = "(unknown)"
	}

	subtitle := []tuicore.HeaderPart{
		{Text: authorName},
	}
	if !m.Timestamp.IsZero() {
		subtitle = append(subtitle, tuicore.HeaderPart{Text: tuicore.FormatTime(m.Timestamp)})
	}
	if m.Tier != "" {
		subtitle = append(subtitle, tuicore.HeaderPart{Text: "[" + string(m.Tier) + "]"})
	}
	for _, l := range m.Labels {
		loc := tuicore.LocFacet("label", l)
		subtitle = append(subtitle, tuicore.HeaderPart{Text: l, Link: &loc})
	}
	isWorkspace := d.WorkspaceURL != "" && m.Repository == d.WorkspaceURL
	if ref := tuicore.BuildRef(m.ID, m.Repository, m.Branch, isWorkspace); ref != "" {
		var refLink *tuicore.Location
		if !isWorkspace && m.Repository != "" && !strings.HasPrefix(string(m.Repository), "local:") {
			loc := tuicore.LocRepository(m.Repository, m.Branch)
			refLink = &loc
		}
		subtitle = append(subtitle, tuicore.HeaderPart{Text: ref, Link: refLink})
	}

	badge := ""
	switch {
	case m.IsRetracted:
		badge = "retracted"
	case resolve.Expired(m.Labels, d.Today):
		badge = "expired"
	}

	card := tuicore.Card{
		Header: tuicore.CardHeader{
			Icon:           protocol.TypeGlyph("memo", ""),
			Title:          m.Subject,
			TitleIsSubject: true,
			Subtitle:       subtitle,
			Badge:          badge,
			IsEdited:       m.IsEdited,
			IsRetracted:    m.IsRetracted,
			IsStale:        m.IsStale,
		},
		Content:      tuicore.CardContent{Text: m.Body},
		ContentLinks: tuicore.ExtractContentLinks(m.Body, m.Repository, ""),
	}
	if d.UserEmail != "" && resolve.SamePerson(m.Author.Email, d.UserEmail) {
		card.Header.IsMe = true
	}
	if d.WorkspaceURL != "" && m.Repository == d.WorkspaceURL {
		card.Header.IsOwnRepo = true
	}
	return card
}

// memosVerified returns the email of the author mark of each memo, which shows no editor; a memo of a local tier repository has no binding.
func memosVerified(memos []memo.Memo) []string {
	keys := make([]protocol.CommitKey, len(memos))
	for i, m := range memos {
		if !strings.HasPrefix(string(m.Repository), "local:") {
			keys[i] = protocol.CommitKey{RepoURL: m.Repository, Hash: protocol.RefHash(m.ID)}
		}
	}
	marks := identity.VerifiedItemBatch(keys)
	verified := make([]string, len(memos))
	for i := range memos {
		verified[i] = identity.AuthorMarkWithNoEditor(marks[keys[i]])
	}
	return verified
}

// handleMemoMessages dispatches memo extension messages (form submit results).
func handleMemoMessages(msg tea.Msg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	switch m := msg.(type) {
	case memoEditedMsg:
		return handleMemoEdited(m, ctx)
	case memoCreatedMsg:
		return handleMemoCreated(m, ctx)
	case memoPromotedMsg:
		return handleMemoPromoted(m, ctx)
	}
	return false, nil
}

// handleMemoPromoted surfaces the promote result: on success, toast the target
// tier and navigate to the promoted copy's detail (NavPush keeps the source
// memo on the back stack).
func handleMemoPromoted(msg memoPromotedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		return true, nil
	}
	statusCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Promoted to %s: %s", msg.Tier, msg.Memo.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(statusCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocMemoDetail(msg.Memo.ID),
			Action:   tuicore.NavPush,
		}
	})
}

// handleMemoEdited handles the result of a memo edit form submission.
// On success, navigate back to the memo's detail view (NavReplace so /memo/edit
// is removed from the back stack) and surface a brief status message.
func handleMemoEdited(msg memoEditedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	statusCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Updated: %s", msg.Memo.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(statusCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocMemoDetail(msg.MemoID),
			Action:   tuicore.NavReplace,
		}
	})
}

// handleMemoCreated handles the result of a memo create form submission.
// On success, replace /memo/new with the new memo's detail view and surface
// a brief status message; on error, keep the form mounted and show the error.
func handleMemoCreated(msg memoCreatedMsg, ctx tuicore.AppContext) (bool, tea.Cmd) {
	if msg.Err != nil {
		ctx.Host().SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
		// Pass through so the form clears its submitting state and the user can retry
		return false, nil
	}
	statusCmd := ctx.Host().SetMessageWithTimeout(
		fmt.Sprintf("Created: %s", msg.Memo.Subject),
		tuicore.MessageTypeSuccess,
		5*time.Second,
	)
	return true, tea.Batch(statusCmd, func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocMemoDetail(msg.Memo.ID),
			Action:   tuicore.NavReplace,
		}
	})
}
