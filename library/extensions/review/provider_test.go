// provider_test.go - Tests for review notification provider
package review

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestGetForkPRNotifications_noForks(t *testing.T) {
	setupTestDB(t)
	notifs, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: reviewTestRepoURL, Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("getForkPRNotifications() error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 notifications, got %d", len(notifs))
	}
}

func TestGetForkPRNotifications_withForks(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/provider"
	forkURL := "https://github.com/fork/provider"

	hash := "fpn_012345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(forkURL), Branch: reviewTestBranch,
		AuthorName: "Forker", AuthorEmail: "forker@test.com", Message: "Fork PR",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: wsURL + "#branch:main",
	})

	notifs, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}, Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("getForkPRNotifications() error = %v", err)
	}
	if len(notifs) != 1 {
		t.Errorf("expected 1 notification, got %d", len(notifs))
	}
	if len(notifs) > 0 && notifs[0].Type != "fork-pr" {
		t.Errorf("Type = %q, want fork-pr", notifs[0].Type)
	}
}

func TestGetForkPRNotifications_excludeOwnPRs(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/excl"
	forkURL := "https://github.com/fork/excl"

	hash := "fpn_112345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(forkURL), Branch: reviewTestBranch,
		AuthorName: "Me", AuthorEmail: "me@test.com", Message: "My PR",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: wsURL + "#branch:main",
	})

	notifs, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}, Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 (own PRs excluded), got %d", len(notifs))
	}
}

func TestGetForkPRNotifications_unreadOnly(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/unread"
	forkURL := "https://github.com/fork/unread"

	hash := "fpn_212345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(forkURL), Branch: reviewTestBranch,
		AuthorName: "Forker", AuthorEmail: "forker@test.com", Message: "PR",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: wsURL + "#branch:main",
	})

	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, protocol.RepoID(forkURL), hash); err != nil {
		t.Fatalf("MarkAsRead() error = %v", err)
	}

	notifs, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}, Email: "me@test.com"}, true)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 unread notifications, got %d", len(notifs))
	}
}

func TestGetFeedbackNotifications(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fbnotif"

	prHash := "fbn_012345678"
	fbHash := "fbn_112345678"
	insertReviewTestCommit(t, wsURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
		ReviewState: "approved",
	})

	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 1 {
		t.Errorf("expected 1 notification, got %d", len(notifs))
	}
	if len(notifs) > 0 && notifs[0].Type != "approved" {
		t.Errorf("Type = %q, want approved", notifs[0].Type)
	}
}

func TestGetFeedbackNotifications_changesRequested(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fbcr"
	prHash := "fbc_012345678"
	fbHash := "fbc_112345678"
	insertReviewTestCommit(t, wsURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Changes",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
		ReviewState: "changes-requested",
	})

	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) > 0 && notifs[0].Type != "changes-requested" {
		t.Errorf("Type = %q, want changes-requested", notifs[0].Type)
	}
}

func TestGetFeedbackNotifications_plainFeedback(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fbplain"
	prHash := "fbp_012345678"
	fbHash := "fbp_112345678"
	insertReviewTestCommit(t, wsURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Comment",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
	})

	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) > 0 && notifs[0].Type != "feedback" {
		t.Errorf("Type = %q, want feedback", notifs[0].Type)
	}
}

func TestGetFeedbackNotifications_unreadCount(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/cntfb"
	prHash := "cuf_012345678"
	fbHash := "cuf_112345678"
	insertReviewTestCommit(t, wsURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
	})

	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Email: "me@test.com"}, true)
	if err != nil {
		t.Fatalf("getFeedbackNotifications() error = %v", err)
	}
	if len(notifs) != 1 {
		t.Errorf("count = %d, want 1", len(notifs))
	}
}

func TestGetFeedbackNotifications_unreadCountEmpty(t *testing.T) {
	setupTestDB(t)
	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: reviewTestRepoURL, Email: "me@test.com"}, true)
	if err != nil {
		t.Fatalf("getFeedbackNotifications() error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("count = %d, want 0", len(notifs))
	}
}

func TestGetNotifications_emptyWorkspace(t *testing.T) {
	setupTestDB(t)
	dir := t.TempDir()
	p := &reviewNotificationProvider{}
	notifs, err := p.GetNotifications(gitmsg.ReadWorkspace(dir), notifications.Filter{})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 notifications for empty workspace, got %d", len(notifs))
	}
}

