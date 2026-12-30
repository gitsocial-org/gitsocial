// util_adapters_test.go - Tests for social item type routing and the card render with no git
package tuisocial

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuiviews"
)

func TestPostItem_ItemType_RegularPost(t *testing.T) {
	post := social.Post{
		ItemHead: resolve.ItemHead{ID: "post123"},
		Type:     social.PostTypePost,
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	itemType := item.ItemType()
	if itemType.Extension != "social" {
		t.Errorf("Expected extension 'social', got '%s'", itemType.Extension)
	}
	if itemType.Type != "post" {
		t.Errorf("Expected type 'post', got '%s'", itemType.Type)
	}
}

func TestPostItem_ItemType_Comment(t *testing.T) {
	post := social.Post{
		ItemHead: resolve.ItemHead{ID: "comment123"},
		Type:     social.PostTypeComment,
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	itemType := item.ItemType()
	if itemType.Extension != "social" {
		t.Errorf("Expected extension 'social', got '%s'", itemType.Extension)
	}
	if itemType.Type != "comment" {
		t.Errorf("Expected type 'comment', got '%s'", itemType.Type)
	}
}

func TestPostItem_ItemType_CommentOnPMIssue(t *testing.T) {
	post := social.Post{
		ItemHead:          resolve.ItemHead{ID: "comment456"},
		Type:              social.PostTypeComment,
		OriginalExtension: "pm",
		OriginalType:      "issue",
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	item.OriginalExt = post.OriginalExtension
	item.OriginalType = post.OriginalType
	itemType := item.ItemType()
	if itemType.Extension != "pm" {
		t.Errorf("Expected extension 'pm' for comment on PM issue, got '%s'", itemType.Extension)
	}
	if itemType.Type != "issue" {
		t.Errorf("Expected type 'issue' for comment on PM issue, got '%s'", itemType.Type)
	}
}

func TestPostItem_ItemType_CommentOnPMMilestone(t *testing.T) {
	post := social.Post{
		ItemHead:          resolve.ItemHead{ID: "comment789"},
		Type:              social.PostTypeComment,
		OriginalExtension: "pm",
		OriginalType:      "milestone",
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	item.OriginalExt = post.OriginalExtension
	item.OriginalType = post.OriginalType
	itemType := item.ItemType()
	if itemType.Extension != "pm" {
		t.Errorf("Expected extension 'pm', got '%s'", itemType.Extension)
	}
	if itemType.Type != "milestone" {
		t.Errorf("Expected type 'milestone', got '%s'", itemType.Type)
	}
}

func TestPostItem_ItemType_Repost(t *testing.T) {
	// Reposts should always navigate to social detail, even if original is from another extension
	post := social.Post{
		ItemHead:          resolve.ItemHead{ID: "repost123"},
		Type:              social.PostTypeRepost,
		OriginalExtension: "pm", // This shouldn't matter for reposts
		OriginalType:      "issue",
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	// Don't set OriginalExt for reposts - they navigate to the repost itself
	itemType := item.ItemType()
	// Reposts are social items - they navigate to the repost, not the original
	if itemType.Extension != "social" {
		t.Errorf("Expected extension 'social' for repost, got '%s'", itemType.Extension)
	}
	if itemType.Type != "repost" {
		t.Errorf("Expected type 'repost', got '%s'", itemType.Type)
	}
}

func TestPostItem_ItemType_Quote(t *testing.T) {
	post := social.Post{
		ItemHead: resolve.ItemHead{ID: "quote123"},
		Type:     social.PostTypeQuote,
	}
	item := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	itemType := item.ItemType()
	if itemType.Extension != "social" {
		t.Errorf("Expected extension 'social' for quote, got '%s'", itemType.Extension)
	}
	if itemType.Type != "quote" {
		t.Errorf("Expected type 'quote', got '%s'", itemType.Type)
	}
}

func TestFollowNotificationItem_ItemType(t *testing.T) {
	notification := social.Notification{
		ID:   "follow123",
		Type: social.NotificationTypeFollow,
	}
	item := tuicore.NewItem(notification.ID, "social", "follow", time.Now(), notification)
	itemType := item.ItemType()
	if itemType.Extension != "social" {
		t.Errorf("Expected extension 'social', got '%s'", itemType.Extension)
	}
	if itemType.Type != "follow" {
		t.Errorf("Expected type 'follow', got '%s'", itemType.Type)
	}
}

func TestNavTargetIntegration(t *testing.T) {
	// Test that the registered nav targets work correctly

	// Social post -> /social/detail
	post := social.Post{ItemHead: resolve.ItemHead{ID: "abc123"}, Type: social.PostTypePost}
	socialItem := tuicore.NewItem(post.ID, "social", string(post.Type), time.Now(), post)
	loc := tuicore.GetNavTarget(socialItem)
	if loc.Path != "/social/detail" {
		t.Errorf("Social post should navigate to /social/detail, got %s", loc.Path)
	}

	// Comment on PM issue -> should use PM nav target (if registered)
	// Note: PM targets are registered in tuipm init(), so we test the ItemType here
	pmComment := social.Post{
		ItemHead:          resolve.ItemHead{ID: "def456"},
		Type:              social.PostTypeComment,
		OriginalExtension: "pm",
		OriginalType:      "issue",
	}
	pmItem := tuicore.NewItem(pmComment.ID, "social", string(pmComment.Type), time.Now(), pmComment)
	pmItem.OriginalExt = pmComment.OriginalExtension
	pmItem.OriginalType = pmComment.OriginalType
	itemType := pmItem.ItemType()
	if itemType.Extension != "pm" || itemType.Type != "issue" {
		t.Errorf("Comment on PM issue should have ItemType {pm, issue}, got {%s, %s}",
			itemType.Extension, itemType.Type)
	}
}

// activityRowWorkdir is the workdir for which activityProvider gives its event.
const activityRowWorkdir = "activity-row-test"

// activityProvider gives one activity event of an assign for activityRowWorkdir.
type activityProvider struct{}

// init registers the provider that TestActivityRow_timelineTarget reads.
func init() {
	notifications.RegisterProvider("test-activity", activityProvider{})
}

// GetNotifications returns the activity event of an assign of an issue.
func (activityProvider) GetNotifications(ws gitmsg.Workspace, _ notifications.Filter) ([]notifications.Notification, error) {
	workdir := ws.Dir
	if workdir != activityRowWorkdir {
		return nil, nil
	}
	post := activityAssignPost()
	return []notifications.Notification{{
		RepoURL: post.Repository, Hash: "ed0000000001", Branch: post.Branch, Type: "activity", Source: "social",
		Timestamp: post.Timestamp, Item: social.Notification{ID: post.ID, Type: social.NotificationTypeActivity, Item: &post},
	}}, nil
}

// activityAssignPost returns the timeline post of an assign of an issue.
func activityAssignPost() social.Post {
	return social.Post{
		ItemHead: resolve.ItemHead{ID: "https://github.com/a/b#commit:ed0000000001@gitmsg/pm", Repository: "https://github.com/a/b", Branch: "gitmsg/pm", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)},
		Type:     social.PostTypePost, HeaderExt: "pm", HeaderType: "issue", Action: "assigned",
		EditOf: "#commit:a55000000001@gitmsg/pm",
	}
}

// TestActivityRow_timelineTarget checks that the activity row of an assign opens what the timeline row opens: the issue, not the edit commit.
func TestActivityRow_timelineTarget(t *testing.T) {
	result, err := makeGetNotificationsFunc(func() bool { return false })(activityRowWorkdir, false)
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("notifications = %+v, %v, want the one activity row", result.Items, err)
	}
	got := tuiviews.NotificationTarget(result.Meta[0], result.Items[0])
	want := tuicore.GetNavTarget(postsToItems([]social.Post{activityAssignPost()}, "", false)[0])
	if !reflect.DeepEqual(got, want) {
		t.Errorf("activity row target = %+v, want the target of the timeline row %+v", got, want)
	}
	if issue := "https://github.com/a/b#commit:a55000000001@gitmsg/pm"; !strings.Contains(fmt.Sprint(got.Params), issue) {
		t.Errorf("activity row target = %+v, want the issue %s", got, issue)
	}
}

// TestPostCards_renderRunsNoGit marks a pull request post of a load whose head moved: its card shows the unpushed head, a nested card of it does not, and the render starts no git process.
func TestPostCards_renderRunsNoGit(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const fork, hash = "https://forge.example/fork/app", "c0ffee123456"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: fork, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "pull request", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: fork, Hash: hash, Branch: "gitmsg/review", Type: "pull-request",
		State: "open", Base: "https://forge.example/team/app#branch:main", Head: "#branch:feature", HeadTip: "aaaaaaaaaaaa"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feature', 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, fork)
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	prID := protocol.CreateRef(protocol.RefTypeCommit, hash, fork, "gitmsg/review")
	posts := []social.Post{
		{ItemHead: resolve.ItemHead{ID: prID, Repository: fork, Branch: "gitmsg/review"}, Type: social.PostTypePost, HeaderExt: "review", HeaderType: "pull-request"},
		{ItemHead: resolve.ItemHead{ID: "#commit:dddddddddddd"}, Type: social.PostTypeComment, Original: &protocol.ResolvedRef{RepoURL: fork, Hash: hash, Branch: "gitmsg/review"}},
	}
	MarkUnpushedHeads(gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://forge.example/team/app"}, posts)
	items := postsToItems(posts, "", false)
	resolver := func(id string) (tuicore.DisplayItem, bool) { return items[0], id == prID }
	var calls atomic.Int32
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls.Add(1)
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	pr := socialItemToCard(items[0].(tuicore.Item).Data, resolver)
	comment := socialItemToCard(items[1].(tuicore.Item).Data, resolver)
	if n := calls.Load(); n != 0 {
		t.Errorf("git processes of a render = %d, want 0", n)
	}
	if pr.Header.Badge != "⚠ unpushed head" {
		t.Errorf("badge of the pull request = %q, want the unpushed head", pr.Header.Badge)
	}
	if len(comment.Nested) != 1 || comment.Nested[0].Card.Header.Badge != "" {
		t.Errorf("nested cards = %+v, want the pull request with no badge", comment.Nested)
	}
}

// TestMarkUnpushedHeads_gitProcessesDoNotGrowWithThePosts: a load marks 8 pull request posts of the workspace whose head moved with as many git processes as 2.
func TestMarkUnpushedHeads_gitProcessesDoNotGrowWithThePosts(t *testing.T) {
	const repo = "https://forge.example/team/app"
	counts := map[int]int32{}
	for _, n := range []int{2, 8} {
		testutil.OpenTempCache(t, "")
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"remote", "add", "origin", repo + ".git"}} {
			if _, err := git.ExecGit(dir, args); err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
		}
		posts := make([]social.Post, 0, n)
		for i := range n {
			hash := fmt.Sprintf("e%011d", i)
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: review.ReviewBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Moved " + hash, Timestamp: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC)}}); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			if err := review.InsertReviewItem(review.ReviewItem{RepoURL: repo, Hash: hash, Branch: review.ReviewBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: fmt.Sprintf("#branch:topic-%d", i), HeadTip: "aaaaaaaaaaaa"}); err != nil {
				t.Fatalf("InsertReviewItem: %v", err)
			}
			if err := cache.ExecLocked(func(db *sql.DB) error {
				_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, ?, 'bbbbbbbbbbbb', 1, '2025-10-21T12:00:00Z')`, repo, fmt.Sprintf("topic-%d", i))
				return err
			}); err != nil {
				t.Fatalf("insert observation: %v", err)
			}
			posts = append(posts, social.Post{ItemHead: resolve.ItemHead{ID: protocol.CreateRef(protocol.RefTypeCommit, hash, repo, review.ReviewBranch), Repository: repo, Branch: review.ReviewBranch}, Type: social.PostTypePost, HeaderExt: "review", HeaderType: "pull-request"})
		}
		ws := gitmsg.ReadWorkspace(dir)
		var calls atomic.Int32
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			calls.Add(1)
			return git.DefaultExec(ctx, workdir, args)
		})
		MarkUnpushedHeads(ws, posts)
		restore()
		counts[n] = calls.Load()
	}
	if counts[8] != counts[2] {
		t.Errorf("git processes of a load = %d for 2 posts and %d for 8, want no growth with the posts", counts[2], counts[8])
	}
}

// seedFollowedPullRequest stores an open pull request of a followed repository whose head moved, with the list row under root, and returns its ID.
func seedFollowedPullRequest(t *testing.T, root string) string {
	t.Helper()
	testutil.OpenTempCache(t, "")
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
	if err := cache.InsertList(cache.CachedList{ID: "following", Name: "Following", GitDir: root,
		Repositories: []cache.ListRepository{{ListID: "following", RepoURL: repo, Branch: "*"}}}); err != nil {
		t.Fatalf("InsertList: %v", err)
	}
	return protocol.CreateRef(protocol.RefTypeCommit, hash, repo, "gitmsg/review")
}

// TestListPosts_loadMarksTheUnpushedHead loads a list with a pull request whose head moved: the post of the load has the unpushed head badge.
func TestListPosts_loadMarksTheUnpushedHead(t *testing.T) {
	root := t.TempDir()
	prID := seedFollowedPullRequest(t, root)
	view := newListPostsView(root)
	batch, ok := view.loadListPosts("following")().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("loadListPosts() gives %T, want a batch", batch)
	}
	msg, ok := batch[0]().(listPostsLoadedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("page of the list = %+v, want the posts", msg)
	}
	for _, post := range msg.Posts {
		if post.ID == prID {
			if post.Display.Badge != unpushedHeadBadge {
				t.Errorf("badge of the pull request = %q, want the unpushed head", post.Display.Badge)
			}
			return
		}
	}
	t.Errorf("posts of the list = %d, want the pull request %s", len(msg.Posts), prID)
}

// TestPostToCard_meByKey: the me mark of a post card finds the user in another case of the email.
func TestPostToCard_meByKey(t *testing.T) {
	if !PostToCardWithOptions(social.Post{ItemHead: resolve.ItemHead{Author: resolve.Author{Email: "Bob@Example.com"}}}, nil, PostToCardOptions{UserEmail: "bob@example.com"}).Header.IsMe {
		t.Error("post card has no me mark")
	}
}

// TestListPosts_loadReadsTheWorkspaceOnce: the page and the count of one load of a list use one workspace value.
func TestListPosts_loadReadsTheWorkspaceOnce(t *testing.T) {
	root := t.TempDir()
	seedFollowedPullRequest(t, root)
	reads := 0
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if workdir == root && slices.Contains(args, "--git-common-dir") {
			reads++
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	batch, ok := newListPostsView(root).loadListPosts("following")().(tea.BatchMsg)
	if !ok {
		t.Fatalf("loadListPosts() gives %T, want a batch", batch)
	}
	for _, cmd := range batch {
		cmd()
	}
	if reads != 1 {
		t.Errorf("workspace reads of one load = %d, want 1", reads)
	}
}
