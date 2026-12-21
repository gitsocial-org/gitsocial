// merge_signers.go - The signer key of each merge commit of the branches of the workspace that a forge signed, from the raw commit
package identity

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// init registers the schema of the merge signers.
func init() {
	cache.RegisterSchema("identity_merge_signers", mergeSignersSchema)
}

// mergeSignersSchema holds one row of each merge commit that the step read: the key of a forge, or an empty key for no key; a merge commit with no row is not read.
const mergeSignersSchema = `
CREATE TABLE IF NOT EXISTS core_merge_signers (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    signer_key TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash)
);
`

// mergeSignersTimeLimit ends the merge step of a call; the loop checks it between batches.
const mergeSignersTimeLimit = 15 * time.Second

// ReadMergeSigners reads each merge commit of the branches of the workspace with no row: a commit that the forge signed gets the key of a good check with the block of the signing login, each other one an empty key; with ask, a commit with no stored block asks the block one time for each host, and a commit that waits for a block keeps no row.
func ReadMergeSigners(dir string, repoURL protocol.RepoID, ask bool) {
	if dir == "" || repoURL == "" {
		return
	}
	hashes, err := git.MergeCommits(dir)
	if err != nil {
		log.Debug("list the merge commits", "repo", repoURL, "error", err)
		return
	}
	read, err := mergeRowHashes(repoURL)
	if err != nil {
		log.Debug("read the merge rows", "repo", repoURL, "error", err)
		return
	}
	var unread []string
	for _, h := range hashes {
		if len(h) >= 12 && !read[h[:12]] {
			unread = append(unread, h)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), mergeSignersTimeLimit)
	defer cancel()
	asked := map[string]bool{}
	for start := 0; start < len(unread) && ctx.Err() == nil; start += backfillBatchSize {
		raws, err := git.ReadRawCommits(dir, unread[start:min(start+backfillBatchSize, len(unread))])
		if err != nil {
			log.Debug("read the merge commits", "repo", repoURL, "error", err)
			return
		}
		rows, signed := map[string]string{}, map[string]string{}
		for _, raw := range raws {
			if key, settled := mergeSigner(ctx, raw, ask, asked, signed); settled {
				rows[raw.Name[:12]] = key
			}
		}
		writeForgeSigned(signed)
		writeMergeRows(repoURL, rows)
	}
}

// mergeSigner returns the key of a merge commit that the forge signed, "" for each other one, and settled false when it waits for a block of the signing login; with ask, it asks the block of the host one time.
func mergeSigner(ctx context.Context, raw git.RawCommit, ask bool, asked map[string]bool, signed map[string]string) (string, bool) {
	signer := forge.LookupSigner(raw.CommitterEmail)
	if raw.Kind != git.GPGSignature || signer == nil {
		return "", true
	}
	fingerprint, wait := checkSigning(raw, signer, signed)
	host := strings.ToLower(signer.Host())
	if wait && ask && !asked[host] && !hostGaveNoAnswer(host) {
		asked[host] = true
		keyID, _ := forge.SignatureKeyID(raw.Signature) // checkSigning waits only for a signature with a key id
		loginBlock(ctx, signer, host, strings.ToLower(signer.SigningLogin()), keyID)
		fingerprint, wait = checkSigning(raw, signer, signed)
	}
	return fingerprint, !wait
}

// storeMergeNow writes the merge row of the commit when it is a merge commit: the key for a commit that the forge signed, else an empty key.
func storeMergeNow(dir string, commit protocol.CommitKey, key string) {
	raws, err := git.ReadRawCommits(dir, []string{commit.Hash})
	if err != nil || len(raws) == 0 || raws[0].Parents < 2 {
		return
	}
	if forge.LookupSigner(raws[0].CommitterEmail) == nil {
		key = ""
	}
	writeMergeRows(commit.RepoURL, map[string]string{raws[0].Name[:12]: key})
}

// mergeRowHashes returns the hash of each merge row of the repository.
func mergeRowHashes(repoURL protocol.RepoID) (map[string]bool, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]bool, error) {
		rows, err := db.Query(`SELECT hash FROM core_merge_signers WHERE repo_url = ?`, repoURL)
		if err != nil {
			return nil, fmt.Errorf("query the merge rows: %w", err)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var hash string
			if err := rows.Scan(&hash); err != nil {
				return nil, fmt.Errorf("scan a merge row: %w", err)
			}
			out[hash] = true
		}
		return out, rows.Err()
	})
}

// writeMergeRows writes the merge row of each hash in one transaction.
func writeMergeRows(repoURL protocol.RepoID, rows map[string]string) {
	if len(rows) == 0 {
		return
	}
	err := cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		for hash, key := range rows {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO core_merge_signers (repo_url, hash, signer_key) VALUES (?, ?, ?)`, repoURL, hash, key); err != nil {
				return fmt.Errorf("write the merge row of %s: %w", hash, err)
			}
		}
		return tx.Commit()
	})
	if err != nil {
		log.Debug("write the merge rows", "repo", repoURL, "error", err)
	}
}
