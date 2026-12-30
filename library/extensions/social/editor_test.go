// editor_test.go - The editor that the reader of a post gives
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetPost_editorOfTheRow: the reader gives a post that another person edited the name and the email of that editor, and a post with no edit no editor.
func TestGetPost_editorOfTheRow(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/up")
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: "gitmsg/social"}, "social", "post")
	for _, hash := range []string{"a10000000001", "a20000000001", "a10000000002"} {
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/social", Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem: %v", err)
		}
	}
	ws := gitmsg.Workspace{RepoURL: repo}
	withEditor, without := GetPost(ws, edited), GetPost(ws, plain)
	if !withEditor.Success || !without.Success {
		t.Fatalf("GetPost: %v, %v", withEditor.Error, without.Error)
	}
	if withEditor.Data.Editor == nil || withEditor.Data.Editor.Name != "Bob" || withEditor.Data.Editor.Email != "bob@example.test" {
		t.Errorf("editor of the edited post = %+v, want Bob bob@example.test", withEditor.Data.Editor)
	}
	if without.Data.Editor != nil {
		t.Errorf("editor of the post with no edit = %+v, want none", without.Data.Editor)
	}
}
