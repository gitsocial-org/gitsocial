// card_email_test.go - Tests that the memo card, whose title is a subject, keeps the email after the mark
package tuimemo

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMemoCard_subjectKeepsTheEmail: the memo card prints the email of the author mark after its subject for each value of display.show_email.
func TestMemoCard_subjectKeepsTheEmail(t *testing.T) {
	m := memo.Memo{ItemHead: resolve.ItemHead{ID: "m", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}, Subject: "Use the cache"}
	for _, show := range []bool{false, true} {
		item := tuicore.NewItem("m", "memo", "memo", time.Time{}, memoItemData{Memo: m, ShowEmail: show})
		item.VerifiedEmail = "ann@example.test"
		got := ansi.Strip(tuicore.RenderCard(item.ToCard(nil), tuicore.CardOptions{Width: 200, WrapWidth: 199}))
		if !strings.Contains(got, "Use the cache ⚿ <ann@example.test>") {
			t.Errorf("show_email %v: card %q, want the email after the mark", show, got)
		}
	}
}
