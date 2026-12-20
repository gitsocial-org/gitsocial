// search_adopter_test.go - Tests that a search card of an adopted copy keeps the facts that its verification mark reads
package tuisocial

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSearchCard_adoptedCopyKeepsItsAdopter: the issue and the pull request card of a search result of an adopted copy carry its adopts field and its adopter, so identity.VerifyTarget reads the item as a copy.
func TestSearchCard_adoptedCopyKeepsItsAdopter(t *testing.T) {
	adopter := &resolve.Author{Name: "Maintainer", Email: "maint@example.test"}
	item := search.Item{RepoURL: "https://example.test/team/up", Hash: "c0de00000003", AuthorName: "Ann", AuthorEmail: "ann@example.test",
		Adopts: "https://example.test/ann/fork#commit:a11000000003", Adopter: adopter}
	const id = "https://example.test/team/up#commit:c0de00000003"
	if got := searchItemToPMDisplayItem(item, id, "s", "").(tuicore.Item).Data.(pm.Issue); got.Adopts != item.Adopts || got.Adopter != adopter {
		t.Errorf("issue Adopts %q, Adopter %+v, want those of the result", got.Adopts, got.Adopter)
	}
	if got := searchItemToReviewDisplayItem(item, id, "s", "").(tuicore.Item).Data.(review.PullRequest); got.Adopts != item.Adopts || got.Adopter != adopter {
		t.Errorf("pull request Adopts %q, Adopter %+v, want those of the result", got.Adopts, got.Adopter)
	}
}

// TestSearchCard_copyHasNoAuthorMark: the issue and the pull request card of a search result of an adopted copy have no mark from the signed commit that the adopts field names, and the copy has no signer key.
func TestSearchCard_copyHasNoAuthorMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	fingerprint := "ABCDEF0123456789"
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a11000000004", RepoURL: "https://example.test/ann/fork", Branch: "gitmsg/pm",
		AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: "original", Timestamp: time.Now(), SignerKey: &fingerprint}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, ?, ?, 1, ?)`,
			fingerprint, "ann@example.test", string(identity.SourceForgeGPG), "example.test", time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	item := search.Item{RepoURL: "https://example.test/team/up", Hash: "c0de00000004", AuthorName: "Ann", AuthorEmail: "ann@example.test",
		Adopts: "https://example.test/ann/fork#commit:a11000000004@gitmsg/pm", Adopter: &resolve.Author{Name: "Maintainer", Email: "maint@example.test"}}
	const id = "https://example.test/team/up#commit:c0de00000004"
	if searchItemToPMDisplayItem(item, id, "s", "").(tuicore.Item).VerifiedEmail != "" {
		t.Error("issue card of the adopted copy is verified by the commit that its adopts field names, want no mark")
	}
	if searchItemToReviewDisplayItem(item, id, "s", "").(tuicore.Item).VerifiedEmail != "" {
		t.Error("pull request card of the adopted copy is verified by the commit that its adopts field names, want no mark")
	}
}

// TestSearchCard_verifiedIssueGivesTheEmail: the issue item of a search result whose commit is verified carries the email of the binding, and its card header has that email.
func TestSearchCard_verifiedIssueGivesTheEmail(t *testing.T) {
	testutil.OpenTempCache(t, "")
	fingerprint := "ABCDEF0123456789"
	if err := cache.InsertCommits([]cache.Commit{{Hash: "c0de00000005", RepoURL: "https://example.test/team/up", Branch: "gitmsg/pm",
		AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: "issue", Timestamp: time.Now(), SignerKey: &fingerprint}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, ?, ?, 1, ?)`,
			fingerprint, "ann@example.test", string(identity.SourceForgeGPG), "example.test", time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	item := search.Item{RepoURL: "https://example.test/team/up", Hash: "c0de00000005", AuthorName: "Ann", AuthorEmail: "ann@example.test"}
	display := searchItemToPMDisplayItem(item, "https://example.test/team/up#commit:c0de00000005", "s", "").(tuicore.Item)
	if display.VerifiedEmail != "ann@example.test" {
		t.Errorf("issue item VerifiedEmail = %q, want ann@example.test", display.VerifiedEmail)
	}
	if got := display.ToCard(nil).Header.VerifiedEmail; got != "ann@example.test" {
		t.Errorf("card header VerifiedEmail = %q, want ann@example.test", got)
	}
}
