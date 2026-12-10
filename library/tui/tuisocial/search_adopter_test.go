// search_adopter_test.go - Tests that a search card of an adopted copy keeps the facts that its verification mark reads
package tuisocial

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSearchCard_adoptedCopyKeepsItsAdopter: the issue and the pull request card of a search result of an adopted copy carry its adopts field and its adopter, so identity.VerifyTarget verifies the original.
func TestSearchCard_adoptedCopyKeepsItsAdopter(t *testing.T) {
	adopter := &resolve.Author{Name: "Maintainer", Email: "maint@example.test"}
	item := search.Item{RepoURL: "https://example.test/team/up", Hash: "c0de00000003", AuthorName: "Ann", AuthorEmail: "ann@example.test",
		Adopts: "https://example.test/ann/fork#commit:a11000000003", Adopter: adopter}
	const id = "https://example.test/team/up#commit:c0de00000003"
	if got := searchItemToPMDisplayItem(item, id, "s", "").(tuicore.Item).Data.(pm.Issue); got.Adopts != item.Adopts || got.Adopter != adopter {
		t.Errorf("issue Adopts %q, Adopter %+v, want those of the result", got.Adopts, got.Adopter)
	}
	if got := searchItemToReviewDisplayItem(item, id, "s", "").(tuicore.Item).Data.(review.PullRequest); got.Adopts != item.Adopts || got.Adopter != adopter {
		t.Errorf("pull request Adopts %q, Adopter %+v, want those of the result", got.Adopts, got.Adopter)
	}
}
