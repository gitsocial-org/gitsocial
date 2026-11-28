// util_register_test.go - The memo card badges an expired memo by resolve.Expired
package tuimemo

import (
	"testing"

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
		card := memoToCard(memoItemData{Memo: memo.Memo{Subject: "A memo", Labels: []string{"expires/" + c.date}}, Today: "2026-03-01"})
		if card.Header.Badge != c.want {
			t.Errorf("expires/%s: badge %q, want %q", c.date, card.Header.Badge, c.want)
		}
	}
}
