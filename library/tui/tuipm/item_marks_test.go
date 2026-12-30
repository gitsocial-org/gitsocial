// item_marks_test.go - Tests that the issue card shows the editor of the version that shows and its mark
package tuipm

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestIssueCard_editorMark: the card of an issue of Ann that Bob edited, each version signed with a binding, has the author mark, the editor and the editor mark.
func TestIssueCard_editorMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.BoundCommit(t, cache.Commit{Hash: "a10000000001", RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at,
		Message: "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""})
	testutil.BoundCommit(t, cache.Commit{Hash: "a20000000001", RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@example.test", Timestamp: at.Add(time.Hour),
		Message: "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; edits=\"#commit:a10000000001@gitmsg/pm\"; state=\"open\"; v=\"0.1.0\""})
	for _, hash := range []string{"a10000000001", "a20000000001"} {
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
	}
	res := pm.GetIssue(gitmsg.Workspace{RepoURL: repo}, repo+"#commit:a10000000001@gitmsg/pm")
	if !res.Success {
		t.Fatalf("GetIssue() = %s", res.Error.Message)
	}
	header := issuesToItems([]pm.Issue{res.Data}, "", nil, false)[0].(tuicore.Item).ToCard(nil).Header
	if header.VerifiedEmail != "ann@example.test" || header.EditedBy != "Bob" || header.EditorVerifiedEmail != "bob@example.test" {
		t.Errorf("header: author mark %q, editor %q, editor mark %q, want ann@example.test, Bob, bob@example.test", header.VerifiedEmail, header.EditedBy, header.EditorVerifiedEmail)
	}
}

// TestMilestoneCard_hiddenEditorNoMark: the card of a milestone of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; a milestone with no edit has the mark.
func TestMilestoneCard_hiddenEditorNoMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/pm"}, "pm", "milestone")
	items := milestonesToItems([]pm.Milestone{{ItemHead: resolve.ItemHead{ID: edited, Repository: repo}}, {ItemHead: resolve.ItemHead{ID: plain, Repository: repo}}}, "", false, repo)
	if got := items[0].(tuicore.Item).VerifiedEmail; got != "" {
		t.Errorf("edited milestone: author mark %q, want none", got)
	}
	if got := items[1].(tuicore.Item).VerifiedEmail; got != "ann@example.test" {
		t.Errorf("milestone with no edit: author mark %q, want ann@example.test", got)
	}
}

// TestSprintCard_hiddenEditorNoMark: the card of a sprint of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; a sprint with no edit has the mark.
func TestSprintCard_hiddenEditorNoMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://example.test/team/up"
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/pm"}, "pm", "sprint")
	items := sprintsToItems([]pm.Sprint{{ItemHead: resolve.ItemHead{ID: edited, Repository: repo}}, {ItemHead: resolve.ItemHead{ID: plain, Repository: repo}}}, "", false, repo)
	if got := items[0].(tuicore.Item).VerifiedEmail; got != "" {
		t.Errorf("edited sprint: author mark %q, want none", got)
	}
	if got := items[1].(tuicore.Item).VerifiedEmail; got != "ann@example.test" {
		t.Errorf("sprint with no edit: author mark %q, want ann@example.test", got)
	}
}

// TestIssueCard_adopterMark: the card of a copy shows its adopter in the place of the editor, with the mark when the copy is signed with a binding, and with its email before the mark only with display.show_email on; a copy of Mallory that names a signed issue of Ann shows no mark.
func TestIssueCard_adopterMark(t *testing.T) {
	const repo = "https://example.test/team/up"
	for _, tt := range []struct {
		name, author, email string
		signed, show        bool
		want                string
	}{
		{"signed copy", "Maintainer", "maint@example.test", true, false, "adopted by Maintainer \u26bf"},
		{"signed copy with the email setting", "Maintainer", "maint@example.test", true, true, "adopted by Maintainer <maint@example.test> \u26bf"},
		{"unsigned copy", "Maintainer", "maint@example.test", false, false, "adopted by Maintainer"},
		{"forged copy", "Mallory", "mallory@example.test", false, false, "adopted by Mallory"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testutil.OpenTempCache(t, "")
			ref := testutil.AdoptedCopy(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/pm", AuthorName: tt.author, AuthorEmail: tt.email}, "pm", "issue", tt.signed)
			if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: "c0de00000003", Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
			res := pm.GetIssue(gitmsg.Workspace{RepoURL: repo}, ref)
			if !res.Success {
				t.Fatalf("GetIssue() = %s", res.Error.Message)
			}
			card := issuesToItems([]pm.Issue{res.Data}, "", nil, tt.show)[0].(tuicore.Item).ToCard(nil)
			rendered := tuicore.RenderCard(card, tuicore.CardOptions{Width: 200, WrapWidth: 199})
			if !strings.Contains(rendered, tt.want) {
				t.Errorf("card:\n%s\nwant %q", rendered, tt.want)
			}
			if n := strings.Count(rendered, tt.email); n != map[bool]int{false: 0, true: 1}[tt.show] {
				t.Errorf("card:\n%s\nhas %q %d times", rendered, tt.email, n)
			}
			if !tt.signed && strings.Contains(rendered, "\u26bf") {
				t.Errorf("card of an unsigned copy shows the mark:\n%s", rendered)
			}
		})
	}
}
