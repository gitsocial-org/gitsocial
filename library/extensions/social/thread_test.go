// thread_test.go - Tests for comment reading, thread building and comment tree sorting
package social

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// queryPlan returns the EXPLAIN QUERY PLAN lines SQLite reports for a query.
func queryPlan(tb testing.TB, query string, args ...interface{}) []string {
	tb.Helper()
	lines, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				return nil, err
			}
			out = append(out, detail)
		}
		return out, rows.Err()
	})
	if err != nil {
		tb.Fatalf("EXPLAIN QUERY PLAN error = %v", err)
	}
	return lines
}

// TestGetComments_plan pins invariant 3: the comment reader seeks idx_social_original.
func TestGetComments_plan(t *testing.T) {
	setupTestDB(t)
	plan := strings.Join(queryPlan(t, commentsQuery, "", itemsTestRepoURL, "plan00000001"), "\n")
	if !strings.Contains(plan, "idx_social_original") {
		t.Errorf("plan does not use idx_social_original:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN core_commits") {
		t.Errorf("plan scans core_commits:\n%s", plan)
	}
}

// threadPlanIndexes are the seeks the thread reader relies on: the reply walk, the originals, the commit rows.
var threadPlanIndexes = []string{"idx_social_reply_to", "idx_social_original", "sqlite_autoindex_core_commits_1"}

// TestGetThread_plan pins the thread reader's seeks and its freedom from a core_commits scan.
func TestGetThread_plan(t *testing.T) {
	setupTestDB(t)
	cases := []struct {
		name     string
		forkURLs []protocol.RepoID
	}{
		{"root only", nil},
		{"widened to forks", []protocol.RepoID{"https://github.com/fork/one", "https://github.com/fork/two"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matchURLs := uniqueURLs(itemsTestRepoURL, tc.forkURLs)
			args := []interface{}{itemsTestRepoURL, "plan00000001", itemsTestRepoURL, "plan00000001", "plan00000001"}
			for _, u := range matchURLs {
				args = append(args, u)
			}
			args = append(args, "")
			plan := strings.Join(queryPlan(t, threadQuery(len(matchURLs)), args...), "\n")
			for _, index := range threadPlanIndexes {
				if !strings.Contains(plan, index) {
					t.Errorf("plan does not use %s:\n%s", index, plan)
				}
			}
			if strings.Contains(plan, "SCAN core_commits") {
				t.Errorf("plan scans core_commits:\n%s", plan)
			}
		})
	}
}

// TestGetComments_writePath reads a thread written through CreatePost, CreateComment and RetractPost.
func TestGetComments_writePath(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "Root post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "First", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	nested := CreateComment(gitmsg.ReadWorkspace(workdir), comment.Data.ID, "Nested", nil)
	if !nested.Success {
		t.Fatalf("CreateComment(nested) failed: %s", nested.Error.Message)
	}

	posts, err := GetComments(protocol.CommitKey{RepoURL: post.Data.Repository, Hash: post.Data.Display.CommitHash}, post.Data.ID)
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("GetComments() = %d posts, want 2", len(posts))
	}
	if posts[0].Content != "First" || posts[0].Depth != 1 {
		t.Errorf("first post = %q at depth %d, want \"First\" at depth 1", posts[0].Content, posts[0].Depth)
	}
	if posts[1].Content != "Nested" || posts[1].Depth != 2 {
		t.Errorf("second post = %q at depth %d, want \"Nested\" at depth 2", posts[1].Content, posts[1].Depth)
	}

	if r := RetractPost(gitmsg.ReadWorkspace(workdir), nested.Data.ID); !r.Success {
		t.Fatalf("RetractPost(nested) failed: %s", r.Error.Message)
	}
	posts, err = GetComments(protocol.CommitKey{RepoURL: post.Data.Repository, Hash: post.Data.Display.CommitHash}, post.Data.ID)
	if err != nil {
		t.Fatalf("GetComments() after retraction error = %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("GetComments() after retraction = %d posts, want 1", len(posts))
	}
	if posts[0].Content != "First" {
		t.Errorf("remaining post = %q, want \"First\"", posts[0].Content)
	}
}

// TestGetComments_withoutBranch reads a comment in another repository whose original names no branch, under a root that names one.
func TestGetComments_withoutBranch(t *testing.T) {
	setupTestDB(t)
	origRepo := "https://github.com/orig/filter"
	origHash := "0bb000000001"
	insertItemsTestCommit(t, origRepo, origHash)
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(origRepo), Hash: origHash, Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "0bb000000002")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "0bb000000002", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: protocol.RepoID(origRepo), Valid: true},
		OriginalHash:    origHash,
	})

	for _, rootRef := range []string{origRepo + "#commit:" + origHash, origRepo + "#commit:" + origHash + "@" + itemsTestBranch} {
		posts, err := GetComments(protocol.CommitKey{RepoURL: protocol.RepoID(origRepo), Hash: origHash}, rootRef)
		if err != nil {
			t.Fatalf("GetComments(%s) error = %v", rootRef, err)
		}
		if len(posts) != 1 {
			t.Errorf("GetComments(%s) = %d posts, want 1", rootRef, len(posts))
		}
	}
}

