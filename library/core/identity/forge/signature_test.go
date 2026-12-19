// signature_test.go - Tests of the check of a GPG signature against a key block, compared with git
package forge_test

import (
	"bytes"
	"crypto"
	"encoding/hex"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signingRepo returns a new repository with a user.
func signingRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "signer@example.com"}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return dir
}

// copiedBlockCommit writes a child of the commit source with the same message and the signature header of source, and returns its hash.
func copiedBlockCommit(t *testing.T, dir, source string) string {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", source})
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, message, _ := strings.Cut(raw.Stdout, "\n\n")
	start := strings.Index(headers, "\ngpgsig ")
	if start < 0 {
		t.Fatalf("commit %s has no signature header", source)
	}
	child, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-p", source, "-m", message})
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	childRaw, err := git.ExecGit(dir, []string{"cat-file", "commit", strings.TrimSpace(child.Stdout)})
	if err != nil {
		t.Fatalf("read the child: %v", err)
	}
	childHeaders, childMessage, _ := strings.Cut(childRaw.Stdout, "\n\n")
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(childHeaders + headers[start:] + "\n\n" + childMessage + "\n")
	out, err := write.Output()
	if err != nil {
		t.Fatalf("write the copied commit: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// gitCheck returns the result letter and the fingerprint of the check of git for the commit, with only the key block in a new GPG home.
func gitCheck(t *testing.T, dir, hash, block string) (string, string) {
	t.Helper()
	home := testutil.GPGHome(t)
	imp := exec.Command("gpg", "--homedir", home, "--batch", "--import")
	imp.Stdin = strings.NewReader(block)
	if out, err := imp.CombinedOutput(); err != nil {
		t.Fatalf("gpg --import: %v\n%s", err, out)
	}
	result, err := git.ExecGit(dir, []string{"log", "-1", "--format=%G?:%GF", hash})
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	letter, fingerprint, _ := strings.Cut(strings.TrimSpace(result.Stdout), ":")
	return letter, fingerprint
}

// TestVerifySignature_equalsGit: for each row, the check gives a fingerprint when git with the key block in its keyring gives a good signature, and else no fingerprint; the fingerprint is that of git.
func TestVerifySignature_equalsGit(t *testing.T) {
	home := testutil.GPGHome(t)
	dir := signingRepo(t)
	ada := testutil.GPGSignedCommit(t, home, dir, "good\n", testutil.GPGKeyOptions{Name: "Ada"})
	bob := testutil.GPGSignedCommit(t, home, dir, "another person\n", testutil.GPGKeyOptions{Name: "Bob"})
	sub := testutil.GPGSignedCommit(t, home, dir, "subkey\n", testutil.GPGKeyOptions{Name: "Sub", Subkey: true})
	expired := testutil.GPGSignedCommit(t, home, dir, "expired later\n", testutil.GPGKeyOptions{Name: "Exp", ExpireLater: true})
	revoked := testutil.GPGSignedCommit(t, home, dir, "revoked\n", testutil.GPGKeyOptions{Name: "Rev", Revoke: true})
	newlines := testutil.GPGSignedCommit(t, home, dir, "two newlines\n\n", testutil.GPGKeyOptions{Name: "Nl"})
	rows := []struct {
		name, hash, block, fingerprint string
	}{
		{"good", ada.Hash, ada.Block, ada.Fingerprint},
		{"a copied block", copiedBlockCommit(t, dir, ada.Hash), ada.Block, ""},
		{"a changed message", testutil.CopiedSignatureCommit(t, dir, ada.Hash), ada.Block, ""},
		{"a key of another person", bob.Hash, ada.Block, ""},
		{"a subkey", sub.Hash, sub.Block, sub.Fingerprint},
		{"a key that expired later", expired.Hash, expired.Block, expired.Fingerprint},
		{"a revoked key", revoked.Hash, revoked.Block, ""},
		{"a message that ends with two newlines", newlines.Hash, newlines.Block, newlines.Fingerprint},
	}
	hashes := make([]string, 0, len(rows))
	for _, row := range rows {
		hashes = append(hashes, row.hash)
	}
	raws, err := git.ReadRawCommits(dir, hashes)
	if err != nil || len(raws) != len(rows) {
		t.Fatalf("ReadRawCommits() = %d commits, %v, want %d", len(raws), err, len(rows))
	}
	for i, row := range rows {
		got, err := forge.VerifySignature(row.block, raws[i].Payload, raws[i].Signature)
		letter, gitFingerprint := gitCheck(t, dir, row.hash, row.block)
		t.Logf("%s: git = %s %s, check = %q, %v", row.name, letter, gitFingerprint, got, err)
		want := ""
		if letter == "G" || letter == "U" || letter == "Y" {
			want = gitFingerprint
		}
		if want != row.fingerprint {
			t.Errorf("%s: git = %s %s, want the fixture key %q", row.name, letter, gitFingerprint, row.fingerprint)
		}
		if (err == nil) != (want != "") || got != want {
			t.Errorf("%s: VerifySignature() = %q, %v, git = %s %s", row.name, got, err, letter, gitFingerprint)
		}
		if keyID, err := forge.SignatureKeyID(raws[i].Signature); row.fingerprint != "" && (err != nil || !strings.HasSuffix(row.fingerprint, keyID)) {
			t.Errorf("%s: SignatureKeyID() = %q, %v, want the end of %s", row.name, keyID, err, row.fingerprint)
		}
	}
}

// armored returns the body in an armor block of the type.
func armored(t *testing.T, kind string, body []byte) string {
	t.Helper()
	var out bytes.Buffer
	w, err := armor.Encode(&out, kind, nil)
	if err != nil {
		t.Fatalf("armor: %v", err)
	}
	if _, err := w.Write(body); err != nil {
		t.Fatalf("armor write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("armor close: %v", err)
	}
	return out.String()
}

// TestSignatureKeyID_refusesAnotherBlock: a signature of another armor type, a text with no armor, a block of two signature packets and a signature whose unhashed issuer key id is not the end of its issuer fingerprint give no key id and no check.
func TestSignatureKeyID_refusesAnotherBlock(t *testing.T) {
	home := testutil.GPGHome(t)
	dir := signingRepo(t)
	signed := testutil.GPGSignedCommit(t, home, dir, "signed\n", testutil.GPGKeyOptions{})
	raws, err := git.ReadRawCommits(dir, []string{signed.Hash})
	if err != nil || len(raws) != 1 {
		t.Fatalf("ReadRawCommits() = %v, %v", raws, err)
	}
	block, err := armor.Decode(strings.NewReader(raws[0].Signature))
	if err != nil {
		t.Fatalf("decode the signature: %v", err)
	}
	body, _ := io.ReadAll(block.Body)
	keyID, err := hex.DecodeString(signed.Fingerprint[len(signed.Fingerprint)-16:])
	if err != nil {
		t.Fatalf("decode the key id: %v", err)
	}
	at := bytes.LastIndex(body, keyID)
	if at < 0 || at == bytes.Index(body, keyID) {
		t.Fatalf("the signature has no issuer key id apart from its fingerprint")
	}
	otherIssuer := slices.Clone(body)
	otherIssuer[at] ^= 0xff
	for name, signature := range map[string]string{
		"another armor type":       strings.ReplaceAll(raws[0].Signature, "PGP SIGNATURE", "PGP MESSAGE"),
		"no armor":                 "not a signature",
		"two packets":              armored(t, openpgp.SignatureType, append(body, body...)),
		"an issuer of another key": armored(t, openpgp.SignatureType, otherIssuer),
	} {
		if keyID, err := forge.SignatureKeyID(signature); err == nil {
			t.Errorf("%s: SignatureKeyID() = %q, want an error", name, keyID)
		}
		if fingerprint, err := forge.VerifySignature(signed.Block, raws[0].Payload, signature); err == nil {
			t.Errorf("%s: VerifySignature() = %q, want an error", name, fingerprint)
		}
	}
}

// TestVerifySignature_oneKeyAndItsType: a block with two keys of the key id of the signature, and a signature that is not of a binary or a text, give no fingerprint; the same key in a block with one copy gives its fingerprint.
func TestVerifySignature_oneKeyAndItsType(t *testing.T) {
	config := &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA}
	entity, err := openpgp.NewEntity("Ada", "", "ada@example.com", config)
	if err != nil {
		t.Fatalf("NewEntity: %v", err)
	}
	if err := entity.AddSigningSubkey(config); err != nil {
		t.Fatalf("AddSigningSubkey: %v", err)
	}
	payload := []byte("tree x\n\nsigned\n")
	var body bytes.Buffer
	if err := openpgp.DetachSign(&body, entity, bytes.NewReader(payload), nil); err != nil {
		t.Fatalf("DetachSign: %v", err)
	}
	signing := entity.Subkeys[len(entity.Subkeys)-1]
	block := func(subkeys ...openpgp.Subkey) string {
		copied := *entity
		copied.Subkeys = subkeys
		var raw bytes.Buffer
		if err := copied.Serialize(&raw); err != nil {
			t.Fatalf("serialize the key: %v", err)
		}
		return armored(t, openpgp.PublicKeyType, raw.Bytes())
	}
	signature := armored(t, openpgp.SignatureType, body.Bytes())
	want := strings.ToUpper(hex.EncodeToString(signing.PublicKey.Fingerprint))
	if got, err := forge.VerifySignature(block(signing), payload, signature); err != nil || got != want {
		t.Fatalf("one key: VerifySignature() = %q, %v, want %s", got, err, want)
	}
	if got, err := forge.VerifySignature(block(signing, signing), payload, signature); err == nil {
		t.Errorf("two keys of one key id: VerifySignature() = %q, want an error", got)
	}
	key := entity.PrivateKey
	other := &packet.Signature{Version: key.Version, SigType: packet.SigTypeDirectSignature, PubKeyAlgo: key.PubKeyAlgo, Hash: crypto.SHA256, CreationTime: time.Now(), IssuerKeyId: &key.KeyId, IssuerFingerprint: key.Fingerprint}
	h, err := other.PrepareSign(nil)
	if err != nil {
		t.Fatalf("PrepareSign: %v", err)
	}
	h.Write(payload)
	if err := other.Sign(h, key, nil); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	var otherBody bytes.Buffer
	if err := other.Serialize(&otherBody); err != nil {
		t.Fatalf("serialize the signature: %v", err)
	}
	if got, err := forge.VerifySignature(block(signing), payload, armored(t, openpgp.SignatureType, otherBody.Bytes())); err == nil {
		t.Errorf("a signature of another type: VerifySignature() = %q, want an error", got)
	}
}
