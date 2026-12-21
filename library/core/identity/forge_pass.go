// forge_pass.go - The request of the commits API for a pair and the rows of its answer
package identity

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// The results of the request of one commit of a pair.
const (
	askStopped  = iota // the context is done, or the forge gave no answer
	askNotFound        // the forge does not hold the commit
	askBound           // the answer binds the pair
	askDenied          // the answer does not bind the pair, or an error of no type
	askFailed          // the repository URL names no repository of the forge
)

// askForge asks the commits API for the commit and writes the row of the answer: none when the context is done, the "no answer" row of the host for ErrNoAnswer, none for ErrNotFound, a positive forge_api row for an answer that binds, else a negative one, also for an error of no type, that writes over no positive forge_api row of the host.
func askForge(ctx context.Context, f forge.Forge, commit protocol.CommitKey, signerKey, email string) (int, *Binding) {
	host := hostOf(commit.RepoURL)
	_, owner, repoName, err := forge.ParseRepoURL(string(commit.RepoURL))
	if err != nil {
		return askFailed, nil
	}
	cv, err := f.FetchCommitVerification(ctx, owner, repoName, commit.Hash)
	switch {
	case ctx.Err() != nil:
		return askStopped, nil
	case errors.Is(err, forge.ErrNoAnswer):
		writeNoAnswer(host)
		return askStopped, nil
	case errors.Is(err, forge.ErrNotFound):
		return askNotFound, nil
	}
	b := &Binding{KeyFingerprint: NormalizeSignerKey(signerKey), Email: NormalizeEmail(email), Source: SourceForgeAPI, ForgeHost: host, ResolvedAt: time.Now().UTC()}
	if err != nil || cv == nil || !answerBinds(cv, email) {
		if err != nil {
			log.Debug("forge commits API", "host", host, "hash", commit.Hash, "error", err)
		}
		storeDenial(b)
		return askDenied, b
	}
	b.ForgeAccount, b.Verified = cv.AccountID, true
	storeBinding(b)
	return askBound, b
}

// storeDenial writes the negative row of the binding only when the pair has no positive row of its source and host; a positive row of another source stays beside it.
func storeDenial(b *Binding) {
	err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT OR REPLACE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, forge_account, verified, resolved_at)
			SELECT ?, ?, ?, ?, NULL, 0, ?
			WHERE NOT EXISTS (SELECT 1 FROM core_verified_bindings WHERE email = ? AND verified = 1 AND source = ? AND forge_host = ?
			  AND (key_fingerprint = ?
			       OR (length(key_fingerprint) >= 16 AND ? LIKE '%' || key_fingerprint)
			       OR (length(?) >= 16 AND key_fingerprint LIKE '%' || ?)))`,
			b.KeyFingerprint, b.Email, string(b.Source), b.ForgeHost, b.ResolvedAt.UTC().Format(time.RFC3339),
			b.Email, string(b.Source), b.ForgeHost, b.KeyFingerprint, b.KeyFingerprint, b.KeyFingerprint, b.KeyFingerprint)
		return err
	})
	if err != nil {
		log.Debug("store the denial of a pair", "email", b.Email, "error", err)
	}
}
