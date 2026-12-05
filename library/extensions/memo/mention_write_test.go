// mention_write_test.go - Tests of the mention rows of a local memo write
package memo

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_storesTheMentions checks that a new and an edited project memo store their mentions at the write, and a personal or session memo stores none at the write or at the tier sync.
func TestLocalWrite_storesTheMentions(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(dir)
	project := CreateMemo(ws, "A memo", "For @amy@example.com", CreateMemoOptions{Tier: TierProject})
	if !project.Success {
		t.Fatalf("CreateMemo(project) failed: %s", project.Error.Message)
	}
	if got := testutil.MentionEmails(t, project.Data.ID); !slices.Equal(got, []string{"amy@example.com"}) {
		t.Errorf("mentions of the project memo = %v, want [amy@example.com]", got)
	}
	body := "For @eve@example.com"
	if edited := EditMemo(ws, project.Data.ID, EditMemoOptions{Body: &body}); !edited.Success {
		t.Fatalf("EditMemo(project) failed: %s", edited.Error.Message)
	}
	if got := mentionCount(t, ws.RepoURL, "eve@example.com"); got != 1 {
		t.Errorf("mention rows of the edit of the project memo = %d, want 1", got)
	}
	for _, tier := range []Tier{TierPersonal, TierSession} {
		created := CreateMemo(ws, "A memo", "For @bob@example.com", CreateMemoOptions{Tier: tier})
		if !created.Success {
			t.Fatalf("CreateMemo(%s) failed: %s", tier, created.Error.Message)
		}
		if got := testutil.MentionEmails(t, created.Data.ID); len(got) != 0 {
			t.Errorf("mentions of the %s memo after the write = %v, want none", tier, got)
		}
	}
	if err := SyncAllTierReposToCache(ws); err != nil {
		t.Fatalf("SyncAllTierReposToCache() error = %v", err)
	}
	if got := mentionCount(t, "", "bob@example.com"); got != 0 {
		t.Errorf("mention rows of the personal and session memos after the sync = %d, want 0", got)
	}
}

// mentionCount returns the count of core_mentions rows of an email, in one repository or in each when repoURL is empty.
func mentionCount(t *testing.T, repoURL protocol.RepoID, email string) int {
	t.Helper()
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_mentions WHERE email = ? AND (? = '' OR repo_url = ?)`, email, repoURL, repoURL).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("read core_mentions: %v", err)
	}
	return count
}
