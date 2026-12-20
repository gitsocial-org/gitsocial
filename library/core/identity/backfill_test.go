// backfill_test.go - Tests of the full backfill of the signer keys and of the binding of a known forge pair
package identity

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// notReadRows returns the count of rows of the repository whose signer key is not read.
func notReadRows(t *testing.T, repoURL protocol.RepoID) int {
	t.Helper()
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = ? AND signer_key IS NULL`, repoURL).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count the rows that are not read: %v", err)
	}
	return n
}

// TestBackfillSignerKeys_readsAllRows: one call reads each row of a repository with more rows than one batch; a time limit of zero reads one batch; a git process error ends the call and leaves the rows not read.
func TestBackfillSignerKeys_readsAllRows(t *testing.T) {
	setupTestCache(t)
	dir := signingTestRepo(t, "signer@example.com")
	all, once, broken := protocol.RepoID("https://example.com/team/all"), protocol.RepoID("https://example.com/team/once"), protocol.RepoID("https://example.com/team/broken")
	start := time.Now().Add(-time.Hour)
	for i := 0; i < 5; i++ {
		out, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-m", strings.Repeat("m", i+1)})
		if err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		for _, repoURL := range []protocol.RepoID{all, once, broken} {
			insertTestCommit(t, repoURL, strings.TrimSpace(out.Stdout), "signer@example.com", start.Add(time.Duration(i)*time.Minute))
		}
	}
	if updated, _ := backfillSignerKeys(dir, all, 2, time.Minute); updated != 5 || notReadRows(t, all) != 0 {
		t.Errorf("backfill with a batch of 2 = %d rows, %d not read, want 5 and none", updated, notReadRows(t, all))
	}
	if updated, _ := backfillSignerKeys(dir, once, 2, 0); updated != 2 || notReadRows(t, once) != 3 {
		t.Errorf("backfill with a time limit of zero = %d rows, %d not read, want 2 and 3", updated, notReadRows(t, once))
	}
	began := time.Now()
	if updated, _ := backfillSignerKeys(t.TempDir(), broken, 2, 20*time.Second); updated != 0 || notReadRows(t, broken) != 5 || time.Since(began) > 10*time.Second {
		t.Errorf("backfill of a directory that is no repository = %d rows, %d not read in %v, want none, 5 and an end at the first batch", updated, notReadRows(t, broken), time.Since(began))
	}
}

// TestBackfillSignerKeys_sshCommit: the backfill stores the key of an SSH commit with no allowed signers file and gives its candidate.
func TestBackfillSignerKeys_sshCommit(t *testing.T) {
	setupTestCache(t)
	const email = "signer@example.com"
	repoURL := protocol.RepoID("https://example.com/team/ssh")
	dir := signingTestRepo(t, email)
	commit := testutil.SSHSignedCommit(t, dir, "ed25519", "ssh")
	insertTestCommit(t, repoURL, commit.Hash, email, time.Now())
	updated, candidates := BackfillSignerKeys(dir, repoURL)
	want := VerifyCandidate{RepoURL: repoURL, Hash: commit.Hash[:12], SignerKey: commit.Fingerprint, Email: email}
	if updated != 1 || len(candidates) != 1 || candidates[0] != want {
		t.Errorf("BackfillSignerKeys() = %d, %+v, want 1 and %+v", updated, candidates, want)
	}
	if got := storedSignerKeys(t, repoURL, commit.Hash); len(got) != 1 || got[0] != commit.Fingerprint {
		t.Errorf("signer key = %v, want %s", got, commit.Fingerprint)
	}
}

// TestBackfillSignerKeys_signatureGitCannotRead: a commit whose signature header git cannot read is stored as "no key", and the backfill reads each other row of the repository.
func TestBackfillSignerKeys_signatureGitCannotRead(t *testing.T) {
	setupTestCache(t)
	const email = "signer@example.com"
	repoURL := protocol.RepoID("https://example.com/team/unreadable")
	dir := signingTestRepo(t, email)
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "good")
	unreadable := testutil.ChangedSignatureCommit(t, dir, good.Hash, func(name, _ string) (string, string) { return name, "no armor\n" })
	start := time.Now().Add(-time.Hour)
	insertTestCommit(t, repoURL, good.Hash, email, start)
	insertTestCommit(t, repoURL, unreadable, email, start.Add(time.Minute))
	for i := 0; i < 2; i++ {
		updated, _ := backfillSignerKeys(dir, repoURL, 1, time.Minute)
		if want := 2 - 2*i; updated != want || notReadRows(t, repoURL) != 0 {
			t.Errorf("backfill %d = %d rows, %d not read, want %d and none", i+1, updated, notReadRows(t, repoURL), want)
		}
	}
	if got := storedSignerKeys(t, repoURL, unreadable); len(got) != 1 || got[0] != "" {
		t.Errorf("signer key of the commit that git cannot read = %v, want one empty key", got)
	}
	if got := storedSignerKeys(t, repoURL, good.Hash); len(got) != 1 || got[0] != good.Fingerprint {
		t.Errorf("signer key of the good commit = %v, want %s", got, good.Fingerprint)
	}
}

// TestBackfillSignerKeys_keepsAKeyThatWasSet: a key that is set after the read of a batch and before its write stays, and the batch writes no "no key" over it.
func TestBackfillSignerKeys_keepsAKeyThatWasSet(t *testing.T) {
	setupTestCache(t)
	repoURL := protocol.RepoID("https://example.com/team/repo")
	dir := signingTestRepo(t, "signer@example.com")
	commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	testutil.GPGHome(t)
	insertTestCommit(t, repoURL, commit.Hash, "signer@example.com", time.Now())
	set := false
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if !set {
			set = true
			if err := setSignerKey(protocol.CommitKey{RepoURL: repoURL, Hash: commit.Hash[:12]}, commit.Fingerprint); err != nil {
				t.Errorf("setSignerKey: %v", err)
			}
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	BackfillSignerKeys(dir, repoURL)
	if !set {
		t.Fatal("the backfill started no git call")
	}
	if got := storedSignerKeys(t, repoURL, commit.Hash); len(got) != 1 || got[0] != commit.Fingerprint {
		t.Errorf("signer key = %v, want the key %s that was set", got, commit.Fingerprint)
	}
}

// TestVerifyBinding_knownForgePairSendsNoRequest: a positive forge binding older than 24 hours sends no request from VerifyCandidates and VerifyBinding, and a source with no answer leaves it; a negative binding older than 1 hour and a domain binding older than 24 hours send a request.
func TestVerifyBinding_knownForgePairSendsNoRequest(t *testing.T) {
	const email = "signer@example.com"
	const key = "0123456789ABCDEF0123456789ABCDEF01234567"
	for _, source := range []Source{SourceForgeAPI, SourceForgeGPG} {
		t.Run("a positive "+string(source)+" binding", func(t *testing.T) {
			setupTestCache(t)
			host := strings.ReplaceAll(string(source), "_", "-") + ".known.example"
			rf := &recordingForge{host: host, gpgErr: forge.ErrNoAnswer, verErr: forge.ErrNoAnswer}
			forge.Register(rf)
			repoURL := protocol.RepoID("https://" + host + "/team/repo")
			insertTestBinding(t, &Binding{KeyFingerprint: key[24:], Email: email, Source: source, ForgeHost: host, ResolvedAt: time.Now().Add(-48 * time.Hour), Verified: true})
			VerifyCandidates([]VerifyCandidate{{RepoURL: repoURL, Hash: "abcdef123456", SignerKey: key, Email: email}}, 1)
			if rf.gpgCalls+rf.verCalls != 0 {
				t.Errorf("forge requests of VerifyCandidates = %d, want none", rf.gpgCalls+rf.verCalls)
			}
			if b, err := VerifyBinding(key, email, repoURL, "abcdef654321"); err != nil || b == nil || !b.Verified {
				t.Errorf("VerifyBinding() = %+v, %v, want the known binding", b, err)
			}
			if rf.gpgCalls+rf.verCalls != 0 {
				t.Errorf("forge requests = %d, want none", rf.gpgCalls+rf.verCalls)
			}
			if b := knownForgeBinding(key, email); b == nil || b.Source != source {
				t.Errorf("knownForgeBinding() = %+v, want the positive row", b)
			}
		})
	}
	t.Run("a negative binding older than 1 hour", func(t *testing.T) {
		setupTestCache(t)
		rf := &recordingForge{host: "negative.known.example", verResult: &forge.CommitVerification{}}
		forge.Register(rf)
		insertTestBinding(t, &Binding{KeyFingerprint: key, Email: email, Source: SourceForgeAPI, ForgeHost: rf.host, ResolvedAt: time.Now().Add(-2 * time.Hour), Verified: false})
		if _, err := VerifyBinding(key, email, protocol.RepoID("https://"+rf.host+"/team/repo"), "abcdef654321"); err != nil || rf.verCalls != 1 {
			t.Errorf("VerifyBinding() = %v with %d commits API requests, want 1", err, rf.verCalls)
		}
	})
	t.Run("a domain binding older than 24 hours", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		var requests atomic.Int32
		withWellKnownServer(t, func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			http.NotFound(w, nil)
		})
		insertTestBinding(t, &Binding{KeyFingerprint: key, Email: email, Source: SourceDNS, ResolvedAt: time.Now().Add(-48 * time.Hour), Verified: true})
		if _, err := VerifyBinding(key, email, "", ""); err != nil || requests.Load() == 0 {
			t.Errorf("VerifyBinding() = %v with %d domain requests, want a request", err, requests.Load())
		}
	})
}
