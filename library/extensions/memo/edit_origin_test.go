// edit_origin_test.go - Tests that a local edit of an imported memo writes no origin field
package memo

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

// TestMemoUpdate_writesNoOrigin: two local edits of an imported memo write no origin field, the memo keeps its shown author, time and origin, and a promote, which writes a new first version, keeps the origin fields.
func TestMemoUpdate_writesNoOrigin(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	origin := protocol.Origin{AuthorEmail: "mona@example.test", AuthorName: "Mona", Platform: "github", Time: "2024-02-01T00:00:00Z", URL: "https://forge.example.test/o/r/wiki/1"}
	created := CreateMemo(ws, "A memo", "", CreateMemoOptions{Origin: &origin})
	if !created.Success {
		t.Fatalf("CreateMemo: %s", created.Error.Message)
	}
	repoDir, _, branch, err := ResolveTierTarget(ws, TierSession)
	if err != nil {
		t.Fatalf("ResolveTierTarget: %v", err)
	}
	for n, subject := range []string{"First edit", "Second edit"} {
		if r := EditMemo(gitmsg.ReadWorkspace(workdir), created.Data.ID, EditMemoOptions{Subject: &subject}); !r.Success {
			t.Fatalf("EditMemo %d: %s", n+1, r.Error.Message)
		}
		if got := tipOrigin(t, repoDir, branch); got != nil {
			t.Errorf("edit %d wrote the origin fields %+v, want none", n+1, got)
		}
		memo := GetSingleMemo(gitmsg.ReadWorkspace(workdir), created.Data.ID, nil).Data
		if want := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC); memo.Author.Name != "Mona" || memo.Author.Email != "mona@example.test" || !memo.Timestamp.Equal(want) {
			t.Errorf("after edit %d the memo shows %+v at %s, want Mona at %s", n+1, memo.Author, memo.Timestamp, want)
		}
		if memo.Origin == nil || *memo.Origin != origin {
			t.Errorf("after edit %d the origin is %+v, want %+v", n+1, memo.Origin, origin)
		}
	}
	promoted := PromoteMemo(gitmsg.ReadWorkspace(workdir), created.Data.ID, TierProject)
	if !promoted.Success {
		t.Fatalf("PromoteMemo: %s", promoted.Error.Message)
	}
	if got := tipOrigin(t, workdir, MemoBranch); got == nil || *got != origin {
		t.Errorf("the promoted memo has the origin fields %+v, want %+v", got, origin)
	}
}
