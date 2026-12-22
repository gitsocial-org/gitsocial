// id_entry_test.go - Tests of id entry: the domain document of the user from a test signature of the git config
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// signingKey makes an SSH key with the arguments of ssh-keygen in a directory of the test and returns its file and its public key text, the type and the base64 of the key.
func signingKey(t *testing.T, args ...string) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", append([]string{"-q", "-f", key}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatalf("read the public key: %v", err)
	}
	fields := strings.Fields(string(public))
	return key, fields[0] + " " + fields[1]
}

// entryRepo returns a repository with no origin, so no forge is asked, whose git config signs each commit with the SSH key for the email.
func entryRepo(t *testing.T, keyFile, email string) string {
	t.Helper()
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	for _, pair := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", keyFile}, {"user.email", email}, {"user.name", "Ann"}, {"commit.gpgsign", "true"}} {
		runGit(t, dir, "config", pair[0], pair[1])
	}
	return dir
}

// entryDocument parses the stdout of id entry.
func entryDocument(t *testing.T, stdout string) map[string]map[string]identity.DNSIdentity {
	t.Helper()
	var doc map[string]map[string]identity.DNSIdentity
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("id entry: no JSON document: %v\n%s", err, stdout)
	}
	return doc
}

// TestIDEntry_documentVerifiesACommitOfTheUser: the document of id entry, served at the host of the email, gives the key to id resolve and verifies a commit that the same config signs in id verify and in the domain pass, for each key type and for an email with capital letters and a plus.
func TestIDEntry_documentVerifiesACommitOfTheUser(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	ed25519 := []string{"-t", "ed25519", "-N", ""}
	for _, tt := range []struct {
		name, email, local string
		keygen             []string
	}{
		{"ed25519", "ann@example.test", "ann", ed25519},
		{"ecdsa", "ann@example.test", "ann", []string{"-t", "ecdsa", "-b", "256", "-N", ""}},
		{"rsa", "ann@example.test", "ann", []string{"-t", "rsa", "-b", "3072", "-N", ""}},
		{"capital letters and a plus", "Ann.Lee+Git@Example.test", "ann.lee+git", ed25519},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keyFile, public := signingKey(t, tt.keygen...)
			dir := entryRepo(t, keyFile, tt.email)
			cacheDir := t.TempDir()
			mustRunCLI(t, dir, cacheDir, "settings", "set", "identity.dns_verification", "true")
			stdout := mustRunCLI(t, dir, cacheDir, "id", "entry")
			if doc := entryDocument(t, stdout); len(doc) != 1 || len(doc["identities"]) != 1 || doc["identities"][tt.local].Key != public {
				t.Fatalf("id entry = %v, want the one entry %q with the key %q", doc, tt.local, public)
			}
			domainServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(stdout)) })
			runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "signed by the config")
			head := gitOutput(t, dir, "rev-parse", "HEAD")
			var resolved map[string]any
			if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "id", "resolve", tt.email)), &resolved); err != nil || resolved["key"] != public {
				t.Errorf("id resolve = %v, %v, want the key %q", resolved, err, public)
			}
			if got, _, code := runInProcess(t, dir, cacheDir, "id", "verify", "HEAD"); got != "Verified: signed by "+tt.email+" with a key from example.test\n" || code != 0 {
				t.Errorf("id verify = exit %d with %q, want Verified with the source dns", code, got)
			}
			cache.Reset()
			t.Cleanup(cache.Reset)
			if err := cache.Open(t.TempDir()); err != nil {
				t.Fatalf("cache.Open: %v", err)
			}
			repo := protocol.RepoID("https://example.test/ann/entry")
			keys, err := identity.SignerKeys(dir, repo, []string{head})
			if err != nil || keys[head] == "" {
				t.Fatalf("SignerKeys = %v, %v, want the key of HEAD", keys, err)
			}
			key := keys[head]
			commit := protocol.CommitKey{RepoURL: repo, Hash: head[:12]}
			if err := cache.InsertCommits([]cache.Commit{{Hash: commit.Hash, RepoURL: repo, Branch: "main", AuthorName: "Ann", AuthorEmail: tt.email, Message: "signed by the config", Timestamp: time.Now(), SignerKey: &key}}); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			identity.CheckDomains(repo)
			if !identity.IsVerifiedCommit(commit, tt.email) {
				t.Error("the domain pass with the document of id entry gives no badge")
			}
		})
	}
}

