// declines_test.go - Syncing a fork's published decline markers into the local
// decline table (the reciprocal decline signal).
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestSyncForkDeclines_refOfAnOlderBinary checks that a decline ref under the name that an older binary derived from the full reference text still counts, by its subject, for the repository and the hash of the proposal.
func TestSyncForkDeclines_refOfAnOlderBinary(t *testing.T) {
	setupTestCache(t)
	dir := t.TempDir()
	for _, args := range [][]string{{"init"}, {"config", "user.email", "t@test.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	hash := URLHash("https://github.com/alice/repo")
	proposalRef := "https://github.com/bob/repo#commit:abc123def456@feature/x"
	commitHash, err := git.CreateCommitTree(dir, proposalRef+"\n", "")
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	old := sha256.Sum256([]byte(proposalRef))
	if err := git.WriteRef(dir, ForkDataRefPrefix+hash+"/declines/"+hex.EncodeToString(old[:6]), commitHash); err != nil {
		t.Fatalf("write ref: %v", err)
	}
	syncForkDeclines(dir, hash)
	if declined, err := cache.HasDecline(protocol.CommitKey{RepoURL: "https://github.com/bob/repo", Hash: "abc123def456"}); err != nil || !declined {
		t.Errorf("HasDecline() = %v, %v; want the decline of the older ref", declined, err)
	}
}

func TestSyncForkDeclines(t *testing.T) {
	setupTestCache(t)
	dir := t.TempDir()
	if _, err := git.ExecGit(dir, []string{"init"}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.email", "t@test.com"}); err != nil {
		t.Fatalf("config: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.name", "T"}); err != nil {
		t.Fatalf("config: %v", err)
	}

	// Simulate a fetched fork decline marker: a commit whose subject is the
	// declined proposal's ref, under refs/forks/<hash>/declines/.
	hash := URLHash("https://github.com/alice/repo")
	proposalRef := "https://github.com/bob/repo#commit:abc123def456@gitmsg/pm"
	commitHash, err := git.CreateCommitTree(dir, proposalRef+"\n", "")
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	if err := git.WriteRef(dir, ForkDataRefPrefix+hash+"/declines/x", commitHash); err != nil {
		t.Fatalf("write ref: %v", err)
	}

	syncForkDeclines(dir, hash)

	declined, err := cache.HasDecline(protocol.CommitKey{RepoURL: "https://github.com/bob/repo", Hash: "abc123def456"})
	if err != nil {
		t.Fatalf("HasDecline: %v", err)
	}
	if !declined {
		t.Error("expected the fork's published decline to be recorded locally")
	}
}

// TestSyncForkDeclines_refKey checks that a decline subject whose hint ParseRef refuses names the proposal by resolve.RefKey.
func TestSyncForkDeclines_refKey(t *testing.T) {
	setupTestCache(t)
	dir := t.TempDir()
	for _, args := range [][]string{{"init"}, {"config", "user.email", "t@test.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	hash := URLHash("https://github.com/alice/repo")
	commitHash, err := git.CreateCommitTree(dir, "https://github.com/bob/repo#commit:abc123def456@feature+x\n", "")
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	if err := git.WriteRef(dir, ForkDataRefPrefix+hash+"/declines/x", commitHash); err != nil {
		t.Fatalf("write ref: %v", err)
	}
	syncForkDeclines(dir, hash)
	if declined, err := cache.HasDecline(protocol.CommitKey{RepoURL: "https://github.com/bob/repo", Hash: "abc123def456"}); err != nil || !declined {
		t.Errorf("HasDecline() = %v, %v, want the decline of the proposal", declined, err)
	}
}
