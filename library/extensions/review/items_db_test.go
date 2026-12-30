// items_db_test.go - Tests for review item database operations
package review

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestInsertReviewItem(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "ins123456789"
	insertReviewTestCommit(t, repoURL, hash)

	err := InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL),
		Hash:    hash,
		Branch:  reviewTestBranch,
		Type:    "pull-request",
		State:   "open",
	})
	if err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
}

func TestInsertReviewItem_upsert(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "ups123456789"
	insertReviewTestCommit(t, repoURL, hash)

	item := ReviewItem{
		RepoURL: protocol.RepoID(repoURL),
		Hash:    hash,
		Branch:  reviewTestBranch,
		Type:    "pull-request",
		State:   "open",
	}
	if err := InsertReviewItem(item); err != nil {
		t.Fatalf("first InsertReviewItem() error = %v", err)
	}
	item.State = "merged"
	if err := InsertReviewItem(item); err != nil {
		t.Fatalf("second InsertReviewItem() error = %v", err)
	}
	got := queryReviewItem(t, repoURL, hash, reviewTestBranch)
	if got.State != "merged" {
		t.Errorf("State = %v after upsert, want merged", got.State)
	}
}

func TestGetReviewItem_notFound(t *testing.T) {
	setupTestDB(t)
	_, err := GetReviewItem(protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: "nonexistent12"})
	if err == nil {
		t.Error("GetReviewItem() should return error for non-existent item")
	}
}

func TestGetReviewItemByRef_emptyRef(t *testing.T) {
	setupTestDB(t)
	_, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: reviewTestRepoURL}, "")
	if err == nil {
		t.Error("GetReviewItemByRef with empty ref should return error")
	}
}

func TestGetReviewItemByRef_noRepoInRef(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "aabb11cc2233"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	item, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, "#commit:"+hash+"@gitmsg/review")
	if err != nil {
		t.Fatalf("GetReviewItemByRef() error = %v", err)
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

func TestGetReviewItemByRef(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "aabb11223344"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	refStr := repoURL + "#commit:" + hash + "@gitmsg/review"
	item, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if err != nil {
		t.Fatalf("GetReviewItemByRef() error = %v", err)
	}
	if item == nil {
		t.Fatal("GetReviewItemByRef() returned nil")
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

func TestGetReviewItemByRef_noBranch(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "a0be11234560"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request"})

	refStr := repoURL + "#commit:" + hash
	item, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, refStr)
	if err != nil {
		t.Fatalf("GetReviewItemByRef() error = %v", err)
	}
	if item.Hash != hash {
		t.Errorf("Hash = %q, want %q", item.Hash, hash)
	}
}

func TestGetReviewItems_filterByType(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	for i, typ := range []string{"pull-request", "pull-request", "feedback"} {
		hash := []string{"tp1_12345678", "tp2_12345678", "tp3_12345678"}[i]
		insertReviewTestCommit(t, repoURL, hash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: typ, State: "open"})
	}

	items, err := getReviewItems(reviewQuery{Types: []string{"pull-request"}, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 pull-requests, got %d", len(items))
	}
}

func TestGetReviewItems_filterByState(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hashes := []string{"st1_12345678", "st2_12345678"}
	states := []string{"open", "merged"}
	for i := range hashes {
		insertReviewTestCommit(t, repoURL, hashes[i])
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hashes[i], Branch: reviewTestBranch, Type: "pull-request", State: states[i]})
	}

	items, err := getReviewItems(reviewQuery{States: []string{"open"}, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 open item, got %d", len(items))
	}
}

func TestGetReviewItems_filterByRepo(t *testing.T) {
	setupTestDB(t)
	repo1 := "https://github.com/user/repo1"
	repo2 := "https://github.com/user/repo2"
	insertReviewTestCommit(t, repo1, "rp1_12345678")
	insertReviewTestCommit(t, repo2, "rp2_12345678")
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repo1), Hash: "rp1_12345678", Branch: reviewTestBranch, Type: "pull-request"})
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repo2), Hash: "rp2_12345678", Branch: reviewTestBranch, Type: "pull-request"})

	items, err := getReviewItems(reviewQuery{RepoURL: protocol.RepoID(repo1), Branch: reviewTestBranch})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 item for repo1, got %d", len(items))
	}
}

