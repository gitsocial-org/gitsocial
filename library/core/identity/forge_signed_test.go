// forge_signed_test.go - Tests of the commits that the key of a forge signed: the check with the block of its signing login, the lookup and the forge_signed fact
package identity

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signingRepo makes a waiting repository whose forge signs as web-flow with the address noreply@<host>, and returns the directory, the GPG home and the repository URL.
func signingRepo(t *testing.T, f *lookupForge) (string, string, protocol.RepoID) {
	t.Helper()
	dir, home, repoURL := waitingRepo(t, f, "team", "ada@example.com")
	f.signingLogin, f.signingEmail = "web-flow", "noreply@"+f.host
	return dir, home, repoURL
}

// forgeSignedCommit writes a commit of the author ada@example.com that the forge signed: its committer is the signing address, and a new key of the GPG home signs it.
func forgeSignedCommit(t *testing.T, f *lookupForge, home, dir, message string) testutil.GPGCommit {
	t.Helper()
	t.Setenv("GIT_COMMITTER_EMAIL", f.signingEmail)
	defer t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	return testutil.GPGSignedCommit(t, home, dir, message, testutil.GPGKeyOptions{})
}

// forgeSignedRows returns the key and the host of each forge_signed row, as "key host", with its email and result.
func forgeSignedRows(t *testing.T) []string {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		r, err := db.Query(`SELECT key_fingerprint || ' ' || forge_host || ' <' || email || '> ' || verified FROM core_verified_bindings WHERE source = 'forge_signed' ORDER BY 1`)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []string
		for r.Next() {
			var row string
			if err := r.Scan(&row); err != nil {
				return nil, err
			}
			out = append(out, row)
		}
		return out, r.Err()
	})
	if err != nil {
		t.Fatalf("read the forge_signed rows: %v", err)
	}
	return rows
}

// forgeSignedRow is the row that a good check with the block of the signing login writes.
func forgeSignedRow(fingerprint, host string) []string {
	return []string{fingerprint + " " + host + " <> 1"}
}

