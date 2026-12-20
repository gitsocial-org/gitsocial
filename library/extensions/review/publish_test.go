// publish_test.go - Tests for the code branches a push publishes
package review

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestCodeBranchesToPush_openHeadsOnly asserts an open pull request head with unpushed commits is published and a closed one is not.
func TestCodeBranchesToPush_openHeadsOnly(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	if _, err := git.ExecGit(dir, []string{"checkout", "-b", "open-head"}); err != nil {
		t.Fatalf("checkout open-head: %v", err)
	}
	commitFile(t, dir, "open.txt", "one\n", "open head work")
	if _, err := git.ExecGit(dir, []string{"checkout", "main"}); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"checkout", "-b", "closed-head"}); err != nil {
		t.Fatalf("checkout closed-head: %v", err)
	}
	commitFile(t, dir, "closed.txt", "one\n", "closed head work")
	if _, err := git.ExecGit(dir, []string{"checkout", "main"}); err != nil {
		t.Fatalf("checkout main: %v", err)
	}

	open := CreatePR(gitmsg.ReadWorkspace(dir), "Open work", "", CreatePROptions{Base: "main", Head: "open-head"})
	if !open.Success {
		t.Fatalf("CreatePR(open) failed: %s", open.Error.Message)
	}
	closed := CreatePR(gitmsg.ReadWorkspace(dir), "Closed work", "", CreatePROptions{Base: "main", Head: "closed-head"})
	if !closed.Success {
		t.Fatalf("CreatePR(closed) failed: %s", closed.Error.Message)
	}
	if res := ClosePR(gitmsg.ReadWorkspace(dir), closed.Data.ID); !res.Success {
		t.Fatalf("ClosePR() failed: %s", res.Error.Message)
	}

	branches, err := CodeBranchesToPush(gitmsg.ReadWorkspace(dir), "origin")
	if err != nil {
		t.Fatalf("CodeBranchesToPush() error = %v", err)
	}
	if branches["open-head"] != 1 {
		t.Errorf("open-head = %d unpushed commits, want 1; push set = %v", branches["open-head"], branches)
	}
	if _, ok := branches["closed-head"]; ok {
		t.Errorf("closed-head is in the push set %v, want it left out", branches)
	}
}

// TestCodeBranchesToPush_contentBranchIsNoDefault asserts that an origin HEAD that names a gitmsg/* branch does not put that branch in the push set, and main is sent as the default branch.
func TestCodeBranchesToPush_contentBranchIsNoDefault(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	for _, args := range [][]string{
		{"branch", "gitmsg/social"},
		{"update-ref", "refs/remotes/origin/main", "main"},
		{"update-ref", "refs/remotes/origin/gitmsg/social", "main"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gitmsg/social"},
	} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	commitFile(t, dir, "code.txt", "one\n", "code work")
	if _, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "a post", Signing: git.Unsigned}); err != nil {
		t.Fatalf("commit a post: %v", err)
	}
	branches, err := CodeBranchesToPush(gitmsg.ReadWorkspace(dir), "origin")
	if err != nil {
		t.Fatalf("CodeBranchesToPush() error = %v", err)
	}
	if _, ok := branches["gitmsg/social"]; ok {
		t.Errorf("gitmsg/social is in the push set %v, want it left out", branches)
	}
	if branches["main"] != 1 {
		t.Errorf("main = %d unpushed commits, want 1; push set = %v", branches["main"], branches)
	}
}

// TestCodeBranchesToPush_noGuessedDefault asserts that with no known default branch, a checked-out branch that is ahead is not in the push set.
func TestCodeBranchesToPush_noGuessedDefault(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	for _, args := range [][]string{
		{"branch", "-m", "develop"},
		{"update-ref", "refs/remotes/origin/develop", "develop"},
		{"checkout", "-q", "-b", "topic"},
	} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	commitFile(t, dir, "topic.txt", "one\n", "topic work")
	branches, err := CodeBranchesToPush(gitmsg.ReadWorkspace(dir), "origin")
	if err != nil {
		t.Fatalf("CodeBranchesToPush() error = %v", err)
	}
	if len(branches) != 0 {
		t.Errorf("push set = %v, want no branch: the checked-out topic is no default branch", branches)
	}
}
