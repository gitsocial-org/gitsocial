// thread_rows_test.go - The order and the depth of a thread whose rows come from the fetch and from the writers
package social

import (
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const (
	threadRowsRepo  = "https://forge.example/threads/app"
	threadRowsOther = "https://forge.example/threads/other"
	threadRowsRoot  = "a8a800000001"
)

// fetchThreadRows stores, through the fetch processor, a root and five comments whose original and reply-to are in each form of a reference: relative with no hint, relative with a hint, of another repository with a hint out of the grammar, with the repository in another spelling and a hash of 40 characters, and with a reply-to that names no post of the thread.
func fetchThreadRows(t *testing.T) {
	t.Helper()
	setupTestDB(t)
	long := func(hash string) string { return hash + "0000000000000000000000000000" }
	comment := func(original, replyTo string) string {
		header := `GitMsg: ext="social"; type="comment"; original="` + original + `"; `
		if replyTo != "" {
			header += `reply-to="` + replyTo + `"; `
		}
		return "A comment\n\n" + header + `v="0.1.0"`
	}
	fetchSocialCommit(t, threadRowsRepo, threadRowsRoot, "Root post")
	fetchSocialCommit(t, threadRowsRepo, "a8a800000002", comment("#commit:"+threadRowsRoot, ""))
	fetchSocialCommit(t, threadRowsRepo, "a8a800000003", comment("#commit:"+threadRowsRoot+"@gitmsg/social", "#commit:a8a800000002"))
	fetchSocialCommit(t, threadRowsOther, "a8a800000004", comment(threadRowsRepo+"#commit:"+threadRowsRoot+"@gitmsg/social", threadRowsRepo+"#commit:a8a800000003@feature+x"))
	fetchSocialCommit(t, threadRowsRepo, "a8a800000005", comment("https://FORGE.example/threads/app.git#commit:"+long(threadRowsRoot), threadRowsOther+"#commit:"+long("a8a800000004")))
	fetchSocialCommit(t, threadRowsRepo, "a8a800000006", comment("#commit:"+threadRowsRoot, "#commit:a8a8000000ff"))
}

// postLines gives one line for each post of a thread: its label and its depth.
func postLines(posts []Post, label func(Post) string) []string {
	lines := make([]string, len(posts))
	for i, p := range posts {
		lines[i] = fmt.Sprintf("%s depth %d", label(p), p.Depth)
	}
	return lines
}

// TestThread_orderAndDepthOfStoredRows: the thread and the comments of a root have the order and the depth of the reply chain, for rows of the fetch with each form of a reference and for rows of the writers.
func TestThread_orderAndDepthOfStoredRows(t *testing.T) {
	fetchThreadRows(t)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://forge.example/threads/ws"}
	hash := func(p Post) string { return p.Display.CommitHash }
	thread := GetThread(ws, threadRowsRepo+"#commit:"+threadRowsRoot)
	if !thread.Success {
		t.Fatalf("GetThread: %s", thread.Error.Message)
	}
	want := []string{"a8a800000001 depth 0", "a8a800000002 depth 1", "a8a800000003 depth 2", "a8a800000004 depth 3", "a8a800000005 depth 4", "a8a800000006 depth 1"}
	if got := postLines(thread.Data, hash); !slices.Equal(got, want) {
		t.Errorf("thread of the fetched rows = %v, want %v", got, want)
	}
	comments, err := GetComments(protocol.CommitKey{RepoURL: threadRowsRepo, Hash: threadRowsRoot}, threadRowsRepo+"#commit:"+threadRowsRoot+"@gitmsg/social")
	if err != nil {
		t.Fatalf("GetComments: %v", err)
	}
	if got := postLines(comments, hash); !slices.Equal(got, want[1:]) {
		t.Errorf("comments of the fetched rows = %v, want %v", got, want[1:])
	}

	local := gitmsg.ReadWorkspace(initWorkspace(t))
	write := func(res Result[Post]) Post {
		t.Helper()
		if !res.Success {
			t.Fatalf("write: %s", res.Error.Message)
		}
		return res.Data
	}
	root := write(CreatePost(local, "root", nil))
	first := write(CreateComment(local, root.ID, "first", nil))
	nested := write(CreateComment(local, first.ID, "nested", nil))
	write(CreateComment(local, nested.ID, "deep", nil))
	write(CreateComment(local, root.ID, "second", nil))
	write(CreateQuote(local, root.ID, "quote", nil))
	written := GetThread(local, root.ID)
	if !written.Success {
		t.Fatalf("GetThread of the written rows: %s", written.Error.Message)
	}
	content := func(p Post) string { return p.Content }
	// The writes are in one second, so the hash orders the two comments of the root; a reply follows the comment that it answers.
	got := postLines(written.Data, content)
	chain := []int{slices.Index(got, "first depth 1"), slices.Index(got, "nested depth 2"), slices.Index(got, "deep depth 3")}
	if len(got) != 5 || got[0] != "root depth 0" || !slices.Contains(got, "second depth 1") || chain[0] < 0 || chain[1] != chain[0]+1 || chain[2] != chain[1]+1 {
		t.Errorf("thread of the written rows = %v, want the root, then first, nested and deep in one run, and second at depth 1", got)
	}
}

// TestThread_referenceOfAnOlderRow: a reply whose stored reply-to has a hash of 40 characters and a repository in a spelling that is no identity, as an older writer could store it, keeps its place under the comment that it answers.
func TestThread_referenceOfAnOlderRow(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID(threadRowsRepo)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	original := sql.Null[protocol.RepoID]{V: repo, Valid: true}
	seedSocialRow(t, SocialItem{RepoURL: repo, Hash: "a9a900000001", Branch: itemsTestBranch, Type: "post"}, "a@example.com", at)
	seedSocialRow(t, SocialItem{RepoURL: repo, Hash: "a9a900000002", Branch: itemsTestBranch, Type: "comment", OriginalRepoURL: original, OriginalHash: "a9a900000001", OriginalBranch: itemsTestBranch}, "a@example.com", at.Add(time.Second))
	seedSocialRow(t, SocialItem{RepoURL: repo, Hash: "a9a900000003", Branch: itemsTestBranch, Type: "comment", OriginalRepoURL: original, OriginalHash: "a9a900000001", OriginalBranch: itemsTestBranch,
		ReplyTo: protocol.ResolvedRef{RepoURL: "https://FORGE.example/threads/app.git", Hash: "a9a9000000020000000000000000000000000000", Branch: itemsTestBranch}}, "a@example.com", at.Add(2*time.Second))
	comments, err := GetComments(protocol.CommitKey{RepoURL: repo, Hash: "a9a900000001"}, threadRowsRepo+"#commit:a9a900000001@"+itemsTestBranch)
	if err != nil {
		t.Fatalf("GetComments: %v", err)
	}
	want := []string{"a9a900000002 depth 1", "a9a900000003 depth 2"}
	if got := postLines(comments, func(p Post) string { return p.Display.CommitHash }); !slices.Equal(got, want) {
		t.Errorf("comments = %v, want %v", got, want)
	}
}
