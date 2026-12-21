// merge_signers_test.go - Tests of the merge row that id verify writes for a merge commit
package identity

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// mergeRow returns the key of the merge row of the hash, and whether it has a row.
func mergeRow(t *testing.T, repoURL protocol.RepoID, hash string) (string, bool) {
	t.Helper()
	key, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var key string
		return key, db.QueryRow(`SELECT signer_key FROM core_merge_signers WHERE repo_url = ? AND hash = ?`, repoURL, hash[:12]).Scan(&key)
	})
	if err == cache.ErrNotFound {
		return "", false
	}
	if err != nil {
		t.Fatalf("read the merge row: %v", err)
	}
	return key, true
}

// TestSignerKeyNow_writesTheMergeRow: the merge step with no request leaves a merge commit that the forge signed with no stored block not read; SignerKeyNow of a merge commit that the forge signed writes its key as the merge row, of a merge commit with no signature the empty key, and of a commit with one parent no row.
func TestSignerKeyNow_writesTheMergeRow(t *testing.T) {
	f := &lookupForge{}
	dir, home, repoURL := signingRepo(t, f)
	first := forgeSignedCommit(t, f, home, dir, "first\n")
	second := forgeSignedCommit(t, f, home, dir, "second\n")
	run := func(args ...string) string {
		t.Helper()
		out, err := git.ExecGit(dir, args)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out.Stdout)
	}
	t.Setenv("GIT_COMMITTER_EMAIL", f.signingEmail)
	signed := run("-c", "gpg.format=openpgp", "-c", "user.signingkey="+first.Fingerprint, "-c", "gpg.program=gpg", "commit-tree", git.EmptyTreeHash, "-p", first.Hash, "-p", second.Hash, "-S", "-m", "merged on the forge")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	plain := run("commit-tree", git.EmptyTreeHash, "-p", first.Hash, "-p", second.Hash, "-m", "plain merge")
	withNoGPG(t, dir)
	run("update-ref", "refs/heads/main", signed)
	run("update-ref", "refs/heads/other", plain)
	ReadMergeSigners(dir, repoURL, false)
	if logins, shas := f.requests(); len(logins)+len(shas) != 0 {
		t.Errorf("requests of the step with no request = %v, %v, want none", logins, shas)
	}
	if _, row := mergeRow(t, repoURL, signed); row {
		t.Error("the step with no request and no stored block wrote the row of the signed merge commit")
	}
	if key, row := mergeRow(t, repoURL, plain); key != "" || !row {
		t.Errorf("merge row of the plain merge commit = %q, %v, want the empty key", key, row)
	}
	if err := storeForgeBlock(f.host, "web-flow", first.Block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	for _, tt := range []struct {
		hash, want string
		row        bool
	}{{signed, first.Fingerprint, true}, {plain, "", true}, {first.Hash, "", false}} {
		if _, _, err := SignerKeyNow(dir, repoURL, tt.hash); err != nil {
			t.Fatalf("SignerKeyNow(%s): %v", tt.hash[:12], err)
		}
		if key, row := mergeRow(t, repoURL, tt.hash); key != tt.want || row != tt.row {
			t.Errorf("merge row of %s = %q, %v, want %q, %v", tt.hash[:12], key, row, tt.want, tt.row)
		}
	}
}
