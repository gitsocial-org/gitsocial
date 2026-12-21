// signer_keys_order_test.go - Tests of the read order of the signer keys: git is asked only where its answer can differ
package identity

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// countGitHashes routes the git calls of the executor seam to git and returns a function that gives how many of their arguments are one of the hashes.
func countGitHashes(t *testing.T, hashes ...string) func() int {
	t.Helper()
	var count int
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		for _, arg := range args {
			if slices.Contains(hashes, arg) {
				count++
			}
		}
		return git.DefaultExec(ctx, dir, args)
	})
	t.Cleanup(restore)
	return func() int { return count }
}

// signAgainAs writes a commit of the empty tree with the message, signed by the key of the fingerprint with the gpg of the environment, and returns its 12-character hash.
func signAgainAs(t *testing.T, dir, fingerprint, message string) string {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"-c", "gpg.format=openpgp", "-c", "user.signingkey=" + fingerprint, "-c", "gpg.program=gpg", "commit-tree", git.EmptyTreeHash, "-S", "-m", message})
	if err != nil {
		t.Fatalf("signed commit-tree: %v", err)
	}
	return strings.TrimSpace(out.Stdout)[:12]
}

// sshSignedCommit writes a commit of the empty tree signed with a new SSH key that the allowed signers file of the repository holds, and returns its 12-character hash; it skips with no ssh-keygen.
func sshSignedCommit(t *testing.T, dir, email string) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	keys := t.TempDir()
	key := filepath.Join(keys, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatalf("read the public key: %v", err)
	}
	allowed := filepath.Join(keys, "allowed")
	if err := os.WriteFile(allowed, []byte(email+" "+string(pub)), 0o600); err != nil {
		t.Fatalf("write the allowed signers: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "gpg.ssh.allowedSignersFile", allowed}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	out, err := git.ExecGit(dir, []string{"-c", "gpg.format=ssh", "-c", "user.signingkey=" + key, "commit-tree", git.EmptyTreeHash, "-S", "-m", "ssh"})
	if err != nil {
		t.Fatalf("ssh signed commit-tree: %v", err)
	}
	return strings.TrimSpace(out.Stdout)[:12]
}

// gitFirstSignerKeys is a copy of the git first order of readSignerKeys: git for each hash, then the stored blocks for each GPG commit of its author that git gave no key.
func gitFirstSignerKeys(dir string, hashes []string) (map[string]string, []git.RawCommit, error) {
	hashes = uniqueHashes(hashes)
	keys := make(map[string]string, len(hashes))
	if dir == "" || len(hashes) == 0 {
		return keys, nil, nil
	}
	gitKeys, err := git.GetCommitSignerKeys(dir, hashes)
	if err != nil {
		return nil, nil, err
	}
	var rest []string
	for _, h := range hashes {
		if key := NormalizeSignerKey(gitKeys[h]); key != "" {
			keys[h] = key
		} else {
			rest = append(rest, h)
		}
	}
	raws, err := git.ReadRawCommits(dir, rest)
	if err != nil {
		return nil, nil, err
	}
	var waiting []git.RawCommit
	for _, raw := range gpgCommits(raws) {
		if !resolve.SamePerson(raw.CommitterEmail, raw.AuthorEmail) {
			continue
		}
		fingerprint, stored, err := checkWithStoredBlocks(raw, map[string]string{})
		switch {
		case err != nil:
		case fingerprint != "":
			keys[raw.Hash] = fingerprint
		case !stored:
			waiting = append(waiting, raw)
		}
	}
	return keys, waiting, nil
}

// rawHashes returns the hashes of the raw commits.
func rawHashes(raws []git.RawCommit) []string {
	out := make([]string, 0, len(raws))
	for _, raw := range raws {
		out = append(out, raw.Hash)
	}
	return out
}

// TestSignerKeys_asksGitOnlyWhereItCanDiffer: git gets no hash for a commit with no signature, for a good check with a stored block, for a good SSH signature and for a hash that the directory does not hold; one hash for an SSH commit whose check gives an error; one hash for each key id that the keyring does not have; with the key in the keyring, the first commit of the group and then each commit; and no hash for a key id whose answer an earlier call of the same backfill read.
func TestSignerKeys_asksGitOnlyWhereItCanDiffer(t *testing.T) {
	const email = "signer@example.com"
	repoURL := protocol.RepoID("https://order.example/team/repo")
	t.Run("no signature and a hash that the directory does not hold", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		out, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-m", "unsigned"})
		if err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		unsigned, missing := strings.TrimSpace(out.Stdout)[:12], strings.Repeat("e", 12)
		count := countGitHashes(t, unsigned, missing)
		keys, err := SignerKeys(dir, repoURL, []string{unsigned, missing})
		if err != nil || len(keys) != 0 || count() != 0 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want no key and none", keys, err, count())
		}
		if got := waitingHashes(t, repoURL); len(got) != 0 {
			t.Errorf("waiting rows = %v, want none", got)
		}
	})
	t.Run("a good check with a stored block", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
		if err := storeForgeBlock("order.example", "signer", commit.Block); err != nil {
			t.Fatalf("storeForgeBlock: %v", err)
		}
		hashes := []string{commit.Hash[:12], signAgainAs(t, dir, commit.Fingerprint, "again")}
		count := countGitHashes(t, hashes...)
		keys, err := SignerKeys(dir, repoURL, hashes)
		if err != nil || keys[hashes[0]] != commit.Fingerprint || keys[hashes[1]] != commit.Fingerprint || count() != 0 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want the fingerprint and none", keys, err, count())
		}
	})
	t.Run("a good SSH signature", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		commit := testutil.SSHSignedCommit(t, dir, "ed25519", "ssh")
		count := countGitHashes(t, commit.Hash[:12])
		keys, err := SignerKeys(dir, repoURL, []string{commit.Hash[:12]})
		if err != nil || keys[commit.Hash[:12]] != commit.Fingerprint || count() != 0 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want the key %s and none", keys, err, count(), commit.Fingerprint)
		}
	})
	t.Run("an SSH commit whose check gives an error", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		commit := testutil.SSHSignedCommit(t, dir, "ed25519", "ssh")
		bad := resignedSSHCommit(t, dir, commit.Hash, keyFileSigner(t, commit.KeyFile), func(p *sshSigParts) { p.afterSignature = []byte{0} })[:12]
		count := countGitHashes(t, bad)
		keys, err := SignerKeys(dir, repoURL, []string{bad})
		if err != nil || len(keys) != 0 || count() != 1 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want no key and 1", keys, err, count())
		}
	})
	t.Run("key ids that the keyring does not have", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		home := testutil.GPGHome(t)
		one := testutil.GPGSignedCommit(t, home, dir, "one\n", testutil.GPGKeyOptions{Name: "One"})
		two := testutil.GPGSignedCommit(t, home, dir, "two\n", testutil.GPGKeyOptions{Name: "Two"})
		hashes := []string{one.Hash[:12], two.Hash[:12]}
		for i := 0; i < 3; i++ {
			hashes = append(hashes, signAgainAs(t, dir, one.Fingerprint, "one "+strings.Repeat("x", i)), signAgainAs(t, dir, two.Fingerprint, "two "+strings.Repeat("x", i)))
		}
		testutil.GPGHome(t)
		count := countGitHashes(t, hashes...)
		missing := map[string]bool{}
		keys, err := signerKeys(dir, repoURL, hashes, missing)
		if err != nil || len(keys) != 0 || count() != 2 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want no key and 2", keys, err, count())
		}
		if got := waitingHashes(t, repoURL); len(got) != len(hashes) {
			t.Errorf("waiting rows = %d, want %d", len(got), len(hashes))
		}
		if keys, err := signerKeys(dir, repoURL, hashes, missing); err != nil || len(keys) != 0 || count() != 2 {
			t.Errorf("second SignerKeys() with the answers = %v, %v with %d hashes to git in all, want no key and still 2", keys, err, count())
		}
	})
	t.Run("a key in the keyring", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, email)
		commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
		hashes := []string{commit.Hash[:12]}
		for i := 0; i < 3; i++ {
			hashes = append(hashes, signAgainAs(t, dir, commit.Fingerprint, "again "+strings.Repeat("x", i)))
		}
		count := countGitHashes(t, hashes...)
		keyID := commit.Fingerprint[len(commit.Fingerprint)-16:]
		keys, err := SignerKeys(dir, repoURL, hashes)
		if err != nil || len(keys) != len(hashes) || keys[hashes[3]] != keyID || count() != len(hashes)+1 {
			t.Errorf("SignerKeys() = %v, %v with %d hashes to git, want the key %s of each and %d", keys, err, count(), keyID, len(hashes)+1)
		}
	})
}

