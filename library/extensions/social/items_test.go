// items_test.go - Tests for social item queries, conversions, and cache operations
package social

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// --- Pure function tests ---

func TestCreateVirtualSocialItem_wrongExt(t *testing.T) {
	ref := protocol.Ref{Ext: "pm", Metadata: "> Hello", Ref: "#commit:abc123@main"}
	if got := createVirtualSocialItem(ref, "https://github.com/a/b", "main"); got != nil {
		t.Error("wrong ext should return nil")
	}
}

func TestCreateVirtualSocialItem_noMetadata(t *testing.T) {
	ref := protocol.Ref{Ext: "social", Metadata: "", Ref: "#commit:abc123@main"}
	if got := createVirtualSocialItem(ref, "https://github.com/a/b", "main"); got != nil {
		t.Error("empty metadata should return nil")
	}
}

func TestCreateVirtualSocialItem_noContent(t *testing.T) {
	ref := protocol.Ref{Ext: "social", Metadata: "not a quote line", Ref: "#commit:abc123@main"}
	if got := createVirtualSocialItem(ref, "https://github.com/a/b", "main"); got != nil {
		t.Error("no quoted content should return nil")
	}
}

func TestCreateVirtualSocialItem_noTimestamp(t *testing.T) {
	ref := protocol.Ref{
		Ext:      "social",
		Metadata: "> Hello",
		Ref:      "#commit:abc123@main",
		Time:     "",
	}
	if got := createVirtualSocialItem(ref, "https://github.com/a/b", "main"); got != nil {
		t.Error("invalid timestamp should return nil")
	}
}

func TestCreateVirtualSocialItem_happyPath(t *testing.T) {
	ts := time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)
	ref := protocol.Ref{
		Ext:      "social",
		Author:   "Alice",
		Email:    "alice@test.com",
		Time:     ts.Format(time.RFC3339),
		Ref:      "https://github.com/a/b#commit:abc123def456@main",
		V:        "0.1.0",
		Fields:   map[string]string{"type": "post"},
		Metadata: "> Hello world\n> Second line",
	}
	got := createVirtualSocialItem(ref, "https://github.com/fallback/repo", "develop")
	if got == nil {
		t.Fatal("should return non-nil item")
	}
	if got.RepoURL != "https://github.com/a/b" {
		t.Errorf("RepoURL = %q", got.RepoURL)
	}
	if got.Hash != "abc123def456" {
		t.Errorf("Hash = %q", got.Hash)
	}
	if got.Branch != "main" {
		t.Errorf("Branch = %q, want main", got.Branch)
	}
	if got.Type != "post" {
		t.Errorf("Type = %q", got.Type)
	}
	if got.Content != "Hello world\nSecond line" {
		t.Errorf("Content = %q", got.Content)
	}
	if got.AuthorName != "Alice" {
		t.Errorf("AuthorName = %q", got.AuthorName)
	}
	if !got.IsVirtual {
		t.Error("should be virtual")
	}
}

func TestCreateVirtualSocialItem_fallbackBranch(t *testing.T) {
	ts := time.Now().Format(time.RFC3339)
	ref := protocol.Ref{
		Ext:      "social",
		Time:     ts,
		Ref:      "#commit:abc123def456",
		Metadata: "> content",
	}
	got := createVirtualSocialItem(ref, "https://github.com/a/b", "develop")
	if got == nil {
		t.Fatal("should return non-nil")
	}
	if got.Branch != "develop" {
		t.Errorf("Branch = %q, want develop (fallback)", got.Branch)
	}
	if got.RepoURL != "https://github.com/a/b" {
		t.Errorf("RepoURL = %q, want fallback", got.RepoURL)
	}
}

func TestCreateVirtualSocialItem_defaultType(t *testing.T) {
	ts := time.Now().Format(time.RFC3339)
	ref := protocol.Ref{
		Ext:      "social",
		Time:     ts,
		Ref:      "#commit:abc123def456@main",
		Metadata: "> content",
		Fields:   map[string]string{},
	}
	got := createVirtualSocialItem(ref, "https://github.com/a/b", "main")
	if got == nil {
		t.Fatal("should return non-nil")
	}
	if got.Type != "post" {
		t.Errorf("Type = %q, want post (default)", got.Type)
	}
}

func TestSocialItemToPost_basic(t *testing.T) {
	item := SocialItem{
		RepoURL:     "https://github.com/a/b",
		Hash:        "abc123def456",
		Branch:      "main",
		Type:        "post",
		Content:     "Hello world",
		AuthorName:  "Alice",
		AuthorEmail: "alice@test.com",
		Timestamp:   time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC),
		Comments:    5,
		Reposts:     3,
		Quotes:      1,
	}

	post := SocialItemToPost(item)
	if post.Repository != "https://github.com/a/b" {
		t.Errorf("Repository = %q", post.Repository)
	}
	if post.Branch != "main" {
		t.Errorf("Branch = %q", post.Branch)
	}
	if post.Type != PostTypePost {
		t.Errorf("Type = %q", post.Type)
	}
	if post.Content != "Hello world" {
		t.Errorf("Content = %q", post.Content)
	}
	if post.Author.Name != "Alice" {
		t.Errorf("Author.Name = %q", post.Author.Name)
	}
	if post.Interactions.Comments != 5 {
		t.Errorf("Comments = %d", post.Interactions.Comments)
	}
	if post.Display.TotalReposts != 4 {
		t.Errorf("TotalReposts = %d, want 4 (reposts+quotes)", post.Display.TotalReposts)
	}
}

func TestSocialItemToPost_emptyType(t *testing.T) {
	item := SocialItem{Hash: "abc123", Branch: "main"}
	post := SocialItemToPost(item)
	if post.Type != PostTypePost {
		t.Errorf("empty type should default to post, got %q", post.Type)
	}
}

func TestSocialItemToPost_emptyRepoURL(t *testing.T) {
	item := SocialItem{Hash: "abc123", Branch: "main", Type: "post"}
	post := SocialItemToPost(item)
	if post.Repository != "" {
		t.Errorf("Repository = %q, want empty for an item with no repo URL", post.Repository)
	}
}

func TestSocialItemToPost_withOriginal(t *testing.T) {
	item := SocialItem{
		RepoURL:         "https://github.com/a/b",
		Hash:            "comment1",
		Branch:          "main",
		Type:            "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: "https://github.com/c/d", Valid: true},
		OriginalHash:    "post1",
		OriginalBranch:  "main",
	}
	post := SocialItemToPost(item)
	if post.OriginalPostID == "" {
		t.Error("OriginalPostID should be set")
	}
}

func TestSocialItemToPost_withReplyTo(t *testing.T) {
	item := SocialItem{
		RepoURL:        "https://github.com/a/b",
		Hash:           "reply1",
		Branch:         "main",
		Type:           "comment",
		ReplyToRepoURL: "https://github.com/a/b",
		ReplyToHash:    "comment1",
		ReplyToBranch:  "main",
	}
	post := SocialItemToPost(item)
	if post.ParentCommentID == "" {
		t.Error("ParentCommentID should be set")
	}
}

func TestSocialItemToPost_withEditOf(t *testing.T) {
	item := SocialItem{
		Hash:   "edit1",
		Branch: "main",
		Type:   "post",
		EditOf: "#commit:orig123@main",
	}
	post := SocialItemToPost(item)
	if post.EditOf != "#commit:orig123@main" {
		t.Errorf("EditOf = %q", post.EditOf)
	}
}

