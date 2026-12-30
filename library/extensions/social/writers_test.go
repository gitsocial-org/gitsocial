// writers_test.go - The post that a writer returns and the post that the reader gives for it
package social

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestWriters_returnTheStoredLabelsAndOrigin: each writer of a post returns the labels and the origin that GetPost gives for the post it wrote.
func TestWriters_returnTheStoredLabelsAndOrigin(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	root := CreatePost(ws, "A root post", nil)
	if !root.Success {
		t.Fatalf("CreatePost: %s", root.Error.Message)
	}
	origin := &protocol.Origin{Platform: "github", URL: "https://forge.example/team/app/discussions/1", AuthorName: "Ada", AuthorEmail: "ada@example.com", Time: "2026-01-02T03:04:05Z"}
	labels, editLabels := []string{"topic/b", "topic/a", "topic/b"}, []string{"topic/c"}
	imported := CreatePost(ws, "A post with an origin", &CreatePostOptions{Origin: origin})
	if !imported.Success {
		t.Fatalf("CreatePost: %s", imported.Error.Message)
	}
	for _, writer := range []struct {
		name      string
		write     func() Result[Post]
		hasOrigin bool
	}{
		{"CreatePost", func() Result[Post] {
			return CreatePost(ws, "A labeled post", &CreatePostOptions{Origin: origin, Labels: labels})
		}, true},
		{"CreateComment", func() Result[Post] {
			return CreateComment(ws, root.Data.ID, "A labeled comment", &CreateCommentOptions{Origin: origin, Labels: labels})
		}, true},
		{"CreateQuote", func() Result[Post] {
			return CreateQuote(ws, root.Data.ID, "A labeled quote", &CreateQuoteOptions{Origin: origin, Labels: labels})
		}, true},
		{"CreateRepost", func() Result[Post] { return CreateRepost(ws, root.Data.ID, &CreateRepostOptions{Labels: labels}) }, false},
		{"EditPost", func() Result[Post] {
			return EditPost(ws, imported.Data.ID, "An edited post with an origin", &EditPostOptions{Labels: &editLabels})
		}, true},
	} {
		written := writer.write()
		if !written.Success {
			t.Fatalf("%s: %s", writer.name, written.Error.Message)
		}
		read := GetPost(ws, written.Data.ID)
		if !read.Success {
			t.Fatalf("%s: GetPost: %s", writer.name, read.Error.Message)
		}
		if len(read.Data.Labels) == 0 || writer.hasOrigin && read.Data.Origin == nil {
			t.Fatalf("%s: the reader gives the labels %v and the origin %+v, want both stored", writer.name, read.Data.Labels, read.Data.Origin)
		}
		if !reflect.DeepEqual(written.Data.Labels, read.Data.Labels) || !reflect.DeepEqual(written.Data.Origin, read.Data.Origin) {
			t.Errorf("%s returns the labels %v and the origin %+v, and the reader gives %v and %+v", writer.name, written.Data.Labels, written.Data.Origin, read.Data.Labels, read.Data.Origin)
		}
	}
}

// TestWriters_returnTheReferencesOfThePost: a writer of a comment, a nested comment, a quote and a repost, and an edit of a comment, return the original and the reply-to that GetPost gives for the post.
func TestWriters_returnTheReferencesOfThePost(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	root := CreatePost(ws, "A root post", nil)
	if !root.Success {
		t.Fatalf("CreatePost: %s", root.Error.Message)
	}
	comment := CreateComment(ws, root.Data.ID, "A comment", nil)
	if !comment.Success {
		t.Fatalf("CreateComment: %s", comment.Error.Message)
	}
	nested := CreateComment(ws, comment.Data.ID, "A nested comment", nil)
	if !nested.Success {
		t.Fatalf("CreateComment of a comment: %s", nested.Error.Message)
	}
	for _, writer := range []struct {
		name    string
		written Result[Post]
		replyTo bool
	}{
		{"CreateComment", comment, false},
		{"CreateComment of a comment", nested, true},
		{"CreateQuote", CreateQuote(ws, root.Data.ID, "A quote", nil), false},
		{"CreateRepost", CreateRepost(ws, root.Data.ID, nil), false},
		{"EditPost of a nested comment", EditPost(ws, nested.Data.ID, "An edited nested comment", nil), true},
	} {
		if !writer.written.Success {
			t.Fatalf("%s: %s", writer.name, writer.written.Error.Message)
		}
		read := GetPost(ws, writer.written.Data.ID)
		if !read.Success {
			t.Fatalf("%s: GetPost: %s", writer.name, read.Error.Message)
		}
		if read.Data.Original == nil || (read.Data.ReplyTo != nil) != writer.replyTo {
			t.Fatalf("%s: the reader gives the original %+v and the reply-to %+v", writer.name, read.Data.Original, read.Data.ReplyTo)
		}
		if !reflect.DeepEqual(writer.written.Data.Original, read.Data.Original) || !reflect.DeepEqual(writer.written.Data.ReplyTo, read.Data.ReplyTo) {
			t.Errorf("%s returns the original %+v and the reply-to %+v, and the reader gives %+v and %+v", writer.name, writer.written.Data.Original, writer.written.Data.ReplyTo, read.Data.Original, read.Data.ReplyTo)
		}
	}
}

// postText gives the Subject, the Body and the Content of the JSON of a post.
func postText(t *testing.T, post Post) [3]any {
	t.Helper()
	data, err := json.Marshal(post)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	return [3]any{keys["Subject"], keys["Body"], keys["Content"]}
}

// TestWriters_returnTheTextOfThePost: each writer of a post returns the subject, the body and the content that GetPost gives for the post: the content as written, and its first line and the rest as the subject and the body.
func TestWriters_returnTheTextOfThePost(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	const text = "A first line\n\nA body of two lines\nwith a second line"
	root := CreatePost(ws, text, nil)
	if !root.Success {
		t.Fatalf("CreatePost: %s", root.Error.Message)
	}
	toEdit := CreatePost(ws, "A post to edit", nil)
	if !toEdit.Success {
		t.Fatalf("CreatePost: %s", toEdit.Error.Message)
	}
	for _, writer := range []struct {
		name    string
		written Result[Post]
	}{
		{"CreatePost", root},
		{"CreateComment", CreateComment(ws, root.Data.ID, text, nil)},
		{"CreateQuote", CreateQuote(ws, root.Data.ID, text, nil)},
		{"EditPost", EditPost(ws, toEdit.Data.ID, "An edited first line\n\nAn edited body", nil)},
	} {
		if !writer.written.Success {
			t.Fatalf("%s: %s", writer.name, writer.written.Error.Message)
		}
		read := GetPost(ws, writer.written.Data.ID)
		if !read.Success {
			t.Fatalf("%s: GetPost: %s", writer.name, read.Error.Message)
		}
		got, want := postText(t, writer.written.Data), postText(t, read.Data)
		if want[0] == nil || want[0] == "" || want[1] == "" || want[0] == want[2] {
			t.Fatalf("%s: the reader gives the subject %v, the body %v and the content %v", writer.name, want[0], want[1], want[2])
		}
		if got != want {
			t.Errorf("%s returns the subject, the body and the content %v, and the reader gives %v", writer.name, got, want)
		}
	}
}
