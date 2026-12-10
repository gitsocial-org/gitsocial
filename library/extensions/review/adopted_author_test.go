// adopted_author_test.go - Tests of the author, the time and the adopter of an adopted pull request
package review

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestPullRequest_adoptedCopyShowsTheOriginal: a pull request shows the author and the time of the original that its adopts field names by the commit key of a section, and Adopter is who made the copy, the git author also for a copy with origin fields; a section that adopts does not name is no original.
func TestPullRequest_adoptedCopyShowsTheOriginal(t *testing.T) {
	gitTime := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	section := func(ref, when string) string {
		return "GitMsg-Ref: ext=\"review\"; type=\"pull-request\"; author=\"Ann\"; email=\"ann@example.test\"; time=\"" + when + "\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > PR"
	}
	maintainer := &resolve.Author{Name: "Maintainer", Email: "maint@example.test"}
	for _, tt := range []struct {
		name, header, section string
		author                resolve.Author
		when                  time.Time
		adopter               *resolve.Author
	}{
		{"an adopts hint of another text", "adopts=\"https://example.test/o/f#commit:e10000000000@a\"; ", section("https://example.test/o/f#commit:e10000000000@b", "2025-03-01T10:00:00Z"),
			resolve.Author{Name: "Ann", Email: "ann@example.test"}, time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC), maintainer},
		{"an original time that does not parse", "adopts=\"https://example.test/o/f#commit:e10000000000\"; ", section("https://example.test/o/f#commit:e10000000000", "not-a-date"),
			resolve.Author{Name: "Ann", Email: "ann@example.test"}, gitTime, maintainer},
		{"a section with no adopts field", "", section("https://example.test/o/f#commit:e10000000000", "2025-03-01T10:00:00Z"),
			*maintainer, gitTime, nil},
		{"an adopted copy of an imported item", "adopts=\"https://example.test/o/f#commit:e10000000000\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; ", section("https://example.test/o/f#commit:e10000000000", "2025-03-01T10:00:00Z"),
			resolve.Author{Name: "Carol", Email: "carol@example.test"}, time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC), maintainer},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDB(t)
			const repoURL, hash = "https://example.test/o/w", "c10000000000"
			message := "PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; " + tt.header + "state=\"open\"; v=\"0.1.0\"\n" + tt.section
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: reviewTestBranch, AuthorName: maintainer.Name, AuthorEmail: maintainer.Email,
				Message: message, Timestamp: gitTime}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := InsertReviewItem(ReviewItem{RepoURL: repoURL, Hash: hash, Branch: reviewTestBranch, Type: "pull-request", State: "open"}); err != nil {
				t.Fatalf("InsertReviewItem() error = %v", err)
			}
			item, err := GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
			if err != nil {
				t.Fatalf("GetReviewItem() error = %v", err)
			}
			pr := ReviewItemToPullRequest(*item)
			if pr.Author != tt.author || !pr.Timestamp.Equal(tt.when) {
				t.Errorf("Author, Timestamp = %+v, %v, want %+v, %v", pr.Author, pr.Timestamp, tt.author, tt.when)
			}
			if (pr.Adopter == nil) != (tt.adopter == nil) || pr.Adopter != nil && *pr.Adopter != *tt.adopter {
				t.Errorf("Adopter = %+v, want %+v", pr.Adopter, tt.adopter)
			}
		})
	}
}