func TestSocialItemToPost_editOfEmpty(t *testing.T) {
	item := SocialItem{Hash: "abc", Branch: "main", Type: "post", EditOf: ""}
	post := SocialItemToPost(item)
	if post.EditOf != "" {
		t.Errorf("EditOf should be empty, got %q", post.EditOf)
	}
}

func TestSocialItemToPost_crlfStripped(t *testing.T) {
	item := SocialItem{Hash: "abc", Branch: "main", Type: "post", Content: "Hello\r\nworld"}
	post := SocialItemToPost(item)
	if post.Content != "Hello\nworld" {
		t.Errorf("Content = %q, should strip \\r", post.Content)
	}
}

func TestSocialItemToPost_followsWorkspace(t *testing.T) {
	item := SocialItem{Hash: "abc", Branch: "main", Type: "post", FollowsWorkspace: true}
	post := SocialItemToPost(item)
	if !post.Display.FollowsYou {
		t.Error("FollowsYou should be true when FollowsWorkspace is true")
	}
}

func TestExtractOriginalExtType_nilMsg(t *testing.T) {
	ext, typ := extractOriginalExtType("")
	if ext != "" || typ != "" {
		t.Errorf("nil msg: ext=%q typ=%q", ext, typ)
	}
}

func TestExtractOriginalExtType_noRefs(t *testing.T) {
	ext, typ := extractOriginalExtType("just a plain message")
	if ext != "" || typ != "" {
		t.Errorf("no refs: ext=%q typ=%q", ext, typ)
	}
}

func TestExtractOriginalExtType_validRef(t *testing.T) {
	header := protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "comment"}}
	ref := protocol.Ref{
		Ext:    "pm",
		V:      "0.1.0",
		Ref:    "#commit:abc123@gitmsg/pm",
		Author: "Alice",
		Email:  "alice@test.com",
		Time:   "2025-06-15T12:00:00Z",
		Fields: map[string]string{"type": "issue"},
	}
	msg := testutil.Must(protocol.FormatMessage("content", header, []protocol.Ref{ref}))
	ext, typ := extractOriginalExtType(msg)
	if ext != "pm" {
		t.Errorf("ext = %q, want pm", ext)
	}
	if typ != "issue" {
		t.Errorf("typ = %q, want issue", typ)
	}
}

func TestExtractHeaderFields_nilMsg(t *testing.T) {
	ext, typ, state := extractHeaderFields("")
	if ext != "" || typ != "" || state != "" {
		t.Errorf("nil msg: ext=%q typ=%q state=%q", ext, typ, state)
	}
}

func TestExtractHeaderFields_validMsg(t *testing.T) {
	msg := "content\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""
	ext, typ, state := extractHeaderFields(msg)
	if ext != "pm" {
		t.Errorf("ext = %q, want pm", ext)
	}
	if typ != "issue" {
		t.Errorf("typ = %q, want issue", typ)
	}
	if state != "open" {
		t.Errorf("state = %q, want open", state)
	}
}

// --- DB tests ---

const itemsTestRepoURL = "https://github.com/test/items"
const itemsTestBranch = "main"

func insertItemsTestCommit(t *testing.T, repoURL, hash string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     protocol.RepoID(repoURL),
		Branch:      itemsTestBranch,
		AuthorName:  "Test User",
		AuthorEmail: "test@test.com",
		Message:     "test commit",
		Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

func TestInsertSocialItem_virtual(t *testing.T) {
	setupTestDB(t)
	item := SocialItem{
		RepoURL:     itemsTestRepoURL,
		Hash:        "virt12345678",
		Branch:      itemsTestBranch,
		Type:        "post",
		Content:     "virtual content",
		AuthorName:  "Virtual",
		AuthorEmail: "v@test.com",
		Timestamp:   time.Now(),
		IsVirtual:   true,
	}
	if err := InsertSocialItem(item); err != nil {
		t.Fatalf("InsertSocialItem(virtual) error = %v", err)
	}
	count := countSocialItems(t)
	if count != 1 {
		t.Errorf("expected 1 social_item, got %d", count)
	}
}

func TestInsertSocialItem_real(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "real12345678")
	item := SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "real12345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	}
	if err := InsertSocialItem(item); err != nil {
		t.Fatalf("InsertSocialItem(real) error = %v", err)
	}
	count := countSocialItems(t)
	if count != 1 {
		t.Errorf("expected 1 social_item, got %d", count)
	}
}

func TestInsertSocialItem_upgradeVirtual(t *testing.T) {
	setupTestDB(t)
	// Insert virtual first
	vi := SocialItem{
		RepoURL:     itemsTestRepoURL,
		Hash:        "upgr12345678",
		Branch:      itemsTestBranch,
		Type:        "post",
		Content:     "virtual",
		AuthorName:  "V",
		AuthorEmail: "v@test.com",
		Timestamp:   time.Now(),
		IsVirtual:   true,
	}
	if err := InsertSocialItem(vi); err != nil {
		t.Fatalf("insert virtual: %v", err)
	}

	// Insert real commit
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        "upgr12345678",
		RepoURL:     itemsTestRepoURL,
		Branch:      itemsTestBranch,
		AuthorName:  "Real User",
		AuthorEmail: "real@test.com",
		Message:     "real content",
		Timestamp:   time.Now(),
	}}); err != nil {
		t.Fatalf("insert real commit: %v", err)
	}

	// Insert real social item (should upgrade virtual)
	ri := SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "upgr12345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	}
	if err := InsertSocialItem(ri); err != nil {
		t.Fatalf("insert real item: %v", err)
	}

	// Verify is_virtual flipped
	isVirtual, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var v int
		err := db.QueryRow(`SELECT is_virtual FROM core_commits WHERE repo_url = ? AND hash = ? AND branch = ?`,
			itemsTestRepoURL, "upgr12345678", itemsTestBranch).Scan(&v)
		return v, err
	})
	if err != nil {
		t.Fatalf("query is_virtual: %v", err)
	}
	if isVirtual != 0 {
		t.Error("is_virtual should be 0 after upgrade")
	}
}

func TestInsertSocialItem_interactionCounts(t *testing.T) {
	setupTestDB(t)
	// Insert a root post
	insertItemsTestCommit(t, itemsTestRepoURL, "root12345678")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "root12345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	})

	// Insert a comment on the root post
	insertItemsTestCommit(t, itemsTestRepoURL, "cmnt12345678")
	InsertSocialItem(SocialItem{
		RepoURL:         itemsTestRepoURL,
		Hash:            "cmnt12345678",
		Branch:          itemsTestBranch,
		Type:            "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "root12345678",
		OriginalBranch:  itemsTestBranch,
	})

	// Verify interaction counts
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "root12345678"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts() error = %v", err)
	}
	if counts.Comments != 1 {
		t.Errorf("Comments = %d, want 1", counts.Comments)
	}
}

