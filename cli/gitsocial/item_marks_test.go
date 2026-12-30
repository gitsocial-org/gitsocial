// item_marks_test.go - Tests that the CLI detail shows the marks of the version that shows
package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

const marksRepo = protocol.RepoID("https://example.test/team/up")

// insertSignedVersion inserts a row of the repository of the test signed by a key of its own with a positive binding to its git author email.
func insertSignedVersion(t *testing.T, hash, branch, name, email, message string) {
	t.Helper()
	insertSignedRow(t, cache.Commit{Hash: hash, RepoURL: marksRepo, Branch: branch, AuthorName: name, AuthorEmail: email, Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)})
}

// insertSignedRow inserts a row signed by a key of its own with a positive binding to its git author email; the CLI cannot import the fixtures of library/internal.
func insertSignedRow(t *testing.T, c cache.Commit) {
	t.Helper()
	key := "AB12" + strings.ToUpper(c.Hash)
	c.SignerKey = &key
	if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'forge_gpg', 'example.test', 1, ?)`, key, c.AuthorEmail, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
}

// insertEditedItem inserts an item of Ann and an edit of Bob, each signed with a binding, and returns the reference of the item.
func insertEditedItem(t *testing.T, ext, itemType, branch string, insert func(hash string) error) string {
	t.Helper()
	header := `GitMsg: ext="` + ext + `"; type="` + itemType + `"; `
	insertSignedVersion(t, "a10000000001", branch, "Ann", "ann@example.test", "Crash\n\n"+header+`state="open"; v="0.1.0"`)
	insertSignedVersion(t, "a20000000001", branch, "Bob", "bob@example.test", "Crash\n\n"+header+`edits="#commit:a10000000001@`+branch+`"; state="open"; v="0.1.0"`)
	for _, hash := range []string{"a10000000001", "a20000000001"} {
		if err := insert(hash); err != nil {
			t.Fatalf("insert %s: %v", ext, err)
		}
	}
	return string(marksRepo) + "#commit:a10000000001@" + branch
}

// openMarksCache opens a cache of the test.
func openMarksCache(t *testing.T) {
	t.Helper()
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
}

// TestCLI_showsTheEditorMark: the detail of an issue and of a pull request that another person edited and signed shows the author and the editor, each with the mark.
func TestCLI_showsTheEditorMark(t *testing.T) {
	ws := gitmsg.Workspace{RepoURL: marksRepo}
	want := []string{"Author: Ann \u26bf <ann@example.test>\n", "Edited by: Bob \u26bf <bob@example.test>\n"}
	t.Run("issue", func(t *testing.T) {
		openMarksCache(t)
		ref := insertEditedItem(t, "pm", "issue", "gitmsg/pm", func(hash string) error {
			return pm.InsertPMItem(pm.PMItem{RepoURL: marksRepo, Hash: hash, Branch: "gitmsg/pm", Type: "issue", State: "open"})
		})
		var out bytes.Buffer
		printIssueDetails(&out, ws, pm.GetIssue(ws, ref).Data)
		for _, line := range want {
			if !strings.Contains(out.String(), line) {
				t.Errorf("detail:\n%s\nwant %q", out.String(), line)
			}
		}
	})
	t.Run("pull request", func(t *testing.T) {
		openMarksCache(t)
		ref := insertEditedItem(t, "review", "pull-request", "gitmsg/review", func(hash string) error {
			return review.InsertReviewItem(review.ReviewItem{RepoURL: marksRepo, Hash: hash, Branch: "gitmsg/review", Type: "pull-request", State: "open"})
		})
		var out bytes.Buffer
		printPRDetails(&out, ws, review.GetPR(ws, ref).Data, false)
		for _, line := range want {
			if !strings.Contains(out.String(), line) {
				t.Errorf("detail:\n%s\nwant %q", out.String(), line)
			}
		}
	})
}

// TestCLI_hiddenEditorNoMark: the detail of a release, which does not show its editor, has no author mark when another person edited it.
func TestCLI_hiddenEditorNoMark(t *testing.T) {
	openMarksCache(t)
	ref := insertEditedItem(t, "release", "release", "gitmsg/release", func(hash string) error {
		return release.InsertReleaseItem(release.ReleaseItem{RepoURL: marksRepo, Hash: hash, Branch: "gitmsg/release", Version: "1.0.0"})
	})
	var out bytes.Buffer
	printReleaseDetails(&out, gitmsg.Workspace{RepoURL: marksRepo}, release.Release{ItemHead: resolve.ItemHead{ID: ref, Repository: marksRepo, Author: resolve.Author{Name: "Ann", Email: "ann@example.test"}}})
	if strings.Contains(out.String(), "\u26bf") {
		t.Errorf("detail of a release that another person edited has the author mark:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Author: Ann <ann@example.test>\n") {
		t.Errorf("detail:\n%s\nwant the author with no mark", out.String())
	}
}

// TestCLI_signedIssueShowsTheBadge: an issue that the user writes with commit.gpgsign and an SSH key that the domain file binds shows the mark in pm issue show after id verify.
func TestCLI_signedIssueShowsTheBadge(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	keyFile := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", keyFile).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	public, err := os.ReadFile(keyFile + ".pub")
	if err != nil {
		t.Fatalf("read the public key: %v", err)
	}
	fields := strings.Fields(string(public))
	key := fields[0] + " " + fields[1]
	for _, pair := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", keyFile}, {"user.email", "alice@example.test"}, {"user.name", "Alice"}, {"commit.gpgsign", "true"}} {
		runGit(t, dir, "config", pair[0], pair[1])
	}
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "settings", "set", "identity.dns_verification", "true")
	domainServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"identities":{"alice":{"key":"` + key + `"}}}`))
	})
	id := createdID(t, dir, cacheDir, "pm", "issue", "create", "Crash")
	hash := protocol.ParseRef(id).Value
	mustRunCLI(t, dir, cacheDir, "id", "verify", hash)
	stdout := mustRunCLI(t, dir, cacheDir, "pm", "issue", "show", id)
	if want := "Author: Alice \u26bf <alice@example.test>\n"; !strings.Contains(stdout, want) {
		t.Errorf("pm issue show:\n%s\nwant %q", stdout, want)
	}
	var shown map[string]any
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "pm", "issue", "show", id)), &shown); err != nil {
		t.Fatalf("parse the JSON: %v", err)
	}
	for _, key := range []string{"EditorName", "Editor"} {
		if _, ok := shown[key]; ok {
			t.Errorf("the JSON of pm issue show has the new key %s: %v", key, shown)
		}
	}
}

