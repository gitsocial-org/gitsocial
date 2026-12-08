// retract_message_test.go - Tests of the message of a release retraction
package release

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestRetractRelease_message: the retraction of a release is a header with ext, edits, retracted and v, and no text.
func TestRetractRelease_message(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	created := CreateRelease(gitmsg.ReadWorkspace(dir), "Release v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	if r := RetractRelease(gitmsg.ReadWorkspace(dir), created.Data.ID); !r.Success {
		t.Fatalf("RetractRelease: %s", r.Error.Message)
	}
	hash := protocol.ParseRef(created.Data.ID).Value
	want := "\n\nGitMsg: ext=\"release\"; edits=\"#commit:" + hash + "@gitmsg/release\"; retracted=\"true\"; v=\"0.1.0\"\n"
	if got := testutil.TipMessage(t, dir, ReleaseBranch); got != want {
		t.Errorf("retraction = %q, want %q", got, want)
	}
}