func TestGetCachedCommit(t *testing.T) {
	setupTestDB(t)
	msg := "Hello world\n\n" + `GitMsg: ext="social"; type="post"; v="0.1.0"`
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        "ccmt12345678",
		RepoURL:     itemsTestRepoURL,
		Branch:      itemsTestBranch,
		AuthorName:  "Test User",
		AuthorEmail: "test@test.com",
		Message:     msg,
		Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}

	item, err := getCachedCommit(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "ccmt12345678"})
	if err != nil {
		t.Fatalf("getCachedCommit() error = %v", err)
	}
	if item.Hash != "ccmt12345678" {
		t.Errorf("Hash = %q", item.Hash)
	}
	if item.Type != "post" {
		t.Errorf("Type = %q, want post", item.Type)
	}
	if item.AuthorName != "Test User" {
		t.Errorf("AuthorName = %q", item.AuthorName)
	}
	if item.HeaderExt != "social" {
		t.Errorf("HeaderExt = %q, want social", item.HeaderExt)
	}
}

func TestGetCachedCommit_notFound(t *testing.T) {
	setupTestDB(t)
	_, err := getCachedCommit(protocol.CommitKey{RepoURL: "https://github.com/no/repo", Hash: "nonexistent"})
	if err == nil {
		t.Error("expected error for missing commit")
	}
}

func TestGetSocialItem(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "gsi_12345678")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "gsi_12345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	})

	item, err := GetSocialItem(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "gsi_12345678"})
	if err != nil {
		t.Fatalf("GetSocialItem() error = %v", err)
	}
	if item.Hash != "gsi_12345678" {
		t.Errorf("Hash = %q", item.Hash)
	}
}

func TestGetSocialItemByRef(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "aef012345678")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "aef012345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	})

	refStr := itemsTestRepoURL + "#commit:aef012345678@" + itemsTestBranch
	item, err := GetSocialItemByRef(gitmsg.Workspace{}, refStr)
	if err != nil {
		t.Fatalf("GetSocialItemByRef() error = %v", err)
	}
	if item.Hash != "aef012345678" {
		t.Errorf("Hash = %q", item.Hash)
	}
}

func TestGetSocialItemByRef_emptyRef(t *testing.T) {
	setupTestDB(t)
	_, err := GetSocialItemByRef(gitmsg.Workspace{}, "")
	if err == nil {
		t.Error("expected error for empty ref")
	}
}

func TestGetSocialItems_filterByType(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "typ1_1234567")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "typ1_1234567", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "typ2_1234567")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "typ2_1234567", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "typ1_1234567", OriginalBranch: itemsTestBranch})

	items, err := getSocialItems(socialQuery{Types: []string{"post"}, RepoURL: itemsTestRepoURL})
	if err != nil {
		t.Fatalf("getSocialItems() error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 post, got %d", len(items))
	}
}

func TestGetSocialItems_limitOffset(t *testing.T) {
	setupTestDB(t)
	for i := 0; i < 5; i++ {
		hash := "pag" + string(rune('a'+i)) + "_1234567"
		if err := cache.InsertCommits([]cache.Commit{{
			Hash:        hash,
			RepoURL:     itemsTestRepoURL,
			Branch:      itemsTestBranch,
			AuthorName:  "Test",
			AuthorEmail: "test@test.com",
			Message:     "test",
			Timestamp:   time.Date(2025, 10, 21, 12, i, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatal(err)
		}
		InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: hash, Branch: itemsTestBranch, Type: "post"})
	}

	items, err := getSocialItems(socialQuery{RepoURL: itemsTestRepoURL, Limit: 2})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items with limit=2, got %d", len(items))
	}
}

func TestGetSocialItems_sinceUntil(t *testing.T) {
	setupTestDB(t)
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        "date12345678",
		RepoURL:     itemsTestRepoURL,
		Branch:      itemsTestBranch,
		AuthorName:  "Test",
		AuthorEmail: "test@test.com",
		Message:     "test",
		Timestamp:   time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "date12345678", Branch: itemsTestBranch, Type: "post"})

	since := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	items, err := getSocialItems(socialQuery{RepoURL: itemsTestRepoURL, Since: &since, Until: &until})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 item in range, got %d", len(items))
	}

	before := time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)
	items2, err := getSocialItems(socialQuery{RepoURL: itemsTestRepoURL, Until: &before})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items2) != 0 {
		t.Errorf("expected 0 items before May, got %d", len(items2))
	}
}

func TestGetTimeline(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/repo"
	insertItemsTestCommit(t, wsURL, "tl_112345678")
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(wsURL), Hash: "tl_112345678", Branch: itemsTestBranch, Type: "post"})

	items, err := getTimeline(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, nil, protocol.RepoID(wsURL), 10, "")
	if err != nil {
		t.Fatalf("getTimeline() error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 timeline item, got %d", len(items))
	}
}

func TestGetTimeline_empty(t *testing.T) {
	setupTestDB(t)
	items, err := getTimeline(gitmsg.Workspace{}, nil, "", 10, "")
	if err != nil {
		t.Fatalf("getTimeline(empty) error = %v", err)
	}
	if items != nil {
		t.Errorf("expected nil for empty timeline, got %v", items)
	}
}

func TestGetThread(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "thrd_root123")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "thrd_root123", Branch: itemsTestBranch, Type: "post"})

	insertItemsTestCommit(t, itemsTestRepoURL, "thrd_cmnt123")
	InsertSocialItem(SocialItem{
		RepoURL:         itemsTestRepoURL,
		Hash:            "thrd_cmnt123",
		Branch:          itemsTestBranch,
		Type:            "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "thrd_root123",
		OriginalBranch:  itemsTestBranch,
		ReplyToRepoURL:  itemsTestRepoURL,
		ReplyToHash:     "thrd_root123",
		ReplyToBranch:   itemsTestBranch,
	})

	items, err := getThread(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "thrd_root123"})
	if err != nil {
		t.Fatalf("getThread() error = %v", err)
	}
	if len(items) < 2 {
		t.Errorf("expected at least 2 thread items, got %d", len(items))
	}
}

func TestGetParentChain(t *testing.T) {
	setupTestDB(t)
	// root -> child -> grandchild
	insertItemsTestCommit(t, itemsTestRepoURL, "pc_root12345")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "pc_root12345", Branch: itemsTestBranch, Type: "post"})

	insertItemsTestCommit(t, itemsTestRepoURL, "pc_chld12345")
	InsertSocialItem(SocialItem{
		RepoURL:         itemsTestRepoURL,
		Hash:            "pc_chld12345",
		Branch:          itemsTestBranch,
		Type:            "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "pc_root12345",
		OriginalBranch:  itemsTestBranch,
		ReplyToRepoURL:  itemsTestRepoURL,
		ReplyToHash:     "pc_root12345",
		ReplyToBranch:   itemsTestBranch,
	})

	insertItemsTestCommit(t, itemsTestRepoURL, "pc_grch12345")
	InsertSocialItem(SocialItem{
		RepoURL:         itemsTestRepoURL,
		Hash:            "pc_grch12345",
		Branch:          itemsTestBranch,
		Type:            "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "pc_root12345",
		OriginalBranch:  itemsTestBranch,
		ReplyToRepoURL:  itemsTestRepoURL,
		ReplyToHash:     "pc_chld12345",
		ReplyToBranch:   itemsTestBranch,
	})

	parents, err := getParentChain(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "pc_grch12345"})
	if err != nil {
		t.Fatalf("getParentChain() error = %v", err)
	}
	if len(parents) < 1 {
		t.Errorf("expected at least 1 parent, got %d", len(parents))
	}
}

