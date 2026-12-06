// scope_test.go - Tests that a typed repository of a scope or a filter finds the repository that it names
package search

import (
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestSearch_typedRepositoryNamesItsIdentity: a repo: filter with another spelling of the repository finds its items; the CLI reads the --scope and --repo texts (TestSearchScope_readsEachForm).
func TestSearch_typedRepositoryNamesItsIdentity(t *testing.T) {
	seedCorpus(t)
	const typed = "https://GitHub.com/u/r.git/"
	want := []string{hashIssueOpen, hashPullRequest, hashRelease}
	sort.Strings(want)
	cases := map[string]Params{
		"repo: query filter": {Query: "label:ui repo:" + typed},
	}
	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := Search(gitmsg.ReadWorkspace(t.TempDir()), params)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			var got []string
			for _, item := range result.Results {
				got = append(got, item.Hash)
			}
			sort.Strings(got)
			if !slices.Equal(got, want) {
				t.Errorf("Search(%+v) = %v, want %v", params, got, want)
			}
		})
	}
}

// TestSearch_filterWithARegisteredFork: a repo: filter, the repository parameter and a list: filter find their items when the workspace has a registered fork; a repo: that names no repository gives no row.
func TestSearch_filterWithARegisteredFork(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const workspace, fork, other = "https://example.com/team/app", "https://example.com/bob/app", "https://example.com/carol/lib"
	seedTextCommit(t, workspace, "aaaaaaaaaaaa1111", "A needle of the workspace")
	seedTextCommit(t, fork, "bbbbbbbbbbbb2222", "A needle of the fork")
	seedTextCommit(t, other, "cccccccccccc3333", "A needle of another repository")
	dir := t.TempDir()
	at := time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)
	if err := cache.InsertList(cache.CachedList{ID: "team", Name: "Mates", Version: "0.1.0", GitDir: dir, CreatedAt: at, UpdatedAt: at,
		Repositories: []cache.ListRepository{{ListID: "team", RepoURL: other, Branch: "main", AddedAt: at}}}); err != nil {
		t.Fatal(err)
	}
	ws := gitmsg.Workspace{Dir: dir, Root: dir, CommonDir: dir, RepoURL: workspace, Forks: []protocol.RepoID{fork}}
	for _, tt := range []struct {
		name   string
		params Params
		want   []string
	}{
		{"repo: of a URL", Params{Query: "needle repo:" + other}, []string{other}},
		{"repo:my", Params{Query: "needle repo:my"}, []string{workspace}},
		{"the repository parameter", Params{Query: "needle", Repos: []protocol.RepoID{other}}, []string{other}},
		{"the list parameter", Params{Query: "needle", List: "Mates"}, []string{other}},
		{"list: by ID", Params{Query: "needle list:team"}, []string{other}},
		{"list: by name", Params{Query: "needle list:Mates"}, []string{other}},
		{"repo: that names no repository", Params{Query: "needle repo:https://tok@"}, nil},
		{"the list parameter wins over list:", Params{Query: "needle list:nosuch", List: "team"}, []string{other}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Search(ws, tt.params)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			var got []string
			for _, r := range result.Results {
				got = append(got, string(r.RepoURL))
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("repositories of %+v = %v, want %v", tt.params, got, tt.want)
			}
		})
	}
}
