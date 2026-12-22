// attestations_test.go - Tests of the fact of each signed commit of a repository
package identity

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const attestRepo = protocol.RepoID("https://example.test/team/attest")

// insertKeyedRow writes a row of the repository with the author email and the signer key on each branch; nil is a key that is not read.
func insertKeyedRow(t *testing.T, hash, email string, key *string, branches ...string) {
	t.Helper()
	if len(branches) == 0 {
		branches = []string{"main"}
	}
	for _, branch := range branches {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: attestRepo, Branch: branch, AuthorName: "Signer", AuthorEmail: email, Message: "m", Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC), SignerKey: key}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
}

// attestRows returns the hash and the author email of each row of the repository.
func attestRows(t *testing.T) []cache.Commit {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]cache.Commit, error) {
		r, err := db.Query(`SELECT hash, author_email FROM core_commits WHERE repo_url = ?`, attestRepo)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []cache.Commit
		for r.Next() {
			var c cache.Commit
			if err := r.Scan(&c.Hash, &c.AuthorEmail); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, r.Err()
	})
	if err != nil {
		t.Fatalf("read the rows: %v", err)
	}
	return rows
}

// TestAttestations_equalTheBadgeReader: on rows of each key form, email case, source and result, a forge key and its end of 16 characters with a binding included, a commit is attested when and only when IsVerifiedCommit with the author email of its row is true, with the email of the binding, with the domain source on and off; the forge_signed and the ForgeKey facts are no attestation of a person.
func TestAttestations_equalTheBadgeReader(t *testing.T) {
	setupTestCache(t)
	const fingerprint = "0123456789ABCDEF0123456789ABCDEF01234567"
	const forgeKey = "F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0"
	keys := []string{"SHA256:ann0key", fingerprint, fingerprint[24:], "SHORTKEY", "", forgeKey, forgeKey[24:]}
	emails := []string{"ann@example.test", "Ann@Example.Test", " ann@example.test\t", "bob@example.test", ""}
	n := 0
	for _, key := range keys {
		for _, email := range emails {
			k := key
			insertKeyedRow(t, fmt.Sprintf("a%011d", n), email, &k)
			n++
		}
	}
	insertKeyedRow(t, "b00000000001", "ann@example.test", nil)
	two := "SHA256:ann0key"
	insertKeyedRow(t, "b00000000002", "ann@example.test", &two, "main", "gitmsg/social")
	at := time.Now().UTC()
	for _, b := range []Binding{
		{KeyFingerprint: "SHA256:ann0key", Email: "ann@example.test", Source: SourceDNS, Verified: true, ResolvedAt: at},
		{KeyFingerprint: fingerprint[24:], Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: fingerprint, Email: "bob@example.test", Source: SourceForgeGPG, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: fingerprint, Email: "ann@example.test", Source: SourceDNS, Verified: false, ResolvedAt: at},
		{KeyFingerprint: "SHORTKEY", Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: false, ResolvedAt: at},
		{KeyFingerprint: "KEY", Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: forgeKey, Source: SourceForgeSigned, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: forgeKey, Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: forgeKey[24:], Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
	} {
		insertTestBinding(t, &b)
	}
	for _, dns := range []bool{true, false} {
		prev := IsDNSVerificationEnabled()
		SetDNSVerificationEnabled(dns)
		got, err := Attestations(attestRepo)
		SetDNSVerificationEnabled(prev)
		if err != nil {
			t.Fatalf("Attestations: %v", err)
		}
		rows := attestRows(t)
		attested := 0
		for _, r := range rows {
			SetDNSVerificationEnabled(dns)
			want := IsVerifiedCommit(protocol.CommitKey{RepoURL: attestRepo, Hash: r.Hash}, r.AuthorEmail)
			SetDNSVerificationEnabled(prev)
			a, ok := got[r.Hash]
			if is := ok && !a.Denied && !a.ForgeKey && a.Source != SourceForgeSigned; is != want {
				t.Errorf("dns %v, %s <%s>: attested %v, IsVerifiedCommit %v", dns, r.Hash, r.AuthorEmail, is, want)
			}
			if want {
				attested++
				if a.Email != NormalizeEmail(r.AuthorEmail) {
					t.Errorf("dns %v, %s: email %q, want the key of %q", dns, r.Hash, a.Email, r.AuthorEmail)
				}
			}
		}
		if attested == 0 {
			t.Errorf("dns %v: no attested row, the cases prove nothing", dns)
		}
	}
}

// TestAttestations_denied: a negative dns row and no positive row deny; a negative forge row, a row with no key and the source off give nothing; a positive row wins, with the first source of forge_api, forge_gpg, dns and its host.
func TestAttestations_denied(t *testing.T) {
	setupTestCache(t)
	at := time.Now().UTC()
	rows := []struct {
		hash, key string
		bindings  []Binding
	}{
		{"c00000000001", "SHA256:denied", []Binding{{Source: SourceDNS}}},
		{"c00000000002", "SHA256:forgeno", []Binding{{Source: SourceForgeAPI, ForgeHost: "github.com"}}},
		{"c00000000003", "", nil},
		{"c00000000004", "SHA256:both", []Binding{{Source: SourceDNS}, {Source: SourceForgeGPG, ForgeHost: "github.com", Verified: true}}},
		{"c00000000005", "SHA256:three", []Binding{{Source: SourceDNS, Verified: true}, {Source: SourceForgeGPG, ForgeHost: "github.com", Verified: true}, {Source: SourceForgeAPI, ForgeHost: "forge.example", Verified: true}}},
		{"c00000000006", "SHA256:dnsonly", []Binding{{Source: SourceDNS, Verified: true}}},
	}
	for _, r := range rows {
		key := r.key
		if r.key == "" {
			insertKeyedRow(t, r.hash, "ann@example.test", nil)
			continue
		}
		insertKeyedRow(t, r.hash, "Ann@example.test", &key)
		for _, b := range r.bindings {
			b.KeyFingerprint, b.Email, b.ResolvedAt = r.key, "ann@example.test", at
			insertTestBinding(t, &b)
		}
	}
	for _, tt := range []struct {
		dns  bool
		want map[string]Attestation
	}{
		{true, map[string]Attestation{
			"c00000000001": {Denied: true},
			"c00000000004": {Email: "ann@example.test", Source: SourceForgeGPG, Host: "github.com"},
			"c00000000005": {Email: "ann@example.test", Source: SourceForgeAPI, Host: "forge.example"},
			"c00000000006": {Email: "ann@example.test", Source: SourceDNS},
		}},
		{false, map[string]Attestation{
			"c00000000004": {Email: "ann@example.test", Source: SourceForgeGPG, Host: "github.com"},
			"c00000000005": {Email: "ann@example.test", Source: SourceForgeAPI, Host: "forge.example"},
		}},
	} {
		prev := IsDNSVerificationEnabled()
		SetDNSVerificationEnabled(tt.dns)
		got, err := Attestations(attestRepo)
		SetDNSVerificationEnabled(prev)
		if err != nil {
			t.Fatalf("Attestations: %v", err)
		}
		if fmt.Sprint(got) != fmt.Sprint(tt.want) {
			t.Errorf("dns %v: Attestations = %v, want %v", tt.dns, got, tt.want)
		}
	}
}

// TestAttestations_forgeKeyWithNoFact: a commit with no other fact whose signer key of 16 characters ends the key of a forge_signed row gets the ForgeKey fact, also with a positive binding of the key to its author email; the exact key keeps the forge_signed fact, and a key of 16 characters that ends no forge key gets none.
func TestAttestations_forgeKeyWithNoFact(t *testing.T) {
	setupTestCache(t)
	const forgeKey = "F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0F0"
	short, exact, other := forgeKey[24:], forgeKey, "0123456789ABCDEF"
	insertKeyedRow(t, "f00000000001", "ann@example.test", &short, "main", "gitmsg/social")
	insertKeyedRow(t, "f00000000002", "ann@example.test", &exact)
	insertKeyedRow(t, "f00000000003", "ann@example.test", &other)
	at := time.Now().UTC()
	for _, b := range []Binding{
		{KeyFingerprint: forgeKey, Source: SourceForgeSigned, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
		{KeyFingerprint: short, Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", Verified: true, ResolvedAt: at},
	} {
		insertTestBinding(t, &b)
	}
	got, err := Attestations(attestRepo)
	want := map[string]Attestation{"f00000000001": {ForgeKey: true}, "f00000000002": {Source: SourceForgeSigned, Host: "github.com"}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Attestations() = %v, %v, want %v", got, err, want)
	}
}
