// identity_pass_test.go - Tests that the fetch of a repository and of a fork run the identity pass at their end
package fetch

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// passForge gives no answer until answers is set, then a verified answer of the signer, and counts its requests.
type passForge struct {
	host     string
	mu       sync.Mutex
	answers  bool
	requests int
}

func (f *passForge) Host() string         { return f.host }
func (f *passForge) SigningLogin() string { return "" }
func (f *passForge) SigningEmail() string { return "" }

func (f *passForge) FetchGPGKeys(context.Context, string) (string, error) {
	return "", forge.ErrNotFound
}

func (f *passForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if !f.answers {
		return nil, fmt.Errorf("rate limit: %w", forge.ErrNoAnswer)
	}
	return &forge.CommitVerification{Verified: true, AuthorEmail: "signer@example.test", CommitterEmail: "signer@example.test", AccountID: "7"}, nil
}

// answer makes the forge give its answer from now on.
func (f *passForge) answer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = true
}

// signedSource makes a bare repository with an SSH signed commit of signer@example.test on gitmsg/social, and returns it with the fingerprint of the key.
func signedSource(t *testing.T) (string, string) {
	t.Helper()
	dir, _ := initTestRepo(t, 1)
	for _, pair := range [][2]string{{"user.email", "signer@example.test"}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	key := testutil.SSHSigner(t, dir, "")
	if _, err := git.ExecGit(dir, []string{"checkout", "-q", "-b", "gitmsg/social"}); err != nil {
		t.Fatalf("create gitmsg/social: %v", err)
	}
	if _, err := git.CreateCommit(dir, git.CommitOptions{Message: "signed post", AllowEmpty: true}); err != nil {
		t.Fatalf("CreateCommit: %v", err)
	}
	if _, err := git.ExecGit(dir, []string{"checkout", "-q", "main"}); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	return pushToBare(t, dir, true), key
}

// passHost registers the forge on a host of the test and returns the forge.
func passHost(t *testing.T) *passForge {
	t.Helper()
	f := &passForge{host: strings.ToLower(strings.NewReplacer("/", "-", "_", "-").Replace(t.Name())) + ".pass.example.test"}
	forge.Register(f)
	return f
}

// ageNoAnswer makes the "no answer" row of the host 2 hours old, so the next pass asks the host.
func ageNoAnswer(t *testing.T, host string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_forge_key_lookups SET tried_at = ? WHERE forge_host = ? AND key_id = ''`, time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339), host)
		return err
	}); err != nil {
		t.Fatalf("age the no answer row: %v", err)
	}
}

// TestFetch_laterPassChecksAnOlderPair: a pair whose commit was new at a fetch with no answer of the forge gets its binding at the next fetch with an answer, with no new commit.
func TestFetch_laterPassChecksAnOlderPair(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestCache(t)
	f := passHost(t)
	bare, key := signedSource(t)
	repoURL := protocol.RepoID("https://" + f.host + "/team/repo")
	cacheDir := t.TempDir()
	if _, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, repoURL, protocol.Address(bare), false, "main", true, "", "", nil, nil); err != nil {
		t.Fatalf("first fetchRepository: %v", err)
	}
	if identity.IsVerified(key, "signer@example.test") {
		t.Fatal("precondition: a binding after a fetch with no answer")
	}
	ageNoAnswer(t, f.host)
	f.answer()
	if _, _, err := fetchRepository(gitmsg.Workspace{}, cacheDir, repoURL, protocol.Address(bare), false, "main", true, "", "", nil, nil); err != nil {
		t.Fatalf("second fetchRepository: %v", err)
	}
	if !identity.IsVerified(key, "signer@example.test") {
		t.Errorf("the pair has no binding after the second fetch, with %d requests", f.requests)
	}
}

// TestFetchFork_runsThePass: the fetch of a fork runs the identity pass of the fork, so a pair of an older commit gets its binding at a fetch with an answer.
func TestFetchFork_runsThePass(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestCache(t)
	f := passHost(t)
	bare, key := signedSource(t)
	ws := workspaceWithForks(t, nil)
	forkURL := protocol.RepoID("https://" + f.host + "/team/fork")
	ws.Forks = []protocol.RepoID{forkURL}
	ws.ForkAddresses = map[protocol.RepoID]protocol.Address{forkURL: protocol.Address(bare)}
	cacheDir := t.TempDir()
	if stats := FetchForks(ws, cacheDir, nil, nil, false); len(stats.Errors) > 0 {
		t.Fatalf("first FetchForks() errors = %+v", stats.Errors)
	}
	if identity.IsVerified(key, "signer@example.test") {
		t.Fatal("precondition: a binding after a fetch with no answer")
	}
	ageNoAnswer(t, f.host)
	f.answer()
	if stats := FetchForks(ws, cacheDir, nil, nil, false); len(stats.Errors) > 0 {
		t.Fatalf("second FetchForks() errors = %+v", stats.Errors)
	}
	if !identity.IsVerified(key, "signer@example.test") {
		t.Errorf("the pair has no binding after the second fetch, with %d requests", f.requests)
	}
}
