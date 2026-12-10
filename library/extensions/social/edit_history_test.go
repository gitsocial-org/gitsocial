// edit_history_test.go - The number and the label of each row of the post history
package social

import (
	"fmt"
	"strings"
	"testing"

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