// movedFromBranch is the branch a moved commit had before its home moved to itemsTestBranch.
const movedFromBranch = "feature/x"

// insertMovedCommit caches a commit under movedFromBranch, stale, and under itemsTestBranch, live.
func insertMovedCommit(t *testing.T, repoURL, hash string) {
	t.Helper()
	for _, branch := range []string{movedFromBranch, itemsTestBranch} {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
			AuthorName: "Coder", AuthorEmail: "coder@test.com", Message: "Code change",
			Timestamp: time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatalf("InsertCommits(%s@%s) error = %v", hash, branch, err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-21T00:00:00Z' WHERE repo_url = ? AND hash = ? AND branch = ?`,
			repoURL, hash, movedFromBranch)
		return err
	}); err != nil {
		t.Fatalf("mark %s@%s stale: %v", hash, movedFromBranch, err)
	}
}

// insertCommentOn caches a comment whose original names the target on originalBranch.
func insertCommentOn(t *testing.T, hash, targetRepoURL, targetHash, originalBranch string) {
	t.Helper()
	insertItemsTestCommit(t, itemsTestRepoURL, hash)
	if err := InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: hash, Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: protocol.RepoID(targetRepoURL), Valid: true},
		OriginalHash:    targetHash,
		OriginalBranch:  originalBranch,
	}); err != nil {
		t.Fatalf("InsertSocialItem(%s) error = %v", hash, err)
	}
}

// TestGetComments_movedCommit pins invariant 1: each branch value of the reference lists under the live row.
func TestGetComments_movedCommit(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/moved/comments"
	insertMovedCommit(t, repo, "c0de00000001")
	insertCommentOn(t, "c0de00000002", repo, "c0de00000001", movedFromBranch)
	insertCommentOn(t, "c0de00000003", repo, "c0de00000001", itemsTestBranch)

	liveRoot := protocol.CreateRef(protocol.RefTypeCommit, "c0de00000001", protocol.RepoID(repo), itemsTestBranch)
	posts, err := GetComments(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "c0de00000001"}, liveRoot)
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("GetComments() = %d posts, want both comments", len(posts))
	}
	for _, p := range posts {
		if p.Depth != 1 {
			t.Errorf("comment %s depth = %d, want 1 under the live root", p.ID, p.Depth)
		}
	}
}

// TestGetComments_sameHashTwoRepos pins invariant 15: one hash in two repositories is two targets.
func TestGetComments_sameHashTwoRepos(t *testing.T) {
	setupTestDB(t)
	repoA := "https://github.com/same/a"
	repoB := "https://github.com/same/b"
	insertItemsTestCommit(t, repoA, "5a3e00000001")
	insertItemsTestCommit(t, repoB, "5a3e00000001")
	insertCommentOn(t, "5a3e00000002", repoA, "5a3e00000001", itemsTestBranch)
	insertCommentOn(t, "5a3e00000003", repoB, "5a3e00000001", itemsTestBranch)

	posts, err := GetComments(protocol.CommitKey{RepoURL: protocol.RepoID(repoA), Hash: "5a3e00000001"}, protocol.CreateRef(protocol.RefTypeCommit, "5a3e00000001", protocol.RepoID(repoA), itemsTestBranch))
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	if len(posts) != 1 || posts[0].Display.CommitHash != "5a3e00000002" {
		t.Errorf("GetComments(repo a) = %+v, want only the comment on repo a", posts)
	}
}

