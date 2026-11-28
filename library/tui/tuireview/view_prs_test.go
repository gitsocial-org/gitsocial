// view_prs_test.go - The pull request list reports a failed load and pages over fork rows that are not for the workspace
package tuireview

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMain initializes the bubblezone global manager the card list requires.
func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// TestPRsLoadFailureSurfaces checks that a failed pull request load reaches the status bar.
func TestPRsLoadFailureSurfaces(t *testing.T) {
	view := newPRsView(t.TempDir())
	state := &tuicore.State{}
	view.Update(prsLoadedMsg{err: errors.New("get pull requests: cache closed")}, state)
	if state.Message != "get pull requests: cache closed" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
	if !view.loaded || view.pag.Loading {
		t.Errorf("loaded = %v, pagination loading = %v, want a finished load", view.loaded, view.pag.Loading)
	}
}

// TestPRsPaging_overRowsNotForTheWorkspace fills the first page and keeps the next page when newer fork pull requests are not for the workspace.
func TestPRsPaging_overRowsNotForTheWorkspace(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	const fork = "https://forge.example/fork/app"
	if err := gitmsg.AddFork(workspace, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	ws := gitmsg.ResolveRepoURL(workspace)
	insert := func(hash, base string, n int) {
		when := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "pull request " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
			State: cache.ToNullString("open"), Base: cache.ToNullString(base), Head: cache.ToNullString("#branch:feature")}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	for i := 0; i <= tuicore.PageSize; i++ {
		insert(fmt.Sprintf("a%011d", i), ws+"#branch:main", i)
	}
	for i := 0; i < 5; i++ {
		insert(fmt.Sprintf("d%011d", i), "https://forge.example/other/app#branch:main", 1000+i)
	}
	view := newPRsView(workspace)
	first, ok := view.loadPRs()().(prsLoadedMsg)
	if !ok || first.err != nil || len(first.prs) != tuicore.PageSize || !first.hasMore || first.total != tuicore.PageSize+1 {
		t.Fatalf("first page: %d pull requests, more %v, total %d, error %v; want %d, true, %d", len(first.prs), first.hasMore, first.total, first.err, tuicore.PageSize, tuicore.PageSize+1)
	}
	view.Update(first, &tuicore.State{})
	next, ok := view.loadMorePRs()().(prsLoadedMsg)
	if !ok || next.err != nil || len(next.prs) != 1 || next.hasMore {
		t.Errorf("next page: %d pull requests, more %v, error %v; want 1 and no more", len(next.prs), next.hasMore, next.err)
	}
}