func TestRefreshInteractionCounts_none(t *testing.T) {
	setupTestDB(t)
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: "https://github.com/no/repo", Hash: "nonexistent"})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if counts.Comments != 0 || counts.Reposts != 0 || counts.Quotes != 0 {
		t.Errorf("expected zeros, got %+v", counts)
	}
}

func TestRefreshInteractionCounts_withInteractions(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "ric_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "ric_root1234", Branch: itemsTestBranch, Type: "post"})

	// Add comment
	insertItemsTestCommit(t, itemsTestRepoURL, "ric_cmnt1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "ric_cmnt1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "ric_root1234", OriginalBranch: itemsTestBranch,
	})

	// Add repost
	insertItemsTestCommit(t, itemsTestRepoURL, "ric_rpst1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "ric_rpst1234", Branch: itemsTestBranch, Type: "repost",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "ric_root1234", OriginalBranch: itemsTestBranch,
	})

	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "ric_root1234"})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if counts.Comments != 1 {
		t.Errorf("Comments = %d, want 1", counts.Comments)
	}
	if counts.Reposts != 1 {
		t.Errorf("Reposts = %d, want 1", counts.Reposts)
	}
}

// commentsFor reads a post's comment count from its ref.
func commentsFor(t *testing.T, postID string) int {
	t.Helper()
	parsed := protocol.ParseRef(postID)
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts(%s) error = %v", postID, err)
	}
	return counts.Comments
}

// fetchSocialCommit ingests one commit on the social branch the way the fetch path does.
func fetchSocialCommit(t *testing.T, repoURL, hash, message string) {
	t.Helper()
	const branch = "gitmsg/social"
	now := time.Now()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
		AuthorName: "Remote", AuthorEmail: "remote@test.com", Message: message, Timestamp: now,
	}}); err != nil {
		t.Fatalf("InsertCommits(%s) error = %v", hash, err)
	}
	gc := git.Commit{Hash: hash, Message: message, Author: "Remote", Email: "remote@test.com", Timestamp: now}
	processSocialCommit(gc, protocol.ParseMessage(message), protocol.RepoID(repoURL), branch)
}

// TestInteractionCounts_writePath pins invariant 2 on posts written locally.
func TestInteractionCounts_writePath(t *testing.T) {
	workdir := initWorkspace(t)
	post := CreatePost(gitmsg.ReadWorkspace(workdir), "Root post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() failed: %s", post.Error.Message)
	}
	comment := CreateComment(gitmsg.ReadWorkspace(workdir), post.Data.ID, "First", nil)
	if !comment.Success {
		t.Fatalf("CreateComment() failed: %s", comment.Error.Message)
	}
	if got := commentsFor(t, post.Data.ID); got != 1 {
		t.Errorf("root comments after one comment = %d, want 1", got)
	}
	nested := CreateComment(gitmsg.ReadWorkspace(workdir), comment.Data.ID, "Nested", nil)
	if !nested.Success {
		t.Fatalf("CreateComment(nested) failed: %s", nested.Error.Message)
	}
	if got := commentsFor(t, comment.Data.ID); got != 1 {
		t.Errorf("comment comments after one reply = %d, want 1", got)
	}
	if got := commentsFor(t, post.Data.ID); got != 2 {
		t.Errorf("root comments after a nested reply = %d, want 2", got)
	}
	if r := RetractPost(gitmsg.ReadWorkspace(workdir), nested.Data.ID); !r.Success {
		t.Fatalf("RetractPost(nested) failed: %s", r.Error.Message)
	}
	if got := commentsFor(t, comment.Data.ID); got != 0 {
		t.Errorf("comment comments after the reply is retracted = %d, want 0", got)
	}
	if got := commentsFor(t, post.Data.ID); got != 1 {
		t.Errorf("root comments after the reply is retracted = %d, want 1", got)
	}
	if r := RetractPost(gitmsg.ReadWorkspace(workdir), comment.Data.ID); !r.Success {
		t.Fatalf("RetractPost(comment) failed: %s", r.Error.Message)
	}
	if got := commentsFor(t, post.Data.ID); got != 0 {
		t.Errorf("root comments after the comment is retracted = %d, want 0", got)
	}
}