// TestGetThread_movedRoot pins invariant 2: the old and the new branch open one thread with the live root.
func TestGetThread_movedRoot(t *testing.T) {
	workdir := initWorkspace(t)
	repo := "https://github.com/moved/thread"
	insertMovedCommit(t, repo, "7d0000000001")
	insertCommentOn(t, "7d0000000002", repo, "7d0000000001", movedFromBranch)
	insertCommentOn(t, "7d0000000003", repo, "7d0000000001", itemsTestBranch)

	threads := make([][]Post, 0, 2)
	for _, branch := range []string{movedFromBranch, itemsTestBranch} {
		res := GetThread(gitmsg.Workspace{Dir: workdir}, protocol.CreateRef(protocol.RefTypeCommit, "7d0000000001", protocol.RepoID(repo), branch))
		if !res.Success {
			t.Fatalf("GetThread(@%s) failed: %s", branch, res.Error.Message)
		}
		threads = append(threads, res.Data)
	}
	for i, thread := range threads {
		if len(thread) != 3 {
			t.Fatalf("thread %d = %d posts, want the root and both comments", i, len(thread))
		}
		if thread[0].Branch != itemsTestBranch || thread[0].IsStale {
			t.Errorf("thread %d root = %s stale=%v, want the live row", i, thread[0].ID, thread[0].IsStale)
		}
		for j := range thread {
			if thread[j].ID != threads[0][j].ID {
				t.Errorf("thread %d post %d = %s, want %s", i, j, thread[j].ID, threads[0][j].ID)
			}
		}
	}
}

// TestGetParentChain_movedOriginal pins invariant 4: the chain ends at the live row of the original.
func TestGetParentChain_movedOriginal(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/moved/chain"
	insertMovedCommit(t, repo, "9a0000000001")
	insertCommentOn(t, "9a0000000002", repo, "9a0000000001", movedFromBranch)

	parents, err := getParentChain(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "9a0000000002"})
	if err != nil {
		t.Fatalf("getParentChain() error = %v", err)
	}
	if len(parents) != 1 {
		t.Fatalf("getParentChain() = %d parents, want 1", len(parents))
	}
	if parents[0].Branch != itemsTestBranch || parents[0].IsStale {
		t.Errorf("parent = %s@%s stale=%v, want the live row", parents[0].Hash, parents[0].Branch, parents[0].IsStale)
	}
}

// TestCreateComment_namesLiveHome pins invariant 13: a comment through an old reference names the live home.
func TestCreateComment_namesLiveHome(t *testing.T) {
	workdir := initWorkspace(t)
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	insertMovedCommit(t, string(repoURL), "e1e000000001")

	res := CreateComment(gitmsg.ReadWorkspace(workdir), protocol.CreateRef(protocol.RefTypeCommit, "e1e000000001", repoURL, movedFromBranch), "Nice change", nil)
	if !res.Success {
		t.Fatalf("CreateComment() failed: %s", res.Error.Message)
	}
	if got := res.Data.Original; got == nil || got.Branch != itemsTestBranch {
		t.Errorf("original = %+v, want the live home %q", got, itemsTestBranch)
	}
}

func TestSortThreadTree_empty(t *testing.T) {
	result := sortThreadTree("root-id", nil)
	if len(result) != 0 {
		t.Errorf("sortThreadTree(empty) = %d items, want 0", len(result))
	}
}

func TestSortThreadTree_noChildren(t *testing.T) {
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "root-id"}, Content: "Root post"},
	}
	result := sortThreadTree("root-id", posts)
	if len(result) != 0 {
		t.Errorf("sortThreadTree(root only) = %d items, want 0 (root excluded)", len(result))
	}
}

func TestSortThreadTree_directChildren(t *testing.T) {
	now := time.Now()
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001"}, Content: "Root"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Timestamp: now.Add(-1 * time.Hour)}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Content: "First"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000003", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Content: "Second"},
	}

	result := sortThreadTree("#commit:aa0000000001", posts)
	if len(result) != 2 {
		t.Fatalf("sortThreadTree() = %d items, want 2", len(result))
	}
	for _, r := range result {
		if r.Depth != 1 {
			t.Errorf("Direct children should have depth 1, got %d", r.Depth)
		}
	}
}

