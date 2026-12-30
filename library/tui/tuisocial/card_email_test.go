// card_email_test.go - Tests that the email after the mark of a post card follows display.show_email
package tuisocial

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPostCard_markFollowsShowEmail: the card of a post, whose title is its author, prints no email after the author and the editor marks with display.show_email off; with it on, the author and the editor texts hold the email one time each, before the mark.
func TestPostCard_markFollowsShowEmail(t *testing.T) {
	post := social.Post{ItemHead: resolve.ItemHead{ID: "p", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}, IsEdited: true}, Content: "Hello", Editor: &resolve.Author{Name: "Bob", Email: "bob@example.test"},
		Display: social.Display{IsVerified: true, IsEditorVerified: true}}
	for _, tc := range []struct {
		show  bool
		want  []string
		count int
	}{
		{false, []string{"Ann ⚿", "✎ Bob ⚿"}, 0},
		{true, []string{"Ann <ann@example.test> ⚿", "✎ Bob <bob@example.test> ⚿"}, 1},
	} {
		got := ansi.Strip(tuicore.RenderCard(PostToCardWithOptions(post, nil, PostToCardOptions{ShowEmail: tc.show}), tuicore.CardOptions{Width: 200, WrapWidth: 199}))
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("show_email %v: card %q, want %q", tc.show, got, want)
			}
		}
		for _, email := range []string{"ann@example.test", "bob@example.test"} {
			if n := strings.Count(got, email); n != tc.count {
				t.Errorf("show_email %v: card %q has %q %d times, want %d", tc.show, got, email, n, tc.count)
			}
		}
	}
}

// TestPostCard_editorMarkWithNoEditor: a post with the editor mark and no editor, as a post of a notification can be, renders its card with no editor text and no editor email.
func TestPostCard_editorMarkWithNoEditor(t *testing.T) {
	post := social.Post{ItemHead: resolve.ItemHead{ID: "p", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}, IsEdited: true}, Content: "Hello", Display: social.Display{IsVerified: true, IsEditorVerified: true}}
	for _, show := range []bool{false, true} {
		card := PostToCardWithOptions(post, nil, PostToCardOptions{ShowEmail: show})
		if card.Header.EditorVerifiedEmail != "" || card.Header.EditedBy != "" {
			t.Errorf("show_email %v: editor email %q, edited by %q, want none", show, card.Header.EditorVerifiedEmail, card.Header.EditedBy)
		}
		if got := ansi.Strip(tuicore.RenderCard(card, tuicore.CardOptions{Width: 200, WrapWidth: 199})); !strings.Contains(got, "Hello") {
			t.Errorf("show_email %v: card %q, want the text of the post", show, got)
		}
	}
}

// TestPostDetail_keepsTheEmailOfTheMark: the anchor card of a post detail holds the email of its verified author in the name, one time, for each value of display.show_email; a comment under it follows the setting.
func TestPostDetail_keepsTheEmailOfTheMark(t *testing.T) {
	ann := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}, Content: "Hello", Display: social.Display{IsVerified: true}}
	bob := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Author: resolve.Author{Name: "Bob", Email: "bob@example.test"}}, Type: social.PostTypeComment, Content: "Hi", Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Depth: 1, Display: social.Display{IsVerified: true}}
	for _, show := range []bool{false, true} {
		v := newPostView(t.TempDir())
		v.width, v.height, v.showEmail = 200, 200, show
		v.thread, v.post, v.requestedPostID = []social.Post{ann, bob}, ann, "#commit:aa0000000001"
		got := ansi.Strip(v.renderContent())
		if !strings.Contains(got, "Ann <ann@example.test> ⚿") || strings.Count(got, "ann@example.test") != 1 {
			t.Errorf("show_email %v: detail %q, want Ann <ann@example.test> ⚿ one time", show, got)
		}
		if n := strings.Count(got, "bob@example.test"); n != map[bool]int{false: 0, true: 1}[show] {
			t.Errorf("show_email %v: detail %q has the email of the comment %d times", show, got, n)
		}
	}
}

// TestPostHistory_detailKeepsTheEmailOfTheMark: the detail of a version of the post history holds the email of its verified author in the name, one time, for each value of display.show_email.
func TestPostHistory_detailKeepsTheEmailOfTheMark(t *testing.T) {
	post := social.Post{ItemHead: resolve.ItemHead{ID: "a", Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}, IsEdited: true}, Content: "Hello", Editor: &resolve.Author{Name: "Bob", Email: "bob@example.test"}, Display: social.Display{IsVerified: true, IsEditorVerified: true}}
	for _, show := range []bool{false, true} {
		got := ansi.Strip(postVersionItem{Post: post, ShowEmail: show}.RenderDetail(200))
		if !strings.Contains(got, "Ann <ann@example.test> ⚿") || strings.Count(got, "ann@example.test") != 1 {
			t.Errorf("show_email %v: detail %q, want Ann <ann@example.test> ⚿ one time", show, got)
		}
		if !strings.Contains(got, "✎ Bob <bob@example.test> ⚿") || strings.Count(got, "bob@example.test") != 1 {
			t.Errorf("show_email %v: detail %q, want ✎ Bob <bob@example.test> ⚿ one time", show, got)
		}
	}
}
