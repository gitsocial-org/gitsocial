// id_test.go - Tests for the exit code of id verify
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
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
	if doc["signer_key"] == "" || doc["signer_format"] != "ssh" || doc["error"] == nil || code != 1 {
		t.Errorf("id verify --json = exit %d with %v, want exit 1 with the ssh signer key and an error", code, doc)
	}
	if stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", head); code != 1 || !strings.HasPrefix(stdout, "Unverified: ") {
		t.Errorf("id verify = exit %d with %q, want exit 1 with Unverified and the error", code, stdout)
	}
}

// TestIDVerify_sshWithNoSetup checks that id verify of an SSH commit with no allowed signers file reads its key, and that a commit with its copied signature is exit code 1.
func TestIDVerify_sshWithNoSetup(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 2 {
		t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
	}
	runGit(t, dir, "-c", "gpg.format=ssh", "-c", "user.signingkey="+key, "commit", "-q", "--allow-empty", "-S", "-m", "signed")
	stdout, _, code := runInProcess(t, dir, t.TempDir(), "--json", "id", "verify", "HEAD")
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if doc["signer_key"] != fields[1] || doc["signer_format"] != "ssh" || doc["error"] != nil || code != 0 {
		t.Errorf("id verify --json = exit %d with %v, want exit 0 with the ssh key %s", code, doc, fields[1])
	}
	copied := copiedSignatureCommit(t, dir)
	stdout, _, code = runInProcess(t, dir, t.TempDir(), "--json", "id", "verify", copied)
	doc = nil
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if want := "commit " + copied + " has no good signature"; doc["error"] != want || code != 1 {
		t.Errorf("id verify of the copied signature --json = exit %d with %v, want exit 1 with the error %q", code, doc, want)
	}
}

// gpgSignedRepo returns a test repository with no origin, so no forge is asked, whose HEAD is signed with a new GPG key, and the long id of the key.
func gpgSignedRepo(t *testing.T) (string, string) {
	keyID := gpgTestKey(t)
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	runGit(t, dir, "config", "user.signingkey", keyID)
	runGit(t, dir, "commit", "-q", "--allow-empty", "-S", "-m", "signed")
	return dir, keyID
}

// gpgTestKey makes a new GPG key in a GPG home of the test, sets GNUPGHOME to it and returns the long id of the key; the CLI cannot import library/internal, so this is a copy of testutil.GPGSigner.
func gpgTestKey(t *testing.T) string {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("no gpg")
	}
	home, err := os.MkdirTemp("/tmp", "g")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = exec.Command("gpgconf", "--homedir", home, "--kill", "gpg-agent").Run() // no agent is not an error
		_ = os.RemoveAll(home)
	})
	t.Setenv("GNUPGHOME", home)
	gen := exec.Command("gpg", "--batch", "--quick-gen-key", "--passphrase", "", "Signer <signer@example.com>", "ed25519", "sign", "never")
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("gpg --quick-gen-key: %v\n%s", err, out)
	}
	out, err := exec.Command("gpg", "--with-colons", "--list-keys").Output()
	if err != nil {
		t.Fatalf("gpg --list-keys: %v", err)
	}
	_, after, _ := strings.Cut(string(out), "\npub:")
	fields := strings.Split(after, ":")
	if len(fields) < 4 {
		t.Fatalf("no key in the GPG home:\n%s", out)
	}
	return fields[3]
}

