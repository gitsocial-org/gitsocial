// shown_author_test.go - Tests that the CLI detail shows the author and the time of the library item
package main

import (
	"bytes"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// shownAuthorMessages returns three messages of a type whose shown author differs from the git author: an origin email with a bad origin time, an origin name with an offset time, and an adopted copy of an original by Ann.
func shownAuthorMessages(ext, itemType, branch string) []string {
	header := `GitMsg: ext="` + ext + `"; type="` + itemType + `"; `
	original := "https://example.test/ann/fork#commit:a11000000003@" + branch
	return []string{
		"Imported by email\n\n" + header + `origin-author-email="bob@example.test"; origin-platform="github"; origin-time="not-a-date"; state="closed"; v="0.1.0"`,
		"Imported by name\n\n" + header + `origin-author-name="Carol"; origin-platform="github"; origin-time="2025-03-01T12:00:00+02:00"; state="closed"; v="0.1.0"`,
		"Adopted\n\n" + header + `adopts="` + original + `"; state="closed"; v="0.1.0"` + "\n" +
			`GitMsg-Ref: ext="` + ext + `"; type="` + itemType + `"; author="Ann"; email="ann@example.test"; time="2025-03-01T10:00:00Z"; ref="` + original + `"; v="0.1.0"` + "\n > Adopted",
	}
}

// TestCLI_showsTheItemAuthor: the detail of an imported or adopted issue and pull request prints the author and the time of the item.
func TestCLI_showsTheItemAuthor(t *testing.T) {
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	dir := initCLITestRepo(t)
	ws := gitmsg.Workspace{RepoURL: "https://example.test/team/up"}
	store := func(ext, itemType, branch string, insert func(cache.Commit) error) []string {
		messages := shownAuthorMessages(ext, itemType, branch)
		refs := make([]string, 0, len(messages))
		for i, message := range messages {
			c := cache.Commit{Hash: "c0de0000000" + strconv.Itoa(i+1), RepoURL: ws.RepoURL, Branch: branch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
				Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
			if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := insert(c); err != nil {
				t.Fatalf("insert %s: %v", ext, err)
			}
			refs = append(refs, string(c.RepoURL)+"#commit:"+c.Hash+"@"+branch)
		}
		return refs
	}
	check := func(out, name, email string, at time.Time) {
		t.Helper()
		if want := "Author: " + name + " <" + email + ">\nCreated: " + at.Format(time.RFC3339) + "\n"; !strings.Contains(out, want) {
			t.Errorf("detail:\n%s\nwant %q", out, want)
		}
	}
	for _, ref := range store("pm", "issue", "gitmsg/pm", func(c cache.Commit) error {
		return pm.InsertPMItem(pm.PMItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: "issue", State: "closed"})
	}) {
		issue := pm.GetIssue(ws, ref).Data
		var out bytes.Buffer
		printIssueDetails(&out, gitmsg.Workspace{}, issue)
		check(out.String(), issue.Author.Name, issue.Author.Email, issue.Timestamp)
	}
	for _, ref := range store("review", "pull-request", "gitmsg/review", func(c cache.Commit) error {
		return review.InsertReviewItem(review.ReviewItem{RepoURL: c.RepoURL, Hash: c.Hash, Branch: c.Branch, Type: "pull-request", State: "closed"})
	}) {
		pr := review.GetPR(ws, ref).Data
		var out bytes.Buffer
		printPRDetails(&out, gitmsg.ReadWorkspace(dir), pr, false)
		check(out.String(), pr.Author.Name, pr.Author.Email, pr.Timestamp)
	}
}

// TestCLI_detailOfACopyHasNoMark: the detail of an adopted issue and pull request prints no mark from the signed commit that the adopts field names.
func TestCLI_detailOfACopyHasNoMark(t *testing.T) {
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Reset)
	key := "ABCDEF0123456789"
	if err := cache.InsertCommits([]cache.Commit{{Hash: "a11000000004", RepoURL: "https://example.test/ann/fork", Branch: "gitmsg/pm", AuthorName: "Ann", AuthorEmail: "ann@example.test", Message: "original", Timestamp: time.Now(), SignerKey: &key}}); err != nil {
		t.Fatal(err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, 'ann@example.test', 'forge_gpg', 'example.test', 1, ?)`, key, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const id, adopts = "https://example.test/team/up#commit:c0de00000004@gitmsg/pm", "https://example.test/ann/fork#commit:a11000000004@gitmsg/pm"
	ann, maint := resolve.Author{Name: "Ann", Email: "ann@example.test"}, &resolve.Author{Name: "Maintainer", Email: "maint@example.test"}
	var issue, pr bytes.Buffer
	printIssueDetails(&issue, gitmsg.Workspace{}, pm.Issue{ItemHead: resolve.ItemHead{ID: id, Repository: "https://example.test/team/up", Author: ann}, Adopts: adopts, Adopter: maint})
	printPRDetails(&pr, gitmsg.Workspace{RepoURL: "https://example.test/team/up"}, review.PullRequest{ItemHead: resolve.ItemHead{ID: id, Repository: "https://example.test/team/up", Author: ann}, Adopts: adopts, Adopter: maint}, false)
	for name, out := range map[string]string{"issue": issue.String(), "pull request": pr.String()} {
		if bytes.Contains([]byte(out), []byte("⚿")) {
			t.Errorf("%s detail of the copy has the mark:\n%s", name, out)
		}
	}
}
