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
