// message_form_test.go - Tests of the message form of the cache row of a local social write
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_messageOfTheSync checks that the cache row of a new post and of a new comment has the message that a sync of the workspace into an empty cache stores.
func TestLocalWrite_messageOfTheSync(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "A comment", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	written := []string{testutil.StoredMessage(t, post.Data.ID), testutil.StoredMessage(t, comment.Data.ID)}
	setupTestDB(t)
	if err := syncWorkspace(workdir); err != nil {
		t.Fatalf("syncWorkspace() error = %v", err)
	}
	for i, id := range []string{post.Data.ID, comment.Data.ID} {
		if synced := testutil.StoredMessage(t, id); written[i] != synced {
			t.Errorf("message of %s at the write = %q, after a sync = %q", id, written[i], synced)
		}
	}
}
