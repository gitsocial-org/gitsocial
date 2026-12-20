// commit_tree_test.go - Tests for the one writer of a tree commit
package git

import (
	"errors"
	"testing"
)

// TestCommitTree_needsASigningValue: a tree commit with no signing value is an error and writes no object.
func TestCommitTree_needsASigningValue(t *testing.T) {
	dir := initTestRepo(t)
	hash, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Message: "no signing"})
	if !errors.Is(err, ErrGitCommit) || hash != "" {
		t.Fatalf("CommitTree() = %q, %v, want ErrGitCommit and no hash", hash, err)
	}
}
