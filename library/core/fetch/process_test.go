// process_test.go - Tests of the order of the steps of an ingest
package fetch

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// orderLog records the steps of an ingest in their order.
type orderLog struct {
	mu    sync.Mutex
	steps []string
}

// add records a step.
func (o *orderLog) add(step string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.steps = append(o.steps, step)
}

// orderForge is a forge that records each request and has no object.
type orderForge struct {
	host string
	log  *orderLog
}

func (f orderForge) Host() string         { return f.host }
func (f orderForge) SigningLogin() string { return "" }
func (f orderForge) SigningEmail() string { return "" }

func (f orderForge) FetchGPGKeys(context.Context, string) (string, error) {
	f.log.add("forge")
	return "", forge.ErrNotFound
}

func (f orderForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	f.log.add("forge")
	return nil, forge.ErrNotFound
}

// TestInsertAndDispatch_lookupAfterTheProcessors: an ingest runs its processors and sends no forge request; the lookup of a waiting signature is in the identity pass after it.
func TestInsertAndDispatch_lookupAfterTheProcessors(t *testing.T) {
	testutil.OpenTempCache(t, sharedCacheDir)
	steps := &orderLog{}
	forge.Register(orderForge{host: "order.lookup.example", log: steps})
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	for _, pair := range [][2]string{{"user.email", "signer@example.com"}, {"user.name", "Signer"}} {
		if _, err := git.ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatalf("git config %s: %v", pair[0], err)
		}
	}
	commit := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "signed\n", testutil.GPGKeyOptions{})
	if _, err := git.ExecGit(dir, []string{"config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg")}); err != nil {
		t.Fatalf("git config gpg.program: %v", err)
	}
	proc := func(git.Commit, *protocol.Message, protocol.RepoID, string) { steps.add("processor") }
	gc := git.Commit{Hash: commit.Hash[:12], Author: "Signer", Email: "signer@example.com", Message: "signed", Timestamp: time.Now()}
	const repoURL = protocol.RepoID("https://order.lookup.example/team/repo")
	if _, err := insertAndDispatch(dir, repoURL, []git.Commit{gc}, func(git.Commit) string { return "main" }, []CommitProcessor{proc}); err != nil {
		t.Fatalf("insertAndDispatch() error = %v", err)
	}
	if !slices.Equal(steps.steps, []string{"processor"}) {
		t.Errorf("steps of the ingest = %v, want the processor and no forge request", steps.steps)
	}
	identity.CheckRepository(dir, repoURL)
	if !slices.Contains(steps.steps, "forge") {
		t.Errorf("steps = %v, want the forge request of the identity pass", steps.steps)
	}
}
