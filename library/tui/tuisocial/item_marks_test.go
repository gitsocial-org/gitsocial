// item_marks_test.go - Tests that a search card that does not show the editor shows no author mark
package tuisocial

import (
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// searchCard gives the card of one search result as the load of a page gives it.
func searchCard(item search.Item) tuicore.Item {
	return searchDisplayItems(gitmsg.Workspace{}, []search.Item{item}, false, nil)[0].(tuicore.Item)
}

// TestIssueCard_hiddenEditorNoMark: the search card of an issue of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; the same card of an issue with no edit has the mark.
func TestIssueCard_hiddenEditorNoMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/pm"}, "pm", "issue")
	for hash, want := range map[string]string{"a10000000001": "", "a10000000002": "ann@example.test"} {
		item := search.Item{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", IsEdited: want == "", Extension: "pm", Type: "issue"}
		if got := searchCard(item).ToCard(nil).Header.VerifiedEmail; got != want {
			t.Errorf("%s: author mark %q, want %q", hash, got, want)
		}
	}
}

// TestSearchCards_oneStatementForEachRepository: the load of a page of search cards of two repositories reads the marks with one statement for each repository, and each card has its author mark.
func TestSearchCards_oneStatementForEachRepository(t *testing.T) {
	testutil.OpenTempCache(t, "")
	repos := []protocol.RepoID{"https://example.test/team/up", "https://example.test/team/other"}
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	items := make([]search.Item, 0, 40)
	for i := range 40 {
		repo := repos[i%2]
		hash := fmt.Sprintf("d1%010x", i)
		testutil.BoundCommit(t, cache.Commit{Hash: hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at,
			Message: "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""})
		items = append(items, search.Item{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Extension: "pm", Type: "issue", Content: "Crash"})
	}
	db := cache.DB()
	db.SetMaxIdleConns(0)
	defer db.SetMaxIdleConns(16)
	before := db.Stats().MaxIdleClosed
	cards := searchDisplayItems(gitmsg.Workspace{RepoURL: repos[0]}, items, false, nil)
	if statements := db.Stats().MaxIdleClosed - before; statements != 2 {
		t.Errorf("the load of 40 cards of 2 repositories ran %d statements, want 2", statements)
	}
	for i, card := range cards {
		if got := card.(tuicore.Item).VerifiedEmail; got != "ann@example.test" {
			t.Errorf("card %d: author mark %q, want ann@example.test", i, got)
		}
	}
}

// TestSearchCards_hiddenEditorNoMark: the search card of a pull request, a release and a memo of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; the same card of an item with no edit has the mark.
func TestSearchCards_hiddenEditorNoMark(t *testing.T) {
	const repo = protocol.RepoID("https://example.test/team/up")
	for _, kind := range []struct{ ext, itemType, branch string }{{"review", "pull-request", "gitmsg/review"}, {"release", "release", "gitmsg/release"}, {"memo", "memo", "gitmsg/memo"}} {
		t.Run(kind.ext, func(t *testing.T) {
			testutil.OpenTempCache(t, "")
			testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: kind.branch}, kind.ext, kind.itemType)
			for hash, want := range map[string]string{"a10000000001": "", "a10000000002": "ann@example.test"} {
				item := search.Item{RepoURL: repo, Hash: hash, Branch: kind.branch, AuthorName: "Ann", AuthorEmail: "ann@example.test", IsEdited: want == "", Extension: kind.ext, Type: kind.itemType}
				if got := searchCard(item).VerifiedEmail; got != want {
					t.Errorf("%s: author mark %q, want %q", hash, got, want)
				}
			}
		})
	}
}
