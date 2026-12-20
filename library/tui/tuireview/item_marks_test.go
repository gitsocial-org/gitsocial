// item_marks_test.go - Tests that the pull request card shows the editor of the version that shows and its mark
package tuireview

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRCard_editorMark: the list card of a pull request of Ann that Bob edited, each version signed with a binding, has the author mark, the editor and the editor mark.
func TestPRCard_editorMark(t *testing.T) {
	dir := newPRWorkspace(t)
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.BoundCommit(t, cache.Commit{Hash: "a10000000001", RepoURL: prListURL, Branch: "gitmsg/review", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at,
		Message: "Fix\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\""})
	testutil.BoundCommit(t, cache.Commit{Hash: "a20000000001", RepoURL: prListURL, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.test", Timestamp: at.Add(time.Hour),
		Message: "Fix\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; edits=\"#commit:a10000000001@gitmsg/review\"; state=\"open\"; v=\"0.1.0\""})
	for _, hash := range []string{"a10000000001", "a20000000001"} {
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: prListURL, Hash: hash, Branch: "gitmsg/review", Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	page := loadPRs(dir, tuicore.PagedQuery{Limit: 10})
	if page.Err != nil || len(page.Rows) != 1 {
		t.Fatalf("loadPRs() = %d rows, %v, want 1", len(page.Rows), page.Err)
	}
	header := page.Rows[0].Item.ToCard(nil).Header
	if header.VerifiedEmail != "ann@example.test" || header.EditedBy != "Bob" || header.EditorVerifiedEmail != "bob@example.test" {
		t.Errorf("header: author mark %q, editor %q, editor mark %q, want ann@example.test, Bob, bob@example.test", header.VerifiedEmail, header.EditedBy, header.EditorVerifiedEmail)
	}
}
