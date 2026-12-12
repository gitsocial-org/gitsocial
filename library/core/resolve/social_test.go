// social_test.go - The merge that hides a close, by the actor of the two edits
package resolve

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestMergeHidesClose_comparesTheActor: a close that shows another author than its actor is hidden by a merge of its actor, and a close by another actor is not.
func TestMergeHidesClose_comparesTheActor(t *testing.T) {
	const adopts = "https://example.com/bob/fork#commit:b0b000000001@gitmsg/pm"
	item := protocol.CommitKey{Hash: "cc0000000011"}
	merged := Entry{Author: "Ada", Email: "ada@example.com", Time: 1750000100, Fields: map[string]string{"closes": "#commit:cc0000000011@gitmsg/pm"}}
	closedBy := func(email string) Entry {
		return Entry{Author: "Ada", Email: email, Time: 1750000101, Fields: map[string]string{"edits": "#commit:cc0000000011@gitmsg/pm", "state": "closed", "adopts": adopts},
			AdoptedAuthor: "Bob", AdoptedEmail: "bob@example.com", AdoptedTime: "2025-01-20T10:00:00Z"}
	}
	if !mergeHidesClose(closedBy("ada@example.com"), merged, item) {
		t.Errorf("a close by the actor of the merge that shows Bob is not hidden")
	}
	if mergeHidesClose(closedBy("bob@example.com"), merged, item) {
		t.Errorf("a close by another actor is hidden")
	}
}
