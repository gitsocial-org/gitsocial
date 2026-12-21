// signing.go - GPG and SSH signing fixtures: keys of the test, signed commits, a commit with a copied signature and a commit with a changed signature
package testutil

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp/armor"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// SharedPrefixCommitA and SharedPrefixCommitB are the bodies of two commits of the empty tree whose hashes start with the same 12 characters.
const (
	SharedPrefixCommitA = "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor A <a@example.test> 1700000000 +0000\ncommitter A <a@example.test> 1700000000 +0000\n\nm 068a81f3ce50\n"
	SharedPrefixCommitB = "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor A <a@example.test> 1700000000 +0000\ncommitter A <a@example.test> 1700000000 +0000\n\nm 66b77b67eaef\n"
)

// GPGKeyOptions are the parameters of a fixture key; the zero value is a primary key that signs.
type GPGKeyOptions struct {
	Name        string // the name of the user id, with the email <name>@example.com; empty is Signer
	Subkey      bool   // a subkey signs, and the primary key only certifies
	ExpireLater bool   // the key signs at a faked time 10 days ago and expires 2 days after it
	Revoke      bool   // the key is revoked after it signs
}

// GPGCommit is a commit that a fixture key signed.
type GPGCommit struct {
	Hash        string
	Fingerprint string // of the key that made the signature, a subkey for GPGKeyOptions.Subkey
	Block       string // the armored public key, with its revocation for GPGKeyOptions.Revoke
}

// GPGHome makes a GPG home of the test, sets GNUPGHOME to it and returns it; it skips with no gpg.
func GPGHome(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("no gpg")
	}
	// The socket of the agent has a path limit of about 104 characters, so the home is not under t.TempDir.
	home, err := os.MkdirTemp("/tmp", "g")
	if err != nil {
		t.Fatalf("make the GPG home: %v", err)
	}
	t.Cleanup(func() {
		_ = exec.Command("gpgconf", "--homedir", home, "--kill", "all").Run() // no agent is not an error
		_ = os.RemoveAll(home)
	})
	t.Setenv("GNUPGHOME", home)
	return home
}

// GPGSigner makes a GPG key with no passphrase in a new GPG home of the process, sets the repository at dir to sign with it, and returns its long key id; it skips with no gpg.
func GPGSigner(t *testing.T, dir string) string {
	t.Helper()
	fingerprint := gpgGenKey(t, GPGHome(t), GPGKeyOptions{}, "")
	keyID := fingerprint[len(fingerprint)-16:]
	for _, pair := range [][2]string{{"gpg.format", "openpgp"}, {"user.signingkey", keyID}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return keyID
}

// GPGSignedCommit makes a key with the options in the GPG home, writes a commit of the empty tree with the message as it is in the repository at dir, signed by the key, and then revokes the key when the options say so.
func GPGSignedCommit(t *testing.T, home, dir, message string, opts GPGKeyOptions) GPGCommit {
	t.Helper()
	program, past := "gpg", ""
	if opts.ExpireLater {
		past = fmt.Sprint(time.Now().Add(-10 * 24 * time.Hour).Unix())
		program = filepath.Join(home, "gpg-past.sh")
		script := fmt.Sprintf("#!/bin/sh\nexec gpg --faked-system-time %s \"$@\"\n", past)
		if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
			t.Fatalf("write the gpg program: %v", err)
		}
	}
	primary := gpgGenKey(t, home, opts, past)
	messageFile := filepath.Join(t.TempDir(), "message")
	if err := os.WriteFile(messageFile, []byte(message), 0o600); err != nil {
		t.Fatalf("write the message: %v", err)
	}
	args := []string{"-c", "gpg.format=openpgp", "-c", "user.signingkey=" + primary, "-c", "gpg.program=" + program, "commit-tree", git.EmptyTreeHash, "-S", "-F", messageFile}
	signed, err := git.ExecGit(dir, args)
	if err != nil {
		t.Fatalf("signed commit-tree: %v", err)
	}
	commit := GPGCommit{Hash: strings.TrimSpace(signed.Stdout), Fingerprint: gpgSigningKey(t, home, primary)}
	if opts.Revoke {
		gpgRevoke(t, home, primary)
	}
	block, err := exec.Command("gpg", "--homedir", home, "--armor", "--export", primary).Output()
	if err != nil {
		t.Fatalf("gpg --export: %v", err)
	}
	commit.Block = string(block)
	return commit
}

