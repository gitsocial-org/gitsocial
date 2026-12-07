// message_test.go - Tests of the messages of a new milestone and a new issue
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCreate_writesTheMessageOfItsBuilder: CreateMilestone and CreateIssue write the message that MilestoneMessage and IssueMessage give for the same options, and each field of the options has its value in the stored header, the origin fields included.
func TestCreate_writesTheMessageOfItsBuilder(t *testing.T) {
	workdir := initWorkspace(t)
	due := time.Date(2024, 9, 1, 0, 0, 0, 0, time.UTC)
	origin := &protocol.Origin{AuthorName: "Ann", AuthorEmail: "ann@example.com", Platform: "github", Time: "2024-06-15T12:00:00Z", URL: "https://github.com/acme/widgets/issues/1"}
	originFields := map[string]string{"origin-author-name": "Ann", "origin-author-email": "ann@example.com", "origin-platform": "github", "origin-time": "2024-06-15T12:00:00Z", "origin-url": origin.URL}
	with := func(fields map[string]string) map[string]string {
		for name, value := range originFields {
			fields[name] = value
		}
		return fields
	}
	body := "Line ünïcødé ✓\n\nCloses: #12"
	for _, tc := range []struct {
		opts CreateMilestoneOptions
		want map[string]string
	}{
		{CreateMilestoneOptions{}, map[string]string{"state": "open"}},
		{CreateMilestoneOptions{State: StateClosed, Due: &due, Labels: []string{"kind/goal", "area/b"}, Origin: origin}, with(map[string]string{"state": "closed", "due": "2024-09-01", "labels": "kind/goal,area/b"})},
	} {
		opts := tc.opts
		opts.AllowDuplicate = true
		if res := CreateMilestone(gitmsg.ReadWorkspace(workdir), "Mïlestone", body, opts); !res.Success {
			t.Fatalf("CreateMilestone: %+v", res.Error)
		}
		built, err := MilestoneMessage("Mïlestone", body, tc.opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, workdir, PMBranch, built, err)).Header.Fields, tc.want)
	}
	for _, tc := range []struct {
		opts CreateIssueOptions
		want map[string]string
	}{
		{CreateIssueOptions{}, map[string]string{"state": "open"}},
		{CreateIssueOptions{State: StateClosed, Assignees: []string{"Bob@Example.com", "alice@example.com"}, Due: &due, Labels: []Label{{Scope: "kind", Value: "bug"}, {Value: "/lead"}, {Scope: "area", Value: "Net"}}, Origin: origin},
			with(map[string]string{"state": "closed", "assignees": "Bob@Example.com,alice@example.com", "due": "2024-09-01", "labels": "kind/bug,/lead,area/Net"})},
	} {
		if res := CreateIssue(gitmsg.ReadWorkspace(workdir), "Ïssue", body, tc.opts); !res.Success {
			t.Fatalf("CreateIssue: %+v", res.Error)
		}
		built, err := IssueMessage("Ïssue", body, tc.opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, workdir, PMBranch, built, err)).Header.Fields, tc.want)
	}
}
