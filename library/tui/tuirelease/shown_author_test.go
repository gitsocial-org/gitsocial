// shown_author_test.go - Tests that the release card and detail show the author and the time of the library item
package tuirelease

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestReleaseCard_showsTheItemAuthor: the card and the detail title of an imported or adopted release name the author with the email and the time of the item, and no origin text of their own.
func TestReleaseCard_showsTheItemAuthor(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	ws := gitmsg.Workspace{RepoURL: repo}
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: repo, Branch: "gitmsg/release"}, "release", "release")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range commits {
		if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Version: c.Hash}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
		res := release.GetSingleRelease(ws, string(c.RepoURL)+"#commit:"+c.Hash+"@"+c.Branch)
		if !res.Success {
			t.Fatalf("GetSingleRelease(%s) = %s", c.Hash, res.Error.Message)
		}
		rel := res.Data
		author := rel.Author.Name + " <" + rel.Author.Email + ">"
		subtitleParts := releaseToCardWithOptions(rel, releaseToCardOptions{ShowEmail: true}).Header.Subtitle
		parts := make([]string, 0, len(subtitleParts))
		for _, p := range subtitleParts {
			parts = append(parts, p.Text)
		}
		if subtitle, want := strings.Join(parts, " | "), author+" | "+tuicore.FormatTime(rel.Timestamp); !strings.Contains(subtitle, want) {
			t.Errorf("card subtitle %q, want %q", subtitle, want)
		}
		if title, want := (&releaseDetailView{rel: &rel, showEmail: true}).Title(), " · "+author+" · "+tuicore.FormatTime(rel.Timestamp); !strings.Contains(title, want) {
			t.Errorf("detail title %q, want %q", title, want)
		}
	}
}
