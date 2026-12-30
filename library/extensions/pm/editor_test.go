// editor_test.go - The editor that the reader of an issue gives, and the JSON of an issue with an editor
package pm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetIssue_editorOfTheRow: the reader gives an issue that another person edited the name and the email of that editor, and an issue with no edit no editor; the JSON of each has no editor key.
func TestGetIssue_editorOfTheRow(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/up")
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: PMBranch}, "pm", "issue")
	for _, hash := range []string{"a10000000001", "a20000000001", "a10000000002"} {
		if err := InsertPMItem(PMItem{RepoURL: repo, Hash: hash, Branch: PMBranch, Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem: %v", err)
		}
	}
	ws := gitmsg.Workspace{RepoURL: repo}
	withEditor, without := GetIssue(ws, edited), GetIssue(ws, plain)
	if !withEditor.Success || !without.Success {
		t.Fatalf("GetIssue: %v, %v", withEditor.Error, without.Error)
	}
	if withEditor.Data.Editor == nil || withEditor.Data.Editor.Name != "Bob" || withEditor.Data.Editor.Email != "bob@example.test" {
		t.Errorf("editor of the edited issue = %+v, want Bob bob@example.test", withEditor.Data.Editor)
	}
	if without.Data.Editor != nil {
		t.Errorf("editor of the issue with no edit = %+v, want none", without.Data.Editor)
	}
	data, err := json.Marshal(withEditor.Data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"Editor`) || strings.Contains(string(data), "bob@example.test") {
		t.Errorf("JSON of the edited issue = %s, want no editor key", data)
	}
}
