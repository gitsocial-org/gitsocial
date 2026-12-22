// forge_mark_test.go - Tests of the host of the forge that signed a code commit, which each reader of the posts sets in its load
package social

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const forgeMarkKey = "0123456789ABCDEF0123456789ABCDEF01234567"

// forgeMarkRows holds the branch and the message of a code commit and of an item of each kind.
var forgeMarkRows = []struct{ branch, message, itemType string }{
	{"main", "Fix the parser", "post"},
	{"gitmsg/social", "Hello\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"", "post"},
	{"gitmsg/social", "Agreed\n\nGitMsg: ext=\"social\"; type=\"comment\"; v=\"0.1.0\"", "comment"},
	{"gitmsg/pm", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", "post"},
	{"gitmsg/review", "Fix\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"", "post"},
	{"gitmsg/review", "Looks good\n\nGitMsg: ext=\"review\"; type=\"feedback\"; v=\"0.1.0\"", "post"},
	{"gitmsg/release", "v1.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; v=\"0.1.0\"", "post"},
	{"gitmsg/memo", "Note\n\nGitMsg: ext=\"memo\"; type=\"memo\"; v=\"0.1.0\"", "post"},
}

// seedForgeSigned writes the forge_signed row of the key with the host and, in the repository, a code commit and an item of each kind that the key signed, and a code commit of another key; it returns the hash of the code commit of the key.
func seedForgeSigned(t *testing.T, repo protocol.RepoID, prefix string) string {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT OR IGNORE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, '', 'forge_signed', 'forge.test', 1, '2025-06-01T12:00:00Z')`, forgeMarkKey)
		return err
	}); err != nil {
		t.Fatalf("write the forge_signed row: %v", err)
	}
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	rows := append(forgeMarkRows, struct{ branch, message, itemType string }{"main", "Another key", "post"})
	for i, row := range rows {
		key := forgeMarkKey
		if i == len(rows)-1 {
			key = "FEDCBA9876543210FEDCBA9876543210FEDCBA98"
		}
		hash := fmt.Sprintf("%s%010x", prefix, i)
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: row.branch, AuthorName: "Ada", AuthorEmail: "ada@example.com", Message: row.message, Timestamp: at.Add(time.Duration(i) * time.Minute), SignerKey: &key}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: row.branch, Type: row.itemType}); err != nil {
			t.Fatalf("InsertSocialItem: %v", err)
		}
	}
	return prefix + fmt.Sprintf("%010x", 0)
}

// TestPostReaders_forgeSignedCodeCommit: the load of the posts of a repository gives the host of the forge to the code commit that the key of the forge signed, and none to an item of each kind that the same key signed or to a code commit of another key.
func TestPostReaders_forgeSignedCodeCommit(t *testing.T) {
	setupTestDB(t)
	const repo = protocol.RepoID("https://github.com/readers/forged")
	code := seedForgeSigned(t, repo, "f1")
	res := GetRepositoryPosts(gitmsg.Workspace{Dir: t.TempDir(), RepoURL: "https://github.com/readers/ws"}, repo, "", nil)
	if !res.Success || len(res.Data) != len(forgeMarkRows)+1 {
		t.Fatalf("posts = %+v, want %d", res, len(forgeMarkRows)+1)
	}
	for _, p := range res.Data {
		want := ""
		if p.Display.CommitHash == code {
			want = "forge.test"
		}
		if p.Display.ForgeSignedHost != want {
			t.Errorf("post %s of %q: host %q, want %q", p.Display.CommitHash, p.Content, p.Display.ForgeSignedHost, want)
		}
	}
}

// TestMarkItems_oneForgeReadForEachRepository: the marks of a page of posts of two repositories read the bindings of the items with one statement and the commits that a forge signed with one statement for each repository.
func TestMarkItems_oneForgeReadForEachRepository(t *testing.T) {
	setupTestDB(t)
	repos := []protocol.RepoID{"https://github.com/readers/forged", "https://github.com/readers/other"}
	var posts []Post
	for i, repo := range repos {
		seedForgeSigned(t, repo, fmt.Sprintf("f%d", i+1))
		res := GetRepositoryPosts(gitmsg.Workspace{Dir: t.TempDir()}, repo, "", nil)
		if !res.Success {
			t.Fatalf("posts of %s: %+v", repo, res.Error)
		}
		posts = append(posts, res.Data...)
	}
	for i := range posts {
		posts[i].Display.ForgeSignedHost = ""
	}
	db := cache.DB()
	db.SetMaxIdleConns(0)
	defer db.SetMaxIdleConns(16)
	before := db.Stats().MaxIdleClosed
	markItems(posts)
	if statements := db.Stats().MaxIdleClosed - before; statements != 4 {
		t.Errorf("the marks of %d posts of 2 repositories ran %d statements, want 4", len(posts), statements)
	}
	marked := 0
	for _, p := range posts {
		if p.Display.ForgeSignedHost != "" {
			marked++
		}
	}
	if marked != 2 {
		t.Errorf("%d posts have the host of the forge, want the 2 code commits", marked)
	}
}
