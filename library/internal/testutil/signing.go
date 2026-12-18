// signing.go - GPG signing fixtures: a key in a GPG home of the test and a commit with a copied signature
package testutil

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

const gpgKeyParams = `%no-protection
Key-Type: eddsa
Key-Curve: ed25519
Key-Usage: sign
Name-Real: Signer
Name-Email: signer@example.com
Expire-Date: 0
%commit
`

// GPGSigner makes a GPG key with no passphrase in a new GPG home of the process, sets the repository at dir to sign with it, and returns its long key id; it skips with no gpg.
func GPGSigner(t *testing.T, dir string) string {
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
		_ = exec.Command("gpgconf", "--homedir", home, "--kill", "gpg-agent").Run() // no agent is not an error
		_ = os.RemoveAll(home)
	})
	t.Setenv("GNUPGHOME", home)
	gen := exec.Command("gpg", "--homedir", home, "--batch", "--gen-key")
	gen.Stdin = strings.NewReader(gpgKeyParams)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("gpg --gen-key: %v\n%s", err, out)
	}
	out, err := exec.Command("gpg", "--homedir", home, "--with-colons", "--list-keys").Output()
	if err != nil {
		t.Fatalf("gpg --list-keys: %v", err)
	}
	keyID := ""
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Split(line, ":"); len(fields) > 4 && fields[0] == "pub" {
			keyID = fields[4]
		}
	}
	if keyID == "" {
		t.Fatalf("no key in the GPG home:\n%s", out)
	}
	for _, pair := range [][2]string{{"gpg.format", "openpgp"}, {"user.signingkey", keyID}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return keyID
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
