// card_badge_test.go - Tests that the verified mark of a card header follows display.show_email, and that a subject card names the email of the mark
package tuicore

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// badgeANSI matches the color codes and the hyperlinks of a render.
var badgeANSI = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

// badgeCases renders each header and checks the texts that it must hold and the count of each text.
func badgeCases(t *testing.T, cases []struct {
	name   string
	header CardHeader
	want   []string
	count  map[string]int
}) {
	t.Helper()
	opts := CardOptions{Width: 120, WrapWidth: 119}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := badgeANSI.ReplaceAllString(RenderCard(Card{Header: tc.header}, opts), "")
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("header = %q, want %q", got, want)
				}
			}
			for text, n := range tc.count {
				if c := strings.Count(got, text); c != n {
					t.Errorf("header = %q has %q %d times, want %d", got, text, c, n)
				}
			}
		})
	}
}

// TestCard_markFollowsShowEmail: a card whose title is its author prints no email after the author, editor and adopter marks; the email shows only in a text that the adapters write with display.show_email on, one time; no mark shows no email; an item copies its email to the header.
func TestCard_markFollowsShowEmail(t *testing.T) {
	badgeCases(t, []struct {
		name   string
		header CardHeader
		want   []string
		count  map[string]int
	}{
		{"author mark", CardHeader{Title: "Ann", VerifiedEmail: "ann@example.test"}, []string{"Ann ⚿"}, map[string]int{"ann@example.test": 0}},
		{"email in the title", CardHeader{Title: "Ann <ann@example.test>", VerifiedEmail: "ann@example.test"}, []string{"Ann <ann@example.test> ⚿"}, map[string]int{"ann@example.test": 1}},
		{"editor mark", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob", EditorVerifiedEmail: "bob@example.test"}, []string{"✎ Bob ⚿"}, map[string]int{"bob@example.test": 0}},
		{"editor email in its name", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob <bob@example.test>", EditorVerifiedEmail: "bob@example.test"}, []string{"✎ Bob <bob@example.test> ⚿"}, map[string]int{"bob@example.test": 1}},
		{"adopter mark", CardHeader{Title: "Ann", AdopterName: "Maint", AdopterVerifiedEmail: "maint@example.test"}, []string{"adopted by Maint ⚿"}, map[string]int{"maint@example.test": 0}},
		{"adopter email in its name", CardHeader{Title: "Ann", AdopterName: "Maint <maint@example.test>", AdopterVerifiedEmail: "maint@example.test"}, []string{"adopted by Maint <maint@example.test> ⚿"}, map[string]int{"maint@example.test": 1}},
		{"no mark", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob"}, nil, map[string]int{"⚿": 0, "<": 0}},
	})
	escaped := CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob <bob@example.test\x1b[8m.evil.test>", EditorVerifiedEmail: "bob@example.test", AdopterName: "Maint <maint@example.test\x1b[8m.evil.test>", AdopterVerifiedEmail: "maint@example.test"}
	if got := RenderCard(Card{Header: escaped}, CardOptions{Width: 200, WrapWidth: 199}); strings.Contains(got, "\x1b[8m") {
		t.Errorf("render = %q, want no escape sequence of the editor and the adopter texts", got)
	}
	item := NewItem("x", "test-badge", "none", time.Time{}, nil)
	item.VerifiedEmail = "ann@example.test"
	if got := item.ToCard(nil).Header.VerifiedEmail; got != "ann@example.test" {
		t.Errorf("ToCard().Header.VerifiedEmail = %q, want the email of the item", got)
	}
}

// TestCard_subjectCardKeepsTheEmail: a card whose title is a subject prints the email of the author mark after it, as one safe line with no glyph; a subject that holds a longer address does not hide it; the editor and the adopter marks print no email.
func TestCard_subjectCardKeepsTheEmail(t *testing.T) {
	badgeCases(t, []struct {
		name   string
		header CardHeader
		want   []string
		count  map[string]int
	}{
		{"subject title", CardHeader{Title: "Fix the login", TitleIsSubject: true, VerifiedEmail: "ann@example.test"}, []string{"Fix the login ⚿ <ann@example.test>"}, nil},
		{"a longer address in the subject", CardHeader{Title: "Fix the login of anna@example.test.org", TitleIsSubject: true, VerifiedEmail: "anna@example.test"}, []string{"anna@example.test.org ⚿ <anna@example.test>"}, nil},
		{"a mark in the email text", CardHeader{Title: "Fix", TitleIsSubject: true, VerifiedEmail: "ann⚿@example.test"}, []string{"Fix ⚿ <ann@example.test>"}, map[string]int{"⚿": 1}},
		{"an escape sequence in the email", CardHeader{Title: "Fix", TitleIsSubject: true, VerifiedEmail: "anna@example.test\x1b[8m.evil.test"}, []string{"⚿ <anna@example.test[8m.evil.test>"}, nil},
		{"editor and adopter", CardHeader{Title: "Fix", TitleIsSubject: true, VerifiedEmail: "ann@example.test", IsEdited: true, EditedBy: "Bob", EditorVerifiedEmail: "bob@example.test", AdopterName: "Maint", AdopterVerifiedEmail: "maint@example.test"},
			[]string{"Fix ⚿ <ann@example.test> · ✎ Bob ⚿ · adopted by Maint ⚿"}, map[string]int{"bob@example.test": 0, "maint@example.test": 0}},
	})
	if got := RenderCard(Card{Header: CardHeader{Title: "Fix", TitleIsSubject: true, VerifiedEmail: "anna@example.test\x1b[8m"}}, CardOptions{Width: 120, WrapWidth: 119}); strings.Contains(got, "\x1b[8m") {
		t.Errorf("render = %q, want no escape sequence of the email", got)
	}
}
