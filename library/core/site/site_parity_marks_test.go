// site_parity_marks_test.go - The pinned fixture of the marks: the pass writes its artifact and identity.VerifiedItem gives its marks
package site

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// parityMarks is the section marks of the parity fixtures: the commits with their cache rows, the artifact of the pass and the marks of each item.
type parityMarks struct {
	Pusher  string `json:"pusher"`
	Today   string `json:"today"`
	Commits []struct {
		Name, Sha, Author, Email, Message, Bound string
		Time                                     int64
		Signed                                   bool
	} `json:"commits"`
	Artifact siteMarks `json:"artifact"`
	Items    []struct {
		Name, First, Author, Editor, Adopter string
	} `json:"items"`
}

// TestParityMarks asserts that the pass writes the pinned artifact from the pinned cache rows and that identity.VerifiedItem gives the pinned marks; unit_parity.js asserts that the app gives the same marks from the pinned artifact.
func TestParityMarks(t *testing.T) {
	f := loadParityFixtures(t).Marks
	if len(f.Commits) == 0 || len(f.Items) == 0 || f.Pusher != marksPusher {
		t.Fatalf("the marks of the parity fixtures are empty or name another pusher than %s", marksPusher)
	}
	testutil.OpenTempCache(t, "")
	dir, _ := marksRepo(t)
	marksGit(t, dir, "", "hash-object", "-t", "tree", "-w", "--stdin")
	refs := map[string]string{}
	for i, c := range f.Commits {
		text := fmt.Sprintf("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor %[1]s <%[2]s> %[3]d +0000\ncommitter %[1]s <%[2]s> %[3]d +0000\n\n%[4]s\n", c.Author, c.Email, c.Time, c.Message)
		if sha := marksGit(t, dir, text, "hash-object", "-t", "commit", "-w", "--stdin"); sha != c.Sha {
			t.Fatalf("%s: git gives %s, the fixture %s", c.Name, sha, c.Sha)
		}
		refs[fmt.Sprintf("refs/heads/c%d", i)] = c.Sha
		row := cache.Commit{Hash: c.Sha[:12], RepoURL: marksRepoURL, Branch: "gitmsg/pm", AuthorName: c.Author, AuthorEmail: c.Email, Message: c.Message, Timestamp: time.Unix(c.Time, 0).UTC()}
		if c.Signed {
			testutil.SignedCommit(t, row, c.Bound)
		} else if err := cache.InsertCommits([]cache.Commit{row}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	attestations, err := identity.Attestations(marksRepoURL)
	if err != nil {
		t.Fatalf("Attestations: %v", err)
	}
	facts := map[string]Mark{}
	for hash, a := range attestations {
		facts[hash] = Mark{Email: a.Email, Source: string(a.Source), Host: a.Host, Denied: a.Denied}
	}
	client, _ := testClient(t)
	var notes []string
	if got := runMarks(t, marksInputs(client, dir, refs, facts, f.Today, &notes)); len(got) != 0 {
		t.Fatalf("notes = %v", got)
	}
	_, raw, err := readSiteMarks(client, "")
	if err != nil {
		t.Fatalf("readSiteMarks: %v", err)
	}
	want, err := json.Marshal(f.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(want) {
		t.Errorf("the pass writes\n%s\nthe fixture\n%s", raw, want)
	}
	for _, item := range f.Items {
		got := identity.VerifiedItem(protocol.CommitKey{RepoURL: marksRepoURL, Hash: item.First[:12]})
		if got.Author != item.Author || got.Editor != item.Editor || got.Adopter != item.Adopter {
			t.Errorf("%s: VerifiedItem = %+v, want author %q, editor %q, adopter %q", item.Name, got, item.Author, item.Editor, item.Adopter)
		}
	}
}
