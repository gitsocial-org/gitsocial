// subject_test.go - The memo writers refuse a subject that is empty or only space characters
package memo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestMemoWriters_refuseAnEmptySubject: a create and an edit that gives a subject that is empty or only space characters fail with INVALID_ARGUMENT and write nothing; an edit that gives none passes on a memo with an empty subject.
func TestMemoWriters_refuseAnEmptySubject(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	m := CreateMemo(ws, "A memo", "", CreateMemoOptions{Tier: TierProject})
	if !m.Success {
		t.Fatalf("setup: %v", m.Error)
	}
	const want = "memo subject cannot be empty"
	for _, blank := range []string{"", " ", "\t"} {
		writes := []struct {
			name  string
			write func() *result.Error
		}{
			{"create", func() *result.Error { return CreateMemo(ws, blank, "", CreateMemoOptions{Tier: TierProject}).Error }},
			{"edit", func() *result.Error { return EditMemo(ws, m.Data.ID, EditMemoOptions{Subject: &blank}).Error }},
		}
		for _, w := range writes {
			before, _ := git.ReadRef(ws.Dir, MemoBranch)
			err := w.write()
			if err == nil || err.Code != result.InvalidArgument || err.Message != want {
				t.Errorf("%s with %q: error = %+v, want %s %q", w.name, blank, err, result.InvalidArgument, want)
			}
			if after, _ := git.ReadRef(ws.Dir, MemoBranch); after != before {
				t.Errorf("%s with %q wrote a commit", w.name, blank)
			}
		}
	}
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: MemoBranch, Message: testutil.Must(buildMemoContent("", "", CreateMemoOptions{Tier: TierProject}, "")), Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := cacheMemoFromCommit(ws.Dir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: MemoBranch}, TierProject, git.Unsigned); err != nil {
		t.Fatalf("cache: %v", err)
	}
	body := "Notes"
	if res := EditMemo(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, "", MemoBranch), EditMemoOptions{Body: &body}); !res.Success {
		t.Errorf("edit of the body of a memo with no subject: %v", res.Error)
	}
}
