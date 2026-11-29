// typed_keys_test.go - tests that the readers of one item find it by its commit key.
package client

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// itemReaders returns the five item readers and cache.GetCommit, each with its content branch, a message, a read that gives the branch of the row it found, and an insert of the item row under a second branch.
func itemReaders() []struct {
	name, branch, message string
	read                  func(key protocol.CommitKey) (string, error)
	second                func(row cache.RowKey) error
} {
	return []struct {
		name, branch, message string
		read                  func(key protocol.CommitKey) (string, error)
		second                func(row cache.RowKey) error
	}{
		{"pm", pm.PMBranch, "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`,
			func(key protocol.CommitKey) (string, error) {
				it, err := pm.GetPMItem(key)
				if err != nil {
					return "", err
				}
				return it.Branch, nil
			},
			func(row cache.RowKey) error {
				return pm.InsertPMItem(pm.PMItem{RepoURL: row.RepoURL, Hash: row.Hash, Branch: row.Branch, Type: "issue", State: "open"})
			}},
		{"review", review.ReviewBranch, "PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`,
			func(key protocol.CommitKey) (string, error) {
				it, err := review.GetReviewItem(key)
				if err != nil {
					return "", err
				}
				return it.Branch, nil
			},
			func(row cache.RowKey) error {
				return review.InsertReviewItem(review.ReviewItem{RepoURL: row.RepoURL, Hash: row.Hash, Branch: row.Branch, Type: "pull-request"})
			}},
		{"release", release.ReleaseBranch, "Release\n\n" + `GitMsg: ext="release"; tag="v1.0.0"; v="0.1.0"`,
			func(key protocol.CommitKey) (string, error) {
				it, err := release.GetReleaseItem(key)
				if err != nil {
					return "", err
				}
				return it.Branch, nil
			},
			func(row cache.RowKey) error {
				return release.InsertReleaseItem(release.ReleaseItem{RepoURL: row.RepoURL, Hash: row.Hash, Branch: row.Branch, Tag: "v1.0.0"})
			}},
		{"memo", memo.MemoBranch, "Memo\n\n" + `GitMsg: ext="memo"; v="0.1.0"`,
			func(key protocol.CommitKey) (string, error) {
				it, err := memo.GetMemoItem(key)
				if err != nil {
					return "", err
				}
				return it.Branch, nil
			},
			func(row cache.RowKey) error {
				return memo.InsertMemoItem(memo.MemoItem{RepoURL: row.RepoURL, Hash: row.Hash, Branch: row.Branch})
			}},
		{"social", "gitmsg/social", "Post",
			func(key protocol.CommitKey) (string, error) {
				it, err := social.GetSocialItem(gitmsg.Workspace{RepoURL: key.RepoURL}, key)
				if err != nil {
					return "", err
				}
				return it.Branch, nil
			},
			func(row cache.RowKey) error {
				return social.InsertSocialItem(social.SocialItem{RepoURL: row.RepoURL, Hash: row.Hash, Branch: row.Branch, Type: "post"})
			}},
		{"commit", "gitmsg/social", "Post",
			func(key protocol.CommitKey) (string, error) {
				c, err := cache.GetCommit(key)
				return c.Branch, err
			},
			func(cache.RowKey) error { return nil }},
	}
}

// TestItemReaders_referenceWithAnotherBranch checks that each item reader finds an item by its repository and hash, whatever branch the reference names: the live row first, also when the stale row sorts first by branch, and a stale row when the commit has no other.
func TestItemReaders_referenceWithAnotherBranch(t *testing.T) {
	const repo = "https://example.com/keys/items"
	for _, r := range itemReaders() {
		t.Run(r.name, func(t *testing.T) {
			testutil.OpenTempCache(t, "")
			live := protocol.CommitKey{RepoURL: repo, Hash: "a1b2c3d4e5f6"}
			onlyStale := protocol.CommitKey{RepoURL: repo, Hash: "b1b2c3d4e5f6"}
			gc := git.Commit{Hash: live.Hash, Author: "Bob", Email: "bob@x.com", Message: r.message, Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}
			if _, err := fetch.ProcessCommits("", []git.Commit{gc}, repo, r.branch, processors()); err != nil {
				t.Fatalf("ProcessCommits() error = %v", err)
			}
			for _, key := range []protocol.CommitKey{live, onlyStale} {
				row := cache.RowKey{CommitKey: key, Branch: "aaa"}
				if err := cache.InsertCommits([]cache.Commit{{Hash: key.Hash, RepoURL: repo, Branch: row.Branch, AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: r.message, Timestamp: gc.Timestamp}}); err != nil {
					t.Fatalf("InsertCommits() error = %v", err)
				}
				if err := r.second(row); err != nil {
					t.Fatalf("insert the item row under aaa: %v", err)
				}
			}
			if _, err := cache.MarkCommitsStale(repo, "aaa", map[string]bool{}); err != nil {
				t.Fatalf("MarkCommitsStale() error = %v", err)
			}
			if got, err := r.read(live); err != nil || got != r.branch {
				t.Errorf("read of a commit with a live row under %s and a stale row under aaa = %q, %v; want the live row", r.branch, got, err)
			}
			if got, err := r.read(onlyStale); err != nil || got != "aaa" {
				t.Errorf("read of a commit with only a stale row = %q, %v; want the stale row aaa", got, err)
			}
		})
	}
}
