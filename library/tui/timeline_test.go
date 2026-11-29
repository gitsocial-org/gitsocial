// timeline_test.go - The timeline refresh of the model marks the unpushed head of a pull request
package tui

import (
	"database/sql"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// TestRefreshTimeline_marksTheUnpushedHead refreshes the timeline with a followed pull request whose head moved: the post of the refresh has the unpushed head badge.
func TestRefreshTimeline_marksTheUnpushedHead(t *testing.T) {
	testutil.OpenTempCache(t, "")
	root := t.TempDir()
	const repo, hash = "https://forge.example/other/app", "c0ffee123456"
	message := "Add the widget\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:feature\"; head-tip=\"aaaaaaaaaaaa\"; v=\"0.1.0\""
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: message, Timestamp: time.Now().UTC().Add(-time.Hour)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
		State: "open", Base: "#branch:main", Head: "#branch:feature", HeadTip: "aaaaaaaaaaaa"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feature', 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, repo)
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	if err := cache.InsertList(cache.CachedList{ID: "following", Name: "Following", Workdir: root,
		Repositories: []cache.ListRepository{{ListID: "following", RepoURL: repo, Branch: "*"}}}); err != nil {
		t.Fatalf("InsertList: %v", err)
	}
	m := Model{workdir: root, host: NewHost(&tuicore.State{Workdir: root, GitRoot: root})}
	batch, ok := m.refreshTimeline()().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("refreshTimeline() gives %T, want a batch", batch)
	}
	msg, ok := batch[0]().(tuisocial.TimelineLoadedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("page of the timeline = %+v, want the posts", msg)
	}
	prID := protocol.CreateRef(protocol.RefTypeCommit, hash, repo, "gitmsg/review")
	for _, post := range msg.Posts {
		if post.ID == prID {
			if post.Display.Badge == "" {
				t.Error("the pull request has no badge, want the unpushed head")
			}
			return
		}
	}
	t.Errorf("posts of the timeline = %d, want the pull request %s", len(msg.Posts), prID)
}
