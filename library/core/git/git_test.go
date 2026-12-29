// git_test.go - Tests for git package operations
package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

var baseRepoDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "git-test-base-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	Init(dir, "main")
	ExecGit(dir, []string{"config", "user.email", "test@test.com"})
	ExecGit(dir, []string{"config", "user.name", "Test User"})
	CreateCommit(dir, CommitOptions{Message: "Initial commit", AllowEmpty: true})
	baseRepoDir = dir
	os.Exit(m.Run())
}

// cloneFixture copies the base repo into a t.TempDir() via cp -a.
func cloneFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	cmd := exec.Command("cp", "-a", baseRepoDir+"/.", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cloneFixture: %v: %s", err, out)
	}
	return dst
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	return cloneFixture(t)
}

func TestIsRepository(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	if IsRepository(tmpDir) {
		t.Error("Expected non-repo dir to return false")
	}

	err := Init(tmpDir, "main")
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	if !IsRepository(tmpDir) {
		t.Error("Expected initialized repo to return true")
	}
}

func TestInit(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	err := Init(tmpDir, "main")
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	gitDir := filepath.Join(tmpDir, ".git")
	if _, err := os.Stat(gitDir); os.IsNotExist(err) {
		t.Error("Expected .git directory to exist")
	}
}

func TestCreateCommit(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	err := Init(tmpDir, "main")
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	ExecGit(tmpDir, []string{"config", "user.email", "test@test.com"})
	ExecGit(tmpDir, []string{"config", "user.name", "Test User"})

	hash, err := CreateCommit(tmpDir, CommitOptions{
		Message:    "Initial commit",
		AllowEmpty: true,
	})
	if err != nil {
		t.Fatalf("CreateCommit failed: %v", err)
	}

	if len(hash) != 12 {
		t.Errorf("Expected 12-char hash, got %d chars: %s", len(hash), hash)
	}
}

func TestGetCurrentBranch(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	err := Init(tmpDir, "main")
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	ExecGit(tmpDir, []string{"config", "user.email", "test@test.com"})
	ExecGit(tmpDir, []string{"config", "user.name", "Test User"})

	_, err = CreateCommit(tmpDir, CommitOptions{
		Message:    "Initial commit",
		AllowEmpty: true,
	})
	if err != nil {
		t.Fatalf("CreateCommit failed: %v", err)
	}

	branch, err := GetCurrentBranch(tmpDir)
	if err != nil {
		t.Fatalf("GetCurrentBranch failed: %v", err)
	}

	if branch != "main" {
		t.Errorf("Expected 'main', got '%s'", branch)
	}
}

func TestGitError(t *testing.T) {
	t.Parallel()
	err := &GitError{
		Op:     "git status",
		Err:    ErrGitExec,
		Stderr: "fatal: not a git repository",
		Code:   128,
	}

	msg := err.Error()
	if msg != "git status: fatal: not a git repository" {
		t.Errorf("Unexpected error message: %s", msg)
	}
}

func TestGitError_noStderr(t *testing.T) {
	t.Parallel()
	err := &GitError{Op: "git push", Err: ErrGitExec}
	if err.Error() != "git push: run git command" {
		t.Errorf("Error() = %q", err.Error())
	}
}

func TestGitError_noErr(t *testing.T) {
	t.Parallel()
	err := &GitError{Op: "git push"}
	if err.Error() != "git push: unknown error" {
		t.Errorf("Error() = %q", err.Error())
	}
}

func TestGitError_unwrap(t *testing.T) {
	t.Parallel()
	inner := ErrGitExec
	err := &GitError{Op: "test", Err: inner}
	if err.Unwrap() != inner {
		t.Error("Unwrap() should return inner error")
	}
}

func TestGetRootDir(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	root, err := GetRootDir(dir)
	if err != nil {
		t.Fatalf("GetRootDir() error = %v", err)
	}
	if root == "" {
		t.Error("GetRootDir() returned empty string")
	}
}

func TestGetCommits(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	CreateCommit(dir, CommitOptions{Message: "Second commit", AllowEmpty: true})

	commits, err := GetCommits(dir, &GetCommitsOptions{Branch: "main", Limit: 10})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) < 2 {
		t.Errorf("len(commits) = %d, want >= 2", len(commits))
	}
}

func TestGetCommits_withLimit(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	CreateCommit(dir, CommitOptions{Message: "Second", AllowEmpty: true})
	CreateCommit(dir, CommitOptions{Message: "Third", AllowEmpty: true})

	commits, err := GetCommits(dir, &GetCommitsOptions{Branch: "main", Limit: 1})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) != 1 {
		t.Errorf("len(commits) = %d, want 1 (limited)", len(commits))
	}
}

func TestGetCommit(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	hash, _ := CreateCommit(dir, CommitOptions{Message: "Test message", AllowEmpty: true})

	commit, err := GetCommit(dir, hash)
	if err != nil {
		t.Fatalf("GetCommit() error = %v", err)
	}
	if commit == nil {
		t.Fatal("GetCommit() returned nil")
	}
	if commit.Message == "" {
		t.Error("Message should not be empty")
	}
}

func TestGetCommitMessage(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	hash, _ := CreateCommit(dir, CommitOptions{Message: "Specific message", AllowEmpty: true})

	msg, err := GetCommitMessage(dir, hash)
	if err != nil {
		t.Fatalf("GetCommitMessage() error = %v", err)
	}
	if msg != "Specific message" {
		t.Errorf("GetCommitMessage() = %q, want %q", msg, "Specific message")
	}
}

func TestReadRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	val, err := ReadRef(dir, "HEAD")
	if err != nil {
		t.Fatalf("ReadRef() error = %v", err)
	}
	if val == "" {
		t.Error("ReadRef(HEAD) should not be empty")
	}
}

func TestWriteRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	head, _ := ReadRef(dir, "HEAD")
	err := WriteRef(dir, "refs/test/custom", head)
	if err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}

	val, _ := ReadRef(dir, "refs/test/custom")
	if val != head {
		t.Errorf("ReadRef() = %q, want %q", val, head)
	}
}

func TestWriteRefFrom_staleOldValue(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	first, _ := CreateCommitTree(dir, "first", "")
	second, _ := CreateCommitTree(dir, "second", first)
	third, _ := CreateCommitTree(dir, "third", second)
	const ref = "refs/test/state"
	if err := WriteRefFrom(dir, ref, first, ""); err != nil {
		t.Fatalf("WriteRefFrom() of an absent ref error = %v", err)
	}
	if err := WriteRefFrom(dir, ref, second, first); err != nil {
		t.Fatalf("WriteRefFrom() error = %v", err)
	}

	if err := WriteRefFrom(dir, ref, third, first); err == nil {
		t.Error("WriteRefFrom() with a stale old value error = nil, want an error")
	}
	if err := WriteRefFrom(dir, ref, third, ""); err == nil {
		t.Error("WriteRefFrom() with an empty old value on a present ref error = nil, want an error")
	}
	if val, _ := ReadRef(dir, ref); !strings.HasPrefix(second, val) {
		t.Errorf("ReadRef() = %q, want %q", val, second)
	}
}

