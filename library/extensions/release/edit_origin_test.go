// edit_origin_test.go - Tests that a local edit of an imported release writes no origin field
package release

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// tipOrigin returns the origin fields of the header of the tip of a branch, nil for none.
func tipOrigin(t *testing.T, dir, branch string) *protocol.Origin {
	t.Helper()
	msg := protocol.ParseMessage(testutil.TipMessage(t, dir, branch))
	if msg == nil {
		t.Fatalf("the tip of %s has no GitMsg header", branch)
	}
	return protocol.ExtractOrigin(&msg.Header)
}

// TestReleaseUpdate_writesNoOrigin: two local edits of an imported release write no origin field, and the release keeps its shown author, time and origin.
func TestReleaseUpdate_writesNoOrigin(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	origin := protocol.Origin{AuthorEmail: "rita@example.test", AuthorName: "Rita", Platform: "github", Time: "2024-03-01T00:00:00Z", URL: "https://forge.example.test/o/r/releases/tag/v1.0.0"}
	created := CreateRelease(gitmsg.ReadWorkspace(workdir), "Version 1", "", CreateReleaseOptions{Tag: "v1.0.0", Origin: &origin})
	if !created.Success {
		t.Fatalf("CreateRelease: %s", created.Error.Message)
	}
	for n, body := range []string{"First edit", "Second edit"} {
		if r := EditRelease(gitmsg.ReadWorkspace(workdir), created.Data.ID, EditReleaseOptions{Body: &body}); !r.Success {
			t.Fatalf("EditRelease %d: %s", n+1, r.Error.Message)
		}
		if got := tipOrigin(t, workdir, ReleaseBranch); got != nil {
			t.Errorf("edit %d wrote the origin fields %+v, want none", n+1, got)
		}
		rel := GetSingleRelease(gitmsg.ReadWorkspace(workdir), created.Data.ID).Data
		if want := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC); rel.Author.Name != "Rita" || rel.Author.Email != "rita@example.test" || !rel.Timestamp.Equal(want) {
			t.Errorf("after edit %d the release shows %+v at %s, want Rita at %s", n+1, rel.Author, rel.Timestamp, want)
		}
		if rel.Origin == nil || *rel.Origin != origin {
			t.Errorf("after edit %d the origin is %+v, want %+v", n+1, rel.Origin, origin)
		}
	}
}
