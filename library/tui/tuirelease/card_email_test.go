// card_email_test.go - Tests that the release card, whose title is a subject, keeps the email after the mark
package tuirelease

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestReleaseCard_subjectKeepsTheEmail: the release card prints the email of the author mark after its title for each value of display.show_email.
func TestReleaseCard_subjectKeepsTheEmail(t *testing.T) {
	rel := release.Release{ItemHead: resolve.ItemHead{ID: "r", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}, Subject: "First", Version: "1.0.0"}
	for _, show := range []bool{false, true} {
		item := tuicore.NewItem("r", "release", "release", time.Time{}, releaseItemData{Release: rel, ShowEmail: show})
		item.VerifiedEmail = "ann@example.test"
		got := ansi.Strip(tuicore.RenderCard(item.ToCard(nil), tuicore.CardOptions{Width: 200, WrapWidth: 199}))
		if !strings.Contains(got, "1.0.0 First ⚿ <ann@example.test>") {
			t.Errorf("show_email %v: card %q, want the email after the mark", show, got)
		}
	}
}
