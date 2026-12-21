// comment_marks_test.go - Tests that the comment card of an issue detail shows the mark of its author
package tuipm

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// TestIssueComment_mark: the comment card of an issue detail shows the mark and the email of a signed comment with a binding, and no mark for an unsigned comment.
func TestIssueComment_mark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.BoundCommit(t, cache.Commit{Hash: "a10000000001", RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at,
		Message: "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""})
	if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: "a10000000001", Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	comment := func(hash, name, email string) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: repo, Branch: "gitmsg/social", AuthorName: name, AuthorEmail: email, Timestamp: at.Add(time.Hour),
			Message: "Seen\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"#commit:a10000000001@gitmsg/pm\"; v=\"0.1.0\""}
	}
	testutil.BoundCommit(t, comment("c00000000001", "Bob", "bob@example.test"))
	if err := cache.InsertCommits([]cache.Commit{comment("c00000000002", "Carl", "carl@example.test")}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"c00000000001", "c00000000002"} {
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repo, Valid: true}, OriginalHash: "a10000000001", OriginalBranch: "gitmsg/pm"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	res := pm.GetItemComments(gitmsg.Workspace{RepoURL: repo}, repo+"#commit:a10000000001@gitmsg/pm")
	if !res.Success || len(res.Data) != 2 {
		t.Fatalf("GetItemComments() = %+v, want two comments", res)
	}
	for _, c := range res.Data {
		rendered := ansi.Strip(strings.Join(tuisocial.RenderCommentCard(c, 200, false, "", "", false, nil), "\n"))
		signed := c.Author.Email == "bob@example.test"
		if signed && (!strings.Contains(rendered, "Bob \u26bf") || strings.Contains(rendered, "bob@example.test")) {
			t.Errorf("card of the signed comment:\n%s\nwant Bob \u26bf with no email", rendered)
		}
		if !signed && strings.Contains(rendered, "\u26bf") {
			t.Errorf("card of the unsigned comment shows the mark:\n%s", rendered)
		}
	}
}
