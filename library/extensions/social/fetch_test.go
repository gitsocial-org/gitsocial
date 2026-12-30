// fetch_test.go - Tests for fetch wrapper functions
package social

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestSocialProcessors_returnsSlice(t *testing.T) {
	procs := Processors()
	if len(procs) != 1 {
		t.Errorf("Processors() returned %d, want 1", len(procs))
	}
	if procs[0] == nil {
		t.Error("Processors()[0] should not be nil")
	}
}

func TestSocialHooks_returnsSlice(t *testing.T) {
	hooks := Hooks()
	if len(hooks) != 2 {
		t.Errorf("Hooks() returned %d, want 2", len(hooks))
	}
	for i, h := range hooks {
		if h == nil {
			t.Errorf("Hooks()[%d] should not be nil", i)
		}
	}
}

func TestCheckIfRepoFollowsWorkspace_emptyWorkspace(t *testing.T) {
	// Should return immediately when workspaceURL is empty
	checkIfRepoFollowsWorkspace(gitmsg.Workspace{}, "/nonexistent", "https://github.com/a/b", "main")
}

func TestSyncListToCache(t *testing.T) {
	setupTestDB(t)
	list := List{
		ID:           "test-list",
		Name:         "Test List",
		Version:      "0.1.0",
		Repositories: []string{"https://github.com/a/b#branch:main"},
	}
	// syncListsToCache logs warnings but doesn't fail
	syncListsToCache(gitmsg.ReadWorkspace("/tmp/test"), []List{list})
}

