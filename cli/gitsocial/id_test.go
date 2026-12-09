// id_test.go - Tests for the exit code of id verify
package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestIDVerify_errorKeyHasExitCode1 checks that a result of id verify with an error key, a commit that git cannot read and a commit with no signature, is exit code 1, as text and with --json.
func TestIDVerify_errorKeyHasExitCode1(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	head := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	for _, commit := range []string{"0123456789abcdef0123456789abcdef01234567", head} {
		stdout, _, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", commit)
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("id verify %s --json: no JSON document: %v\n%s", commit, err, stdout)
		}
		if _, hasError := doc["error"]; !hasError || code != 1 {
			t.Errorf("id verify %s --json = exit %d with %v, want exit 1 with an error key", commit, code, doc)
		}
		if _, _, code := runInProcess(t, dir, cacheDir, "id", "verify", commit); code != 1 {
			t.Errorf("id verify %s = exit %d, want 1", commit, code)
		}
	}
}

// TestIDVerify_bindingErrorHasExitCode1 checks that a signed commit with no author email, which VerifyBinding refuses, is exit code 1 with the error, as text and with --json.
func TestIDVerify_bindingErrorHasExitCode1(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	dir := initCLITestRepo(t)
	keys := t.TempDir()
	key := filepath.Join(keys, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(keys, "allowed")
	if err := os.WriteFile(allowed, []byte("cli-test@test.com "+string(pub)), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "config", "gpg.format", "ssh")
	runGit(t, dir, "config", "user.signingkey", key)
	runGit(t, dir, "config", "gpg.ssh.allowedSignersFile", allowed)
	runGit(t, dir, "commit", "-q", "--allow-empty", "-S", "--author=Signer <>", "-m", "signed")
	head := gitOutput(t, dir, "rev-parse", "HEAD")
	cacheDir := t.TempDir()
	stdout, _, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", head)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if doc["signer_key"] == "" || doc["error"] == nil || code != 1 {
		t.Errorf("id verify --json = exit %d with %v, want exit 1 with the signer key and an error", code, doc)
	}
	if stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", head); code != 1 || !strings.HasPrefix(stdout, "Unverified: ") {
		t.Errorf("id verify = exit %d with %q, want exit 1 with Unverified and the error", code, stdout)
	}
}