// TestIDEntry_keyOfTheUserConfig: id entry gives the key of the config of the user and the local part of user.email, also when HEAD is a commit with the email of the user that another key signed.
func TestIDEntry_keyOfTheUserConfig(t *testing.T) {
	keyFile, public := signingKey(t, "-t", "ed25519", "-N", "")
	otherFile, otherPublic := signingKey(t, "-t", "ed25519", "-N", "")
	dir := entryRepo(t, keyFile, "ann@example.test")
	runGit(t, dir, "-c", "user.signingkey="+otherFile, "commit", "-q", "--allow-empty", "-m", "signed by another key")
	stdout := mustRunCLI(t, dir, t.TempDir(), "id", "entry")
	if doc := entryDocument(t, stdout); len(doc["identities"]) != 1 || doc["identities"]["ann"].Key != public || strings.Contains(stdout, otherPublic) {
		t.Errorf("id entry = %s, want the one entry ann with the key of the config %q", stdout, public)
	}
}

// cacheRows returns each row of each table of the open cache as text.
func cacheRows(t *testing.T) []string {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
		if err != nil {
			return nil, err
		}
		var names []string
		for tables.Next() {
			var name string
			if err := tables.Scan(&name); err != nil {
				return nil, err
			}
			names = append(names, name)
		}
		if err := tables.Close(); err != nil {
			return nil, err
		}
		var out []string
		for _, name := range names {
			lines, err := tableRows(db, name)
			if err != nil {
				return nil, err
			}
			out = append(out, lines...)
		}
		return out, nil
	})
	if err != nil {
		t.Fatalf("read the cache rows: %v", err)
	}
	return rows
}

