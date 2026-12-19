// signing_gpg_test.go - Tests of the signer key of a GPG commit, with the fixtures of testutil
package git_test

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetCommitSignerKeys_copiedSignature: a commit with the signature block of another commit of the same GPG key gives no key, and the source commit gives its key.
func TestGetCommitSignerKeys_copiedSignature(t *testing.T) {
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "signer@example.com"}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	keyID := testutil.GPGSigner(t, dir)
	signed, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-S", "-m", "signed"})
	if err != nil {
		t.Fatalf("signed commit-tree: %v", err)
	}
	source := strings.TrimSpace(signed.Stdout)
	copied := testutil.CopiedSignatureCommit(t, dir, source)
	keys, err := git.GetCommitSignerKeys(dir, []string{source, copied})
	if err != nil {
		t.Fatalf("GetCommitSignerKeys() error = %v", err)
	}
	if keys[source] != keyID {
		t.Errorf("key of the source commit = %q, want %q", keys[source], keyID)
	}
	if key, ok := keys[copied]; ok {
		t.Errorf("key of the copied commit = %q, want no key", key)
	}
}

// TestMissingKeyIDs_answers: a commit whose key is not in the keyring gives its key id, and a good signature, a copied block, a changed armor checksum, a commit with no signature and a changed signature type or public key algorithm of a key in the keyring give no entry.
func TestMissingKeyIDs_answers(t *testing.T) {
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "signer@example.com"}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	absent := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "absent\n", testutil.GPGKeyOptions{Name: "Absent"})
	good := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "good\n", testutil.GPGKeyOptions{})
	copied := testutil.CopiedSignatureCommit(t, dir, good.Hash)
	changed := testutil.ChangedCRCCommit(t, dir, good.Hash)
	unsigned, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-m", "unsigned"})
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	hashes := []string{absent.Hash, good.Hash, copied, changed, strings.TrimSpace(unsigned.Stdout),
		testutil.ChangedPacketCommit(t, dir, good.Hash, testutil.SignatureTypeField, 0x10),
		testutil.ChangedPacketCommit(t, dir, good.Hash, testutil.SignatureTypeField, 0x02),
		testutil.ChangedPacketCommit(t, dir, good.Hash, testutil.PublicKeyAlgorithmField, 27)}
	missing, err := git.MissingKeyIDs(dir, hashes)
	if err != nil {
		t.Fatalf("MissingKeyIDs() error = %v", err)
	}
	keyID := absent.Fingerprint[len(absent.Fingerprint)-16:]
	want := map[string]string{absent.Hash: keyID, absent.Hash[:12]: keyID}
	if len(missing) != len(want) || missing[absent.Hash] != keyID || missing[absent.Hash[:12]] != keyID {
		t.Errorf("MissingKeyIDs() = %v, want %v", missing, want)
	}
}
