// edit_history_test.go - The number and the label of each row of the post history
package social

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestPostHistory_rowsCarryTheLabels checks that each row of the post history carries the number and the label of gitmsg.GetHistory for its row.
func TestPostHistory_rowsCarryTheLabels(t *testing.T) {
	testutil.OpenTempCache(t, "")
	rows := testutil.HistoryWithNoFirstVersion(t)
	owner := rows[0].RepoURL
	versions, err := gitmsg.GetHistory(protocol.CreateRef(protocol.RefTypeCommit, rows[0].Hash, owner, ""), owner)
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	posts, err := GetEditHistoryPosts(gitmsg.Workspace{RepoURL: owner}, protocol.CommitKey{RepoURL: owner, Hash: rows[0].Hash})
	if err != nil || len(posts) != len(versions) {
		t.Fatalf("GetEditHistoryPosts() = %d posts, %v, want %d", len(posts), err, len(versions))
	}
	got, want := make([]string, len(posts)), make([]string, len(versions))
	for i := range posts {
		got[i] = fmt.Sprintf("%s %d %s", posts[i].Display.CommitHash, posts[i].HistoryNumber, posts[i].HistoryLabel)
		want[i] = fmt.Sprintf("%s %d %s", versions[i].CommitHash, versions[i].Number, versions[i].Label)
	}
	if strings.Join(got, ", ") != strings.Join(want, ", ") || want[0] != "dddddddddddd 2 current" {
		t.Errorf("the post rows = %q, want the rows of the history %q", got, want)
	}
}

// TestVerifiedItem_rowOfOneVersion: the history row of an edit by another person has the name of that person and its mark only when its own commit is signed with a binding to that person; the row of the first version keeps the mark of the item author.
func TestVerifiedItem_rowOfOneVersion(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://example.test/team/up")
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.BoundCommit(t, cache.Commit{Hash: "a10000000001", RepoURL: repo, Branch: "gitmsg/social", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at,
		Message: "Hello\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""})
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a20000000001", RepoURL: repo, Branch: "gitmsg/social", AuthorName: "Bob", AuthorEmail: "bob@example.test", Timestamp: at.Add(time.Hour),
		Message: "Hello again\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:a10000000001@gitmsg/social\"; v=\"0.1.0\""}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	posts, err := GetEditHistoryPosts(gitmsg.Workspace{RepoURL: repo}, protocol.CommitKey{RepoURL: repo, Hash: "a10000000001"})
	if err != nil || len(posts) != 2 {
		t.Fatalf("GetEditHistoryPosts() = %d posts, %v, want 2", len(posts), err)
	}
	for _, p := range posts {
		want := p.Display.CommitHash == "a10000000001"
		if p.Display.IsVerified != want || (p.Display.CommitHash == "a20000000001" && p.Author.Name != "Bob") {
			t.Errorf("row %s: name %q, mark %v, want the mark %v", p.Display.CommitHash, p.Author.Name, p.Display.IsVerified, want)
		}
	}
}
