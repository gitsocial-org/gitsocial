// version_reader_test.go - The history picker over the rows of the reader when the first version is not in the cache
package tuicore

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestVersionLabel_proposalWithNoFirstVersion checks that the versions of the owner are versions and the proposal is a proposal when the oldest row of the history is the proposal.
func TestVersionLabel_proposalWithNoFirstVersion(t *testing.T) {
	testutil.OpenTempCache(t, "")
	rows := testutil.HistoryWithNoFirstVersion(t)
	owner := rows[0].RepoURL
	ref := protocol.CreateRef(protocol.RefTypeCommit, rows[0].Hash, owner, rows[0].Branch)
	items, err := LoadMessageHistory(HistoryLoadContext{Workspace: gitmsg.Workspace{RepoURL: owner}, Ref: ref, Owned: true}, "pm", func(m MessageVersionItem) VersionItem { return messageVersion{m} })
	if err != nil || len(items) != 3 {
		t.Fatalf("LoadMessageHistory() = %d rows, %v, want 3", len(items), err)
	}
	p := NewVersionPicker()
	p.SetSize(120, 40)
	p.SetItems(items)
	list := p.Render()
	for _, want := range []string{"2 versions, 1 proposal", "Version 2 (current) - dddddddddddd", "Version 1 (v1) - cccccccccccc", "Proposal - bbbbbbbbbbbb"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list has no row %q:\n%s", want, list)
		}
	}
}
