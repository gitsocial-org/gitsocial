// label_order_test.go - The order of the labels of a memo
package memo

import (
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestMemo_labelsInTheOrderOfTheMessage: the reader gives the labels of a memo that another writer made in the order of its message, with no sort.
func TestMemo_labelsInTheOrderOfTheMessage(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/memos")
	message := "A memo of another writer\n\n" + `GitMsg: ext="memo"; type="memo"; labels="topic/z, kind/policy ,topic/a"; v="0.1.0"`
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{{Hash: "ab1300000001", RepoURL: repo, Branch: MemoBranch, AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: message, Timestamp: at}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	processMemoCommit(git.Commit{Hash: "ab1300000001", Message: message, Author: "Ann", Email: "ann@example.test", Timestamp: at}, protocol.ParseMessage(message), repo, MemoBranch)
	read := GetSingleMemo(gitmsg.Workspace{RepoURL: repo}, string(repo)+"#commit:ab1300000001", nil)
	if !read.Success {
		t.Fatalf("GetSingleMemo: %s", read.Error.Message)
	}
	if want := []string{"topic/z", "kind/policy", "topic/a"}; !slices.Equal(read.Data.Labels, want) {
		t.Errorf("labels of the memo = %v, want %v", read.Data.Labels, want)
	}
}
