// refkey_stores_test.go - Tests that the store of original and reply-to gives the columns of resolve.RefKey
package social

import (
	"testing"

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
		got := string(item.OriginalRepoURL.V) + " " + item.OriginalHash + " " + item.OriginalBranch + " | " + string(item.ReplyToRepoURL) + " " + item.ReplyToHash + " " + item.ReplyToBranch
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
