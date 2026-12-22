// own_domain_loop_test.go - The loop of an own domain: a maintainer signs and publishes the domain file, a reader clones, fetches and sees the badge
package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
)

// loopComments returns the hash and the badge of each comment of the issue by its text, from the --json of pm issue comments.
func loopComments(t *testing.T, dir, cacheDir, issue string) (map[string]string, map[string]bool) {
	t.Helper()
	var comments []struct {
		Content string
		Display struct {
			CommitHash string
			IsVerified bool
		}
	}
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "pm", "issue", "comments", issue)), &comments); err != nil || len(comments) != 2 {
		t.Fatalf("the comments of the issue = %v, %v, want two", comments, err)
	}
	hashes, verified := map[string]string{}, map[string]bool{}
	for _, c := range comments {
		hashes[c.Content], verified[c.Content] = c.Display.CommitHash, c.Display.IsVerified
	}
	return hashes, verified
}

// TestCLI_ownDomainLoop: a maintainer with an SSH key and commit.gpgsign writes a code commit, an issue and a comment and publishes the file of id entry; a reader with a new cache clones and fetches and sees the badge on each, and no badge on a copied signature, an unsigned issue or a code commit, an issue and a comment that a second key signs with the email of the maintainer; after the file is gone, id resolve and the next fetch remove each badge.
func TestCLI_ownDomainLoop(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	const email = "ann@example.test"
	keyFile, _ := signingKey(t, "-t", "ed25519", "-N", "")
	maintainer, makerCache, origin := entryRepo(t, keyFile, email), t.TempDir(), t.TempDir()
	runGit(t, origin, "init", "-q", "--bare")
	runGit(t, maintainer, "remote", "add", "origin", origin)
	mustRunCLI(t, maintainer, makerCache, "settings", "set", "identity.dns_verification", "true")

	runGit(t, maintainer, "commit", "-q", "--allow-empty", "-m", "a signed code commit")
	code := gitOutput(t, maintainer, "rev-parse", "HEAD")
	issue := createdID(t, maintainer, makerCache, "pm", "issue", "create", "Signed issue")
	mustRunCLI(t, maintainer, makerCache, "pm", "issue", "comment", issue, "a signed comment")
	runGit(t, maintainer, "commit", "-q", "--allow-empty", "-m", "the commit whose signature is copied")
	forged := copiedSignatureCommit(t, maintainer)
	runGit(t, maintainer, "reset", "-q", "--hard", forged)
	runGit(t, maintainer, "config", "commit.gpgsign", "false")
	unsigned := createdID(t, maintainer, makerCache, "pm", "issue", "create", "Unsigned issue")
	runGit(t, maintainer, "config", "commit.gpgsign", "true")
	otherKey, _ := signingKey(t, "-t", "ed25519", "-N", "")
	runGit(t, maintainer, "config", "user.signingkey", otherKey)
	otherIssue := createdID(t, maintainer, makerCache, "pm", "issue", "create", "Issue that a second key signs")
	mustRunCLI(t, maintainer, makerCache, "pm", "issue", "comment", issue, "a comment that a second key signs")
	runGit(t, maintainer, "commit", "-q", "--allow-empty", "-m", "a code commit that a second key signs")
	otherCode := gitOutput(t, maintainer, "rev-parse", "HEAD")
	runGit(t, maintainer, "config", "user.signingkey", keyFile)
	runGit(t, maintainer, "push", "-q", "origin", "main")
	mustRunCLI(t, maintainer, makerCache, "push")

	document := mustRunCLI(t, maintainer, makerCache, "id", "entry")
	var published atomic.Bool
	published.Store(true)
	domainServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !published.Load() || r.URL.Path != "/.well-known/gitmsg-id.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(document))
	})

	reader, readerCache := filepath.Join(t.TempDir(), "reader"), t.TempDir()
	runGit(t, t.TempDir(), "clone", "-q", origin, reader)
	mustRunCLI(t, reader, readerCache, "fetch")
	badge := "Author: Ann \u26bf <" + email + ">\n"
	if show := mustRunCLI(t, reader, readerCache, "pm", "issue", "show", issue); !strings.Contains(show, badge) {
		t.Errorf("pm issue show of the signed issue after the fetch:\n%s\nwant %q", show, badge)
	}
	for _, other := range []string{unsigned, otherIssue} {
		if show := mustRunCLI(t, reader, readerCache, "pm", "issue", "show", other); strings.Contains(show, "\u26bf") {
			t.Errorf("pm issue show of an issue with no good signature of the key of the file has the badge:\n%s", show)
		}
	}
	comments, verified := loopComments(t, reader, readerCache, issue)
	comment, otherComment := comments["a signed comment"], comments["a comment that a second key signs"]
	if !verified["a signed comment"] || verified["a comment that a second key signs"] {
		t.Errorf("the badges of the comments are %v, want only the signed comment", verified)
	}
	for _, commit := range []string{code, comment} {
		if out, _, exit := runInProcess(t, reader, readerCache, "id", "verify", commit); out != "Verified: signed by "+email+" with a key from example.test\n" || exit != 0 {
			t.Errorf("id verify of %s = exit %d with %q, want Verified with the source dns", commit, exit, out)
		}
	}
	if out, _, exit := runInProcess(t, reader, readerCache, "id", "verify", forged); !strings.HasPrefix(out, "Unverified") || exit != 1 {
		t.Errorf("id verify of the copied signature = exit %d with %q, want exit 1 with Unverified", exit, out)
	}
	for _, commit := range []string{otherCode, otherComment} {
		if out, _, _ := runInProcess(t, reader, readerCache, "id", "verify", commit); out != "Unverified\n" {
			t.Errorf("id verify of %s, which a second key signs = %q, want Unverified", commit, out)
		}
	}

	published.Store(false)
	if _, _, exit := runInProcess(t, reader, readerCache, "id", "resolve", email); exit != 1 {
		t.Errorf("id resolve with no file = exit %d, want 1", exit)
	}
	mustRunCLI(t, reader, readerCache, "fetch")
	if show := mustRunCLI(t, reader, readerCache, "pm", "issue", "show", issue); strings.Contains(show, "\u26bf") {
		t.Errorf("pm issue show after the file is gone has the badge:\n%s", show)
	}
	if _, verified := loopComments(t, reader, readerCache, issue); verified["a signed comment"] {
		t.Errorf("the comment after the file is gone has the badge")
	}
	for _, commit := range []string{code, comment} {
		if out, _, _ := runInProcess(t, reader, readerCache, "id", "verify", commit); strings.HasPrefix(out, "Verified") {
			t.Errorf("id verify of %s after the file is gone = %q, want no Verified", commit, out)
		}
	}
}
