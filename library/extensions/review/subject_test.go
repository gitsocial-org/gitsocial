// subject_test.go - The pull request writers refuse a subject that is empty or only space characters
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestPRWriters_refuseAnEmptySubject: a create and an edit that gives a subject that is empty or only space characters fail with INVALID_ARGUMENT and write nothing; an edit that gives none passes on a pull request with an empty subject.
func TestPRWriters_refuseAnEmptySubject(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	ends := CreatePROptions{Base: "main", Head: "feature"}
	pr := CreatePR(ws, "A change", "", ends)
	if !pr.Success {
		t.Fatalf("setup: %v", pr.Error)
	}
	const want = "pull request subject cannot be empty"
	for _, blank := range []string{"", " ", "\t"} {
		writes := []struct {
			name  string
			write func() *result.Error
		}{
			{"create", func() *result.Error { return CreatePR(ws, blank, "", ends).Error }},
			{"update", func() *result.Error { return UpdatePR(ws, pr.Data.ID, UpdatePROptions{Subject: &blank}).Error }},
		}
		for _, w := range writes {
			before, _ := git.ReadRef(ws.Dir, ReviewBranch)
			err := w.write()
			if err == nil || err.Code != result.InvalidArgument || err.Message != want {
				t.Errorf("%s with %q: error = %+v, want %s %q", w.name, blank, err, result.InvalidArgument, want)
			}
			if after, _ := git.ReadRef(ws.Dir, ReviewBranch); after != before {
				t.Errorf("%s with %q wrote a commit", w.name, blank)
			}
		}
	}
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: ReviewBranch, Message: testutil.Must(PullRequestMessage("", "", CreatePROptions{Base: "#branch:main", Head: "#branch:feature"})), Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReviewBranch}, git.Unsigned); err != nil {
		t.Fatalf("cache: %v", err)
	}
	if res := ConvertToDraft(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, "", ReviewBranch)); !res.Success {
		t.Errorf("draft of a pull request with no subject: %v", res.Error)
	}
}