// gpgGenKey makes a key with no passphrase in the home, at the faked time past when it is not empty, and returns the fingerprint of its primary key.
func gpgGenKey(t *testing.T, home string, opts GPGKeyOptions, past string) string {
	t.Helper()
	name, usage, expire := opts.Name, "Key-Usage: sign\n", "0"
	if name == "" {
		name = "Signer"
	}
	if opts.Subkey {
		usage = "Key-Usage: cert\nSubkey-Type: eddsa\nSubkey-Curve: ed25519\nSubkey-Usage: sign\n"
	}
	if opts.ExpireLater {
		expire = "2d"
	}
	params := fmt.Sprintf("%%no-protection\nKey-Type: eddsa\nKey-Curve: ed25519\n%sName-Real: %s\nName-Email: %s@example.com\nExpire-Date: %s\n%%commit\n", usage, name, strings.ToLower(name), expire)
	args := []string{"--homedir", home, "--batch", "--status-fd", "1"}
	if past != "" {
		args = append(args, "--faked-system-time", past)
	}
	gen := exec.Command("gpg", append(args, "--gen-key")...)
	gen.Stdin = strings.NewReader(params)
	out, err := gen.Output()
	if err != nil {
		t.Fatalf("gpg --gen-key: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) == 4 && fields[1] == "KEY_CREATED" {
			return fields[3]
		}
	}
	t.Fatalf("gpg --gen-key gave no key:\n%s", out)
	return ""
}

// gpgSigningKey returns the fingerprint of the key of the primary key that can sign: the primary key or its subkey.
func gpgSigningKey(t *testing.T, home, primary string) string {
	t.Helper()
	out, err := exec.Command("gpg", "--homedir", home, "--with-colons", "--list-keys", primary).Output()
	if err != nil {
		t.Fatalf("gpg --list-keys: %v", err)
	}
	signs := false
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, ":")
		switch {
		case len(fields) > 11 && (fields[0] == "pub" || fields[0] == "sub"):
			signs = strings.Contains(fields[11], "s")
		case len(fields) > 9 && fields[0] == "fpr" && signs:
			return fields[9]
		}
	}
	t.Fatalf("no key that signs:\n%s", out)
	return ""
}

// gpgRevoke imports the revocation certificate that gpg made with the key.
func gpgRevoke(t *testing.T, home, primary string) {
	t.Helper()
	cert, err := os.ReadFile(filepath.Join(home, "openpgp-revocs.d", primary+".rev"))
	if err != nil {
		t.Fatalf("read the revocation certificate: %v", err)
	}
	// gpg writes the certificate with a colon before its armor line, so that an import by mistake does not revoke the key.
	imp := exec.Command("gpg", "--homedir", home, "--batch", "--import")
	imp.Stdin = strings.NewReader(strings.Replace(string(cert), ":-----BEGIN", "-----BEGIN", 1))
	if out, err := imp.CombinedOutput(); err != nil {
		t.Fatalf("import the revocation: %v\n%s", err, out)
	}
}

