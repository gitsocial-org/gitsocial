// recount_test.go - Tests that the full recount of the counts is all or nothing
package social

import (
	"database/sql"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const recountTestRepo = "https://example.invalid/recount/repo"

// recountExec runs one statement on the cache of the test.
func recountExec(t *testing.T, statement string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(statement); return err }); err != nil {
		t.Fatal(err)
	}
}

// recountPost stores a post with the given count of comments and returns the key of the post.
func recountPost(t *testing.T, post string, comments []string, at time.Time) protocol.CommitKey {
	t.Helper()
	rows := make([]cache.Commit, 0, 1+len(comments))
	rows = append(rows, cache.Commit{Hash: post, Message: "Post"})
	for _, hash := range comments {
		rows = append(rows, cache.Commit{Hash: hash, Message: "Comment"})
	}
	for i := range rows {
		rows[i].RepoURL, rows[i].Branch, rows[i].Timestamp = recountTestRepo, "gitmsg/social", at.Add(time.Duration(i)*time.Minute)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatal(err)
	}
	for _, hash := range comments {
		if err := InsertSocialItem(recountComment(hash, post)); err != nil {
			t.Fatal(err)
		}
	}
	return protocol.CommitKey{RepoURL: recountTestRepo, Hash: post}
}

// recountComment returns the social item of a comment on a post.
func recountComment(hash, post string) SocialItem {
	return SocialItem{RepoURL: recountTestRepo, Hash: hash, Branch: "gitmsg/social", Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: recountTestRepo, Valid: true}, OriginalHash: post, OriginalBranch: "gitmsg/social"}
}

// recountComments returns the comment count of a post that the real reader gives.
func recountComments(t *testing.T, post protocol.CommitKey) int {
	t.Helper()
	counts, err := RefreshInteractionCounts(post)
	if err != nil {
		t.Fatal(err)
	}
	return counts.Comments
}

func TestRecountAllInteractions_noEmptyRead(t *testing.T) {
	setupTestDB(t)
	post := recountPost(t, "aaaaaaaaaaaa", []string{"bbbbbbbbbbbb", "cccccccccccc"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	// A trigger that reads a slow view makes the insert of the recount take some 100 ms, so the reader reads during it.
	recountExec(t, `CREATE VIEW test_slow AS WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 400000) SELECT COUNT(*) AS c FROM n`)
	recountExec(t, `CREATE TRIGGER test_wait BEFORE INSERT ON social_interactions BEGIN SELECT c FROM test_slow; END`)
	var reads, wrong atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			counts, err := RefreshInteractionCounts(post)
			reads.Add(1)
			if err != nil || counts.Comments != 2 {
				wrong.Add(1)
			}
		}
	}()
	for reads.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	err := RecountAllInteractions()
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatalf("RecountAllInteractions() error = %v", err)
	}
	if wrong.Load() != 0 {
		t.Errorf("%d of %d reads during the recount did not give 2 comments", wrong.Load(), reads.Load())
	}
}

func TestRecountAllInteractions_failureKeepsTheCounts(t *testing.T) {
	setupTestDB(t)
	post := recountPost(t, "aaaaaaaaaaaa", []string{"bbbbbbbbbbbb", "cccccccccccc"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	recountExec(t, `CREATE TRIGGER test_fail BEFORE INSERT ON social_interactions BEGIN SELECT RAISE(ABORT, 'test: the insert fails'); END`)
	err := RecountAllInteractions()
	if err == nil {
		t.Error("RecountAllInteractions() error = nil, want the error of the insert")
	}
	if got := recountComments(t, post); got != 2 {
		t.Errorf("comments after the failed recount = %d, want the 2 of before", got)
	}
}

func TestRecountAllInteractions_incrementalDuringIt(t *testing.T) {
	setupTestDB(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	recountPost(t, "aaaaaaaaaaaa", []string{"bbbbbbbbbbbb", "cccccccccccc"}, at)
	second := recountPost(t, "dddddddddddd", []string{"eeeeeeeeeeee"}, at.Add(time.Hour))
	// The incremental writer recounts the first post again and again while the full recounts run.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = InsertSocialItem(recountComment("bbbbbbbbbbbb", "aaaaaaaaaaaa")) // a failed write shows in the counts below
		}
	}()
	var failure string
	for pass := 0; pass < 500 && failure == ""; pass++ {
		if err := RecountAllInteractions(); err != nil {
			failure = "recount " + err.Error()
		} else if counts, err := RefreshInteractionCounts(second); err != nil || counts.Comments != 1 {
			failure = "the second post lost its count"
		}
	}
	close(stop)
	wg.Wait()
	if failure != "" {
		t.Errorf("a full recount during an incremental write: %s", failure)
	}
}
