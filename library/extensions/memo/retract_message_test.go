// retract_message_test.go - Tests of the message of a memo retraction
package memo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestRetractMemo_message: the retraction of a memo is a header with ext, edits, retracted and v, and no text.
func TestRetractMemo_message(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	repoDir, _, branch, err := ResolveTierTarget(ws, TierSession)
	if err != nil {
		t.Fatalf("ResolveTierTarget: %v", err)
	}
	created := CreateMemo(ws, "A memo", "", CreateMemoOptions{})
	if !created.Success {
		t.Fatalf("CreateMemo: %s", created.Error.Message)
	}
	if r := RetractMemo(ws, created.Data.ID); !r.Success {
		t.Fatalf("RetractMemo: %s", r.Error.Message)
	}
	hash := protocol.ParseRef(created.Data.ID).Value
	want := "\n\nGitMsg: ext=\"memo\"; edits=\"#commit:" + hash + "@" + branch + "\"; retracted=\"true\"; v=\"0.1.0\"\n"
	if got := testutil.TipMessage(t, repoDir, branch); got != want {
		t.Errorf("retraction = %q, want %q", got, want)
	}
}
