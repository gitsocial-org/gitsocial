// verified_item_test.go - Tests of the marks of an item from the cache rows of its versions and the bindings of their keys
package identity

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

const markRepo = protocol.RepoID("https://example.test/team/up")

// issueMessage returns the message of an issue with the extra header fields.
func issueMessage(fields string) string {
	return "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; " + fields + "v=\"0.1.0\""
}

// editMessage returns the message of an edit of the issue with the hash.
func editMessage(hash string) string {
	return issueMessage("edits=\"#commit:" + hash + "@gitmsg/pm\"; state=\"closed\"; ")
}

// insertVersion inserts a row of the gitmsg/pm branch; a signed row has a key of its own, and a bound email gives that key a positive binding.
func insertVersion(t *testing.T, repo protocol.RepoID, hash, name, email, message string, signed bool, bound string) {
	t.Helper()
	c := cache.Commit{Hash: hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: name, AuthorEmail: email, Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if signed {
		testutil.SignedCommit(t, c, NormalizeEmail(bound))
		return
	}
	if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
}

// TestVerifiedItem_edits: rules 1 to 3; no edit, an edit of the same person signed and not signed, an edit of another person signed with a binding, signed with none, and not signed.
func TestVerifiedItem_edits(t *testing.T) {
	const ann, bob = "ann@example.test", "bob@example.test"
	for _, tt := range []struct {
		name                   string
		editor                 string
		editSigned             bool
		editBound              string
		wantAuthor, wantEditor string
	}{
		{"no edit", "", false, "", ann, ""},
		{"an edit of the same person, signed", ann, true, ann, ann, ""},
		{"an edit of the same person, not signed", ann, false, "", "", ""},
		{"an edit of another person, signed with a binding", bob, true, bob, ann, bob},
		{"an edit of another person, signed with no binding", bob, true, "", "", ""},
		{"an edit of another person, not signed", bob, false, "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			insertVersion(t, markRepo, "a10000000001", "Ann", ann, issueMessage(""), true, ann)
			if tt.editor != "" {
				insertVersion(t, markRepo, "a20000000001", "Editor", tt.editor, editMessage("a10000000001"), tt.editSigned, tt.editBound)
			}
			got := VerifiedItem(protocol.CommitKey{RepoURL: markRepo, Hash: "a10000000001"})
			if got != (ItemMarks{Author: tt.wantAuthor, Editor: tt.wantEditor}) {
				t.Errorf("VerifiedItem() = %+v, want author %q, editor %q", got, tt.wantAuthor, tt.wantEditor)
			}
		})
	}
}

// copyMessage returns the message of a copy that adopts the commit of the reference, with the section of the original by Ann.
func copyMessage(ref string) string {
	return issueMessage("adopts=\""+ref+"\"; state=\"open\"; ") + "\nGitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Ann\"; email=\"ann@example.test\"; time=\"2025-01-20T10:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash"
}

// TestVerifiedItem_adoptsOfAnyCommit: a copy with no signature that names a signed commit of another person, in another repository or in the same one, has no mark.
func TestVerifiedItem_adoptsOfAnyCommit(t *testing.T) {
	for _, tt := range []struct {
		name string
		repo protocol.RepoID
		ref  string
	}{
		{"a commit of a fork", "https://example.test/ann/fork", "https://example.test/ann/fork#commit:0a0000000001@gitmsg/pm"},
		{"a commit of the same repository", markRepo, "#commit:0a0000000001@gitmsg/pm"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			insertVersion(t, tt.repo, "0a0000000001", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
			insertVersion(t, markRepo, "c10000000001", "Mallory", "mallory@example.test", copyMessage(tt.ref), false, "")
			if got := VerifiedItem(protocol.CommitKey{RepoURL: markRepo, Hash: "c10000000001"}); got != (ItemMarks{}) {
				t.Errorf("VerifiedItem() = %+v, want no mark", got)
			}
		})
	}
}

