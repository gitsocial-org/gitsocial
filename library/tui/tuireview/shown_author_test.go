// shown_author_test.go - Tests that the pull request card and detail show the author and the time of the library item
package tuireview

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// shownAuthorPRs stores the items of testutil.ShownAuthorCommits as pull requests and returns them as the library reads them.
func shownAuthorPRs(t *testing.T) []review.PullRequest {
	t.Helper()
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: repo, Branch: "gitmsg/review"}, "review", "pull-request")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	prs := make([]review.PullRequest, 0, len(commits))
	for _, c := range commits {
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
		res := review.GetPR(gitmsg.Workspace{RepoURL: repo}, string(c.RepoURL)+"#commit:"+c.Hash+"@"+c.Branch)
		if !res.Success {
			t.Fatalf("GetPR(%s) = %s", c.Hash, res.Error.Message)
		}
		prs = append(prs, res.Data)
	}
	return prs
}

// TestCard_showsTheItemAuthor: the card of an imported or adopted pull request names the author and the time of the item, and the card is mine by the email of the item.
func TestCard_showsTheItemAuthor(t *testing.T) {
	for _, pr := range shownAuthorPRs(t) {
		card := prToCardWithOptions(pr, prToCardOptions{UserEmail: pr.Author.Email})
		parts := make([]string, 0, len(card.Header.Subtitle))
		for _, p := range card.Header.Subtitle {
			parts = append(parts, p.Text)
		}
		subtitle := strings.Join(parts, " | ")
		if want := pr.Author.Name + " | " + tuicore.FormatTime(pr.Timestamp) + " | "; !strings.Contains(subtitle, want) || !card.Header.IsMe {
			t.Errorf("%s: subtitle %q, mine %v, want %q and mine", pr.Subject, subtitle, card.Header.IsMe, want)
		}
	}
}

// TestDetail_showsTheItemAuthor: the title of the detail of an imported or adopted pull request names the author and the time of the item.
func TestDetail_showsTheItemAuthor(t *testing.T) {
	for _, pr := range shownAuthorPRs(t) {
		title := (&prDetailView{pr: &pr}).Title()
		if want := " · " + pr.Author.Name + " · " + tuicore.FormatTime(pr.Timestamp) + " · "; !strings.Contains(title, want) {
			t.Errorf("title %q, want %q", title, want)
		}
	}
}
