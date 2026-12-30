// card_email_test.go - Tests that the email after the mark of a pm card follows display.show_email, and that the issue card, whose title is a subject, keeps it
package tuipm

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPMCards_markFollowsShowEmail: the issue card prints the email of the author mark after its subject for each value of display.show_email, and the editor text holds the email only with the setting on; the milestone and the sprint cards, whose title is the author, print no email after the mark with the setting off and the email in the title with it on.
func TestPMCards_markFollowsShowEmail(t *testing.T) {
	ann := resolve.Author{Name: "Ann", Email: "ann@example.test"}
	issue := pm.Issue{ItemHead: resolve.ItemHead{ID: "i", Subject: "Crash", Author: ann, IsEdited: true}, Editor: &resolve.Author{Name: "Bob", Email: "bob@example.test"}}
	for _, show := range []bool{false, true} {
		cards := map[string]tuicore.Item{
			"issue":     tuicore.NewItem("i", "pm", "issue", issue.Timestamp, issueItemData{Issue: issue, ShowEmail: show}),
			"milestone": tuicore.NewItem("m", "pm", "milestone", issue.Timestamp, milestoneItemData{Milestone: pm.Milestone{ItemHead: resolve.ItemHead{ID: "m", Subject: "Beta", Author: ann}}, ShowEmail: show}),
			"sprint":    tuicore.NewItem("s", "pm", "sprint", issue.Timestamp, sprintItemData{Sprint: pm.Sprint{ItemHead: resolve.ItemHead{ID: "s", Subject: "Week", Author: ann}}, ShowEmail: show}),
		}
		editor := map[bool]string{false: "✎ Bob ⚿", true: "✎ Bob <bob@example.test> ⚿"}[show]
		author := map[bool]string{false: "Ann ⚿", true: "Ann <ann@example.test> ⚿"}[show]
		want := map[string][]string{"issue": {"Crash ⚿ <ann@example.test>", editor}, "milestone": {author}, "sprint": {author}}
		for name, item := range cards {
			item.VerifiedEmail, item.EditorVerifiedEmail = "ann@example.test", "bob@example.test"
			got := ansi.Strip(tuicore.RenderCard(item.ToCard(nil), tuicore.CardOptions{Width: 200, WrapWidth: 199}))
			for _, w := range want[name] {
				if !strings.Contains(got, w) {
					t.Errorf("%s, show_email %v: card %q, want %q", name, show, got, w)
				}
			}
			if n := strings.Count(got, "ann@example.test"); n != map[bool]int{false: 0, true: 1}[show] && name != "issue" {
				t.Errorf("%s, show_email %v: card %q has the author email %d times", name, show, got, n)
			}
			if n := strings.Count(got, "bob@example.test"); n != map[bool]int{false: 0, true: 1}[show] && name == "issue" {
				t.Errorf("issue, show_email %v: card %q has the editor email %d times", show, got, n)
			}
		}
	}
}
