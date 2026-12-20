// commit_tree_sign_test.go - Tests of a signed tree commit, with the signing fixtures of testutil
package git_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signingRepo makes a repository with an author and the SSH key of the passphrase for each commit, and returns it with the fingerprint of the key.
func signingRepo(t *testing.T, passphrase string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "ann@example.test"}, {"user.name", "Ann"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return dir, testutil.SSHSigner(t, dir, passphrase)
}

// signatureHeader reports whether the commit object has a signature header.
func signatureHeader(t *testing.T, dir, hash string) bool {
	t.Helper()
	raw, err := git.ExecGit(dir, []string{"cat-file", "commit", hash})
	if err != nil {
		t.Fatalf("cat-file %s: %v", hash, err)
	}
	headers, _, _ := strings.Cut(raw.Stdout, "\n\n")
	return strings.Contains(headers, "\ngpgsig")
}

// TestCommitTree_signs: Signed gives a commit with a signature that the signer key reader finds good, with the key of the git config.
func TestCommitTree_signs(t *testing.T) {
	dir, fingerprint := signingRepo(t, "")
	hash, err := git.CommitTree(dir, git.TreeCommit{Tree: git.EmptyTreeHash, Message: "signed", Signing: git.Signed})
	if err != nil {
		t.Fatalf("CommitTree(Signed) error = %v", err)
	}
	key, _, err := identity.SignerKeyNow(dir, "", hash)
	if err != nil || key != fingerprint {
		t.Errorf("signer key = %q, %v, want %q", key, err, fingerprint)
	}
}

// TestCommitTree_noSignature: Unsigned gives a commit with no signature header, also with commit.gpgsign=true.
func TestCommitTree_noSignature(t *testing.T) {
	dir, _ := signingRepo(t, "")
	hash, err := git.CommitTree(dir, git.TreeCommit{Tree: git.EmptyTreeHash, Message: "unsigned", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CommitTree(Unsigned) error = %v", err)
	}
	if signatureHeader(t, dir, hash) {
		t.Errorf("commit %s has a signature header, want none", hash)
	}
}

// TestCommitTree_lockedKey: a key with a passphrase and no agent gives ErrSign with the hint, at once and with no commit.
func TestCommitTree_lockedKey(t *testing.T) {
	dir, _ := signingRepo(t, "a passphrase")
	start := time.Now()
	hash, err := git.CommitTree(dir, git.TreeCommit{Tree: git.EmptyTreeHash, Message: "locked", Signing: git.Signed})
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("CommitTree took %v, want no wait", elapsed)
	}
	if !errors.Is(err, git.ErrSign) || hash != "" {
		t.Fatalf("CommitTree() = %q, %v, want ErrSign and no hash", hash, err)
	}
	if !strings.Contains(err.Error(), "unlock the key with ssh-add, or run git config commit.gpgsign false") {
		t.Errorf("error = %q, want the hint", err)
	}
	objects, err := git.ExecGit(dir, []string{"count-objects"})
	if err != nil || !strings.HasPrefix(objects.Stdout, "0 objects") {
		t.Errorf("count-objects = %v, %v, want no object", objects, err)
	}
}

// TestCreateCommitOnBranch_lockedKeyMovesNoBranch: a signed commit on a branch with a locked key gives ErrSign, and the branch stays at its tip.
func TestCreateCommitOnBranch_lockedKeyMovesNoBranch(t *testing.T) {
	dir, _ := signingRepo(t, "a passphrase")
	tip, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "first", Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch(Unsigned) error = %v", err)
	}
	hash, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "second", Signing: git.Signed})
	if !errors.Is(err, git.ErrSign) || hash != "" {
		t.Fatalf("CreateCommitOnBranch(Signed) = %q, %v, want ErrSign and no hash", hash, err)
	}
	if now, err := git.ReadRef(dir, "refs/heads/gitmsg/social"); err != nil || now != tip {
		t.Errorf("branch tip = %q, %v, want %q", now, err, tip)
	}
}

// TestCommitIndex_lockedKey: the commit of the index with commit.gpgsign and a locked key gives ErrSign with the hint of CommitTree, and HEAD does not move.
func TestCommitIndex_lockedKey(t *testing.T) {
	dir, _ := signingRepo(t, "a passphrase")
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := git.StageFiles(dir, []string{"file"}); err != nil {
		t.Fatal(err)
	}
	_, err := git.CommitIndex(dir, "locked")
	if !errors.Is(err, git.ErrSign) || !strings.Contains(err.Error(), "unlock the key with ssh-add, or run git config commit.gpgsign false") {
		t.Errorf("CommitIndex() error = %v, want ErrSign with the hint", err)
	}
	if _, err := git.ExecGit(dir, []string{"rev-parse", "--verify", "-q", "HEAD"}); err == nil {
		t.Error("HEAD exists after a commit that was not signed")
	}
}