// TestInteractionCounts_fetchedRetraction pins invariant 2 on the fetch path.
func TestInteractionCounts_fetchedRetraction(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/counts/fetched"
	fetchSocialCommit(t, repo, "a11100000001", "Root post")
	fetchSocialCommit(t, repo, "a11100000002",
		"Nice\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a11100000001@gitmsg/social"; v="0.1.0"`)
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "a11100000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts() error = %v", err)
	}
	if counts.Comments != 1 {
		t.Fatalf("root comments after a fetched comment = %d, want 1", counts.Comments)
	}
	fetchSocialCommit(t, repo, "a11100000003",
		"\n\n"+`GitMsg: ext="social"; type="comment"; edits="#commit:a11100000002@gitmsg/social"; retracted="true"; original="#commit:a11100000001@gitmsg/social"; v="0.1.0"`)
	counts, err = RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "a11100000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts() error = %v", err)
	}
	if counts.Comments != 0 {
		t.Errorf("root comments after a fetched retraction = %d, want 0", counts.Comments)
	}
}

// TestInteractionCounts_forkMirrorCountsOnce pins one count per source hash.
func TestInteractionCounts_forkMirrorCountsOnce(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/counts/origin"
	fork := "https://github.com/counts/mirror"
	comment := "Nice\n\n" + `GitMsg: ext="social"; type="comment"; original="` + repo + `#commit:b22200000001@gitmsg/social"; v="0.1.0"`
	fetchSocialCommit(t, repo, "b22200000001", "Root post")
	fetchSocialCommit(t, repo, "b22200000002", comment)
	fetchSocialCommit(t, fork, "b22200000002", comment)
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "b22200000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts() error = %v", err)
	}
	if counts.Comments != 1 {
		t.Errorf("root comments with a fork mirror of the comment = %d, want 1", counts.Comments)
	}
}

func TestFailureWithDetails(t *testing.T) {
	r := failureWithDetails[string]("CODE", "message", "details")
	if r.Success {
		t.Error("should not succeed")
	}
	if r.Error.Code != "CODE" {
		t.Errorf("Code = %q", r.Error.Code)
	}
	if r.Error.Message != "message" {
		t.Errorf("Message = %q", r.Error.Message)
	}
}

func TestGetSocialItems_byBranch(t *testing.T) {
	setupTestDB(t)
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "br_112345678", RepoURL: itemsTestRepoURL, Branch: "dev",
		AuthorName: "Test", AuthorEmail: "t@t.com", Message: "test",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "br_112345678", Branch: "dev", Type: "post"})

	items, err := getSocialItems(socialQuery{RepoURL: itemsTestRepoURL, Branch: "dev"})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1, got %d", len(items))
	}
}

func TestInsertSocialItem_repostInteraction(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "rpi_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "rpi_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "rpi_rpst1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "rpi_rpst1234", Branch: itemsTestBranch, Type: "repost",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "rpi_root1234",
		OriginalBranch:  itemsTestBranch,
	})
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "rpi_root1234"})
	if err != nil {
		t.Fatal(err)
	}
	if counts.Reposts != 1 {
		t.Errorf("Reposts = %d, want 1", counts.Reposts)
	}
}

func TestInsertSocialItem_quoteInteraction(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "qti_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "qti_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "qti_quot1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "qti_quot1234", Branch: itemsTestBranch, Type: "quote",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true},
		OriginalHash:    "qti_root1234",
		OriginalBranch:  itemsTestBranch,
	})
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "qti_root1234"})
	if err != nil {
		t.Fatal(err)
	}
	if counts.Quotes != 1 {
		t.Errorf("Quotes = %d, want 1", counts.Quotes)
	}
}

func TestInsertSocialItem_replyToDifferentFromOriginal(t *testing.T) {
	setupTestDB(t)
	// root -> comment1 -> comment2 (reply_to=comment1, original=root)
	insertItemsTestCommit(t, itemsTestRepoURL, "rtd_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "rtd_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "rtd_cmnt1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "rtd_cmnt1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "rtd_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "rtd_root1234", ReplyToBranch: itemsTestBranch,
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "rtd_nest1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "rtd_nest1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "rtd_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "rtd_cmnt1234", ReplyToBranch: itemsTestBranch,
	})
	// Check comment1 got incremented (reply_to != original)
	counts, _ := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "rtd_cmnt1234"})
	if counts.Comments != 1 {
		t.Errorf("comment1 Comments = %d, want 1", counts.Comments)
	}
}

func TestUpdateAncestorInteractions_deepChain(t *testing.T) {
	setupTestDB(t)
	// root -> c1 -> c2 -> c3 (should increment c1's count via ancestor walk)
	insertItemsTestCommit(t, itemsTestRepoURL, "anc_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "anc_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "anc_c1__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "anc_c1__1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "anc_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "anc_root1234", ReplyToBranch: itemsTestBranch,
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "anc_c2__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "anc_c2__1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "anc_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "anc_c1__1234", ReplyToBranch: itemsTestBranch,
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "anc_c3__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "anc_c3__1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "anc_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "anc_c2__1234", ReplyToBranch: itemsTestBranch,
	})
	// c1 should have been incremented by ancestor walk from c3
	counts, _ := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "anc_c1__1234"})
	if counts.Comments < 1 {
		t.Errorf("c1 Comments = %d, expected >= 1 from ancestor walk", counts.Comments)
	}
}

func TestGetSocialItemByRef_defaultBranch(t *testing.T) {
	setupTestDB(t)
	insertItemsTestCommit(t, itemsTestRepoURL, "db0a12345678")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "db0a12345678", Branch: itemsTestBranch, Type: "post"})
	// Ref without branch should default to "main"
	refStr := itemsTestRepoURL + "#commit:db0a12345678"
	item, err := GetSocialItemByRef(gitmsg.Workspace{}, refStr)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if item == nil {
		t.Fatal("should find item with default branch")
	}
}

func TestGetSocialItemByRef_withWorkspaceURL(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/byref"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "a0ef12345678", RepoURL: protocol.RepoID(wsURL), Branch: "main",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "t",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(wsURL), Hash: "a0ef12345678", Branch: "main", Type: "post"})
	// Ref without repo URL should use workspaceURL
	item, err := GetSocialItemByRef(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, "#commit:a0ef12345678@main")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if item == nil {
		t.Fatal("should find item with workspace URL fallback")
	}
}

func TestGetTimeline_withListIDs(t *testing.T) {
	setupTestDB(t)
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"tl-list-ids", "Test", "local", "0.1.0", "/tmp")
		db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`,
			"/tmp", "tl-list-ids", itemsTestRepoURL, itemsTestBranch)
		return nil
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "tlli12345678")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "tlli12345678", Branch: itemsTestBranch, Type: "post"})
	items, err := getTimeline(gitmsg.Workspace{Root: "/tmp", CommonDir: "/tmp"}, []string{"tl-list-ids"}, "", 10, "")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1, got %d", len(items))
	}
}

