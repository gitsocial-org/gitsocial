// forge_mark_test.go - Tests that the card of a code commit that a forge signed has the gray mark of its load, and an item card has none
package tuisocial

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestCodeCommitCard_forgeMarkOfTheLoad: in the cards of a load of the posts of a repository, the code commit that the key of a forge signed has the host and the mark after its author, and an item of each kind that the same key signed has neither.
func TestCodeCommitCard_forgeMarkOfTheLoad(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://github.com/readers/forged")
	const key = "0123456789ABCDEF0123456789ABCDEF01234567"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, '', 'forge_signed', 'forge.test', 1, '2025-06-01T12:00:00Z')`, key)
		return err
	}); err != nil {
		t.Fatalf("write the forge_signed row: %v", err)
	}
	rows := []struct{ branch, message, itemType string }{
		{"main", "Fix the parser", "post"},
		{"gitmsg/social", "Hello\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"", "post"},
		{"gitmsg/social", "Agreed\n\nGitMsg: ext=\"social\"; type=\"comment\"; v=\"0.1.0\"", "comment"},
		{"gitmsg/pm", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", "post"},
		{"gitmsg/review", "Fix\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"", "post"},
		{"gitmsg/review", "Looks good\n\nGitMsg: ext=\"review\"; type=\"feedback\"; v=\"0.1.0\"", "post"},
		{"gitmsg/release", "v1.0.0\n\nGitMsg: ext=\"release\"; type=\"release\"; v=\"0.1.0\"", "post"},
		{"gitmsg/memo", "Note\n\nGitMsg: ext=\"memo\"; type=\"memo\"; v=\"0.1.0\"", "post"},
	}
	for i, row := range rows {
		hash, signer := fmt.Sprintf("f1%010x", i), key
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: row.branch, AuthorName: "Ada", AuthorEmail: "ada@example.com", Message: row.message, Timestamp: time.Now().Add(-time.Duration(i) * time.Minute), SignerKey: &signer}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := social.InsertSocialItem(social.SocialItem{RepoURL: repo, Hash: hash, Branch: row.branch, Type: row.itemType}); err != nil {
			t.Fatalf("InsertSocialItem: %v", err)
		}
	}
	res := social.GetRepositoryPosts(gitmsg.Workspace{Dir: t.TempDir()}, repo, "", nil)
	if !res.Success || len(res.Data) != len(rows) {
		t.Fatalf("posts = %+v, want %d", res, len(rows))
	}
	for _, item := range postsToItems(res.Data, "", false) {
		card := item.ToCard(nil)
		code := item.(tuicore.Item).Data.(social.Post).Branch == "main"
		got := ansi.Strip(tuicore.RenderCard(card, tuicore.CardOptions{Width: 120, WrapWidth: 119}))
		if code != (card.Header.ForgeSignedHost == "forge.test") || code != strings.Contains(got, "Ada ⚿") {
			t.Errorf("card %q of a code commit %v: host %q", got, code, card.Header.ForgeSignedHost)
		}
	}
}

// TestPostDetail_forgeStatement: the anchor card of the post view of a code commit that a forge signed shows the statement one time, also with a comment row that has a host; a code commit with no host and an item show none.
func TestPostDetail_forgeStatement(t *testing.T) {
	const statement = "Signed by forge.test"
	code := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001", Branch: "main", Author: resolve.Author{Name: "Ada", Email: "ada@example.test"}}, Content: "Fix the parser", Display: social.Display{ForgeSignedHost: "forge.test"}}
	child := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000002", Branch: "main", Author: resolve.Author{Name: "Bob"}}, Type: social.PostTypeComment, Content: "Hi", Original: &protocol.ResolvedRef{Hash: "aa0000000001"}, Depth: 1, Display: social.Display{ForgeSignedHost: "forge.test"}}
	plain := code
	plain.Display.ForgeSignedHost = ""
	item := social.Post{ItemHead: resolve.ItemHead{ID: "#commit:aa0000000001", Branch: "gitmsg/social", Author: resolve.Author{Name: "Ada"}}, HeaderExt: "social", Content: "Hello"}
	for _, tc := range []struct {
		name   string
		thread []social.Post
		want   int
	}{
		{"code commit with the fact", []social.Post{code, child}, 1},
		{"code commit with no fact", []social.Post{plain}, 0},
		{"item", []social.Post{item}, 0},
	} {
		v := newPostView(t.TempDir())
		v.width, v.height = 200, 200
		v.thread, v.post, v.requestedPostID = tc.thread, tc.thread[0], "#commit:aa0000000001"
		if got := ansi.Strip(v.renderContent()); strings.Count(got, statement) != tc.want {
			t.Errorf("%s: detail %q, want the statement %d times", tc.name, got, tc.want)
		}
	}
}
