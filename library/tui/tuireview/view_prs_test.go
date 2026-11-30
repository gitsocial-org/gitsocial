// view_prs_test.go - The pull request list reports a failed load, pages over fork rows that are not for the workspace and renders with no git
package tuireview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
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
	ws := gitmsg.ReadWorkspace(workspace).RepoURL
	insert := func(hash, base string, n int) {
		when := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "pull request " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
			State: "open", Base: base, Head: "#branch:feature"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	for i := 0; i <= tuicore.PageSize; i++ {
		insert(fmt.Sprintf("a%011d", i), string(ws+"#branch:main"), i)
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

// TestPRsCards_renderRunsNoGit loads a fork pull request whose head moved and renders its card: the load finds the unpushed head, and the render starts no git process.
func TestPRsCards_renderRunsNoGit(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	const fork = "https://forge.example/fork/app"
	if err := gitmsg.AddFork(workspace, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	const hash = "c0ffee123456"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "pull request", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
		State: "open", Base: string(gitmsg.ReadWorkspace(workspace).RepoURL + "#branch:main"), Head: "#branch:feature", HeadTip: "aaaaaaaaaaaa"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feature', 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, fork)
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	view := newPRsView(workspace)
	view.Update(view.loadPRs()(), &tuicore.State{})
	var calls atomic.Int32
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls.Add(1)
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	items := view.cardList.Items()
	if len(items) != 1 {
		t.Fatalf("cards = %d, want 1", len(items))
	}
	parts := prCardRenderer(items[0].(tuicore.Item).Data, nil).Header.Subtitle
	subtitle := make([]string, 0, len(parts))
	for _, p := range parts {
		subtitle = append(subtitle, p.Text)
	}
	view.cardList.View()
	if n := calls.Load(); n != 0 {
		t.Errorf("git processes of a render = %d, want 0", n)
	}
	if !strings.Contains(strings.Join(subtitle, " "), "⚠ unpushed head") {
		t.Errorf("subtitle = %q, want the unpushed head", subtitle)
	}
}

// TestPRsView_valueOfTheLoad checks that the list takes the user from the load and marks the unpushed head on the next page too; a key and a render before the load do nothing.
func TestPRsView_valueOfTheLoad(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	const fork = "https://forge.example/fork/app"
	if err := gitmsg.AddFork(workspace, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	base := gitmsg.ReadWorkspace(workspace).RepoURL + "#branch:main"
	for i := 0; i <= tuicore.PageSize; i++ {
		hash, email := fmt.Sprintf("a%011d", i), "bob@example.com"
		if i == tuicore.PageSize {
			email = "form-test@example.com"
		}
		when := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Author", AuthorEmail: email, Message: "pull request " + hash, Timestamp: when}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
			State: "open", Base: string(base), Head: "#branch:feature", HeadTip: "aaaaaaaaaaaa"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feature', 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, fork)
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	view := newPRsView(workspace)
	view.SetSize(100, 40)
	_ = view.Render(state)
	if cmd := view.Update(tea.KeyPressMsg{Code: 'm', Text: "m"}, state); cmd != nil || len(view.cardList.Items()) != 0 {
		t.Fatalf("the filter key before the load gives a command %v and %d cards, want none", cmd != nil, len(view.cardList.Items()))
	}
	view.Update(view.loadPRs()(), state)
	if items := view.cardList.Items(); len(items) != 1 || items[0].(tuicore.Item).Data.(prItemData).PR.Author.Email != "form-test@example.com" {
		t.Errorf("own pull requests of the first page = %d cards, want the one of the user of the load", len(items))
	}
	view.Update(tea.KeyPressMsg{Code: 'm', Text: "m"}, state)
	view.Update(view.loadMorePRs()(), state)
	items := view.cardList.Items()
	if len(items) != tuicore.PageSize+1 {
		t.Fatalf("cards after the next page = %d, want %d", len(items), tuicore.PageSize+1)
	}
	for i, item := range items {
		if !item.(tuicore.Item).Data.(prItemData).HeadUnpushed {
			t.Errorf("card %d has no unpushed head mark, want the mark of the load", i)
		}
	}
}

// TestPRsLoad_seesANewFork checks that a fork registered after the view starts, as from a second terminal, has its pull request in the next load.
func TestPRsLoad_seesANewFork(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	const fork, hash = "https://forge.example/late/app", "fa11ed123456"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "pull request", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
		State: "open", Base: "https://forge.example/team/app#branch:main", Head: "#branch:feature"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	view := newPRsView(workspace)
	first, ok := view.loadPRs()().(prsLoadedMsg)
	if !ok || first.err != nil || len(first.prs) != 0 {
		t.Fatalf("load before the fork = %d pull requests, error %v; want none", len(first.prs), first.err)
	}
	view.Update(first, &tuicore.State{})
	if err := gitmsg.AddFork(workspace, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	next, ok := view.loadPRs()().(prsLoadedMsg)
	if !ok || next.err != nil || len(next.prs) != 1 || !slices.Equal(next.ws.Forks, []protocol.RepoID{fork}) {
		t.Errorf("load after the fork = %d pull requests, forks %v, error %v; want the pull request of the new fork", len(next.prs), next.ws.Forks, next.err)
	}
}