// TestOpenReaders_pullRequestWithNoState asserts that the stack lookup by head, the known branches and the review-request notification read a pull request with no state as open, and a closed one as not open.
func TestOpenReaders_pullRequestWithNoState(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	head := repoURL + "#branch:feature"
	for hash, state := range map[string]string{"ns1_12345678": "", "ns2_12345678": "closed"} {
		insertReviewTestCommit(t, repoURL, hash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: state,
			Reviewers: "alice@test.com", Head: head, Base: repoURL + "#branch:main-" + hash[:3]})
	}
	if got := FindPRByHead(gitmsg.Workspace{}, protocol.RepoID(repoURL), head); len(got) != 1 || got[0].Base != repoURL+"#branch:main-ns1" {
		t.Errorf("FindPRByHead = %+v, want the pull request with no state alone", got)
	}
	if got := LocalKnownBranches(protocol.RepoID(repoURL)); !slices.Contains(got, "main-ns1") || slices.Contains(got, "main-ns2") {
		t.Errorf("LocalKnownBranches = %v, want the base of the pull request with no state and not that of the closed one", got)
	}
	notifs, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "alice@test.com"}, false)
	if err != nil || len(notifs) != 1 || notifs[0].Hash != "ns1_12345678" {
		t.Errorf("review-requested notifications = %+v (%v), want the pull request with no state alone", notifs, err)
	}
}

// TestReviewRequested_filterByReviewer exercises the reviewer filter production reads.
func TestReviewRequested_filterByReviewer(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	insertReviewTestCommit(t, repoURL, "rv1_12345678")
	insertReviewTestCommit(t, repoURL, "rv2_12345678")
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: "rv1_12345678", Branch: reviewTestBranch, Type: "pull-request", State: "open", Reviewers: "alice@test.com"})
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: "rv2_12345678", Branch: reviewTestBranch, Type: "pull-request", State: "open", Reviewers: "bob@test.com"})

	notifs, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "alice@test.com"}, false)
	if err != nil {
		t.Fatalf("getReviewRequestedNotifications() error = %v", err)
	}
	if len(notifs) != 1 {
		t.Fatalf("expected 1 notification for alice, got %d", len(notifs))
	}
	if notifs[0].Hash != "rv1_12345678" {
		t.Errorf("notification hash = %q, want alice's pull request", notifs[0].Hash)
	}
}

func TestGetReviewItems_limit(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	for i := 0; i < 5; i++ {
		hash := []string{"lm1_12345678", "lm2_12345678", "lm3_12345678", "lm4_12345678", "lm5_12345678"}[i]
		insertReviewTestCommit(t, repoURL, hash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request"})
	}

	items, err := getReviewItems(reviewQuery{RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, Limit: 2})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items with limit=2, got %d", len(items))
	}
}

// TestGetReviewItems_cursor pages with the keyset cursor production uses.
func TestGetReviewItems_cursor(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	for i, hash := range []string{"of1_12345678", "of2_12345678", "of3_12345678"} {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
			AuthorName: "Test", AuthorEmail: "test@test.com", Message: "test",
			Timestamp: time.Date(2025, 10, 21+i, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request"})
	}

	first, err := getReviewItems(reviewQuery{RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, Limit: 1})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(first) != 1 || first[0].Hash != "of3_12345678" {
		t.Fatalf("first page = %+v, want the newest item", first)
	}
	next, err := getReviewItems(reviewQuery{
		RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch, Limit: 1,
		Cursor: first[0].Timestamp.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("getReviewItems() error = %v", err)
	}
	if len(next) != 1 || next[0].Hash != "of2_12345678" {
		t.Fatalf("second page = %+v, want the next older item", next)
	}
}

func TestGetPullRequests_result(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "prr_12345678"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	result := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repoURL), reviewTestBranch, nil, "", 10)
	if !result.Success {
		t.Fatalf("GetPullRequests() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Fatalf("expected 1 PR, got %d", len(result.Data))
	}
}

func TestGetPullRequests_withStates(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hashes := []string{"prs1_1234567", "prs2_1234567"}
	states := []string{"open", "merged"}
	for i := range hashes {
		insertReviewTestCommit(t, repoURL, hashes[i])
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hashes[i], Branch: reviewTestBranch, Type: "pull-request", State: states[i]})
	}

	result := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repoURL), reviewTestBranch, []string{"open"}, "", 10)
	if !result.Success {
		t.Fatalf("GetPullRequests() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Errorf("expected 1 open PR, got %d", len(result.Data))
	}
}