func TestGetTimeline_withListIDsAndWorkspace(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/timeline"
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"tl-both", "Test", "local", "0.1.0", "/tmp")
		db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`,
			"/tmp", "tl-both", itemsTestRepoURL, itemsTestBranch)
		return nil
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "tlbth_list_1")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "tlbth_list_1", Branch: itemsTestBranch, Type: "post"})
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "tlbth_ws___1", RepoURL: protocol.RepoID(wsURL), Branch: "main",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "t",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(wsURL), Hash: "tlbth_ws___1", Branch: "main", Type: "post"})
	items, err := getTimeline(gitmsg.Workspace{Root: "/tmp", CommonDir: "/tmp", RepoURL: protocol.RepoID(wsURL)}, []string{"tl-both"}, protocol.RepoID(wsURL), 10, "")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) < 2 {
		t.Errorf("expected at least 2 (list + workspace), got %d", len(items))
	}
}

func TestGetTimeline_withForks(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/forktl"
	forkURL := "https://codeberg.org/fork/forktl"

	// Workspace post.
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "tlfork_ws_01", RepoURL: protocol.RepoID(wsURL), Branch: "gitmsg/social",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "ws post",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(wsURL), Hash: "tlfork_ws_01", Branch: "gitmsg/social", Type: "post"})

	// Fork has the same workspace post duplicated under its own repo_url
	// (forks fetch refs/heads/gitmsg/* verbatim).
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "tlfork_ws_01", RepoURL: protocol.RepoID(forkURL), Branch: "gitmsg/social",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "ws post",
		Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}

	// Fork-only commit.
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "tlfork_uniq1", RepoURL: protocol.RepoID(forkURL), Branch: "gitmsg/pm",
		AuthorName: "U", AuthorEmail: "u@u.com", Message: "fork issue",
		Timestamp: time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatal(err)
	}

	items, err := getTimeline(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL), Forks: []protocol.RepoID{protocol.RepoID(forkURL)}}, nil, protocol.RepoID(wsURL), 10, "")
	if err != nil {
		t.Fatalf("error = %v", err)
	}

	var sawWSDup, sawForkUniq bool
	for _, it := range items {
		if it.Hash == "tlfork_ws_01" && it.RepoURL == protocol.RepoID(forkURL) {
			sawWSDup = true
		}
		if it.Hash == "tlfork_uniq1" && it.RepoURL == protocol.RepoID(forkURL) {
			sawForkUniq = true
		}
	}
	if sawWSDup {
		t.Error("fork copy of workspace commit should be deduplicated")
	}
	if !sawForkUniq {
		t.Error("fork-only commit should appear on timeline")
	}
}

func TestCreateVirtualSocialItem_nonCommitRef(t *testing.T) {
	ts := time.Now().Format(time.RFC3339)
	ref := protocol.Ref{
		Ext:      "social",
		Time:     ts,
		Ref:      "#branch:main",
		Metadata: "> content",
	}
	got := createVirtualSocialItem(ref, "https://github.com/a/b", "main")
	if got != nil {
		t.Error("non-commit ref should return nil")
	}
}

// --- Additional DB tests for coverage ---

func TestInsertSocialItem_editCommitSkipsInteractions(t *testing.T) {
	setupTestDB(t)
	// Insert canonical post
	insertItemsTestCommit(t, itemsTestRepoURL, "edit_orig1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "edit_orig1234", Branch: itemsTestBranch, Type: "post"})

	// Insert edit commit referencing the original via core_commits_version
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "edit_new_1234", RepoURL: itemsTestRepoURL, Branch: itemsTestBranch,
		AuthorName: "Test", AuthorEmail: "test@test.com",
		Message:   "edited content\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:edit_orig1234@main\"; v=\"0.1.0\"",
		Timestamp: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	// Reconcile versions so core_commits_version has the edit mapping
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatal(err)
	}

	// Insert the edit social item - should NOT update interaction counts
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "edit_new_1234", Branch: itemsTestBranch, Type: "post"})

	// Root should still have 0 comments (edit doesn't count)
	counts, _ := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "edit_orig1234"})
	if counts.Comments != 0 {
		t.Errorf("edit commit should not increment comments, got %d", counts.Comments)
	}
}

func TestGetThread_withWorkspaceURL(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/thread"
	insertItemsTestCommit(t, itemsTestRepoURL, "tw_root12345")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "tw_root12345", Branch: itemsTestBranch, Type: "post"})

	insertItemsTestCommit(t, itemsTestRepoURL, "tw_cmnt12345")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "tw_cmnt12345", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "tw_root12345", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "tw_root12345", ReplyToBranch: itemsTestBranch,
	})

	items, err := getThread(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "tw_root12345"})
	if err != nil {
		t.Fatalf("getThread() error = %v", err)
	}
	if len(items) < 2 {
		t.Errorf("expected at least 2 thread items, got %d", len(items))
	}
}

func TestGetEditHistory_noVersions(t *testing.T) {
	setupTestDB(t)
	// getEditHistory delegates to gitmsg.GetHistory which requires git refs
	// With no version data in cache, it should return empty without error
	items, err := getEditHistory(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "eh_orig12345"})
	if err != nil {
		t.Fatalf("getEditHistory() error = %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 versions for non-versioned item, got %d", len(items))
	}
}

func TestGetEditHistoryPosts_noVersions(t *testing.T) {
	setupTestDB(t)
	posts, err := GetEditHistoryPosts(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "ehp_orig1234"})
	if err != nil {
		t.Fatalf("GetEditHistoryPosts() error = %v", err)
	}
	if len(posts) != 0 {
		t.Errorf("expected 0 posts for non-versioned item, got %d", len(posts))
	}
}

func TestGetSocialItems_forFollowerCheck(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/follchk"
	insertItemsTestCommit(t, itemsTestRepoURL, "fc_112345678")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "fc_112345678", Branch: itemsTestBranch, Type: "post"})
	// Insert follower
	_ = insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: ""}, "list1", time.Now())
	items, err := getSocialItems(socialQuery{RepoURL: itemsTestRepoURL, ForFollowerCheck: wsURL})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) != 1 {
		t.Errorf("expected 1, got %d", len(items))
	}
	if !items[0].FollowsWorkspace {
		t.Error("FollowsWorkspace should be true")
	}
}

// TestGetListPosts_followerMark pins invariant 4: a list scope marks a follower.
func TestGetListPosts_followerMark(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/ws/listfollow"
	repoURL := "https://github.com/list/follower"
	cache.ExecLocked(func(db *sql.DB) error {
		db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"follow-list", "Follow", "local", "0.1.0", "/tmp")
		db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`,
			"/tmp", "follow-list", repoURL, itemsTestBranch)
		return nil
	})
	insertItemsTestCommit(t, repoURL, "c11100000001")
	InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(repoURL), Hash: "c11100000001", Branch: itemsTestBranch, Type: "post"})
	if err := insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, protocol.CommitKey{RepoURL: protocol.RepoID(repoURL), Hash: ""}, "follow-list", time.Now()); err != nil {
		t.Fatalf("insertFollower() error = %v", err)
	}

	result := getListPosts(gitmsg.Workspace{Root: "/tmp", CommonDir: "/tmp", RepoURL: protocol.RepoID(wsURL)}, "follow-list", &GetPostsOptions{})
	if !result.Success {
		t.Fatalf("getListPosts() failed: %s", result.Error.Message)
	}
	if len(result.Data) != 1 {
		t.Fatalf("posts = %d, want 1", len(result.Data))
	}
	if !result.Data[0].Display.FollowsYou {
		t.Error("FollowsYou = false for a list post from a follower, want true")
	}
}

func TestInsertSocialItem_repostAncestorInteraction(t *testing.T) {
	setupTestDB(t)
	// root -> c1 -> repost (should count as repost on c1 ancestor)
	insertItemsTestCommit(t, itemsTestRepoURL, "rpa_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "rpa_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "rpa_c1__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "rpa_c1__1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "rpa_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "rpa_root1234", ReplyToBranch: itemsTestBranch,
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "rpa_rp__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "rpa_rp__1234", Branch: itemsTestBranch, Type: "repost",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "rpa_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "rpa_c1__1234", ReplyToBranch: itemsTestBranch,
	})
	counts, _ := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "rpa_root1234"})
	if counts.Reposts < 1 {
		t.Errorf("root Reposts = %d, want >= 1", counts.Reposts)
	}
}

func TestInsertSocialItem_quoteAncestorInteraction(t *testing.T) {
	setupTestDB(t)
	// root -> c1 -> quote (should count as quote on root via ancestor walk)
	insertItemsTestCommit(t, itemsTestRepoURL, "qta_root1234")
	InsertSocialItem(SocialItem{RepoURL: itemsTestRepoURL, Hash: "qta_root1234", Branch: itemsTestBranch, Type: "post"})
	insertItemsTestCommit(t, itemsTestRepoURL, "qta_c1__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "qta_c1__1234", Branch: itemsTestBranch, Type: "comment",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "qta_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "qta_root1234", ReplyToBranch: itemsTestBranch,
	})
	insertItemsTestCommit(t, itemsTestRepoURL, "qta_qt__1234")
	InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL, Hash: "qta_qt__1234", Branch: itemsTestBranch, Type: "quote",
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: itemsTestRepoURL, Valid: true}, OriginalHash: "qta_root1234", OriginalBranch: itemsTestBranch,
		ReplyToRepoURL: itemsTestRepoURL, ReplyToHash: "qta_c1__1234", ReplyToBranch: itemsTestBranch,
	})
	counts, _ := RefreshInteractionCounts(protocol.CommitKey{RepoURL: itemsTestRepoURL, Hash: "qta_root1234"})
	if counts.Quotes < 1 {
		t.Errorf("root Quotes = %d, want >= 1", counts.Quotes)
	}
}

// --- Query filter coverage tests ---

func TestGetTimeline_noUnionsReturnsNil(t *testing.T) {
	setupTestDB(t)
	// No list IDs and no workspace URL → empty unions → returns nil
	items, err := getTimeline(gitmsg.Workspace{}, nil, "", 0, "")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if items != nil {
		t.Errorf("expected nil for no unions, got %d items", len(items))
	}
}

func TestGetTimeline_withLimit(t *testing.T) {
	setupTestDB(t)
	wsURL := "https://github.com/tl/limit"
	for i := 0; i < 5; i++ {
		h := fmt.Sprintf("tll_%08d", i)
		insertItemsTestCommit(t, wsURL, h)
		InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(wsURL), Hash: h, Branch: itemsTestBranch, Type: "post"})
	}
	items, err := getTimeline(gitmsg.Workspace{RepoURL: protocol.RepoID(wsURL)}, nil, protocol.RepoID(wsURL), 2, "")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(items) > 2 {
		t.Errorf("expected at most 2 with limit, got %d", len(items))
	}
}

