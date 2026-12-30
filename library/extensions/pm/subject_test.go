// subject_test.go - The pm writers refuse a subject or title that is empty or only space characters
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// emptySubjectItem writes a pm message of another writer with no subject and caches it, and returns its reference.
func emptySubjectItem(t *testing.T, ws gitmsg.Workspace, message string, cacheItem func(gitmsg.Workspace, cache.RowKey, git.Signing) error) string {
	t.Helper()
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: PMBranch, Message: message, Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := cacheItem(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: PMBranch}, git.Unsigned); err != nil {
		t.Fatalf("cache: %v", err)
	}
	return protocol.CreateRef(protocol.RefTypeCommit, hash, "", PMBranch)
}

// TestPMWriters_refuseAnEmptySubject: each create and each edit that gives a subject or title that is empty or only space characters fails with INVALID_ARGUMENT and writes nothing; an edit that gives none passes on an item with an empty subject.
func TestPMWriters_refuseAnEmptySubject(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 14)
	issue := CreateIssue(ws, "An issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "A milestone", "", CreateMilestoneOptions{})
	sprint := CreateSprint(ws, "A sprint", "", CreateSprintOptions{Start: start, End: end})
	if !issue.Success || !milestone.Success || !sprint.Success {
		t.Fatalf("setup: %v %v %v", issue.Error, milestone.Error, sprint.Error)
	}
	for _, blank := range []string{"", " ", "\t"} {
		writes := []struct {
			name, want string
			write      func() *result.Error
		}{
			{"create issue", "issue subject cannot be empty", func() *result.Error { return CreateIssue(ws, blank, "", CreateIssueOptions{}).Error }},
			{"update issue", "issue subject cannot be empty", func() *result.Error {
				return UpdateIssue(ws, issue.Data.ID, UpdateIssueOptions{Subject: &blank}).Error
			}},
			{"create milestone", "milestone title cannot be empty", func() *result.Error {
				return CreateMilestone(ws, blank, "", CreateMilestoneOptions{AllowDuplicate: true}).Error
			}},
			{"update milestone", "milestone title cannot be empty", func() *result.Error {
				return UpdateMilestone(ws, milestone.Data.ID, UpdateMilestoneOptions{Subject: &blank}).Error
			}},
			{"create sprint", "sprint title cannot be empty", func() *result.Error {
				return CreateSprint(ws, blank, "", CreateSprintOptions{Start: start, End: end}).Error
			}},
			{"update sprint", "sprint title cannot be empty", func() *result.Error {
				return UpdateSprint(ws, sprint.Data.ID, UpdateSprintOptions{Subject: &blank}).Error
			}},
		}
		for _, w := range writes {
			before, _ := git.ReadRef(ws.Dir, PMBranch)
			err := w.write()
			if err == nil || err.Code != result.InvalidArgument || err.Message != w.want {
				t.Errorf("%s with %q: error = %+v, want %s %q", w.name, blank, err, result.InvalidArgument, w.want)
			}
			if after, _ := git.ReadRef(ws.Dir, PMBranch); after != before {
				t.Errorf("%s with %q wrote a commit", w.name, blank)
			}
		}
	}
	emptyIssue := emptySubjectItem(t, ws, testutil.Must(IssueMessage("", "", CreateIssueOptions{})), cacheIssueFromCommit)
	emptyMilestone := emptySubjectItem(t, ws, testutil.Must(MilestoneMessage("", "", CreateMilestoneOptions{})), cacheMilestoneFromCommit)
	emptySprint := emptySubjectItem(t, ws, testutil.Must(buildSprintContent("", "", SprintStatePlanned, start, end, nil, "", "", nil, nil)), cacheSprintFromCommit)
	if res := CloseIssue(ws, emptyIssue); !res.Success {
		t.Errorf("close of an issue with no subject: %v", res.Error)
	}
	if res := CloseMilestone(ws, emptyMilestone); !res.Success {
		t.Errorf("close of a milestone with no title: %v", res.Error)
	}
	if res := ActivateSprint(ws, emptySprint); !res.Success {
		t.Errorf("activate of a sprint with no title: %v", res.Error)
	}
}
