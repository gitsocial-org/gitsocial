// forge_key_test.go - Tests that a key with a forge_signed row makes no pair of a key and an email for any reader or pass
package identity

import (
	"context"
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

// forgeKeyRow writes the forge_signed row of the key on the host.
func forgeKeyRow(t *testing.T, key, host string) {
	t.Helper()
	insertTestBinding(t, &Binding{KeyFingerprint: key, Source: SourceForgeSigned, ForgeHost: host, ResolvedAt: time.Now(), Verified: true})
}

// TestAttestations_forgeKeyGivesNoGreen: a key whose forge_signed row ends in it, with a positive binding of each source to the author email and a negative dns row, gives no green fact, no denial, no badge of a commit or a pair, no mark of an item, no binding of the Identity view and no key of the user.
func TestAttestations_forgeKeyGivesNoGreen(t *testing.T) {
	setupTestCache(t)
	withDNSEnabled(t)
	const ann = "ann@example.test"
	insertVersion(t, markRepo, "a10000000001", "Ann", ann, issueMessage(""), true, ann)
	key := "AB12A10000000001"
	forgeKeyRow(t, "0123456789ABCDEFFEDC"+"BA98"+key, "github.com")
	insertTestBinding(t, &Binding{KeyFingerprint: key, Email: ann, Source: SourceDNS, ResolvedAt: time.Now(), Verified: true})
	insertTestBinding(t, &Binding{KeyFingerprint: key, Email: ann, Source: SourceForgeAPI, ForgeHost: "github.com", ResolvedAt: time.Now(), Verified: true})
	older := "SHA256:ann0older"
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a00000000000", RepoURL: markRepo, Branch: "main", AuthorName: "Ann", AuthorEmail: ann, Message: "m", Timestamp: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), SignerKey: &older}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	got, err := Attestations(markRepo)
	if a := got["a10000000001"]; err != nil || a.Email != "" || a.Denied {
		t.Errorf("Attestations() = %v, %v, want no green fact and no denial", got, err)
	}
	if IsVerifiedCommit(protocol.CommitKey{RepoURL: markRepo, Hash: "a10000000001"}, ann) {
		t.Error("IsVerifiedCommit() = true, want no badge")
	}
	if m := VerifiedItem(protocol.CommitKey{RepoURL: markRepo, Hash: "a10000000001"}); m != (ItemMarks{}) {
		t.Errorf("VerifiedItem() = %+v, want no mark", m)
	}
	if IsVerified(key, ann) {
		t.Error("IsVerified() = true, want no binding of a forge key")
	}
	if b := LookupBinding(key, ann); b != nil {
		t.Errorf("LookupBinding() = %+v, want none", b)
	}
	if k := FindUserSignerKey(markRepo, ann); k != older {
		t.Errorf("FindUserSignerKey() = %q, want the older key %s that no forge signs with", k, older)
	}
}

// TestCheckForges_forgeKeyIsNoPair: a pair whose key has a forge_signed row, with a sample commit, gets no request of the forge pass and no row.
func TestCheckForges_forgeKeyIsNoPair(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
		return boundAnswer(), nil
	}}
	dir, repoURL := passRepo(t, f)
	keyFile, key := testutil.SSHKey(t)
	signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "alice@example.test", time.Now().Add(-time.Hour))
	forgeKeyRow(t, key, f.host)
	CheckForges(dir, repoURL)
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	if rows := forgeRows(key, "alice@example.test"); len(rows) != 0 {
		t.Errorf("forge_api rows = %+v, want none", rows)
	}
}

// TestCheckDomains_forgeKeyIsNoPair: a pair whose key has a forge_signed row sends no domain request and gets no dns row.
func TestCheckDomains_forgeKeyIsNoPair(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("forgekey")
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	insertPair(t, repoURL, signer, "alice@example.test")
	forgeKeyRow(t, signer, "github.com")
	CheckDomains(repoURL)
	if got := server.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	if found, _, _ := dnsRow(t, signer, "alice@example.test"); found {
		t.Error("the pass wrote a dns row of a forge key")
	}
}

// TestVerifyNow_forgeKeySendsNoRequest: VerifyNow of a key with a forge_signed row gives no binding, sends no forge and no domain request and writes no row.
func TestVerifyNow_forgeKeySendsNoRequest(t *testing.T) {
	setupTestCache(t)
	withDNSEnabled(t)
	const email = "alice@example.test"
	declared, signer := testSSHKey("forgenow")
	rf := &recordingForge{host: "forge-key-now.example.test", verResult: &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountID: "7"}}
	forge.Register(rf)
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	forgeKeyRow(t, signer, "github.com")
	b, err := VerifyNow(signer, email, protocol.CommitKey{RepoURL: protocol.RepoID("https://" + rf.host + "/team/repo"), Hash: testFullHash})
	if err != nil || b == nil || b.Verified {
		t.Errorf("VerifyNow() = %+v, %v, want no binding and no error", b, err)
	}
	if rf.gpgCalls+rf.verCalls != 0 || len(server.requests()) != 0 {
		t.Errorf("requests = %d of the forge and %v of the domain, want none", rf.gpgCalls+rf.verCalls, server.requests())
	}
	if rows := loadBindings(email, signer); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
}

