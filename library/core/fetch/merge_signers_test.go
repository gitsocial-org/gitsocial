// merge_signers_test.go - Tests that the identity pass of the workspace reads the signer of each merge commit of its branches
package fetch

import (
	"context"
	"database/sql"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// signingForge signs as web-flow with the address noreply@<host>, gives its block or its error for web-flow and ErrNotFound for each other request, and counts the requests of the block.
type signingForge struct {
	host     string
	block    string
	err      error
	mu       sync.Mutex
	requests int
}

func (f *signingForge) Host() string         { return f.host }
func (f *signingForge) SigningLogin() string { return "web-flow" }
func (f *signingForge) SigningEmail() string { return "noreply@" + f.host }

func (f *signingForge) FetchGPGKeys(_ context.Context, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if f.err != nil {
		return "", f.err
	}
	if user != "web-flow" {
		return "", forge.ErrNotFound
	}
	return f.block, nil
}

func (f *signingForge) FetchCommitVerification(context.Context, string, string, string) (*forge.CommitVerification, error) {
	return nil, forge.ErrNotFound
}

// blockRequests returns the count of the requests of the block.
func (f *signingForge) blockRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// mergeWorkspace makes a workspace whose main has a merge commit that the key of the forge signed with its signing address as committer, then a merge commit with no signature, and a merge commit that only a tag reaches; it returns the workspace, the full hashes of the three, and the fingerprint and the block of the key.
func mergeWorkspace(t *testing.T, f *signingForge) (gitmsg.Workspace, [3]string, string) {
	t.Helper()
	dir, _ := initTestRepo(t, 2)
	run := func(args ...string) string {
		t.Helper()
		out, err := git.ExecGit(dir, args)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out.Stdout)
	}
	base := run("rev-parse", "main")
	side := run("commit-tree", git.EmptyTreeHash, "-p", base, "-m", "side")
	key := testutil.GPGSignedCommit(t, testutil.GPGHome(t), dir, "the key\n", testutil.GPGKeyOptions{})
	t.Setenv("GIT_COMMITTER_EMAIL", f.SigningEmail())
	signed := run("-c", "gpg.format=openpgp", "-c", "user.signingkey="+key.Fingerprint, "-c", "gpg.program=gpg", "commit-tree", git.EmptyTreeHash, "-p", base, "-p", side, "-S", "-m", "merged on the forge")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@test.com")
	other := run("commit-tree", git.EmptyTreeHash, "-p", signed, "-m", "other side")
	plain := run("commit-tree", git.EmptyTreeHash, "-p", signed, "-p", other, "-m", "plain merge")
	tagged := run("commit-tree", git.EmptyTreeHash, "-p", base, "-p", side, "-m", "tagged merge")
	run("update-ref", "refs/heads/main", plain)
	run("tag", "only-a-tag", tagged)
	run("config", "gpg.program", filepath.Join(t.TempDir(), "no-gpg"))
	f.block = key.Block
	return gitmsg.Workspace{Dir: dir, RepoURL: protocol.RepoID("https://example.test/team/" + strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-")))}, [3]string{signed, plain, tagged}, key.Fingerprint
}

// mergeRows returns the signer key of each merge row of the repository by hash, "<nil>" for none of the hash.
func mergeRows(t *testing.T, repoURL protocol.RepoID) map[string]string {
	t.Helper()
	rows, err := cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		r, err := db.Query(`SELECT hash, signer_key FROM core_merge_signers WHERE repo_url = ?`, repoURL)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		out := map[string]string{}
		for r.Next() {
			var hash, key string
			if err := r.Scan(&hash, &key); err != nil {
				return nil, err
			}
			out[hash] = key
		}
		return out, r.Err()
	})
	if err != nil {
		t.Fatalf("read the merge rows: %v", err)
	}
	return rows
}

// commitRowsOf returns the count of the rows of core_commits of the hashes.
func commitRowsOf(t *testing.T, repoURL protocol.RepoID, hashes ...string) int {
	t.Helper()
	n := 0
	for _, h := range hashes {
		count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
			var c int
			return c, db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = ? AND hash = ?`, repoURL, h[:12]).Scan(&c)
		})
		if err != nil {
			t.Fatalf("count the commit rows: %v", err)
		}
		n += count
	}
	return n
}

// TestBackfillWorkspaceIdentity_mergeSigners: the pass of the workspace gives the merge commit that the forge signed its key and the forge_signed fact, a merge commit with no signature the empty key and a merge commit that only a tag reaches no row, with one request of the block and none at the next pass, and no row in core_commits; with no stored block and no answer, the signed merge commit stays not read and the next pass sends no request.
func TestBackfillWorkspaceIdentity_mergeSigners(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	t.Run("an answer", func(t *testing.T) {
		setupTestCache(t)
		f := &signingForge{host: "merge-answer.signing.example.test"}
		forge.Register(f)
		ws, merges, fingerprint := mergeWorkspace(t, f)
		if err := SyncWorkspace(ws, nil); err != nil {
			t.Fatalf("SyncWorkspace: %v", err)
		}
		want := map[string]string{merges[0][:12]: fingerprint, merges[1][:12]: ""}
		for pass := 1; pass <= 2; pass++ {
			if pass == 2 {
				BackfillWorkspaceIdentity(ws)
			}
			if got := mergeRows(t, ws.RepoURL); !maps.Equal(got, want) {
				t.Errorf("pass %d: merge rows = %v, want %v", pass, got, want)
			}
			if n := f.blockRequests(); n != 1 {
				t.Errorf("pass %d: block requests = %d, want 1", pass, n)
			}
		}
		if n := commitRowsOf(t, ws.RepoURL, merges[:]...); n != 0 {
			t.Errorf("rows of the merge commits in core_commits = %d, want none", n)
		}
		facts, err := identity.Attestations(ws.RepoURL)
		if fact := facts[merges[0][:12]]; err != nil || fact != (identity.Attestation{Source: identity.Source("forge_signed"), Host: f.host}) {
			t.Errorf("Attestations() = %v, %v, want the forge_signed fact of %s", facts, err, merges[0][:12])
		}
	})
	t.Run("no answer", func(t *testing.T) {
		setupTestCache(t)
		f := &signingForge{host: "merge-no-answer.signing.example.test", err: forge.ErrNoAnswer}
		forge.Register(f)
		ws, merges, _ := mergeWorkspace(t, f)
		if err := SyncWorkspace(ws, nil); err != nil {
			t.Fatalf("SyncWorkspace: %v", err)
		}
		BackfillWorkspaceIdentity(ws)
		if got, want := mergeRows(t, ws.RepoURL), map[string]string{merges[1][:12]: ""}; !maps.Equal(got, want) {
			t.Errorf("merge rows = %v, want %v", got, want)
		}
		if n := f.blockRequests(); n != 1 {
			t.Errorf("block requests = %d, want 1", n)
		}
	})
}
