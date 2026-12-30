// labels_test.go - The labels of an issue as texts
package pm

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestGetIssue_labelsAreTexts: the JSON of an issue has its labels as a list of texts in the order of the message: a label with a scope, one with none, one with two slashes and one that starts with a slash.
func TestGetIssue_labelsAreTexts(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://example.test/team/labels")
	message := "Labels\n\n" + `GitMsg: ext="pm"; type="issue"; labels="priority/high, plain ,area/ui/forms,/x"; state="open"; v="0.1.0"`
	if err := cache.InsertCommits([]cache.Commit{{Hash: "ab1200000001", RepoURL: repo, Branch: PMBranch, AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: message, Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertPMItem(MessageToPMItem(protocol.ParseMessage(message), cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repo, Hash: "ab1200000001"}, Branch: PMBranch})); err != nil {
		t.Fatalf("InsertPMItem: %v", err)
	}
	issue := GetIssue(gitmsg.Workspace{RepoURL: repo}, string(repo)+"#commit:ab1200000001")
	if !issue.Success {
		t.Fatalf("GetIssue: %s", issue.Error.Message)
	}
	data, err := json.Marshal(issue.Data)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"Labels":["priority/high","plain","area/ui/forms","/x"]`; !strings.Contains(string(data), want) {
		t.Errorf("JSON of the issue = %s, want %s", data, want)
	}
}

// TestLabelScope_firstSlash: the scope of a label is the text before its first slash when the slash is not its first character.
func TestLabelScope_firstSlash(t *testing.T) {
	for label, want := range map[string][2]string{"priority/high": {"priority", "high"}, "plain": {"", "plain"}, "area/ui/forms": {"area", "ui/forms"}, "/x": {"", "/x"}, "x/": {"x", ""}, "": {"", ""}} {
		if scope, value := LabelScope(label); scope != want[0] || value != want[1] {
			t.Errorf("LabelScope(%q) = %q %q, want %q %q", label, scope, value, want[0], want[1])
		}
	}
}
