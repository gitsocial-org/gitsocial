// post_readers_test.go - The typed readers of the posts: a repository, a thread, the verified mark and an empty identity
package social

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestGetRepositoryPosts_identityWithAnAt: the posts of a repository whose identity has an @ are listed, and the page equals the count.
func TestGetRepositoryPosts_identityWithAnAt(t *testing.T) {
	setupTestDB(t)
	repo := protocol.NormalizeURL("ssh://git@host.example/team/app")
	seedSocialRow(t, SocialItem{RepoURL: repo, Hash: "a7a700000001", Branch: itemsTestBranch, Type: "post"}, "a@example.com", time.Now())
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	res := GetRepositoryPosts(ws, repo, "", nil)
	if !res.Success || len(res.Data) != 1 {
		t.Errorf("posts of %s = %+v, want the one post", repo, res)
	}
	if n := CountRepository(repo, ""); n != 1 {
		t.Errorf("count of %s = %d, want 1", repo, n)
	}
}

// TestGetThread_hintThatParseRefRefuses: the thread and the post of a reference with a hint that ParseRef refuses name one item, and a bare hash is INVALID_REF.
func TestGetThread_hintThatParseRefRefuses(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/readers/hint"
	fetchSocialCommit(t, repo, "a7b700000001", "Root post")
	fetchSocialCommit(t, repo, "a7b700000002", "Reply\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a7b700000001"; v="0.1.0"`)
	ref := repo + "#commit:a7b700000001@feature+x"
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	post := GetPost(ws, ref)
	if !post.Success || post.Data.Display.CommitHash != "a7b700000001" {
		t.Fatalf("post of %s = %+v, want the root", ref, post)
	}
	thread := GetThread(ws, ref)
	if !thread.Success || len(thread.Data) != 2 || thread.Data[0].ID != post.Data.ID {
		t.Errorf("thread of %s = %+v, want the root of the post and its reply", ref, thread)
	}
	if bare := GetThread(ws, "a7b700000001"); bare.Success || bare.Error.Code != "INVALID_REF" {
		t.Errorf("thread of a bare hash = %+v, want INVALID_REF", bare.Error)
	}
}

// TestGetThread_retractedRootKeepsItsComments: the thread of a retracted root still lists its comments.
func TestGetThread_retractedRootKeepsItsComments(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/readers/retracted"
	fetchSocialCommit(t, repo, "a7c700000001", "Root post")
	fetchSocialCommit(t, repo, "a7c700000002", "Reply\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a7c700000001"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a7c700000003", "\n\n"+`GitMsg: ext="social"; type="post"; edits="#commit:a7c700000001"; retracted="true"; v="0.1.0"`)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	thread := GetThread(ws, repo+"#commit:a7c700000001@"+itemsTestBranch)
	if !thread.Success || len(thread.Data) != 1 || thread.Data[0].Display.CommitHash != "a7c700000002" {
		t.Errorf("thread of a retracted root = %+v, want its comment", thread)
	}
}

// TestPostReaders_markTheVerifiedAuthor: each reader of the posts marks a post whose signer key has a verified binding of its author.
func TestPostReaders_markTheVerifiedAuthor(t *testing.T) {
	setupTestDB(t)
	const wsURL, listURL = "https://github.com/readers/ws", "https://github.com/readers/listed"
	signed := func(repo protocol.RepoID, hash string) {
		key := "ABCDEF1234567890"
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: itemsTestBranch, AuthorName: "Ada", AuthorEmail: "ada@example.com",
			Message: "Signed post", Timestamp: time.Now(), SignerKey: &key}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: itemsTestBranch, Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem: %v", err)
		}
	}
	signed(wsURL, "a7d700000001")
	signed(listURL, "a7d700000002")
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES ('ABCDEF1234567890', 'ada@example.com', 'forge-gpg', 'github.com', 1, ?)`,
			time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	seedList(t, "signed", "/tmp/readers", listURL)
	ws := gitmsg.Workspace{Dir: t.TempDir(), CommonDir: "/tmp/readers", RepoURL: wsURL}
	post := GetPost(ws, listURL+"#commit:a7d700000002@"+itemsTestBranch)
	for name, res := range map[string]Result[[]Post]{
		"timeline":   GetTimelinePosts(ws, &GetPostsOptions{SkipUnpushed: true}),
		"workspace":  GetRepositoryPosts(ws, wsURL, "", nil),
		"repository": GetRepositoryPosts(ws, listURL, "", nil),
		"list":       GetListPosts(ws, "signed", nil),
		"post":       {Success: post.Success, Data: []Post{post.Data}, Error: post.Error},
		"thread":     GetThread(ws, listURL+"#commit:a7d700000002@"+itemsTestBranch),
	} {
		if !res.Success || len(res.Data) == 0 {
			t.Errorf("%s = %+v, want posts", name, res)
			continue
		}
		for _, p := range res.Data {
			if !p.Display.IsVerified {
				t.Errorf("%s: post %s is not marked verified", name, p.ID)
			}
		}
	}
}

// TestGetRepositoryPosts_refusesAnEmptyIdentity: the reader and the count of a repository with no identity give no post of another repository.
func TestGetRepositoryPosts_refusesAnEmptyIdentity(t *testing.T) {
	setupTestDB(t)
	seedSocialRow(t, SocialItem{RepoURL: "https://github.com/readers/other", Hash: "a7e700000001", Branch: itemsTestBranch, Type: "post"}, "a@example.com", time.Now())
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	if res := GetRepositoryPosts(ws, "", "", nil); res.Success || res.Error.Code != "INVALID_ARGUMENT" {
		t.Errorf("posts of no identity = %+v, want INVALID_ARGUMENT", res)
	}
	if n := CountRepository("", ""); n != 0 {
		t.Errorf("count of no identity = %d, want 0", n)
	}
}

// TestGetThread_hashOfAnEditGivesItsItem: the thread of the hash of an edit is the thread of the post that the edit changes.
func TestGetThread_hashOfAnEditGivesItsItem(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/readers/edited"
	fetchSocialCommit(t, repo, "a7f700000001", "Root post")
	fetchSocialCommit(t, repo, "a7f700000002", "Reply\n\n"+`GitMsg: ext="social"; type="comment"; original="#commit:a7f700000001"; v="0.1.0"`)
	fetchSocialCommit(t, repo, "a7f700000003", "Root post, edited\n\n"+`GitMsg: ext="social"; type="post"; edits="#commit:a7f700000001"; v="0.1.0"`)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	thread := GetThread(ws, repo+"#commit:a7f700000003")
	if !thread.Success || len(thread.Data) != 2 || thread.Data[0].Display.CommitHash != "a7f700000001" {
		t.Errorf("thread of the edit = %+v, want the post and its reply", thread)
	}
}

// TestGetPost_referenceOfNoItem: a reference that names no item is NOT_FOUND with the reference in the text, and a failed read of the cache stays CACHE_ERROR.
func TestGetPost_referenceOfNoItem(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}
	const ref = "https://github.com/readers/none#commit:a7f7000000ff"
	if res := GetPost(ws, ref); res.Success || res.Error.Code != "NOT_FOUND" || res.Error.Text() != "post not found: "+ref {
		t.Errorf("post of no item = %+v, want NOT_FOUND with post not found: %s", res.Error, ref)
	}
	cache.Reset()
	if res := GetPost(ws, ref); res.Success || res.Error.Code != "CACHE_ERROR" {
		t.Errorf("post with no cache = %+v, want CACHE_ERROR", res.Error)
	}
}