func TestBranchExists(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	if !BranchExists(dir, "main") {
		t.Error("BranchExists(main) should be true")
	}
	if BranchExists(dir, "nonexistent") {
		t.Error("BranchExists(nonexistent) should be false")
	}
}

func TestListLocalBranches(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	branches, err := ListLocalBranches(dir)
	if err != nil {
		t.Fatalf("ListLocalBranches() error = %v", err)
	}
	if len(branches) == 0 {
		t.Error("ListLocalBranches() returned empty")
	}
	found := false
	for _, b := range branches {
		if b == "main" {
			found = true
		}
	}
	if !found {
		t.Errorf("ListLocalBranches() = %v, missing 'main'", branches)
	}
}

func TestDeleteRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	head, _ := ReadRef(dir, "HEAD")
	WriteRef(dir, "refs/test/todelete", head)

	if err := DeleteRef(dir, "refs/test/todelete"); err != nil {
		t.Fatalf("DeleteRef() error = %v", err)
	}

	_, err := ReadRef(dir, "refs/test/todelete")
	if err == nil {
		t.Error("ReadRef should fail after DeleteRef")
	}
}

func TestExecGit(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	result, err := ExecGit(dir, []string{"status"})
	if err != nil {
		t.Fatalf("ExecGit() error = %v", err)
	}
	if result.Stdout == "" {
		t.Error("ExecGit(status) should produce output")
	}
}

func TestExecGitContext(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	result, err := ExecGitContext(context.Background(), dir, []string{"status"})
	if err != nil {
		t.Fatalf("ExecGitContext() error = %v", err)
	}
	if result.Stdout == "" {
		t.Error("ExecGitContext(status) should produce output")
	}
}

func TestExecGitContext_withTimeout(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := ExecGitContext(ctx, dir, []string{"status"})
	if err != nil {
		t.Fatalf("ExecGitContext() with timeout error = %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
}

func TestExecGit_errorCode(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	_, err := ExecGit(dir, []string{"log", "--invalid-flag-xyz"})
	if err == nil {
		t.Fatal("ExecGit() should error for invalid flag")
	}
	var gitErr *GitError
	if !errors.As(err, &gitErr) {
		t.Fatalf("expected GitError, got %T", err)
	}
	if gitErr.Code == 0 {
		t.Error("GitError.Code should be non-zero")
	}
}

func TestCreateCommitTree(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	hash, err := CreateCommitTree(dir, "test message", "")
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
}

func TestCreateCommitTree_withParent(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	head, _ := ReadRef(dir, "HEAD")

	// Resolve to full hash for parent
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	fullHash := result.Stdout

	hash, err := CreateCommitTree(dir, "child commit", fullHash)
	if err != nil {
		t.Fatalf("CreateCommitTree() with parent error = %v", err)
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
}

func TestCreateCommitOnBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	hash, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "feature", Message: "feature commit", Signing: Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
	if !BranchExists(dir, "feature") {
		t.Error("feature branch should exist after CreateCommitOnBranch")
	}
}

func TestCreateCommitOnBranch_existingBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create first commit on branch
	hash1, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "feature", Message: "first", Signing: Unsigned})
	if err != nil {
		t.Fatalf("first CreateCommitOnBranch() error = %v", err)
	}

	// Create second commit (should have parent)
	hash2, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "feature", Message: "second", Signing: Unsigned})
	if err != nil {
		t.Fatalf("second CreateCommitOnBranch() error = %v", err)
	}
	if hash1 == hash2 {
		t.Error("second commit should have different hash")
	}
}

// treeOf lists the paths a commit's tree holds.
func treeOf(t *testing.T, dir, rev string) []string {
	t.Helper()
	result, err := ExecGit(dir, []string{"ls-tree", "-r", "--name-only", rev})
	if err != nil {
		t.Fatalf("ls-tree(%s) error = %v", rev, err)
	}
	return strings.Fields(result.Stdout)
}

// TestCreateCommitOnBranch_keepsTheBranchTree checks that a message commit leaves a code branch's files in place.
func TestCreateCommitOnBranch_keepsTheBranchTree(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, name := range []string{"README.md", "posts/first.md"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		if err := os.WriteFile(path, []byte("content\n"), 0644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
	}
	if _, err := CreateCommit(dir, CommitOptions{Message: "Add the blog"}); err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	before := treeOf(t, dir, "main")

	hash, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "main", Message: "A post", Signing: Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	after := treeOf(t, dir, hash)
	if len(after) != len(before) || len(after) != 2 {
		t.Fatalf("tree after = %v, want %v", after, before)
	}
	for i, path := range before {
		if after[i] != path {
			t.Errorf("tree after = %v, want %v", after, before)
		}
	}
}

// TestCreateCommitOnBranch_gitmsgBranchStaysEmpty checks that a gitmsg branch's commits still carry the empty tree.
func TestCreateCommitOnBranch_gitmsgBranchStaysEmpty(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	first, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "gitmsg/social", Message: "first", Signing: Unsigned})
	if err != nil {
		t.Fatalf("first CreateCommitOnBranch() error = %v", err)
	}
	second, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "gitmsg/social", Message: "second", Signing: Unsigned})
	if err != nil {
		t.Fatalf("second CreateCommitOnBranch() error = %v", err)
	}
	for _, hash := range []string{first, second} {
		tree, err := execGitSimple(dir, []string{"rev-parse", hash + "^{tree}"})
		if err != nil {
			t.Fatalf("rev-parse tree error = %v", err)
		}
		if strings.TrimSpace(tree) != EmptyTreeHash {
			t.Errorf("tree of %s = %s, want the empty tree", hash, strings.TrimSpace(tree))
		}
	}
}

func TestDefaultBranch_main(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "main" {
		t.Errorf("DefaultBranch() = %q, want main", branch)
	}
}

func TestDefaultBranch_featureCheckout(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if _, err := ExecGit(dir, []string{"switch", "-c", "feature/work"}); err != nil {
		t.Fatalf("switch error = %v", err)
	}

	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "main" {
		t.Errorf("DefaultBranch() = %q, want main (not the checked-out feature branch)", branch)
	}
}

