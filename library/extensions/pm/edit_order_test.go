// edit_order_test.go - The canonical row of an issue holds its latest version after one fetch batch in each order
package pm

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestProcessCommits_editBeforeItsOriginal checks that one batch with an issue and its two edits, in each order and the newest first as git log gives it, leaves the pm_items row of the issue with the columns and the assignee links of the latest edit.
func TestProcessCommits_editBeforeItsOriginal(t *testing.T) {
	const original, edits = "a10000000000", `edits="#commit:a10000000000@gitmsg/pm"; `
	versions := []git.Commit{
		{Hash: original, Message: `Bug` + "\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; assignees="a@example.com"; v="0.1.0"`},
		{Hash: "e10000000000", Message: `Bug` + "\n\n" + `GitMsg: ext="pm"; type="issue"; ` + edits + `state="closed"; v="0.1.0"`},
		{Hash: "e20000000000", Message: `Bug` + "\n\n" + `GitMsg: ext="pm"; type="issue"; ` + edits + `state="canceled"; assignees="b@example.com,c@example.com"; due="2026-05-01"; v="0.1.0"`},
	}
	for i := range versions {
		versions[i].Author, versions[i].Email, versions[i].Timestamp = "Ada", "ada@example.com", time.Unix(int64(1750001000+10*i), 0)
	}
	for _, order := range [][]int{{2, 1, 0}, {0, 1, 2}, {1, 0, 2}, {0, 2, 1}, {2, 0, 1}, {1, 2, 0}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			setupTestDB(t)
			batch := []git.Commit{versions[order[0]], versions[order[1]], versions[order[2]]}
			if _, err := fetch.ProcessCommits("", batch, pmSyncTestRepoURL, PMBranch, Processors()); err != nil {
				t.Fatalf("ProcessCommits() error = %v", err)
			}
			if _, err := cache.ReconcileVersions(); err != nil {
				t.Fatalf("ReconcileVersions() error = %v", err)
			}
			got, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
				var state, assignees, due string
				var links int
				err := db.QueryRow(`SELECT state, COALESCE(assignees, ''), COALESCE(due, ''),
					(SELECT COUNT(*) FROM pm_assignees a WHERE a.repo_url = i.repo_url AND a.hash = i.hash AND a.branch = i.branch)
					FROM pm_items i WHERE repo_url = ? AND hash = ?`, pmSyncTestRepoURL, original).Scan(&state, &assignees, &due, &links)
				return fmt.Sprint(state, " ", assignees, " ", due, " ", links), err
			})
			if want := "canceled b@example.com,c@example.com 2026-05-01 2"; err != nil || got != want {
				t.Errorf("the row of the issue = %q (%v), want %q", got, err, want)
			}
			if issue := GetIssue(gitmsg.Workspace{}, protocol.CreateRef(protocol.RefTypeCommit, original, pmSyncTestRepoURL, PMBranch)); !issue.Success || issue.Data.State != "canceled" {
				t.Errorf("the state of the issue = %q, want canceled", issue.Data.State)
			}
		})
	}
}
