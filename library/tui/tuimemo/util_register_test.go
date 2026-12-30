// util_register_test.go - The memo card badges an expired memo by resolve.Expired
package tuimemo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
)

// TestMemoToCard_expiredBadge: a memo whose expires/ date is before the date of the list has the badge expired, and one of that date or the day after has none.
func TestMemoToCard_expiredBadge(t *testing.T) {
	for _, c := range []struct {
		date, want string
	}{
		{"2026-02-28", "expired"},
		{"2026-03-01", ""},
		{"2026-03-02", ""},
	} {
		card := memoToCard(memoItemData{Memo: memo.Memo{ItemHead: resolve.ItemHead{Subject: "A memo", Labels: []string{"expires/" + c.date}}}, Today: "2026-03-01"})
		if card.Header.Badge != c.want {
			t.Errorf("expires/%s: badge %q, want %q", c.date, card.Header.Badge, c.want)
		}
	}
}

// TestMemoToCard_meByKey: the me mark of a memo card finds the user in another case of the email.
func TestMemoToCard_meByKey(t *testing.T) {
	if !memoToCard(memoItemData{Memo: memo.Memo{ItemHead: resolve.ItemHead{Author: resolve.Author{Email: "Bob@Example.com"}}}, UserEmail: "bob@example.com"}).Header.IsMe {
		t.Error("memo card has no me mark")
	}
}