func TestDefaultBranch_originHead(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if _, err := ExecGit(dir, []string{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/release"}); err != nil {
		t.Fatalf("symbolic-ref error = %v", err)
	}

	// origin's HEAD names no local branch (stale symref): main wins.
	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "main" {
		t.Errorf("DefaultBranch() = %q, want main (stale origin HEAD ignored)", branch)
	}

	if _, err := ExecGit(dir, []string{"branch", "release"}); err != nil {
		t.Fatalf("branch error = %v", err)
	}
	branch, err = DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "release" {
		t.Errorf("DefaultBranch() = %q, want release (origin's HEAD beats a local main)", branch)
	}
}

func TestGetMergeBase(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create a second branch from main
	ExecGit(dir, []string{"checkout", "-b", "feature"})
	CreateCommit(dir, CommitOptions{Message: "feature commit", AllowEmpty: true})
	ExecGit(dir, []string{"checkout", "main"})
	CreateCommit(dir, CommitOptions{Message: "main commit", AllowEmpty: true})

	base, err := GetMergeBase(dir, "main", "feature")
	if err != nil {
		t.Fatalf("GetMergeBase() error = %v", err)
	}
	if base == "" {
		t.Error("merge base should not be empty")
	}
}

func TestMergeBranches_fastForward(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create a branch from main and add commits
	ExecGit(dir, []string{"checkout", "-b", "feature"})
	CreateCommit(dir, CommitOptions{Message: "feature1", AllowEmpty: true})
	ExecGit(dir, []string{"checkout", "main"})

	// Fast-forward main to feature (main is ancestor of feature)
	hash, err := MergeBranches(dir, "main", "feature", Unsigned)
	if err != nil {
		t.Fatalf("MergeBranches() error = %v", err)
	}
	if hash == "" {
		t.Error("merge hash should not be empty")
	}
}

func TestMergeBranches_currentBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create diverged branches
	ExecGit(dir, []string{"checkout", "-b", "feature"})
	os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("feature"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "feature change"})

	ExecGit(dir, []string{"checkout", "main"})
	os.WriteFile(filepath.Join(dir, "main.txt"), []byte("main"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "main change"})

	// Merge feature into current branch (main)
	hash, err := MergeBranches(dir, "main", "feature", Unsigned)
	if err != nil {
		t.Fatalf("MergeBranches() error = %v", err)
	}
	if hash == "" {
		t.Error("merge hash should not be empty")
	}
}

func TestListRefs(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	head, _ := ReadRef(dir, "HEAD")
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	fullHash := result.Stdout

	WriteRef(dir, "refs/gitmsg/social/config", fullHash)
	WriteRef(dir, "refs/gitmsg/social/lists/following", fullHash)

	refs, err := ListRefs(dir, "social/")
	if err != nil {
		t.Fatalf("ListRefs() error = %v", err)
	}
	if len(refs) < 2 {
		t.Errorf("len(refs) = %d, want >= 2", len(refs))
	}
}

func TestListRefs_empty(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	refs, err := ListRefs(dir, "nonexistent/")
	if err != nil {
		t.Fatalf("ListRefs() error = %v", err)
	}
	if len(refs) != 0 {
		t.Errorf("len(refs) = %d, want 0", len(refs))
	}
}

func TestGetCommitRange(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	base, _ := ReadRef(dir, "HEAD")

	CreateCommit(dir, CommitOptions{Message: "second", AllowEmpty: true})
	CreateCommit(dir, CommitOptions{Message: "third", AllowEmpty: true})
	head, _ := ReadRef(dir, "HEAD")

	commits, err := GetCommitRange(dir, base, head)
	if err != nil {
		t.Fatalf("GetCommitRange() error = %v", err)
	}
	if len(commits) != 2 {
		t.Errorf("len(commits) = %d, want 2", len(commits))
	}
}

func TestGetUnpushedCommits(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// No remote tracking, should return empty map
	hashes, err := GetUnpushedCommits(dir, "main")
	if err != nil {
		t.Fatalf("GetUnpushedCommits() error = %v", err)
	}
	if len(hashes) != 0 {
		t.Errorf("len(hashes) = %d, want 0 (no remote)", len(hashes))
	}
}

func TestValidatePushPreconditions_noRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	err := ValidatePushPreconditions(dir, "origin", "main")
	if err == nil {
		t.Fatal("should error when no remote")
	}
	if !errors.Is(err, ErrGitRemote) {
		t.Errorf("error = %v, want ErrGitRemote", err)
	}
}

func TestValidatePushPreconditions_noBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/user/repo.git"})

	err := ValidatePushPreconditions(dir, "origin", "nonexistent")
	if err == nil {
		t.Fatal("should error when branch doesn't exist")
	}
	if !errors.Is(err, ErrBranch) {
		t.Errorf("error = %v, want ErrBranch", err)
	}
}

func TestValidatePushPreconditions_valid(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/user/repo.git"})

	// Should pass — branch exists, remote configured, not detached
	err := ValidatePushPreconditions(dir, "origin", "main")
	if err != nil {
		t.Errorf("ValidatePushPreconditions() error = %v", err)
	}
}

func TestGetCommits_all(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	CreateCommit(dir, CommitOptions{Message: "second", AllowEmpty: true})

	commits, err := GetCommits(dir, &GetCommitsOptions{All: true})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) < 2 {
		t.Errorf("len(commits) = %d, want >= 2", len(commits))
	}
}

func TestGetCommits_allLeavesOutStateRefs(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mainTip, _ := ReadRef(dir, "refs/heads/main")
	social, err := CreateCommitOnBranch(dir, BranchCommit{Branch: "gitmsg/social", Message: "a post", Signing: Unsigned})
	if err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	state := map[string]bool{}
	for _, ref := range []string{"refs/gitmsg/social/config", "refs/gitmsg/social/lists/a/_meta"} {
		hash, err := CreateCommitTree(dir, ref, "")
		if err != nil {
			t.Fatalf("CreateCommitTree() error = %v", err)
		}
		if err := WriteRef(dir, ref, hash); err != nil {
			t.Fatalf("WriteRef(%s) error = %v", ref, err)
		}
		state[shortHash(hash)] = true
	}

	commits, err := GetCommits(dir, &GetCommitsOptions{All: true})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	got := map[string]string{}
	for _, c := range commits {
		got[c.Hash] = c.Refname
		if state[c.Hash] || strings.HasPrefix(c.Refname, "refs/gitmsg/") {
			t.Errorf("GetCommits(All) has the state ref commit %s of %s", c.Hash, c.Refname)
		}
	}
	if got[mainTip] != "refs/heads/main" || got[social] != "refs/heads/gitmsg/social" {
		t.Errorf("GetCommits(All) = %v, want %s of refs/heads/main and %s of refs/heads/gitmsg/social", got, mainTip, social)
	}

	hashes, err := GetAllCommitHashes(dir)
	if err != nil {
		t.Fatalf("GetAllCommitHashes() error = %v", err)
	}
	for hash := range state {
		if hashes[hash] {
			t.Errorf("GetAllCommitHashes() has the state ref commit %s", hash)
		}
	}
	if !hashes[mainTip] || !hashes[social] {
		t.Errorf("GetAllCommitHashes() = %v, want %s and %s", hashes, mainTip, social)
	}

	withState, err := GetCommits(dir, &GetCommitsOptions{All: true, StateRefs: true})
	if err != nil {
		t.Fatalf("GetCommits(StateRefs) error = %v", err)
	}
	read := map[string]bool{}
	for _, c := range withState {
		read[c.Hash] = true
	}
	for hash := range state {
		if !read[hash] {
			t.Errorf("GetCommits(All, StateRefs) has no state ref commit %s", hash)
		}
	}
}