func TestInsertSocialItem_upgradeFromVirtual(t *testing.T) {
	setupTestDB(t)
	// Insert virtual item first
	err := InsertSocialItem(SocialItem{
		RepoURL:     itemsTestRepoURL,
		Hash:        "vup_12345678",
		Branch:      itemsTestBranch,
		Type:        "post",
		AuthorName:  "Virtual",
		AuthorEmail: "v@t.com",
		Content:     "virtual content",
		Timestamp:   time.Now(),
		IsVirtual:   true,
	})
	if err != nil {
		t.Fatalf("insert virtual: %v", err)
	}
	// Insert non-virtual item with same key → should upgrade
	err = InsertSocialItem(SocialItem{
		RepoURL: itemsTestRepoURL,
		Hash:    "vup_12345678",
		Branch:  itemsTestBranch,
		Type:    "post",
	})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	// Verify is_virtual cleared
	isVirtual, _ := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var v int
		err := db.QueryRow(`SELECT is_virtual FROM core_commits WHERE repo_url = ? AND hash = ? AND branch = ?`,
			itemsTestRepoURL, "vup_12345678", itemsTestBranch).Scan(&v)
		return v, err
	})
	if isVirtual != 0 {
		t.Error("expected virtual flag cleared after upgrade")
	}
}

// insertStaleCounts caches a stale row of a hash under branch with a counts row of the given comments, a branch that sorts after the live one.
func insertStaleCounts(t *testing.T, repo, hash, branch string, comments int) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repo), Branch: branch, AuthorName: "Old", AuthorEmail: "old@test.com", Message: "Old row", Timestamp: time.Date(2025, 10, 19, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits(%s) error = %v", branch, err)
	}
	if _, err := cache.MarkCommitsStale(protocol.RepoID(repo), branch, map[string]bool{}); err != nil {
		t.Fatalf("MarkCommitsStale() error = %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO social_interactions (repo_url, hash, branch, comments) VALUES (?, ?, ?, ?)`, repo, hash, branch, comments)
		return err
	}); err != nil {
		t.Fatalf("insert the counts of %s: %v", branch, err)
	}
}

// TestRecount_movedTarget pins invariant 5: the counts of a moved target add up on its live row, also when a stale row with counts sorts after it by branch.
func TestRecount_movedTarget(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/moved/counts"
	insertMovedCommit(t, repo, "c0c000000001")
	insertStaleCounts(t, repo, "c0c000000001", "zzz/old", 9)
	// The comment under the old branch comes last, so its recount decides the counts.
	insertCommentOn(t, "c0c000000003", repo, "c0c000000001", itemsTestBranch)
	insertCommentOn(t, "c0c000000002", repo, "c0c000000001", movedFromBranch)

	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "c0c000000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts() error = %v", err)
	}
	if counts.Comments != 2 {
		t.Errorf("live row comments = %d, want 2", counts.Comments)
	}
}

// TestRecountAll_movedTarget pins invariant 5 on the full rebuild after a fetch, also when a stale row with counts sorts after the live row by branch.
func TestRecountAll_movedTarget(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/moved/recountall"
	insertMovedCommit(t, repo, "c0a000000001")
	insertStaleCounts(t, repo, "c0a000000001", "zzz/old", 9)
	insertCommentOn(t, "c0a000000002", repo, "c0a000000001", movedFromBranch)
	insertCommentOn(t, "c0a000000003", repo, "c0a000000001", itemsTestBranch)

	if err := RecountAllInteractions(); err != nil {
		t.Fatalf("RecountAllInteractions() error = %v", err)
	}
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "c0a000000001"})
	if err != nil || counts.Comments != 2 {
		t.Errorf("comments of the live row = %d, %v; want 2", counts.Comments, err)
	}
	stale, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COALESCE(SUM(comments), 0) FROM social_interactions WHERE repo_url = ? AND hash = ? AND branch = ?`, repo, "c0a000000001", movedFromBranch).Scan(&n)
		return n, err
	})
	if err != nil || stale != 0 {
		t.Errorf("comments on the %s row = %d, %v; want 0", movedFromBranch, stale, err)
	}
}

// rowsOfHash lists each cached row of a hash as branch:is_virtual:has_social_item.
func rowsOfHash(t *testing.T, repo, hash string) []string {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		r, err := db.Query(`SELECT c.branch || ':' || c.is_virtual || ':' || (s.hash IS NOT NULL) FROM core_commits c
			LEFT JOIN social_items s ON s.repo_url = c.repo_url AND s.hash = c.hash AND s.branch = c.branch
			WHERE c.repo_url = ? AND c.hash = ? ORDER BY c.branch`, repo, hash)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []string
		for r.Next() {
			var row string
			if err := r.Scan(&row); err != nil {
				return nil, err
			}
			out = append(out, row)
		}
		return out, r.Err()
	})
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	items, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM social_items WHERE repo_url = ? AND hash = ?`, repo, hash).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("count social items: %v", err)
	}
	if items != len(rows) {
		t.Errorf("social items of the hash = %d, want one per row %v", items, rows)
	}
	return rows
}

// seedVirtualRows caches a hash as a virtual post under each branch.
func seedVirtualRows(t *testing.T, repo, hash string, branches ...string) {
	t.Helper()
	for _, branch := range branches {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: protocol.RepoID(repo), Branch: branch, AuthorName: "Snapshot", AuthorEmail: "s@test.com",
			Message: "snapshot", Timestamp: time.Date(2025, 10, 20, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatalf("InsertCommits(%s) error = %v", branch, err)
		}
		if err := InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: branch, Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem(%s) error = %v", branch, err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET is_virtual = 1 WHERE repo_url = ? AND hash = ?`, repo, hash)
		return err
	}); err != nil {
		t.Fatalf("mark virtual: %v", err)
	}
}

// TestUpgradeVirtualItem_oneRowPerHash pins invariant 10: the upgrade keeps the row under the fetched branch and drops the other virtual rows.
func TestUpgradeVirtualItem_oneRowPerHash(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/virtual/upgrade"
	const hash = "7e7000000001"
	seedVirtualRows(t, repo, hash, itemsTestBranch, movedFromBranch)

	insertItemsTestCommit(t, repo, hash)
	upgradeVirtualItem(git.Commit{Hash: hash, Author: "Real", Email: "real@test.com", Message: "real", Timestamp: time.Now()}, protocol.RepoID(repo), itemsTestBranch)

	if rows := rowsOfHash(t, repo, hash); len(rows) != 1 || rows[0] != itemsTestBranch+":0:1" {
		t.Errorf("rows = %v, want one fetched row under %s with its item", rows, itemsTestBranch)
	}
}

// TestInsertSocialItem_dropsOtherVirtualRows pins invariant 10 on the path of a fetched social commit.
func TestInsertSocialItem_dropsOtherVirtualRows(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/virtual/social"
	const hash = "7e7000000002"
	seedVirtualRows(t, repo, hash, movedFromBranch)
	insertItemsTestCommit(t, repo, hash)

	if err := InsertSocialItem(SocialItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: itemsTestBranch, Type: "post"}); err != nil {
		t.Fatalf("InsertSocialItem() error = %v", err)
	}

	if rows := rowsOfHash(t, repo, hash); len(rows) != 1 || rows[0] != itemsTestBranch+":0:1" {
		t.Errorf("rows = %v, want one fetched row under %s with its item", rows, itemsTestBranch)
	}
}