func TestProviderNotifications(t *testing.T) {
	t.Parallel()

	t.Run("GetNotifications_withLimit", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"remote", "set-url", "origin", "https://github.com/test/provider-limit-empty.git"})
		p := &reviewNotificationProvider{}
		_, err := p.GetNotifications(gitmsg.ReadWorkspace(dir), notifications.Filter{Limit: 5})
		if err != nil {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("GetUnreadCount", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		git.ExecGit(dir, []string{"remote", "set-url", "origin", "https://github.com/test/provider-unread-empty.git"})
		git.ExecGit(dir, []string{"config", "user.email", "provider-unread-empty@test.com"})
		p := &reviewNotificationProvider{}
		count, err := unreadOf(p, dir)
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if count != 0 {
			t.Errorf("count = %d, want 0 (no data)", count)
		}
	})

	t.Run("GetNotifications_limitTruncation", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		wsURL := ownRepoURL(t, dir, "provider-limit")
		prHash := "d0a012345678"
		insertReviewTestCommit(t, wsURL, prHash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

		for i, hash := range []string{"d0b012345678", "d0c012345678", "d0d012345678"} {
			if err := cache.InsertCommits([]cache.Commit{{
				Hash: hash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
				AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
				Timestamp: time.Date(2025, 10, 22, 12+i, 0, 0, 0, time.UTC),
			}}); err != nil {
				t.Fatal(err)
			}
			InsertReviewItem(ReviewItem{
				RepoURL: protocol.RepoID(wsURL), Hash: hash, Branch: reviewTestBranch, Type: "feedback",
				PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
			})
		}

		p := &reviewNotificationProvider{}
		notifs, err := p.GetNotifications(gitmsg.ReadWorkspace(dir), notifications.Filter{Limit: 1})
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if len(notifs) != 1 {
			t.Errorf("expected 1 notification with limit=1, got %d", len(notifs))
		}
	})

	t.Run("GetNotifications_withData", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		wsURL := ownRepoURL(t, dir, "provider-data")
		prHash := "e0a012345678"
		fbHash := "e0b012345678"
		insertReviewTestCommit(t, wsURL, prHash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

		if err := cache.InsertCommits([]cache.Commit{{
			Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
			AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
			Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
			PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
		})

		p := &reviewNotificationProvider{}
		notifs, err := p.GetNotifications(gitmsg.ReadWorkspace(dir), notifications.Filter{})
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if len(notifs) < 1 {
			t.Errorf("expected at least 1 notification, got %d", len(notifs))
		}
	})

	t.Run("GetUnreadCount_withData", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		wsURL := ownRepoURL(t, dir, "provider-unread")
		prHash := "e1a012345678"
		fbHash := "e1b012345678"
		insertReviewTestCommit(t, wsURL, prHash)
		InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

		if err := cache.InsertCommits([]cache.Commit{{
			Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
			AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
			Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertReviewItem(ReviewItem{
			RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
			PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
		})

		p := &reviewNotificationProvider{}
		count, err := unreadOf(p, dir)
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if count < 1 {
			t.Errorf("expected at least 1 unread, got %d", count)
		}
	})
}

// ownRepoURL points the origin of a test workspace at a repository URL of its own, so no parallel test writes the rows it reads.
func ownRepoURL(t *testing.T, dir, name string) string {
	t.Helper()
	url := "https://github.com/test/" + name
	if _, err := git.ExecGit(dir, []string{"remote", "set-url", "origin", url}); err != nil {
		t.Fatalf("set origin: %v", err)
	}
	return url
}

// checkItemActors fails for each notification whose item does not have the actor of the notification.
func checkItemActors(t *testing.T, notifs []notifications.Notification) {
	t.Helper()
	for _, n := range notifs {
		if item, ok := n.Item.(ReviewNotification); !ok || item.Actor != n.Actor {
			t.Errorf("the item of %s has the actor of %+v, want %+v", n.Type, n.Item, n.Actor)
		}
	}
}

// countPRReady returns the pr-ready notifications the upstream sees.
func countPRReady(t *testing.T, upstream string) int {
	t.Helper()
	p := &reviewNotificationProvider{}
	notifs, err := p.GetNotifications(gitmsg.ReadWorkspace(upstream), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications: %v", err)
	}
	checkItemActors(t, notifs)
	count := 0
	for _, n := range notifs {
		if n.Type == "pr-ready" {
			count++
		}
	}
	return count
}

// TestDraftReady_oncePerTransition drives a fork draft PR through the write path.
func TestDraftReady_oncePerTransition(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{
		Base:  upstreamURL + "#branch:main",
		Head:  "feature",
		Draft: true,
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	if got := countPRReady(t, alice); got != 0 {
		t.Fatalf("a draft pull request should not be ready, got %d pr-ready", got)
	}

	if res := MarkReady(gitmsg.ReadWorkspace(bob), created.Data.ID); !res.Success {
		t.Fatalf("MarkReady: %s", res.Error.Message)
	}
	if got := countPRReady(t, alice); got != 1 {
		t.Fatalf("after MarkReady: got %d pr-ready, want 1", got)
	}

	subject := "Fix the bug, again"
	if res := UpdatePR(gitmsg.ReadWorkspace(bob), created.Data.ID, UpdatePROptions{Subject: &subject}); !res.Success {
		t.Fatalf("UpdatePR subject: %s", res.Error.Message)
	}
	if got := countPRReady(t, alice); got != 1 {
		t.Fatalf("after a subject edit: got %d pr-ready, want 1", got)
	}

	if res := ConvertToDraft(gitmsg.ReadWorkspace(bob), created.Data.ID); !res.Success {
		t.Fatalf("ConvertToDraft: %s", res.Error.Message)
	}
	if res := MarkReady(gitmsg.ReadWorkspace(bob), created.Data.ID); !res.Success {
		t.Fatalf("second MarkReady: %s", res.Error.Message)
	}
	if got := countPRReady(t, alice); got != 2 {
		t.Fatalf("after a second transition: got %d pr-ready, want 2", got)
	}
}

func TestGetUnreadCount_emptyWorkspace(t *testing.T) {
	setupTestDB(t)
	dir := t.TempDir()
	p := &reviewNotificationProvider{}
	count, err := unreadOf(p, dir)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0", count)
	}
}

func TestCountUnreadForkPRs_withForks(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/cunread"
	forkURL := "https://github.com/fork/cunread"

	hash := "f00a12345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(forkURL), Branch: reviewTestBranch,
		AuthorName: "Forker", AuthorEmail: "forker@test.com", Message: "PR",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Base: wsURL + "#branch:main",
	})

	unread, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}, Email: "me@test.com"}, true)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(unread) != 1 {
		t.Errorf("count = %d, want 1", len(unread))
	}
}

