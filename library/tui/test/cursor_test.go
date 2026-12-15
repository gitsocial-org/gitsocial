// cursor_test.go - List cursor must survive fetch and back-navigation
package test

import (
	"fmt"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// selectionReader is implemented by list views that expose their focused item.
type selectionReader interface {
	SelectedDisplayItem() (tuicore.DisplayItem, bool)
}

func timelineSelection(t *testing.T, h *Harness) tuicore.DisplayItem {
	t.Helper()
	sr, ok := h.CurrentView().(selectionReader)
	if !ok {
		t.Fatalf("current view %T does not expose SelectedDisplayItem", h.CurrentView())
	}
	item, ok := sr.SelectedDisplayItem()
	if !ok {
		t.Fatal("no timeline selection (fixture needs >= 2 timeline items)")
	}
	return item
}

// A completed fetch must not move the timeline cursor. Regression: the timeline
// load message is applied twice (SetDisplayItems + the view's own handleLoaded),
// which used to reset the cursor to the top on every fetch.
func TestTimelineCursorSurvivesFetch(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	h.Navigate("/social/timeline")
	h.SendKey("down") // move off the top

	before := timelineSelection(t, h)
	h.sendMsg(tuisocial.FetchCompletedMsg{}) // exact path the `f` key completes through
	after := timelineSelection(t, h)

	if after.ItemID() != before.ItemID() {
		t.Fatalf("fetch reset the cursor: before=%q after=%q", before.ItemID(), after.ItemID())
	}
}

// pastFirstPageRow is a row of the second page of a list of tuicore.PageSize rows.
const pastFirstPageRow = tuicore.PageSize + 19

// rowCounter is implemented by list views that count their loaded rows.
type rowCounter interface {
	GetItemCount() int
}

// selectPastFirstPage moves the cursor to pastFirstPageRow, which loads the second page, and returns the selected item and the loaded rows.
func selectPastFirstPage(t *testing.T, h *Harness) (tuicore.DisplayItem, int) {
	t.Helper()
	h.SendKey("end")
	for range pastFirstPageRow - (tuicore.PageSize - 1) {
		h.SendKey("down")
	}
	loaded := h.CurrentView().(rowCounter).GetItemCount()
	if loaded <= pastFirstPageRow {
		t.Fatalf("loaded rows = %d, want more than %d", loaded, pastFirstPageRow)
	}
	return timelineSelection(t, h), loaded
}

// assertSelectionKept fails when the selection is not on want or the view lost loaded rows.
func assertSelectionKept(t *testing.T, h *Harness, want tuicore.DisplayItem, loaded int) {
	t.Helper()
	if got := timelineSelection(t, h); got.ItemID() != want.ItemID() {
		t.Errorf("selection = %q, want %q", got.ItemID(), want.ItemID())
	}
	if got := h.CurrentView().(rowCounter).GetItemCount(); got < loaded {
		t.Errorf("loaded rows = %d, want at least %d", got, loaded)
	}
}

// TestListCursor_pastTheFirstPage: a reload of the timeline and of the posts of a list keeps the selection on its item past the first page, with the loaded rows.
func TestListCursor_pastTheFirstPage(t *testing.T) {
	fullTierOnly(t)
	f := SetupFixture(t)
	ws := gitmsg.ReadWorkspace(f.Workdir)
	for i := range tuicore.PageSize + 30 {
		if res := social.CreatePost(ws, fmt.Sprintf("Paged post %d", i), nil); !res.Success {
			t.Fatalf("CreatePost %d: %s", i, res.Error.Message)
		}
	}
	if res := social.CreateList(ws, "paged", "Paged"); !res.Success {
		t.Fatalf("CreateList: %s", res.Error.Message)
	}
	if res, _ := social.AddRepositoryToList(ws, "paged", string(ws.RepoURL), "gitmsg/social", false); !res.Success {
		t.Fatalf("AddRepositoryToList: %s", res.Error.Message)
	}
	back := func(t *testing.T, h *Harness) {
		t.Helper()
		path := h.CurrentPath()
		h.SendKey("enter")
		if h.CurrentPath() == path {
			t.Fatalf("enter did not open a detail from %q", path)
		}
		h.SendKey("esc")
		if h.CurrentPath() != path {
			t.Fatalf("esc did not return to %q (got %q)", path, h.CurrentPath())
		}
	}
	t.Run("timelineBack", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.Navigate("/social/timeline")
		want, loaded := selectPastFirstPage(t, h)
		back(t, h)
		assertSelectionKept(t, h, want, loaded)
	})
	t.Run("timelineFetch", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.Navigate("/social/timeline")
		want, loaded := selectPastFirstPage(t, h)
		h.sendMsg(tuisocial.FetchCompletedMsg{})
		assertSelectionKept(t, h, want, loaded)
	})
	t.Run("timelineAfterTheFetchOfAnAddedRepository", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.Navigate("/social/timeline")
		want, loaded := selectPastFirstPage(t, h)
		h.sendMsg(tuisocial.RepoFetchedAfterAddMsg{RepoURL: "https://forge.example/other/app"})
		assertSelectionKept(t, h, want, loaded)
	})
	t.Run("listPostsBack", func(t *testing.T) {
		h := New(t, f.Workdir, f.CacheDir)
		h.NavigateTo(tuicore.LocList("paged"))
		want, loaded := selectPastFirstPage(t, h)
		back(t, h)
		assertSelectionKept(t, h, want, loaded)
	})
}

// Opening an item and pressing esc must return to the same row.
func TestTimelineCursorSurvivesBackNav(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	h.Navigate("/social/timeline")
	h.SendKey("down")

	before := timelineSelection(t, h)
	listPath := h.CurrentPath()

	h.SendKey("enter")
	if h.CurrentPath() == listPath {
		t.Skip("enter did not open a detail view for this fixture item")
	}
	h.SendKey("esc")
	if h.CurrentPath() != listPath {
		t.Fatalf("esc did not return to %q (got %q)", listPath, h.CurrentPath())
	}

	after := timelineSelection(t, h)
	if after.ItemID() != before.ItemID() {
		t.Fatalf("back-nav reset the cursor: before=%q after=%q", before.ItemID(), after.ItemID())
	}
}