func TestSortThreadTree_nestedChildren(t *testing.T) {
	now := time.Now()
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001"}, Content: "Root"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Timestamp: now.Add(-1 * time.Hour)}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Content: "Comment"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000004", Timestamp: now}, ReplyTo: &protocol.ResolvedRef{Hash: "aa0000000002"}, Content: "Reply"},
	}

	result := sortThreadTree("#commit:aa0000000001", posts)
	if len(result) != 2 {
		t.Fatalf("sortThreadTree() = %d items, want 2", len(result))
	}
	if result[0].Depth != 1 {
		t.Errorf("First item depth = %d, want 1", result[0].Depth)
	}
	if result[1].Depth != 2 {
		t.Errorf("Second item depth = %d, want 2", result[1].Depth)
	}
}

func TestSortThreadTree_reposts_not_grouped(t *testing.T) {
	now := time.Now()
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001"}, Content: "Root"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000005", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Type: PostTypeRepost, Content: ""},
	}

	result := sortThreadTree("#commit:aa0000000001", posts)
	// Reposts with Original set but Type=repost are excluded from children grouping
	if len(result) != 0 {
		t.Errorf("sortThreadTree() should not include reposts as children, got %d", len(result))
	}
}

func TestSortThreadTree_deduplicates(t *testing.T) {
	now := time.Now()
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001"}, Content: "Root"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Content: "Comment"},
		{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Content: "Comment"}, // duplicate
	}

	result := sortThreadTree("#commit:aa0000000001", posts)
	if len(result) != 1 {
		t.Errorf("sortThreadTree() should deduplicate, got %d items, want 1", len(result))
	}
}

func TestNormalizedKey_plainID(t *testing.T) {
	key := normalizedKey("some-plain-id")
	// ParseRef returns {Type: unknown, Value: "some-plain-id"}, so normalizedKey returns the value with no repository
	if want := (protocol.CommitKey{Hash: "some-plain-id"}); key != want {
		t.Errorf("normalizedKey(plain) = %+v, want %+v", key, want)
	}
}

func TestNormalizedKey_refWithHash(t *testing.T) {
	key := normalizedKey("#commit:abc123def456@gitmsg/social")
	// ParseRef extracts the hash, truncated to 12 chars; the key drops the branch
	want := protocol.CommitKey{Hash: "abc123def456"}
	if key != want {
		t.Errorf("normalizedKey(local ref) = %+v, want %+v", key, want)
	}
}

func TestNormalizedKey_fullRef(t *testing.T) {
	key := normalizedKey("https://github.com/user/repo#commit:abc123def456@gitmsg/social")
	if want := (protocol.CommitKey{RepoURL: "https://github.com/user/repo", Hash: "abc123def456"}); key != want {
		t.Errorf("normalizedKey(full ref) = %+v, want %+v", key, want)
	}
}

// TestNormalizedKey_repositoryPartNotNormalized: a full reference with another spelling of the repository and a branch that ParseRef does not read keys the identity and the hash.
func TestNormalizedKey_repositoryPartNotNormalized(t *testing.T) {
	key := normalizedKey("https://GitHub.com/user/repo.git#commit:abc123def4567890@feat+x")
	if want := (protocol.CommitKey{RepoURL: "https://github.com/user/repo", Hash: "abc123def456"}); key != want {
		t.Errorf("normalizedKey = %+v, want %+v", key, want)
	}
}

func TestNormalizedKey_samePostDifferentFormat(t *testing.T) {
	// Two refs pointing to the same commit should produce the same key
	local := normalizedKey("#commit:abc123def456@gitmsg/social")
	full := normalizedKey("https://github.com/user/repo#commit:abc123def456@gitmsg/social")
	// They differ because full ref includes the repository
	if local == full {
		t.Error("local and full refs should differ since they have different repo context")
	}
	if other := normalizedKey("https://github.com/user/repo#commit:abc123def456@main"); other != full {
		t.Errorf("normalizedKey(@main) = %+v, want %+v: two branch values name one post", other, full)
	}
}

