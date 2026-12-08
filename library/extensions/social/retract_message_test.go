// retract_message_test.go - Tests of the message of a social retraction
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestRetractPost_message: the retraction of a reply is a header with ext, edits, retracted, its reply-to and original in that order, and v, and no text.
func TestRetractPost_message(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "A comment", nil)
	if !comment.Success {
		t.Fatalf("CreateComment: %s", comment.Error.Message)
	}
	reply := CreateComment(gitmsg.ReadWorkspace(workdir), comment.Data.ID, "A reply", nil)
	if !reply.Success {
		t.Fatalf("CreateComment: %s", reply.Error.Message)
	}
	if r := RetractPost(gitmsg.ReadWorkspace(workdir), reply.Data.ID); !r.Success {
		t.Fatalf("RetractPost: %s", r.Error.Message)
	}
	ref := func(id string) string { return "#commit:" + protocol.ParseRef(id).Value + "@gitmsg/social" }
	want := "\n\nGitMsg: ext=\"social\"; edits=\"" + ref(reply.Data.ID) + "\"; retracted=\"true\"; reply-to=\"" + ref(comment.Data.ID) + "\"; original=\"" + ref(post.Data.ID) + "\"; v=\"0.1.0\"\n"
	if got := testutil.TipMessage(t, workdir, "gitmsg/social"); got != want {
		t.Errorf("retraction = %q, want %q", got, want)
	}
}
