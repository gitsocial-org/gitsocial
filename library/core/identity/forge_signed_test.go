// forge_signed_test.go - Tests of the commits that the key of a forge signed: the check with the block of its signing login, the lookup and the forge_signed fact
package identity

import (
	"database/sql"
	"fmt"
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

// TestForgeSignedCommits_equalsForgeSignedHost: on rows of a forge key of 40 characters, a key of 16 characters, the end of 16 characters of a forge key, a row with an email, a negative row, a key of two hosts, a merge row, a commit with the end of a forge key and a merge row of the full key, an empty key and no key, ForgeSignedCommits of the repository, of each hash and of no hash, gives each commit the host that ForgeSignedHost gives for the key of the commit.
func TestForgeSignedCommits_equalsForgeSignedHost(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://example.test/team/forged")
	const full, short, withEmail, negative, twoHosts = "0123456789ABCDEF0123456789ABCDEF01234567", "FEDCBA9876543210", "89ABCDEF0123456789ABCDEF0123456789ABCDEF", "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	writeForgeSigned(map[string]string{full: "forge.test", short: "forge.test", twoHosts: "b.forge.test"})
	writeForgeSigned(map[string]string{twoHosts: "a.forge.test"})
	storeBinding(&Binding{KeyFingerprint: withEmail, Email: "ada@example.com", Source: SourceForgeSigned, ForgeHost: "forge.test", Verified: true})
	storeBinding(&Binding{KeyFingerprint: negative, Source: SourceForgeSigned, ForgeHost: "forge.test"})
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES ('', '', 'forge_signed', 'forge.test', 1, '2025-06-01T12:00:00Z')`)
		return err
	}); err != nil {
		t.Fatalf("write the row of an empty key: %v", err)
	}
	keys := map[string]string{"c00000000001": full, "c00000000002": short, "c00000000003": full[24:], "c00000000004": withEmail, "c00000000005": negative, "c00000000006": twoHosts, "c00000000007": "", "c00000000008": "SHA256:other"}
	for hash, key := range keys {
		insertTestCommit(t, repo, hash, "ada@example.com", time.Now())
		if err := cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`UPDATE core_commits SET signer_key = ? WHERE repo_url = ? AND hash = ?`, key, repo, hash)
			return err
		}); err != nil {
			t.Fatalf("set the key of %s: %v", hash, err)
		}
	}
	insertTestCommit(t, repo, "c00000000009", "ada@example.com", time.Now())
	shortOfFull := full[24:]
	if err := cache.InsertCommits([]cache.Commit{{Hash: "c0000000000c", RepoURL: repo, Branch: "main", AuthorName: "Ada", AuthorEmail: "ada@example.com", Message: "m", Timestamp: time.Now(), SignerKey: &shortOfFull}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	writeMergeRows(repo, map[string]string{"c0000000000a": full, "c0000000000b": "", "c0000000000c": full})
	keys["c00000000009"], keys["c0000000000a"], keys["c0000000000b"], keys["c0000000000c"] = "", full, "", full
	all, err := ForgeSignedCommits(repo, nil)
	if err != nil {
		t.Fatalf("ForgeSignedCommits() = %v", err)
	}
	hosts := 0
	for hash, key := range keys {
		want, err := ForgeSignedHost(key)
		if err != nil {
			t.Fatalf("ForgeSignedHost(%q) = %v", key, err)
		}
		one, err := ForgeSignedCommits(repo, []string{hash})
		if err != nil || all[hash] != want || one[hash] != want || len(one) > 1 {
			t.Errorf("%s with the key %q: ForgeSignedCommits() = %q, of the hash %v, %v, want %q of ForgeSignedHost", hash, key, all[hash], one, err, want)
		}
		if want != "" {
			hosts++
		}
	}
	if hosts != 5 || len(all) != hosts {
		t.Errorf("ForgeSignedCommits() = %v, want the %d commits of ForgeSignedHost, and 5", all, hosts)
	}
}

// TestForgeSignedCommits_longList: a list of 40,000 hashes, most of them not in the cache, gives the hosts that each hash alone gives, and no error.
func TestForgeSignedCommits_longList(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://example.test/team/long")
	const forgeKey, otherKey = "0123456789ABCDEF0123456789ABCDEF01234567", "FEDCBA9876543210FEDCBA9876543210FEDCBA98"
	writeForgeSigned(map[string]string{forgeKey: "forge.test"})
	for hash, key := range map[string]string{"d00000000001": forgeKey, "d00000000002": otherKey, "d00000000003": forgeKey} {
		k := key
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "main", AuthorName: "Ada", AuthorEmail: "ada@example.com", Message: "m", Timestamp: time.Now(), SignerKey: &k}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	hashes := []string{"d00000000001", "d00000000002"}
	for i := len(hashes); i < 40000; i++ {
		hashes = append(hashes, fmt.Sprintf("e%011x", i))
	}
	got, err := ForgeSignedCommits(repo, hashes)
	if err != nil || len(got) != 1 || got["d00000000001"] != "forge.test" {
		t.Errorf("ForgeSignedCommits() of 40,000 hashes = %v, %v, want only d00000000001 of forge.test", got, err)
	}
	for _, hash := range hashes[:2] {
		if one, err := ForgeSignedCommits(repo, []string{hash}); err != nil || one[hash] != got[hash] {
			t.Errorf("ForgeSignedCommits() of %s = %v, %v, want %q", hash, one, err, got[hash])
		}
	}
}

// TestBindingStatement: the statement of a binding names its email and the host of its key, the forge host for a forge source and the domain of the email for the domain source, and starts with "Signed by ", which id verify cuts.
func TestBindingStatement(t *testing.T) {
	tests := []struct {
		binding Binding
		want    string
	}{
		{Binding{Email: "ann@example.test", Source: SourceForgeAPI, ForgeHost: "forge.test"}, "Signed by ann@example.test with a key from forge.test"},
		{Binding{Email: "ann@example.test", Source: SourceForgeGPG, ForgeHost: "forge.test"}, "Signed by ann@example.test with a key from forge.test"},
		{Binding{Email: "Ann@Example.Test", Source: SourceDNS}, "Signed by Ann@Example.Test with a key from example.test"},
	}
	for _, tt := range tests {
		if got := BindingStatement(&tt.binding); got != tt.want {
			t.Errorf("BindingStatement(%s) = %q, want %q", tt.binding.Source, got, tt.want)
		}
	}
}
