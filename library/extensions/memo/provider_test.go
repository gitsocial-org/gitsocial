// provider_test.go - Tests for the text fields of the memo notification provider
package memo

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
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestNotificationText_fields(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	const repoURL, memo, comment = "https://github.com/test/text-memo", "3e4000000001", "3e4000000002"
	insertMemoTestCommit(t, repoURL, memo, MemoBranch)
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: comment, RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com",
		Message: "Looks good\n\nThe rest", Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: comment, Branch: "gitmsg/social", Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: MemoBranch}); err != nil {
		t.Fatalf("InsertSocialItem() error = %v", err)
	}
	got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{})
	if err != nil || len(got) != 1 {
		t.Fatalf("getMemoCommentNotifications() = %d, %v, want 1", len(got), err)
	}
	if n := got[0]; n.Subject != "memo" || n.Excerpt != "Looks good" || n.Phrase != "" || n.Glyph != "↩" {
		t.Errorf("memo-comment = %q, %q, %q, %q, want the memo as the subject and the comment as the excerpt", n.Subject, n.Excerpt, n.Phrase, n.Glyph)
	}
	dir := initTestRepo(t)
	inheritedURL := protocol.NormalizeURL("https://example.com/org-policies.git")
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(inheritedURL)); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	const policy = "3e4000000003"
	message := testutil.Must(buildMemoContent("Encrypt at rest", "Each store", CreateMemoOptions{Labels: []string{"priority/critical"}}, ""))
	if err := cache.InsertCommits([]cache.Commit{{Hash: policy, RepoURL: inheritedURL, Branch: MemoBranch, AuthorName: "Bot", AuthorEmail: "bot@x.com", Message: message, Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertMemoItem(MemoItem{RepoURL: inheritedURL, Hash: policy, Branch: MemoBranch, Type: "memo"}); err != nil {
		t.Fatalf("InsertMemoItem() error = %v", err)
	}
	policies, err := getInheritedPolicyNotifications(gitmsg.Workspace{Dir: dir, Repository: true, Email: "me@x.com"}, notifications.Filter{})
	if err != nil || len(policies) != 1 {
		t.Fatalf("getInheritedPolicyNotifications() = %d, %v, want 1", len(policies), err)
	}
	if n := policies[0]; n.Subject != "Encrypt at rest" || n.Excerpt != "" || n.Glyph != "☞" {
		t.Errorf("inherited-policy = %q, %q, %q, want the memo as the subject and the memo glyph", n.Subject, n.Excerpt, n.Glyph)
	}
	for _, n := range slices.Concat(got, policies) {
		if item, ok := n.Item.(MemoNotification); !ok || item.Actor != n.Actor {
			t.Errorf("the item of %s has the actor of %+v, want %+v", n.Type, n.Item, n.Actor)
		}
	}
}

// TestMemoCommentNotifications_originalByRepositoryAndHash checks that a comment whose original has a hint that is not the branch of the memo row gives one notification, also when the memo has a second, stale row.
func TestMemoCommentNotifications_originalByRepositoryAndHash(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	const repoURL, memo, comment = "https://github.com/test/hint-memo", "3e5000000001", "3e5000000002"
	insertMemoTestCommit(t, repoURL, memo, MemoBranch)
	insertMemoTestCommit(t, repoURL, memo, "aaa")
	markStale(t, repoURL, memo, "aaa")
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: comment, RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com",
		Message: "Looks good", Timestamp: time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: comment, Branch: "gitmsg/social", Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: "feature+x"}); err != nil {
		t.Fatalf("InsertSocialItem() error = %v", err)
	}
	if got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{}); err != nil || len(got) != 1 {
		t.Errorf("getMemoCommentNotifications() = %d, %v, want the comment", len(got), err)
	}
}

// TestMemoCommentNotifications_emailCase: a comment of another person on the own memo is a notification for each case of the email of the author, and the own comment in another case is none.
func TestMemoCommentNotifications_emailCase(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	const repoURL, memo = "https://github.com/test/case-memo", "3e5000000011"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: memo, RepoURL: repoURL, Branch: MemoBranch, AuthorName: "Me", AuthorEmail: "Me@X.com", Message: "A memo", Timestamp: at},
		{Hash: "3e5000000012", RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com", Message: "Looks good", Timestamp: at.Add(time.Hour)},
		{Hash: "3e5000000013", RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Me", AuthorEmail: "ME@x.com", Message: "Thanks", Timestamp: at.Add(2 * time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertMemoItem(MemoItem{RepoURL: repoURL, Hash: memo, Branch: MemoBranch}); err != nil {
		t.Fatalf("InsertMemoItem() error = %v", err)
	}
	for _, hash := range []string{"3e5000000012", "3e5000000013"} {
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: hash, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: MemoBranch}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{})
	if err != nil || len(got) != 1 || got[0].Hash != "3e5000000012" {
		t.Errorf("getMemoCommentNotifications() = %+v, %v, want the comment of the other person only", got, err)
	}
}

