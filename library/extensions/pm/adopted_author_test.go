// adopted_author_test.go - Tests of the author, the time and the adopter of an adopted issue
package pm

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestIssue_adoptedCopyShowsTheOriginal: an adopted copy shows the author and the time of its original, found by the commit key of the section, so an adopts hint of another text still gives them; Adopter is who made the copy.
func TestIssue_adoptedCopyShowsTheOriginal(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://example.test/o/w", "c10000000000"
	message := "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"https://example.test/o/f#commit:e10000000000@a\"; state=\"open\"; v=\"0.1.0\"\n" +
		"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Ann\"; email=\"ann@example.test\"; time=\"2025-03-01T10:00:00Z\"; ref=\"https://example.test/o/f#commit:e10000000000@b\"; v=\"0.1.0\"\n > Crash"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
		Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	item, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("GetPMItem() error = %v", err)
	}
	issue := PMItemToIssue(*item)
	if issue.Author.Name != "Ann" || issue.Author.Email != "ann@example.test" {
		t.Errorf("Author = %+v, want Ann <ann@example.test>", issue.Author)
	}
	if want := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC); !issue.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", issue.Timestamp, want)
	}
	if issue.Adopter == nil || issue.Adopter.Name != "Maintainer" || issue.Adopter.Email != "maint@example.test" {
		t.Errorf("Adopter = %+v, want Maintainer <maint@example.test>", issue.Adopter)
	}
}

// TestIssue_adoptedCopyOfAnImportedIssue: an adoption copies the origin fields of an imported fork issue, so the copy shows the origin author, and Adopter is still the git author of the copy.
func TestIssue_adoptedCopyOfAnImportedIssue(t *testing.T) {
	setupTestDB(t)
	const repoURL, hash = "https://example.test/o/w", "c10000000002"
	message := "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"https://example.test/o/f#commit:e10000000000\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; origin-platform=\"github\"; state=\"open\"; v=\"0.1.0\"\n" +
		"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Ann\"; email=\"ann@example.test\"; time=\"2025-03-01T10:00:00Z\"; ref=\"https://example.test/o/f#commit:e10000000000\"; v=\"0.1.0\"\n > Crash"
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
		Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	item, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		t.Fatalf("GetPMItem() error = %v", err)
	}
	issue := PMItemToIssue(*item)
	if issue.Author.Name != "Carol" || issue.Adopter == nil || issue.Adopter.Name != "Maintainer" || issue.Adopter.Email != "maint@example.test" {
		t.Errorf("Author = %+v, Adopter = %+v, want Carol and Maintainer <maint@example.test>", issue.Author, issue.Adopter)
	}
}
