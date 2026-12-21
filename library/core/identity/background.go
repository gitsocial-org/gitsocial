// background.go - The identity pass of a repository: the signer keys of the rows, the waiting signatures, the forge pass and the domain pass
package identity

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/log"
)

// backfillBatchSize is the count of rows that one batch of the backfill reads.
const backfillBatchSize = 5000

// backfillTimeLimit ends the backfill of a call; the loop checks it between batches.
const backfillTimeLimit = 30 * time.Second

// CheckRepository is the one identity pass of a repository at the directory: the signer keys of the rows that are not read, the waiting signatures, the forge pass and the domain pass, each step with its own time limit.
func CheckRepository(dir string, repoURL protocol.RepoID) {
	if dir == "" || repoURL == "" {
		return
	}
	if updated := BackfillSignerKeys(dir, repoURL); updated > 0 {
		log.Debug("backfilled signer keys", "repo", repoURL, "count", updated)
	}
	ResolveWaiting(dir, repoURL)
	CheckForges(dir, repoURL)
	CheckDomains(repoURL)
}

// BackfillSignerKeys reads the signer keys of the commits of the repository that are not read, the newest first, in batches until none is left or the time limit is over, and returns the count of rows that it wrote.
func BackfillSignerKeys(storageDir string, repoURL protocol.RepoID) int {
	return backfillSignerKeys(storageDir, repoURL, backfillBatchSize, backfillTimeLimit)
}

// backfillSignerKeys runs batches of batchSize rows with one memo of the keyring answers, until no row is not read, a read fails, or the time limit is over after a batch.
func backfillSignerKeys(storageDir string, repoURL protocol.RepoID, batchSize int, timeLimit time.Duration) int {
	if storageDir == "" || repoURL == "" {
		return 0
	}
	start, missing := time.Now(), map[string]bool{}
	updated := 0
	for {
		n, read, err := backfillBatch(storageDir, repoURL, batchSize, missing)
		updated += n
		if err != nil {
			log.Debug("backfill signer keys", "repo", repoURL, "error", err)
		}
		if err != nil || read < batchSize || time.Since(start) >= timeLimit {
			return updated
		}
	}
}

// backfillBatch reads the signer keys of at most batchSize rows of the repository that are not read, the newest first, and writes each one that is still not read; it returns the rows that it wrote and the count of rows that it read.
func backfillBatch(storageDir string, repoURL protocol.RepoID, batchSize int, missing map[string]bool) (int, int, error) {
	type row struct {
		hash, branch string
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]row, error) {
		r, err := db.Query(`
			SELECT hash, branch FROM core_commits
			WHERE repo_url = ? AND signer_key IS NULL
			ORDER BY timestamp DESC
			LIMIT ?`, repoURL, batchSize)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []row
		for r.Next() {
			var h, b string
			if err := r.Scan(&h, &b); err != nil {
				continue
			}
			out = append(out, row{h, b})
		}
		return out, r.Err()
	})
	if err != nil || len(rows) == 0 {
		return 0, 0, err
	}
	hashes := make([]string, 0, len(rows))
	for _, r := range rows {
		hashes = append(hashes, r.hash)
	}
	keys, err := signerKeys(storageDir, repoURL, hashes, missing)
	if err != nil {
		return 0, len(rows), err
	}
	updated := 0
	err = cache.ExecLocked(func(db *sql.DB) error {
		stmt, err := db.Prepare(`UPDATE core_commits SET signer_key = ? WHERE repo_url = ? AND hash = ? AND branch = ? AND signer_key IS NULL`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			res, err := stmt.Exec(keys[r.hash], repoURL, r.hash, r.branch)
			if err != nil {
				continue
			}
			if n, err := res.RowsAffected(); err == nil && n > 0 {
				updated++
			}
		}
		return nil
	})
	return updated, len(rows), err
}
