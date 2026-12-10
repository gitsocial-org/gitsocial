// shown_author_test.go - Tests that the author filter of a search reads the shown author
package search

import (
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestSearch_authorOfAnAdoptedCopy: author: finds an adopted copy by the author of its original and not by the adopter, and an origin email with no name by its handle.
func TestSearch_authorOfAnAdoptedCopy(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: testRepoURL, Branch: "main"}, "social", "post")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range commits {
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, c.Hash)
	}
	ws := gitmsg.ReadWorkspace(t.TempDir())
	for author, want := range map[string][]string{"ann": {commits[2].Hash}, "@bob": {commits[0].Hash}, "maint": {commits[1].Hash}} {
		result, err := Search(ws, Params{Repos: []protocol.RepoID{testRepoURL}, Author: author, Limit: 20})
		if err != nil {
			t.Fatalf("Search(author %q): %v", author, err)
		}
		var got []string
		for _, item := range result.Results {
			got = append(got, item.Hash)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("author %q = %v, want %v", author, got, want)
		}
	}
}

// TestSearch_adopterOfAnAdoptedCopy: a search result of a copy that shows its original carries its adopts field and its git author as Adopter, so a card verifies the original; another result has none.
func TestSearch_adopterOfAnAdoptedCopy(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	commits := testutil.ShownAuthorCommits(cache.Commit{RepoURL: testRepoURL, Branch: "main"}, "social", "post")
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range commits {
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, c.Hash)
	}
	result, err := Search(gitmsg.ReadWorkspace(t.TempDir()), Params{Repos: []protocol.RepoID{testRepoURL}, Limit: 20})
	if err != nil {
		t.Fatalf("Search(): %v", err)
	}
	for _, item := range result.Results {
		adopted := item.Hash == commits[2].Hash
		if adopted != (item.Adopts != "") || adopted != (item.Adopter != nil) || adopted && (item.Adopter.Name != "Maintainer" || item.Adopter.Email != "maint@example.test") {
			t.Errorf("%s: Adopts %q, Adopter %+v, want them only for the adopted copy, with the maintainer", item.Hash, item.Adopts, item.Adopter)
		}
	}
}
