// edit_time_test.go - Tests of the author time of an edit of a pm item
package pm

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestPMEdits_lastWriteIsLatest writes an issue edit and its retraction, and two edits of a milestone and of a sprint, with no wait in the test, 3 times: the last write is the latest version, and each version has a later second than the one before it and none is after the clock.
func TestPMEdits_lastWriteIsLatest(t *testing.T) {
	workdir := initWorkspace(t)
	branch := PMBranch
	first, second := "First edit", "Second edit"
	start, end := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)
	tip := func() int64 { return testutil.TipAuthorTime(t, workdir, branch) }
	for run := range 3 {
		issueTimes, milestoneTimes, sprintTimes := make([]int64, 0, 3), make([]int64, 0, 3), make([]int64, 0, 3)
		issue := CreateIssue(gitmsg.ReadWorkspace(workdir), "An issue", "", CreateIssueOptions{})
		issueTimes = append(issueTimes, tip())
		milestone := CreateMilestone(gitmsg.ReadWorkspace(workdir), "A milestone", "", CreateMilestoneOptions{AllowDuplicate: true})
		milestoneTimes = append(milestoneTimes, tip())
		sprint := CreateSprint(gitmsg.ReadWorkspace(workdir), "A sprint", "", CreateSprintOptions{Start: start, End: end})
		sprintTimes = append(sprintTimes, tip())
		if !issue.Success || !milestone.Success || !sprint.Success {
			t.Fatalf("create: %+v %+v %+v", issue.Error, milestone.Error, sprint.Error)
		}
		if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, UpdateIssueOptions{Subject: &first}); !r.Success {
			t.Fatalf("UpdateIssue: %s", r.Error.Message)
		}
		issueTimes = append(issueTimes, tip())
		if r := RetractIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID); !r.Success {
			t.Fatalf("RetractIssue: %s", r.Error.Message)
		}
		issueTimes = append(issueTimes, tip())
		for _, title := range []string{first, second} {
			if r := UpdateMilestone(gitmsg.ReadWorkspace(workdir), milestone.Data.ID, UpdateMilestoneOptions{Subject: &title}); !r.Success {
				t.Fatalf("UpdateMilestone: %s", r.Error.Message)
			}
			milestoneTimes = append(milestoneTimes, tip())
			if r := UpdateSprint(gitmsg.ReadWorkspace(workdir), sprint.Data.ID, UpdateSprintOptions{Subject: &title}); !r.Success {
				t.Fatalf("UpdateSprint: %s", r.Error.Message)
			}
			sprintTimes = append(sprintTimes, tip())
		}
		key := protocol.CommitKey{RepoURL: gitmsg.ReadWorkspace(workdir).RepoURL, Hash: protocol.RefHash(issue.Data.ID)}
		if retracted, err := IsItemRetracted(key); err != nil || !retracted {
			t.Errorf("run %d: issue retracted = %v, %v, want the retraction as the latest version", run, retracted, err)
		}
		if got := GetMilestone(gitmsg.ReadWorkspace(workdir), milestone.Data.ID); !got.Success || got.Data.Subject != second {
			t.Errorf("run %d: milestone = %+v, want the title %q of the last edit", run, got, second)
		}
		if got := GetSprint(gitmsg.ReadWorkspace(workdir), sprint.Data.ID); !got.Success || got.Data.Subject != second {
			t.Errorf("run %d: sprint = %+v, want the title %q of the last edit", run, got, second)
		}
		testutil.CheckVersionTimes(t, "issue", issueTimes)
		testutil.CheckVersionTimes(t, "milestone", milestoneTimes)
		testutil.CheckVersionTimes(t, "sprint", sprintTimes)
	}
}

// TestPMEdits_noWaitAfterAnEarlierSecond starts an edit with no wait when the latest version of the item is in an earlier second: the edit takes less than the create of the item and 500 ms.
func TestPMEdits_noWaitAfterAnEarlierSecond(t *testing.T) {
	workdir := initWorkspace(t)
	created := time.Now()
	issue := CreateIssue(gitmsg.ReadWorkspace(workdir), "An issue", "", CreateIssueOptions{})
	create := time.Since(created)
	if !issue.Success {
		t.Fatalf("CreateIssue: %s", issue.Error.Message)
	}
	setLatestVersionTime(t, protocol.RefHash(issue.Data.ID), time.Now().Add(-time.Minute))
	subject := "Edited"
	before := time.Now()
	if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, UpdateIssueOptions{Subject: &subject}); !r.Success {
		t.Fatalf("UpdateIssue: %s", r.Error.Message)
	}
	if took := time.Since(before); took > create+500*time.Millisecond {
		t.Errorf("the edit took %v and the create %v, want no wait", took, create)
	}
}

// TestPMEdits_waitIsBounded commits an edit with the time of git after a wait of about two seconds when the latest version of the item is ten seconds ahead of the clock.
func TestPMEdits_waitIsBounded(t *testing.T) {
	workdir := initWorkspace(t)
	issue := CreateIssue(gitmsg.ReadWorkspace(workdir), "An issue", "", CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue: %s", issue.Error.Message)
	}
	setLatestVersionTime(t, protocol.RefHash(issue.Data.ID), time.Now().Add(10*time.Second))
	subject := "Edited"
	before := time.Now()
	if r := UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, UpdateIssueOptions{Subject: &subject}); !r.Success {
		t.Fatalf("UpdateIssue: %s", r.Error.Message)
	}
	took := time.Since(before)
	if took < 1900*time.Millisecond || took > 3500*time.Millisecond {
		t.Errorf("the edit took %v, want about two seconds", took)
	}
	tip, _ := git.ReadRef(workdir, PMBranch)
	commit, err := git.GetCommit(workdir, tip)
	if err != nil {
		t.Fatalf("read the edit: %v", err)
	}
	if commit.Timestamp.Unix() < before.Unix() || commit.Timestamp.After(time.Now()) {
		t.Errorf("the edit has the author time %v, want the time of the clock", commit.Timestamp)
	}
}

// setLatestVersionTime sets the author time of the row of an item in the cache, as a version of another clock.
func setLatestVersionTime(t *testing.T, hash string, at time.Time) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET timestamp = ? WHERE hash = ?`, at.UTC().Format(time.RFC3339), hash)
		return err
	}); err != nil {
		t.Fatalf("set the time of the item: %v", err)
	}
}
