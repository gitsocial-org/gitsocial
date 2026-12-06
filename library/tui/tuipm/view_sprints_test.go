// view_sprints_test.go - Tests for the pages of the sprint list
package tuipm

import (
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// seedOneTime stores the rows with one timestamp and one start date.
func seedOneTime(t *testing.T, kind listKind, rows []listRow) {
	t.Helper()
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range rows {
		hash := fmt.Sprintf("a%011d", row.index)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: listWorkspaceURL, Branch: pm.PMBranch, AuthorName: "Bob", AuthorEmail: row.author, Message: "Sprint " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: listWorkspaceURL, Hash: hash, Branch: pm.PMBranch, Type: kind.typ, State: row.state, StartDate: "2026-02-01", EndDate: "2026-02-14"}); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
	}
}

// TestSprintsPaging_oneStartDate shows each sprint one time when the sprints of two pages have one timestamp and one start date.
func TestSprintsPaging_oneStartDate(t *testing.T) {
	workdir := newListWorkspace(t)
	kind := listKinds[1]
	const count = tuicore.PageSize + 2
	rows := make([]listRow, count)
	for i := range rows {
		rows[i] = listRow{index: (i * 37) % count, state: kind.open, author: "bob@example.com"}
	}
	seedOneTime(t, kind, rows)
	view := kind.newView(workdir)
	state := newListState(view, tuicore.Location{Path: kind.path})
	runList(view, state, view.Activate(state))
	if view.GetItemCount() != tuicore.PageSize {
		t.Fatalf("first page: %d sprints, want %d", view.GetItemCount(), tuicore.PageSize)
	}
	runList(view, state, view.LoadMorePosts())
	seen := map[string]bool{}
	for _, id := range listIDs(view) {
		if seen[id] {
			t.Errorf("sprint %s is listed again", id)
		}
		seen[id] = true
	}
	if len(seen) != count {
		t.Errorf("the two pages hold %d sprints, want %d", len(seen), count)
	}
	if more := view.LoadMorePosts(); more != nil {
		t.Error("after the last page the view loads another page")
	}
}