// CopiedSignatureCommit writes a commit with the headers and the signature of the commit source and another message, and returns its full hash.
func CopiedSignatureCommit(t *testing.T, dir, source string) string {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", source})
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, _, ok := strings.Cut(raw.Stdout, "\n\n")
	if !ok || !strings.Contains(headers, "\ngpgsig ") {
		t.Fatalf("commit %s has no signature header:\n%s", source, raw.Stdout)
	}
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(headers + "\n\ncopied message\n")
	out, err := write.Output()
	if err != nil {
		t.Fatalf("write the copied commit: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// ChangedCRCCommit writes a commit with the headers and the signature of the commit source, another checksum line in the armor of the signature and another message, and returns its full hash.
func ChangedCRCCommit(t *testing.T, dir, source string) string {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", source})
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, _, _ := strings.Cut(raw.Stdout, "\n\n")
	lines := strings.Split(headers, "\n")
	changed := false
	for i, line := range lines {
		if crc, ok := strings.CutPrefix(line, " ="); ok && len(crc) == 4 {
			lines[i] = " =AAAA"
			if crc == "AAAA" {
				lines[i] = " =BBBB"
			}
			changed = true
		}
	}
	if !changed {
		t.Fatalf("commit %s has no armor checksum line:\n%s", source, headers)
	}
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n\nchanged checksum\n")
	out, err := write.Output()
	if err != nil {
		t.Fatalf("write the commit with a changed checksum: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// The fields of a signature packet that ChangedPacketCommit can change, as offsets in the body of the packet.
const (
	SignatureTypeField      = 1
	PublicKeyAlgorithmField = 2
)

// ChangedPacketCommit writes a commit with the headers of the commit source, its signature packet with the value at the field and an armor with a correct checksum, and another message, and returns its full hash.
func ChangedPacketCommit(t *testing.T, dir, source string, field int, value byte) string {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", source})
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, _, _ := strings.Cut(raw.Stdout, "\n\n")
	var kept, signature []string
	for _, line := range strings.Split(headers, "\n") {
		switch {
		case strings.HasPrefix(line, "gpgsig "):
			signature = append(signature, strings.TrimPrefix(line, "gpgsig "))
		case len(signature) > 0 && strings.HasPrefix(line, " "):
			signature = append(signature, strings.TrimPrefix(line, " "))
		default:
			kept = append(kept, line)
		}
	}
	block, err := armor.Decode(strings.NewReader(strings.Join(signature, "\n") + "\n"))
	if err != nil {
		t.Fatalf("read the armor of commit %s: %v", source, err)
	}
	packet, err := io.ReadAll(block.Body)
	if err != nil || len(packet) < 8 {
		t.Fatalf("read the signature packet of commit %s: %v", source, err)
	}
	packet[packetHeaderLength(packet)+field] = value
	var out bytes.Buffer
	w, err := armor.Encode(&out, "PGP SIGNATURE", nil)
	if err != nil {
		t.Fatalf("write the armor: %v", err)
	}
	if _, err := w.Write(packet); err != nil {
		t.Fatalf("write the armor: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("write the armor: %v", err)
	}
	header := "gpgsig " + strings.ReplaceAll(strings.TrimSuffix(out.String(), "\n"), "\n", "\n ")
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(strings.Join(kept, "\n") + "\n" + header + "\n\nchanged packet\n")
	hash, err := write.Output()
	if err != nil {
		t.Fatalf("write the commit with a changed packet: %v", err)
	}
	return strings.TrimSpace(string(hash))
}

// packetHeaderLength returns the length of the header of the first OpenPGP packet: the tag and its length octets, in the new or the old format.
func packetHeaderLength(packet []byte) int {
	if packet[0]&0x40 != 0 {
		switch length := packet[1]; {
		case length < 192:
			return 2
		case length < 224:
			return 3
		default:
			return 6
		}
	}
	return 1 + []int{1, 2, 4, 0}[packet[0]&0x03]
}

// SSHCommit is a commit that git signed with a key of ssh-keygen.
type SSHCommit struct {
	Hash        string
	Fingerprint string // the SHA256 fingerprint that ssh-keygen -lf gives
	KeyFile     string // the private key, with no passphrase
}

// SSHSignedCommit makes a key of the type with ssh-keygen in a temporary directory of the test, and writes a commit of the empty tree of the object format with the message in the repository at dir, signed by git with the key; it skips with no ssh-keygen.
func SSHSignedCommit(t *testing.T, dir, keyType, message string) SSHCommit {
	t.Helper()
	key, fingerprint := sshKeygen(t, keyType, "")
	tree, err := git.ExecGit(dir, []string{"mktree"})
	if err != nil {
		t.Fatalf("write the empty tree: %v", err)
	}
	signed, err := git.ExecGit(dir, []string{"-c", "gpg.format=ssh", "-c", "user.signingkey=" + key, "commit-tree", strings.TrimSpace(tree.Stdout), "-S", "-m", message})
	if err != nil {
		t.Fatalf("ssh signed commit-tree: %v", err)
	}
	return SSHCommit{Hash: strings.TrimSpace(signed.Stdout), Fingerprint: fingerprint, KeyFile: key}
}

// SSHKey makes an ed25519 key with no passphrase with ssh-keygen in a temporary directory of the test, and returns the key file and its SHA256 fingerprint; it skips with no ssh-keygen.
func SSHKey(t *testing.T) (string, string) {
	t.Helper()
	return sshKeygen(t, "ed25519", "")
}

// SSHSignedCommitAs writes a commit of the empty tree of the object format with the message in the repository at dir, signed with the SSH key file, with the author and committer emails at the time, and returns its full hash.
func SSHSignedCommitAs(t *testing.T, dir, keyFile, author, committer, message string, at time.Time) string {
	t.Helper()
	tree, err := git.ExecGit(dir, []string{"mktree"})
	if err != nil {
		t.Fatalf("write the empty tree: %v", err)
	}
	cmd := exec.Command("git", "-C", dir, "-c", "gpg.format=ssh", "-c", "user.signingkey="+keyFile, "commit-tree", strings.TrimSpace(tree.Stdout), "-S", "-m", message)
	date := at.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Signer", "GIT_AUTHOR_EMAIL="+author, "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_NAME=Signer", "GIT_COMMITTER_EMAIL="+committer, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ssh signed commit-tree: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// sshKeygen makes a key of the type with the passphrase with ssh-keygen in a temporary directory of the test, and returns the key file and its SHA256 fingerprint; it skips with no ssh-keygen.
func sshKeygen(t *testing.T, keyType, passphrase string) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", keyType, "-N", passphrase, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 2 {
		t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
	}
	return key, fields[1]
}

// ChangedSignatureCommit writes a commit with the headers and the message of the commit source and the signature header of the name and the value that change gives for its own, and returns its full hash.
func ChangedSignatureCommit(t *testing.T, dir, source string, change func(name, value string) (string, string)) string {
	t.Helper()
	// The message keeps its last newline, so the payload of the new commit is the payload of the source.
	raw, err := exec.Command("git", "-C", dir, "cat-file", "commit", source).Output()
	if err != nil {
		t.Fatalf("read commit %s: %v", source, err)
	}
	headers, message, _ := strings.Cut(string(raw), "\n\n")
	var kept []string
	name, value, inSignature := "", "", false
	for _, line := range strings.Split(headers, "\n") {
		switch {
		case strings.HasPrefix(line, "gpgsig ") || strings.HasPrefix(line, "gpgsig-sha256 "):
			name, value, inSignature = strings.Cut(line, " ")
			value += "\n"
		case inSignature && strings.HasPrefix(line, " "):
			value += strings.TrimPrefix(line, " ") + "\n"
		default:
			inSignature = false
			kept = append(kept, line)
		}
	}
	if name == "" {
		t.Fatalf("commit %s has no signature header:\n%s", source, headers)
	}
	name, value = change(name, value)
	header := name + " " + strings.ReplaceAll(strings.TrimSuffix(value, "\n"), "\n", "\n ")
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(strings.Join(kept, "\n") + "\n" + header + "\n\n" + message)
	hash, err := write.Output()
	if err != nil {
		t.Fatalf("write the commit with a changed signature: %v", err)
	}
	return strings.TrimSpace(string(hash))
}

// SSHSigner makes a key with ssh-keygen in a temporary directory of the test, with the passphrase when it is not empty, sets the repository at dir to sign each commit with it (commit.gpgsign), and returns the SHA256 fingerprint of the key; it skips with no ssh-keygen.
func SSHSigner(t *testing.T, dir, passphrase string) string {
	t.Helper()
	key, fingerprint := sshKeygen(t, "ed25519", passphrase)
	for _, pair := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", key}, {"commit.gpgsign", "true"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return fingerprint
}