// TestSignerKeys_signingAddressUsesTheSigningBlock: a GPG commit with the signing address as committer gets no key from the block of another login that has its key, and waits; with the block of the signing login it gets the fingerprint of 40 characters and the durable row; a block of the signing login with no such key id gives no key to an older commit and makes a newer one wait.
func TestSignerKeys_signingAddressUsesTheSigningBlock(t *testing.T) {
	f := &lookupForge{}
	dir, home, repoURL := signingRepo(t, f)
	commit := forgeSignedCommit(t, f, home, dir, "merged\n")
	withNoGPG(t, dir)
	short := commit.Hash[:12]
	if err := storeForgeBlock(f.host, "mallory", commit.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if keys, err := SignerKeys(dir, repoURL, []string{short}); err != nil || len(keys) != 0 {
		t.Errorf("SignerKeys() with the block of another login = %v, %v, want no key", keys, err)
	}
	if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{short}) {
		t.Errorf("waiting rows = %v, want the commit", got)
	}
	if err := storeForgeBlock(f.host, "web-flow", commit.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if keys, err := SignerKeys(dir, repoURL, []string{short}); err != nil || keys[short] != commit.Fingerprint || len(commit.Fingerprint) != 40 {
		t.Errorf("SignerKeys() with the block of the signing login = %v, %v, want %s", keys, err, commit.Fingerprint)
	}
	if got := forgeSignedRows(t); !slices.Equal(got, forgeSignedRow(commit.Fingerprint, f.host)) {
		t.Errorf("forge_signed rows = %v, want %v", got, forgeSignedRow(commit.Fingerprint, f.host))
	}
	other, _, _ := testKeyBlock(t, "web-flow@example.test")
	if err := storeForgeBlock(f.host, "web-flow", other); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if keys, err := SignerKeys(dir, protocol.RepoID(string(repoURL)+"-older"), []string{short}); err != nil || len(keys) != 0 || len(waitingHashes(t, protocol.RepoID(string(repoURL)+"-older"))) != 0 {
		t.Errorf("SignerKeys() of a commit older than a block with no such key = %v, %v, want no key and no waiting row", keys, err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_forge_keys SET fetched_at = ?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("age the block: %v", err)
	}
	newer := protocol.RepoID(string(repoURL) + "-newer")
	if keys, err := SignerKeys(dir, newer, []string{short}); err != nil || len(keys) != 0 || !slices.Equal(waitingHashes(t, newer), []string{short}) {
		t.Errorf("SignerKeys() of a commit newer than a block with no such key = %v, %v, want no key and a waiting row", keys, err)
	}
}

// TestSignerKeys_ownCommitterForgeKey: a commit whose committer is its author and whose key is in the block of the signing login gets its key and the durable row, when the block is stored before the read of the commit and after it; the second order sends no request.
func TestSignerKeys_ownCommitterForgeKey(t *testing.T) {
	for _, blockFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "the block first", false: "the commit first"}[blockFirst], func(t *testing.T) {
			f := &lookupForge{blocks: map[string]string{}}
			dir, home, repoURL := signingRepo(t, f)
			commit := testutil.GPGSignedCommit(t, home, dir, "own\n", testutil.GPGKeyOptions{})
			store := func() {
				if err := storeForgeBlock(f.host, "web-flow", commit.Block); err != nil {
					t.Fatalf("storeForgeBlock: %v", err)
				}
			}
			if blockFirst {
				store()
				insertTestCommit(t, repoURL, commit.Hash, "ada@example.com", time.Now())
				withNoGPG(t, dir)
				BackfillSignerKeys(dir, repoURL)
			} else {
				ingest(t, dir, repoURL, "ada@example.com", []string{commit.Hash[:12]})
				store()
				ResolveWaiting(dir, repoURL)
			}
			if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{commit.Fingerprint}) {
				t.Errorf("signer key = %v, want %s", got, commit.Fingerprint)
			}
			if got := forgeSignedRows(t); !slices.Equal(got, forgeSignedRow(commit.Fingerprint, f.host)) {
				t.Errorf("forge_signed rows = %v, want %v", got, forgeSignedRow(commit.Fingerprint, f.host))
			}
			if logins, shas := f.requests(); len(logins)+len(shas) != 0 {
				t.Errorf("requests = %v, %v, want none", logins, shas)
			}
		})
	}
}

// TestResolveWaiting_asksTheSigningLogin: a commit with the signing address as committer and no stored block waits; the lookup asks only the block of the signing login, no other login and no commits API, and the commit gets its key; a repository with no forge origin also.
func TestResolveWaiting_asksTheSigningLogin(t *testing.T) {
	for _, origin := range []bool{true, false} {
		t.Run(map[bool]string{true: "a forge origin", false: "no forge origin"}[origin], func(t *testing.T) {
			f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
			dir, home, repoURL := signingRepo(t, f)
			if !origin {
				repoURL = protocol.RepoID("https://no-forge.signing.example/team/repo")
			}
			commit := forgeSignedCommit(t, f, home, dir, "merged\n")
			f.blocks["web-flow"], f.blocks["team"], f.blocks["ada"] = commit.Block, commit.Block, commit.Block
			f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: "ada@example.com", CommitterEmail: "ada@example.com", AccountLogin: "ada", AccountID: "42"}
			ingest(t, dir, repoURL, "ada@example.com", []string{commit.Hash[:12]})
			if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{commit.Hash[:12]}) {
				t.Fatalf("waiting rows = %v, want the commit", got)
			}
			ResolveWaiting(dir, repoURL)
			if logins, shas := f.requests(); !slices.Equal(logins, []string{"web-flow"}) || len(shas) != 0 {
				t.Errorf("requests = %v, %v, want only the block of web-flow", logins, shas)
			}
			if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{commit.Fingerprint}) {
				t.Errorf("signer key = %v, want %s", got, commit.Fingerprint)
			}
			if got := forgeSignedRows(t); !slices.Equal(got, forgeSignedRow(commit.Fingerprint, f.host)) {
				t.Errorf("forge_signed rows = %v, want %v", got, forgeSignedRow(commit.Fingerprint, f.host))
			}
		})
	}
}

