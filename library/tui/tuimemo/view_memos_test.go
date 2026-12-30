// view_memos_test.go - The memo list reports a failed load
package tuimemo

import (
	"errors"
	"os"
	"testing"
	"time"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMain initializes the bubblezone global manager the card list requires.
func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// TestMemosLoadFailureSurfaces checks that a failed memo load reaches the status bar.
func TestMemosLoadFailureSurfaces(t *testing.T) {
	view := newMemosView(t.TempDir())
	state := &tuicore.State{}
	view.Update(memosLoadedMsg{err: errors.New("list memos: no such tier")}, state)
	if state.Message != "list memos: no such tier" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
	if !view.loaded {
		t.Error("a failed load left the view loading; the panel would keep saying Loading")
	}
}

// TestMemosLoad_cardsOfTheValue: a memo card of the load marks the user of the value as own and reads the expired badge on the date of the value.
func TestMemosLoad_cardsOfTheValue(t *testing.T) {
	ws := gitmsg.Workspace{RepoURL: "local:/work/repo", Email: "me@example.com", Today: "2099-06-01"}
	m := memo.Memo{ItemHead: resolve.ItemHead{ID: "#commit:abc123456789@gitmsg/memo", Repository: ws.RepoURL, Branch: "gitmsg/memo", Author: resolve.Author{Name: "Me", Email: ws.Email}, Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC), Labels: []string{"expires/2099-01-01"}}, Subject: "note"}
	view := newMemosView(t.TempDir())
	view.Update(memosLoadedMsg{memos: []memo.Memo{m}, verified: []string{""}, ws: ws}, &tuicore.State{})
	items := view.cardList.Items()
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if card := items[0].ToCard(nil); !card.Header.IsMe || card.Header.Badge != "expired" {
		t.Errorf("card own = %v, badge = %q, want own and expired on %s", card.Header.IsMe, card.Header.Badge, ws.Today)
	}
}
