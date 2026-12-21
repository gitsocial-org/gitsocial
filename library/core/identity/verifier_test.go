// verifier_test.go - Tests for verifier helpers and per-source cache semantics
package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// --- Pure helpers ---

func TestNormalizeSignerKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{"abcdef", "ABCDEF"},
		{"ABCDEF", "ABCDEF"},
		{"  abc  ", "ABC"},
		{"SHA256:base64+/=", "SHA256:base64+/="},
		{"", ""},
	}
	for _, tt := range tests {
		if got := NormalizeSignerKey(tt.in); got != tt.want {
			t.Errorf("NormalizeSignerKey(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
}

func TestMatchesFingerprint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want bool
	}{
		{"ABCDEF1234567890", "ABCDEF1234567890", true},
		// A 16-char long key ID matches the full 40-char fingerprint it ends.
		{"AAAABBBBCCCCDDDDEEEEFFFF0000111122223333", "EEEEFFFF0000111122223333", true},
		{"EEEEFFFF0000111122223333", "AAAABBBBCCCCDDDDEEEEFFFF0000111122223333", true},
		// Suffixes shorter than a long key ID (16) are too weak to attest.
		{"1234567890", "ABCDEF1234567890", false},
		{"ABCDEF1234567890", "1234567890", false},
		{"DEADBEEF", "ABCDEF1234567890", false},
		{"", "ABCDEF", false},
		{"ABCDEF", "", false},
	}
	for _, tt := range tests {
		if got := matchesFingerprint(tt.a, tt.b); got != tt.want {
			t.Errorf("matchesFingerprint(%q, %q) = %v; want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestSshKeyMatches(t *testing.T) {
	t.Parallel()
	// Compute expected SHA256 fingerprint of a known base64 blob
	rawBlob := []byte("test-ssh-key-bytes")
	declared := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(rawBlob)
	digest := sha256.Sum256(rawBlob)
	signerSHA := "SHA256:" + base64.StdEncoding.EncodeToString(digest[:])
	// Trim trailing '=' padding (matches sshKeyMatches behavior)
	for len(signerSHA) > 0 && signerSHA[len(signerSHA)-1] == '=' {
		signerSHA = signerSHA[:len(signerSHA)-1]
	}

	t.Run("matching SSH key", func(t *testing.T) {
		if !sshKeyMatches(declared, signerSHA) {
			t.Errorf("expected match for SSH key + its SHA256")
		}
	})
	t.Run("mismatched SSH key", func(t *testing.T) {
		if sshKeyMatches(declared, "SHA256:wronghash") {
			t.Error("expected no match for unrelated SHA256")
		}
	})
	t.Run("GPG declared key suffix match", func(t *testing.T) {
		if !sshKeyMatches("gpg:AAAABBBBCCCCDDDDEEEEFFFF0000111122223333", "EEEEFFFF0000111122223333") {
			t.Error("expected long-key-ID suffix match against gpg:<fingerprint>")
		}
		if sshKeyMatches("gpg:1234567890ABCDEF", "ABCDEF") {
			t.Error("suffix shorter than a long key ID must not match")
		}
	})
	t.Run("malformed declared key", func(t *testing.T) {
		if sshKeyMatches("only-one-field", "SHA256:anything") {
			t.Error("expected no match for malformed declared key")
		}
	})
	t.Run("empty inputs", func(t *testing.T) {
		if sshKeyMatches("", "SHA256:x") || sshKeyMatches("ssh-ed25519 abc", "") {
			t.Error("empty inputs should not match")
		}
	})
}

// TestNoreplyLogin: a noreply email gives its login in lower case, with or without the id, and each other email, and a login that is not 1 to 39 letters, digits and hyphens, gives none.
func TestNoreplyLogin(t *testing.T) {
	t.Parallel()
	for _, email := range []string{"12345+Alice@users.noreply.github.com", "alice@users.noreply.github.com"} {
		if got := noreplyLogin(email); got != "alice" {
			t.Errorf("noreplyLogin(%q) = %q, want alice", email, got)
		}
	}
	if login := strings.Repeat("a", 38) + "-"; noreplyLogin(login+"@users.noreply.github.com") != login {
		t.Errorf("noreplyLogin() of a login of 39 characters = %q, want %q", noreplyLogin(login+"@users.noreply.github.com"), login)
	}
	for _, email := range []string{"alice@example.com", "x+alice@users.noreply.github.com", "+alice@users.noreply.github.com", "",
		"eve/repo@users.noreply.github.com", "eve?x@users.noreply.github.com", "eve#x@users.noreply.github.com", "eve x@users.noreply.github.com",
		"@users.noreply.github.com", "12345+@users.noreply.github.com", strings.Repeat("a", 40) + "@users.noreply.github.com"} {
		if got := noreplyLogin(email); got != "" {
			t.Errorf("noreplyLogin(%q) = %q, want none", email, got)
		}
	}
}

func TestHostOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{"https://github.com/alice/foo", "github.com"},
		{"https://Example.COM/alice/foo", "example.com"},
		{"git@gitlab.com:alice/foo", "gitlab.com"},
		{"", ""},
		{"not a url", ""},
	}
	for _, tt := range tests {
		if got := hostOf(protocol.RepoID(tt.in)); got != tt.want {
			t.Errorf("hostOf(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
}

// --- Cache-backed lookups ---

func ptrString(s string) *string { return &s }

func setupTestCache(t *testing.T) {
	t.Helper()
	testutil.OpenTempCache(t, "")
}

// withDNSEnabled flips the DNS verification flag on for the duration of a test
// and restores the prior value at cleanup. Use when a test needs DNS sources to
// participate in lookups.
func withDNSEnabled(t *testing.T) {
	t.Helper()
	prev := IsDNSVerificationEnabled()
	SetDNSVerificationEnabled(true)
	t.Cleanup(func() { SetDNSVerificationEnabled(prev) })
}

// insertTestBinding writes a binding row directly, bypassing storeBinding for
// precise control over resolved_at (used to test TTL expiry).
func insertTestBinding(t *testing.T, b *Binding) {
	t.Helper()
	verified := 0
	if b.Verified {
		verified = 1
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(
			`INSERT OR REPLACE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, forge_account, verified, resolved_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			b.KeyFingerprint, b.Email, string(b.Source), b.ForgeHost,
			nullableString(b.ForgeAccount), verified, b.ResolvedAt.UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
}

func TestIsVerified(t *testing.T) {
	setupTestCache(t)
	insertTestBinding(t, &Binding{
		KeyFingerprint: "ABCDEF1234567890",
		Email:          "alice@example.com",
		Source:         SourceForgeGPG,
		ForgeHost:      "github.com",
		ResolvedAt:     time.Now(),
		Verified:       true,
	})

	if !IsVerified("ABCDEF1234567890", "alice@example.com") {
		t.Error("expected verified for full fingerprint match")
	}
	if IsVerified("1234567890", "alice@example.com") {
		t.Error("suffix shorter than a long key ID must not verify")
	}
	insertTestBinding(t, &Binding{
		KeyFingerprint: "AAAABBBBCCCCDDDDEEEEFFFF0000111122223333",
		Email:          "carol@example.com",
		Source:         SourceForgeGPG,
		ForgeHost:      "github.com",
		ResolvedAt:     time.Now(),
		Verified:       true,
	})
	if !IsVerified("EEEEFFFF0000111122223333", "carol@example.com") {
		t.Error("expected verified for long-key-ID suffix of the bound fingerprint")
	}
	if !IsVerified("ABCDEF1234567890", "ALICE@EXAMPLE.COM") {
		t.Error("expected case-insensitive email match")
	}
	if IsVerified("DEADBEEF", "alice@example.com") {
		t.Error("expected not verified for different key")
	}
	if IsVerified("ABCDEF1234567890", "bob@example.com") {
		t.Error("expected not verified for different email")
	}
	if IsVerified("", "alice@example.com") || IsVerified("ABC", "") {
		t.Error("empty inputs should not verify")
	}
}

func TestIsVerified_negativeBindingNotCounted(t *testing.T) {
	setupTestCache(t)
	insertTestBinding(t, &Binding{
		KeyFingerprint: "DEADBEEF",
		Email:          "alice@example.com",
		Source:         SourceForgeGPG,
		ForgeHost:      "github.com",
		ResolvedAt:     time.Now(),
		Verified:       false,
	})
	if IsVerified("DEADBEEF", "alice@example.com") {
		t.Error("negative binding should not satisfy IsVerified")
	}
}

func TestIsVerifiedCommit(t *testing.T) {
	setupTestCache(t)
	const repoURL = "https://github.com/alice/foo"
	const hash = "abc123def456"
	const email = "alice@example.com"
	const fp = "ABCDEFFINGERPRINT"

	// Insert a commit row with a signer key
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: repoURL, Branch: "main",
		AuthorName: "Alice", AuthorEmail: email,
		Message: "test", Timestamp: time.Now(), SignerKey: ptrString(fp),
	}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}

	// Without a binding: not verified
	if IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: hash}, email) {
		t.Error("expected not verified before binding stored")
	}

	// Add positive binding
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com",
		ResolvedAt: time.Now(), Verified: true,
	})

	if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: hash}, email) {
		t.Error("expected verified after binding stored")
	}
	if IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: "wronghash000"}, email) {
		t.Error("wrong hash should not verify")
	}
	if IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: hash}, "wrong@example.com") {
		t.Error("wrong email should not verify")
	}
}

func TestLookupBinding_PrefersPositiveOverNegative(t *testing.T) {
	setupTestCache(t)
	withDNSEnabled(t)
	const fp = "FINGERPRINT123"
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com",
		ResolvedAt: time.Now(), Verified: false,
	})
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceDNS, ForgeHost: "",
		ResolvedAt: time.Now(), Verified: true,
	})
	got := LookupBinding(fp, email)
	if got == nil {
		t.Fatal("expected non-nil binding")
	}
	if !got.Verified {
		t.Errorf("expected positive binding; got source=%s verified=%v", got.Source, got.Verified)
	}
	if got.Source != SourceDNS {
		t.Errorf("expected DNS source for positive; got %s", got.Source)
	}
}

func TestLookupBinding_RanksForgeAPIOverGPGOverDNS(t *testing.T) {
	setupTestCache(t)
	withDNSEnabled(t)
	const fp = "FINGERPRINT456"
	const email = "alice@example.com"
	now := time.Now()
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceDNS, ForgeHost: "", ResolvedAt: now, Verified: true,
	})
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com", ResolvedAt: now, Verified: true,
	})
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeAPI, ForgeHost: "github.com", ResolvedAt: now, Verified: true,
	})
	got := LookupBinding(fp, email)
	if got == nil || got.Source != SourceForgeAPI {
		t.Errorf("expected forge_api; got %+v", got)
	}
}

// TestDNSVerification_Off_ExcludesDNSBindings: with the domain source off, a dns row gives no badge and no binding.
func TestDNSVerification_Off_ExcludesDNSBindings(t *testing.T) {
	setupTestCache(t)
	defer SetDNSVerificationEnabled(IsDNSVerificationEnabled())
	SetDNSVerificationEnabled(false)
	const fp = "DNSGATEFP"
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceDNS, ForgeHost: "",
		ResolvedAt: time.Now(), Verified: true,
	})
	if IsVerified(fp, email) {
		t.Error("DNS-source positive should NOT count when DNS verification is disabled")
	}
	if got := LookupBinding(fp, email); got != nil {
		t.Errorf("LookupBinding should ignore DNS rows when disabled; got %+v", got)
	}
}

func TestDNSVerification_Enabled_IncludesDNSBindings(t *testing.T) {
	setupTestCache(t)
	withDNSEnabled(t)
	const fp = "DNSENABLEDFP"
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceDNS, ForgeHost: "",
		ResolvedAt: time.Now(), Verified: true,
	})
	if !IsVerified(fp, email) {
		t.Error("DNS-source positive should count when DNS verification is enabled")
	}
}

func TestDNSVerification_Disabled_ForgeBindingStillCounts(t *testing.T) {
	setupTestCache(t)
	const fp = "FORGEONLYFP"
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com",
		ResolvedAt: time.Now(), Verified: true,
	})
	if !IsVerified(fp, email) {
		t.Error("forge binding should count regardless of DNS toggle")
	}
}

// TestLookupBinding_TTLExpiry: a positive row of each age is a binding, and a negative row older than 1 hour is none.
func TestLookupBinding_TTLExpiry(t *testing.T) {
	setupTestCache(t)
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: "OLDPOSITIVEFP", Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com",
		ResolvedAt: time.Now().Add(-25 * time.Hour), Verified: true,
	})
	if got := LookupBinding("OLDPOSITIVEFP", email); got == nil || !got.Verified {
		t.Errorf("LookupBinding() of a positive row of 25 hours = %+v, want the row", got)
	}
	insertTestBinding(t, &Binding{
		KeyFingerprint: "OLDNEGATIVEFP", Email: email,
		Source: SourceForgeAPI, ForgeHost: "github.com",
		ResolvedAt: time.Now().Add(-2 * time.Hour), Verified: false,
	})
	if LookupBinding("OLDNEGATIVEFP", email) != nil {
		t.Error("expected nil when only expired negative bindings exist")
	}
}

func TestLookupPerSource_ExactSourceAndHost(t *testing.T) {
	setupTestCache(t)
	const fp = "PERSOURCEFP"
	const email = "alice@example.com"
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: "github.com",
		ResolvedAt: time.Now(), Verified: true,
	})
	if got := lookupPerSource(fp, email, SourceForgeGPG, "github.com"); got == nil {
		t.Error("expected hit for matching source+host")
	}
	if got := lookupPerSource(fp, email, SourceForgeAPI, "github.com"); got != nil {
		t.Error("different source should not hit")
	}
	if got := lookupPerSource(fp, email, SourceForgeGPG, "gitlab.com"); got != nil {
		t.Error("different host should not hit")
	}
}

// --- Multi-source verification semantics ---

// recordingForge tracks calls and returns canned responses, for testing
// VerifyBinding without real network.
type recordingForge struct {
	host      string
	gpgBlock  string
	gpgErr    error
	gpgCalls  int
	verResult *forge.CommitVerification
	verErr    error
	verCalls  int
}

func (r *recordingForge) Host() string         { return r.host }
func (r *recordingForge) SigningLogin() string { return "" }
func (r *recordingForge) SigningEmail() string { return "" }
func (r *recordingForge) FetchGPGKeys(ctx context.Context, user string) (string, error) {
	r.gpgCalls++
	return r.gpgBlock, r.gpgErr
}

// testKeyBlock makes an OpenPGP key with a user id of the email and an encryption subkey, and returns its armored public block and the fingerprints of the key and the subkey.
func testKeyBlock(t *testing.T, email string) (string, string, string) {
	t.Helper()
	entity, err := openpgp.NewEntity("Test", "", email, &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	if err != nil {
		t.Fatalf("NewEntity: %v", err)
	}
	var block bytes.Buffer
	w, err := armor.Encode(&block, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatalf("armor: %v", err)
	}
	if err := entity.Serialize(w); err != nil {
		t.Fatalf("serialize the key: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close the armor: %v", err)
	}
	fingerprint := func(raw []byte) string { return strings.ToUpper(hex.EncodeToString(raw)) }
	return block.String(), fingerprint(entity.PrimaryKey.Fingerprint), fingerprint(entity.Subkeys[0].PublicKey.Fingerprint)
}
func (r *recordingForge) FetchCommitVerification(ctx context.Context, owner, repo, sha string) (*forge.CommitVerification, error) {
	r.verCalls++
	return r.verResult, r.verErr
}

func TestVerifyBinding_AnyPositiveSourceWins_FastPath(t *testing.T) {
	setupTestCache(t)
	const fp = "ANYWINSFP"
	const email = "alice@example.com"
	// Pre-cache a positive on forge_api; fast path should return without
	// touching adapters or DNS.
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeAPI, ForgeHost: "github.com",
		ResolvedAt: time.Now(), Verified: true,
	})

	b, err := VerifyBinding(fp, email, "https://github.com/alice/foo", testFullHash)
	if err != nil {
		t.Fatalf("VerifyBinding: %v", err)
	}
	if !b.Verified || b.Source != SourceForgeAPI {
		t.Errorf("expected forge_api positive; got %+v", b)
	}
}

func TestVerifyBinding_NegativeOnOneSourceDoesNotPoisonOthers(t *testing.T) {
	setupTestCache(t)
	const fp = "NOPOISONFP"
	const email = "alice@example.com"
	const host = "no-poison-test.example.com"

	// Cache a fresh negative on forge_gpg.
	insertTestBinding(t, &Binding{
		KeyFingerprint: fp, Email: email,
		Source: SourceForgeGPG, ForgeHost: host,
		ResolvedAt: time.Now(), Verified: false,
	})

	// Register a forge whose commits API affirms the binding.
	rf := &recordingForge{
		host: host,
		verResult: &forge.CommitVerification{
			Verified:       true,
			AuthorEmail:    email,
			CommitterEmail: email,
			AccountID:      "12345",
		},
	}
	forge.Register(rf)

	b, err := VerifyBinding(fp, email, "https://"+host+"/alice/foo", testFullHash)
	if err != nil {
		t.Fatalf("VerifyBinding: %v", err)
	}
	if !b.Verified {
		t.Errorf("expected verified via forge_api despite forge_gpg negative cache; got %+v", b)
	}
	if b.Source != SourceForgeAPI {
		t.Errorf("expected source=forge_api; got %s", b.Source)
	}

	// Confirm the verifier did NOT call FetchGPGKeys (cached negative honored)
	if rf.gpgCalls != 0 {
		t.Errorf("expected no GPG fetch (cache hit on negative); got %d calls", rf.gpgCalls)
	}
	// Confirm it DID call commits API (no cache for that source yet)
	if rf.verCalls != 1 {
		t.Errorf("expected 1 commits-API call; got %d", rf.verCalls)
	}
}

func TestVerifyBinding_AllSourcesNegative_StoresPerSource(t *testing.T) {
	setupTestCache(t)
	const fp = "ALLNEGFP"
	const email = "alice@example.com"
	const host = "all-neg-test.example.com"

	// Forge that declines on both endpoints.
	rf := &recordingForge{
		host:      host,
		gpgErr:    nil,
		gpgBlock:  "", // empty → no match → nil binding from tryForgeGPG
		verResult: &forge.CommitVerification{Verified: false},
	}
	forge.Register(rf)

	b, err := VerifyBinding(fp, email, "https://"+host+"/alice/foo", testFullHash)
	if err != nil {
		t.Fatalf("VerifyBinding: %v", err)
	}
	if b.Verified {
		t.Errorf("expected not verified; got %+v", b)
	}

	// Verify per-source negative bindings were recorded
	if got := lookupPerSource(fp, email, SourceForgeGPG, host); got == nil || got.Verified {
		t.Errorf("expected forge_gpg negative recorded; got %+v", got)
	}
	if got := lookupPerSource(fp, email, SourceForgeAPI, host); got == nil || got.Verified {
		t.Errorf("expected forge_api negative recorded; got %+v", got)
	}
	// DNS attempt may or may not have populated a row depending on whether
	// ResolveIdentity errored; either is acceptable.
}

func TestVerifyBinding_EmptyInputsErr(t *testing.T) {
	setupTestCache(t)
	if _, err := VerifyBinding("", "alice@example.com", "", ""); err == nil {
		t.Error("expected error for empty signer key")
	}
	if _, err := VerifyBinding("ABC", "", "", ""); err == nil {
		t.Error("expected error for empty email")
	}
}

// TestFindUserSignerKey_emailCase: the signer key of the user is found on a commit whose author email differs in case from the email of the user.
func TestFindUserSignerKey_emailCase(t *testing.T) {
	setupTestCache(t)
	const repoURL = "https://github.com/alice/case"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "abc123def457", RepoURL: repoURL, Branch: "main", AuthorName: "Alice", AuthorEmail: "Alice@Example.com",
		Message: "test", Timestamp: time.Now(), SignerKey: ptrString("ABCDEFFINGERPRINT"),
	}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	for _, email := range []string{"alice@example.com", "Alice@Example.com"} {
		if got := FindUserSignerKey(repoURL, email); got != "ABCDEFFINGERPRINT" {
			t.Errorf("FindUserSignerKey(%q) = %q, want the key of the commit", email, got)
		}
	}
}

// TestVerifyBinding_forgeGPGSubkey: a commit signed by a subkey of a stored key block of the login of its noreply email gets its binding, and no check makes a forge request.
func TestVerifyBinding_forgeGPGSubkey(t *testing.T) {
	setupTestCache(t)
	const email = "alice@users.noreply.github.com"
	const host = "subkey-test.forge.example"
	block, _, subkey := testKeyBlock(t, "alice@example.com")
	signer := subkey[len(subkey)-16:]
	rf := &recordingForge{host: host, gpgBlock: block, verResult: &forge.CommitVerification{}}
	forge.Register(rf)
	if err := storeForgeBlock(host, "alice", block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	repoURL := protocol.RepoID("https://" + host + "/alice/foo")
	b, err := VerifyBinding(signer, email, repoURL, testFullHash)
	if err != nil || b == nil || !b.Verified || b.Source != SourceForgeGPG {
		t.Fatalf("first check = %+v, %v; want a forge_gpg binding", b, err)
	}
	if !IsVerified(signer, email) {
		t.Error("IsVerified of the subkey is false after its binding")
	}
	if got := LookupBinding(signer, email); got == nil || !got.Verified {
		t.Errorf("LookupBinding of the subkey = %+v, want the binding", got)
	}
	if _, err := VerifyBinding(signer, email, repoURL, testFullHash); err != nil {
		t.Fatalf("second check: %v", err)
	}
	if rf.gpgCalls != 0 {
		t.Errorf("forge GPG requests = %d, want none", rf.gpgCalls)
	}
}

// TestVerifyBinding_committerIsNotTheAuthor: a commits API answer whose committer is another person, or is empty, gives no binding, and a committer that is the author gives one.
func TestVerifyBinding_committerIsNotTheAuthor(t *testing.T) {
	const email = "alice@example.com"
	for _, tt := range []struct {
		name, committer string
		want            bool
	}{
		{"another committer", "mallory@example.com", false},
		{"no committer", "", false},
		{"the author", "Alice@Example.com", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			host := strings.ReplaceAll(tt.name, " ", "-") + ".committer.example"
			forge.Register(&recordingForge{host: host, verResult: &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: tt.committer, AccountID: "4242"}})
			b, err := VerifyBinding("ABCDEF1234567890", email, protocol.RepoID("https://"+host+"/alice/foo"), testFullHash)
			if err != nil || b == nil || b.Verified != tt.want {
				t.Errorf("VerifyBinding() = %+v, %v, want verified %v", b, err, tt.want)
			}
		})
	}
}

// TestVerifyBinding_noreplyOfAnotherLogin: a stored key block of a login binds no noreply email of another login, and binds the noreply email of the login also when the case of the login differs.
func TestVerifyBinding_noreplyOfAnotherLogin(t *testing.T) {
	block, fingerprint, _ := testKeyBlock(t, "alice@example.com")
	signer := fingerprint[len(fingerprint)-16:]
	for _, tt := range []struct {
		name, owner, email string
		want               bool
	}{
		{"another login", "alice", "12345+mallory@users.noreply.github.com", false},
		{"another login with no id", "alice", "mallory@users.noreply.github.com", false},
		{"the owner in another case", "Alice", "12345+alice@users.noreply.github.com", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			host := strings.ReplaceAll(tt.name, " ", "-") + ".noreply.example"
			forge.Register(&recordingForge{host: host, gpgBlock: block})
			if err := storeForgeBlock(host, tt.owner, block); err != nil {
				t.Fatalf("storeForgeBlock: %v", err)
			}
			b, err := VerifyBinding(signer, tt.email, protocol.RepoID("https://"+host+"/"+tt.owner+"/foo"), testFullHash)
			if err != nil || b == nil || b.Verified != tt.want {
				t.Errorf("VerifyBinding() = %+v, %v, want verified %v", b, err, tt.want)
			}
		})
	}
}

// testFullHash is a full hash of 40 characters for a request of the commits API.
const testFullHash = "0123456789abcdef0123456789abcdef01234567"

// forgeAPIRow returns the forge_api row of the pair on the host, nil for none.
func forgeAPIRow(t *testing.T, signerKey, email, host string) *Binding {
	t.Helper()
	for _, b := range loadBindings(NormalizeEmail(email), NormalizeSignerKey(signerKey)) {
		if b.Source == SourceForgeAPI && b.ForgeHost == host {
			return &b
		}
	}
	return nil
}

// TestVerifyBinding_noAnswerStoresNoDenial: a forge that gives no answer writes the "no answer" row of the host and no forge_api row of the pair.
func TestVerifyBinding_noAnswerStoresNoDenial(t *testing.T) {
	setupTestCache(t)
	const host = "no-answer-verify.example.test"
	rf := &recordingForge{host: host, verErr: forge.ErrNoAnswer}
	forge.Register(rf)
	b, err := VerifyBinding("ABCDEF1234567890", "alice@example.com", protocol.RepoID("https://"+host+"/alice/foo"), testFullHash)
	if err != nil || b == nil || b.Verified || rf.verCalls != 1 {
		t.Fatalf("VerifyBinding() = %+v, %v with %d requests, want one request and no binding", b, err, rf.verCalls)
	}
	if row := forgeAPIRow(t, "ABCDEF1234567890", "alice@example.com", host); row != nil {
		t.Errorf("forge_api row = %+v, want none after no answer", row)
	}
	if !hostGaveNoAnswer(host) {
		t.Error("no \"no answer\" row of the host")
	}
}

// TestVerifyBinding_asksAfterADenialOfThePass: a fresh negative forge_api row and a fresh "no answer" row of the host do not stop the request of id verify, and a verified answer gives the binding.
func TestVerifyBinding_asksAfterADenialOfThePass(t *testing.T) {
	setupTestCache(t)
	const host = "denied-verify.example.test"
	const key, email = "ABCDEF1234567890", "alice@example.com"
	insertTestBinding(t, &Binding{KeyFingerprint: key, Email: email, Source: SourceForgeAPI, ForgeHost: host, ResolvedAt: time.Now(), Verified: false})
	writeNoAnswer(host)
	rf := &recordingForge{host: host, verResult: &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountID: "4242"}}
	forge.Register(rf)
	b, err := VerifyBinding(key, email, protocol.RepoID("https://"+host+"/alice/foo"), testFullHash)
	if err != nil || b == nil || !b.Verified || rf.verCalls != 1 {
		t.Errorf("VerifyBinding() = %+v, %v with %d requests, want one request and the binding", b, err, rf.verCalls)
	}
}

// TestVerifyBinding_shortHashSendsNoRequest: a hash that is not a full hash of 40 hex characters sends no forge request and gives the unverified binding with no error.
func TestVerifyBinding_shortHashSendsNoRequest(t *testing.T) {
	setupTestCache(t)
	const host = "short-verify.example.test"
	rf := &recordingForge{host: host, verResult: &forge.CommitVerification{Verified: true, AuthorEmail: "alice@example.com", CommitterEmail: "alice@example.com"}}
	forge.Register(rf)
	for _, hash := range []string{"", testFullHash[:12], testFullHash + "0", strings.ToUpper(testFullHash[:39]) + "x", testFullHash + testFullHash[:24]} {
		if b, err := VerifyBinding("ABCDEF1234567890", "alice@example.com", protocol.RepoID("https://"+host+"/alice/foo"), hash); err != nil || b == nil || b.Verified {
			t.Errorf("VerifyBinding(%q) = %+v, %v, want the unverified binding and no error", hash, b, err)
		}
	}
	if rf.verCalls != 0 {
		t.Errorf("requests = %d, want none", rf.verCalls)
	}
}
