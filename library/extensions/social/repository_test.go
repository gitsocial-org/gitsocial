// repository_test.go - Tests that the shared authors of a related repository use the key of a person
package social

import (
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestRelatedRepos_sharedAuthorByKey: an author of the target in another case of the email is a shared author, two spellings of one author in a repository are one, and an empty author is none.
func TestRelatedRepos_sharedAuthorByKey(t *testing.T) {
	workdir := initWorkspace(t)
	const target, related = "https://github.com/target/key", "https://github.com/related/key"
	at := time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	for i, c := range []struct {
		repo  protocol.RepoID
		email string
	}{{target, "bob@example.com"}, {target, ""}, {related, "Bob@example.com"}, {related, "BOB@Example.com"}, {related, ""}} {
		hash := "4e1a0000000" + string(rune('0'+i))
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: c.repo, Branch: "gitmsg/social", AuthorName: "A", AuthorEmail: c.email, Message: "post", Timestamp: at.Add(time.Duration(i) * time.Minute)}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := InsertSocialItem(SocialItem{RepoURL: c.repo, Hash: hash, Branch: "gitmsg/social", Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem() error = %v", err)
		}
	}
	result := GetRelatedRepositories(gitmsg.ReadWorkspace(workdir), target)
	if !result.Success {
		t.Fatalf("GetRelatedRepositories() failed: %s", result.Error.Message)
	}
	var shared []string
	for _, r := range result.Data {
		if r.URL == related {
			shared = r.Relationships.SharedAuthors
		}
	}
	if len(shared) != 1 || !slices.Contains([]string{"Bob@example.com", "BOB@Example.com"}, shared[0]) {
		t.Errorf("shared authors = %q, want one spelling of bob", shared)
	}
}