// TestSignerKeys_equalsTheGitFirstOrder: the read order and the git first order give the same keys and the same waiting commits for each input alone and for all inputs in one call.
func TestSignerKeys_equalsTheGitFirstOrder(t *testing.T) {
	setupTestCache(t)
	const email = "signer@example.com"
	dir := signingTestRepo(t, email)
	absentHome := testutil.GPGHome(t)
	inNeither := testutil.GPGSignedCommit(t, absentHome, dir, "neither\n", testutil.GPGKeyOptions{Name: "Neither"})
	inBlock := testutil.GPGSignedCommit(t, absentHome, dir, "block\n", testutil.GPGKeyOptions{Name: "Block"})
	if err := storeForgeBlock("order.example", "block", inBlock.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	t.Setenv("GIT_AUTHOR_EMAIL", "other@example.com")
	otherAbsent := testutil.GPGSignedCommit(t, absentHome, dir, "other absent\n", testutil.GPGKeyOptions{Name: "OtherAbsent"})
	home := testutil.GPGHome(t)
	otherInKeyring := testutil.GPGSignedCommit(t, home, dir, "other\n", testutil.GPGKeyOptions{Name: "Other"})
	t.Setenv("GIT_AUTHOR_EMAIL", email)
	inKeyring := testutil.GPGSignedCommit(t, home, dir, "keyring\n", testutil.GPGKeyOptions{})
	revoked := testutil.GPGSignedCommit(t, home, dir, "revoked\n", testutil.GPGKeyOptions{Name: "Revoked", Revoke: true})
	otherBlock := testutil.GPGSignedCommit(t, home, dir, "other block\n", testutil.GPGKeyOptions{Name: "OtherBlock"})
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_forge_keys (forge_host, login, fingerprint, key_block, fetched_at) VALUES ('order.example', 'other', ?, ?, ?)`, otherBlock.Fingerprint, inBlock.Block, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("store a block of another key: %v", err)
	}
	unsigned, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-m", "unsigned"})
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	inputs := []struct{ name, hash string }{
		{"a key in the keyring", inKeyring.Hash},
		{"a key in a stored block", inBlock.Hash},
		{"a key in neither", inNeither.Hash},
		{"a copied block of a key in the keyring", testutil.CopiedSignatureCommit(t, dir, inKeyring.Hash)},
		{"a copied block of a key in a stored block", testutil.CopiedSignatureCommit(t, dir, inBlock.Hash)},
		{"a copied block of a key in neither", testutil.CopiedSignatureCommit(t, dir, inNeither.Hash)},
		{"a revoked key in the keyring", revoked.Hash},
		{"a key in the keyring with a stored block of its key id that does not check it", otherBlock.Hash},
		{"another committer with the key in the keyring", otherInKeyring.Hash},
		{"another committer with the key in no keyring", otherAbsent.Hash},
		{"an SSH commit", sshSignedCommit(t, dir, email)},
		{"no signature", strings.TrimSpace(unsigned.Stdout)},
	}
	compare := func(name string, hashes []string) {
		wantKeys, wantWaiting, wantErr := gitFirstSignerKeys(dir, hashes)
		keys, waiting, err := readSignerKeys(dir, hashes, map[string]bool{})
		t.Logf("%s: keys %v, waiting %v", name, keys, rawHashes(waiting))
		if (err != nil) != (wantErr != nil) || len(keys) != len(wantKeys) || !slices.Equal(rawHashes(waiting), rawHashes(wantWaiting)) {
			t.Errorf("%s: read order = %v, %v, %v, git first order = %v, %v, %v", name, keys, rawHashes(waiting), err, wantKeys, rawHashes(wantWaiting), wantErr)
		}
		for h, key := range wantKeys {
			if keys[h] != key {
				t.Errorf("%s: key of %s = %q, git first order %q", name, h, keys[h], key)
			}
		}
	}
	all := make([]string, 0, len(inputs))
	for _, in := range inputs {
		compare(in.name, []string{in.hash[:12]})
		all = append(all, in.hash[:12])
	}
	compare("all inputs", all)
}

// TestSignerKeys_badSampleStopsNoGroup: a newer commit of a key in the keyring that gpg refuses, the first commit of its key id, removes the key of no other commit of that key id, and a sample whose answer names another key id skips no group.
func TestSignerKeys_badSampleStopsNoGroup(t *testing.T) {
	for _, tt := range []struct {
		name string
		bad  func(t *testing.T, dir, source string) string
	}{
		{"a copied block with a changed armor checksum", testutil.ChangedCRCCommit},
		{"the signature type 0x10", changedPacket(testutil.SignatureTypeField, 0x10)},
		{"the signature type 0x02", changedPacket(testutil.SignatureTypeField, 0x02)},
		{"the public key algorithm 27", changedPacket(testutil.PublicKeyAlgorithmField, 27)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			dir := signingTestRepo(t, "signer@example.com")
			commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
			older := []string{commit.Hash[:12], signAgainAs(t, dir, commit.Fingerprint, "again")}
			bad := tt.bad(t, dir, commit.Hash)[:12]
			keyID := commit.Fingerprint[len(commit.Fingerprint)-16:]
			keys, err := SignerKeys(dir, protocol.RepoID("https://order.example/team/repo"), append([]string{bad}, older...))
			if err != nil || keys[older[0]] != keyID || keys[older[1]] != keyID || keys[bad] != "" {
				t.Errorf("SignerKeys() = %v, %v, want the key %s of each older commit and no key of the bad one", keys, err, keyID)
			}
		})
	}
	t.Run("an answer that names another key id", func(t *testing.T) {
		setupTestCache(t)
		dir := signingTestRepo(t, "signer@example.com")
		commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
		hashes := []string{commit.Hash[:12], signAgainAs(t, dir, commit.Fingerprint, "again")}
		restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
			if len(args) > 0 && args[0] == "verify-commit" && slices.Contains(args, hashes[0]) {
				return nil, &git.GitError{Err: git.ErrGitExec, Stderr: "[GNUPG:] NO_PUBKEY 0123456789ABCDEF", Code: 1}
			}
			return git.DefaultExec(ctx, workdir, args)
		})
		defer restore()
		keyID := commit.Fingerprint[len(commit.Fingerprint)-16:]
		keys, err := SignerKeys(dir, protocol.RepoID("https://order.example/team/repo"), hashes)
		if err != nil || keys[hashes[0]] != keyID || keys[hashes[1]] != keyID {
			t.Errorf("SignerKeys() = %v, %v, want the key %s of each commit", keys, err, keyID)
		}
	})
}

// changedPacket returns a maker of a commit with the signature packet of its source changed at the field.
func changedPacket(field int, value byte) func(t *testing.T, dir, source string) string {
	return func(t *testing.T, dir, source string) string {
		return testutil.ChangedPacketCommit(t, dir, source, field, value)
	}
}

// TestSignerKeys_fingerprintFormKeepsTheBadge: a commit whose key is in the keyring and in a stored block stores the fingerprint, and a binding of the 16-character key id gives the badge.
func TestSignerKeys_fingerprintFormKeepsTheBadge(t *testing.T) {
	setupTestCache(t)
	const email = "signer@example.com"
	repoURL := protocol.RepoID("https://order.example/team/repo")
	dir := signingTestRepo(t, email)
	commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	if err := storeForgeBlock("order.example", "signer", commit.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	insertTestCommit(t, repoURL, commit.Hash, email, time.Now())
	BackfillSignerKeys(dir, repoURL)
	if got := storedSignerKeys(t, repoURL, commit.Hash); !slices.Equal(got, []string{commit.Fingerprint}) {
		t.Errorf("signer key = %v, want the fingerprint %s", got, commit.Fingerprint)
	}
	keyID := commit.Fingerprint[len(commit.Fingerprint)-16:]
	insertTestBinding(t, &Binding{KeyFingerprint: keyID, Email: email, Source: SourceForgeAPI, ForgeHost: "order.example", ResolvedAt: time.Now(), Verified: true})
	if !IsVerifiedCommit(protocol.CommitKey{RepoURL: repoURL, Hash: commit.Hash[:12]}, email) {
		t.Error("IsVerifiedCommit() = false, want the badge with the binding of the key id")
	}
}