// tableRows returns each row of one table as the table name and its values.
func tableRows(db *sql.DB, table string) ([]string, error) {
	rows, err := db.Query(`SELECT * FROM "` + table + `"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s %v", table, values))
	}
	slices.Sort(out)
	return out, rows.Err()
}

// TestIDEntry_noRequestAndNoRow: id entry sends no domain request, writes no cache row and moves no ref.
func TestIDEntry_noRequestAndNoRow(t *testing.T) {
	var requests atomic.Int64
	domainServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
	dir := entryRepo(t, keyFile, "ann@example.test")
	cacheDir := t.TempDir()
	cache.Reset()
	t.Cleanup(cache.Reset)
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	before, refsBefore := cacheRows(t), refsOf(t, dir)
	if doc := entryDocument(t, mustRunCLI(t, dir, cacheDir, "id", "entry")); len(doc["identities"]) != 1 {
		t.Fatalf("id entry = %v, want one entry", doc)
	}
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	if after := cacheRows(t); !slices.Equal(before, after) {
		t.Errorf("the cache rows changed:\nbefore %v\nafter  %v", before, after)
	}
	if refsAfter := refsOf(t, dir); refsAfter != refsBefore {
		t.Errorf("the refs changed:\nbefore %s\nafter  %s", refsBefore, refsAfter)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("id entry sent %d domain requests, want none", n)
	}
}

// TestIDEntry_refuses: a locked key, no signing key, a GPG format, an openpgp format with no GPG key, no author email, an email with no host, an empty local part, a local part that is not UTF-8 and a local part with a space are exit code 1; the text form has one error line and nothing on stdout, and the --json form has one error document on stdout and nothing on stderr.
func TestIDEntry_refuses(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(t *testing.T) string
		want, not string
	}{
		{"a locked key", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "a passphrase")
			return entryRepo(t, keyFile, "ann@example.test")
		}, "the commit was not signed: unlock the key with ssh-add", "commit.gpgsign"},
		{"no signing key", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			dir := entryRepo(t, keyFile, "ann@example.test")
			runGit(t, dir, "config", "--unset", "user.signingkey")
			return dir
		}, "the commit was not signed", "commit.gpgsign"},
		{"a GPG format", func(t *testing.T) string {
			dir, _ := gpgSignedRepo(t)
			return dir
		}, "the own domain flow needs an SSH signature: a reader with no keyring cannot check a GPG signature", ""},
		{"an openpgp format with no GPG key", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			dir := entryRepo(t, keyFile, "ann@example.test")
			runGit(t, dir, "config", "gpg.format", "openpgp")
			return dir
		}, "the own domain flow needs an SSH signature: a reader with no keyring cannot check a GPG signature", ""},
		{"no author email", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			dir := entryRepo(t, keyFile, "ann@example.test")
			runGit(t, dir, "config", "--unset", "user.email")
			global := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(global, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			return dir
		}, "no author email is set: run git config user.email <you>@<domain>", ""},
		{"an email with no host", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			return entryRepo(t, keyFile, "ann@localhost")
		}, `the email "ann@localhost" has no host for a domain file`, ""},
		{"an empty local part", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			return entryRepo(t, keyFile, "@example.test")
		}, `the email "@example.test" has an empty local part`, ""},
		{"a local part that is not UTF-8", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			return entryRepo(t, keyFile, "ann\xff@example.test")
		}, "check the test signature: check the ssh signature", ""},
		{"a local part with a space", func(t *testing.T) string {
			keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
			return entryRepo(t, keyFile, "ann lee@example.test")
		}, `the local part of "ann lee@example.test" has a space or a quote: use an author email with none`, ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := tt.setup(t)
			stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "id", "entry")
			if code != ExitError || stdout != "" || !strings.HasPrefix(stderr, "error: ") || !strings.Contains(stderr, tt.want) || strings.Count(stderr, "\n") != 1 || (tt.not != "" && strings.Contains(stderr, tt.not)) {
				t.Errorf("id entry = exit %d, stdout %q, stderr %q, want exit 1, no stdout and one error line with %q and no %q", code, stdout, stderr, tt.want, tt.not)
			}
			stdout, stderr, code = runInProcess(t, dir, t.TempDir(), "--json", "id", "entry")
			var doc map[string]string
			if err := json.Unmarshal([]byte(stdout), &doc); code != ExitError || err != nil || len(doc) != 1 || !strings.Contains(doc["error"], tt.want) || stderr != "" || jsonDocuments(t, stdout) != 1 {
				t.Errorf("id entry --json = exit %d, stdout %q, stderr %q, want exit 1, one error document with %q and no stderr", code, stdout, stderr, tt.want)
			}
		})
	}
}

// TestIDEntry_emailOfTheAuthorConfig: the entry names the local part of the author email that the git config writes, from author.email or GIT_AUTHOR_EMAIL before user.email, and a commit of the same config verifies with it; a quoted local part and an inner space are refused with nothing on stdout.
func TestIDEntry_emailOfTheAuthorConfig(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	for _, tt := range []struct {
		name, userEmail, authorEmail, envEmail, local, refused string
	}{
		{"author.email", "team@example.test", "ann@example.test", "", "ann", ""},
		{"GIT_AUTHOR_EMAIL", "team@example.test", "", "lee@example.test", "lee", ""},
		{"a quoted local part", `"ann"@example.test`, "", "", "", "has a space or a quote"},
		{"an inner space", "ann @example.test", "", "", "", "has a space or a quote"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keyFile, public := signingKey(t, "-t", "ed25519", "-N", "")
			dir := entryRepo(t, keyFile, tt.userEmail)
			if tt.authorEmail != "" {
				runGit(t, dir, "config", "author.email", tt.authorEmail)
			}
			if tt.envEmail != "" {
				t.Setenv("GIT_AUTHOR_EMAIL", tt.envEmail)
			}
			cacheDir := t.TempDir()
			mustRunCLI(t, dir, cacheDir, "settings", "set", "identity.dns_verification", "true")
			stdout, stderr, code := runInProcess(t, dir, cacheDir, "id", "entry")
			if tt.refused != "" {
				if code != ExitError || stdout != "" || !strings.Contains(stderr, tt.refused) {
					t.Errorf("id entry = exit %d, stdout %q, stderr %q, want exit 1, no stdout and an error with %q", code, stdout, stderr, tt.refused)
				}
				return
			}
			if doc := entryDocument(t, stdout); code != ExitSuccess || len(doc["identities"]) != 1 || doc["identities"][tt.local].Key != public {
				t.Fatalf("id entry = exit %d, %v, want the one entry %q with the key %q", code, doc, tt.local, public)
			}
			domainServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(stdout)) })
			runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "signed by the config")
			author := gitOutput(t, dir, "log", "-1", "--format=%ae")
			if got, _, code := runInProcess(t, dir, cacheDir, "id", "verify", "HEAD"); got != "Verified: signed by "+author+" with a key from example.test\n" || code != 0 {
				t.Errorf("id verify of a commit of %s = exit %d with %q, want Verified with the source dns", author, code, got)
			}
		})
	}
}

// TestIDEntry_output: id entry prints the same JSON document on stdout with and without --json, the line of the address on stderr, and a second line when commit.gpgsign is not true.
func TestIDEntry_output(t *testing.T) {
	keyFile, public := signingKey(t, "-t", "ed25519", "-N", "")
	dir := entryRepo(t, keyFile, "ann@example.test")
	address := "gitsocial: publish this at https://example.test/.well-known/gitmsg-id.json\n"
	off := "gitsocial: commit.gpgsign is off: GitSocial signs no item\n"
	want := "{\n  \"identities\": {\n    \"ann\": {\n      \"key\": \"" + public + "\"\n    }\n  }\n}\n"
	for _, tt := range []struct {
		sign, stderr string
	}{{"true", address}, {"false", address + off}} {
		runGit(t, dir, "config", "commit.gpgsign", tt.sign)
		for _, args := range [][]string{{"id", "entry"}, {"--json", "id", "entry"}} {
			stdout, stderr, code := runInProcess(t, dir, t.TempDir(), args...)
			if code != ExitSuccess || stdout != want || stderr != tt.stderr || jsonDocuments(t, stdout) != 1 {
				t.Errorf("commit.gpgsign %s, %v = exit %d\nstdout %q\nstderr %q\nwant exit 0\nstdout %q\nstderr %q", tt.sign, args, code, stdout, stderr, want, tt.stderr)
			}
		}
	}
}