// TestGetAllCommitHashes_commitsOfTheWalk: the hash list and the sources hold the commits of the All walk, with no merge commit, no commit of a tag alone and no state ref commit.
func TestGetAllCommitHashes_commitsOfTheWalk(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	run := func(args ...string) {
		t.Helper()
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	run("checkout", "-q", "-b", "side")
	run("-c", "user.name=T", "-c", "user.email=t@t.com", "commit", "-q", "--allow-empty", "-m", "side")
	run("checkout", "-q", "main")
	run("-c", "user.name=T", "-c", "user.email=t@t.com", "merge", "-q", "--no-ff", "-m", "merge", "side")
	for _, ref := range []string{"refs/tags/only", "refs/gitmsg/social/config"} {
		hash, err := CreateCommitTree(dir, ref, "")
		if err != nil {
			t.Fatalf("CreateCommitTree() error = %v", err)
		}
		run("update-ref", ref, hash)
	}
	commits, err := GetCommits(dir, &GetCommitsOptions{All: true})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	hashes, err := GetAllCommitHashes(dir)
	if err != nil {
		t.Fatalf("GetAllCommitHashes() error = %v", err)
	}
	sources, err := GetCommitSources(dir)
	if err != nil {
		t.Fatalf("GetCommitSources() error = %v", err)
	}
	if len(hashes) != len(commits) || len(sources) != len(commits) {
		t.Errorf("GetAllCommitHashes() has %d and GetCommitSources() %d commits, want the %d of the walk", len(hashes), len(sources), len(commits))
	}
	for _, c := range commits {
		if !hashes[c.Hash] || sources[c.Hash] != c.Refname {
			t.Errorf("commit %s of %s: in the hash list = %v, source = %q", c.Hash, c.Refname, hashes[c.Hash], sources[c.Hash])
		}
	}
}

// commitSeparatorMessages adds a commit on HEAD for each message with a separator byte of the commit format, and returns the message of each short hash.
func commitSeparatorMessages(t *testing.T, dir string) map[string]string {
	t.Helper()
	messages := []string{"plain\n", "record\x1eseparator\n", "unit\x1fseparator\n", "both\x1e\x1fat\x1f\x1eonce\n", "\x1e\n"}
	want := map[string]string{}
	for _, message := range messages {
		cmd := exec.Command("git", "-c", "user.name=T", "-c", "user.email=t@t.com", "commit-tree", EmptyTreeHash, "-p", "HEAD")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(message)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		hash := strings.TrimSpace(string(out))
		if _, err := ExecGit(dir, []string{"update-ref", "HEAD", hash}); err != nil {
			t.Fatalf("update-ref: %v", err)
		}
		want[hash[:12]] = message
	}
	return want
}

// TestGetCommits_separatorBytesInTheMessage: a commit whose message holds a separator byte of the format is read, with its message and its ref.
func TestGetCommits_separatorBytesInTheMessage(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	want := commitSeparatorMessages(t, dir)
	all, err := GetCommits(dir, &GetCommitsOptions{All: true})
	if err != nil {
		t.Fatalf("GetCommits(All) error = %v", err)
	}
	byHash, err := GetCommits(dir, &GetCommitsOptions{Hashes: slices.Collect(maps.Keys(want))})
	if err != nil {
		t.Fatalf("GetCommits(Hashes) error = %v", err)
	}
	for name, commits := range map[string][]Commit{"All": all, "Hashes": byHash} {
		got := map[string]Commit{}
		for _, c := range commits {
			got[c.Hash] = c
		}
		for hash, message := range want {
			c, ok := got[hash]
			if !ok || c.Message != message || c.Author != "T" || (name == "All" && c.Refname != "refs/heads/main") {
				t.Errorf("GetCommits(%s) of %s = %+v, ok = %v, want the message %q", name, hash, c, ok, message)
			}
		}
	}
}

// TestGetCommitRange_separatorBytesInTheMessage: each commit of a range whose message holds a separator byte of the format is read, with its message and its ref.
func TestGetCommitRange_separatorBytesInTheMessage(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	base, err := execGitSimple(dir, []string{"rev-parse", "HEAD"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	want := commitSeparatorMessages(t, dir)
	commits, err := GetCommitRange(dir, strings.TrimSpace(base), "HEAD")
	if err != nil {
		t.Fatalf("GetCommitRange() error = %v", err)
	}
	got := map[string]Commit{}
	for _, c := range commits {
		got[c.Hash] = c
	}
	for hash, message := range want {
		if c, ok := got[hash]; !ok || c.Message != message || c.Author != "T" || c.Refname != "HEAD" {
			t.Errorf("GetCommitRange() of %s = %+v, ok = %v, want the message %q", hash, c, ok, message)
		}
	}
	if len(commits) != len(want) {
		t.Errorf("GetCommitRange() gives %d commits, want %d", len(commits), len(want))
	}
}

func TestGetCommits_since(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	yesterday := time.Now().Add(-24 * time.Hour)
	commits, err := GetCommits(dir, &GetCommitsOptions{
		Branch: "main",
		Since:  &yesterday,
	})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) == 0 {
		t.Error("should find commits since yesterday")
	}
}

func TestCreateCommit_withParent(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	head, _ := ReadRef(dir, "HEAD")

	// Resolve to full hash
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	fullHash := result.Stdout

	hash, err := CreateCommit(dir, CommitOptions{
		Message: "child commit",
		Parent:  fullHash,
	})
	if err != nil {
		t.Fatalf("CreateCommit() with parent error = %v", err)
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
}

func TestCreateCommit_noChanges(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	_, err := CreateCommit(dir, CommitOptions{
		Message: "should fail",
	})
	if err != ErrNoChanges {
		t.Errorf("CreateCommit() error = %v, want ErrNoChanges", err)
	}
}

func TestCreateCommit_withFileChanges(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	os.WriteFile(filepath.Join(dir, "newfile.txt"), []byte("content"), 0644)

	hash, err := CreateCommit(dir, CommitOptions{Message: "add file"})
	if err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
}

func TestMergeBranches_nonFastForward(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create diverged branches
	ExecGit(dir, []string{"checkout", "-b", "feature"})
	os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("feature"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "feature change"})

	ExecGit(dir, []string{"checkout", "main"})
	os.WriteFile(filepath.Join(dir, "main.txt"), []byte("main"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "main change"})

	// Switch away from main so we hit the plumbing merge path
	ExecGit(dir, []string{"checkout", "feature"})

	hash, err := MergeBranches(dir, "main", "feature", Unsigned)
	if err != nil {
		t.Fatalf("MergeBranches() error = %v", err)
	}
	if hash == "" {
		t.Error("merge hash should not be empty")
	}
}

func TestMergeBranches_conflict(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create conflicting changes
	os.WriteFile(filepath.Join(dir, "conflict.txt"), []byte("base"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "base"})

	ExecGit(dir, []string{"checkout", "-b", "feature"})
	os.WriteFile(filepath.Join(dir, "conflict.txt"), []byte("feature version"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "feature change"})

	ExecGit(dir, []string{"checkout", "main"})
	os.WriteFile(filepath.Join(dir, "conflict.txt"), []byte("main version"), 0644)
	ExecGit(dir, []string{"add", "."})
	ExecGit(dir, []string{"commit", "-m", "main change"})

	// Merge on current branch (main) with conflict
	_, err := MergeBranches(dir, "main", "feature", Unsigned)
	if err == nil {
		t.Error("MergeBranches() should error on conflict")
	}
}

func TestGetUnpushedCommits_withRemote(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	// Create a bare repo as "remote"
	bareDir := t.TempDir()
	ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	ExecGit(dir, []string{"push", "origin", "main"})

	// Create a new commit that isn't pushed
	CreateCommit(dir, CommitOptions{Message: "unpushed", AllowEmpty: true})
	ExecGit(dir, []string{"fetch", "origin"})

	hashes, err := GetUnpushedCommits(dir, "main")
	if err != nil {
		t.Fatalf("GetUnpushedCommits() error = %v", err)
	}
	if len(hashes) != 1 {
		t.Errorf("len(hashes) = %d, want 1", len(hashes))
	}
}

func TestDefaultBranch_detachedHead(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	head, _ := ReadRef(dir, "HEAD")
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	fullHash := result.Stdout

	// Detach HEAD
	ExecGit(dir, []string{"checkout", "--detach", fullHash})

	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	// Should fallback to "main" since it exists
	if branch != "main" {
		t.Errorf("DefaultBranch() = %q, want main (fallback)", branch)
	}
}

func TestDefaultBranch_masterOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	Init(dir, "master")
	ExecGit(dir, []string{"config", "user.email", "test@test.com"})
	ExecGit(dir, []string{"config", "user.name", "Test User"})
	CreateCommit(dir, CommitOptions{Message: "initial", AllowEmpty: true})

	// Detach HEAD so symbolic-ref fails, and only "master" exists
	head, _ := ReadRef(dir, "HEAD")
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	ExecGit(dir, []string{"checkout", "--detach", result.Stdout})

	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "master" {
		t.Errorf("DefaultBranch() = %q, want master", branch)
	}
}

func TestValidatePushPreconditions_detachedHead(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/user/repo.git"})

	head, _ := ReadRef(dir, "HEAD")
	result, _ := ExecGit(dir, []string{"rev-parse", head})
	ExecGit(dir, []string{"checkout", "--detach", result.Stdout})

	err := ValidatePushPreconditions(dir, "origin", "main")
	if !errors.Is(err, ErrDetachedHead) {
		t.Errorf("error = %v, want ErrDetachedHead", err)
	}
}

func TestValidatePushPreconditions_diverged(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	bareDir := t.TempDir()
	ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	ExecGit(dir, []string{"push", "origin", "main"})
	ExecGit(dir, []string{"fetch", "origin"})

	// Create a local commit
	CreateCommit(dir, CommitOptions{Message: "local", AllowEmpty: true})

	// Create a commit on the remote to simulate divergence
	dir2 := t.TempDir()
	ExecGit(dir2, []string{"clone", "-b", "main", bareDir, dir2 + "/clone"})
	ExecGit(dir2+"/clone", []string{"config", "user.email", "test@test.com"})
	ExecGit(dir2+"/clone", []string{"config", "user.name", "Test"})
	os.WriteFile(filepath.Join(dir2, "clone", "remote.txt"), []byte("remote"), 0644)
	ExecGit(dir2+"/clone", []string{"add", "."})
	ExecGit(dir2+"/clone", []string{"commit", "-m", "remote change"})
	ExecGit(dir2+"/clone", []string{"push", "origin", "main"})

	// Fetch so local knows about remote's commit
	ExecGit(dir, []string{"fetch", "origin"})

	err := ValidatePushPreconditions(dir, "origin", "main")
	if !errors.Is(err, ErrDiverged) {
		t.Errorf("error = %v, want ErrDiverged", err)
	}
}

func TestGetRemoteDefaultBranch_localRepo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	bareDir := t.TempDir()
	ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	ExecGit(dir, []string{"push", "origin", "main"})

	// Should detect the default branch from the bare repo
	branch := GetRemoteDefaultBranch(dir, protocol.Address(bareDir))
	if branch != "main" {
		t.Errorf("GetRemoteDefaultBranch() = %q, want main", branch)
	}
}

