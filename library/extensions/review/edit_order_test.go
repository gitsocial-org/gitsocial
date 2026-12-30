// edit_order_test.go - The canonical row of a pull request holds its latest version after one fetch batch in each order
package review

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
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// TestProcessCommits_editBeforeItsOriginal checks that one batch with a pull request and its two edits, in each order and the newest first as git log gives it, leaves the review_items row of the pull request with the columns and the reviewer links of the latest edit.
func TestProcessCommits_editBeforeItsOriginal(t *testing.T) {
	const original, edits = "a10000000000", `edits="#commit:a10000000000@gitmsg/review"; `
	versions := []git.Commit{
		{Hash: original, Message: `Fix` + "\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:fix"; reviewers="a@example.com"; v="0.1.0"`},
		{Hash: "e10000000000", Message: `Fix` + "\n\n" + `GitMsg: ext="review"; type="pull-request"; ` + edits + `state="closed"; base="#branch:main"; head="#branch:fix"; v="0.1.0"`},
		{Hash: "e20000000000", Message: `Fix` + "\n\n" + `GitMsg: ext="review"; type="pull-request"; ` + edits + `state="merged"; base="#branch:main"; head="#branch:fix"; reviewers="b@example.com,c@example.com"; closes="#commit:c10000000000"; v="0.1.0"`},
	}
	for i := range versions {
		versions[i].Author, versions[i].Email, versions[i].Timestamp = "Ada", "ada@example.com", time.Unix(int64(1750001000+10*i), 0)
	}
	for _, order := range [][]int{{2, 1, 0}, {0, 1, 2}, {1, 0, 2}, {0, 2, 1}, {2, 0, 1}, {1, 2, 0}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			setupTestDB(t)
			batch := []git.Commit{versions[order[0]], versions[order[1]], versions[order[2]]}
			if _, err := fetch.ProcessCommits("", batch, reviewTestRepoURL, ReviewBranch, Processors()); err != nil {
				t.Fatalf("ProcessCommits() error = %v", err)
			}
			if _, err := cache.ReconcileVersions(); err != nil {
				t.Fatalf("ReconcileVersions() error = %v", err)
			}
			got, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
				var state, reviewers, closes string
				var links int
				err := db.QueryRow(`SELECT COALESCE(state, ''), COALESCE(reviewers, ''), COALESCE(closes, ''),
					(SELECT COUNT(*) FROM review_reviewers r WHERE r.repo_url = i.repo_url AND r.hash = i.hash AND r.branch = i.branch)
					FROM review_items i WHERE repo_url = ? AND hash = ?`, reviewTestRepoURL, original).Scan(&state, &reviewers, &closes, &links)
				return fmt.Sprint(state, " ", reviewers, " ", closes, " ", links), err
			})
			if want := "merged b@example.com,c@example.com #commit:c10000000000 2"; err != nil || got != want {
				t.Errorf("the row of the pull request = %q (%v), want %q", got, err, want)
			}
			if pr := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(reviewTestRepoURL), "", []string{string(PRStateMerged)}, "", 0); !pr.Success || len(pr.Data) != 1 {
				t.Errorf("the list of merged pull requests has %d rows, want the pull request", len(pr.Data))
			}
		})
	}
}

// TestSearch_stateOfAFetchedRepository checks that the search, the list and show give the state of the latest edit for a pull request and an issue whose edit one fetch batch brings before its original.
func TestSearch_stateOfAFetchedRepository(t *testing.T) {
	setupTestDB(t)
	const repo = "https://example.com/upstream/app"
	at := func(i int) time.Time { return time.Unix(int64(1750001000+10*i), 0) }
	batches := []struct {
		branch     string
		processors []fetch.CommitProcessor
		commits    []git.Commit
	}{
		{ReviewBranch, Processors(), []git.Commit{
			{Hash: "e10000000000", Timestamp: at(1), Message: "Fix\n\n" + `GitMsg: ext="review"; type="pull-request"; edits="#commit:a10000000000@gitmsg/review"; state="closed"; base="#branch:main"; head="#branch:fix"; v="0.1.0"`},
			{Hash: "a10000000000", Timestamp: at(0), Message: "Fix\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:fix"; v="0.1.0"`},
		}},
		{pm.PMBranch, pm.Processors(), []git.Commit{
			{Hash: "e20000000000", Timestamp: at(3), Message: "Bug\n\n" + `GitMsg: ext="pm"; type="issue"; edits="#commit:a20000000000@gitmsg/pm"; state="closed"; v="0.1.0"`},
			{Hash: "a20000000000", Timestamp: at(2), Message: "Bug\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`},
		}},
	}
	for _, b := range batches {
		for i := range b.commits {
			b.commits[i].Author, b.commits[i].Email = "Ada", "ada@example.com"
		}
		if _, err := fetch.ProcessCommits("", b.commits, repo, b.branch, b.processors); err != nil {
			t.Fatalf("ProcessCommits(%s) error = %v", b.branch, err)
		}
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions() error = %v", err)
	}
	ws := gitmsg.Workspace{RepoURL: "https://example.com/me/app"}
	found, err := search.Search(ws, search.Params{Repos: []protocol.RepoID{repo}, State: "closed"})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	states := map[string]string{}
	for _, item := range found.Results {
		states[item.Hash[:12]] = item.State
	}
	if want := "map[a10000000000:closed a20000000000:closed]"; fmt.Sprint(states) != want {
		t.Errorf("the search in state closed = %v, want %s", states, want)
	}
	prRef := protocol.CreateRef(protocol.RefTypeCommit, "a10000000000", repo, ReviewBranch)
	if list := GetPullRequests(gitmsg.Workspace{}, repo, ReviewBranch, []string{"closed"}, "", 0); !list.Success || len(list.Data) != 1 {
		t.Errorf("the list of closed pull requests has %d rows, want the pull request", len(list.Data))
	}
	if shown := GetPRDetail(ws, prRef); !shown.Success || shown.Data.State != PRStateClosed {
		t.Errorf("show of the pull request = %q, want closed", shown.Data.State)
	}
	issueRef := protocol.CreateRef(protocol.RefTypeCommit, "a20000000000", repo, pm.PMBranch)
	if list, err := pm.GetPMItems(ws, pm.ItemQuery{RepoURL: repo, Types: []string{"issue"}, States: []string{"closed"}}); err != nil || len(list) != 1 {
		t.Errorf("the list of closed issues has %d rows (%v), want the issue", len(list), err)
	}
	if shown := pm.GetIssue(ws, issueRef); !shown.Success || shown.Data.State != "closed" {
		t.Errorf("show of the issue = %q, want closed", shown.Data.State)
	}
}
