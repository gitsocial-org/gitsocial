// signer_keys_ssh_test.go - Tests of the signer keys of SSH commits: the check in the process with no setup, and the equality with git
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// keyFileSigner returns the signer of an OpenSSH private key file with no passphrase.
func keyFileSigner(t *testing.T, file string) ssh.Signer {
	t.Helper()
	pem, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read the key: %v", err)
	}
	signer, err := ssh.ParsePrivateKey(pem)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	return signer
}

// resignedSSHCommit writes a commit with the headers and the message of the SSH commit source and a new signature of its payload by the signer, with the parts that change gives, and returns its full hash.
func resignedSSHCommit(t *testing.T, dir, source string, signer ssh.Signer, change func(*sshSigParts)) string {
	t.Helper()
	raws, err := git.ReadRawCommits(dir, []string{source})
	if err != nil || len(raws) != 1 || raws[0].Kind != git.SSHSignature {
		t.Fatalf("ReadRawCommits(%s) = %+v, %v, want one SSH commit", source, raws, err)
	}
	signature := signSSH(t, signer, raws[0].Payload, change)
	return testutil.ChangedSignatureCommit(t, dir, source, func(name, _ string) (string, string) { return name, signature })
}

// TestSignerKeys_sshWithNoSetup: with no allowed signers file, a good SSH commit has the key that ssh-keygen gives, and a commit with its copied signature has none.
func TestSignerKeys_sshWithNoSetup(t *testing.T) {
	setupTestCache(t)
	dir := signingTestRepo(t, "signer@example.com")
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "signed")
	forged := testutil.CopiedSignatureCommit(t, dir, good.Hash)
	keys, err := SignerKeys(dir, protocol.RepoID("https://ssh.example/team/repo"), []string{good.Hash[:12], forged[:12]})
	if err != nil || len(keys) != 1 || keys[good.Hash[:12]] != good.Fingerprint {
		t.Errorf("SignerKeys() = %v, %v, want only the key %s of the good commit", keys, err, good.Fingerprint)
	}
}

// TestSignerKeys_sshEqualsGit: with an empty allowed signers file in the config, the read order gives for each SSH row the key that git gives, for each row alone and for all rows in one call, and a good row has the key that ssh-keygen gives.
func TestSignerKeys_sshEqualsGit(t *testing.T) {
	setupTestCache(t)
	dir := signingTestRepo(t, "signer@example.com")
	allowed := filepath.Join(t.TempDir(), "allowed")
	if err := os.WriteFile(allowed, nil, 0o600); err != nil {
		t.Fatalf("write the allowed signers: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "gpg.ssh.allowedSignersFile", allowed}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	ed := testutil.SSHSignedCommit(t, dir, "ed25519", "ed25519")
	rsaCommit := testutil.SSHSignedCommit(t, dir, "rsa", "rsa")
	ecdsaCommit := testutil.SSHSignedCommit(t, dir, "ecdsa", "ecdsa")
	edSigner, rsaSigner := keyFileSigner(t, ed.KeyFile), keyFileSigner(t, rsaCommit.KeyFile)
	_, skKey, skErr := ed25519.GenerateKey(rand.Reader)
	_, caKey, caErr := ed25519.GenerateKey(rand.Reader)
	if skErr != nil || caErr != nil {
		t.Fatalf("make the keys: %v, %v", skErr, caErr)
	}
	sk := skSigner{key: skKey}
	cert := &ssh.Certificate{Key: edSigner.PublicKey(), CertType: ssh.UserCert, KeyId: "signer", ValidPrincipals: []string{"signer@example.com"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, newTestSigner(t, caKey, caErr)); err != nil {
		t.Fatalf("SignCert: %v", err)
	}
	raws, err := git.ReadRawCommits(dir, []string{ed.Hash})
	if err != nil || len(raws) != 1 {
		t.Fatalf("ReadRawCommits() = %+v, %v", raws, err)
	}
	rsaArmor := signSSH(t, rsaSigner, raws[0].Payload, nil)
	p384Signer, otherCurve := p384UnderP256(t)
	change := func(edit func(value string) string) string {
		return testutil.ChangedSignatureCommit(t, dir, ed.Hash, func(name, value string) (string, string) { return name, edit(value) })
	}
	rows := []struct{ name, hash, want string }{
		{"ed25519", ed.Hash, ed.Fingerprint},
		{"RSA", rsaCommit.Hash, rsaCommit.Fingerprint},
		{"ECDSA", ecdsaCommit.Hash, ecdsaCommit.Fingerprint},
		{"a software security key", resignedSSHCommit(t, dir, ed.Hash, sk, nil), keygenFingerprint(t, sk.PublicKey())},
		{"a copied signature", testutil.CopiedSignatureCommit(t, dir, ed.Hash), ""},
		{"the namespace file", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.namespace = "file" }), ""},
		{"two blocks", change(func(value string) string { return strings.Replace(value, "\n", "\n\v", 2) + rsaArmor }), ""},
		{"a header in the armor", change(func(value string) string { return strings.Replace(value, "-----\n", "-----\nComment: x\n", 1) }), ""},
		{"bytes after the signature blob", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.afterSignature = []byte{0} }), ""},
		{"a reserved field in the blob", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.reserved = "x" }), ""},
		{"a reserved field in the blob and the signed bytes", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.reserved, p.signedReserved = "x", "x" }), ""},
		{"version 0", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.version = 0 }), ""},
		{"a certificate", resignedSSHCommit(t, dir, ed.Hash, edSigner, func(p *sshSigParts) { p.publicKey = cert.Marshal() }), ""},
		{"an ECDSA key blob of another curve", resignedSSHCommit(t, dir, ed.Hash, p384Signer, func(p *sshSigParts) { p.publicKey = otherCurve }), ""},
		{"an ed25519 key of small order", resignedSSHCommit(t, dir, ed.Hash, smallOrderSigner(t, ssh.KeyAlgoED25519, smallOrderEd25519Keys(t)["order 1"]), nil), ""},
		{"gpgsig-sha256", testutil.ChangedSignatureCommit(t, dir, ed.Hash, func(_, value string) (string, string) { return "gpgsig-sha256", value }), ""},
	}
	compare := func(name string, hashes []string) {
		keys, _, err := readSignerKeys(dir, hashes, map[string]bool{})
		gitKeys, gitErr := git.GetCommitSignerKeys(dir, hashes)
		if err != nil || gitErr != nil {
			t.Fatalf("%s: readSignerKeys() error = %v, GetCommitSignerKeys() error = %v", name, err, gitErr)
		}
		withKey := 0
		for _, h := range hashes {
			if want := NormalizeSignerKey(gitKeys[h]); keys[h] != want {
				t.Errorf("%s: key of %s = %q, git %q", name, h, keys[h], want)
			}
			if gitKeys[h] != "" {
				withKey++
			}
		}
		if len(keys) != withKey {
			t.Errorf("%s: keys = %v, want the %d keys of git", name, keys, withKey)
		}
	}
	all := make([]string, 0, len(rows))
	for _, row := range rows {
		status, _ := git.ExecGit(dir, []string{"log", "--no-walk", "--format=%G? %GK", row.hash})
		t.Logf("%s: git %s", row.name, strings.TrimSpace(status.Stdout))
		compare(row.name, []string{row.hash[:12]})
		if keys, _, _ := readSignerKeys(dir, []string{row.hash[:12]}, map[string]bool{}); row.want != "" && keys[row.hash[:12]] != row.want {
			t.Errorf("%s: key = %q, want %q", row.name, keys[row.hash[:12]], row.want)
		}
		all = append(all, row.hash[:12])
	}
	compare("all rows", all)
}