func TestGetCommit_notFound(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	commit, err := GetCommit(dir, "nonexistent-ref")
	if err != nil {
		// May error or return nil
		return
	}
	if commit != nil {
		t.Error("GetCommit() should return nil for nonexistent ref")
	}
}

func TestGetCommits_nilOpts(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	commits, err := GetCommits(dir, nil)
	if err != nil {
		t.Fatalf("GetCommits(nil) error = %v", err)
	}
	if len(commits) == 0 {
		t.Error("should find commits with nil opts")
	}
}

func TestGetCommits_withUntil(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	tomorrow := time.Now().Add(24 * time.Hour)
	commits, err := GetCommits(dir, &GetCommitsOptions{
		Branch: "main",
		Until:  &tomorrow,
	})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) == 0 {
		t.Error("should find commits until tomorrow")
	}
}

// TestGetCommits_windowOfUTCDays: a window from since to until holds each commit from 00:00:00 UTC of since to 23:59:59 UTC of until, in each zone and at each clock time.
func TestGetCommits_windowOfUTCDays(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	stamps := []string{"2024-02-29T23:59:59Z", "2024-03-01T00:00:00Z", "2024-03-01T00:00:30Z", "2024-03-31T23:59:30Z", "2024-03-31T23:59:59Z", "2024-04-01T00:00:00Z", "2024-04-01T00:00:30Z"}
	for _, stamp := range stamps {
		cmd := exec.Command("git", "-c", "user.name=Test User", "-c", "user.email=test@test.com", "commit", "--allow-empty", "-m", stamp)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("commit: %v: %s", err, out)
		}
	}
	since := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC)
	want := "2024-03-31T23:59:59Z 2024-03-31T23:59:30Z 2024-03-01T00:00:30Z 2024-03-01T00:00:00Z"
	// UTC-12 puts a bare date after the end at each clock time, and UTC+14 before it for most clock times.
	for _, zone := range []string{"UTC0", "XYZ+12", "XYZ-14"} {
		t.Setenv("TZ", zone)
		commits, err := GetCommits(dir, &GetCommitsOptions{Branch: "main", Since: &since, Until: &until})
		if err != nil {
			t.Fatalf("TZ=%s: GetCommits() error = %v", zone, err)
		}
		got := make([]string, 0, len(commits))
		for _, c := range commits {
			got = append(got, strings.TrimSpace(c.Message))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("TZ=%s: window = %v, want %s", zone, got, want)
		}
	}
}

