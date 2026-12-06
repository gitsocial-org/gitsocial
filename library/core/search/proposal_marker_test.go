// proposal_marker_test.go - Tests that a search reads the proposal marker by the repository and the hash of an edit
package search

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestSearch_proposalMarkerByRepositoryAndHash checks that an acceptance or a decline recorded before its proposal arrives clears the proposal marker of a search result, and that a proposal with no marker keeps it.
func TestSearch_proposalMarkerByRepositoryAndHash(t *testing.T) {
	seedCorpus(t)
	const fork = "https://github.com/f/r"
	for _, edit := range []string{"abababababab", "cdcdcdcdcdcd"} {
		key := protocol.CommitKey{RepoURL: fork, Hash: edit}
		record := cache.RecordAcceptance
		if edit == "cdcdcdcdcdcd" {
			record = cache.RecordDecline
		}
		if err := record(key); err != nil {
			t.Fatalf("record a marker of %s: %v", edit, err)
		}
	}
	for edit, canonical := range map[string]string{"abababababab": hashIssueOpen, "cdcdcdcdcdcd": hashIssueClosed, "efefefefefef": hashPullRequest} {
		execTestSQL(t, `INSERT INTO core_commits_version (edit_repo_url, edit_hash, edit_branch, canonical_repo_url, canonical_hash, canonical_branch) VALUES (?, ?, 'main', ?, ?, 'main')`,
			fork, edit, testRepoURL, canonical)
	}
	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	want := map[string]bool{hashIssueOpen: false, hashIssueClosed: false, hashPullRequest: true}
	for _, it := range items {
		if marked, ok := want[it.Hash]; ok && it.HasProposedEdits != marked {
			t.Errorf("the proposal marker of %s = %v, want %v", it.Hash, it.HasProposedEdits, marked)
		}
	}
}
