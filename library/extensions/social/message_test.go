// message_test.go - Tests of the messages of a new post and a new comment
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCreate_writesTheMessageOfItsBuilder: CreatePost and CreateComment write the message that PostMessage and CommentMessage give for the same options and refs, a post with no origin and no labels as its text alone, each field of the options has its value in the stored header, the origin fields included, and the builders refuse a text of only spaces.
func TestCreate_writesTheMessageOfItsBuilder(t *testing.T) {
	workdir := initWorkspace(t)
	branch := gitmsg.GetExtBranch(workdir, "social")
	origin := &protocol.Origin{AuthorName: "Ann", AuthorEmail: "ann@example.com", Platform: "github", Time: "2024-06-15T12:00:00Z", URL: "https://github.com/acme/widgets/discussions/1"}
	originFields := map[string]string{"origin-author-name": "Ann", "origin-author-email": "ann@example.com", "origin-platform": "github", "origin-time": "2024-06-15T12:00:00Z", "origin-url": origin.URL}
	with := func(fields map[string]string) map[string]string {
		for name, value := range originFields {
			fields[name] = value
		}
		return fields
	}
	text := "Pöst ✓\n\nCloses: #1"
	if res := CreatePost(gitmsg.ReadWorkspace(workdir), text, nil); !res.Success {
		t.Fatalf("CreatePost: %+v", res.Error)
	}
	hash, _ := git.ReadRef(workdir, branch)
	if c, err := git.GetCommit(workdir, hash); err != nil || c == nil || c.Message != text+"\n" {
		t.Errorf("a post with no origin and no labels is %+v, want its text alone", c)
	}
	var postID string
	for _, tc := range []struct {
		opts CreatePostOptions
		want map[string]string
	}{
		{CreatePostOptions{Origin: origin}, with(map[string]string{})},
		{CreatePostOptions{Labels: []string{"kind/news", "area/Net"}}, map[string]string{"labels": "area/Net,kind/news"}},
	} {
		res := CreatePost(gitmsg.ReadWorkspace(workdir), text, &tc.opts)
		if !res.Success {
			t.Fatalf("CreatePost: %+v", res.Error)
		}
		built, err := PostMessage(text, tc.opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, workdir, branch, built, err)).Header.Fields, tc.want)
		postID = res.Data.ID
	}
	parentID := postID
	for i, opts := range []CreateCommentOptions{{}, {Origin: origin, Labels: []string{"kind/reply", "area/Net"}}} {
		res := CreateComment(gitmsg.ReadWorkspace(workdir), parentID, "Cömment ✓", &opts)
		if !res.Success {
			t.Fatalf("CreateComment: %+v", res.Error)
		}
		tip, _ := git.ReadRef(workdir, branch)
		c, _ := git.GetCommit(workdir, tip)
		written := protocol.ParseMessage(c.Message)
		want := map[string]string{"original": protocol.LocalizeRef(postID, gitmsg.ReadWorkspace(workdir).RepoURL)}
		if i == 1 {
			want = with(map[string]string{"original": want["original"], "reply-to": protocol.LocalizeRef(parentID, gitmsg.ReadWorkspace(workdir).RepoURL), "labels": "area/Net,kind/reply"})
		}
		built, err := CommentMessage("Cömment ✓", written.Header.Fields["original"], written.Header.Fields["reply-to"], written.References, opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, workdir, branch, built, err)).Header.Fields, want)
		parentID = res.Data.ID
	}
	if _, err := PostMessage(" \n ", CreatePostOptions{Origin: origin}); err == nil {
		t.Error("PostMessage of a text of only spaces gives no error")
	}
	if _, err := CommentMessage(" \n ", "#commit:111111111111", "", nil, CreateCommentOptions{}); err == nil {
		t.Error("CommentMessage of a text of only spaces gives no error")
	}
}