func TestGetCommits_includeRefs(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	CreateCommitOnBranch(dir, BranchCommit{Branch: "gitmsg/social", Message: "social commit", Signing: Unsigned})

	commits, err := GetCommits(dir, &GetCommitsOptions{
		Branch:      "main",
		IncludeRefs: []string{"refs/heads/gitmsg/social"},
	})
	if err != nil {
		t.Fatalf("GetCommits() error = %v", err)
	}
	if len(commits) < 2 {
		t.Errorf("len(commits) = %d, want >= 2 (main + included ref)", len(commits))
	}
}

func TestListLocalBranches_excludesGitmsg(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	CreateCommitOnBranch(dir, BranchCommit{Branch: "gitmsg/social", Message: "social", Signing: Unsigned})
	ExecGit(dir, []string{"checkout", "-b", "feature"})
	CreateCommit(dir, CommitOptions{Message: "feature", AllowEmpty: true})
	ExecGit(dir, []string{"checkout", "main"})

	branches, err := ListLocalBranches(dir)
	if err != nil {
		t.Fatalf("ListLocalBranches() error = %v", err)
	}
	for _, b := range branches {
		if b == "gitmsg/social" {
			t.Error("ListLocalBranches should exclude gitmsg/ branches")
		}
	}
}

func TestInit_noInitialBranch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := Init(dir, "")
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if !IsRepository(dir) {
		t.Error("should be a repository after Init")
	}
}

func TestGetRootDir_notARepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := GetRootDir(dir)
	if err == nil {
		t.Error("GetRootDir should error for non-repo")
	}
}

func TestGetCommits_authorTime(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	base, _ := ReadRef(dir, "HEAD")
	cmd := exec.Command("git", "commit", "--allow-empty", "-m", "authored earlier")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2024-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2025-06-07T08:09:10Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v: %s", err, out)
	}
	want := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	commits, err := GetCommits(dir, &GetCommitsOptions{Branch: "main", Limit: 1})
	if err != nil || len(commits) != 1 {
		t.Fatalf("GetCommits() = %v, %v", commits, err)
	}
	if !commits[0].Timestamp.Equal(want) {
		t.Errorf("GetCommits timestamp = %v, want the author time %v", commits[0].Timestamp, want)
	}
	ranged, _ := GetCommitRange(dir, base, "main")
	if len(ranged) != 1 || !ranged[0].Timestamp.Equal(want) {
		t.Errorf("GetCommitRange = %v, want one commit at the author time %v", ranged, want)
	}
}