func TestGetPullRequests_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() { cache.Reset() })
	res := GetPullRequests(gitmsg.Workspace{}, "", "", nil, "", 10)
	if res.Success {
		t.Error("should fail when cache is not initialized")
	}
}

func TestGetPullRequestsWithForks_noForks(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hash := "nf0_12345678"
	insertReviewTestCommit(t, repoURL, hash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	result := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, reviewTestBranch, nil, "", 10)
	if !result.Success {
		t.Fatalf("GetPullRequestsWithForks() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Errorf("expected 1 PR, got %d", len(result.Data))
	}
}

func TestGetPullRequestsWithForks_withFiltering(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/upstream/repo"
	forkURL := "https://github.com/fork/repo"

	// Workspace PR
	insertReviewTestCommit(t, wsURL, "wf1_12345678")
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: "wf1_12345678", Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: "#branch:main",
	})

	// Fork PR targeting workspace (the base names the workspace by URL)
	insertReviewTestCommit(t, forkURL, "wf2_12345678")
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: "wf2_12345678", Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: wsURL + "#branch:main", Head: "#branch:feature",
	})

	// Fork PR NOT targeting workspace (explicit base ref to different repo)
	insertReviewTestCommit(t, forkURL, "wf3_12345678")
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: "wf3_12345678", Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: "https://github.com/other/repo#branch:main",
	})

	result := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, reviewTestBranch, nil, "", 10)
	if !result.Success {
		t.Fatalf("GetPullRequestsWithForks() failed: %s", result.Error.Message)
	}
	// Should include workspace PR + fork PR targeting workspace, but not the third one
	if len(result.Data) != 2 {
		t.Errorf("expected 2 PRs (ws + fork targeting ws), got %d", len(result.Data))
	}
}

func TestGetPullRequestsWithForks_withStates(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/upstream/stfork"
	forkURL := "https://github.com/fork/stfork"
	insertReviewTestCommit(t, wsURL, "sf1_12345678")
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: "sf1_12345678", Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	insertReviewTestCommit(t, forkURL, "sf2_12345678")
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(forkURL), Hash: "sf2_12345678", Branch: reviewTestBranch, Type: "pull-request", State: "merged", Base: "#branch:main"})

	result := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, reviewTestBranch, []string{"open"}, "", 10)
	if !result.Success {
		t.Fatalf("failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Errorf("expected 1 open PR, got %d", len(result.Data))
	}
}

func TestGetPullRequestsWithForks_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() { cache.Reset() })
	res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: "ws", Forks: []protocol.RepoID{"fork"}}, "", nil, "", 10)
	if res.Success {
		t.Error("should fail when cache is not initialized")
	}
}

func TestGetFeedbackForPR_result(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	prHash := "fbpr_1234567"
	fbHash := "fbfb_1234567"
	insertReviewTestCommit(t, repoURL, prHash)
	insertReviewTestCommit(t, repoURL, fbHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest:      protocol.ResolvedRef{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch},
		ReviewStateField: "approved",
	})

	result := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash})
	if !result.Success {
		t.Fatalf("GetFeedbackForPR() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Errorf("expected 1 feedback, got %d", len(result.Data))
	}
}

func TestGetStateChangeInfo(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	canonHash := "sc0123456789"
	editHash := "sc0234567890"

	// Insert canonical PR
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: canonHash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
		AuthorName: "Author", AuthorEmail: "author@test.com", Message: "Original PR",
		Timestamp: time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: canonHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	// Insert edit that changes state to merged (with merge-base/merge-head)
	mergeContent := "Merged PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="merged"; merge-base="aaa111"; merge-head="bbb222"; edits="#commit:` + canonHash + `@gitmsg/review"; v="0.1.0"`
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: editHash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
		AuthorName: "Merger", AuthorEmail: "merger@test.com", Message: mergeContent,
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: editHash, Branch: reviewTestBranch, Type: "pull-request", State: "merged"})
	cache.InsertVersion(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: editHash}, Branch: reviewTestBranch}, protocol.ResolvedRef{RepoURL: protocol.RepoID(repoURL), Hash: canonHash, Branch: reviewTestBranch}, false)

	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: canonHash}, PRStateMerged)
	if err != nil {
		t.Fatalf("GetStateChangeInfo() error = %v", err)
	}
	if info.AuthorName != "Merger" {
		t.Errorf("AuthorName = %q, want Merger", info.AuthorName)
	}
	if info.MergeBase != "aaa111" {
		t.Errorf("MergeBase = %q, want aaa111", info.MergeBase)
	}
	if info.MergeHead != "bbb222" {
		t.Errorf("MergeHead = %q, want bbb222", info.MergeHead)
	}
}

