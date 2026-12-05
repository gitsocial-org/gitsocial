// mention_write_test.go - Tests of the mention rows of a local pm write
package pm

import (
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_storesTheMentions checks that a new issue, milestone and sprint store the mentions of their body at the write, with no sync.
func TestLocalWrite_storesTheMentions(t *testing.T) {
	workdir := initWorkspace(t)
	issue := CreateIssue(gitmsg.ReadWorkspace(workdir), "An issue", "For @amy@example.com", CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue() failed: %s", issue.Error.Message)
	}
	if got := testutil.MentionEmails(t, issue.Data.ID); !slices.Equal(got, []string{"amy@example.com"}) {
		t.Errorf("mentions of the issue = %v, want [amy@example.com]", got)
	}
	milestone := CreateMilestone(gitmsg.ReadWorkspace(workdir), "A milestone", "For @bob@example.com", CreateMilestoneOptions{})
	if !milestone.Success {
		t.Fatalf("CreateMilestone() failed: %s", milestone.Error.Message)
	}
	if got := testutil.MentionEmails(t, milestone.Data.ID); !slices.Equal(got, []string{"bob@example.com"}) {
		t.Errorf("mentions of the milestone = %v, want [bob@example.com]", got)
	}
	sprint := CreateSprint(gitmsg.ReadWorkspace(workdir), "A sprint", "For @eve@example.com", CreateSprintOptions{Start: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)})
	if !sprint.Success {
		t.Fatalf("CreateSprint() failed: %s", sprint.Error.Message)
	}
	if got := testutil.MentionEmails(t, sprint.Data.ID); !slices.Equal(got, []string{"eve@example.com"}) {
		t.Errorf("mentions of the sprint = %v, want [eve@example.com]", got)
	}
}