// insertCopy inserts the original of Ann in her fork, signed with a binding, and a copy of it in the repository of the test by the git author, signed with a binding when signed, and returns the reference of the copy.
func insertCopy(t *testing.T, ext, itemType, branch, name, email string, signed bool) string {
	t.Helper()
	original := "https://example.test/ann/fork#commit:a11000000003@" + branch
	header := `GitMsg: ext="` + ext + `"; type="` + itemType + `"; `
	insertSignedRow(t, cache.Commit{Hash: "a11000000003", RepoURL: "https://example.test/ann/fork", Branch: branch, AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: "Adopted\n\n" + header + `state="open"; v="0.1.0"`, Timestamp: time.Date(2025, 6, 1, 11, 0, 0, 0, time.UTC)})
	c := cache.Commit{Hash: "c0de00000003", RepoURL: marksRepo, Branch: branch, AuthorName: name, AuthorEmail: email, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC),
		Message: "Adopted\n\n" + header + `adopts="` + original + `"; state="open"; v="0.1.0"` + "\n" +
			`GitMsg-Ref: ext="` + ext + `"; type="` + itemType + `"; author="Ann"; email="ann@example.test"; time="2025-03-01T10:00:00Z"; ref="` + original + `"; v="0.1.0"` + "\n > Adopted"}
	if signed {
		insertSignedRow(t, c)
	} else if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	return string(marksRepo) + "#commit:c0de00000003@" + branch
}

