// card_email_test.go - Tests that the pull request card, whose title is a subject, keeps the email after the mark, and that its editor text follows display.show_email
package tuireview

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRCard_subjectKeepsTheEmail: the pull request card prints the email of the author mark after its subject for each value of display.show_email, and the editor text holds the email only with the setting on, before the mark.
func TestPRCard_subjectKeepsTheEmail(t *testing.T) {
	pr := review.PullRequest{ItemHead: resolve.ItemHead{ID: "p", Subject: "Fix", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}, IsEdited: true}, State: review.PRStateOpen, Editor: &resolve.Author{Name: "Bob", Email: "bob@example.test"}}
	for _, show := range []bool{false, true} {
		item := tuicore.NewItem("p", "review", "pull-request", time.Time{}, prItemData{PR: pr, ShowEmail: show})
		item.VerifiedEmail, item.EditorVerifiedEmail = "ann@example.test", "bob@example.test"
		got := ansi.Strip(tuicore.RenderCard(item.ToCard(nil), tuicore.CardOptions{Width: 200, WrapWidth: 199}))
		editor := map[bool]string{false: "✎ Bob ⚿", true: "✎ Bob <bob@example.test> ⚿"}[show]
		for _, want := range []string{"Fix ⚿ <ann@example.test>", editor} {
			if !strings.Contains(got, want) {
				t.Errorf("show_email %v: card %q, want %q", show, got, want)
			}
		}
		if n := strings.Count(got, "bob@example.test"); n != map[bool]int{false: 0, true: 1}[show] {
			t.Errorf("show_email %v: card %q has the editor email %d times", show, got, n)
		}
	}
}
