// unpushed_test.go - The unpushed mark that each reader and each writer of pm returns
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// issueMarks gives the unpushed mark of each issue by its ID.
func issueMarks(issues ...Issue) map[string]bool {
	marks := map[string]bool{}
	for _, issue := range issues {
		marks[issue.ID] = issue.IsUnpushed
	}
	return marks
}

// milestoneMarks gives the unpushed mark of each milestone by its ID.
func milestoneMarks(milestones ...Milestone) map[string]bool {
	marks := map[string]bool{}
	for _, milestone := range milestones {
		marks[milestone.ID] = milestone.IsUnpushed
	}
	return marks
}

// sprintMarks gives the unpushed mark of each sprint by its ID.
func sprintMarks(sprints ...Sprint) map[string]bool {
	marks := map[string]bool{}
	for _, sprint := range sprints {
		marks[sprint.ID] = sprint.IsUnpushed
	}
	return marks
}

// TestUnpushed_eachReaderAndWriter: each reader and each writer of pm marks an item of the workspace whose commit no branch of origin has, marks no item that origin has, and reads the set of git one time at most.
func TestUnpushed_eachReaderAndWriter(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	start, end := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)
	milestone := func(title string) Milestone {
		res := CreateMilestone(ws, title, "", CreateMilestoneOptions{})
		if !res.Success {
			t.Fatalf("CreateMilestone: %s", res.Error.Message)
		}
		return res.Data
	}
	sprint := func(title string) Sprint {
		res := CreateSprint(ws, title, "", CreateSprintOptions{Start: start, End: end})
		if !res.Success {
			t.Fatalf("CreateSprint: %s", res.Error.Message)
		}
		return res.Data
	}
	issue := func(subject string, opts CreateIssueOptions) Issue {
		res := CreateIssue(ws, subject, "", opts)
		if !res.Success {
			t.Fatalf("CreateIssue: %s", res.Error.Message)
		}
		return res.Data
	}
	m1, s1 := milestone("Pushed milestone"), sprint("Pushed sprint")
	i1 := issue("Pushed issue", CreateIssueOptions{Milestone: m1.ID, Sprint: s1.ID})
	c1 := issue("Pushed child", CreateIssueOptions{Parent: i1.ID})
	testutil.MarkPushed(t, ws.Dir, PMBranch)
	m2, s2 := milestone("New milestone"), sprint("New sprint")
	i2 := issue("New issue", CreateIssueOptions{Milestone: m1.ID, Sprint: s1.ID})
	c2 := issue("New child", CreateIssueOptions{Parent: i1.ID})
	want := map[string]bool{m1.ID: false, s1.ID: false, i1.ID: false, c1.ID: false, m2.ID: true, s2.ID: true, i2.ID: true, c2.ID: true}
	body, closed := "A new body", StateClosed
	rows := []struct {
		name string
		read func() map[string]bool
	}{
		{"GetIssue of a pushed issue", func() map[string]bool { return issueMarks(GetIssue(ws, i1.ID).Data) }},
		{"GetIssue", func() map[string]bool { return issueMarks(GetIssue(ws, i2.ID).Data) }},
		{"GetIssues", func() map[string]bool { return issueMarks(GetIssues(ws, ws.RepoURL, PMBranch, nil, "", 0).Data...) }},
		{"GetWorkspaceIssues", func() map[string]bool {
			issues, err := GetWorkspaceIssues(ws, PMQuery{})
			if err != nil {
				t.Fatalf("GetWorkspaceIssues: %v", err)
			}
			return issueMarks(issues...)
		}},
		{"GetIssuesWithForks", func() map[string]bool { return issueMarks(GetIssuesWithForks(ws, nil, "", 0).Data...) }},
		{"GetBoardView", func() map[string]bool {
			var issues []Issue
			for _, column := range GetBoardView(ws).Data.Columns {
				issues = append(issues, column.Issues...)
			}
			return issueMarks(issues...)
		}},
		{"GetChildIssues", func() map[string]bool {
			return issueMarks(GetChildIssues(ws, protocol.CommitKey{RepoURL: ws.RepoURL, Hash: protocol.RefHash(i1.ID)}).Data...)
		}},
		{"GetMilestoneIssues", func() map[string]bool { return issueMarks(GetMilestoneIssues(ws, m1.ID, nil).Data...) }},
		{"GetSprintIssues", func() map[string]bool { return issueMarks(GetSprintIssues(ws, s1.ID, nil).Data...) }},
		{"GetMilestones", func() map[string]bool {
			return milestoneMarks(GetMilestones(ws, ws.RepoURL, PMBranch, nil, "", 0).Data...)
		}},
		{"GetMilestone of a pushed milestone", func() map[string]bool { return milestoneMarks(GetMilestone(ws, m1.ID).Data) }},
		{"GetMilestone", func() map[string]bool { return milestoneMarks(GetMilestone(ws, m2.ID).Data) }},
		{"GetSprints", func() map[string]bool { return sprintMarks(GetSprints(ws, ws.RepoURL, PMBranch, nil, "", 0).Data...) }},
		{"GetSprint of a pushed sprint", func() map[string]bool { return sprintMarks(GetSprint(ws, s1.ID).Data) }},
		{"GetSprint", func() map[string]bool { return sprintMarks(GetSprint(ws, s2.ID).Data) }},
		{"CreateIssue", func() map[string]bool { return issueMarks(issue("Made by the row", CreateIssueOptions{})) }},
		{"CreateMilestone", func() map[string]bool { return milestoneMarks(milestone("Made by the row")) }},
		{"CreateSprint", func() map[string]bool { return sprintMarks(sprint("Made by the row")) }},
		{"UpdateIssue", func() map[string]bool {
			return issueMarks(UpdateIssue(ws, i2.ID, UpdateIssueOptions{Body: &body}).Data)
		}},
		{"CloseIssue of a pushed issue", func() map[string]bool { return issueMarks(CloseIssue(ws, c1.ID).Data) }},
		{"UpdateMilestone", func() map[string]bool {
			return milestoneMarks(UpdateMilestone(ws, m2.ID, UpdateMilestoneOptions{State: &closed}).Data)
		}},
		{"UpdateSprint", func() map[string]bool {
			return sprintMarks(UpdateSprint(ws, s2.ID, UpdateSprintOptions{Body: &body}).Data)
		}},
	}
	for _, row := range rows {
		var marks map[string]bool
		reads := testutil.UnpushedReads(func() { marks = row.read() })
		if _, failed := marks[""]; failed || len(marks) == 0 {
			t.Errorf("%s returns no item", row.name)
		}
		for id, mark := range marks {
			// An item that the row made is not in the list, and origin does not have it.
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

// TestUnpushed_otherRepositoryReadsNoSet: an issue of another repository with the hash of an unpushed commit of the workspace has no mark, and its read starts no git process for the set.
func TestUnpushed_otherRepositoryReadsNoSet(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	created := CreateIssue(ws, "An issue of the workspace", "", CreateIssueOptions{})
	if !created.Success {
		t.Fatalf("CreateIssue: %s", created.Error.Message)
	}
	const other = protocol.RepoID("https://forge.example/other/app")
	message, err := IssueMessage("The same commit in another repository", "", CreateIssueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hash := protocol.RefHash(created.Data.ID)
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: other, Branch: PMBranch, AuthorName: "A", AuthorEmail: "a@example.com", Message: message, Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: other, Hash: hash, Branch: PMBranch, Type: string(ItemTypeIssue), State: string(StateOpen)}); err != nil {
		t.Fatalf("InsertPMItem: %v", err)
	}
	var issues []Issue
	reads := testutil.UnpushedReads(func() { issues = GetIssues(ws, other, PMBranch, nil, "", 0).Data })
	if len(issues) != 1 || issues[0].IsUnpushed || reads != 0 {
		t.Errorf("issues of the other repository = %+v with %d reads of git, want one issue with no mark and no read", issues, reads)
	}
}

// TestUnpushed_importWriteReadsNoSet: an edit of the import, whose caller reads no value, sets no mark and starts no git process for the set.
func TestUnpushed_importWriteReadsNoSet(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	issue := CreateIssue(ws, "An imported issue", "", CreateIssueOptions{})
	milestone := CreateMilestone(ws, "An imported milestone", "", CreateMilestoneOptions{})
	if !issue.Success || !milestone.Success {
		t.Fatalf("fixture: issue %v, milestone %v", issue.Error, milestone.Error)
	}
	body := "The body of the forge"
	var editedIssue Result[Issue]
	var editedMilestone Result[Milestone]
	reads := testutil.UnpushedReads(func() {
		editedIssue = UpdateIssue(ws, issue.Data.ID, UpdateIssueOptions{Body: &body, Imported: true})
		editedMilestone = UpdateMilestone(ws, milestone.Data.ID, UpdateMilestoneOptions{Body: &body, Imported: true})
	})
	if !editedIssue.Success || !editedMilestone.Success {
		t.Fatalf("edits: issue %v, milestone %v", editedIssue.Error, editedMilestone.Error)
	}
	if reads != 0 || editedIssue.Data.IsUnpushed || editedMilestone.Data.IsUnpushed {
		t.Errorf("two edits of the import read git %d times, with the marks %v and %v, want no read and no mark", reads, editedIssue.Data.IsUnpushed, editedMilestone.Data.IsUnpushed)
	}
}
