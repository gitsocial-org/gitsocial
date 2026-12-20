// subject_test.go - The release writers refuse a subject that is empty or only space characters
package release

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestReleaseWriters_refuseAnEmptySubject: a create and an edit that gives a subject that is empty or only space characters fail with INVALID_ARGUMENT and write nothing; an edit that gives none passes on a release with an empty subject.
func TestReleaseWriters_refuseAnEmptySubject(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	rel := CreateRelease(ws, "A release", "", CreateReleaseOptions{Tag: "v1.0.0"})
	if !rel.Success {
		t.Fatalf("setup: %v", rel.Error)
	}
	const want = "release subject cannot be empty"
	for _, blank := range []string{"", " ", "\t"} {
		writes := []struct {
			name  string
			write func() *result.Error
		}{
			{"create", func() *result.Error { return CreateRelease(ws, blank, "", CreateReleaseOptions{}).Error }},
			{"edit", func() *result.Error { return EditRelease(ws, rel.Data.ID, EditReleaseOptions{Subject: &blank}).Error }},
		}
		for _, w := range writes {
			before, _ := git.ReadRef(ws.Dir, ReleaseBranch)
			err := w.write()
			if err == nil || err.Code != result.InvalidArgument || err.Message != want {
				t.Errorf("%s with %q: error = %+v, want %s %q", w.name, blank, err, result.InvalidArgument, want)
			}
			if after, _ := git.ReadRef(ws.Dir, ReleaseBranch); after != before {
				t.Errorf("%s with %q wrote a commit", w.name, blank)
			}
		}
	}
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: ReleaseBranch, Message: testutil.Must(ReleaseMessage("", "", CreateReleaseOptions{Tag: "v2.0.0"})), Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: ReleaseBranch}, git.Unsigned); err != nil {
		t.Fatalf("cache: %v", err)
	}
	body := "Notes"
	if res := EditRelease(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, "", ReleaseBranch), EditReleaseOptions{Body: &body}); !res.Success {
		t.Errorf("edit of the body of a release with no subject: %v", res.Error)
	}
}
