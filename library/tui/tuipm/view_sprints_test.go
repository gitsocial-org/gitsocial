// view_sprints_test.go - Tests for the pages of the sprint list
package tuipm

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSprintsPaging_oneStartDate shows each sprint one time when the sprints of two pages have one timestamp and one start date.
func TestSprintsPaging_oneStartDate(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	const workspaceURL = "https://example.com/team/app"
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", workspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	const count = tuicore.PageSize + 2
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < count; i++ {
		hash := fmt.Sprintf("a%011d", (i*37)%count)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: workspaceURL, Branch: pm.PMBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Sprint " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: workspaceURL, Hash: hash, Branch: pm.PMBranch, Type: "sprint", State: "planned", StartDate: "2026-02-01", EndDate: "2026-02-14"}); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
	}
	view := newSprintsView(workdir)
	view.branch = pm.PMBranch
	first, ok := view.loadSprints()().(sprintsLoadedMsg)
	if !ok || first.Err != nil || len(first.Sprints) != tuicore.PageSize || !first.HasMore {
		t.Fatalf("first page: %d sprints, more %v, error %v; want %d and more", len(first.Sprints), first.HasMore, first.Err, tuicore.PageSize)
	}
	view.Update(first, &tuicore.State{})
	next, ok := view.loadMoreSprints()().(sprintsLoadedMsg)
	if !ok || next.Err != nil || next.HasMore {
		t.Fatalf("next page: more %v, error %v; want no more", next.HasMore, next.Err)
	}
	view.Update(next, &tuicore.State{})
	seen := map[string]bool{}
	for _, sprint := range view.allSprints {
		if seen[sprint.ID] {
			t.Errorf("sprint %s is listed again", sprint.ID)
		}
		seen[sprint.ID] = true
	}
	if len(seen) != count {
		t.Errorf("the two pages hold %d sprints, want %d", len(seen), count)
	}
}
