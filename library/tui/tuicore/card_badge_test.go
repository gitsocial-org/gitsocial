// card_badge_test.go - Tests that the verified mark of a card header names the email that its binding covers
package tuicore

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// badgeANSI matches the color codes and the hyperlinks of a render.
var badgeANSI = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

// TestCard_badgeShowsTheEmail: a mark is followed by the email that it covers, also with the email setting off; an email that the text before the mark ends with as "<email>" is not shown again, and a title that holds another or a longer address does not hide it; the email goes through text.SafeLine; the editor mark names the editor email; no mark shows no email; an item copies its email to the header.
func TestCard_badgeShowsTheEmail(t *testing.T) {
	opts := CardOptions{Width: 120, WrapWidth: 119}
	for _, tc := range []struct {
		name   string
		header CardHeader
		want   []string
		count  map[string]int
	}{
		{"author mark", CardHeader{Title: "Ann", VerifiedEmail: "ann@example.test"}, []string{"Ann ⚿ <ann@example.test>"}, nil},
		{"subject title", CardHeader{Title: "Fix the login", VerifiedEmail: "ann@example.test"}, []string{"Fix the login ⚿ <ann@example.test>"}, nil},
		{"email in the title", CardHeader{Title: "Ann <ann@example.test>", VerifiedEmail: "ann@example.test"}, nil, map[string]int{"ann@example.test": 1}},
		{"editor mark", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob", EditorVerifiedEmail: "bob@example.test"}, []string{"✎ Bob ⚿ <bob@example.test>"}, map[string]int{"ann@example.test": 0}},
		{"editor email in its name", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob <bob@example.test>", EditorVerifiedEmail: "bob@example.test"}, nil, map[string]int{"bob@example.test": 1}},
		{"no mark", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob"}, nil, map[string]int{"⚿": 0, "<": 0}},
		{"a mark in the email text", CardHeader{Title: "Ann", VerifiedEmail: "ann⚿@example.test"}, nil, map[string]int{"⚿": 1}},
		{"another address in the title", CardHeader{Title: "Anna <anna@example.test>", VerifiedEmail: "anna@example.tes"}, []string{"⚿ <anna@example.tes>"}, nil},
		{"a longer address in the subject", CardHeader{Title: "Fix the login of anna@example.test.org", VerifiedEmail: "anna@example.test"}, []string{"anna@example.test.org ⚿ <anna@example.test>"}, nil},
		{"another address of the editor", CardHeader{Title: "Ann", IsEdited: true, EditedBy: "Bob <bob@example.test>", EditorVerifiedEmail: "bob@example.tes"}, []string{"⚿ <bob@example.tes>"}, nil},
		{"an escape sequence in the email", CardHeader{Title: "Anna", VerifiedEmail: "anna@example.test\x1b[8m.evil.test"}, []string{"⚿ <anna@example.test[8m.evil.test>"}, nil},
	} {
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
	if got := RenderCard(Card{Header: CardHeader{Title: "Anna", VerifiedEmail: "anna@example.test\x1b[8m"}}, opts); strings.Contains(got, "\x1b[8m") {
		t.Errorf("render = %q, want no escape sequence of the email", got)
	}
	item := NewItem("x", "test-badge", "none", time.Time{}, nil)
	item.VerifiedEmail = "ann@example.test"
	if got := item.ToCard(nil).Header.VerifiedEmail; got != "ann@example.test" {
		t.Errorf("ToCard().Header.VerifiedEmail = %q, want the email of the item", got)
	}
}