// TestGetStateChangeInfo_tieTakesTheHigherHash checks that of two edits to one state at the same time, the edit with the higher hash gives the state change.
func TestGetStateChangeInfo_tieTakesTheHigherHash(t *testing.T) {
	setupTestDB(t)
	const canonHash = "5c0000000001"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{{Hash: canonHash, RepoURL: reviewTestRepoURL, Branch: reviewTestBranch, AuthorName: "Author", AuthorEmail: "author@test.com", Message: "Original PR", Timestamp: at.Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: canonHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []struct{ hash, author string }{{"5c1000000001", "Low"}, {"5c9000000001", "High"}} {
		message := "Merged PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="merged"; edits="#commit:` + canonHash + `@gitmsg/review"; v="0.1.0"`
		if err := cache.InsertCommits([]cache.Commit{{Hash: edit.hash, RepoURL: reviewTestRepoURL, Branch: reviewTestBranch, AuthorName: edit.author, AuthorEmail: "merger@test.com", Message: message, Timestamp: at}}); err != nil {
			t.Fatal(err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: reviewTestRepoURL, Hash: edit.hash, Branch: reviewTestBranch, Type: "pull-request", State: "merged"}); err != nil {
			t.Fatal(err)
		}
		if err := cache.InsertVersion(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: edit.hash}, Branch: reviewTestBranch}, protocol.ResolvedRef{RepoURL: reviewTestRepoURL, Hash: canonHash, Branch: reviewTestBranch}, false); err != nil {
			t.Fatal(err)
		}
	}
	// Both edits carry the merge action, so only the time and the hash can order them.
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET action = 'merged' WHERE hash IN ('5c1000000001', '5c9000000001')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: canonHash}, PRStateMerged)
	if err != nil || info.AuthorName != "High" {
		t.Errorf("GetStateChangeInfo() = %+v, %v, want the edit with the higher hash", info, err)
	}
}

func TestGetStateChangeInfo_notFound(t *testing.T) {
	setupTestDB(t)
	_, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: "nonexistent12"}, PRStateMerged)
	if err == nil {
		t.Error("GetStateChangeInfo() should return error when not found")
	}
}

func TestForkPRTargetsWorkspace(t *testing.T) {
	tests := []struct {
		name         string
		base         string
		workspaceURL string
		want         bool
	}{
		{"empty base", "", "https://github.com/ws/repo", false},
		{"a local ref names the fork", "#branch:main", "https://github.com/ws/repo", false},
		{"matches workspace", "https://github.com/ws/repo#branch:main", "https://github.com/ws/repo", true},
		{"different repo", "https://github.com/other/repo#branch:main", "https://github.com/ws/repo", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := ReviewItem{RepoURL: "https://github.com/fork/repo", Base: tt.base}
			if tt.base == "" {
				item.Base = ""
			}
			got := forkPRTargetsWorkspace(gitmsg.Workspace{RepoURL: protocol.RepoID(tt.workspaceURL)}, item)
			if got != tt.want {
				t.Errorf("forkPRTargetsWorkspace() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetReviewItems_sortByTimestamp(t *testing.T) {
	setupTestDB(t)
	repoURL := reviewTestRepoURL
	hashes := []string{"st1a12345678", "st2a12345678"}
	for i, hash := range hashes {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch,
			AuthorName: "Test", AuthorEmail: "test@test.com", Message: "test",
			Timestamp: time.Date(2025, 10, 21+i, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request"})
	}

	items, err := getReviewItems(reviewQuery{RepoURL: protocol.RepoID(repoURL), Branch: reviewTestBranch})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) < 2 {
		t.Fatalf("expected at least 2 items, got %d", len(items))
	}
	if items[0].Timestamp.Before(items[1].Timestamp) {
		t.Error("first item should be newer when sorted desc")
	}
}

func TestGetPullRequestsWithForks_noLimit(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/upstream/nolimit"
	insertReviewTestCommit(t, wsURL, "nl1_12345678")
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: "nl1_12345678", Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	result := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{"https://github.com/fork/nolimit"}}, reviewTestBranch, nil, "", 0)
	if !result.Success {
		t.Fatalf("failed: %s", result.Error.Message)
	}
}

func TestGetFeedbackForPR_queryError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() { cache.Reset() })
	res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: "", Hash: ""})
	if res.Success {
		t.Error("should fail when cache is not initialized")
	}
}

