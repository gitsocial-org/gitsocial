// refkey_stores_test.go - Tests that the store of original and reply-to gives the columns of resolve.RefKey
package social

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestSocialStores_refKey checks that the fetch and the local write store original and reply-to with the columns of resolve.RefKey, a hint that ParseRef refuses included, and the branch of the message for a reference with no hint.
func TestSocialStores_refKey(t *testing.T) {
	const fork = "https://example.com/team/fork"
	t.Run("fetch", func(t *testing.T) {
		setupTestDB(t)
		const hash = "fc0123456789"
		content := "Reply\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"" + fork + "#commit:aaaa00000001@feature+x\"; reply-to=\"#commit:aaaa00000002\"; v=\"0.1.0\""
		insertTestCommit(t, hash, content)
		processSocialCommit(git.Commit{Hash: hash}, protocol.ParseMessage(content), socialSyncTestRepoURL, socialSyncTestBranch)
		item, err := GetSocialItem(gitmsg.Workspace{RepoURL: socialSyncTestRepoURL}, protocol.CommitKey{RepoURL: socialSyncTestRepoURL, Hash: hash})
		if err != nil {
			t.Fatalf("GetSocialItem: %v", err)
		}
		got := string(item.OriginalRepoURL.V) + " " + item.OriginalHash + " " + item.OriginalBranch + " | " + string(item.ReplyTo.RepoURL) + " " + item.ReplyTo.Hash + " " + item.ReplyTo.Branch
		if want := fork + " aaaa00000001 feature+x | " + socialSyncTestRepoURL + " aaaa00000002 " + socialSyncTestBranch; got != want {
			t.Errorf("stored references = %q, want %q", got, want)
		}
	})
	t.Run("local write", func(t *testing.T) {
		ref := parseSocialRefField(fork+"#commit:aaaa00000001@feature+x", "", "gitmsg/social")
		if got, want := string(ref.RepoURL)+" "+ref.Hash+" "+ref.Branch, fork+" aaaa00000001 feature+x"; got != want {
			t.Errorf("parseSocialRefField() = %q, want %q", got, want)
		}
	})
}

// TestSocialStores_noCommitReference checks that an original or a reply-to that resolve.RefKey reads as no commit stores no original and no reply-to, by the fetch and by the local write.
func TestSocialStores_noCommitReference(t *testing.T) {
	const content = "Reply\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"#branch:x\"; reply-to=\"#tag:v1\"; v=\"0.1.0\""
	readRow := func(t *testing.T, repoURL protocol.RepoID, hash string) string {
		t.Helper()
		row, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
			var original, replyTo sql.NullString
			var originalHash, replyToHash string
			err := db.QueryRow(`SELECT original_repo_url, COALESCE(original_hash, ''), reply_to_repo_url, COALESCE(reply_to_hash, '') FROM social_items WHERE repo_url = ? AND hash = ?`,
				repoURL, hash).Scan(&original, &originalHash, &replyTo, &replyToHash)
			return fmt.Sprintf("original %v %q | reply-to %q %q", original.Valid, originalHash, replyTo.String, replyToHash), err
		})
		if err != nil {
			t.Fatalf("read the social item: %v", err)
		}
		return row
	}
	const want = `original false "" | reply-to "" ""`
	t.Run("fetch", func(t *testing.T) {
		setupTestDB(t)
		const hash = "fc0123456790"
		insertTestCommit(t, hash, content)
		processSocialCommit(git.Commit{Hash: hash}, protocol.ParseMessage(content), socialSyncTestRepoURL, socialSyncTestBranch)
		if got := readRow(t, socialSyncTestRepoURL, hash); got != want {
			t.Errorf("stored references = %s, want %s", got, want)
		}
	})
	t.Run("local write", func(t *testing.T) {
		ws := gitmsg.ReadWorkspace(initWorkspace(t))
		hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: "gitmsg/social", Message: content, Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch: %v", err)
		}
		edit := EditPost(ws, "#commit:"+hash[:12], "The edited reply", nil)
		if !edit.Success {
			t.Fatalf("EditPost: %s", edit.Error.Message)
		}
		if got := readRow(t, ws.RepoURL, edit.Data.Display.CommitHash); got != want {
			t.Errorf("stored references of the edit = %s, want %s", got, want)
		}
	})
}
