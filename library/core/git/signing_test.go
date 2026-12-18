// signing_test.go - Tests for signer-key extraction from signed commits
package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// setupSSHSigningRepo builds a repo configured to sign with a throwaway SSH key
// and to trust that key when verifying. Returns the repo dir and the key's
// SHA256 fingerprint.
func setupSSHSigningRepo(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not available")
	}
	base := t.TempDir()
	keyPath := filepath.Join(base, "signing_key")
	out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", "signer@example.com", "-q", "-f", keyPath).CombinedOutput()
	if err != nil {
		t.Skipf("ssh-keygen failed: %v: %s", err, out)
	}
	fingerprint, err := exec.Command("ssh-keygen", "-lf", keyPath+".pub").Output()
	if err != nil {
		t.Fatalf("ssh-keygen -lf: %v", err)
	}
	fields := strings.Fields(string(fingerprint))
	if len(fields) < 2 {
		t.Fatalf("unexpected ssh-keygen -lf output: %q", fingerprint)
	}

	pub, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatalf("read public key: %v", err)
	}
	allowed := filepath.Join(base, "allowed_signers")
	entry := "signer@example.com namespaces=\"git\" " + strings.TrimSpace(string(pub)) + "\n"
	if err := os.WriteFile(allowed, []byte(entry), 0600); err != nil {
		t.Fatalf("write allowed_signers: %v", err)
	}

	dir := filepath.Join(base, "repo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	if err := Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, cfg := range [][]string{
		{"config", "user.email", "signer@example.com"},
		{"config", "user.name", "Signer"},
		{"config", "gpg.format", "ssh"},
		{"config", "user.signingkey", keyPath + ".pub"},
		{"config", "gpg.ssh.allowedSignersFile", allowed},
	} {
		if _, err := ExecGit(dir, cfg); err != nil {
			t.Fatalf("git %v: %v", cfg, err)
		}
	}
	return dir, fields[1]
}

// signedCommit writes a signed empty-tree commit and returns its full hash.
func signedCommit(t *testing.T, dir, message, parent string) string {
	t.Helper()
	args := []string{"commit-tree", emptyTree, "-m", message, "-S"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	hash, err := execGitSimple(dir, args)
	if err != nil {
		t.Fatalf("signed commit-tree: %v", err)
	}
	return strings.TrimSpace(hash)
}

func TestGetCommitSignerKeys_sshSignedCommits(t *testing.T) {
	dir, fingerprint := setupSSHSigningRepo(t)

	hash := signedCommit(t, dir, "signed root", "")
	if len(hash) < 40 {
		t.Fatalf("signed commit = %q, want a full object id", hash)
	}

	child := signedCommit(t, dir, "signed child", hash)
	parents, err := ExecGit(dir, []string{"log", "-1", "--format=%P", child})
	if err != nil {
		t.Fatalf("read parents: %v", err)
	}
	if strings.TrimSpace(parents.Stdout) != hash {
		t.Errorf("child parent = %q, want %q", strings.TrimSpace(parents.Stdout), hash)
	}

	keys, err := GetCommitSignerKeys(dir, []string{hash, child})
	if err != nil {
		t.Fatalf("GetCommitSignerKeys() error = %v", err)
	}
	if keys[hash] != fingerprint || keys[child] != fingerprint {
		t.Errorf("GetCommitSignerKeys() = %v, want both hashes at %q", keys, fingerprint)
	}
	if keys[hash[:12]] != fingerprint {
		t.Errorf("GetCommitSignerKeys() should also key on the 12-char abbreviation, got %v", keys)
	}
}

func TestGetCommitSignerKeys_unsigned(t *testing.T) {
	dir := initTestRepo(t)
	commits, err := GetCommits(dir, &GetCommitsOptions{Branch: "main"})
	if err != nil || len(commits) == 0 {
		t.Fatalf("GetCommits() = %d commits, err = %v", len(commits), err)
	}

	keys, err := GetCommitSignerKeys(dir, []string{commits[0].Hash})
	if err != nil {
		t.Fatalf("GetCommitSignerKeys() error = %v", err)
	}
	if len(keys) != 0 {
		t.Errorf("GetCommitSignerKeys() = %v, want no entries for unsigned commits", keys)
	}
}

func TestGetCommitSignerKeys_empty(t *testing.T) {
	dir := initTestRepo(t)
	keys, err := GetCommitSignerKeys(dir, nil)
	if err != nil {
		t.Fatalf("GetCommitSignerKeys(nil) error = %v", err)
	}
	if keys != nil {
		t.Errorf("GetCommitSignerKeys(nil) = %v, want nil", keys)
	}
}

// TestGetCommitSignerKeys_onlyAGoodSignature: a fake git renders the format of the call for each result letter, and only G, U and Y give a key.
func TestGetCommitSignerKeys_onlyAGoodSignature(t *testing.T) {
	letters := []string{"G", "U", "Y", "B", "E", "X", "R", "N"}
	hashOf := func(letter string) string { return strings.Repeat(strings.ToLower(letter), 40) }
	restore := SetExecutor(func(_ context.Context, _ string, args []string) (*ExecResult, error) {
		format := ""
		for _, arg := range args {
			if value, ok := strings.CutPrefix(arg, "--format="); ok {
				format = value
			}
		}
		var lines []string
		for _, letter := range letters {
			if slices.Contains(args, hashOf(letter)) {
				lines = append(lines, strings.NewReplacer("%H", hashOf(letter), "%G?", letter, "%GK", "KEY"+letter).Replace(format))
			}
		}
		return &ExecResult{Stdout: strings.Join(lines, "\n")}, nil
	})
	defer restore()
	hashes := make([]string, 0, len(letters))
	for _, letter := range letters {
		hashes = append(hashes, hashOf(letter))
	}
	keys, err := GetCommitSignerKeys("/repo", hashes)
	if err != nil {
		t.Fatalf("GetCommitSignerKeys() error = %v", err)
	}
	for _, letter := range letters {
		want := ""
		if letter == "G" || letter == "U" || letter == "Y" {
			want = "KEY" + letter
		}
		if hash := hashOf(letter); keys[hash] != want || keys[hash[:12]] != want {
			t.Errorf("result %s: key = %q, prefix key = %q, want %q", letter, keys[hash], keys[hash[:12]], want)
		}
	}
}
