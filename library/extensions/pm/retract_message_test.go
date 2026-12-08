// retract_message_test.go - Tests of the message of a pm retraction
package pm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestRetractIssue_message: the retraction of an issue is a header with ext, edits, retracted and v, and no text.
func TestRetractIssue_message(t *testing.T) {
	workdir := initWorkspace(t)
	issue := CreateIssue(gitmsg.ReadWorkspace(workdir), "An issue", "", CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue: %s", issue.Error.Message)
	}
	if r := RetractIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID); !r.Success {
		t.Fatalf("RetractIssue: %s", r.Error.Message)
	}
	hash := protocol.ParseRef(issue.Data.ID).Value
	want := "\n\nGitMsg: ext=\"pm\"; edits=\"#commit:" + hash + "@gitmsg/pm\"; retracted=\"true\"; v=\"0.1.0\"\n"
	if got := testutil.TipMessage(t, workdir, PMBranch); got != want {
		t.Errorf("retraction = %q, want %q", got, want)
	}
}
