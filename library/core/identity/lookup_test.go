// lookup_test.go - Tests of the lookup of the key block of a waiting signature
package identity

import (
	"context"
	"database/sql"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// lookupForge answers with a key block for each login and a verification for each 12-character hash, ErrNotFound for each other, and ErrNoAnswer when the context is done, as the adapter does; it counts the requests.
type lookupForge struct {
	host                       string
	signingLogin, signingEmail string
	blocks                     map[string]string
	blockErr                   error
	answers                    map[string]*forge.CommitVerification
	mu                         sync.Mutex
	logins                     []string
	shas                       []string
}

func (f *lookupForge) Host() string         { return f.host }
func (f *lookupForge) SigningLogin() string { return f.signingLogin }
func (f *lookupForge) SigningEmail() string { return f.signingEmail }

func (f *lookupForge) FetchGPGKeys(ctx context.Context, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins = append(f.logins, user)
	if ctx.Err() != nil {
		return "", fmt.Errorf("fetch the block of %s: %w: %w", user, forge.ErrNoAnswer, ctx.Err())
	}
	if f.blockErr != nil {
		return "", f.blockErr
	}
	block, ok := f.blocks[user]
	if !ok {
		return "", forge.ErrNotFound
	}
	return block, nil
}

func (f *lookupForge) FetchCommitVerification(ctx context.Context, _, _, sha string) (*forge.CommitVerification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shas = append(f.shas, sha[:12])
	if ctx.Err() != nil {
		return nil, fmt.Errorf("verify %s: %w: %w", sha, forge.ErrNoAnswer, ctx.Err())
	}
	answer, ok := f.answers[sha[:12]]
	if !ok {
		return nil, forge.ErrNotFound
	}
	return answer, nil
}

// requests returns the logins and the hashes that the forge was asked for.
func (f *lookupForge) requests() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.logins), slices.Clone(f.shas)
}

// signAgain writes a commit of the empty tree with the message, signed by the key of the fingerprint in the GPG home of the test, and returns its hash.
func signAgain(t *testing.T, dir, fingerprint, message string) string {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"-c", "gpg.format=openpgp", "-c", "user.signingkey=" + fingerprint, "-c", "gpg.program=gpg", "commit-tree", git.EmptyTreeHash, "-S", "-m", message})
	if err != nil {
		t.Fatalf("signed commit-tree: %v", err)
	}
	return strings.TrimSpace(out.Stdout)
}