func TestGetForkPRNotifications_notTargetingWorkspace(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/notarget"
	forkURL := "https://github.com/fork/notarget"

	hash := "f1a012345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(forkURL), Branch: reviewTestBranch,
		AuthorName: "Forker", AuthorEmail: "forker@test.com", Message: "Fork PR",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(forkURL), Hash: hash, Branch: reviewTestBranch, Type: "pull-request",
		State: "open",
		Base:  "https://github.com/other/repo#branch:main",
	})

	notifs, err := getForkPRNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}, Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("getForkPRNotifications() error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 notifications (PR not targeting workspace), got %d", len(notifs))
	}
}

func TestGetNotifications_errorPaths(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	gitmsg.AddFork(dir, "https://github.com/fork/errpath")

	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		return nil
	})

	p := &reviewNotificationProvider{}
	notifs, err := p.GetNotifications(gitmsg.ReadWorkspace(dir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications should not error: %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 notifications when views are broken, got %d", len(notifs))
	}
}

func TestGetUnreadCount_errorPaths(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	gitmsg.AddFork(dir, "https://github.com/fork/err")

	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec("DROP VIEW IF EXISTS review_items_resolved")
		return nil
	})

	p := &reviewNotificationProvider{}
	count, err := unreadOf(p, dir)
	if err != nil {
		t.Fatalf("GetUnreadCount should not error: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 when views are broken, got %d", count)
	}
}

func TestGetFeedbackNotifications_unreadOnly(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/fbunread"
	prHash := "e2a012345678"
	fbHash := "e2b012345678"
	insertReviewTestCommit(t, wsURL, prHash)
	InsertReviewItem(ReviewItem{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})

	if err := cache.InsertCommits([]cache.Commit{{
		Hash: fbHash, RepoURL: protocol.RepoID(wsURL), Branch: reviewTestBranch,
		AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{
		RepoURL: protocol.RepoID(wsURL), Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: protocol.RepoID(wsURL), Hash: prHash, Branch: reviewTestBranch},
	})

	if err := notifications.MarkAsRead(gitmsg.Workspace{Now: time.Now()}, protocol.RepoID(wsURL), fbHash); err != nil {
		t.Fatalf("MarkAsRead() error = %v", err)
	}

	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Email: "me@test.com"}, true)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 0 {
		t.Errorf("expected 0 unread feedback, got %d", len(notifs))
	}
}

