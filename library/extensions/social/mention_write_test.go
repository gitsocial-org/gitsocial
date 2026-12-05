// mention_write_test.go - Tests of the mention rows of a local social write
package social

import (
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_storesTheMentions checks that a new post and a new comment store their mentions at the write, with no sync.
func TestLocalWrite_storesTheMentions(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "Hello @Amy@example.com", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	if got := testutil.MentionEmails(t, post.Data.ID); !slices.Equal(got, []string{"amy@example.com"}) {
		t.Errorf("mentions of the post = %v, want [amy@example.com]", got)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "Thanks @bob@example.com", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	if got := testutil.MentionEmails(t, comment.Data.ID); !slices.Equal(got, []string{"bob@example.com"}) {
		t.Errorf("mentions of the comment = %v, want [bob@example.com]", got)
	}
}
