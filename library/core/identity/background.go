// background.go - Background resolution of verified bindings during fetch
package identity

import (
	"database/sql"
	"sync"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/log"
)

// backfillBatchSize is the count of rows that one batch of the backfill reads.
const backfillBatchSize = 5000

// backfillTimeLimit ends the backfill of a call; the loop checks it between batches.
const backfillTimeLimit = 30 * time.Second

// BackfillSignerKeys reads the signer keys of the commits of the repository that are not read, the newest first, in batches until none is left or the time limit is over, and returns the count of rows that it wrote and a candidate for each key.
func BackfillSignerKeys(storageDir string, repoURL protocol.RepoID) (int, []VerifyCandidate) {
	return backfillSignerKeys(storageDir, repoURL, backfillBatchSize, backfillTimeLimit)
}

// backfillSignerKeys runs batches of batchSize rows with one memo of the keyring answers, until no row is not read, a read fails, or the time limit is over after a batch.
func backfillSignerKeys(storageDir string, repoURL protocol.RepoID, batchSize int, timeLimit time.Duration) (int, []VerifyCandidate) {
	if storageDir == "" || repoURL == "" {
		return 0, nil
	}
	start, missing := time.Now(), map[string]bool{}
	updated := 0
	var candidates []VerifyCandidate
	for {
		n, batch, read, err := backfillBatch(storageDir, repoURL, batchSize, missing)
		updated += n
		candidates = append(candidates, batch...)
		if err != nil {
			log.Debug("backfill signer keys", "repo", repoURL, "error", err)
		}
		if err != nil || read < batchSize || time.Since(start) >= timeLimit {
			return updated, candidates
		}
	}
}

// backfillBatch reads the signer keys of at most batchSize rows of the repository that are not read, the newest first, and writes each one that is still not read; it returns the rows that it wrote, a candidate for each key, and the count of rows that it read.
func backfillBatch(storageDir string, repoURL protocol.RepoID, batchSize int, missing map[string]bool) (int, []VerifyCandidate, int, error) {
	type row struct {
		hash, branch, email string
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]row, error) {
		r, err := db.Query(`
			SELECT hash, branch, author_email FROM core_commits
			WHERE repo_url = ? AND signer_key IS NULL
			ORDER BY timestamp DESC
			LIMIT ?`, repoURL, batchSize)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []row
		for r.Next() {
			var h, b, e string
			if err := r.Scan(&h, &b, &e); err != nil {
				continue
			}
			out = append(out, row{h, b, e})
		}
		return out, r.Err()
	})
	if err != nil || len(rows) == 0 {
		return 0, nil, 0, err
	}
	hashes := make([]string, 0, len(rows))
	for _, r := range rows {
		hashes = append(hashes, r.hash)
	}
	keys, err := signerKeys(storageDir, repoURL, hashes, missing)
	if err != nil {
		return 0, nil, len(rows), err
	}
	updated := 0
	candidates := make([]VerifyCandidate, 0, len(rows))
	err = cache.ExecLocked(func(db *sql.DB) error {
		stmt, err := db.Prepare(`UPDATE core_commits SET signer_key = ? WHERE repo_url = ? AND hash = ? AND branch = ? AND signer_key IS NULL`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			key := keys[r.hash]
			res, err := stmt.Exec(key, repoURL, r.hash, r.branch)
			if err != nil {
				continue
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				continue
			}
			updated++
			if key != "" && r.email != "" {
				candidates = append(candidates, VerifyCandidate{RepoURL: repoURL, Hash: r.hash, SignerKey: key, Email: r.email})
			}
		}
		return nil
	})
	return updated, candidates, len(rows), err
}

// VerifyCandidate is one (commit, signer key, email) tuple submitted for
// background verification.
type VerifyCandidate struct {
	RepoURL   protocol.RepoID
	Hash      string
	SignerKey string
	Email     string
}

// VerifyCandidates resolves bindings for the given candidates in parallel,
// skipping anything already in the cache. Path failures are non-fatal — they
// produce negative cache entries that the next fetch will retry.
func VerifyCandidates(candidates []VerifyCandidate, parallel int) {
	if len(candidates) == 0 {
		return
	}
	if parallel <= 0 {
		parallel = 4
	}

	seen := make(map[string]bool, len(candidates))
	work := make([]VerifyCandidate, 0, len(candidates))
	for _, c := range candidates {
		if c.SignerKey == "" || c.Email == "" {
			continue
		}
		key := NormalizeSignerKey(c.SignerKey) + "\x00" + NormalizeEmail(c.Email)
		if seen[key] {
			continue
		}
		seen[key] = true
		if existing := LookupBinding(c.SignerKey, c.Email); existing != nil {
			continue
		}
		work = append(work, c)
	}
	if len(work) == 0 {
		return
	}

	log.Debug("identity: resolving bindings", "count", len(work))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, c := range work {
		wg.Add(1)
		sem <- struct{}{}
		go func(c VerifyCandidate) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, err := VerifyBinding(c.SignerKey, c.Email, c.RepoURL, c.Hash); err != nil {
				log.Debug("identity: verify binding", "email", c.Email, "error", err)
			}
		}(c)
	}
	wg.Wait()
}
