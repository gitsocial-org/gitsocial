// item_marks_test.go - Tests that the memo card, which does not show the editor, shows no author mark after an edit by another person
package tuimemo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestMemoCard_hiddenEditorNoMark: the card of a memo of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; a memo with no edit has the mark.
func TestMemoCard_hiddenEditorNoMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://example.test/team/up")
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/memo"}, "memo", "memo")
	verified := memosVerified([]memo.Memo{{ItemHead: resolve.ItemHead{ID: edited, Repository: repo}}, {ItemHead: resolve.ItemHead{ID: plain, Repository: repo}}})
	if verified[0] != "" {
		t.Errorf("edited memo: author mark %q, want none", verified[0])
	}
	if verified[1] != "ann@example.test" {
		t.Errorf("memo with no edit: author mark %q, want ann@example.test", verified[1])
	}
}