// TestSignerKeys_sshInASHA256Repository: in a SHA-256 repository, a good SSH commit under gpgsig-sha256 has its key with no setup, an SSH armor under gpgsig has none, and with an empty allowed signers file each one has the key that git gives.
func TestSignerKeys_sshInASHA256Repository(t *testing.T) {
	setupTestCache(t)
	dir := t.TempDir()
	if _, err := git.ExecGit(dir, []string{"init", "-q", "--object-format=sha256"}); err != nil {
		t.Skipf("no SHA-256 repository: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.email", "signer@example.com"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "signed")
	otherName := testutil.ChangedSignatureCommit(t, dir, good.Hash, func(_, value string) (string, string) { return "gpgsig", value })
	hashes := []string{good.Hash, otherName}
	keys, _, err := readSignerKeys(dir, hashes, map[string]bool{})
	if err != nil || len(keys) != 1 || keys[good.Hash] != good.Fingerprint {
		t.Errorf("readSignerKeys() with no setup = %v, %v, want only the key %s of the good commit", keys, err, good.Fingerprint)
	}
	allowed := filepath.Join(t.TempDir(), "allowed")
	if err := os.WriteFile(allowed, nil, 0o600); err != nil {
		t.Fatalf("write the allowed signers: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "gpg.ssh.allowedSignersFile", allowed}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	keys, _, err = readSignerKeys(dir, hashes, map[string]bool{})
	gitKeys, gitErr := git.GetCommitSignerKeys(dir, hashes)
	if err != nil || gitErr != nil || len(keys) != 1 || gitKeys[good.Hash] != good.Fingerprint || gitKeys[otherName] != "" {
		t.Errorf("readSignerKeys() = %v, %v, GetCommitSignerKeys() = %v, %v, want the key %s of the good commit from each", keys, err, gitKeys, gitErr, good.Fingerprint)
	}
	for _, h := range hashes {
		if keys[h] != NormalizeSignerKey(gitKeys[h]) {
			t.Errorf("key of %s = %q, git %q", h, keys[h], gitKeys[h])
		}
	}
}