// TestResolveWaiting_signingLoginNoAnswer: no answer for the block of the signing login writes the "no answer" row of the forge host, also for a repository on another host, and the commit gets no key and keeps its waiting row.
func TestResolveWaiting_signingLoginNoAnswer(t *testing.T) {
	f := &lookupForge{blockErr: forge.ErrNoAnswer}
	dir, home, _ := signingRepo(t, f)
	repoURL := protocol.RepoID("https://no-forge.signing.example/team/repo")
	commit := forgeSignedCommit(t, f, home, dir, "merged\n")
	ingest(t, dir, repoURL, "ada@example.com", []string{commit.Hash[:12]})
	ResolveWaiting(dir, repoURL)
	if logins, _ := f.requests(); !slices.Equal(logins, []string{"web-flow"}) {
		t.Errorf("block requests = %v, want web-flow", logins)
	}
	if got := lookupAnswer(t, f.host, ""); got != answerNoAnswer {
		t.Errorf("lookup answer of the forge host = %q, want %s", got, answerNoAnswer)
	}
	if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{""}) {
		t.Errorf("signer key = %v, want no key", got)
	}
	if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{commit.Hash[:12]}) {
		t.Errorf("waiting rows = %v, want the commit", got)
	}
}

// TestAttestations_forgeSignedStays: a commit that the key of the forge signed has the forge_signed fact of the forge host with no email, also after a block with no key replaces the stored block of the signing login.
func TestAttestations_forgeSignedStays(t *testing.T) {
	f := &lookupForge{}
	dir, home, repoURL := signingRepo(t, f)
	commit := forgeSignedCommit(t, f, home, dir, "merged\n")
	if err := storeForgeBlock(f.host, "web-flow", commit.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	insertTestCommit(t, repoURL, commit.Hash, "ada@example.com", time.Now())
	withNoGPG(t, dir)
	BackfillSignerKeys(dir, repoURL)
	want := Attestation{Source: Source("forge_signed"), Host: f.host}
	for _, step := range []string{"after the check", "after a block with no key"} {
		if step != "after the check" {
			if err := storeForgeBlock(f.host, "web-flow", ""); err != nil {
				t.Fatalf("storeForgeBlock: %v", err)
			}
		}
		got, err := Attestations(repoURL)
		if err != nil || got[commit.Hash[:12]] != want {
			t.Errorf("%s: Attestations() = %v, %v, want %+v for %s", step, got, err, want, commit.Hash[:12])
		}
	}
}

// TestAttestations_forgeSigned: the fact needs the signer key of the commit equal to the key of a forge_signed row; a commit that another key signed with the signing address as committer gets no fact, and a row whose key is the key id of 16 characters gets the ForgeKey fact.
func TestAttestations_forgeSigned(t *testing.T) {
	f := &lookupForge{}
	dir, home, repoURL := signingRepo(t, f)
	commit := forgeSignedCommit(t, f, home, dir, "merged\n")
	other := forgeSignedCommit(t, f, home, dir, "another key\n")
	if err := storeForgeBlock(f.host, "web-flow", commit.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	for _, h := range []string{commit.Hash, other.Hash} {
		insertTestCommit(t, repoURL, h, "ada@example.com", time.Now())
	}
	withNoGPG(t, dir)
	BackfillSignerKeys(dir, repoURL)
	keyID := commit.Fingerprint[24:]
	if err := cache.InsertCommits([]cache.Commit{{Hash: "abcdef123456", RepoURL: repoURL, Branch: "main", AuthorName: "Signer", AuthorEmail: "ada@example.com", Message: "m", Timestamp: time.Now(), SignerKey: &keyID}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	got, err := Attestations(repoURL)
	want := map[string]Attestation{commit.Hash[:12]: {Source: Source("forge_signed"), Host: f.host}, "abcdef123456": {ForgeKey: true}}
	if err != nil || len(got) != len(want) || got[commit.Hash[:12]] != want[commit.Hash[:12]] || got["abcdef123456"] != want["abcdef123456"] {
		t.Errorf("Attestations() = %v, %v, want %v", got, err, want)
	}
}

// TestForgeSignedHost_exactKey: the host of a forge_signed row is the answer for its key in each case of the letters, as the fact of Attestations matches it; the key id of 16 characters, a row with an email and another source give none.
func TestForgeSignedHost_exactKey(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const key = "0123456789ABCDEF0123456789ABCDEF01234567"
	writeForgeSigned(map[string]string{key: "forge.test"})
	storeBinding(&Binding{KeyFingerprint: "89ABCDEF0123456789ABCDEF0123456789ABCDEF", Email: "ada@example.com", Source: SourceForgeSigned, ForgeHost: "forge.test", Verified: true})
	storeBinding(&Binding{KeyFingerprint: "FEDCBA9876543210FEDCBA9876543210FEDCBA98", Source: SourceForgeGPG, ForgeHost: "forge.test", Verified: true})
	for _, tt := range []struct{ key, want string }{
		{key, "forge.test"}, {strings.ToLower(key), "forge.test"}, {key[24:], ""},
		{"89ABCDEF0123456789ABCDEF0123456789ABCDEF", ""}, {"FEDCBA9876543210FEDCBA9876543210FEDCBA98", ""}, {"", ""},
	} {
		if got, err := ForgeSignedHost(tt.key); got != tt.want || err != nil {
			t.Errorf("ForgeSignedHost(%q) = %q, %v, want %q", tt.key, got, err, tt.want)
		}
	}
}

// TestResolveWaiting_mixedGroup: when the oldest waiting commit of a key id has its author as committer and the next ones the signing address, with no stored block, one call asks the block of the signing login, also for a repository with no forge origin, and each commit that the forge signed gets its key of 40 characters and the forge_signed row.
func TestResolveWaiting_mixedGroup(t *testing.T) {
	for _, origin := range []bool{true, false} {
		t.Run(map[bool]string{true: "a forge origin", false: "no forge origin"}[origin], func(t *testing.T) {
			f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
			dir, home, repoURL := signingRepo(t, f)
			if !origin {
				repoURL = protocol.RepoID("https://no-forge.signing.example/team/repo")
			}
			first := forgeSignedCommit(t, f, home, dir, "merged\n")
			own := signAgain(t, dir, first.Fingerprint, "own\n")
			t.Setenv("GIT_COMMITTER_EMAIL", f.signingEmail)
			second := signAgain(t, dir, first.Fingerprint, "merged again\n")
			t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
			f.blocks["web-flow"] = first.Block
			withNoGPG(t, dir)
			ingest(t, dir, repoURL, "ada@example.com", []string{own[:12], first.Hash[:12], second[:12]})
			if got := waitingHashes(t, repoURL); len(got) != 3 {
				t.Fatalf("waiting rows = %v, want the three commits", got)
			}
			ResolveWaiting(dir, repoURL)
			if logins, _ := f.requests(); len(logins) == 0 || logins[0] != "web-flow" {
				t.Errorf("block requests = %v, want web-flow first", logins)
			}
			for _, h := range []string{first.Hash, second} {
				if got := storedSignerKeys(t, repoURL, h); !slices.Equal(got, []string{first.Fingerprint}) {
					t.Errorf("signer key of %s = %v, want %s", h[:12], got, first.Fingerprint)
				}
			}
			if got := forgeSignedRows(t); !slices.Equal(got, forgeSignedRow(first.Fingerprint, f.host)) {
				t.Errorf("forge_signed rows = %v, want %v", got, forgeSignedRow(first.Fingerprint, f.host))
			}
		})
	}
}
