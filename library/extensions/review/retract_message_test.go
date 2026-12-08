// retract_message_test.go - Tests of the message of a review retraction
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestRetractPR_message: the retraction of a pull request is a header with ext, edits, retracted and v, and no text.
func TestRetractPR_message(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "A change", "", CreatePROptions{Base: "#branch:main", Head: "#branch:main"})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	if r := RetractPR(gitmsg.ReadWorkspace(dir), pr.Data.ID); !r.Success {
		t.Fatalf("RetractPR: %s", r.Error.Message)
	}
	hash := protocol.ParseRef(pr.Data.ID).Value
	want := "\n\nGitMsg: ext=\"review\"; edits=\"#commit:" + hash + "@gitmsg/review\"; retracted=\"true\"; v=\"0.1.0\"\n"
	if got := testutil.TipMessage(t, dir, ReviewBranch); got != want {
		t.Errorf("retraction = %q, want %q", got, want)
	}
}
