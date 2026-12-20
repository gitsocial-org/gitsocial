// signing_unreadable_test.go - Tests of the signer key reader for a commit whose signature git cannot read
package git_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetCommitSignerKeys_signatureGitCannotRead: a commit whose signature header ends git with an error gets no key, and each other commit of the call keeps its key.
func TestGetCommitSignerKeys_signatureGitCannotRead(t *testing.T) {
	dir := signedTestRepo(t)
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "good")
	other := testutil.SSHSignedCommit(t, dir, "ed25519", "other")
	unreadable := testutil.ChangedSignatureCommit(t, dir, good.Hash, func(name, _ string) (string, string) { return name, "no armor\n" })
	keys, err := git.GetCommitSignerKeys(dir, []string{good.Hash, unreadable, other.Hash})
	if err != nil {
		t.Fatalf("GetCommitSignerKeys() error = %v, want none", err)
	}
	if keys[good.Hash] != good.Fingerprint || keys[other.Hash] != other.Fingerprint || keys[unreadable] != "" {
		t.Errorf("GetCommitSignerKeys() = %v, want the keys %s and %s and none for %s", keys, good.Fingerprint, other.Fingerprint, unreadable)
	}
	if keys, err := git.GetCommitSignerKeys(dir, []string{unreadable}); err != nil || len(keys) != 0 {
		t.Errorf("GetCommitSignerKeys() of the one commit = %v, %v, want no key and no error", keys, err)
	}
}

// TestGetCommitSignerKeys_gitFailsForEachCall: when git also fails for the commit with no signature format, the call gives the error and no "no key".
func TestGetCommitSignerKeys_gitFailsForEachCall(t *testing.T) {
	calls := 0
	restore := git.SetExecutor(func(_ context.Context, _ string, _ []string) (*git.ExecResult, error) {
		calls++
		return nil, errors.New("git does not start")
	})
	defer restore()
	keys, err := git.GetCommitSignerKeys("/repo", []string{strings.Repeat("a", 40), strings.Repeat("b", 40)})
	if err == nil {
		t.Errorf("GetCommitSignerKeys() = %v, want an error", keys)
	}
	if calls > 3 {
		t.Errorf("GetCommitSignerKeys() made %d git calls, want an end at the first commit that git cannot read at all", calls)
	}
}

// TestGetCommitSignerKeys_signatureProgramDoesNotAnswer: a signature program that does not answer in the time limit of git gives an error and no "no key" for a commit with a good signature.
func TestGetCommitSignerKeys_signatureProgramDoesNotAnswer(t *testing.T) {
	dir := signedTestRepo(t)
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "good")
	slow := filepath.Join(t.TempDir(), "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 5\n"), 0o700); err != nil {
		t.Fatalf("write the slow program: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"config", "gpg.ssh.program", slow}); err != nil {
		t.Fatalf("set the signature program: %v", err)
	}
	git.SetTimeout(time.Second)
	defer git.SetTimeout(30 * time.Second)
	for _, hashes := range [][]string{{good.Hash}, {good.Hash, good.Hash[:12]}} {
		if keys, err := git.GetCommitSignerKeys(dir, hashes); err == nil {
			t.Errorf("GetCommitSignerKeys() of %d hashes = %v, want an error", len(hashes), keys)
		}
	}
}

// TestGetCommitSignerKeys_fewCallsForOneCommit: one commit that git cannot read in a group of 65 costs calls in the order of the logarithm of the group, not one call for each commit.
func TestGetCommitSignerKeys_fewCallsForOneCommit(t *testing.T) {
	dir := signedTestRepo(t)
	source := testutil.SSHSignedCommit(t, dir, "ed25519", "source")
	unreadable := testutil.ChangedSignatureCommit(t, dir, source.Hash, func(name, _ string) (string, string) { return name, "no armor\n" })
	hashes := []string{source.Hash}
	for i := 0; i < 63; i++ {
		out, err := git.ExecGit(dir, []string{"commit-tree", git.EmptyTreeHash, "-m", strings.Repeat("m", i+1)})
		if err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		hashes = append(hashes, strings.TrimSpace(out.Stdout))
	}
	hashes = append(hashes[:20], append([]string{unreadable}, hashes[20:]...)...)
	calls := 0
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls++
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	keys, err := git.GetCommitSignerKeys(dir, hashes)
	if err != nil || keys[source.Hash] != source.Fingerprint || len(keys) != 2 {
		t.Fatalf("GetCommitSignerKeys() = %v, %v, want only the key %s of the source", keys, err, source.Fingerprint)
	}
	if calls > 20 {
		t.Errorf("GetCommitSignerKeys() made %d git calls for one commit that git cannot read among %d, want 20 at most", calls, len(hashes))
	}
}

// signedTestRepo makes a repository with an identity and an empty allowed signers file, so git gives the key of a good SSH signature.
func signedTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	signers := filepath.Join(t.TempDir(), "signers")
	if err := os.WriteFile(signers, nil, 0o600); err != nil {
		t.Fatalf("write the empty allowed signers file: %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "signer@example.com"}, {"user.name", "Signer"}, {"gpg.ssh.allowedSignersFile", signers}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	return dir
}

// TestGetCommitSignerKeys_commitGitCannotRead: a hash that the repository does not hold ends git with exit code 128 with and with no signature format, so the call gives the error and no "no key".
func TestGetCommitSignerKeys_commitGitCannotRead(t *testing.T) {
	dir := signedTestRepo(t)
	good := testutil.SSHSignedCommit(t, dir, "ed25519", "good")
	if keys, err := git.GetCommitSignerKeys(dir, []string{good.Hash, strings.Repeat("a", 40)}); err == nil {
		t.Errorf("GetCommitSignerKeys() = %v, want an error", keys)
	}
}