func TestGetReviewItems_viewError(t *testing.T) {
	setupTestDB(t)
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		return nil
	})
	_, err := getReviewItems(reviewQuery{Limit: 10})
	if err == nil {
		t.Error("should fail when view is dropped")
	}
}

func TestGetReviewItems_scanError(t *testing.T) {
	setupTestDB(t)
	// Replace the view with one that returns fewer columns, causing scan to fail
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		db.Exec(`CREATE VIEW review_items_resolved AS SELECT 1 AS repo_url, 2 AS hash, 3 AS branch,
			'a' AS author_name, 'b' AS author_email, 'c' AS resolved_message, 'd' AS timestamp,
			'e' AS type, 'f' AS state, 'g' AS base, 'h' AS head, 'i' AS closes, 'j' AS reviewers,
			'k' AS pull_request_repo_url, 'l' AS pull_request_hash, 'm' AS pull_request_branch,
			'n' AS commit_ref, 'o' AS file, 'p' AS old_line, 'q' AS new_line, 'r' AS old_line_end, 's' AS new_line_end,
			't' AS review_state, 'u' AS suggestion,
			'v' AS edits, 'w' AS is_virtual, 'x' AS is_retracted, 'y' AS has_edits`)
		return nil
	})
	// The query names a comments column the table lacks, so the scan fails.
	_, err := getReviewItems(reviewQuery{Limit: 10})
	if err == nil {
		t.Error("should fail when view has wrong columns")
	}
}

func TestGetPullRequestsWithForks_viewError(t *testing.T) {
	setupTestDB(t)
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		return nil
	})
	res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: "ws", Forks: []protocol.RepoID{"fork"}}, "", nil, "", 10)
	if res.Success {
		t.Error("should fail when view is dropped")
	}
	if res.Error.Code != "QUERY_FAILED" {
		t.Errorf("Error.Code = %q, want QUERY_FAILED", res.Error.Code)
	}
}

func TestGetPullRequestsWithForks_scanError(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/upstream/scan"
	forkURL := "https://github.com/fork/scan"
	// Replace view with one that has wrong column count
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		db.Exec(`CREATE VIEW review_items_resolved AS SELECT 1 AS repo_url, 2 AS hash, 3 AS branch,
			'a' AS author_name, 'b' AS author_email, 'c' AS resolved_message, 'd' AS timestamp,
			'e' AS type, 'f' AS state, 'g' AS base, 'h' AS head, 'i' AS closes, 'j' AS reviewers,
			'k' AS pull_request_repo_url, 'l' AS pull_request_hash, 'm' AS pull_request_branch,
			'n' AS commit_ref, 'o' AS file, 'p' AS old_line, 'q' AS new_line, 'r' AS old_line_end, 's' AS new_line_end,
			't' AS review_state, 'u' AS suggestion,
			'v' AS edits, 0 AS is_virtual, 0 AS is_retracted, 0 AS has_edits, 0 AS is_edit_commit`)
		return nil
	})
	res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, "", nil, "", 10)
	if res.Success {
		t.Error("should fail when view has wrong columns")
	}
}

