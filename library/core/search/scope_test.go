// scope_test.go - Tests that a typed repository of a scope or a filter finds the repository that it names
package search

import (
	"slices"
	"sort"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestSearch_typedRepositoryNamesItsIdentity: a repos: scope, a repository: scope and a repo: filter with another spelling of the repository find its items.
func TestSearch_typedRepositoryNamesItsIdentity(t *testing.T) {
	seedCorpus(t)
	const typed = "https://GitHub.com/u/r.git/"
	want := []string{hashIssueOpen, hashPullRequest, hashRelease}
	sort.Strings(want)
	cases := map[string]Params{
		"repos: scope":       {Query: "label:ui", Scope: "repos:https://example.com/other," + typed},
		"repository: scope":  {Query: "label:ui", Scope: "repository:" + typed},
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
