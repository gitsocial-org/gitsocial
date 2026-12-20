// person_key_test.go - Tests that a binding is stored and found by the key of a person
package identity

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// storedEmails returns each email of a table of the cache.
func storedEmails(t *testing.T, table string) []string {
	t.Helper()
	emails, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT email FROM ` + table)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var e string
			if err := rows.Scan(&e); err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	return emails
}

// TestBindings_emailCase: a forge source matches an email in another case, the noreply email of a stored key block for the GPG source, the writer stores the key, and each reader finds the binding for each case of the email.
func TestBindings_emailCase(t *testing.T) {
	block, fp, _ := testKeyBlock(t, "alice@example.com")
	tests := []struct {
		name, host, writeEmail, person, fp string
		forge                              *recordingForge
	}{
		{"forge gpg", "case-gpg.example.com", "Alice@Users.Noreply.GitHub.com", "alice@users.noreply.github.com", fp, &recordingForge{}},
		{"forge api", "case-api.example.com", "alice@example.com", "alice@example.com", fp, &recordingForge{verResult: &forge.CommitVerification{Verified: true, AuthorEmail: "Alice@Example.COM", CommitterEmail: "Alice@Example.COM", AccountID: "1"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fp := tt.fp
			setupTestCache(t)
			tt.forge.host = tt.host
			if tt.forge.verResult == nil {
				tt.forge.verResult = &forge.CommitVerification{}
			}
			forge.Register(tt.forge)
			if err := storeForgeBlock(tt.host, "alice", block); err != nil {
				t.Fatalf("storeForgeBlock: %v", err)
			}
			repoURL := protocol.RepoID("https://" + tt.host + "/alice/foo")
			if err := cache.InsertCommits([]cache.Commit{{Hash: "abc123def456", RepoURL: repoURL, Branch: "main", AuthorName: "Alice", AuthorEmail: tt.writeEmail, Message: "m", Timestamp: time.Now(), SignerKey: ptrString(fp)}}); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			b, err := VerifyBinding(fp, tt.writeEmail, repoURL, "abc123def456")
			if err != nil || !b.Verified {
				t.Fatalf("VerifyBinding() = %+v, %v, want a verified binding", b, err)
			}
			for _, e := range storedEmails(t, "core_verified_bindings") {
				if e != tt.person {
					t.Errorf("stored email = %q, want the key of the person", e)
				}
			}
			for _, email := range []string{tt.person, strings.ToUpper(tt.person), tt.writeEmail} {
				if !IsVerified(fp, email) {
					t.Errorf("IsVerified(%q) = false", email)
				}
				if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: "abc123def456"}, email) {
					t.Errorf("IsVerifiedCommit(%q) = false", email)
				}
				if got := LookupBinding(fp, email); got == nil || !got.Verified {
					t.Errorf("LookupBinding(%q) = %+v", email, got)
				}
			}
			if got := VerifiedItem(protocol.CommitKey{RepoURL: repoURL, Hash: "abc123def456"}); got.Author == "" {
				t.Errorf("VerifiedItem() = %+v, want the author mark", got)
			}
		})
	}
}

// TestResolveIdentity_storesTheKey: the stored answer is the row of the host of the person key, and the result of a pair reads it for each case of the email.
func TestResolveIdentity_storesTheKey(t *testing.T) {
	setupTestCache(t)
	declared, signer := testSSHKey("key")
	requests := 0
	withDomainServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"identities":{"alice":{"key":"` + declared + `"}}}`))
	})
	if _, err := ResolveIdentity("ALICE@Example.test"); err != nil {
		t.Fatalf("ResolveIdentity() error = %v", err)
	}
	if _, answered, _, ok := storedDomain(t, "example.test"); !ok || !answered {
		t.Errorf("row of example.test = %v, answered %v, want the answer of the host", ok, answered)
	}
	for _, email := range []string{"alice@example.test", "Alice@EXAMPLE.test"} {
		if got := domainResult(signer, email); got != domainAttested {
			t.Errorf("domainResult(%q) = %d, want attested", email, got)
		}
	}
	if requests != 1 {
		t.Errorf("server requests = %d, want 1", requests)
	}
}