// TestSortThreadTree_branchAgnostic pins invariant 3: a comment attaches under its root whatever branch its reference names.
func TestSortThreadTree_branchAgnostic(t *testing.T) {
	now := time.Now()
	const repo = "https://github.com/user/repo"
	root := repo + "#commit:aaaa00000001@main"
	child := repo + "#commit:aaaa00000002@gitmsg/social"
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: child, Timestamp: now.Add(-time.Hour)}, Original: &protocol.ResolvedRef{RepoURL: repo, Hash: "aaaa00000001", Branch: "feature/x"}},
		{ItemHead: resolve.ItemHead{ID: repo + "#commit:aaaa00000002@main", Timestamp: now.Add(-time.Hour)}, Original: &protocol.ResolvedRef{RepoURL: repo, Hash: "aaaa00000001", Branch: "feature/x"}, IsStale: true},
		{ItemHead: resolve.ItemHead{ID: repo + "#commit:aaaa00000003@gitmsg/social", Timestamp: now}, Original: &protocol.ResolvedRef{RepoURL: repo, Hash: "aaaa00000001", Branch: "main"}, ReplyTo: &protocol.ResolvedRef{RepoURL: repo, Hash: "aaaa00000002"}},
	}
	result := sortThreadTree(root, posts)
	if len(result) != 2 {
		t.Fatalf("sortThreadTree() = %d posts, want the comment once and its reply", len(result))
	}
	if result[0].ID != child || result[0].Depth != 1 {
		t.Errorf("first = %s at depth %d, want the live %s at depth 1", result[0].ID, result[0].Depth, child)
	}
	if result[1].Depth != 2 {
		t.Errorf("reply depth = %d, want 2", result[1].Depth)
	}
}

func TestNormalizedKey_empty(t *testing.T) {
	key := normalizedKey("")
	// Empty string can't be parsed, returned as-is
	if key != (protocol.CommitKey{}) {
		t.Errorf("normalizedKey('') = %+v, want empty", key)
	}
}

// TestSortThreadTree_oldestFirstThenHashAtEachDepth: the replies of each depth go oldest first, then by hash, whatever their comment counts.
func TestSortThreadTree_oldestFirstThenHashAtEachDepth(t *testing.T) {
	now := time.Now()
	root := "#commit:aa0000000001"
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:bbbb00000001", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Interactions: Interactions{Comments: 10}},
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000002", Timestamp: now}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}},
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000001", Timestamp: now.Add(-time.Hour)}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Interactions: Interactions{Comments: 1}},
		{ItemHead: resolve.ItemHead{ID: "#commit:cccc00000002", Timestamp: now.Add(time.Hour)}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "bbbb00000001"}},
		{ItemHead: resolve.ItemHead{ID: "#commit:cccc00000001", Timestamp: now.Add(time.Hour)}, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "bbbb00000001"}},
	}
	result := sortThreadTree(root, posts)
	got := make([]string, 0, len(result))
	for _, p := range result {
		got = append(got, p.ID+" "+strconv.Itoa(p.Depth))
	}
	want := []string{"#commit:aaaa00000001 1", "#commit:aaaa00000002 1", "#commit:bbbb00000001 1", "#commit:cccc00000001 2", "#commit:cccc00000002 2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("sortThreadTree() = %v, want %v", got, want)
	}
}

// TestSortThreadTree_absentParent: a comment whose reply-to names no post of the input answers the root.
func TestSortThreadTree_absentParent(t *testing.T) {
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000001"}, Type: PostTypeComment, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "dead00000001"}},
	}
	result := sortThreadTree("#commit:aa0000000001", posts)
	if len(result) != 1 || result[0].Depth != 1 {
		t.Fatalf("sortThreadTree() = %+v, want the reply at depth 1", result)
	}
}

// TestSortThreadTree_cycle: each member of a reply-to cycle answers the root, and a reply into the cycle stays under its parent.
func TestSortThreadTree_cycle(t *testing.T) {
	now := time.Now()
	root := "#commit:aa0000000001"
	posts := []Post{
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000001", Timestamp: now}, Type: PostTypeComment, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "aaaa00000002"}},
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000002", Timestamp: now.Add(time.Second)}, Type: PostTypeComment, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "aaaa00000001"}},
		{ItemHead: resolve.ItemHead{ID: "#commit:aaaa00000003", Timestamp: now.Add(2 * time.Second)}, Type: PostTypeComment, Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, ReplyTo: &protocol.ResolvedRef{Hash: "aaaa00000002"}},
	}
	result := sortThreadTree(root, posts)
	got := make([]string, 0, len(result))
	for _, p := range result {
		got = append(got, p.ID+" "+strconv.Itoa(p.Depth))
	}
	want := []string{"#commit:aaaa00000001 1", "#commit:aaaa00000002 1", "#commit:aaaa00000003 2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("sortThreadTree() = %v, want %v", got, want)
	}
}

