// mention_write_test.go - Tests of the mention rows of a local release write
package release

import (
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLocalWrite_storesTheMentions checks that a new release stores the mentions of its body at the write, with no sync.
func TestLocalWrite_storesTheMentions(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	created := CreateRelease(gitmsg.ReadWorkspace(workdir), "A release", "Thanks @amy@example.com", CreateReleaseOptions{Tag: "t"})
	if !created.Success {
		t.Fatalf("CreateRelease() failed: %s", created.Error.Message)
	}
	if got := testutil.MentionEmails(t, created.Data.ID); !slices.Equal(got, []string{"amy@example.com"}) {
		t.Errorf("mentions of the release = %v, want [amy@example.com]", got)
	}
}
