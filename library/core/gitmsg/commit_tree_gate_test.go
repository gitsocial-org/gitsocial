// commit_tree_gate_test.go - The gate that keeps each tree commit in git.CommitTree
package gitmsg

import (
	"slices"
	"strings"
	"testing"
)

// TestLibrary_oneCommitTree: in the non-test source of the library and the CLI, outside the fixtures of internal/testutil, the literal commit-tree is one time, in git.CommitTree, so each tree commit has a signing value.
func TestLibrary_oneCommitTree(t *testing.T) {
	var got []string
	for _, place := range literalPlaces(t, nil, "commit-tree")["commit-tree"] {
		if !strings.HasPrefix(place, "library/internal/testutil/") {
			got = append(got, place)
		}
	}
	if want := []string{gitPkg + "/commit_tree.go:CommitTree"}; !slices.Equal(got, want) {
		t.Errorf("commit-tree is at %v, want only %v: write a tree commit with git.CommitTree", got, want)
	}
}