// TestGetPRVersions_proposal checks that the reader marks an edit of another repository as a proposal with the label proposal and no number, and that current is the newest version of the owner.
func TestGetPRVersions_proposal(t *testing.T) {
	setupTestDB(t)
	const repoURL, forkURL = "https://github.com/test/owner", "https://github.com/test/fork"
	const prHash = "ac0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	message := func(subject, edits string) string {
		return subject + "\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; edits=\"" + edits + "\"; v=\"0.1.0\""
	}
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: prHash, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"", Timestamp: ts},
		{Hash: "bc0011223344", RepoURL: forkURL, Branch: reviewTestBranch, AuthorName: "F", AuthorEmail: "f@test.com", Message: message("Proposed", repoURL+"#commit:"+prHash+"@"+reviewTestBranch), Timestamp: ts.Add(time.Hour)},
		{Hash: "cc0011223344", RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: message("PR 2", "#commit:"+prHash+"@"+reviewTestBranch), Timestamp: ts.Add(2 * time.Hour)},
		{Hash: "dc0011223344", RepoURL: forkURL, Branch: reviewTestBranch, AuthorName: "F", AuthorEmail: "f@test.com", Message: message("Proposed again", repoURL+"#commit:"+prHash+"@"+reviewTestBranch), Timestamp: ts.Add(3 * time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions() error = %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
	res := GetPRVersions(gitmsg.Workspace{RepoURL: repoURL}, repoURL+"#commit:"+prHash+"@"+reviewTestBranch)
	if !res.Success {
		t.Fatalf("GetPRVersions() failed: %s", res.Error.Message)
	}
	got := make([]string, 0, len(res.Data))
	for _, v := range res.Data {
		data, _ := json.Marshal(v)
		got = append(got, fmt.Sprintf("%d %s %v", v.Number, v.Label, strings.Contains(string(data), `"is_proposal":true`)))
	}
	if want := "1 original false, 0 proposal true, 2 current false, 0 proposal true"; strings.Join(got, ", ") != want {
		t.Errorf("GetPRVersions() = %s, want %s", strings.Join(got, ", "), want)
	}
}

func TestGetPRVersions_movedCanonical(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/moved"
	const prHash, editHash = "aa0011223344", "bb0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	pr := "Moved PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\""
	edit := "Moved PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; edits=\"#commit:" + prHash + "@" + reviewTestBranch + "\"; v=\"0.1.0\""
	for _, branch := range []string{reviewTestBranch, "main"} {
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: prHash, RepoURL: repoURL, Branch: branch, AuthorName: "A", AuthorEmail: "a@test.com", Message: pr, Timestamp: ts},
			{Hash: editHash, RepoURL: repoURL, Branch: branch, AuthorName: "B", AuthorEmail: "b@test.com", Message: edit, Timestamp: ts.Add(time.Hour)},
		}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", branch, err)
		}
	}
	for _, item := range []ReviewItem{
		{RepoURL: repoURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"},
		{RepoURL: repoURL, Hash: editHash, Branch: reviewTestBranch, Type: "pull-request", State: "merged"},
	} {
		if err := InsertReviewItem(item); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND branch = ?`, repoURL, reviewTestBranch)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}

	res := GetPRVersions(gitmsg.Workspace{RepoURL: repoURL}, repoURL+"#commit:"+prHash+"@"+reviewTestBranch)
	if !res.Success {
		t.Fatalf("GetPRVersions() failed: %s", res.Error.Message)
	}
	if len(res.Data) != 2 || res.Data[0].CommitHash != prHash || res.Data[1].CommitHash != editHash {
		t.Fatalf("GetPRVersions() = %+v, want the original and one edit", res.Data)
	}
	if res.Data[0].Branch != "main" || res.Data[1].Branch != "main" {
		t.Errorf("version branches = %s, %s, want the live rows under main", res.Data[0].Branch, res.Data[1].Branch)
	}
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: repoURL, Hash: prHash}, PRStateMerged)
	if err != nil || info.AuthorEmail != "b@test.com" {
		t.Errorf("GetStateChangeInfo() = %+v (%v), want the merge by the editor", info, err)
	}
}

// TestGetStateChangeInfo_liveFirst checks that between two merges at one time, the edit on a live row wins over one whose only row is stale.
func TestGetStateChangeInfo_liveFirst(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/live-first"
	const prHash, staleEdit, liveEdit = "ad0011223344", "bd0011223344", "cd0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	merged := "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; edits=\"#commit:" + prHash + "@" + reviewTestBranch + "\"; v=\"0.1.0\""
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: prHash, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: "PR", Timestamp: ts},
		{Hash: staleEdit, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "S", AuthorEmail: "stale@test.com", Message: merged, Timestamp: ts.Add(time.Hour)},
		{Hash: liveEdit, RepoURL: repoURL, Branch: "main", AuthorName: "L", AuthorEmail: "live@test.com", Message: merged, Timestamp: ts.Add(time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, item := range []ReviewItem{
		{RepoURL: repoURL, Hash: staleEdit, Branch: reviewTestBranch, Type: "pull-request", State: "merged"},
		{RepoURL: repoURL, Hash: liveEdit, Branch: "main", Type: "pull-request", State: "merged"},
	} {
		if err := InsertReviewItem(item); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND hash = ?`, repoURL, staleEdit)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: repoURL, Hash: prHash}, PRStateMerged)
	if err != nil || info.AuthorEmail != "live@test.com" {
		t.Errorf("GetStateChangeInfo() = %+v (%v), want the merge on the live row", info, err)
	}
}