// TestVerifiedItem_copy: a signed copy shows the mark of its adopter and no author mark, and an edit of the original after the adoption changes nothing.
func TestVerifiedItem_copy(t *testing.T) {
	setupTestCache(t)
	const fork = protocol.RepoID("https://example.test/ann/fork")
	const ref = "https://example.test/ann/fork#commit:0a0000000001@gitmsg/pm"
	insertVersion(t, fork, "0a0000000001", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
	insertVersion(t, markRepo, "c10000000001", "Maintainer", "maint@example.test", copyMessage(ref), true, "maint@example.test")
	key := protocol.CommitKey{RepoURL: markRepo, Hash: "c10000000001"}
	want := ItemMarks{Adopter: "maint@example.test"}
	if got := VerifiedItem(key); got != want {
		t.Errorf("VerifiedItem() = %+v, want %+v", got, want)
	}
	insertVersion(t, fork, "0a0000000002", "Ann", "ann@example.test", editMessage("0a0000000001"), false, "")
	if got := VerifiedItem(key); got != want {
		t.Errorf("after an edit of the original, VerifiedItem() = %+v, want %+v", got, want)
	}
}

// TestVerifiedItem_originAuthor: an origin author name with no origin author email gets no mark, and a signed message whose shown author is an origin author of another email gets none.
func TestVerifiedItem_originAuthor(t *testing.T) {
	for _, tt := range []struct{ name, fields string }{
		{"an origin name with no origin email", "origin-author-name=\"Carol\"; origin-platform=\"github\"; "},
		{"an origin author of another email", "origin-author-name=\"Carol\"; origin-author-email=\"carol@example.test\"; "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			insertVersion(t, markRepo, "a10000000001", "Ann", "ann@example.test", issueMessage(tt.fields), true, "ann@example.test")
			if got := VerifiedItem(protocol.CommitKey{RepoURL: markRepo, Hash: "a10000000001"}); got != (ItemMarks{}) {
				t.Errorf("VerifiedItem() = %+v, want no mark", got)
			}
		})
	}
}

// corpusVersion is a version of a case of marks.json.
type corpusVersion struct {
	Sha     string `json:"sha"`
	Author  string `json:"author"`
	Email   string `json:"email"`
	Message string `json:"message"`
}