// TestGetGitConfig_equalsConfigGet checks that GetGitConfig gives what git config --get gives with its trailing newlines cut, for a key of each scope and value shape, and nothing for a key that no scope sets.
func TestGetGitConfig_equalsConfigGet(t *testing.T) {
	dir := initTestRepo(t)
	include := filepath.Join(t.TempDir(), "included")
	if err := os.WriteFile(include, []byte("[remote \"inc\"]\n\turl = https://example.invalid/inc/r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.env.url")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://example.invalid/env/r")
	for _, args := range [][]string{
		{"remote", "add", "origin", "https://user:tok@example.invalid/o/r.git"},
		{"remote", "add", "short", "short:o/r"},
		{"config", "url.https://example.invalid/.insteadOf", "short:"},
		{"remote", "set-url", "--push", "origin", "https://example.invalid/pushurl/r.git"},
		{"remote", "add", "space", "/path with space/repo"},
		{"config", "remote.empty.url", ""},
		{"config", "include.path", include},
		{"config", "--add", "multi.key", "one"},
		{"config", "--add", "multi.key", "two"},
		{"config", "spaced.key", "  a value with spaces  "},
	} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, key := range []string{"remote.origin.url", "remote.short.url", "remote.space.url", "remote.empty.url", "remote.inc.url", "remote.env.url", "remote.ghost.url", "multi.key", "spaced.key"} {
		old := ""
		if out, err := ExecGit(dir, []string{"config", "--get", key}); err == nil {
			old = strings.TrimRight(out.Stdout, "\r\n")
		}
		if got := GetGitConfig(dir, key); got != old {
			t.Errorf("%s: git config --get = %q, GetGitConfig = %q", key, old, got)
		}
	}
}

// TestLocalConfig_readAndSet checks that LocalConfigValue reads the local config alone, with an error for a key of another scope, and that SetLocalConfig writes it there.
func TestLocalConfig_readAndSet(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	include := filepath.Join(t.TempDir(), "included")
	if err := os.WriteFile(include, []byte("[other]\n\tkey = included\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ExecGit(dir, []string{"config", "include.path", include})
	if got, err := LocalConfigValue(dir, "other.key"); err == nil || got != "" {
		t.Errorf("LocalConfigValue() of an included key = %q, %v, want an error", got, err)
	}
	if err := SetLocalConfig(dir, "other.key", "a value with spaces"); err != nil {
		t.Fatalf("SetLocalConfig() error = %v", err)
	}
	if got, err := LocalConfigValue(dir, "other.key"); err != nil || got != "a value with spaces" {
		t.Errorf("LocalConfigValue() = %q, %v, want the local value", got, err)
	}
	notRepo := t.TempDir()
	if err := SetLocalConfig(notRepo, "other.key", "v"); err == nil || err.Error() != "git config --local other.key v: fatal: --local can only be used inside a git repository" {
		t.Errorf("SetLocalConfig() outside a repository = %v", err)
	}
}

// TestCommitAuthorEmail_authorOfTheCommit checks that the email is the author of the named commit, also of a merge commit, by its full and its short hash, and an error for a commit that git cannot read.
func TestCommitAuthorEmail_authorOfTheCommit(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, args := range [][]string{
		{"checkout", "-q", "-b", "side"},
		{"commit", "-q", "--allow-empty", "-m", "side"},
		{"checkout", "-q", "main"},
		{"commit", "-q", "--allow-empty", "-m", "main"},
		{"-c", "user.email=merger@test.invalid", "merge", "-q", "--no-ff", "-m", "merge", "side"},
	} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	head, err := ReadRef(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, rev := range []string{"HEAD", head} {
		if got, err := CommitAuthorEmail(dir, rev); err != nil || got != "merger@test.invalid" {
			t.Errorf("CommitAuthorEmail(%s) = %q, %v, want the merge author", rev, got, err)
		}
	}
	if got, err := CommitAuthorEmail(dir, "0123456789abcdef0123456789abcdef01234567"); err == nil || got != "" {
		t.Errorf("CommitAuthorEmail() of a missing commit = %q, %v, want an error", got, err)
	}
}

// TestCommitAuthorEmail_noSignatureText checks that the email of a signed commit has no signature text when the config has log.showSignature.
func TestCommitAuthorEmail_noSignatureText(t *testing.T) {
	dir, _ := setupSSHSigningRepo(t)
	hash := signedCommit(t, dir, "signed", "")
	if _, err := ExecGit(dir, []string{"config", "log.showSignature", "true"}); err != nil {
		t.Fatalf("git config: %v", err)
	}
	if got, err := CommitAuthorEmail(dir, hash); err != nil || got != "signer@example.com" {
		t.Errorf("CommitAuthorEmail() = %q, %v, want only the email", got, err)
	}
}

// TestNamedCalls_gitArguments checks that each named call runs its git arguments in its directory, and that Clone keeps the deadline of its context.
func TestNamedCalls_gitArguments(t *testing.T) {
	var gotDir string
	var gotArgs []string
	var gotDeadline time.Time
	restore := SetExecutor(func(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
		gotDir, gotArgs = workdir, args
		gotDeadline, _ = ctx.Deadline()
		return &ExecResult{}, nil
	})
	defer restore()
	deadline := time.Now().Add(15 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	for name, c := range map[string]struct {
		call func()
		want []string
	}{
		"Clone":                  {func() { _ = Clone(ctx, "/w", "https://example.invalid/o/r", "/w/r", false) }, []string{"clone", "https://example.invalid/o/r", "/w/r"}},
		"AddRemote":              {func() { _ = AddRemote("/w", "s3", "s3://h/b/p") }, []string{"remote", "add", "s3", "s3://h/b/p"}},
		"GetCurrentBranch":       {func() { _, _ = GetCurrentBranch("/w") }, []string{"rev-parse", "--abbrev-ref", "HEAD"}},
		"WriteRefFrom":           {func() { _ = WriteRefFrom("/w", "refs/heads/b", "new", "old") }, []string{"update-ref", "refs/heads/b", "new", "old"}},
		"RemoteTrackingBranches": {func() { _, _ = RemoteTrackingBranches("/w", "origin") }, []string{"for-each-ref", "--format=%(refname:strip=3)", "refs/remotes/origin"}},
		"CreateBranch":           {func() { _ = CreateBranch("/w", "b", "origin/b") }, []string{"branch", "b", "origin/b"}},
		"FastForward":            {func() { _ = FastForward("/w", "origin/b") }, []string{"merge", "--ff-only", "origin/b"}},
		"IsAncestor":             {func() { _ = IsAncestor("/w", "a", "b") }, []string{"merge-base", "--is-ancestor", "a", "b"}},
		"AbsoluteGitDir":         {func() { _, _ = AbsoluteGitDir("/w") }, []string{"rev-parse", "--absolute-git-dir"}},
	} {
		gotDir, gotArgs = "", nil
		c.call()
		if gotDir != "/w" || !slices.Equal(gotArgs, c.want) {
			t.Errorf("%s runs git %v in %q, want git %v in /w", name, gotArgs, gotDir, c.want)
		}
		if name == "Clone" && !gotDeadline.Equal(deadline) {
			t.Errorf("Clone runs with the deadline %v, want %v", gotDeadline, deadline)
		}
	}
}

// TestBranchRef: a branch that exists has its full ref, also when a tag has its name, and each other name stays as given.
func TestBranchRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"tag", "x"})
	ExecGit(dir, []string{"branch", "x", "HEAD"})
	for name, want := range map[string]string{"x": "refs/heads/x", "heads/x": "heads/x", "absent": "absent", "refs/heads/x": "refs/heads/x"} {
		if got := BranchRef(dir, name); got != want {
			t.Errorf("BranchRef(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestCheckedOutBranch: the name is that of the full ref, also when a tag has the name or the name starts with heads/, and a detached head has none.
func TestCheckedOutBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"tag", "feature"})
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"checkout", "-q", "-b", "feature"}, "feature"},
		{[]string{"checkout", "-q", "-b", "heads/x"}, "heads/x"},
		{[]string{"checkout", "-q", "--detach"}, ""},
	} {
		ExecGit(dir, step.args)
		if got := CheckedOutBranch(dir); got != step.want {
			t.Errorf("after git %v: CheckedOutBranch() = %q, want %q", step.args, got, step.want)
		}
	}
}

// TestGetCurrentBranch_equalsAbbrevRef checks that GetCurrentBranch gives what git rev-parse --abbrev-ref HEAD gives, and an error where it fails: a branch, a branch with a slash, a detached HEAD and a repository with no commit.
func TestGetCurrentBranch_equalsAbbrevRef(t *testing.T) {
	t.Parallel()
	branch, slash, detached, unborn := initTestRepo(t), initTestRepo(t), initTestRepo(t), t.TempDir()
	ExecGit(slash, []string{"checkout", "-q", "-b", "feat/x"})
	ExecGit(detached, []string{"checkout", "-q", "--detach"})
	Init(unborn, "main")
	for _, dir := range []string{branch, slash, detached, unborn} {
		old, oldErr := ExecGit(dir, []string{"rev-parse", "--abbrev-ref", "HEAD"})
		want := ""
		if oldErr == nil {
			want = strings.TrimSpace(old.Stdout)
		}
		if got, err := GetCurrentBranch(dir); got != want || (err == nil) != (oldErr == nil) {
			t.Errorf("%s: GetCurrentBranch() = %q, %v, want %q, %v", dir, got, err, want, oldErr)
		}
	}
}