// TestGetComments_retractedParentKeepsReply: a live reply whose parent is retracted answers the root.
func TestGetComments_retractedParentKeepsReply(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "Root post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "First", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	nested := CreateComment(gitmsg.ReadWorkspace(workdir), comment.Data.ID, "Nested", nil)
	if !nested.Success {
		t.Fatalf("CreateComment(nested) failed: %s", nested.Error.Message)
	}
	if r := RetractPost(gitmsg.ReadWorkspace(workdir), comment.Data.ID); !r.Success {
		t.Fatalf("RetractPost(comment) failed: %s", r.Error.Message)
	}
	posts, err := GetComments(protocol.CommitKey{RepoURL: post.Data.Repository, Hash: post.Data.Display.CommitHash}, post.Data.ID)
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	if len(posts) != 1 || posts[0].Content != "Nested" || posts[0].Depth != 1 {
		t.Fatalf("GetComments() = %+v, want the nested reply at depth 1", posts)
	}
}

// TestCreateComment_authorWithAQuote holds a comment on a post of a git user with a quote in the name to a reference section that parses, with '.
func TestCreateComment_authorWithAQuote(t *testing.T) {
	workdir := initWorkspace(t)
	if _, err := git.ExecGit(workdir, []string{"config", "user.name", `Ann "A" Lee`}); err != nil {
		t.Fatal(err)
	}
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "A comment", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	commit, err := git.GetCommit(workdir, protocol.ParseRef(comment.Data.ID).Value)
	if err != nil {
		t.Fatal(err)
	}
	msg := protocol.ParseMessage(commit.Message)
	if msg == nil || len(msg.References) != 1 || msg.References[0].Author != "Ann 'A' Lee" || msg.References[0].Email == "" {
		t.Fatalf("comment message = %q, want a reference section with the author Ann 'A' Lee", commit.Message)
	}
}

// TestWriters_refuseAQuoteInAValue holds each social writer to INVALID_ARGUMENT with the field name, and no commit, for a quote or a line break in a value.
func TestWriters_refuseAQuoteInAValue(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	post := CreatePost(ws, "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	labels := []string{`a"b`, "kind/x"}
	writers := map[string]func() *result.Error{
		"CreatePost": func() *result.Error { return CreatePost(ws, "Another", &CreatePostOptions{Labels: labels}).Error },
		"CreateComment": func() *result.Error {
			return CreateComment(ws, post.Data.ID, "Hi", &CreateCommentOptions{Labels: labels}).Error
		},
		"CreateQuote": func() *result.Error {
			return CreateQuote(ws, post.Data.ID, "Hi", &CreateQuoteOptions{Labels: []string{"a\nb"}}).Error
		},
		"CreateRepost": func() *result.Error {
			return CreateRepost(ws, post.Data.ID, &CreateRepostOptions{Labels: labels}).Error
		},
		"EditPost": func() *result.Error {
			return EditPost(ws, post.Data.ID, "Edited", &EditPostOptions{Labels: &labels}).Error
		},
	}
	branch := gitmsg.GetExtBranch(workdir, "social")
	tip, _ := git.ReadRef(workdir, branch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, "field ") {
			t.Errorf("%s with a quote = %+v, want INVALID_ARGUMENT that names the field", name, err)
		}
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestSocialWriters_referenceOfABranchOutOfTheGrammar: on a branch whose name is not in the grammar of a hint, each social writer works by the ID that CreatePost gives, writes edits, original and reply-to that ParseRef reads with the hash of the target, and the resolved view shows the edit and hides the retracted post.
func TestSocialWriters_referenceOfABranchOutOfTheGrammar(t *testing.T) {
	for _, branch := range []string{"gitmsg/a+b", `gitmsg/a"b`} {
		workdir := initWorkspace(t)
		if err := gitmsg.SetExtConfigValue(workdir, "social", "branch", branch); err != nil {
			t.Fatal(err)
		}
		ws := gitmsg.ReadWorkspace(workdir)
		create := func(name string, res Result[Post]) string {
			if !res.Success {
				t.Fatalf("%s on %s failed: %+v", name, branch, res.Error)
			}
			return res.Data.ID
		}
		post := create("CreatePost", CreatePost(ws, "A post", nil))
		comment := create("CreateComment", CreateComment(ws, post, "A comment", nil))
		create("CreateComment nested", CreateComment(ws, comment, "A reply", nil))
		create("CreateQuote", CreateQuote(ws, post, "Hi", nil))
		create("CreateRepost", CreateRepost(ws, post, nil))
		create("EditPost of a comment", EditPost(ws, comment, "Edited comment", nil))
		create("EditPost", EditPost(ws, post, "Edited", nil))
		gone := create("CreatePost", CreatePost(ws, "To retract", nil))
		if res := RetractPost(ws, gone); !res.Success {
			t.Fatalf("RetractPost on %s failed: %+v", branch, res.Error)
		}
		targets := map[string]bool{}
		for _, id := range []string{post, comment, gone} {
			key, _ := resolve.RefKey(id, ws.RepoURL)
			targets[key.Hash] = true
		}
		commits, err := git.GetCommits(workdir, &git.GetCommitsOptions{Branch: branch})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range commits {
			msg := protocol.ParseMessage(c.Message)
			if msg == nil {
				continue
			}
			for _, field := range []string{"edits", "original", "reply-to"} {
				if value, ok := msg.Header.Fields[field]; ok && !targets[protocol.ParseRef(value).Value] {
					t.Errorf("on %s %s=%q, want a reference that ParseRef reads with the hash of its target", branch, field, value)
				}
			}
		}
		if got := GetPost(ws, post); !got.Success || got.Data.Content != "Edited" {
			t.Errorf("GetPost of the edited post on %s = %+v, want the edit", branch, got)
		}
		if got := GetPost(ws, gone); got.Success {
			t.Errorf("GetPost of the retracted post on %s = %+v, want no post", branch, got.Data)
		}
	}
}