// TestVerifiedItem_equalsResolve: for each case of marks.json, VerifiedItem on the cache rows of the case gives the marks of resolve.Marks on the entries of the same rows.
func TestVerifiedItem_equalsResolve(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "resolve", "testdata", "corpus", "marks.json"))
	if err != nil {
		t.Fatalf("read marks.json: %v", err)
	}
	var cases []struct {
		Name string `json:"name"`
		In   struct {
			First    corpusVersion     `json:"first"`
			Shown    *corpusVersion    `json:"shown"`
			Attested map[string]string `json:"attested"`
		} `json:"in"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("parse marks.json: %v", err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			setupTestCache(t)
			versions := []corpusVersion{c.In.First}
			if c.In.Shown != nil {
				versions = append(versions, *c.In.Shown)
			}
			entries := make([]resolve.Entry, len(versions))
			for i, v := range versions {
				bound, signed := c.In.Attested[v.Sha]
				insertVersion(t, markRepo, v.Sha[:12], v.Author, v.Email, v.Message, signed, bound)
				entries[i] = cache.CommitEntry(cache.Commit{Hash: v.Sha[:12], AuthorName: v.Author, AuthorEmail: v.Email, Message: v.Message})
			}
			attested := func(hash string) string {
				for sha, email := range c.In.Attested {
					if len(sha) >= 12 && sha[:12] == hash {
						return email
					}
				}
				return ""
			}
			author, editor, adopter := resolve.Marks(entries[0], entries[len(entries)-1], attested)
			got := VerifiedItem(protocol.CommitKey{RepoURL: markRepo, Hash: c.In.First.Sha[:12]})
			if (got.Author != "") != author || (got.Editor != "") != editor || (got.Adopter != "") != adopter {
				t.Errorf("VerifiedItem() = %+v, resolve.Marks() = %v, %v, %v", got, author, editor, adopter)
			}
		})
	}
}

// markFixture inserts items of each rule in two repositories and returns their keys.
func markFixture(t *testing.T) []protocol.CommitKey {
	t.Helper()
	const other = protocol.RepoID("https://example.test/team/other")
	insertVersion(t, markRepo, "a10000000001", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
	insertVersion(t, markRepo, "a10000000002", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
	insertVersion(t, markRepo, "a20000000002", "Bob", "bob@example.test", editMessage("a10000000002"), true, "bob@example.test")
	insertVersion(t, markRepo, "a10000000003", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
	insertVersion(t, markRepo, "a20000000003", "Bob", "bob@example.test", editMessage("a10000000003"), false, "")
	insertVersion(t, markRepo, "c10000000001", "Maintainer", "maint@example.test", copyMessage("https://example.test/ann/fork#commit:0a0000000001@gitmsg/pm"), true, "maint@example.test")
	insertVersion(t, other, "b10000000001", "Bob", "bob@example.test", issueMessage(""), true, "bob@example.test")
	insertVersion(t, other, "b10000000002", "Carol", "carol@example.test", issueMessage(""), false, "")
	return []protocol.CommitKey{
		{RepoURL: markRepo, Hash: "a10000000001"}, {RepoURL: markRepo, Hash: "a10000000002"}, {RepoURL: markRepo, Hash: "a10000000003"},
		{RepoURL: markRepo, Hash: "c10000000001"}, {RepoURL: other, Hash: "b10000000001"}, {RepoURL: other, Hash: "b10000000002"},
		{RepoURL: markRepo, Hash: "ffff00000001"},
	}
}

// TestVerifiedItemBatch_equalsTheSingleForm: the batch form gives each item of two repositories the marks of the single form.
func TestVerifiedItemBatch_equalsTheSingleForm(t *testing.T) {
	setupTestCache(t)
	keys := markFixture(t)
	batch := VerifiedItemBatch(keys)
	marked := 0
	for _, key := range keys {
		single := VerifiedItem(key)
		if batch[key] != single {
			t.Errorf("%s: batch %+v, single %+v", key.Hash, batch[key], single)
		}
		if single != (ItemMarks{}) {
			marked++
		}
	}
	if marked != 4 {
		t.Errorf("%d items have a mark, want 4", marked)
	}
}

// TestVerifiedItemBatch_oneStatement: a list of 50 items of one repository and 10 of another runs one statement for each repository.
func TestVerifiedItemBatch_oneStatement(t *testing.T) {
	setupTestCache(t)
	const other = protocol.RepoID("https://example.test/team/other")
	keys := make([]protocol.CommitKey, 0, 60)
	for i := range 60 {
		repo := markRepo
		if i >= 50 {
			repo = other
		}
		hash := fmt.Sprintf("d1%010x", i)
		insertVersion(t, repo, hash, "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
		keys = append(keys, protocol.CommitKey{RepoURL: repo, Hash: hash})
	}
	db := cache.DB()
	db.SetMaxIdleConns(0)
	defer db.SetMaxIdleConns(16)
	before := db.Stats().MaxIdleClosed
	marks := VerifiedItemBatch(keys)
	if statements := db.Stats().MaxIdleClosed - before; statements != 2 {
		t.Errorf("VerifiedItemBatch ran %d statements, want 2", statements)
	}
	if len(marks) != 60 || marks[keys[59]].Author != "ann@example.test" {
		t.Errorf("VerifiedItemBatch gave %d items, the last %+v, want 60 with the author mark", len(marks), marks[keys[59]])
	}
}

// TestVerifiedItem_editWithNoRowHasNoMark: an item whose resolved edit has no row in the cache has no mark, in the single and the batch form, and not the mark of its first version.
func TestVerifiedItem_editWithNoRowHasNoMark(t *testing.T) {
	setupTestCache(t)
	insertVersion(t, markRepo, "a10000000001", "Ann", "ann@example.test", issueMessage(""), true, "ann@example.test")
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET resolved_edit_repo_url = repo_url, resolved_edit_hash = 'a20000000009', resolved_edit_branch = branch WHERE hash = 'a10000000001'`)
		return err
	}); err != nil {
		t.Fatalf("set the resolved edit: %v", err)
	}
	key := protocol.CommitKey{RepoURL: markRepo, Hash: "a10000000001"}
	if got := VerifiedItem(key); got != (ItemMarks{}) {
		t.Errorf("VerifiedItem() = %+v, want no mark", got)
	}
	if got := VerifiedItemBatch([]protocol.CommitKey{key})[key]; got != (ItemMarks{}) {
		t.Errorf("VerifiedItemBatch() = %+v, want no mark", got)
	}
}
