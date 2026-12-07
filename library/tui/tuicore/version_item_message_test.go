// version_item_message_test.go - Tests of the row key of a version of the history
package tuicore

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestMessageVersionItem_rowOfTheCache checks that the row key of a version is the row that the history read, and the live row of the cache that the load gives a version with no branch.
func TestMessageVersionItem_rowOfTheCache(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo, hash = "https://example.com/team/ws", "ab12cd34ef56"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/social", Message: "A post", Timestamp: time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	key := protocol.CommitKey{RepoURL: repo, Hash: hash}
	for branch, want := range map[string]string{"gitmsg/social": "gitmsg/social", "": "gitmsg/social"} {
		item := MessageVersionItem{Version: VersionOnItsRow(gitmsg.MessageVersion{RepoURL: repo, CommitHash: hash, Branch: branch})}
		if got := item.Row(); got != (cache.RowKey{CommitKey: key, Branch: want}) {
			t.Errorf("Row() of a version under %q = %+v, want the row under %s", branch, got, want)
		}
	}
}
