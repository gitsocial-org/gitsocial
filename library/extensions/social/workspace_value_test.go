// workspace_value_test.go - The fields of the workspace value that the social readers use
package social

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// seedList stores a list of the common git directory with one repository.
func seedList(t *testing.T, listID, gitDir, repoURL string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`, listID, listID, "local", "0.1.0", gitDir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, gitDir, listID, repoURL, itemsTestBranch)
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
}

// seedSocialRow stores one commit and its social item at the given time.
func seedSocialRow(t *testing.T, item SocialItem, email string, at time.Time) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: item.Hash, RepoURL: item.RepoURL, Branch: item.Branch, AuthorName: "Someone", AuthorEmail: email, Message: "text of " + item.Hash, Timestamp: at}}); err != nil {
		t.Fatalf("InsertCommits(%s): %v", item.Hash, err)
	}
	if err := InsertSocialItem(item); err != nil {
		t.Fatalf("InsertSocialItem(%s): %v", item.Hash, err)
	}
}

// commentOn returns a comment item of repoURL whose original is the given repository and hash.
func commentOn(repoURL, hash, originalRepoURL, originalHash string) SocialItem {
	return SocialItem{RepoURL: protocol.RepoID(repoURL), Hash: hash, Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: protocol.RepoID(originalRepoURL), Valid: true}, OriginalHash: originalHash, OriginalBranch: itemsTestBranch}
}

// threadHashes returns the hashes that getThread gives for a root.
func threadHashes(t *testing.T, ws gitmsg.Workspace, root protocol.CommitKey) map[string]bool {
	t.Helper()
	items, err := getThread(ws, root)
	if err != nil {
		t.Fatalf("getThread(%v): %v", root, err)
	}
	out := map[string]bool{}
	for _, item := range items {
		out[item.Hash] = true
	}
	return out
}

// TestGetThread_familyOfTheWorkspace: a thread on a fork takes the comments of the workspace on the same hash, and a thread on a followed repository takes no comment of the workspace.
func TestGetThread_familyOfTheWorkspace(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, forkURL, followedURL = "https://github.com/family/ws", "https://github.com/family/fork", "https://github.com/family/followed"
	ws := gitmsg.Workspace{RepoURL: workspaceURL, Forks: []protocol.RepoID{forkURL}}
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for _, item := range []SocialItem{
		{RepoURL: workspaceURL, Hash: "fa0000000001", Branch: itemsTestBranch, Type: "post"},
		{RepoURL: forkURL, Hash: "fa0000000001", Branch: itemsTestBranch, Type: "post"},
		{RepoURL: followedURL, Hash: "fa0000000002", Branch: itemsTestBranch, Type: "post"},
		commentOn(workspaceURL, "fa0000000003", workspaceURL, "fa0000000001"),
		commentOn(workspaceURL, "fa0000000004", workspaceURL, "fa0000000002"),
	} {
		seedSocialRow(t, item, "a@example.com", at)
	}
	if got := threadHashes(t, ws, protocol.CommitKey{RepoURL: forkURL, Hash: "fa0000000001"}); !got["fa0000000003"] {
		t.Errorf("thread of the fork = %v, want the comment of the workspace on the same hash", got)
	}
	if got := threadHashes(t, ws, protocol.CommitKey{RepoURL: followedURL, Hash: "fa0000000002"}); got["fa0000000004"] {
		t.Errorf("thread of the followed repository = %v, want no comment that names the workspace", got)
	}
}

// TestListScope_onlyTheList: a list scope reads and counts the list alone, not the workspace, and takes its cursor.
func TestListScope_onlyTheList(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, followedURL = "https://github.com/listscope/ws", "https://github.com/listscope/followed"
	seedList(t, "scope-list", "/tmp/listscope", followedURL)
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	seedSocialRow(t, SocialItem{RepoURL: followedURL, Hash: "1500000000a1", Branch: itemsTestBranch, Type: "post"}, "a@example.com", at)
	seedSocialRow(t, SocialItem{RepoURL: followedURL, Hash: "1500000000a2", Branch: itemsTestBranch, Type: "post"}, "a@example.com", at.Add(time.Hour))
	seedSocialRow(t, SocialItem{RepoURL: workspaceURL, Hash: "1500000000b1", Branch: itemsTestBranch, Type: "post"}, "me@example.com", at)
	ws := gitmsg.Workspace{Root: "/tmp/listscope", CommonDir: "/tmp/listscope", RepoURL: workspaceURL}

	if res := GetListPosts(ws, "scope-list", &GetPostsOptions{}); !res.Success || len(res.Data) != 2 {
		t.Errorf("list posts = %+v, want the two posts of the list", res)
	}
	if n := CountListPosts(ws, "scope-list"); n != 2 {
		t.Errorf("CountListPosts = %d, want 2", n)
	}
	cursor := at.Add(30 * time.Minute).Format(time.RFC3339)
	res := GetListPosts(ws, "scope-list", &GetPostsOptions{Cursor: cursor})
	if !res.Success || len(res.Data) != 1 || res.Data[0].Display.CommitHash != "1500000000a1" {
		t.Errorf("list posts before %s = %+v, want the older post alone", cursor, res.Data)
	}
}

// TestCountTimeline_subdirectoryReadsTheListsOfTheRoot: a value of a subdirectory counts the lists that the git root keys.
func TestCountTimeline_subdirectoryReadsTheListsOfTheRoot(t *testing.T) {
	workdir := initWorkspace(t)
	sub := filepath.Join(workdir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const followedURL = "https://github.com/countroot/followed"
	seedList(t, "root-list", gitmsg.ReadWorkspace(workdir).CommonDir, followedURL)
	seedSocialRow(t, SocialItem{RepoURL: followedURL, Hash: "c00000000001", Branch: itemsTestBranch, Type: "post"}, "a@example.com", time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC))
	if n := CountTimeline(gitmsg.ReadWorkspace(sub)); n != 1 {
		t.Errorf("CountTimeline from a subdirectory = %d, want the post of the list of the git root", n)
	}
}

// TestNotifications_ownCommentElsewhere: a comment of the user from another repository on a workspace post gives no notification.
func TestNotifications_ownCommentElsewhere(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, otherURL, me = "https://github.com/owncomment/ws", "https://github.com/owncomment/other", "me@example.com"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	seedSocialRow(t, SocialItem{RepoURL: workspaceURL, Hash: "0c0000000001", Branch: itemsTestBranch, Type: "post"}, me, at)
	seedSocialRow(t, commentOn(otherURL, "0c0000000002", workspaceURL, "0c0000000001"), me, at.Add(time.Hour))
	seedSocialRow(t, commentOn(otherURL, "0c0000000003", workspaceURL, "0c0000000001"), "b@example.com", at.Add(2*time.Hour))
	dir := t.TempDir()
	notifs, err := getNotifications(gitmsg.Workspace{Dir: dir, Root: dir, CommonDir: dir, RepoURL: workspaceURL, Email: me}, notificationFilter{})
	if err != nil {
		t.Fatalf("getNotifications: %v", err)
	}
	if len(notifs) != 1 || notifs[0].Item == nil || notifs[0].Item.Display.CommitHash != "0c0000000003" {
		t.Errorf("notifications = %+v, want the comment of the other user alone", notifs)
	}
}

// TestTimeline_followerMark: a timeline post of a repository that follows the workspace has the follower mark.
func TestTimeline_followerMark(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, followerURL = "https://github.com/tlfollow/ws", "https://github.com/tlfollow/follower"
	seedList(t, "tl-list", "/tmp/tlfollow", followerURL)
	seedSocialRow(t, SocialItem{RepoURL: followerURL, Hash: "f00000000001", Branch: itemsTestBranch, Type: "post"}, "a@example.com", time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC))
	ws := gitmsg.Workspace{RepoURL: workspaceURL, Root: "/tmp/tlfollow", CommonDir: "/tmp/tlfollow"}
	if err := insertFollower(ws, protocol.CommitKey{RepoURL: followerURL}, "tl-list", time.Now()); err != nil {
		t.Fatalf("insertFollower: %v", err)
	}
	res := GetTimelinePosts(ws, &GetPostsOptions{SkipUnpushed: true})
	if !res.Success || len(res.Data) != 1 || !res.Data[0].Display.FollowsYou {
		t.Errorf("timeline = %+v, want the post of the follower with the follower mark", res.Data)
	}
}