func TestProcessSocialCommit_withVirtualRefs(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/virtref"
	hash := "aa0012345678"
	branch := "gitmsg/social"
	ts := time.Now().UTC().Format(time.RFC3339)
	header := protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}}
	refs := []protocol.Ref{{
		Ext:      "social",
		Author:   "Remote",
		Email:    "remote@t.com",
		Time:     ts,
		Ref:      "#commit:ff0011223344@" + branch,
		V:        "0.1.0",
		Fields:   map[string]string{"type": "post"},
		Metadata: "> Quoted content from remote",
	}}
	content := testutil.Must(protocol.FormatMessage("A post", header, refs))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
		AuthorName: "Test", AuthorEmail: "test@t.com",
		Message: content, Timestamp: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processSocialCommit(gc, msg, protocol.RepoID(repoURL), branch)
	count, _ := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE hash = ? AND is_virtual = 1`,
			"ff0011223344").Scan(&c)
		return c, err
	})
	if count != 1 {
		t.Errorf("expected 1 virtual commit, got %d", count)
	}
}

func TestProcessSocialCommit_originalWithLocalRef(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/localref"
	hash := "bb0012345678"
	branch := "gitmsg/social"
	header := protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{
		"type":     "comment",
		"original": "#commit:abc012345678@main",
	}}
	content := testutil.Must(protocol.FormatMessage("Nice!", header, nil))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
		AuthorName: "Test", AuthorEmail: "test@t.com",
		Message: content, Timestamp: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processSocialCommit(gc, msg, protocol.RepoID(repoURL), branch)
	item, err := cache.QueryLocked(func(db *sql.DB) (SocialItem, error) {
		var s SocialItem
		err := db.QueryRow(`SELECT original_repo_url, COALESCE(original_hash, ''), COALESCE(original_branch, '') FROM social_items WHERE repo_url = ? AND hash = ? AND branch = ?`,
			repoURL, hash, branch).Scan(&s.OriginalRepoURL, &s.OriginalHash, &s.OriginalBranch)
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.OriginalHash == "" {
		t.Error("OriginalHash should be valid")
	}
}

func TestProcessSocialCommit_replyToRef(t *testing.T) {
	setupTestDB(t)
	repoURL := "https://github.com/test/rplyref"
	hash := "cc0012345678"
	branch := "gitmsg/social"
	header := protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{
		"type":     "comment",
		"original": "#commit:abc012345678@main",
		"reply-to": "#commit:def012345678@main",
	}}
	content := testutil.Must(protocol.FormatMessage("Reply", header, nil))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
		AuthorName: "Test", AuthorEmail: "test@t.com",
		Message: content, Timestamp: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	msg := protocol.ParseMessage(content)
	if msg == nil {
		t.Fatal("ParseMessage returned nil")
	}
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processSocialCommit(gc, msg, protocol.RepoID(repoURL), branch)
	item, err := cache.QueryLocked(func(db *sql.DB) (SocialItem, error) {
		var s SocialItem
		err := db.QueryRow(`SELECT COALESCE(reply_to_repo_url, ''), COALESCE(reply_to_hash, '') FROM social_items WHERE repo_url = ? AND hash = ? AND branch = ?`,
			repoURL, hash, branch).Scan(&s.ReplyTo.RepoURL, &s.ReplyTo.Hash)
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.ReplyTo.Hash == "" {
		t.Error("ReplyTo.Hash should be valid")
	}
}

func TestCheckIfRepoFollowsWorkspace_noLists(t *testing.T) {
	// Non-existent storage dir - should not panic
	checkIfRepoFollowsWorkspace(gitmsg.Workspace{RepoURL: "https://github.com/workspace"}, "/nonexistent/path", "https://github.com/a/b", "main")
}

func TestSyncListToCache_multipleRepos(t *testing.T) {
	setupTestDB(t)
	list := List{
		ID:      "multi-repo-list",
		Name:    "Multi",
		Version: "0.1.0",
		Repositories: []string{
			"https://github.com/a/b#branch:main",
			"https://github.com/c/d#branch:dev",
		},
	}
	syncListsToCache(gitmsg.ReadWorkspace("/tmp/multi"), []List{list})
}

func TestCacheExternalRepoLists_noLists(t *testing.T) {
	// Non-existent storage dir - should not panic
	cacheExternalRepoLists(gitmsg.Workspace{}, "/nonexistent/path", "https://github.com/a/b", "")
}

// listsFromSubdirectory makes a workspace with one list of one repository, and gives the value of the workspace in a subdirectory of it.
func listsFromSubdirectory(t *testing.T) (root string, sub gitmsg.Workspace, list List) {
	t.Helper()
	root = initWorkspace(t)
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := git.ExecGit(root, []string{"config", "user.email", "me@test.com"}); err != nil {
		t.Fatal(err)
	}
	list = List{ID: "sub-list", Name: "Sub", Version: "0.1.0", Repositories: []string{"https://github.com/sub/repo#branch:main"}}
	return root, gitmsg.ReadWorkspace(dir), list
}

// TestSyncListsToCache_subdirectoryKeysTheRoot: a workspace sync from a subdirectory stores the lists under the common git directory of the root, where the timeline reads them.
func TestSyncListsToCache_subdirectoryKeysTheRoot(t *testing.T) {
	root, sub, list := listsFromSubdirectory(t)
	if err := gitmsg.WriteList(root, socialExtension, list.ID, gitmsg.ListData{ID: list.ID, Name: list.Name, Version: list.Version, Repositories: list.Repositories}); err != nil {
		t.Fatal(err)
	}
	SyncWorkspaceLists(sub)
	ids, err := cache.GetListIDs(gitmsg.ReadWorkspace(root).CommonDir)
	if err != nil || !slices.Contains(ids, list.ID) {
		t.Errorf("GetListIDs(git directory of the root) = %v, %v, want %s", ids, err, list.ID)
	}
}

// TestListReaders_subdirectoryReadsTheRoot: after a fetch stored the lists under the common git directory, the activity and the thread notifications in a subdirectory read them.
func TestListReaders_subdirectoryReadsTheRoot(t *testing.T) {
	_, sub, list := listsFromSubdirectory(t)
	syncListsToCache(sub, []List{list})
	repos, err := listRepositories(sub)
	if err != nil || !slices.Equal(repos, []protocol.RepoID{"https://github.com/sub/repo"}) {
		t.Errorf("listRepositories(sub) = %v, %v, want the list repository", repos, err)
	}
	post := protocol.CommitKey{RepoURL: "https://github.com/sub/repo", Hash: "b0b000000001"}
	insertListThreadCommit(t, post, "a@test.com", nil)
	insertListThreadCommit(t, protocol.CommitKey{RepoURL: sub.RepoURL, Hash: "b0b000000002"}, sub.Email, &post)
	insertListThreadCommit(t, protocol.CommitKey{RepoURL: "https://github.com/other/repo", Hash: "b0b000000003"}, "b@test.com", &post)
	notifs, err := getNotifications(sub, notificationFilter{})
	if err != nil {
		t.Fatalf("getNotifications(sub) error = %v", err)
	}
	if !slices.ContainsFunc(notifs, func(n Notification) bool { return n.Item != nil && n.Item.Display.CommitHash == "b0b000000003" }) {
		t.Errorf("getNotifications(sub) = %+v, want the comment of b in the thread of the user", notifs)
	}
}

// insertListThreadCommit caches a commit of key by email, as a comment on original when it is not nil, else as a post.
func insertListThreadCommit(t *testing.T, key protocol.CommitKey, email string, original *protocol.CommitKey) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: key.Hash, RepoURL: key.RepoURL, Branch: itemsTestBranch,
		AuthorName: email, AuthorEmail: email, Message: "text " + key.Hash,
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	item := SocialItem{RepoURL: key.RepoURL, Hash: key.Hash, Branch: itemsTestBranch, Type: "post"}
	if original != nil {
		item.Type, item.OriginalRepoURL, item.OriginalHash, item.OriginalBranch = "comment", sql.Null[protocol.RepoID]{V: original.RepoURL, Valid: true}, original.Hash, itemsTestBranch
	}
	if err := InsertSocialItem(item); err != nil {
		t.Fatal(err)
	}
}

// TestExternalLists_stampsTheTimeOfTheValue: a list of a fetched repository is stored with the time of the value.
func TestExternalLists_stampsTheTimeOfTheValue(t *testing.T) {
	setupTestDB(t)
	const repoURL = "https://github.com/extstamp/repo"
	cacheDir := t.TempDir()
	storageDir := storage.GetStorageDir(cacheDir, repoURL)
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "--bare", "-q"}, {"config", "user.name", "T"}, {"config", "user.email", "t@example.com"}} {
		if _, err := git.ExecGit(storageDir, args); err != nil {
			t.Fatal(err)
		}
	}
	if err := gitmsg.WriteList(storageDir, socialExtension, "ext-list", gitmsg.ListData{ID: "ext-list", Name: "Ext", Version: "0.1.0", Repositories: []string{"https://github.com/extstamp/member#branch:main"}}); err != nil {
		t.Fatalf("WriteList: %v", err)
	}
	ws := gitmsg.Workspace{Now: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}
	cacheExternalRepoLists(ws, storageDir, repoURL, "")
	lists, err := cache.GetExternalRepoLists(repoURL)
	if err != nil || len(lists) != 1 || !lists[0].CachedAt.Equal(ws.Now) {
		t.Errorf("external lists = %+v, %v, want one list with the time %v", lists, err, ws.Now)
	}
}

// cloneWithOrigin makes a workspace with a bare origin that holds its branches, and returns the workspace and the origin.
func cloneWithOrigin(t *testing.T) (string, string) {
	t.Helper()
	dir := cloneFixture(t)
	origin := t.TempDir()
	for _, step := range []struct {
		dir  string
		args []string
	}{{origin, []string{"init", "--bare", "-q"}}, {dir, []string{"remote", "add", "origin", origin}}, {dir, []string{"push", "-q", "origin", "--all"}}, {dir, []string{"fetch", "-q", "origin"}}} {
		if _, err := git.ExecGit(step.dir, step.args); err != nil {
			t.Fatalf("git %v: %v", step.args, err)
		}
	}
	return dir, origin
}

// followList makes a list in a workspace with one member on main, and does not push it.
func followList(t *testing.T, dir, listID, member string) {
	t.Helper()
	ws := gitmsg.ReadWorkspace(dir)
	if res := CreateList(ws, listID, listID); !res.Success {
		t.Fatal(res.Error.Message)
	}
	if res, _ := AddRepositoryToList(ws, listID, member, "main", false); !res.Success {
		t.Fatal(res.Error.Message)
	}
}

// TestFetch_followerThatIsAWorkspace: a list member that is a workspace of the cache and lists the workspace in a list that it did not push is a follower after the fetch.
func TestFetch_followerThatIsAWorkspace(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestDB(t)
	other, otherOrigin := cloneWithOrigin(t)
	own, _ := cloneWithOrigin(t)
	ownWs := gitmsg.ReadWorkspace(own)
	followList(t, other, "follow", string(ownWs.RepoURL))
	if err := syncWorkspace(other); err != nil {
		t.Fatal(err)
	}
	followList(t, own, "reading", otherOrigin)
	if _, res := Fetch(gitmsg.ReadWorkspace(own), t.TempDir(), nil); !res.Success || len(res.Data.Errors) != 0 || len(res.Data.Clones) != 1 {
		t.Fatalf("Fetch() = %+v, want the clone of the member", res)
	}
	followers, err := GetFollowers(gitmsg.ReadWorkspace(own))
	if want := gitmsg.ReadWorkspace(other).RepoURL; err != nil || !slices.Contains(followers, want) {
		t.Errorf("followers = %v, %v, want %s", followers, err, want)
	}
}

// TestWindowFetch_listsOfTheCloneMakeNoStore: the window fetch of the TUI reads the lists of a repository that is a workspace of the cache from its clone, and makes no store.
func TestWindowFetch_listsOfTheCloneMakeNoStore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestDB(t)
	other, otherOrigin := cloneWithOrigin(t)
	followList(t, other, "local-list", "https://example.com/team/member")
	if err := syncWorkspace(other); err != nil {
		t.Fatal(err)
	}
	identity := gitmsg.ReadWorkspace(other).RepoURL
	cacheDir := t.TempDir()
	if res := fetch.FetchRepositoryRange(gitmsg.ReadWorkspace(cloneFixture(t)), cacheDir, protocol.Address(otherOrigin), "main", "2020-01-01", "", Processors(), Hooks()); !res.Success {
		t.Fatalf("FetchRepositoryRange() = %+v", res)
	}
	if _, err := os.Stat(storage.GetStorageDir(cacheDir, identity)); !os.IsNotExist(err) {
		t.Errorf("a store of the clone exists: %v", err)
	}
	if lists, err := cache.GetExternalRepoLists(identity); err != nil || len(lists) != 1 || lists[0].ListID != "local-list" {
		t.Errorf("external lists of %s = %+v, %v, want the list of the clone", identity, lists, err)
	}
}

// listingSource makes a repository with one commit on main, with no list, and gives its directory and its identity.
func listingSource(t *testing.T) (string, protocol.RepoID) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.name", "Source"}, {"config", "user.email", "source@example.com"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir, protocol.NormalizeURL(dir)
}

// writeSourceList writes a list with one member in a repository.
func writeSourceList(t *testing.T, dir, listID, member string) {
	t.Helper()
	if err := gitmsg.WriteList(dir, socialExtension, listID, gitmsg.ListData{ID: listID, Name: listID, Version: "0.1.0"}); err != nil {
		t.Fatal(err)
	}
	if err := gitmsg.AddListMember(dir, socialExtension, listID, member); err != nil {
		t.Fatal(err)
	}
}

// fetchOwn fetches the members of the lists of a workspace and fails the test on an error.
func fetchOwn(t *testing.T, dir, cacheDir string) {
	t.Helper()
	if _, res := Fetch(gitmsg.ReadWorkspace(dir), cacheDir, nil); !res.Success || len(res.Data.Errors) != 0 {
		t.Fatalf("Fetch() = %+v, want no error", res)
	}
}

// TestFollowers_unfollowRemovesTheRow: a repository that removes the workspace from its list is no follower after the next fetch.
func TestFollowers_unfollowRemovesTheRow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestDB(t)
	own, _ := cloneWithOrigin(t)
	src, id := listingSource(t)
	member := string(gitmsg.ReadWorkspace(own).RepoURL) + "#branch:main"
	writeSourceList(t, src, "follow", member)
	followList(t, own, "reading", src)
	cacheDir := t.TempDir()
	fetchOwn(t, own, cacheDir)
	if followers, err := GetFollowers(gitmsg.ReadWorkspace(own)); err != nil || !slices.Contains(followers, id) {
		t.Fatalf("followers after the follow = %v, %v, want %s", followers, err, id)
	}
	if err := gitmsg.RemoveListMember(src, socialExtension, "follow", member); err != nil {
		t.Fatal(err)
	}
	fetchOwn(t, own, cacheDir)
	if followers, err := GetFollowers(gitmsg.ReadWorkspace(own)); err != nil || slices.Contains(followers, id) {
		t.Errorf("followers after the remove = %v, %v, want no %s", followers, err, id)
	}
}

// TestExternalLists_deletedListLeavesTheCache: a list that a followed repository deletes leaves its cached lists at the next fetch.
func TestExternalLists_deletedListLeavesTheCache(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestDB(t)
	own, _ := cloneWithOrigin(t)
	src, id := listingSource(t)
	writeSourceList(t, src, "one", "https://example.com/team/first#branch:main")
	writeSourceList(t, src, "two", "https://example.com/team/second#branch:main")
	followList(t, own, "reading", src)
	cacheDir := t.TempDir()
	fetchOwn(t, own, cacheDir)
	if lists, err := cache.GetExternalRepoLists(id); err != nil || len(lists) != 2 {
		t.Fatalf("lists of %s after the first fetch = %+v, %v, want two", id, lists, err)
	}
	if err := gitmsg.DeleteList(src, socialExtension, "two"); err != nil {
		t.Fatal(err)
	}
	fetchOwn(t, own, cacheDir)
	if lists, err := cache.GetExternalRepoLists(id); err != nil || len(lists) != 1 || lists[0].ListID != "one" || len(lists[0].Repositories) != 1 {
		t.Errorf("lists of %s after the delete = %+v, %v, want the list one with its member", id, lists, err)
	}
}

// followedListingSource fetches a source that lists the workspace in its list follow, then deletes its store and moves its remote away, so the next fetch gets no answer from an empty store.
func followedListingSource(t *testing.T) (string, protocol.Address, protocol.RepoID, string) {
	t.Helper()
	setupTestDB(t)
	own, _ := cloneWithOrigin(t)
	src, id := listingSource(t)
	writeSourceList(t, src, "follow", string(gitmsg.ReadWorkspace(own).RepoURL)+"#branch:main")
	followList(t, own, "reading", src)
	cacheDir := t.TempDir()
	fetchOwn(t, own, cacheDir)
	if err := os.RemoveAll(storage.GetStorageDir(cacheDir, id)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(src, src+".gone"); err != nil {
		t.Fatal(err)
	}
	return own, protocol.Address(src), id, cacheDir
}

// checkListRowsStay fails the test when the follower row or the cached list of the source is gone.
func checkListRowsStay(t *testing.T, own string, id protocol.RepoID) {
	t.Helper()
	if followers, err := GetFollowers(gitmsg.ReadWorkspace(own)); err != nil || !slices.Contains(followers, id) {
		t.Errorf("followers = %v, %v, want %s", followers, err, id)
	}
	if lists, err := cache.GetExternalRepoLists(id); err != nil || len(lists) != 1 || lists[0].ListID != "follow" {
		t.Errorf("lists of %s = %+v, %v, want the list follow", id, lists, err)
	}
}

// TestListRows_failedFetchKeepsThem: a fetch that gets no answer and has an empty store keeps the follower row and the cached lists of the source.
func TestListRows_failedFetchKeepsThem(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	own, _, id, cacheDir := followedListingSource(t)
	if _, res := Fetch(gitmsg.ReadWorkspace(own), cacheDir, nil); len(res.Data.Errors) != 1 {
		t.Fatalf("Fetch() = %+v, want the error of the source", res)
	}
	checkListRowsStay(t, own, id)
}

// TestListRows_windowFetchWithNoRemoteKeepsThem: the fetch of the TUI repository view of a source with no store and no remote keeps its follower row and its cached lists.
func TestListRows_windowFetchWithNoRemoteKeepsThem(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	own, address, id, cacheDir := followedListingSource(t)
	ws := gitmsg.ReadWorkspace(own)
	if res := fetch.FetchRepositoryRange(ws, cacheDir, address, "main", "2020-01-01", "", Processors(), Hooks()); res.Success {
		t.Fatalf("FetchRepositoryRange() = %+v, want an error", res)
	}
	checkListRowsStay(t, own, id)
}

// TestListHooks_unreadableListKeepsTheRows: the hooks after a fetch keep the follower row and the cached lists when a list of the store cannot be read.
func TestListHooks_unreadableListKeepsTheRows(t *testing.T) {
	setupTestDB(t)
	storageDir := t.TempDir()
	for _, args := range [][]string{{"init", "--bare", "-q"}, {"config", "user.name", "T"}, {"config", "user.email", "t@example.com"}} {
		if _, err := git.ExecGit(storageDir, args); err != nil {
			t.Fatal(err)
		}
	}
	ws := gitmsg.Workspace{RepoURL: "https://example.com/team/own", Now: time.Now()}
	const repoURL = "https://example.com/team/source"
	writeSourceList(t, storageDir, "follow", string(ws.RepoURL)+"#branch:main")
	for _, hook := range Hooks() {
		hook(ws, storageDir, repoURL, "main")
	}
	out, err := git.ExecGit(storageDir, []string{"for-each-ref", "--format=%(objectname)", "refs/gitmsg/social/lists/follow/items/"})
	if err != nil {
		t.Fatal(err)
	}
	tip := strings.TrimSpace(out.Stdout)
	if err := os.Remove(filepath.Join(storageDir, "objects", tip[:2], tip[2:])); err != nil {
		t.Fatalf("remove the tip object: %v", err)
	}
	for _, hook := range Hooks() {
		hook(ws, storageDir, repoURL, "main")
	}
	if followers, err := GetFollowers(ws); err != nil || !slices.Contains(followers, repoURL) {
		t.Errorf("followers = %v, %v, want %s", followers, err, repoURL)
	}
	if lists, err := cache.GetExternalRepoLists(repoURL); err != nil || len(lists) != 1 {
		t.Errorf("lists = %+v, %v, want the list follow", lists, err)
	}
}