// markStale sets stale_since on one cached row.
func markStale(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND hash = ? AND branch = ?`, repoURL, hash, branch)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
}

// insertReviewTestCommitOn caches one commit under the given branch.
func insertReviewTestCommitOn(t *testing.T, repoURL, hash, branch string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch, AuthorName: "Test User", AuthorEmail: "test@test.com",
		Message: "test commit", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

// TestGetPullRequests_excludesStaleCommit pins invariant 1: the pull request list and its count leave out a stale row.
func TestGetPullRequests_excludesStaleCommit(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/stale-pr"
	for _, hash := range []string{"5a1e00000001", "5a1e00000002"} {
		insertReviewTestCommit(t, repoURL, hash)
		if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	markStale(t, repoURL, "5a1e00000002", reviewTestBranch)

	res := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repoURL), reviewTestBranch, nil, "", 0)
	if !res.Success || len(res.Data) != 1 || res.Data[0].ID != "https://github.com/test/stale-pr#commit:5a1e00000001@"+reviewTestBranch {
		t.Errorf("GetPullRequests() = %+v, want the one live pull request", res)
	}
	if count, err := CountPullRequests(protocol.RepoID(repoURL), nil); err != nil || count != 1 {
		t.Errorf("CountPullRequests() = %d, %v, want 1", count, err)
	}
	withForks := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL), Forks: []protocol.RepoID{"https://github.com/fork/stale-pr"}}, reviewTestBranch, nil, "", 0)
	if !withForks.Success || len(withForks.Data) != 1 {
		t.Errorf("GetPullRequestsWithForks() = %+v, want the one live pull request", withForks)
	}
}

// TestGetReviewItemByRef_liveFirst pins invariant 2: a hash lookup opens the live row of a moved pull request, a prefix names it before a stale-only one, and the full hash still finds the stale-only one.
func TestGetReviewItemByRef_liveFirst(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/prefix-pr"
	const moved, gone = "11fe00000001", "11fe00000002"
	for _, row := range []struct{ hash, branch string }{{moved, "feature/x"}, {moved, reviewTestBranch}, {gone, "feature/x"}} {
		insertReviewTestCommitOn(t, repoURL, row.hash, row.branch)
		if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: row.hash, Branch: row.branch, Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	markStale(t, repoURL, moved, "feature/x")
	markStale(t, repoURL, gone, "feature/x")

	if item, err := reviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, repoURL+"#commit:"+"11fe000000", false); err != nil || item.Hash != moved || item.Branch != reviewTestBranch {
		t.Errorf("a prefix of the two = %+v, %v, want the live item before the item with only stale rows", item, err)
	}
	item, err := reviewItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL)}, repoURL+"#commit:"+moved, false)
	if err != nil || item.Branch != reviewTestBranch {
		t.Errorf("findByHash(moved) = %+v, %v, want the live row under %s", item, err, reviewTestBranch)
	}
	item, err = GetReviewItemByRef(gitmsg.Workspace{}, gone)
	if err != nil || item.Branch != "feature/x" {
		t.Errorf("findByHash(gone) = %+v, %v, want the stale row", item, err)
	}
}

// TestReviewState_nullScans pins the schema invariant: a feedback row with a NULL state scans without error in each reader that selects review_items.state.
func TestReviewState_nullScans(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/null-state"
	const prHash, fbHash = "a0115e000001", "a0115e000002"
	insertReviewTestCommit(t, repoURL, prHash)
	insertReviewTestCommit(t, repoURL, fbHash)
	if err := InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch, Type: string(ItemTypePullRequest), State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem(pull request) error = %v", err)
	}
	if err := InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(repoURL), Hash: fbHash, Branch: reviewTestBranch, Type: string(itemTypeFeedback),
		PullRequest:      protocol.ResolvedRef{RepoURL: protocol.RepoID(repoURL), Hash: prHash, Branch: reviewTestBranch},
		ReviewStateField: "approved",
	}); err != nil {
		t.Fatalf("InsertReviewItem(feedback) error = %v", err)
	}
	storedState, err := cache.QueryLocked(func(db *sql.DB) (sql.NullString, error) {
		var state sql.NullString
		err := db.QueryRow(`SELECT state FROM review_items WHERE repo_url = ? AND hash = ? AND branch = ?`, repoURL, fbHash, reviewTestBranch).Scan(&state)
		return state, err
	})
	if err != nil || storedState.Valid {
		t.Fatalf("stored feedback state = %+v, %v, want NULL", storedState, err)
	}
	if item, err := GetReviewItem(protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: fbHash}); err != nil || item.State != "" {
		t.Errorf("GetReviewItem(feedback) = %+v, %v, want a row with an empty state", item, err)
	}
	if _, err := GetReviewItemByRef(gitmsg.Workspace{RepoURL: ""}, "#commit:"+fbHash); err != nil {
		t.Errorf("GetReviewItemByRef(feedback) error = %v", err)
	}
	if items, err := getReviewItems(reviewQuery{RepoURL: protocol.RepoID(repoURL)}); err != nil || len(items) != 2 {
		t.Errorf("getReviewItems() = %d items, %v, want both rows", len(items), err)
	}
	if res := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repoURL), reviewTestBranch, nil, "", 0); !res.Success || len(res.Data) != 1 {
		t.Errorf("GetPullRequests() = %+v, want the pull request", res)
	}
	if count, err := CountPullRequests(protocol.RepoID(repoURL), nil); err != nil || count != 1 {
		t.Errorf("CountPullRequests() = %d, %v, want 1", count, err)
	}
	if res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL), Forks: []protocol.RepoID{"https://github.com/fork/null-state"}}, reviewTestBranch, []string{"open"}, "", 0); !res.Success || len(res.Data) != 1 {
		t.Errorf("GetPullRequestsWithForks() = %+v, want the pull request", res)
	}
	if res := GetFeedbackForPR(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: prHash}); !res.Success || len(res.Data) != 1 {
		t.Errorf("GetFeedbackForPR() = %+v, want the feedback", res)
	}
	if notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(repoURL), Email: "owner@test.com"}, false); err != nil || len(notifs) != 1 {
		t.Errorf("getFeedbackNotifications() = %d, %v, want the feedback", len(notifs), err)
	}
}

// TestGetPullRequests_pagesOfOneTimestamp loads five pull requests of one timestamp in pages of two, with no fork: each pull request is on one page, in the order of one load with no limit.
func TestGetPullRequests_pagesOfOneTimestamp(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/pr-pages"
	for _, hash := range []string{"c00000000000", "a00000000000", "e00000000000", "b00000000000", "d00000000000"} {
		insertReviewTestCommit(t, repoURL, hash)
		InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	}
	ws := gitmsg.Workspace{RepoURL: repoURL}
	pulls := func(list []PullRequest) ([]string, []string) {
		ids, cursors := make([]string, 0, len(list)), make([]string, 0, len(list))
		for _, pr := range list {
			ids, cursors = append(ids, pr.ID), append(cursors, cache.PageCursor(pr.Timestamp, protocol.RefHash(pr.ID)))
		}
		return ids, cursors
	}
	for name, load := range map[string]func(string, int) ([]string, []string){
		"GetPullRequests": func(cursor string, limit int) ([]string, []string) {
			return pulls(GetPullRequests(gitmsg.Workspace{}, repoURL, "", []string{"open"}, cursor, limit).Data)
		},
		"GetPullRequestsWithForks": func(cursor string, limit int) ([]string, []string) {
			return pulls(GetPullRequestsWithForks(ws, "", []string{"open"}, cursor, limit).Data)
		},
	} {
		all, paged := testutil.Pages(load)
		if len(strings.Fields(all)) != 5 || paged != all || protocol.RefHash(strings.Fields(all)[0]) != "e00000000000" {
			t.Errorf("%s: pages %q, want the one load %q of five pull requests, the highest hash first", name, paged, all)
		}
	}
}