// TestRefreshInteractionCounts_byCommitKey checks that the counts of a post are found by its repository and hash: the counts of its live row, whatever branch the caller knows, also when a stale row with counts sorts after it by branch.
func TestRefreshInteractionCounts_byCommitKey(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/counts/key"
	fetchSocialCommit(t, repo, "a22200000001", "Root post")
	for _, hash := range []string{"a22200000002", "a22200000003"} {
		fetchSocialCommit(t, repo, hash, "Nice\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a22200000001@main"; v="0.1.0"`)
	}
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a22200000001", RepoURL: protocol.RepoID(repo), Branch: "old", AuthorName: "Remote", AuthorEmail: "remote@test.com", Message: "Root post", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits(old) error = %v", err)
	}
	if _, err := cache.MarkCommitsStale(protocol.RepoID(repo), "old", map[string]bool{}); err != nil {
		t.Fatalf("MarkCommitsStale() error = %v", err)
	}
	insertStaleCounts(t, repo, "a22200000001", "zzz/old", 9)
	counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "a22200000001"})
	if err != nil || counts.Comments != 2 {
		t.Errorf("counts of the post by its commit key = %+v, %v; want the 2 comments of its live row, not the stale row old", counts, err)
	}
}

// TestGetParentChain_anotherBranchText checks that the reply chain of a comment follows each reply-to and original by its repository and hash, whatever text follows the @, the root first.
func TestGetParentChain_anotherBranchText(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/chain/key"
	fetchSocialCommit(t, repo, "a33300000001", "Root post")
	fetchSocialCommit(t, repo, "a33300000002", "First\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a33300000001@main"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a33300000003", "Second\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33300000002@feature/x"; original="#commit:a33300000001@old"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a33300000004", "Third\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33300000003"; original="#commit:a33300000001"; v="0.1.0"`)
	chain, err := getParentChain(gitmsg.Workspace{RepoURL: protocol.RepoID(repo)}, protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: "a33300000004"})
	if err != nil {
		t.Fatalf("getParentChain() error = %v", err)
	}
	got := make([]string, 0, len(chain))
	for _, item := range chain {
		got = append(got, item.Hash)
	}
	if want := []string{"a33300000001", "a33300000002", "a33300000003"}; !slices.Equal(got, want) {
		t.Errorf("reply chain = %v, want %v", got, want)
	}
}

// parentChainHashes returns the hashes of the reply chain of a comment, the root first.
func parentChainHashes(t *testing.T, repo, hash string) []string {
	t.Helper()
	chain, err := getParentChain(gitmsg.Workspace{RepoURL: protocol.RepoID(repo)}, protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: hash})
	if err != nil {
		t.Fatalf("getParentChain() error = %v", err)
	}
	got := make([]string, 0, len(chain))
	for _, item := range chain {
		got = append(got, item.Hash)
	}
	return got
}

// TestGetParentChain_absentParent checks that a comment whose reply-to names an absent commit has the root as its parent.
func TestGetParentChain_absentParent(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/chain/absent"
	fetchSocialCommit(t, repo, "a33400000001", "Root post")
	fetchSocialCommit(t, repo, "a33400000002", "Reply\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a334000000ff"; original="#commit:a33400000001"; v="0.1.0"`)
	if got, want := parentChainHashes(t, repo, "a33400000002"), []string{"a33400000001"}; !slices.Equal(got, want) {
		t.Errorf("reply chain = %v, want %v", got, want)
	}
}

// TestGetParentChain_cycle checks that a reply-to cycle ends at the root, and that a reply to a member of the cycle has that member as its parent.
func TestGetParentChain_cycle(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/chain/cycle"
	fetchSocialCommit(t, repo, "a33500000001", "Root post")
	fetchSocialCommit(t, repo, "a33500000002", "A\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33500000003"; original="#commit:a33500000001"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a33500000003", "B\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33500000002"; original="#commit:a33500000001"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a33500000004", "C\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33500000002"; original="#commit:a33500000001"; v="0.1.0"`)
	if got, want := parentChainHashes(t, repo, "a33500000002"), []string{"a33500000001"}; !slices.Equal(got, want) {
		t.Errorf("reply chain of a cycle member = %v, want %v", got, want)
	}
	if got, want := parentChainHashes(t, repo, "a33500000004"), []string{"a33500000001", "a33500000002"}; !slices.Equal(got, want) {
		t.Errorf("reply chain of a reply to the cycle = %v, want %v", got, want)
	}
}

// TestGetParentChain_memberOfAnotherThread checks that a reply-to that names a comment of another thread gives the root as the parent.
func TestGetParentChain_memberOfAnotherThread(t *testing.T) {
	setupTestDB(t)
	repo := "https://github.com/chain/other"
	fetchSocialCommit(t, repo, "a33600000001", "Root post")
	fetchSocialCommit(t, repo, "a33600000002", "Other root")
	fetchSocialCommit(t, repo, "a33600000003", "Other comment\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a33600000002"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a33600000004", "Reply\n\n"+`GitMsg: ext="social"; type="comment"; reply-to="#commit:a33600000003"; original="#commit:a33600000001"; v="0.1.0"`)
	if got, want := parentChainHashes(t, repo, "a33600000004"), []string{"a33600000001"}; !slices.Equal(got, want) {
		t.Errorf("reply chain = %v, want %v", got, want)
	}
}

// TestGetPosts_pagesOfOneTimestamp loads the timeline, a repository and a list, each with posts of one timestamp, in pages of two: each post is on one page, in the order of one load with no limit.
func TestGetPosts_pagesOfOneTimestamp(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, followedURL = "https://github.com/pages/ws", "https://github.com/pages/followed"
	seedList(t, "pages-list", "/tmp/pages", followedURL)
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for i, letter := range []string{"c", "a", "e", "b", "d"} {
		seedSocialRow(t, SocialItem{RepoURL: workspaceURL, Hash: letter + "10000000000", Branch: itemsTestBranch, Type: "post"}, "me@example.com", at)
		seedSocialRow(t, SocialItem{RepoURL: followedURL, Hash: fmt.Sprintf("%s2%010d", letter, i), Branch: itemsTestBranch, Type: "post"}, "a@example.com", at)
	}
	ws := gitmsg.Workspace{Root: "/tmp/pages", CommonDir: "/tmp/pages", RepoURL: workspaceURL}
	for scope, count := range map[string]int{"timeline": 10, "repository:" + followedURL: 5, "list:pages-list": 5} {
		all, paged := testutil.Pages(func(cursor string, limit int) ([]string, []string) {
			var ids []string
			var cursors []string
			for _, post := range GetPosts(ws, scope, &GetPostsOptions{Limit: limit, Cursor: cursor, SkipUnpushed: true}).Data {
				ids, cursors = append(ids, post.ID), append(cursors, cache.PageCursor(post.Timestamp, protocol.RefHash(post.ID)))
			}
			return ids, cursors
		})
		if len(strings.Fields(all)) != count || paged != all || protocol.RefHash(strings.Fields(all)[0])[0] != 'e' {
			t.Errorf("%s: pages %q, want the one load %q of %d posts, the highest hash first", scope, paged, all, count)
		}
	}
}
