// refkey_hint_test.go - Tests that a search reads a milestone and a sprint by repository and hash
package search

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestSearch_milestoneAndSprintByRepositoryAndHash checks that the milestone and the sprint of an issue whose references have a hint that is not the branch of the target row filter and show the issue, and that the issue shows the title of the live row of its milestone.
func TestSearch_milestoneAndSprintByRepositoryAndHash(t *testing.T) {
	seedCorpus(t)
	const hashSprint = "ffffffffffff7777"
	seedCommit(t, hashSprint, "Alice", "alice@test.com", "Sprint one", "pm", map[string]string{"type": "sprint", "state": "active"}, 6)
	execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state) VALUES (?, ?, 'main', 'sprint', 'active')`, testRepoURL, hashSprint)
	execTestSQL(t, `UPDATE pm_items SET milestone_branch = 'feature+x', sprint_repo_url = ?, sprint_hash = ?, sprint_branch = 'feature+x' WHERE hash = ?`,
		testRepoURL, hashSprint, hashIssueOpen)
	for name, q := range map[string]searchQuery{
		"milestone": {RepoURLs: []protocol.RepoID{testRepoURL}, Milestone: "Release"},
		"sprint":    {RepoURLs: []protocol.RepoID{testRepoURL}, Sprint: "Sprint"},
	} {
		items, err := queryItems(q)
		if err != nil || len(items) != 1 || items[0].Hash != hashIssueOpen {
			t.Errorf("the %s filter = %d items, %v, want the issue", name, len(items), err)
		}
	}
	execTestSQL(t, `INSERT INTO core_commits (repo_url, hash, branch, author_name, author_email, message, timestamp, stale_since) VALUES (?, ?, 'aaa', 'Alice', 'alice@test.com', 'Old title', '2026-03-14T11:00:00Z', '2026-03-14T12:00:00Z')`, testRepoURL, hashMilestone)
	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	for _, it := range items {
		if it.Hash == hashIssueOpen && !strings.HasPrefix(it.Milestone, "Release 1.0") {
			t.Errorf("the issue shows the milestone %q, want Release 1.0 of the live row", it.Milestone)
		}
	}
}
