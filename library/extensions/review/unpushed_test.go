// unpushed_test.go - The unpushed mark that each reader and each writer of a pull request returns
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// pullRequestMarks gives the unpushed mark of each pull request by its ID.
func pullRequestMarks(prs ...PullRequest) map[string]bool {
	marks := map[string]bool{}
	for _, pr := range prs {
		marks[pr.ID] = pr.IsUnpushed
	}
	return marks
}

// TestUnpushed_eachReaderAndWriter: each reader and each writer of a pull request marks a pull request of the workspace whose commit no branch of origin has, marks no pull request that origin has, and reads the set of git one time at most.
func TestUnpushed_eachReaderAndWriter(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	create := func(subject string, dependsOn []string) PullRequest {
		res := CreatePR(ws, subject, "", CreatePROptions{Base: "main", Head: "feature", DependsOn: dependsOn})
		if !res.Success {
			t.Fatalf("CreatePR: %s", res.Error.Message)
		}
		return res.Data
	}
	pushed := create("Pushed pull request", nil)
	testutil.MarkPushed(t, ws.Dir, ReviewBranch)
	fresh := create("New pull request", []string{pushed.ID})
	want := map[string]bool{pushed.ID: false, fresh.ID: true}
	body := "A new body"
	rows := []struct {
		name string
		read func() map[string]bool
	}{
		{"GetPR of a pushed pull request", func() map[string]bool { return pullRequestMarks(GetPR(ws, pushed.ID).Data) }},
		{"GetPR", func() map[string]bool { return pullRequestMarks(GetPR(ws, fresh.ID).Data) }},
		{"GetPRDetail", func() map[string]bool { return pullRequestMarks(GetPRDetail(ws, fresh.ID).Data) }},
		{"GetPullRequests", func() map[string]bool {
			return pullRequestMarks(GetPullRequests(ws, ws.RepoURL, ReviewBranch, nil, "", 0).Data...)
		}},
		{"GetPullRequestsWithForks", func() map[string]bool {
			return pullRequestMarks(GetPullRequestsWithForks(ws, ReviewBranch, nil, "", 0).Data...)
		}},
		{"FindPRByHead", func() map[string]bool { return pullRequestMarks(FindPRByHead(ws, ws.RepoURL, "#branch:feature")...) }},
		{"GetStack", func() map[string]bool {
			stack := GetStack(ws, pushed.ID).Data
			prs := make([]PullRequest, 0, len(stack))
			for _, entry := range stack {
				prs = append(prs, entry.PullRequest)
			}
			return pullRequestMarks(prs...)
		}},
		{"CreatePR", func() map[string]bool { return pullRequestMarks(create("Made by the row", nil)) }},
		{"UpdatePR", func() map[string]bool {
			return pullRequestMarks(UpdatePR(ws, fresh.ID, UpdatePROptions{Body: &body}).Data)
		}},
		{"UpdatePRTips with no new tip", func() map[string]bool { return pullRequestMarks(UpdatePRTips(ws, fresh.ID).Data) }},
		{"ConvertToDraft", func() map[string]bool { return pullRequestMarks(ConvertToDraft(ws, fresh.ID).Data) }},
		{"MarkReady", func() map[string]bool { return pullRequestMarks(MarkReady(ws, fresh.ID).Data) }},
		{"ClosePR of a pushed pull request", func() map[string]bool { return pullRequestMarks(ClosePR(ws, pushed.ID).Data) }},
	}
	for _, row := range rows {
		var marks map[string]bool
		reads := testutil.UnpushedReads(func() { marks = row.read() })
		if _, failed := marks[""]; failed || len(marks) == 0 {
			t.Errorf("%s returns no item", row.name)
		}
		for id, mark := range marks {
			// A pull request that the row made is not in the list, and origin does not have it.
			expected, listed := want[id]
			if expected = expected || !listed; mark != expected {
				t.Errorf("%s: IsUnpushed of %s = %v, want %v", row.name, id, mark, expected)
			}
		}
		if reads > 1 {
			t.Errorf("%s reads the unpushed commits of git %d times, want 1 at most", row.name, reads)
		}
	}
}

// TestUnpushed_importWriteReadsNoSet: an edit of the import, whose caller reads no value, sets no mark and starts no git process for the set.
func TestUnpushed_importWriteReadsNoSet(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	created := CreatePR(ws, "An imported pull request", "", CreatePROptions{Base: "main", Head: "feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	body := "The body of the forge"
	var edited Result[PullRequest]
	reads := testutil.UnpushedReads(func() {
		edited = UpdatePR(ws, created.Data.ID, UpdatePROptions{Body: &body, Imported: true})
	})
	if !edited.Success {
		t.Fatalf("UpdatePR: %s", edited.Error.Message)
	}
	if reads != 0 || edited.Data.IsUnpushed {
		t.Errorf("an edit of the import reads git %d times, with the mark %v, want no read and no mark", reads, edited.Data.IsUnpushed)
	}
}