// TestPRStateChange_movedOnce checks one merge notification for an edit with rows on two branches, whose reference names a branch with no row.
func TestPRStateChange_movedOnce(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/moved-notify"
	const prHash, editHash = "ac0011223344", "bc0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	merged := "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; edits=\"#commit:" + prHash + "@feature/x\"; v=\"0.1.0\""
	for _, branch := range []string{reviewTestBranch, "main"} {
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: prHash, RepoURL: repoURL, Branch: branch, AuthorName: "Me", AuthorEmail: "me@x.com", Message: "PR", Timestamp: ts},
			{Hash: editHash, RepoURL: repoURL, Branch: branch, AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: merged, Timestamp: ts.Add(time.Hour)},
		}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", branch, err)
		}
		for _, item := range []ReviewItem{
			{RepoURL: repoURL, Hash: prHash, Branch: branch, Type: "pull-request", State: "open"},
			{RepoURL: repoURL, Hash: editHash, Branch: branch, Type: "pull-request", State: "merged"},
		} {
			if err := InsertReviewItem(item); err != nil {
				t.Fatalf("InsertReviewItem() error = %v", err)
			}
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND branch = ?`, repoURL, reviewTestBranch)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
	got, err := getPRStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false)
	if err != nil {
		t.Fatalf("getPRStateChangeNotifications() error = %v", err)
	}
	if len(got) != 1 || got[0].Hash != editHash || got[0].Branch != "main" {
		t.Errorf("notifications = %+v, want one for the edit on its live row under main", got)
	}
}

// TestReviewRequestedNotifications_excludesStaleCommit pins invariant 1 for the provider: a stale pull request does not ask for a review.
func TestReviewRequestedNotifications_excludesStaleCommit(t *testing.T) {
	setupTestDB(t)
	const repoURL, pr = "https://github.com/test/stale-requested", "5e71e5700001"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: pr, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Alice", AuthorEmail: "alice@x.com",
		Message: "PR", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: pr, Branch: reviewTestBranch, Type: "pull-request",
		State: "open", Reviewers: "me@x.com"}); err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
	if got, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "me@x.com"}, false); err != nil || len(got) != 1 {
		t.Fatalf("getReviewRequestedNotifications() before the stale mark = %d, %v, want 1", len(got), err)
	}
	markStale(t, repoURL, pr, reviewTestBranch)
	if got, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: "me@x.com"}, false); err != nil || len(got) != 0 {
		t.Errorf("getReviewRequestedNotifications() after the stale mark = %d, %v, want 0", len(got), err)
	}
}

// TestPRStateChange_actionOnly checks that only the edit whose action merges a pull request notifies: an edit of the merged pull request gives nothing more.
func TestPRStateChange_actionOnly(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/pr-actions"
	const prHash, mergeHash, textHash = "ad0011223344", "bd0011223344", "cd0011223344"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	message := func(subject, state, edits string) string {
		return subject + "\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"" + state + "\"; " + edits + "v=\"0.1.0\""
	}
	edits := "edits=\"#commit:" + prHash + "@" + reviewTestBranch + "\"; "
	versions := []struct{ hash, author, email, subject, state, edits string }{
		{prHash, "Me", "me@x.com", "PR", "open", ""},
		{mergeHash, "Bob", "bob@x.com", "PR", "merged", edits},
		{textHash, "Bob", "bob@x.com", "PR with a better title", "merged", edits},
	}
	for i, v := range versions {
		if err := cache.InsertCommits([]cache.Commit{{Hash: v.hash, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: v.author, AuthorEmail: v.email, Message: message(v.subject, v.state, v.edits), Timestamp: ts.Add(time.Duration(i) * time.Hour)}}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", v.hash, err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: v.hash, Branch: reviewTestBranch, Type: "pull-request", State: v.state}); err != nil {
			t.Fatalf("InsertReviewItem(%s) error = %v", v.hash, err)
		}
	}
	got, err := getPRStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false)
	if err != nil {
		t.Fatalf("getPRStateChangeNotifications() error = %v", err)
	}
	if len(got) != 1 || got[0].Hash != mergeHash || got[0].Type != "pr-merged" {
		t.Errorf("notifications = %+v, want one pr-merged for the merge edit and none for the text edit after it", got)
	}
}

// TestPRStateChange_ordersByTheActorTime: an imported merge whose origin time is older than a later local merge sorts after it.
func TestPRStateChange_ordersByTheActorTime(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/pr-order"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, v := range []struct {
		pr, edit, origin string
		after            time.Duration
	}{
		{"ae0000000001", "be0000000001", `origin-time="2020-01-01T00:00:00Z"; `, 2 * time.Hour},
		{"ae0000000002", "be0000000002", "", time.Hour},
	} {
		merged := "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; " + v.origin + "edits=\"#commit:" + v.pr + "@" + reviewTestBranch + "\"; v=\"0.1.0\""
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: v.pr, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Me", AuthorEmail: "me@x.com", Message: "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"", Timestamp: ts},
			{Hash: v.edit, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: merged, Timestamp: ts.Add(v.after)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range []ReviewItem{
			{RepoURL: repoURL, Hash: v.pr, Branch: reviewTestBranch, Type: "pull-request", State: "open"},
			{RepoURL: repoURL, Hash: v.edit, Branch: reviewTestBranch, Type: "pull-request", State: "merged"},
		} {
			if err := InsertReviewItem(item); err != nil {
				t.Fatalf("InsertReviewItem() error = %v", err)
			}
		}
	}
	got, err := getPRStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false)
	if err != nil {
		t.Fatalf("getPRStateChangeNotifications() error = %v", err)
	}
	hashes := make([]string, 0, len(got))
	for _, n := range got {
		hashes = append(hashes, n.Hash)
	}
	if want := []string{"be0000000002", "be0000000001"}; !slices.Equal(hashes, want) {
		t.Errorf("notifications = %v, want %v", hashes, want)
	}
}

// TestPRStateChange_planUsesTheActorIndex: the query of the merges and closes reads the edits in the order of idx_core_commits_actor_timestamp after ANALYZE.
func TestPRStateChange_planUsesTheActorIndex(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/test/pr-plan"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		pr, edit := fmt.Sprintf("ae%010x", i), fmt.Sprintf("be%010x", i)
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: pr, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Me", AuthorEmail: "me@x.com", Message: "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"", Timestamp: ts},
			{Hash: edit, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Bob", AuthorEmail: "bob@x.com", Message: "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; edits=\"#commit:" + pr + "@" + reviewTestBranch + "\"; v=\"0.1.0\"", Timestamp: ts.Add(time.Duration(i+1) * time.Minute)},
		}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range []ReviewItem{{RepoURL: repoURL, Hash: pr, Branch: reviewTestBranch, Type: "pull-request", State: "open"}, {RepoURL: repoURL, Hash: edit, Branch: reviewTestBranch, Type: "pull-request", State: "merged"}} {
			if err := InsertReviewItem(item); err != nil {
				t.Fatalf("InsertReviewItem() error = %v", err)
			}
		}
	}
	query, args := prStateChangeQuery(gitmsg.Workspace{Email: "me@x.com"}, false)
	if plan := testutil.PlanAfterAnalyze(t, query, args); !strings.Contains(plan, "SCAN ec USING INDEX idx_core_commits_actor_timestamp") {
		t.Errorf("plan does not read the edits by idx_core_commits_actor_timestamp:\n%s", plan)
	}
}

// unreadOf returns the number of unread notifications of one provider.
func unreadOf(p notifications.Provider, workdir string) (int, error) {
	items, err := p.GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{UnreadOnly: true})
	return len(items), err
}

func TestNotificationText_fields(t *testing.T) {
	setupTestDB(t)
	const wsURL, forkURL, gone = "https://github.com/ws/text", "https://github.com/fork/text", "9000000000ff"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	header := func(fields map[string]string) protocol.Header {
		return protocol.Header{Ext: "review", V: "0.1.0", Fields: fields}
	}
	orphan := testutil.Must(protocol.FormatMessage("Nice work", header(map[string]string{"type": "feedback"}),
		[]protocol.Ref{{Ext: "review", Ref: "#commit:" + gone + "@" + reviewTestBranch, V: "0.1.0", Author: "Me", Email: "me@test.com", Time: "2025-10-21T12:00:00Z", Fields: map[string]string{"type": "pull-request"}, Metadata: "> Gone from the cache"}}))
	rows := []struct {
		repo, hash, author, message string
		item                        ReviewItem
	}{
		{wsURL, "900000000001", "me@test.com", "Add a dark theme\n\nThe body", ReviewItem{Type: "pull-request", State: "open"}},
		{forkURL, "900000000002", "forker@test.com", "Fork the theme", ReviewItem{Type: "pull-request", State: "open", Base: wsURL + "#branch:main"}},
		{wsURL, "900000000003", "rev@test.com", "Ship it\n\nMore", ReviewItem{Type: "feedback", ReviewState: "approved"}},
		{wsURL, "900000000004", "rev@test.com", "Too dark", ReviewItem{Type: "feedback", ReviewState: "changes-requested"}},
		{wsURL, "900000000005", "rev@test.com", "A question", ReviewItem{Type: "feedback"}},
		{wsURL, "900000000006", "rev@test.com", orphan, ReviewItem{Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: wsURL, Hash: gone, Branch: reviewTestBranch}}},
		{wsURL, "900000000007", "other@test.com", "Review me", ReviewItem{Type: "pull-request", State: "open", Reviewers: "me@test.com"}},
	}
	for i, r := range rows {
		if err := cache.InsertCommits([]cache.Commit{{Hash: r.hash, RepoURL: protocol.RepoID(r.repo), Branch: reviewTestBranch, AuthorName: r.author, AuthorEmail: r.author, Message: r.message, Timestamp: ts.Add(time.Duration(i) * time.Hour)}}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", r.hash, err)
		}
		item := r.item
		item.RepoURL, item.Hash, item.Branch = protocol.RepoID(r.repo), r.hash, reviewTestBranch
		if item.Type == "feedback" && item.PullRequest.Hash == "" {
			item.PullRequest.RepoURL, item.PullRequest.Hash, item.PullRequest.Branch = wsURL, "900000000001", reviewTestBranch
		}
		if err := InsertReviewItem(item); err != nil {
			t.Fatalf("InsertReviewItem(%s) error = %v", r.hash, err)
		}
	}
	forkPRs, forkErr := getForkPRNotifications(gitmsg.Workspace{RepoURL: wsURL, Forks: []protocol.RepoID{forkURL}, Email: "me@test.com"}, false)
	feedback, feedbackErr := getFeedbackNotifications(gitmsg.Workspace{RepoURL: wsURL, Email: "me@test.com"}, false)
	requested, requestedErr := getReviewRequestedNotifications(gitmsg.Workspace{Email: "me@test.com"}, false)
	if err := errors.Join(forkErr, feedbackErr, requestedErr); err != nil {
		t.Fatalf("read notifications: %v", err)
	}
	all := slices.Concat(forkPRs, feedback, requested)
	checkItemActors(t, all)
	got := make(map[string][4]string, len(all))
	for _, n := range all {
		got[n.Type+" "+n.Hash] = [4]string{n.Subject, n.Excerpt, n.Phrase, n.Glyph}
	}
	for key, want := range map[string][4]string{
		"fork-pr 900000000002":           {"Fork the theme", "", "", "△"},
		"approved 900000000003":          {"Add a dark theme", "Ship it", "", "✓"},
		"changes-requested 900000000004": {"Add a dark theme", "Too dark", "", "✗"},
		"feedback 900000000005":          {"Add a dark theme", "A question", "", "↩"},
		"feedback 900000000006":          {"Gone from the cache", "Nice work", "", "↩"},
		"review-requested 900000000007":  {"Review me", "", "", "△"},
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	const mergeHash = "900000000008"
	merged := testutil.Must(protocol.FormatMessage("Add a dark theme", header(map[string]string{"type": "pull-request", "state": "merged", "edits": "#commit:900000000001@" + reviewTestBranch}), nil))
	if err := cache.InsertCommits([]cache.Commit{{Hash: mergeHash, RepoURL: wsURL, Branch: reviewTestBranch, AuthorName: "Bob", AuthorEmail: "bob@test.com", Message: merged, Timestamp: ts.Add(24 * time.Hour)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertReviewItem(ReviewItem{RepoURL: wsURL, Hash: mergeHash, Branch: reviewTestBranch, Type: "pull-request", State: "merged"}); err != nil {
		t.Fatalf("InsertReviewItem() error = %v", err)
	}
	items, err := getPRStateChangeNotifications(gitmsg.Workspace{Email: "me@test.com"}, false)
	if err != nil || len(items) != 1 || items[0].Subject != "Add a dark theme" || items[0].Glyph != "▲" {
		t.Errorf("merge = %+v, %v, want the subject of the pull request and the merged glyph", items, err)
	}
	branch := branchStateNotif("", PullRequest{ItemHead: resolve.ItemHead{ID: wsURL + "#commit:900000000001", Subject: "Add a dark theme", Author: resolve.Author{Name: "Me", Email: "me@test.com"}}}, "head-advanced", "#branch:feature", "aaa", "bbb", true)
	checkItemActors(t, append(items, branch))
	if n := branch; n.Subject != "Add a dark theme" || n.Glyph != "⎇" {
		t.Errorf("branch condition = %q, %q, want the subject of the pull request and the branch glyph", n.Subject, n.Glyph)
	}
}

// TestGetFeedbackNotifications_pullRequestByRepositoryAndHash checks that a feedback on an own pull request of another repository, whose reference has a hint that is not the branch of the pull request row, gives its notification.
func TestGetFeedbackNotifications_pullRequestByRepositoryAndHash(t *testing.T) {
	setupTestDB(t)
	const wsURL, forkURL = "https://github.com/ws/fbhint", "https://github.com/fork/fbhint"
	const prHash, fbHash = "fb0a12345678", "fb1a12345678"
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: prHash, RepoURL: forkURL, Branch: reviewTestBranch, AuthorName: "Me", AuthorEmail: "me@test.com", Message: "PR", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
		{Hash: fbHash, RepoURL: forkURL, Branch: reviewTestBranch, AuthorName: "Reviewer", AuthorEmail: "reviewer@test.com", Message: "Feedback", Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)},
	}); err != nil {
		t.Fatal(err)
	}
	InsertReviewItem(ReviewItem{RepoURL: forkURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"})
	InsertReviewItem(ReviewItem{RepoURL: forkURL, Hash: fbHash, Branch: reviewTestBranch, Type: "feedback",
		PullRequest: protocol.ResolvedRef{RepoURL: forkURL, Hash: prHash, Branch: "feature+x"}, ReviewState: "approved"})
	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: wsURL, Email: "me@test.com"}, false)
	if err != nil || len(notifs) != 1 {
		t.Errorf("getFeedbackNotifications() = %d, %v, want the feedback on the own pull request", len(notifs), err)
	}
}

// TestGetFeedbackNotifications_adoptedOriginal checks that a feedback on the fork original of a pull request that the workspace adopts notifies the user one time, and that a feedback on an original with no copy or by the user does not.
func TestGetFeedbackNotifications_adoptedOriginal(t *testing.T) {
	const wsURL, forkURL = "https://github.com/ws/fbadopt", "https://github.com/fork/fbadopt"
	const original, copyHash, fbHash = "ad0a00000001", "ad0b00000001", "ad0c00000001"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	seed := func(t *testing.T, originalAuthor, feedbackAuthor string, adopted bool) {
		t.Helper()
		setupTestDB(t)
		if err := cache.InsertCommits([]cache.Commit{{Hash: original, RepoURL: forkURL, Branch: reviewTestBranch, AuthorName: "O", AuthorEmail: originalAuthor, Message: "Fix the bug", Timestamp: ts}}); err != nil {
			t.Fatal(err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: forkURL, Hash: original, Branch: reviewTestBranch, Type: "pull-request", State: "open", Base: wsURL + "#branch:main"}); err != nil {
			t.Fatal(err)
		}
		if adopted {
			message := testutil.Must(protocol.FormatMessage("Fix the bug", protocol.Header{Ext: "review", V: "0.1.0", Fields: map[string]string{"type": "pull-request", "state": "open", "adopts": forkURL + "#commit:" + original + "@" + reviewTestBranch}}, nil))
			if err := cache.InsertCommits([]cache.Commit{{Hash: copyHash, RepoURL: wsURL, Branch: reviewTestBranch, AuthorName: "Me", AuthorEmail: "me@test.com", Message: message, Timestamp: ts.Add(time.Hour)}}); err != nil {
				t.Fatal(err)
			}
			if err := InsertReviewItem(ReviewItem{RepoURL: wsURL, Hash: copyHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
				t.Fatal(err)
			}
		}
		insertKeyFeedback(t, forkURL, forkURL, original, fbHash, feedbackAuthor, "approved")
	}
	for _, tt := range []struct {
		name, originalAuthor, feedbackAuthor string
		adopted                              bool
		want                                 int
	}{
		{"a feedback of another person on an adopted original", "bob@x.com", "carol@x.com", true, 1},
		{"a feedback on an original with no copy", "bob@x.com", "carol@x.com", false, 0},
		{"a feedback of the user on an adopted original", "bob@x.com", "Me@Test.com", true, 0},
		{"a feedback on an adopted original of the user", "me@test.com", "carol@x.com", true, 1},
	} {
		seed(t, tt.originalAuthor, tt.feedbackAuthor, tt.adopted)
		notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: wsURL, Forks: []protocol.RepoID{forkURL}, Email: "me@test.com"}, false)
		if err != nil {
			t.Fatalf("%s: error = %v", tt.name, err)
		}
		if len(notifs) != tt.want {
			t.Errorf("%s: notifications = %d (%+v), want %d", tt.name, len(notifs), notifs, tt.want)
			continue
		}
		if tt.want == 1 && (notifs[0].Hash != fbHash || notifs[0].Type != "approved" || notifs[0].Subject != "Fix the bug") {
			t.Errorf("%s: notification = %+v, want the approval with the subject of the pull request", tt.name, notifs[0])
		}
	}
}

// TestReviewRequested_emailCase: a reviewer whose email differs in case from the reviewers entry gets review-requested, and the summary counts the approvals of two spellings of the reviewer one time.
func TestReviewRequested_emailCase(t *testing.T) {
	const repoURL, pr = "https://github.com/test/email-case", "5e71e5700002"
	for _, tt := range []struct{ stored, user string }{{"Bob@Example.com", "bob@example.com"}, {"bob@example.com", "Bob@Example.com"}} {
		setupTestDB(t)
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: pr, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: "Alice", AuthorEmail: "alice@x.com",
			Message: "PR", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: pr, Branch: reviewTestBranch, Type: "pull-request",
			State: "open", Reviewers: "carol@x.com, " + tt.stored}); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
		if got, err := getReviewRequestedNotifications(gitmsg.Workspace{Email: tt.user}, false); err != nil || len(got) != 1 {
			t.Errorf("field %q, user %q: review-requested = %d, %v, want 1", tt.stored, tt.user, len(got), err)
		}
	}
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	feedback := []Feedback{
		{ItemHead: resolve.ItemHead{ID: "#commit:fb0000000001", Repository: repoURL, Author: resolve.Author{Email: "Bob@Example.com"}, Timestamp: at}, ReviewState: "approved"},
		{ItemHead: resolve.ItemHead{ID: "#commit:fb0000000002", Repository: repoURL, Author: resolve.Author{Email: "bob@example.com"}, Timestamp: at.Add(time.Hour)}, ReviewState: "approved"},
	}
	s := ComputeReviewSummary(gitmsg.Workspace{RepoURL: repoURL}, feedback, repoURL, []string{"BOB@example.com"})
	if s.Approved != 1 || s.Pending != 0 || !s.IsApproved {
		t.Errorf("summary = %+v, want one approval of the declared reviewer", s)
	}
}

// TestOwnActions_emailCase: the own review of the user, in another case of the email, is no feedback notification, and the review of another person on the own pull request in another case of the author is one.
func TestOwnActions_emailCase(t *testing.T) {
	setupTestDB(t)
	const wsURL = "https://github.com/ws/own-case"
	const other = "https://github.com/other/repo"
	const prHash, ownPR = "0c0000000001", "0c0000000002"
	commit := func(repo protocol.RepoID, hash, email string, hour int) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: repo, Branch: reviewTestBranch, AuthorName: "X", AuthorEmail: email,
			Message: "Item", Timestamp: time.Date(2025, 10, 22, hour, 0, 0, 0, time.UTC)}
	}
	if err := cache.InsertCommits([]cache.Commit{
		commit(wsURL, prHash, "carol@x.com", 1), commit(wsURL, "0c0000000011", "ME@Test.com", 2),
		commit(other, ownPR, "Me@Test.com", 3), commit(other, "0c0000000012", "dave@x.com", 4),
	}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []ReviewItem{
		{RepoURL: wsURL, Hash: prHash, Branch: reviewTestBranch, Type: "pull-request", State: "open"},
		{RepoURL: wsURL, Hash: "0c0000000011", Branch: reviewTestBranch, Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: wsURL, Hash: prHash, Branch: reviewTestBranch}, ReviewState: "approved"},
		{RepoURL: other, Hash: ownPR, Branch: reviewTestBranch, Type: "pull-request", State: "open"},
		{RepoURL: other, Hash: "0c0000000012", Branch: reviewTestBranch, Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: other, Hash: ownPR, Branch: reviewTestBranch}, ReviewState: "approved"},
	} {
		if err := InsertReviewItem(item); err != nil {
			t.Fatalf("InsertReviewItem() error = %v", err)
		}
	}
	notifs, err := getFeedbackNotifications(gitmsg.Workspace{RepoURL: wsURL, Email: "me@test.com"}, false)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(notifs) != 1 || notifs[0].Hash != "0c0000000012" {
		t.Errorf("notifications = %+v, want only the review of dave on the own pull request", notifs)
	}
}

// TestBranchNotifications_emailCase: the branch notifications of a pull request go to its author and to its reviewers for each case of the email.
func TestBranchNotifications_emailCase(t *testing.T) {
	for _, tt := range []struct {
		author, user string
		reviewers    []string
		want         bool
	}{
		{"Bob@Example.com", "bob@example.com", nil, true},
		{"bob@example.com", "BOB@example.com", nil, true},
		{"alice@x.com", "bob@example.com", []string{"carol@x.com", " Bob@Example.com"}, true},
		{"alice@x.com", "bob@example.com", []string{"bob@example.com.test"}, false},
		{"", "", []string{""}, false},
	} {
		pr := PullRequest{ItemHead: resolve.ItemHead{Author: resolve.Author{Email: tt.author}}, Reviewers: tt.reviewers}
		if got := prStakeholder(gitmsg.Workspace{Email: tt.user}, pr); got != tt.want {
			t.Errorf("author %q, reviewers %q, user %q: stakeholder = %v, want %v", tt.author, tt.reviewers, tt.user, got, tt.want)
		}
	}
}

// TestReviewNotifications_personKey: the own action is no notification in each case of the email, a reviewer is an entry and not a part of one, and the author of a pull request gets its close in each case.
func TestReviewNotifications_personKey(t *testing.T) {
	const wsURL, forkURL = "https://github.com/ws/person-key", "https://github.com/fork/person-key"
	const pr, edit = "9e0000000001", "9e0000000002"
	ts := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	seed := func(t *testing.T, repo protocol.RepoID, author, reviewers, closer string) {
		t.Helper()
		setupTestDB(t)
		commits := []cache.Commit{{Hash: pr, RepoURL: repo, Branch: reviewTestBranch, AuthorName: "A", AuthorEmail: author, Message: "PR", Timestamp: ts}}
		items := []ReviewItem{{RepoURL: repo, Hash: pr, Branch: reviewTestBranch, Type: "pull-request", State: "open", Base: wsURL + "#branch:main", Reviewers: reviewers}}
		if closer != "" {
			closed := "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"closed\"; edits=\"#commit:" + pr + "@" + reviewTestBranch + "\"; v=\"0.1.0\""
			commits = append(commits, cache.Commit{Hash: edit, RepoURL: repo, Branch: reviewTestBranch, AuthorName: "C", AuthorEmail: closer, Message: closed, Timestamp: ts.Add(time.Hour)})
			items = append(items, ReviewItem{RepoURL: repo, Hash: edit, Branch: reviewTestBranch, Type: "pull-request", State: "closed"})
		}
		if err := cache.InsertCommits(commits); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		for _, item := range items {
			if err := InsertReviewItem(item); err != nil {
				t.Fatalf("InsertReviewItem() error = %v", err)
			}
		}
	}
	ws := func(user string) gitmsg.Workspace {
		return gitmsg.Workspace{RepoURL: wsURL, Forks: []protocol.RepoID{forkURL}, Email: user}
	}
	count := func(t *testing.T, ns []notifications.Notification, err error) int {
		t.Helper()
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		return len(ns)
	}
	for _, tt := range []struct {
		author, user string
		want         int
	}{{"forker@x.com", "bob@example.com", 1}, {"BOB@Example.com", "bob@example.com", 0}, {"bob@example.com", "Bob@Example.com", 0}} {
		seed(t, forkURL, tt.author, "", "")
		ns, err := getForkPRNotifications(ws(tt.user), false)
		if got := count(t, ns, err); got != tt.want {
			t.Errorf("fork-pr of %q for %q = %d, want %d", tt.author, tt.user, got, tt.want)
		}
	}
	for _, tt := range []struct {
		author, reviewers, user string
		want                    int
	}{
		{"alice@x.com", "carol@x.com, bob@example.com", "Bob@Example.com", 1},
		{"BOB@Example.com", "carol@x.com, bob@example.com", "bob@example.com", 0},
		{"bob@example.com", "carol@x.com, Bob@Example.com", "Bob@Example.com", 0},
		{"alice@x.com", "jimbob@example.com", "bob@example.com", 0},
	} {
		seed(t, wsURL, tt.author, tt.reviewers, "")
		ns, err := getReviewRequestedNotifications(ws(tt.user), false)
		if got := count(t, ns, err); got != tt.want {
			t.Errorf("review-requested of %q by %q for %q = %d, want %d", tt.reviewers, tt.author, tt.user, got, tt.want)
		}
	}
	for _, tt := range []struct {
		author, closer, user string
		want                 int
	}{
		{"Bob@Example.com", "carol@x.com", "bob@example.com", 1},
		{"bob@example.com", "carol@x.com", "BOB@example.com", 1},
		{"bob@example.com", "BOB@Example.com", "bob@example.com", 0},
		{"Bob@Example.com", "bob@example.com", "BOB@example.com", 0},
	} {
		seed(t, wsURL, tt.author, "", tt.closer)
		ns, err := getPRStateChangeNotifications(ws(tt.user), false)
		if got := count(t, ns, err); got != tt.want {
			t.Errorf("pr-closed of %q by %q for %q = %d, want %d", tt.author, tt.closer, tt.user, got, tt.want)
		}
	}
	setupTestDB(t)
	for _, tt := range []struct {
		actor, user string
		want        bool
	}{{"carol@x.com", "bob@example.com", true}, {"BOB@Example.com", "bob@example.com", false}, {"bob@example.com", "Bob@Example.com", false}} {
		if _, got := draftReadyNotif(ws(tt.user), PullRequest{ItemHead: resolve.ItemHead{ID: "#commit:" + pr}}, PRVersion{Actor: resolve.Author{Email: tt.actor}, Hash: edit, RepoURL: forkURL}, false); got != tt.want {
			t.Errorf("pr-ready by %q for %q = %v, want %v", tt.actor, tt.user, got, tt.want)
		}
	}
}

// TestReviewNotificationJSON_actorKey: the JSON of a review notification item has its actor under the key Actor with Name and Email, and no key ActorName or ActorEmail.
func TestReviewNotificationJSON_actorKey(t *testing.T) {
	data, err := json.Marshal(ReviewNotification{Actor: resolve.Author{Name: "Ann", Email: "ann@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, `"Actor":{"Name":"Ann","Email":"ann@example.test"}`) || strings.Contains(text, "ActorName") || strings.Contains(text, "ActorEmail") {
		t.Errorf("JSON of a review notification item = %s, want the key Actor with Name and Email", text)
	}
}