// TestResolveWaiting_forgeKeyWritesNoBinding: the verified answer of the commits API for a commit whose key has a forge_signed row writes no forge_api binding, and the commit gets its key.
func TestResolveWaiting_forgeKeyWritesNoBinding(t *testing.T) {
	const email = "ada@example.com"
	f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
	dir, home, repoURL := waitingRepo(t, f, "team", email)
	commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
	f.blocks["ada"] = commit.Block
	f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
	forgeKeyRow(t, commit.Fingerprint, "github.com")
	ingest(t, dir, repoURL, email, []string{commit.Hash[:12]})
	ResolveWaiting(dir, repoURL)
	if _, shas := f.requests(); len(shas) != 1 {
		t.Fatalf("commits API requests = %v, want the one of the commit", shas)
	}
	if got := storedSignerKeys(t, repoURL, commit.Hash); len(got) != 1 || got[0] != commit.Fingerprint {
		t.Errorf("signer key = %v, want %s", got, commit.Fingerprint)
	}
	if rows := forgeRows(commit.Fingerprint, email); len(rows) != 0 {
		t.Errorf("forge_api rows = %+v, want none", rows)
	}
}

// TestForgeKeyMatch_usesTheEmailIndex: the exclusion reads the forge_signed rows by the index of the email, not each binding row, for each commit row.
func TestForgeKeyMatch_usesTheEmailIndex(t *testing.T) {
	setupTestCache(t)
	plan, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		rows, err := db.Query(`EXPLAIN QUERY PLAN SELECT c.hash FROM core_commits c WHERE c.repo_url = ? AND NOT `+forgeKeyMatch("c.signer_key"), "r")
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var b strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				return "", err
			}
			b.WriteString(detail + "\n")
		}
		return b.String(), rows.Err()
	})
	if err != nil || !strings.Contains(plan, "idx_core_verified_bindings_email") {
		t.Errorf("plan = %s, %v, want a search of the bindings by idx_core_verified_bindings_email", plan, err)
	}
}

// TestStoreForgeBlock_marksTheKeysOfTheSigningLogin: a stored block of the signing login, with no good check, makes each of its keys a forge key: a commit of its author whose key of 16 characters ends the key of the block gets no green fact and makes no pair; a block of another login marks nothing.
func TestStoreForgeBlock_marksTheKeysOfTheSigningLogin(t *testing.T) {
	f := &lookupForge{}
	dir, home, repoURL := signingRepo(t, f)
	key := forgeSignedCommit(t, f, home, dir, "the key\n")
	other := forgeSignedCommit(t, f, home, dir, "another key\n")
	const ann = "ann@example.test"
	for i, fp := range []string{key.Fingerprint[24:], other.Fingerprint[24:]} {
		insertTestCommit(t, repoURL, fmt.Sprintf("a%011d", i), ann, time.Now())
		if err := setSignerKey(protocol.CommitKey{RepoURL: repoURL, Hash: fmt.Sprintf("a%011d", i)}, fp); err != nil {
			t.Fatalf("setSignerKey: %v", err)
		}
		insertTestBinding(t, &Binding{KeyFingerprint: fp, Email: ann, Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now(), Verified: true})
	}
	if err := storeForgeBlock(f.host, "Web-Flow", key.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if err := storeForgeBlock(f.host, "mallory", other.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if got := forgeSignedRows(t); !slices.Equal(got, forgeSignedRow(key.Fingerprint, f.host)) {
		t.Errorf("forge_signed rows = %v, want the key of the block of the signing login", got)
	}
	facts, err := Attestations(repoURL)
	if err != nil || facts["a00000000000"].Email != "" || facts["a00000000001"].Email != ann {
		t.Errorf("Attestations() = %v, %v, want no green fact of the forge key and the fact of the other key", facts, err)
	}
	pairs, err := repositoryPairs(repoURL)
	if err != nil || len(pairs) != 1 || pairs[0][0] != other.Fingerprint[24:] {
		t.Errorf("repositoryPairs() = %v, %v, want only the pair of the other key", pairs, err)
	}
}

// TestCheckForges_forgeKeyBeforeTheBlock: a commit of its author signed with the key of the forge, read from the keyring as a key of 16 characters with no stored block, gets in one pass no commits API request, no positive row of the author email and no green fact, because the pass first stores the block of the signing login.
func TestCheckForges_forgeKeyBeforeTheBlock(t *testing.T) {
	const ada = "ada@example.com"
	f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
	dir, home, repoURL := signingRepo(t, f)
	commit := testutil.GPGSignedCommit(t, home, dir, "own\n", testutil.GPGKeyOptions{})
	f.blocks["web-flow"] = commit.Block
	f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: ada, CommitterEmail: ada, AccountLogin: "ada", AccountID: "42"}
	key := commit.Fingerprint[24:]
	passRow(t, repoURL, commit.Hash, ada, key, time.Now().Add(-time.Hour))
	CheckForges(dir, repoURL)
	if logins, shas := f.requests(); len(shas) != 0 || !slices.Equal(logins, []string{"web-flow"}) {
		t.Errorf("requests = %v, %v, want only the block of web-flow", logins, shas)
	}
	if rows := forgeRows(key, ada); len(rows) != 0 {
		t.Errorf("forge_api rows = %+v, want none", rows)
	}
	if facts, err := Attestations(repoURL); err != nil || facts[commit.Hash[:12]].Email != "" {
		t.Errorf("Attestations() = %v, %v, want no green fact", facts, err)
	}
}
