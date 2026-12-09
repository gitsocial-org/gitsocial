// page_test.go - Tests for the page cut and the total of a search
package search

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestSearch_totalCountsTheRowsOfThePages checks that the total of an author filter is the count of the rows that the pages show, also for a value that the full-text index reads over a separator.
func TestSearch_totalCountsTheRowsOfThePages(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	seedCommit(t, "aaaaaaaaaaaa1111", "Alice", "alice@forge.example", "First post", "social", map[string]string{"type": "post"}, 0)
	execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, "aaaaaaaaaaaa1111")
	ws := gitmsg.ReadWorkspace(t.TempDir())
	for _, author := range []string{"alice", "alice.forge", "forge.example"} {
		result, err := Search(ws, Params{Repos: []protocol.RepoID{testRepoURL}, Author: author, Limit: 20})
		if err != nil {
			t.Fatalf("Search(author %q): %v", author, err)
		}
		if result.Total != len(result.Results) {
			t.Errorf("author %q: Total = %d, rows of the pages = %d", author, result.Total, len(result.Results))
		}
	}
}

// TestSearch_authorOfTwoWords checks that each word of an author value matches the author column, for the flag and a quoted flag value.
func TestSearch_authorOfTwoWords(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	seedCommit(t, "aaaaaaaaaaaa0001", "Alice Smith", "asmith@forge.example", "First post", "social", map[string]string{"type": "post"}, 0)
	seedCommit(t, "aaaaaaaaaaaa0002", "Alice Jones", "ajones@forge.example", "A post about smith", "social", map[string]string{"type": "post"}, 1)
	for _, h := range []string{"aaaaaaaaaaaa0001", "aaaaaaaaaaaa0002"} {
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, h)
	}
	ws := gitmsg.ReadWorkspace(t.TempDir())
	for _, p := range []Params{{Author: "alice smith"}, {Author: `"alice smith"`}} {
		p.Repos, p.Limit = []protocol.RepoID{testRepoURL}, 20
		result, err := Search(ws, p)
		if err != nil {
			t.Fatalf("Search(%+v): %v", p, err)
		}
		if result.Total != 1 || len(result.Results) != 1 || result.Results[0].Hash != "aaaaaaaaaaaa0001" {
			t.Errorf("author %q, query %q: total %d, rows %d, want only the row of Alice Smith", p.Author, p.Query, result.Total, len(result.Results))
		}
	}
}

// TestSearch_authorIsAWordPrefix checks that the author filter finds a word prefix of the name or the email with folded characters, and not a part in the middle of a word.
func TestSearch_authorIsAWordPrefix(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	seedCommit(t, "aaaaaaaaaaaa0001", "Alice Smith", "alice@forge.example", "First post", "social", map[string]string{"type": "post"}, 0)
	seedCommit(t, "aaaaaaaaaaaa0002", "Ñandú Pérez", "np@forge.example", "Second post", "social", map[string]string{"type": "post"}, 1)
	for _, h := range []string{"aaaaaaaaaaaa0001", "aaaaaaaaaaaa0002"} {
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, h)
	}
	ws := gitmsg.ReadWorkspace(t.TempDir())
	for author, want := range map[string]int{"al": 1, "@alice": 1, "nandu": 1, "perez": 1, "lice": 0} {
		result, err := Search(ws, Params{Repos: []protocol.RepoID{testRepoURL}, Author: author, Limit: 20})
		if err != nil {
			t.Fatalf("Search(author %q): %v", author, err)
		}
		if len(result.Results) != want || result.Total != want {
			t.Errorf("author %q: rows %d, total %d, want %d", author, len(result.Results), result.Total, want)
		}
	}
}
