// edit_time_test.go - Tests of the author time of an edit of a post and a comment
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestSocialEdits_lastWriteIsLatest writes a post edit and its retraction, and two comment edits, with no wait in the test, 3 times: the last write is the latest version, and each version has a later second than the one before it and none is after the clock.
func TestSocialEdits_lastWriteIsLatest(t *testing.T) {
	workdir := initWorkspace(t)
	branch := gitmsg.GetExtBranch(workdir, "social")
	tip := func() int64 { return testutil.TipAuthorTime(t, workdir, branch) }
	first, second := "First edit", "Second edit"
	for run := range 3 {
		post := CreatePost(gitmsg.ReadWorkspace(workdir), "A post", nil)
		if !post.Success {
			t.Fatalf("CreatePost: %s", post.Error.Message)
		}
		postTimes := append(make([]int64, 0, 3), tip())
		comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "A comment", nil)
		if !comment.Success {
			t.Fatalf("CreateComment: %s", comment.Error.Message)
		}
		commentTimes := append(make([]int64, 0, 3), tip())
		if r := EditPost(gitmsg.ReadWorkspace(workdir), post.Data.ID, first, nil); !r.Success {
			t.Fatalf("EditPost: %s", r.Error.Message)
		}
		postTimes = append(postTimes, tip())
		if r := RetractPost(gitmsg.ReadWorkspace(workdir), post.Data.ID); !r.Success {
			t.Fatalf("RetractPost: %s", r.Error.Message)
		}
		postTimes = append(postTimes, tip())
		for _, content := range []string{first, second} {
			if r := EditPost(gitmsg.ReadWorkspace(workdir), comment.Data.ID, content, nil); !r.Success {
				t.Fatalf("EditPost of the comment: %s", r.Error.Message)
			}
			commentTimes = append(commentTimes, tip())
		}
		if got := GetPosts(gitmsg.ReadWorkspace(workdir), "post:"+post.Data.ID, nil); got.Success && len(got.Data) == 1 && !got.Data[0].IsRetracted {
			t.Errorf("run %d: post = %+v, want the retraction as the latest version", run, got.Data)
		}
		if got := GetPosts(gitmsg.ReadWorkspace(workdir), "post:"+comment.Data.ID, nil); !got.Success || len(got.Data) != 1 || got.Data[0].Content != second {
			t.Errorf("run %d: comment = %+v, want the content %q of the last edit", run, got.Data, second)
		}
		testutil.CheckVersionTimes(t, "post", postTimes)
		testutil.CheckVersionTimes(t, "comment", commentTimes)
	}
}