// TestWriters_refuseAHeaderLine holds each social writer to INVALID_ARGUMENT that names the line, and no commit, for a text with a line that starts with "GitMsg: ", a post with no header field included.
func TestWriters_refuseAHeaderLine(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	post := CreatePost(ws, "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	text := "Intro\nGitMsg: ext=\"pm\"; type=\"issue\"; v=\"0.1.0\""
	writers := map[string]func() *result.Error{
		"CreatePost": func() *result.Error { return CreatePost(ws, text, nil).Error },
		"CreatePost labels": func() *result.Error {
			return CreatePost(ws, text, &CreatePostOptions{Labels: []string{"kind/x"}}).Error
		},
		"CreateComment": func() *result.Error { return CreateComment(ws, post.Data.ID, text, nil).Error },
		"CreateQuote":   func() *result.Error { return CreateQuote(ws, post.Data.ID, text, nil).Error },
		"EditPost":      func() *result.Error { return EditPost(ws, post.Data.ID, text, nil).Error },
	}
	branch := gitmsg.GetExtBranch(workdir, "social")
	tip, _ := git.ReadRef(workdir, branch)
	for name, write := range writers {
		err := write()
		if err == nil || err.Code != "INVALID_ARGUMENT" || !strings.Contains(err.Message, `starts with "GitMsg: "`) {
			t.Errorf("%s with a header line = %+v, want INVALID_ARGUMENT that names the line", name, err)
		}
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
}

// TestEditPost_itemThatLeftItsBranch holds the post edit to NOT_FOUND and no commit when each row of the post is stale; the retraction is written.
func TestEditPost_itemThatLeftItsBranch(t *testing.T) {
	workdir := initWorkspace(t)
	ws := gitmsg.ReadWorkspace(workdir)
	post := CreatePost(ws, "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	testutil.MarkStale(t, post.Data.ID)
	branch := gitmsg.GetExtBranch(workdir, "social")
	tip, _ := git.ReadRef(workdir, branch)
	if r := EditPost(ws, post.Data.ID, "Edited", nil); r.Success || r.Error.Code != "NOT_FOUND" || !strings.Contains(r.Error.Message, "left its branch") {
		t.Errorf("EditPost of a post with only stale rows = %+v, want NOT_FOUND that says that the item left its branch", r.Error)
	}
	if after, _ := git.ReadRef(workdir, branch); after != tip {
		t.Errorf("a refused writer moved the branch from %s to %s", tip, after)
	}
	if r := RetractPost(ws, post.Data.ID); !r.Success {
		t.Errorf("RetractPost of a post with only stale rows = %+v, want a retraction", r.Error)
	}
}
