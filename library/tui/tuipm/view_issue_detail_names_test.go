// view_issue_detail_names_test.go - Tests that the issue detail names an assignee by the key of the person
package tuipm

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestIssueDetail_assigneeNameByKey checks that an assignee whose email differs in case from the email of a commit shows the name of that commit.
func TestIssueDetail_assigneeNameByKey(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://github.com/test/names"
	if err := cache.InsertCommits([]cache.Commit{{Hash: "aaa111222335", RepoURL: repo, Branch: "main", AuthorName: "Bob Builder", AuthorEmail: "bob@example.com", Message: "m", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if got := formatAssignees([]string{"Bob@Example.com"}, buildContributorNameMap(repo), nil); !strings.Contains(got, "Bob Builder") || !strings.Contains(got, "Bob@Example.com") {
		t.Errorf("formatAssignees() = %q, want the name of the commit and the email as it is written", got)
	}
}

// TestIssueCard_assigneeNameByKey checks that the card of the issue list names an assignee by the key, for one spelling with an upper-case letter and for two spellings, from the commits of the repository and of each other repository.
func TestIssueCard_assigneeNameByKey(t *testing.T) {
	for _, commitEmail := range []string{"Bob@Example.com", "bob@example.com"} {
		t.Run(commitEmail, func(t *testing.T) {
			testutil.OpenTempCache(t, "")
			const repo = "https://github.com/test/names"
			if err := cache.InsertCommits([]cache.Commit{{Hash: "aaa111222335", RepoURL: repo, Branch: "main", AuthorName: "Bob Builder", AuthorEmail: commitEmail, Message: "m", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			for _, mapRepo := range []protocol.RepoID{repo, "https://github.com/test/elsewhere"} {
				card := issueToCardWithOptions(pm.Issue{ItemHead: resolve.ItemHead{Subject: "s"}, Assignees: []string{"Bob@Example.com"}}, issueToCardOptions{ContributorNames: buildContributorNameMap(mapRepo)})
				if len(card.Stats) == 0 || !strings.Contains(card.Stats[0].Text, "Bob Builder") {
					t.Errorf("map of %s: stats = %+v, want the name of the commit", mapRepo, card.Stats)
				}
			}
		})
	}
}

// TestContributorNames_repositoryFirstByKey checks that the name of a commit of the repository wins over the newer name of another repository when the two spellings differ in case.
func TestContributorNames_repositoryFirstByKey(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://github.com/test/names"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: "aaa111222336", RepoURL: repo, Branch: "main", AuthorName: "Bob Builder", AuthorEmail: "Bob@Example.com", Message: "m", Timestamp: at},
		{Hash: "aaa111222337", RepoURL: "https://github.com/test/other", Branch: "main", AuthorName: "Bob Other", AuthorEmail: "bob@example.com", Message: "m", Timestamp: at.Add(time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if got := buildContributorNameMap(repo)["bob@example.com"]; got != "Bob Builder" {
		t.Errorf("name = %q, want the name of the commit of the repository", got)
	}
}
