// editor_test.go - The editor that the reader of a pull request gives, and the JSON of a pull request with an editor
package review

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetPR_editorOfTheRow: the reader gives a pull request that another person edited the name and the email of that editor, and a pull request with no edit no editor; the JSON of each has no editor key.
func TestGetPR_editorOfTheRow(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/up")
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: ReviewBranch}, "review", "pull-request")
	for _, hash := range []string{"a10000000001", "a20000000001", "a10000000002"} {
		if err := InsertReviewItem(ReviewItem{RepoURL: repo, Hash: hash, Branch: ReviewBranch, Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	ws := gitmsg.Workspace{RepoURL: repo}
	withEditor, without := GetPR(ws, edited), GetPR(ws, plain)
	if !withEditor.Success || !without.Success {
		t.Fatalf("GetPR: %v, %v", withEditor.Error, without.Error)
	}
	if withEditor.Data.Editor == nil || withEditor.Data.Editor.Name != "Bob" || withEditor.Data.Editor.Email != "bob@example.test" {
		t.Errorf("editor of the edited pull request = %+v, want Bob bob@example.test", withEditor.Data.Editor)
	}
	if without.Data.Editor != nil {
		t.Errorf("editor of the pull request with no edit = %+v, want none", without.Data.Editor)
	}
	data, err := json.Marshal(withEditor.Data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"Editor`) || strings.Contains(string(data), "bob@example.test") {
		t.Errorf("JSON of the edited pull request = %s, want no editor key", data)
	}
}
