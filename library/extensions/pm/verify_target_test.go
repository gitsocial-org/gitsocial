// verify_target_test.go - Tests of the commit and the email that verify the author of an issue
package pm

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestVerifyTarget_ofAnIssue: a copy that shows its original verifies the commit of the original with the shown email; a copy with no section of its original and an imported issue verify their own commit.
func TestVerifyTarget_ofAnIssue(t *testing.T) {
	const ref = "https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm"
	const repoURL, hash = "https://example.test/team/up", "c0b000000001"
	section := "\nGitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Bob\"; email=\"bob@example.test\"; time=\"2025-01-20T10:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash"
	own, fork := protocol.CommitKey{RepoURL: repoURL, Hash: hash}, protocol.CommitKey{RepoURL: "https://example.test/bob/fork", Hash: "b0b000000001"}
	for _, tt := range []struct {
		name, message string
		commit        protocol.CommitKey
		email         string
	}{
		{"an adopted copy", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; state=\"open\"; v=\"0.1.0\"" + section, fork, "bob@example.test"},
		{"an adopted copy with origin fields", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; state=\"open\"; v=\"0.1.0\"" + section, fork, "carol@example.test"},
		{"an adopted copy with no section", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; state=\"open\"; v=\"0.1.0\"", own, "maint@example.test"},
		{"an imported issue", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; state=\"open\"; v=\"0.1.0\"", own, "carol@example.test"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDB(t)
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: pmTestBranch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test", Message: tt.message, Timestamp: adoptTime}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := InsertPMItem(PMItem{RepoURL: repoURL, Hash: hash, Branch: pmTestBranch, Type: "issue", State: "open"}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
			item, err := GetPMItem(own)
			if err != nil {
				t.Fatalf("GetPMItem() error = %v", err)
			}
			issue := PMItemToIssue(*item)
			commit, email := identity.VerifyTarget(own, issue.Adopts, issue.Adopter, issue.Author)
			if commit != tt.commit || email != tt.email {
				t.Errorf("VerifyTarget() = %+v, %q, want %+v, %q", commit, email, tt.commit, tt.email)
			}
		})
	}
}
