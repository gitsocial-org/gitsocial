// signer_keys_test.go - Tests of the signer keys from git and from a stored key block of a forge
package identity

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signingTestRepo returns a new repository whose commits have the author and committer email.
func signingTestRepo(t *testing.T, email string) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", email}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return dir
}

// withNoGPG sets a gpg program that does not exist in the repository, so git gives no key for a signed commit.
func withNoGPG(t *testing.T, dir string) {
	t.Helper()
	if _, err := git.ExecGit(dir, []string{"config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg")}); err != nil {
		t.Fatalf("git config gpg.program: %v", err)
	}
}

// insertTestCommit writes the row of the commit on each branch with no signer key read, at the time.
func insertTestCommit(t *testing.T, repoURL protocol.RepoID, hash, email string, at time.Time, branches ...string) {
	t.Helper()
	if len(branches) == 0 {
		branches = []string{"main"}
	}
	rows := make([]cache.Commit, 0, len(branches))
	for _, branch := range branches {
		rows = append(rows, cache.Commit{Hash: hash[:12], RepoURL: repoURL, Branch: branch, AuthorName: "Signer", AuthorEmail: email, Message: "m", Timestamp: at})
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
}

// waitingHashes returns the hashes of the waiting rows of the repository, sorted.
func waitingHashes(t *testing.T, repoURL protocol.RepoID) []string {
	t.Helper()
	hashes, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT hash FROM core_signatures_waiting WHERE repo_url = ? ORDER BY hash`, repoURL)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				return nil, err
			}
			out = append(out, h)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the waiting rows: %v", err)
	}
	return hashes
}

// TestSignerKeys_storedBlockGivesTheKey: a GPG commit whose key block is stored gets the fingerprint of the key that signed, a subkey included, with a gpg program that does not exist and no forge request.
func TestSignerKeys_storedBlockGivesTheKey(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts testutil.GPGKeyOptions
	}{
		{"primary key", testutil.GPGKeyOptions{}},
		{"subkey", testutil.GPGKeyOptions{Subkey: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			host := strings.ReplaceAll(tt.name, " ", "-") + ".stored.example"
			rf := &recordingForge{host: host}
			forge.Register(rf)
			repoURL := protocol.RepoID("https://" + host + "/team/repo")
			dir := signingTestRepo(t, "ada@example.com")
			commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", tt.opts)
			withNoGPG(t, dir)
			if err := storeForgeBlock(host, "ada", commit.Block); err != nil {
				t.Fatalf("storeForgeBlock: %v", err)
			}
			keys, err := SignerKeys(dir, repoURL, []string{commit.Hash[:12]})
			if err != nil || keys[commit.Hash[:12]] != commit.Fingerprint {
				t.Errorf("SignerKeys() = %v, %v, want the fingerprint %s", keys, err, commit.Fingerprint)
			}
			if got := waitingHashes(t, repoURL); len(got) != 0 {
				t.Errorf("waiting rows = %v, want none", got)
			}
			if rf.gpgCalls+rf.verCalls != 0 {
				t.Errorf("forge requests = %d, want none", rf.gpgCalls+rf.verCalls)
			}
		})
	}
}

// TestSignerKeys_copiedSignatureWithAStoredBlock: a commit with the signature block of another commit gets no key and does not wait, also with the key block stored, and the source commit gets its key.
func TestSignerKeys_copiedSignatureWithAStoredBlock(t *testing.T) {
	setupTestCache(t)
	const host = "copied.stored.example"
	repoURL := protocol.RepoID("https://" + host + "/team/repo")
	dir := signingTestRepo(t, "ada@example.com")
	source := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	copied := testutil.CopiedSignatureCommit(t, dir, source.Hash)
	withNoGPG(t, dir)
	if err := storeForgeBlock(host, "ada", source.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	keys, err := SignerKeys(dir, repoURL, []string{source.Hash[:12], copied[:12]})
	if err != nil || keys[source.Hash[:12]] != source.Fingerprint || keys[copied[:12]] != "" {
		t.Errorf("SignerKeys() = %v, %v, want only the key of the source", keys, err)
	}
	if got := waitingHashes(t, repoURL); len(got) != 0 {
		t.Errorf("waiting rows = %v, want none", got)
	}
}

// TestSignerKeys_committerIsNotTheAuthor: a GPG commit whose committer is not its author gets no key, does not wait and gives no forge request.
func TestSignerKeys_committerIsNotTheAuthor(t *testing.T) {
	setupTestCache(t)
	const host = "committer.stored.example"
	rf := &recordingForge{host: host, verResult: &forge.CommitVerification{Verified: true, AuthorEmail: "mallory@example.com", CommitterEmail: "mallory@example.com", AccountLogin: "mallory", AccountID: "7"}}
	forge.Register(rf)
	repoURL := protocol.RepoID("https://" + host + "/team/repo")
	dir := signingTestRepo(t, "ada@example.com")
	t.Setenv("GIT_AUTHOR_EMAIL", "mallory@example.com")
	commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	withNoGPG(t, dir)
	insertTestCommit(t, repoURL, commit.Hash, "mallory@example.com", time.Now())
	keys, err := SignerKeys(dir, repoURL, []string{commit.Hash[:12]})
	if err != nil || len(keys) != 0 {
		t.Errorf("SignerKeys() = %v, %v, want no key", keys, err)
	}
	if got := waitingHashes(t, repoURL); len(got) != 0 {
		t.Errorf("waiting rows = %v, want none", got)
	}
	if got := ResolveWaiting(dir, repoURL); len(got) != 0 {
		t.Errorf("ResolveWaiting() = %v, want nothing", got)
	}
	if rf.gpgCalls+rf.verCalls != 0 {
		t.Errorf("forge requests = %d, want none", rf.gpgCalls+rf.verCalls)
	}
}

// TestResolveWaiting_missingCommit: a waiting row whose key block is stored and whose commit the directory does not hold is deleted, with no key.
func TestResolveWaiting_missingCommit(t *testing.T) {
	setupTestCache(t)
	const host = "missing.stored.example"
	repoURL := protocol.RepoID("https://" + host + "/team/repo")
	block, fingerprint, _ := testKeyBlock(t, "ada@example.com")
	if err := storeForgeBlock(host, "ada", block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	if err := writeWaiting(protocol.CommitKey{RepoURL: repoURL, Hash: "abcdef123456"}, fingerprint[len(fingerprint)-16:]); err != nil {
		t.Fatalf("writeWaiting: %v", err)
	}
	if got := ResolveWaiting(signingTestRepo(t, "signer@example.com"), repoURL); len(got) != 0 {
		t.Errorf("ResolveWaiting() = %v, want nothing", got)
	}
	if got := waitingHashes(t, repoURL); len(got) != 0 {
		t.Errorf("waiting rows = %v, want none", got)
	}
}

// TestResolveWaiting_noAdapter: a GPG commit of a repository on a host with no forge adapter is "no key" and waits, and stays waiting.
func TestResolveWaiting_noAdapter(t *testing.T) {
	setupTestCache(t)
	repoURL := protocol.RepoID("https://no-adapter.stored.example/team/repo")
	dir := signingTestRepo(t, "ada@example.com")
	commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	withNoGPG(t, dir)
	insertTestCommit(t, repoURL, commit.Hash, "ada@example.com", time.Now())
	keys, err := SignerKeys(dir, repoURL, []string{commit.Hash[:12]})
	if err != nil || len(keys) != 0 {
		t.Errorf("SignerKeys() = %v, %v, want no key", keys, err)
	}
	if got := ResolveWaiting(dir, repoURL); len(got) != 0 {
		t.Errorf("ResolveWaiting() = %v, want nothing", got)
	}
	if got := waitingHashes(t, repoURL); !slices.Equal(got, []string{commit.Hash[:12]}) {
		t.Errorf("waiting rows = %v, want the commit", got)
	}
}

// TestVerifyBinding_forgeGPGBindsOnlyTheNoreplyOfTheLogin: the GPG source binds the noreply address of the login of a stored block that holds the key, in each case of the login, and not a user id email of the block or the noreply address of another login; it sends no request.
func TestVerifyBinding_forgeGPGBindsOnlyTheNoreplyOfTheLogin(t *testing.T) {
	block, fingerprint, subkey := testKeyBlock(t, "ada@example.com")
	for _, tt := range []struct {
		name, login, signer, email string
		want                       bool
	}{
		{"the noreply of the login", "ada", fingerprint, "12345+ada@users.noreply.github.com", true},
		{"a subkey", "ada", subkey[len(subkey)-16:], "ada@users.noreply.github.com", true},
		{"the login in another case", "Ada", fingerprint, "12345+ADA@users.noreply.github.com", true},
		{"a user id email of the block", "ada", fingerprint, "ada@example.com", false},
		{"the noreply of another login", "ada", fingerprint, "12345+mallory@users.noreply.github.com", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			host := strings.ReplaceAll(tt.name, " ", "-") + ".gpg-source.example"
			rf := &recordingForge{host: host, gpgBlock: block, verResult: &forge.CommitVerification{}}
			forge.Register(rf)
			if err := storeForgeBlock(host, tt.login, block); err != nil {
				t.Fatalf("storeForgeBlock: %v", err)
			}
			b, err := VerifyBinding(tt.signer, tt.email, protocol.RepoID("https://"+host+"/team/repo"), testFullHash)
			if err != nil || b == nil || b.Verified != tt.want || (tt.want && b.Source != SourceForgeGPG) {
				t.Errorf("VerifyBinding() = %+v, %v, want verified %v by the GPG source", b, err, tt.want)
			}
			if rf.gpgCalls != 0 {
				t.Errorf("forge GPG requests = %d, want none", rf.gpgCalls)
			}
		})
	}
}

// TestDeleteRepository_deletesTheWaitingRows: the delete of a repository deletes its waiting rows, and the rows of another repository stay.
func TestDeleteRepository_deletesTheWaitingRows(t *testing.T) {
	setupTestCache(t)
	deleted, other := protocol.RepoID("https://example.com/team/deleted"), protocol.RepoID("https://example.com/team/other")
	for _, repoURL := range []protocol.RepoID{deleted, other} {
		if err := writeWaiting(protocol.CommitKey{RepoURL: repoURL, Hash: "abcdef123456"}, "0123456789ABCDEF"); err != nil {
			t.Fatalf("writeWaiting: %v", err)
		}
	}
	if err := cache.DeleteRepository(deleted); err != nil {
		t.Fatalf("DeleteRepository() error = %v", err)
	}
	if got, kept := waitingHashes(t, deleted), waitingHashes(t, other); len(got) != 0 || len(kept) != 1 {
		t.Errorf("waiting rows = %v of the deleted repository and %v of the other, want none and one", got, kept)
	}
}

// TestBackfillSignerKeys_newestFirst: a batch reads the newest commits that are not read, so the commits at the top of a list get their key first.
func TestBackfillSignerKeys_newestFirst(t *testing.T) {
	setupTestCache(t)
	dir := signingTestRepo(t, "signer@example.com")
	repoURL := protocol.RepoID("https://example.com/owner/repo")
	start := time.Now().Add(-time.Hour)
	byMinute := map[int]string{}
	for _, minute := range []int{2, 0, 3, 1} {
		if _, err := git.ExecGit(dir, []string{"commit", "--allow-empty", "-m", "m"}); err != nil {
			t.Fatalf("git commit: %v", err)
		}
		hash, err := git.CommitHash(dir, "HEAD")
		if err != nil {
			t.Fatalf("CommitHash() error = %v", err)
		}
		byMinute[minute] = hash[:12]
		email := string(rune('a'+minute)) + "@example.com" // the oldest commit has the first email of the author index
		insertTestCommit(t, repoURL, hash, email, start.Add(time.Duration(minute)*time.Minute))
	}
	read := func() []string {
		hashes, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
			rows, err := db.Query(`SELECT hash FROM core_commits WHERE repo_url = ? AND signer_key IS NOT NULL`, repoURL)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			var out []string
			for rows.Next() {
				var h string
				if err := rows.Scan(&h); err != nil {
					return nil, err
				}
				out = append(out, h)
			}
			return out, rows.Err()
		})
		if err != nil {
			t.Fatalf("read the commits with a signer key read: %v", err)
		}
		slices.Sort(hashes)
		return hashes
	}
	want := make([]string, 0, 4)
	for _, minute := range []int{3, 2, 1, 0} {
		if updated, _ := backfillSignerKeys(dir, repoURL, 1, 0); updated != 1 {
			t.Fatalf("backfillSignerKeys() updated = %d, want 1", updated)
		}
		want = append(want, byMinute[minute])
		slices.Sort(want)
		if got := read(); !slices.Equal(got, want) {
			t.Fatalf("after the batch of minute %d, read = %v, want %v", minute, got, want)
		}
	}
}