// TestWriteRefFrom_equalsUpdateRef checks that WriteRefFrom moves a branch as git update-ref with the old value does, and refuses a stale old value with the same error.
func TestWriteRefFrom_equalsUpdateRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	head, _ := ReadRef(dir, "HEAD")
	value, _ := CreateCommitTree(dir, "value", "HEAD")
	stale, _ := CreateCommitTree(dir, "stale", "HEAD")
	write := map[string]func(old string) error{
		"update-ref": func(old string) error {
			_, err := ExecGit(dir, []string{"update-ref", "refs/heads/next", value[:12], old})
			return err
		},
		"WriteRefFrom": func(old string) error { return WriteRefFrom(dir, "refs/heads/next", value[:12], old) },
	}
	for _, old := range []string{head, stale[:12]} {
		results := map[string]string{}
		for name, call := range write {
			ExecGit(dir, []string{"update-ref", "refs/heads/next", head})
			err := call(old)
			tip, _ := ReadRef(dir, "refs/heads/next")
			results[name] = fmt.Sprintf("tip %s, error %v", tip, err)
		}
		if results["update-ref"] != results["WriteRefFrom"] {
			t.Errorf("old %s: update-ref gives %s, WriteRefFrom gives %s", old, results["update-ref"], results["WriteRefFrom"])
		}
		if old == stale[:12] && !strings.Contains(results["WriteRefFrom"], "tip "+head+", error git update-ref") {
			t.Errorf("a stale old value gives %s, want the tip %s and an error", results["WriteRefFrom"], head)
		}
	}
}

// TestCreateBranch_upstreamOfARemoteStart checks that a branch at a remote-tracking branch gets the branch config of git branch, that a local start gets none, and the error of a branch that exists.
func TestCreateBranch_upstreamOfARemoteStart(t *testing.T) {
	t.Parallel()
	raw, named := initTestRepo(t), initTestRepo(t)
	for _, dir := range []string{raw, named} {
		ExecGit(dir, []string{"update-ref", "refs/remotes/origin/feat/x", "HEAD"})
		ExecGit(dir, []string{"config", "remote.origin.url", "/path/of/origin"})
		ExecGit(dir, []string{"config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"})
	}
	ExecGit(raw, []string{"branch", "feat/x", "origin/feat/x"})
	ExecGit(raw, []string{"branch", "local", "main"})
	if err := CreateBranch(named, "feat/x", "origin/feat/x"); err != nil {
		t.Fatalf("CreateBranch() error = %v", err)
	}
	if err := CreateBranch(named, "local", "main"); err != nil {
		t.Fatalf("CreateBranch() of a local start error = %v", err)
	}
	config := func(dir string) string {
		out, _ := ExecGit(dir, []string{"config", "--get-regexp", "^branch\\."})
		return out.Stdout
	}
	if got, want := config(named), config(raw); got != want || want != "branch.feat/x.remote origin\nbranch.feat/x.merge refs/heads/feat/x" {
		t.Errorf("branch config = %q, git branch gives %q", got, want)
	}
	if err := CreateBranch(named, "local", "main"); err == nil || err.Error() != "git branch local main: fatal: a branch named 'local' already exists" {
		t.Errorf("CreateBranch() of a branch that exists = %v", err)
	}
}

// TestFastForward_movesTheWorkTree checks that the checked-out branch, the index and the work tree move to the target, and that a branch with a local commit stays with an error.
func TestFastForward_movesTheWorkTree(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	start, _ := ReadRef(dir, "HEAD")
	ExecGit(dir, []string{"checkout", "-q", "-b", "next"})
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ExecGit(dir, []string{"add", "f"})
	ExecGit(dir, []string{"commit", "-q", "-m", "f"})
	next, _ := ReadRef(dir, "refs/heads/next")
	ExecGit(dir, []string{"checkout", "-q", "main"})
	if err := FastForward(dir, "next"); err != nil {
		t.Fatalf("FastForward() error = %v", err)
	}
	status, _ := ExecGit(dir, []string{"status", "--porcelain"})
	if tip, _ := ReadRef(dir, "refs/heads/main"); tip != next || status.Stdout != "" {
		t.Errorf("main = %q, status %q, want %q and a clean work tree", tip, status.Stdout, next)
	}
	if _, err := os.Stat(filepath.Join(dir, "f")); err != nil {
		t.Errorf("the work tree has no file of the target: %v", err)
	}
	ExecGit(dir, []string{"update-ref", "refs/heads/old", start})
	ExecGit(dir, []string{"commit", "-q", "--allow-empty", "-m", "local"})
	local, _ := ReadRef(dir, "refs/heads/main")
	ExecGit(dir, []string{"checkout", "-q", "-b", "side", "old"})
	ExecGit(dir, []string{"commit", "-q", "--allow-empty", "-m", "side"})
	ExecGit(dir, []string{"checkout", "-q", "main"})
	if err := FastForward(dir, "side"); err == nil || !strings.HasPrefix(err.Error(), "git merge --ff-only side: ") {
		t.Errorf("FastForward() of a diverged branch = %v, want the error of git", err)
	}
	if tip, _ := ReadRef(dir, "refs/heads/main"); tip != local {
		t.Errorf("main = %q after a refused fast-forward, want %q", tip, local)
	}
}

// TestIsAncestor_eachFailureIsNo checks that an ancestor gives true, and that a descendant, a missing object and a directory that is no repository give false.
func TestIsAncestor_eachFailureIsNo(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	head, _ := ReadRef(dir, "HEAD")
	child, _ := CreateCommitTree(dir, "child", "HEAD")
	if !IsAncestor(dir, head, child) {
		t.Error("IsAncestor() of the parent = false")
	}
	for _, pair := range [][3]string{
		{dir, child, head},
		{dir, "0123456789abcdef0123456789abcdef01234567", child},
		{t.TempDir(), head, child},
	} {
		if IsAncestor(pair[0], pair[1], pair[2]) {
			t.Errorf("IsAncestor(%s, %s) = true, want false", pair[1], pair[2])
		}
	}
}

// TestAbsoluteGitDir_ownDirOfEachShape checks the git directory of a work tree, of its subdirectory, of a linked worktree and of a bare repository, and the error outside a repository.
func TestAbsoluteGitDir_ownDirOfEachShape(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	sub := filepath.Join(repo, "sub")
	linked := filepath.Join(t.TempDir(), "linked")
	bare := filepath.Join(t.TempDir(), "bare.git")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	ExecGit(repo, []string{"worktree", "add", "-q", "-b", "side", linked})
	ExecGit(repo, []string{"init", "-q", "--bare", bare})
	resolve := func(path string) string {
		t.Helper()
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	for dir, want := range map[string]string{
		repo:   filepath.Join(repo, ".git"),
		sub:    filepath.Join(repo, ".git"),
		linked: filepath.Join(repo, ".git", "worktrees", "linked"),
		bare:   bare,
	} {
		if got, err := AbsoluteGitDir(dir); err != nil || got != resolve(want) {
			t.Errorf("AbsoluteGitDir(%s) = %q, %v, want %q", dir, got, err, resolve(want))
		}
	}
	if _, err := AbsoluteGitDir(t.TempDir()); err == nil || !strings.HasPrefix(err.Error(), "git rev-parse --absolute-git-dir: fatal: not a git repository") {
		t.Errorf("AbsoluteGitDir() outside a repository = %v", err)
	}
}