// TestCLI_showsTheAdopterMark: pm issue show and review pr show of a copy show its adopter after the line of the original, with the mark and its email when the copy is signed with a binding; a copy of Mallory that names a signed item of Ann shows no mark.
func TestCLI_showsTheAdopterMark(t *testing.T) {
	ws := gitmsg.Workspace{RepoURL: marksRepo}
	for _, tt := range []struct {
		name, author, email string
		signed              bool
		want                string
	}{
		{"signed copy", "Maintainer", "maint@example.test", true, "Adopted by: Maintainer \u26bf <maint@example.test>\n"},
		{"unsigned copy", "Maintainer", "maint@example.test", false, "Adopted by: Maintainer <maint@example.test>\n"},
		{"forged copy", "Mallory", "mallory@example.test", false, "Adopted by: Mallory <mallory@example.test>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, kind := range []string{"issue", "pull request"} {
				openMarksCache(t)
				var out bytes.Buffer
				if kind == "issue" {
					ref := insertCopy(t, "pm", "issue", "gitmsg/pm", tt.author, tt.email, tt.signed)
					if err := pm.InsertPMItem(pm.PMItem{RepoURL: marksRepo, Hash: "c0de00000003", Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
						t.Fatalf("InsertPMItem: %v", err)
					}
					printIssueDetails(&out, ws, pm.GetIssue(ws, ref).Data)
				} else {
					ref := insertCopy(t, "review", "pull-request", "gitmsg/review", tt.author, tt.email, tt.signed)
					if err := review.InsertReviewItem(review.ReviewItem{RepoURL: marksRepo, Hash: "c0de00000003", Branch: "gitmsg/review", Type: "pull-request", State: "open"}); err != nil {
						t.Fatalf("InsertReviewItem: %v", err)
					}
					printPRDetails(&out, ws, review.GetPR(ws, ref).Data, false)
				}
				if !strings.Contains(out.String(), "Adopted from: https://example.test/ann/fork#commit:a11000000003@") || !strings.Contains(out.String(), tt.want) {
					t.Errorf("%s detail:\n%s\nwant the line of the original and %q", kind, out.String(), tt.want)
				}
				if !tt.signed && strings.Contains(out.String(), "\u26bf") {
					t.Errorf("%s detail of an unsigned copy shows the mark:\n%s", kind, out.String())
				}
			}
		})
	}
}

// TestCLI_noEditorNoEditedByLine: the detail of an issue and of a pull request with no edit by another person has no Edited by line.
func TestCLI_noEditorNoEditedByLine(t *testing.T) {
	ws := gitmsg.Workspace{RepoURL: marksRepo}
	t.Run("issue", func(t *testing.T) {
		openMarksCache(t)
		insertSignedVersion(t, "a10000000002", "gitmsg/pm", "Ann", "ann@example.test", "Leak\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
		plain := string(marksRepo) + "#commit:a10000000002@gitmsg/pm"
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: marksRepo, Hash: "a10000000002", Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem: %v", err)
		}
		var out bytes.Buffer
		printIssueDetails(&out, ws, pm.GetIssue(ws, plain).Data)
		if !strings.Contains(out.String(), "Author: Ann") || strings.Contains(out.String(), "Edited by") {
			t.Errorf("detail:\n%s\nwant the author and no Edited by line", out.String())
		}
	})
	t.Run("pull request", func(t *testing.T) {
		openMarksCache(t)
		insertSignedVersion(t, "a10000000002", "gitmsg/review", "Ann", "ann@example.test", "Leak\n\n"+`GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`)
		plain := string(marksRepo) + "#commit:a10000000002@gitmsg/review"
		if err := review.InsertReviewItem(review.ReviewItem{RepoURL: marksRepo, Hash: "a10000000002", Branch: "gitmsg/review", Type: "pull-request", State: "open"}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
		var out bytes.Buffer
		printPRDetails(&out, ws, review.GetPR(ws, plain).Data, false)
		if !strings.Contains(out.String(), "Author: Ann") || strings.Contains(out.String(), "Edited by") {
			t.Errorf("detail:\n%s\nwant the author and no Edited by line", out.String())
		}
	})
}
