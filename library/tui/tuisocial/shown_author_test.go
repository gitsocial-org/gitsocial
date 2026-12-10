// shown_author_test.go - Tests that the post card shows the author and the time of the library item
package tuisocial

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPostCard_showsTheItemAuthor: the card of an imported or adopted post names the author with the email and the time of the item, and no origin text of its own.
func TestPostCard_showsTheItemAuthor(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	ws := gitmsg.Workspace{RepoURL: repo}
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: repo, Branch: "gitmsg/social"}, "social", "post")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range commits {
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
		res := social.GetPost(ws, string(c.RepoURL)+"#commit:"+c.Hash+"@"+c.Branch)
		if !res.Success {
			t.Fatalf("GetPost(%s) = %s", c.Hash, res.Error.Message)
		}
		post := res.Data
		card := PostToCardWithOptions(post, nil, PostToCardOptions{ShowEmail: true})
		parts := make([]string, 0, len(card.Header.Subtitle))
		for _, p := range card.Header.Subtitle {
			parts = append(parts, p.Text)
		}
		subtitle := strings.Join(parts, " | ")
		if want := post.Author.Name + " <" + post.Author.Email + ">"; card.Header.Title != want || !strings.Contains(subtitle, tuicore.FormatTime(post.Timestamp)) || strings.Contains(subtitle, "not-a-date") {
			t.Errorf("card title %q, subtitle %q, want %q and %q", card.Header.Title, subtitle, want, tuicore.FormatTime(post.Timestamp))
		}
	}
}