// copiedSignatureCommit writes a commit with the headers and the signature of HEAD and another message, and returns its full hash.
func copiedSignatureCommit(t *testing.T, dir string) string {
	headers, _, _ := strings.Cut(gitOutput(t, dir, "cat-file", "commit", "HEAD"), "\n\n")
	if !strings.Contains(headers, "\ngpgsig ") {
		t.Fatalf("HEAD has no signature block:\n%s", headers)
	}
	write := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader(headers + "\n\ncopied message\n")
	out, err := write.Output()
	if err != nil {
		t.Fatalf("write the copied commit: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestIDVerify_copiedSignature checks that a commit with the signature block of another commit is exit code 1 with the error, and not Verified.
func TestIDVerify_copiedSignature(t *testing.T) {
	dir, _ := gpgSignedRepo(t)
	copied := copiedSignatureCommit(t, dir)
	cacheDir := t.TempDir()
	stdout, _, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", copied)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if want := "commit " + copied + " has no good signature"; doc["error"] != want || doc["verified"] != false || code != 1 {
		t.Errorf("id verify --json = exit %d with %v, want exit 1 with the error %q", code, doc, want)
	}
	if stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", copied); code != 1 || strings.HasPrefix(stdout, "Verified") {
		t.Errorf("id verify = exit %d with %q, want exit 1 and not Verified", code, stdout)
	}
}

// TestIDVerify_revisionName checks that id verify HEAD of a commit with a good signature gives its key.
func TestIDVerify_revisionName(t *testing.T) {
	dir, keyID := gpgSignedRepo(t)
	stdout, _, code := runInProcess(t, dir, t.TempDir(), "--json", "id", "verify", "HEAD")
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if doc["signer_key"] != keyID || doc["signer_format"] != "gpg" || code != 0 {
		t.Errorf("id verify HEAD --json = exit %d with %v, want exit 0 with the gpg key %s", code, doc, keyID)
	}
}

// blockForge is a forge of a test host that gives the key block of each login it has and ErrNotFound for each other request.
type blockForge struct {
	host   string
	blocks map[string]string
}

func (f blockForge) Host() string         { return f.host }
func (f blockForge) SigningLogin() string { return "" }
func (f blockForge) SigningEmail() string { return "" }

func (f blockForge) FetchGPGKeys(_ context.Context, user string) (string, error) {
	if block, ok := f.blocks[user]; ok {
		return block, nil
	}
	return "", forge.ErrNotFound
}

func (f blockForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	return nil, forge.ErrNotFound
}

// TestIDVerify_forgeKey checks that id verify of a GPG commit whose key is in no keyring gives the key from the block of the forge and the binding of its noreply author, gives the error of the key id when the forge has no block with it, and leaves no waiting row.
func TestIDVerify_forgeKey(t *testing.T) {
	dir, keyID := gpgSignedRepo(t)
	block, err := exec.Command("gpg", "--armor", "--export", keyID).Output()
	if err != nil {
		t.Fatalf("gpg --export: %v", err)
	}
	runGit(t, dir, "config", "user.email", "ada@users.noreply.github.com")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-S", "-m", "signed by ada")
	head := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	runGit(t, dir, "config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg"))
	forge.Register(blockForge{host: "keys.forge.test", blocks: map[string]string{"ada": string(block)}})
	forge.Register(blockForge{host: "nokeys.forge.test"})

	runGit(t, dir, "remote", "add", "origin", "https://keys.forge.test/ada/repo")
	stdout, _, code := runInProcess(t, dir, t.TempDir(), "--json", "id", "verify", "HEAD")
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	key, _ := doc["signer_key"].(string)
	if len(key) != 40 || !strings.HasSuffix(key, keyID) || doc["verified"] != true || doc["source"] != "forge_gpg" || code != 0 {
		t.Errorf("id verify --json = exit %d with %v, want exit 0 with the fingerprint of %s and the forge_gpg binding", code, doc, keyID)
	}

	runGit(t, dir, "remote", "set-url", "origin", "https://nokeys.forge.test/ada/repo")
	cacheDir := t.TempDir()
	stdout, _, code = runInProcess(t, dir, cacheDir, "--json", "id", "verify", "HEAD")
	doc = nil
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
	}
	if want := "commit " + head + ": the key " + keyID + " is not in the keyring, and the forge gave no key"; doc["error"] != want || code != 1 {
		t.Errorf("id verify --json = exit %d with %v, want exit 1 with the error %q", code, doc, want)
	}
	if stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", "HEAD"); code != 1 || !strings.Contains(stdout, "is not in the keyring, and the forge gave no key") {
		t.Errorf("id verify = exit %d with %q, want exit 1 with the error", code, stdout)
	}
	waiting, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_signatures_waiting`).Scan(&n)
	})
	if err != nil || waiting != 0 {
		t.Errorf("waiting rows after id verify = %d, %v, want none", waiting, err)
	}
}

// TestIDVerify_storesTheSignerKey checks that id verify of a commit whose row has no signer key read stores the key, so the commit has its badge.
func TestIDVerify_storesTheSignerKey(t *testing.T) {
	dir, keyID := gpgSignedRepo(t)
	block, err := exec.Command("gpg", "--armor", "--export", keyID).Output()
	if err != nil {
		t.Fatalf("gpg --export: %v", err)
	}
	const email = "ada@users.noreply.github.com"
	runGit(t, dir, "config", "user.email", email)
	runGit(t, dir, "commit", "-q", "--allow-empty", "-S", "-m", "signed by ada")
	head := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	runGit(t, dir, "config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg"))
	forge.Register(blockForge{host: "stored.forge.test", blocks: map[string]string{"ada": string(block)}})
	runGit(t, dir, "remote", "add", "origin", "https://stored.forge.test/ada/repo")
	cacheDir := t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	commit := protocol.CommitKey{RepoURL: protocol.NormalizeURL("https://stored.forge.test/ada/repo"), Hash: head[:12]}
	if err := cache.InsertCommits([]cache.Commit{{Hash: commit.Hash, RepoURL: commit.RepoURL, Branch: "main", AuthorName: "Ada", AuthorEmail: email, Message: "signed by ada", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	stdout, _, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", "HEAD")
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || doc["verified"] != true || code != 0 {
		t.Fatalf("id verify --json = exit %d with %s, %v, want exit 0 and verified", code, stdout, err)
	}
	if !identity.IsVerifiedCommit(commit, email) {
		t.Error("IsVerifiedCommit() after id verify = false, want the badge")
	}
}

// signingForge is a forge of a test host that signs commits as web-flow with the address noreply@<host>, and counts each request.
type signingForge struct {
	host     string
	requests *int
}

func (f signingForge) Host() string         { return f.host }
func (f signingForge) SigningLogin() string { return "web-flow" }
func (f signingForge) SigningEmail() string { return "noreply@" + f.host }

func (f signingForge) FetchGPGKeys(context.Context, string) (string, error) {
	*f.requests++
	return "", forge.ErrNotFound
}

func (f signingForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	*f.requests++
	return nil, forge.ErrNotFound
}

// TestIDVerify_forgeSigned checks that id verify of a commit and of a merge commit that the key of the forge signed names the forge, with exit code 0, sends no request, writes no row of a person and writes the merge row, with the stored block of the signing login and no fetch before it.
func TestIDVerify_forgeSigned(t *testing.T) {
	dir, keyID := gpgSignedRepo(t)
	block, err := exec.Command("gpg", "--armor", "--export", keyID).Output()
	if err != nil {
		t.Fatalf("gpg --export: %v", err)
	}
	colons, err := exec.Command("gpg", "--with-colons", "--fingerprint", keyID).Output()
	_, after, _ := strings.Cut(string(colons), "\nfpr:")
	fields := strings.Split(after, ":")
	if err != nil || len(fields) < 9 || !strings.HasSuffix(fields[8], keyID) {
		t.Fatalf("gpg --fingerprint: %v\n%s", err, colons)
	}
	fingerprint := fields[8]
	const host = "signed.forge.test"
	requests := 0
	forge.Register(signingForge{host: host, requests: &requests})
	runGit(t, dir, "remote", "add", "origin", "https://"+host+"/ada/repo")
	t.Setenv("GIT_COMMITTER_EMAIL", "noreply@"+host)
	runGit(t, dir, "commit", "-q", "--allow-empty", "-S", "-m", "edited on the forge")
	edit := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	merge := strings.TrimSpace(gitOutput(t, dir, "commit-tree", "HEAD^{tree}", "-p", "HEAD~1", "-p", "HEAD", "-S", "-m", "merged on the forge"))
	runGit(t, dir, "config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg"))
	cacheDir := t.TempDir()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_forge_keys (forge_host, login, fingerprint, key_block, fetched_at) VALUES (?, 'web-flow', ?, ?, ?)`, host, fingerprint, string(block), time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("store the block of the signing login: %v", err)
	}
	const line = "Signed by " + host + " with its own key, not by a key of the author\n"
	for _, commit := range []string{edit, merge} {
		if stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", commit); stdout != line || code != 0 {
			t.Errorf("id verify %s = exit %d with %q, want exit 0 with %q", commit[:12], code, stdout, line)
		}
		stdout, _, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", commit)
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("id verify --json: no JSON document: %v\n%s", err, stdout)
		}
		if doc["verified"] != false || doc["signed_by"] != host || doc["signer_key"] != fingerprint || doc["error"] != nil || doc["source"] != nil || code != 0 {
			t.Errorf("id verify %s --json = exit %d with %v, want exit 0, not verified and signed by %s", commit[:12], code, doc, host)
		}
	}
	if requests != 0 {
		t.Errorf("requests to the forge = %d, want none", requests)
	}
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		r, err := db.Query(`SELECT key_fingerprint || ' <' || email || '> ' || source || ' ' || verified FROM core_verified_bindings UNION ALL SELECT 'waiting ' || hash FROM core_signatures_waiting ORDER BY 1`)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []string
		for r.Next() {
			var row string
			if err := r.Scan(&row); err != nil {
				return nil, err
			}
			out = append(out, row)
		}
		return out, r.Err()
	})
	if want := []string{fingerprint + " <> forge_signed 1"}; err != nil || strings.Join(rows, "|") != strings.Join(want, "|") {
		t.Errorf("rows after id verify = %v, %v, want only %v", rows, err, want)
	}
	repoURL := protocol.NormalizeURL("https://" + host + "/ada/repo")
	key, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var key string
		return key, db.QueryRow(`SELECT signer_key FROM core_merge_signers WHERE repo_url = ? AND hash = ?`, repoURL, merge[:12]).Scan(&key)
	})
	if err != nil || key != fingerprint {
		t.Errorf("merge row of the merge commit = %q, %v, want %s", key, err, fingerprint)
	}
}