// storedSignerKeys returns the signer key of the commit on each branch, NULL as "<nil>".
func storedSignerKeys(t *testing.T, repoURL protocol.RepoID, hash string) []string {
	t.Helper()
	keys, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT COALESCE(signer_key, '<nil>') FROM core_commits WHERE repo_url = ? AND hash = ? ORDER BY branch`, repoURL, hash[:12])
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				return nil, err
			}
			out = append(out, k)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the signer keys: %v", err)
	}
	return keys
}

// waitingRepo makes a repository with the author email, a GPG home and a fake forge on a new host, with gpg off after each signature, and returns the directory, the GPG home and the repository URL with the owner.
func waitingRepo(t *testing.T, f *lookupForge, owner, email string) (string, string, protocol.RepoID) {
	t.Helper()
	setupTestCache(t)
	f.host = strings.ToLower(strings.NewReplacer(" ", "-", "/", "-").Replace(t.Name())) + ".lookup.example"
	forge.Register(f)
	return signingTestRepo(t, email), testutil.GPGHome(t), protocol.RepoID("https://" + f.host + "/" + owner + "/repo")
}

// ingest writes the rows of the commits at times one minute apart, oldest first, on the branches, and reads their signer keys as the backfill does.
func ingest(t *testing.T, dir string, repoURL protocol.RepoID, email string, hashes []string, branches ...string) {
	t.Helper()
	start := time.Now().Add(-time.Hour)
	for i, h := range hashes {
		insertTestCommit(t, repoURL, h, email, start.Add(time.Duration(i)*time.Minute), branches...)
	}
	withNoGPG(t, dir)
	BackfillSignerKeys(dir, repoURL)
	for _, h := range hashes {
		for _, key := range storedSignerKeys(t, repoURL, h) {
			if key != "" {
				t.Fatalf("signer key of %s = %q, want none before the lookup", h, key)
			}
		}
	}
}

// resolveAndVerify runs ResolveWaiting and the forge pass, as the identity pass of a fetch does.
func resolveAndVerify(dir string, repoURL protocol.RepoID) {
	ResolveWaiting(dir, repoURL)
	CheckForges(dir, repoURL)
}

// lookupAnswer returns the answer of the lookup row of the key id on the host, or "".
func lookupAnswer(t *testing.T, host, keyID string) string {
	t.Helper()
	answer, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var a string
		err := db.QueryRow(`SELECT answer FROM core_forge_key_lookups WHERE forge_host = ? AND key_id = ?`, host, keyID).Scan(&a)
		return a, err
	})
	if err != nil && err != cache.ErrNotFound {
		t.Fatalf("read the lookup row: %v", err)
	}
	return answer
}

// waitingTried reports whether the waiting row of the commit has a time of its last commits API request.
func waitingTried(t *testing.T, repoURL protocol.RepoID, hash string) bool {
	t.Helper()
	tried, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var at sql.NullString
		err := db.QueryRow(`SELECT tried_at FROM core_signatures_waiting WHERE repo_url = ? AND hash = ?`, repoURL, hash[:12]).Scan(&at)
		return at.Valid, err
	})
	if err != nil {
		t.Fatalf("read the waiting row: %v", err)
	}
	return tried
}

// TestResolveWaiting_eachPathEndsWithABadge: a waiting commit is no key; after the lookup by the block of the owner, by the block of the noreply login, or by the commits API, it has its key on each branch, no waiting row and a badge.
func TestResolveWaiting_eachPathEndsWithABadge(t *testing.T) {
	for _, tt := range []struct {
		name, owner, email string
		answer             bool
	}{
		{"the block of the owner", "ada", "ada@users.noreply.github.com", false},
		{"the block of the noreply login", "team", "12345+ada@users.noreply.github.com", false},
		{"the commits API", "team", "ada@example.com", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
			dir, home, repoURL := waitingRepo(t, f, tt.owner, tt.email)
			commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{Subkey: true})
			f.blocks["ada"] = commit.Block
			if tt.answer {
				f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: tt.email, CommitterEmail: tt.email, AccountLogin: "ada", AccountID: "42"}
			}
			ingest(t, dir, repoURL, tt.email, []string{commit.Hash[:12]}, "main", "gitmsg/social")
			if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{"", ""}) {
				t.Fatalf("signer keys before the lookup = %v, want no key on each branch", got)
			}
			resolveAndVerify(dir, repoURL)
			if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{commit.Fingerprint, commit.Fingerprint}) {
				t.Errorf("signer keys = %v, want %s on each branch", got, commit.Fingerprint)
			}
			if got := waitingHashes(t, repoURL); len(got) != 0 {
				t.Errorf("waiting rows = %v, want none", got)
			}
			if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: commit.Hash[:12]}, tt.email) {
				t.Error("IsVerifiedCommit() = false, want the badge")
			}
		})
	}
}

// TestResolveWaiting_oneLookupForEachKeyId: 100 waiting commits of one key id give one request, and a second call gives none.
func TestResolveWaiting_oneLookupForEachKeyId(t *testing.T) {
	f := &lookupForge{blocks: map[string]string{}}
	dir, home, repoURL := waitingRepo(t, f, "ada", "ada@users.noreply.github.com")
	first := testutil.GPGSignedCommit(t, home, dir, "signed 0\n", testutil.GPGKeyOptions{})
	f.blocks["ada"] = first.Block
	hashes := []string{first.Hash[:12]}
	for i := 1; i < 100; i++ {
		hashes = append(hashes, signAgain(t, dir, first.Fingerprint, "signed "+strings.Repeat("x", i))[:12])
	}
	ingest(t, dir, repoURL, "ada@users.noreply.github.com", hashes)
	if got := waitingHashes(t, repoURL); len(got) != 100 {
		t.Fatalf("waiting rows = %d, want 100", len(got))
	}
	ResolveWaiting(dir, repoURL)
	if got := waitingHashes(t, repoURL); len(got) != 0 {
		t.Errorf("waiting rows = %d, want none", len(got))
	}
	for _, h := range hashes {
		if got := storedSignerKeys(t, repoURL, h); !slices.Equal(got, []string{first.Fingerprint}) {
			t.Errorf("signer key of %s = %v, want %s", h, got, first.Fingerprint)
		}
	}
	ResolveWaiting(dir, repoURL)
	if logins, shas := f.requests(); len(logins) != 1 || len(shas) != 0 {
		t.Errorf("requests = %v, %v, want one block request", logins, shas)
	}
}

// TestResolveWaiting_answers: an answer of the commits API that is not verified deletes the row of its commit, and the call goes on with the next commit of the key id, at most 5; not found sets the time of its commit, and the next call asks for the next commit; a verified answer whose block of the login has no such key deletes the row of its commit, writes no lookup row, and the call goes on with the next commit.
func TestResolveWaiting_answers(t *testing.T) {
	const email = "ada@example.com"
	t.Run("not verified", func(t *testing.T) {
		f := &lookupForge{answers: map[string]*forge.CommitVerification{}}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		first := testutil.GPGSignedCommit(t, home, dir, "0\n", testutil.GPGKeyOptions{})
		hashes := []string{first.Hash[:12]}
		for i := 1; i < 7; i++ {
			hashes = append(hashes, signAgain(t, dir, first.Fingerprint, fmt.Sprint(i))[:12])
		}
		for _, h := range hashes {
			f.answers[h] = &forge.CommitVerification{Verified: false, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
		}
		ingest(t, dir, repoURL, email, hashes)
		resolveAndVerify(dir, repoURL)
		if _, shas := f.requests(); !slices.Equal(shas, hashes[:5]) {
			t.Errorf("commits API requests = %v, want the 5 oldest commits %v", shas, hashes[:5])
		}
		if got, want := waitingHashes(t, repoURL), slices.Sorted(slices.Values(hashes[5:])); !slices.Equal(got, want) {
			t.Errorf("waiting rows = %v, want the 2 newest commits %v", got, want)
		}
	})
	t.Run("not found", func(t *testing.T) {
		f := &lookupForge{}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		older := testutil.GPGSignedCommit(t, home, dir, "older\n", testutil.GPGKeyOptions{})
		newer := signAgain(t, dir, older.Fingerprint, "newer")
		ingest(t, dir, repoURL, email, []string{older.Hash[:12], newer[:12]})
		resolveAndVerify(dir, repoURL)
		if !waitingTried(t, repoURL, older.Hash) || waitingTried(t, repoURL, newer) {
			t.Error("tried times = want only the older commit tried")
		}
		resolveAndVerify(dir, repoURL)
		if _, shas := f.requests(); !slices.Equal(shas, []string{older.Hash[:12], newer[:12]}) {
			t.Errorf("commits API requests = %v, want the older commit, then the newer", shas)
		}
		if got := waitingHashes(t, repoURL); len(got) != 2 {
			t.Errorf("waiting rows = %v, want both", got)
		}
	})
	t.Run("no such key", func(t *testing.T) {
		otherBlock, _, _ := testKeyBlock(t, email)
		f := &lookupForge{blocks: map[string]string{"ada": otherBlock}, answers: map[string]*forge.CommitVerification{}}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
		next := signAgain(t, dir, commit.Fingerprint, "next")
		f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
		ingest(t, dir, repoURL, email, []string{commit.Hash[:12], next[:12]})
		resolveAndVerify(dir, repoURL)
		keyID := commit.Fingerprint[len(commit.Fingerprint)-16:]
		if got := lookupAnswer(t, f.host, keyID); got != "" {
			t.Errorf("lookup answer of the key id = %q, want no row", got)
		}
		if _, shas := f.requests(); !slices.Equal(shas, []string{commit.Hash[:12], next[:12]}) {
			t.Errorf("commits API requests = %v, want the commit, then the next commit of the key id", shas)
		}
		if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{next[:12]}) || !waitingTried(t, repoURL, next) {
			t.Errorf("waiting rows = %v, want only the next commit, tried", got)
		}
	})
}

// TestResolveWaiting_textOfACommitStopsNoHost: a noreply email whose login has a character outside letters, digits and hyphens gives no request for it, and a block of the owner that does not parse writes no row of the host.
func TestResolveWaiting_textOfACommitStopsNoHost(t *testing.T) {
	const email = "eve/repo/raw/main/x?y=#@users.noreply.github.com"
	f := &lookupForge{blocks: map[string]string{"team": "not a key block"}}
	dir, home, repoURL := waitingRepo(t, f, "team", "eve@example.com")
	commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
	ingest(t, dir, repoURL, email, []string{commit.Hash[:12]})
	resolveAndVerify(dir, repoURL)
	if logins, _ := f.requests(); !slices.Equal(logins, []string{"team"}) {
		t.Errorf("block requests = %v, want only the owner", logins)
	}
	if got := lookupAnswer(t, f.host, ""); got != "" {
		t.Errorf("lookup answer of the host = %q, want no row", got)
	}
}

// TestResolveWaiting_ownLimitWritesNoRow: the end of the context of a lookup writes no row and sets no time; 50 waiting commits of one key id with 50 noreply logins give the block request of one noreply login in a call.
func TestResolveWaiting_ownLimitWritesNoRow(t *testing.T) {
	t.Run("the end of the context", func(t *testing.T) {
		const email = "ada@example.com"
		f := &lookupForge{}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
		ingest(t, dir, repoURL, email, []string{commit.Hash[:12]})
		groups, err := waitingByKeyID(repoURL)
		if err != nil || len(groups) != 1 {
			t.Fatalf("waitingByKeyID() = %v, %v, want one key id", groups, err)
		}
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		lookupKeyID(ctx, dir, repoURL, nil, groups[0])
		if logins, shas := f.requests(); len(logins)+len(shas) == 0 {
			t.Fatal("requests = none, want the request that the end of the context stops")
		}
		if got := lookupAnswer(t, f.host, ""); got != "" {
			t.Errorf("lookup answer of the host = %q, want no row", got)
		}
		if got := waitingHashes(t, repoURL); len(got) != 1 || waitingTried(t, repoURL, commit.Hash) {
			t.Errorf("waiting rows = %v, want the commit with no time", got)
		}
	})
	t.Run("one noreply login", func(t *testing.T) {
		f := &lookupForge{}
		dir, home, repoURL := waitingRepo(t, f, "team", "ada@example.com")
		first := testutil.GPGSignedCommit(t, home, dir, "0\n", testutil.GPGKeyOptions{})
		hashes := []string{first.Hash[:12]}
		for i := 1; i < 50; i++ {
			hashes = append(hashes, signAgain(t, dir, first.Fingerprint, fmt.Sprint(i))[:12])
		}
		start := time.Now().Add(-time.Hour)
		for i, h := range hashes {
			insertTestCommit(t, repoURL, h, fmt.Sprintf("%d+login%d@users.noreply.github.com", i+1, i), start.Add(time.Duration(i)*time.Minute))
		}
		withNoGPG(t, dir)
		BackfillSignerKeys(dir, repoURL)
		if got := waitingHashes(t, repoURL); len(got) != 50 {
			t.Fatalf("waiting rows = %d, want 50", len(got))
		}
		resolveAndVerify(dir, repoURL)
		if logins, _ := f.requests(); len(logins) == 0 || len(logins) > 2 || slices.Contains(logins[1:], "team") {
			t.Errorf("block requests = %v, want the owner and one noreply login", logins)
		}
	})
}

// copiedSignature writes a commit with the headers and the signature of the commit source and the message, and returns its hash.
func copiedSignature(t *testing.T, dir, source, message string) string {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", source})
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, _, _ := strings.Cut(raw.Stdout, "\n\n")
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(headers + "\n\n" + message + "\n")
	out, err := write.Output()
	if err != nil {
		t.Fatalf("write the copied commit: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestResolveWaiting_copiesDoNotDelayABadge: 4 copies of the signature of a signer with older times, which the forge does not verify, and the real commit give the real commit its key and its badge in one call.
func TestResolveWaiting_copiesDoNotDelayABadge(t *testing.T) {
	const email = "ada@example.com"
	f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
	dir, home, repoURL := waitingRepo(t, f, "team", email)
	genuine := testutil.GPGSignedCommit(t, home, dir, "genuine\n", testutil.GPGKeyOptions{})
	f.blocks["ada"] = genuine.Block
	var hashes []string
	for i := 0; i < 4; i++ {
		copied := copiedSignature(t, dir, genuine.Hash, fmt.Sprint("copy ", i))[:12]
		f.answers[copied] = &forge.CommitVerification{Verified: false, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
		hashes = append(hashes, copied)
	}
	f.answers[genuine.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
	ingest(t, dir, repoURL, email, append(hashes, genuine.Hash[:12]))
	resolveAndVerify(dir, repoURL)
	if got := storedSignerKeys(t, repoURL, genuine.Hash); !slices.Equal(got, []string{genuine.Fingerprint}) {
		t.Errorf("signer key of the real commit = %v, want %s", got, genuine.Fingerprint)
	}
	if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: genuine.Hash[:12]}, email) {
		t.Error("IsVerifiedCommit() of the real commit = false, want the badge")
	}
}

// TestResolveWaiting_noAnswerStopsTheHost: a forge with no answer ends the lookups of the call after one request, and a call for another repository on the host sends none.
func TestResolveWaiting_noAnswerStopsTheHost(t *testing.T) {
	const email = "ada@example.com"
	f := &lookupForge{blockErr: forge.ErrNoAnswer}
	dir, home, repoURL := waitingRepo(t, f, "team", email)
	one := testutil.GPGSignedCommit(t, home, dir, "one\n", testutil.GPGKeyOptions{Name: "One"})
	two := testutil.GPGSignedCommit(t, home, dir, "two\n", testutil.GPGKeyOptions{Name: "Two"})
	ingest(t, dir, repoURL, email, []string{one.Hash[:12], two.Hash[:12]})
	resolveAndVerify(dir, repoURL)
	if logins, shas := f.requests(); len(logins)+len(shas) != 1 {
		t.Errorf("requests = %v, %v, want one", logins, shas)
	}
	if got := lookupAnswer(t, f.host, ""); got != "no_answer" {
		t.Errorf("lookup answer of the host = %q, want no_answer", got)
	}
	other := protocol.RepoID("https://" + f.host + "/team/other")
	if err := writeWaiting(protocol.CommitKey{RepoURL: other, Hash: "abcdef123456"}, "0123456789ABCDEF"); err != nil {
		t.Fatalf("writeWaiting: %v", err)
	}
	resolveAndVerify(dir, other)
	if logins, shas := f.requests(); len(logins)+len(shas) != 1 {
		t.Errorf("requests after a call for another repository = %v, %v, want one", logins, shas)
	}
}

// TestResolveWaiting_copiedBlockRemovesNoBadge: a commit with a copied signature block of Ada that the forge does not verify loses its waiting row, the same call goes on with the genuine commit, Ada keeps her key and badge, and the copy gets no key also with her block stored.
func TestResolveWaiting_copiedBlockRemovesNoBadge(t *testing.T) {
	const email = "ada@example.com"
	f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
	dir, home, repoURL := waitingRepo(t, f, "team", email)
	genuine := testutil.GPGSignedCommit(t, home, dir, "genuine\n", testutil.GPGKeyOptions{})
	copied := testutil.CopiedSignatureCommit(t, dir, genuine.Hash)
	f.blocks["ada"] = genuine.Block
	f.answers[genuine.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
	f.answers[copied[:12]] = &forge.CommitVerification{Verified: false, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
	ingest(t, dir, repoURL, email, []string{copied[:12], genuine.Hash[:12]})
	resolveAndVerify(dir, repoURL)
	if _, shas := f.requests(); !slices.Equal(shas, []string{copied[:12], genuine.Hash[:12]}) {
		t.Errorf("commits API requests = %v, want the copy, then the genuine commit", shas)
	}
	insertTestCommit(t, repoURL, copied, email, time.Now(), "copy")
	BackfillSignerKeys(dir, repoURL)
	if got := storedSignerKeys(t, repoURL, copied); !slices.Equal(got, []string{"", ""}) {
		t.Errorf("signer keys of the copy = %v, want no key", got)
	}
	if got := storedSignerKeys(t, repoURL, genuine.Hash); !slices.Equal(got, []string{genuine.Fingerprint}) {
		t.Errorf("signer key of Ada = %v, want %s", got, genuine.Fingerprint)
	}
	if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: genuine.Hash[:12]}, email) {
		t.Error("IsVerifiedCommit() of Ada = false, want the badge")
	}
	if got := waitingHashes(t, repoURL); len(got) != 0 {
		t.Errorf("waiting rows = %v, want none", got)
	}
}

// TestResolveWaiting_writesTheBinding: the verified answer of the commits API writes the binding of the fingerprint and the email after a good check of the commit with the block, and VerifyBinding then sends no request; a commit whose check with the block is bad gets no binding.
func TestResolveWaiting_writesTheBinding(t *testing.T) {
	const email = "ada@example.com"
	t.Run("a good check", func(t *testing.T) {
		f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
		f.blocks["ada"] = commit.Block
		f.answers[commit.Hash[:12]] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
		ingest(t, dir, repoURL, email, []string{commit.Hash[:12]})
		ResolveWaiting(dir, repoURL)
		if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{commit.Fingerprint}) {
			t.Fatalf("signer key = %v, want %s", got, commit.Fingerprint)
		}
		if b := LookupBinding(commit.Fingerprint, email); b == nil || !b.Verified || b.Source != SourceForgeAPI || b.ForgeAccount != "42" || b.KeyFingerprint != commit.Fingerprint {
			t.Errorf("LookupBinding() = %+v, want the forge_api binding of the fingerprint %s", b, commit.Fingerprint)
		}
		logins, shas := f.requests()
		if b, err := VerifyBinding(commit.Fingerprint, email, repoURL, commit.Hash); err != nil || !b.Verified {
			t.Errorf("VerifyBinding() = %+v, %v, want verified", b, err)
		}
		if againLogins, againShas := f.requests(); len(againLogins) != len(logins) || len(againShas) != len(shas) {
			t.Errorf("requests of VerifyBinding = %v, %v, want none after %v, %v", againLogins, againShas, logins, shas)
		}
	})
	t.Run("a bad check", func(t *testing.T) {
		f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
		dir, home, repoURL := waitingRepo(t, f, "team", email)
		genuine := testutil.GPGSignedCommit(t, home, dir, "genuine\n", testutil.GPGKeyOptions{})
		copied := copiedSignature(t, dir, genuine.Hash, "copy")[:12]
		f.blocks["ada"] = genuine.Block
		f.answers[copied] = &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email, AccountLogin: "ada", AccountID: "42"}
		ingest(t, dir, repoURL, email, []string{copied})
		ResolveWaiting(dir, repoURL)
		if got := storedSignerKeys(t, repoURL, copied); !slices.Equal(got, []string{""}) {
			t.Errorf("signer key of the copy = %v, want no key", got)
		}
		if b := LookupBinding(genuine.Fingerprint, email); b != nil {
			t.Errorf("LookupBinding() = %+v, want no binding", b)
		}
	})
}

// TestStoreKeyOfWrite_sendsNoRequest: a signed GPG write of the user whose key has no stored block sends no request to the forge, and leaves a waiting row for the next fetch.
func TestStoreKeyOfWrite_sendsNoRequest(t *testing.T) {
	const email = "ada@users.noreply.github.com"
	f := &lookupForge{blocks: map[string]string{}, answers: map[string]*forge.CommitVerification{}}
	dir, home, repoURL := waitingRepo(t, f, "ada", email)
	commit := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
	f.blocks["ada"] = commit.Block
	insertTestCommit(t, repoURL, commit.Hash, email, time.Now())
	withNoGPG(t, dir)
	StoreKeyOfWrite(dir, protocol.CommitKey{RepoURL: repoURL, Hash: commit.Hash[:12]}, git.Signed)
	if logins, shas := f.requests(); len(logins) != 0 || len(shas) != 0 {
		t.Errorf("requests = %v, %v, want none", logins, shas)
	}
	if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{commit.Hash[:12]}) {
		t.Errorf("waiting rows = %v, want %s", got, commit.Hash[:12])
	}
}
