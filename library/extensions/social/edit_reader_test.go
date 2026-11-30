// edit_reader_test.go - The reader of an edited post gives the repository and the hash of its latest edit
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestGetPosts_editKeyOfAnEditedPost: the post reader gives an edited post the repository and the hash of its edit, the key of the verification of the editor.
func TestGetPosts_editKeyOfAnEditedPost(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	post := CreatePost(ws, "A post to edit", nil)
	if !post.Success {
		t.Fatalf("CreatePost: %s", post.Error.Message)
	}
	edit := EditPost(ws, post.Data.ID, "The edited post", nil)
	if !edit.Success {
		t.Fatalf("EditPost: %s", edit.Error.Message)
	}
	result := GetPosts(ws, "post:"+post.Data.ID, nil)
	if !result.Success || len(result.Data) != 1 {
		t.Fatalf("GetPosts(post:) = %+v", result)
	}
	if got := result.Data[0]; got.EditRepoURL != ws.RepoURL || got.EditHash == "" || got.EditHash != edit.Data.Display.CommitHash {
		t.Errorf("the edit key = %q %q, want %q %q", got.EditRepoURL, got.EditHash, ws.RepoURL, edit.Data.Display.CommitHash)
	}
}