// TestInheritedPolicyNotifications_ownEachCase: a critical memo of the user on an inherited repository, in another case of the email, is no notification.
func TestInheritedPolicyNotifications_ownEachCase(t *testing.T) {
	for _, tt := range []struct {
		author, user string
		want         int
	}{{"bot@x.com", "me@x.com", 1}, {"ME@X.com", "me@x.com", 0}, {"me@x.com", "Me@X.com", 0}} {
		setupTestDB(t)
		freshHome(t)
		dir := initTestRepo(t)
		inheritedURL := protocol.NormalizeURL("https://example.com/org-policies.git")
		if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(inheritedURL)); !r.Success {
			t.Fatalf("AddInherit: %s", r.Error.Message)
		}
		message := testutil.Must(buildMemoContent("Encrypt at rest", "Each store", CreateMemoOptions{Labels: []string{"priority/critical"}}, ""))
		if err := cache.InsertCommits([]cache.Commit{{Hash: "3e4000000013", RepoURL: inheritedURL, Branch: MemoBranch, AuthorName: "A", AuthorEmail: tt.author, Message: message, Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := InsertMemoItem(MemoItem{RepoURL: inheritedURL, Hash: "3e4000000013", Branch: MemoBranch, Type: "memo"}); err != nil {
			t.Fatalf("InsertMemoItem() error = %v", err)
		}
		if got, err := getInheritedPolicyNotifications(gitmsg.Workspace{Dir: dir, Repository: true, Email: tt.user}, notifications.Filter{}); err != nil || len(got) != tt.want {
			t.Errorf("author %q, user %q: inherited-policy = %d, %v, want %d", tt.author, tt.user, len(got), err, tt.want)
		}
	}
}

// TestMemoCommentNotifications_ordersByTheActorTime: an imported comment whose origin time is older than a later comment sorts after it, also when a limit keeps one row.
func TestMemoCommentNotifications_ordersByTheActorTime(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	const repoURL, memo = "https://github.com/test/order-memo", "3e6000000001"
	insertMemoTestCommit(t, repoURL, memo, MemoBranch)
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: "3e6000000002", RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Importer", AuthorEmail: "import@x.com", Message: "Old\n\nGitMsg: ext=\"social\"; type=\"comment\"; origin-time=\"2020-01-01T00:00:00Z\"; v=\"0.1.0\"", Timestamp: at.Add(2 * time.Hour)},
		{Hash: "3e6000000003", RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com", Message: "New", Timestamp: at.Add(time.Hour)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, hash := range []string{"3e6000000002", "3e6000000003"} {
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: hash, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: MemoBranch}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	for limit, want := range map[int][]string{0: {"3e6000000003", "3e6000000002"}, 1: {"3e6000000003"}} {
		got, err := getMemoCommentNotifications(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{Limit: limit})
		if err != nil {
			t.Fatalf("getMemoCommentNotifications() error = %v", err)
		}
		var hashes []string
		for _, n := range got {
			hashes = append(hashes, n.Hash)
		}
		if !slices.Equal(hashes, want) {
			t.Errorf("limit %d: notifications = %v, want %v", limit, hashes, want)
		}
	}
}

// TestMemoCommentNotifications_planUsesTheActorIndex: the query of the memo comments reads the comments in the order of idx_core_commits_actor_timestamp after ANALYZE.
func TestMemoCommentNotifications_planUsesTheActorIndex(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	const repoURL = "https://github.com/test/plan-memo"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		memo, comment := fmt.Sprintf("3e%010x", i), fmt.Sprintf("4e%010x", i)
		insertMemoTestCommit(t, repoURL, memo, MemoBranch)
		if err := cache.InsertCommits([]cache.Commit{{Hash: comment, RepoURL: repoURL, Branch: "gitmsg/social", AuthorName: "Other", AuthorEmail: "other@x.com", Message: "Hi", Timestamp: at.Add(time.Duration(i) * time.Minute)}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: repoURL, Hash: comment, Branch: "gitmsg/social", Type: "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true}, OriginalHash: memo, OriginalBranch: MemoBranch}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	query, args := memoCommentQuery(gitmsg.Workspace{Email: "me@x.com"}, notifications.Filter{Limit: 50})
	if plan := testutil.PlanAfterAnalyze(t, query, args); !strings.Contains(plan, "SCAN c USING INDEX idx_core_commits_actor_timestamp") {
		t.Errorf("plan does not read the comments by idx_core_commits_actor_timestamp:\n%s", plan)
	}
}

// TestMemoNotificationJSON_actorKey: the JSON of a memo notification item has its actor under the key Actor with Name and Email, and no key ActorName or ActorEmail.
func TestMemoNotificationJSON_actorKey(t *testing.T) {
	data, err := json.Marshal(MemoNotification{Actor: resolve.Author{Name: "Ann", Email: "ann@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, `"Actor":{"Name":"Ann","Email":"ann@example.test"}`) || strings.Contains(text, "ActorName") || strings.Contains(text, "ActorEmail") {
		t.Errorf("JSON of a memo notification item = %s, want the key Actor with Name and Email", text)
	}
}
