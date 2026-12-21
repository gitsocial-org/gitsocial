// lookup.go - The lookup of the key block of a waiting signature at the forge of its repository
package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// answerNoAnswer is the answer of the one lookup row of a host: the host gave no answer.
const answerNoAnswer = "no_answer"

// maxSampleCommits is how many commits of one key id a call asks the commits API for.
const maxSampleCommits = 5

// The results of the lookup of the key block of a login.
const (
	loginNoKey   = iota // the stored block does not have the key id
	loginHasKey         // the stored block has the key id
	loginUnknown        // no block is stored
	loginStop           // the host gave no answer, or the context of the call is done
)

// waitingCommit is a waiting signature with the author email of its commit and the time of its last commits API request.
type waitingCommit struct {
	hash, keyID, email string
	triedAt            time.Time
}

// lookupWaiting runs the lookups for the key ids of the waiting rows of the repository, serial under one context, the key id with the most rows first; the committers of the first 5 commits of each key id tell whether the forge signed one of them, and a repository with no forge adapter asks only for those.
func lookupWaiting(dir string, repoURL protocol.RepoID) {
	groups, err := waitingByKeyID(repoURL)
	if err != nil || len(groups) == 0 {
		if err != nil {
			log.Debug("read the waiting signatures", "repo", repoURL, "error", err)
		}
		return
	}
	var samples []string
	group := map[string]int{}
	for i, commits := range groups {
		for _, c := range commits[:min(len(commits), maxSampleCommits)] {
			samples = append(samples, c.hash)
			group[c.hash] = i
		}
	}
	raws, err := git.ReadRawCommits(dir, samples)
	if err != nil {
		log.Debug("read the first waiting commits", "repo", repoURL, "error", err)
	}
	signers := map[int]forge.Forge{}
	for _, raw := range raws {
		if signer := forge.LookupSigner(raw.CommitterEmail); signer != nil && signers[group[raw.Hash]] == nil {
			signers[group[raw.Hash]] = signer
		}
	}
	if f, _, _, err := forge.LookupForRepo(string(repoURL)); (err != nil || f == nil) && len(signers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), forgeLookupTime)
	defer cancel()
	for i, commits := range groups {
		if !lookupKeyID(ctx, dir, repoURL, signers[i], commits) {
			return
		}
	}
}

// waitingByKeyID returns the waiting rows of the repository in groups of one key id, the largest group first, each group with its oldest commit first and a commit with no row in core_commits last.
func waitingByKeyID(repoURL protocol.RepoID) ([][]waitingCommit, error) {
	commits, err := cache.QueryLocked(func(db *sql.DB) ([]waitingCommit, error) {
		rows, err := db.Query(`SELECT w.hash, w.key_id, COALESCE(w.tried_at, ''), COALESCE(MIN(c.author_email), '')
			FROM core_signatures_waiting w
			LEFT JOIN core_commits c ON c.repo_url = w.repo_url AND c.hash = w.hash
			WHERE w.repo_url = ?
			GROUP BY w.hash, w.key_id, w.tried_at
			ORDER BY MIN(c.timestamp) IS NULL, MIN(c.timestamp), w.hash`, repoURL)
		if err != nil {
			return nil, fmt.Errorf("read the waiting signatures: %w", err)
		}
		defer rows.Close()
		var out []waitingCommit
		for rows.Next() {
			var w waitingCommit
			var triedAt string
			if err := rows.Scan(&w.hash, &w.keyID, &triedAt, &w.email); err != nil {
				return nil, fmt.Errorf("read a waiting signature: %w", err)
			}
			w.triedAt, _ = time.Parse(time.RFC3339, triedAt) // NULL gives the zero time, a commit with no request
			out = append(out, w)
		}
		return out, rows.Err()
	})
	if err != nil {
		return nil, err
	}
	var groups [][]waitingCommit
	index := map[string]int{}
	for _, w := range commits {
		i, ok := index[w.keyID]
		if !ok {
			i = len(groups)
			index[w.keyID] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], w)
	}
	slices.SortStableFunc(groups, func(a, b []waitingCommit) int { return len(b) - len(a) })
	return groups, nil
}

// lookupKeyID looks up the key block of the key id of the waiting commits: when the forge signer signed one of them, the block of its signing login first; then, for a repository with a forge adapter, the block of the signing login of that forge, the block of the owner, the block of the noreply login of the first sample commit, then the commits API for the sample commits, the oldest first; it returns false when the lookups of the call end.
func lookupKeyID(ctx context.Context, dir string, repoURL protocol.RepoID, signer forge.Forge, commits []waitingCommit) bool {
	if len(commits) == 0 {
		return true
	}
	keyID := commits[0].keyID
	if signer != nil {
		host := strings.ToLower(signer.Host())
		if hostGaveNoAnswer(host) {
			return true
		}
		switch loginBlock(ctx, signer, host, strings.ToLower(signer.SigningLogin()), keyID) {
		case loginStop:
			return ctx.Err() == nil
		case loginHasKey:
			return true
		}
	}
	f, owner, repo, err := forge.LookupForRepo(string(repoURL))
	if err != nil || f == nil || owner == "" || repo == "" {
		return true
	}
	host := hostOf(repoURL)
	if hostGaveNoAnswer(host) {
		return false
	}
	if login := strings.ToLower(f.SigningLogin()); login != "" {
		switch loginBlock(ctx, f, strings.ToLower(f.Host()), login, keyID) {
		case loginStop:
			return false
		case loginHasKey:
			return true
		}
	}
	var samples []waitingCommit
	for _, c := range commits {
		if c.triedAt.IsZero() || time.Since(c.triedAt) > waitingRetryTTL {
			samples = append(samples, c)
		}
	}
	logins := []string{strings.ToLower(owner)}
	if len(samples) > 0 {
		if login := noreplyLogin(samples[0].email); login != "" && login != logins[0] {
			logins = append(logins, login)
		}
	}
	for _, login := range logins {
		switch loginBlock(ctx, f, host, login, keyID) {
		case loginStop:
			return false
		case loginHasKey:
			return true
		}
	}
	for _, sample := range samples[:min(len(samples), maxSampleCommits)] {
		next, stop := lookupSample(ctx, f, dir, repoURL, owner, repo, sample)
		if stop {
			return false
		}
		if !next {
			return true
		}
	}
	return true
}

// lookupSample asks the commits API for the sample commit and the block of the login that it names, and writes no forge_api row of a forge key; next is true when the answer deletes the waiting row of the commit, and stop when the lookups of the call end.
func lookupSample(ctx context.Context, f forge.Forge, dir string, repoURL protocol.RepoID, owner, repoName string, sample waitingCommit) (next, stop bool) {
	host, commit := hostOf(repoURL), protocol.CommitKey{RepoURL: repoURL, Hash: sample.hash}
	cv, err := f.FetchCommitVerification(ctx, owner, repoName, sample.hash)
	switch {
	case ctx.Err() != nil:
		return false, true
	case errors.Is(err, forge.ErrNoAnswer):
		writeNoAnswer(host)
		return false, true
	case err != nil:
		log.Debug("forge commits API of a waiting signature", "host", host, "hash", sample.hash, "error", err)
		setTriedAt(commit)
		return false, false
	case cv.AccountLogin == "" || !answerBinds(cv, sample.email):
		return deleteSample(commit), false
	}
	switch loginBlock(ctx, f, host, strings.ToLower(cv.AccountLogin), sample.keyID) {
	case loginStop:
		return false, true
	case loginNoKey:
		return deleteSample(commit), false
	case loginUnknown:
		return false, false
	}
	raws, err := git.ReadRawCommits(dir, []string{sample.hash})
	if raws = gpgCommits(raws); err != nil || len(raws) != 1 {
		return false, false
	}
	signed := map[string]string{}
	defer writeForgeSigned(signed)
	if fingerprint, _, err := checkStored(raws[0], signed); err == nil && fingerprint != "" && signed[fingerprint] == "" && !isForgeKey(fingerprint) {
		storeBinding(&Binding{KeyFingerprint: fingerprint, Email: NormalizeEmail(sample.email), Source: SourceForgeAPI, ForgeHost: host, ForgeAccount: cv.AccountID, ResolvedAt: time.Now().UTC(), Verified: true})
	}
	return false, false
}

// deleteSample deletes the waiting row of the sample commit and returns true, so the lookup goes on with the next sample commit.
func deleteSample(commit protocol.CommitKey) bool {
	if err := deleteWaiting(commit.RepoURL, []string{commit.Hash}); err != nil {
		log.Debug("delete a waiting signature", "repo", commit.RepoURL, "hash", commit.Hash, "error", err)
	}
	return true
}

// loginBlock looks up whether the key block of the login has the key id, from a stored block younger than forgeBlockTTL or one request that stores it; an answer other than ErrNoAnswer that gives no block that parses stores the login with no key.
func loginBlock(ctx context.Context, f forge.Forge, host, login, keyID string) int {
	if fresh, has := storedLoginKey(host, login, keyID); fresh {
		return loginResult(has)
	}
	block, err := f.FetchGPGKeys(ctx, login)
	switch {
	case ctx.Err() != nil:
		return loginStop
	case errors.Is(err, forge.ErrNoAnswer):
		writeNoAnswer(host)
		return loginStop
	case err != nil:
		log.Debug("forge GPG keys of a login", "host", host, "user", login, "error", err)
		block = ""
	}
	if err := storeForgeBlock(host, login, block); err != nil {
		log.Debug("store the key block of a login", "host", host, "user", login, "error", err)
		return loginUnknown
	}
	_, has := storedLoginKey(host, login, keyID)
	return loginResult(has)
}

// loginResult gives the result of a stored block that has the key id or not.
func loginResult(has bool) int {
	if has {
		return loginHasKey
	}
	return loginNoKey
}

// storedLoginKey reports whether the stored block of the login is younger than forgeBlockTTL, and whether it holds the key id.
func storedLoginKey(host, login, keyID string) (bool, bool) {
	got, err := cache.QueryLocked(func(db *sql.DB) ([2]bool, error) {
		var fresh, has bool
		rows, err := db.Query(`SELECT fingerprint, fetched_at FROM core_forge_keys WHERE forge_host = ? AND login = ?`, host, login)
		if err != nil {
			return [2]bool{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var fingerprint, fetchedAt string
			if err := rows.Scan(&fingerprint, &fetchedAt); err != nil {
				return [2]bool{}, err
			}
			at, _ := time.Parse(time.RFC3339, fetchedAt) // a time that does not parse is old
			fresh = fresh || time.Since(at) < forgeBlockTTL
			has = has || (fingerprint != "" && strings.HasSuffix(fingerprint, keyID))
		}
		return [2]bool{fresh, has}, rows.Err()
	})
	if err != nil {
		log.Debug("read the stored key block of a login", "host", host, "user", login, "error", err)
	}
	return got[0], got[1]
}

// hostGaveNoAnswer reports whether the "no answer" row of the host is younger than forgeNoAnswerTTL.
func hostGaveNoAnswer(host string) bool {
	triedAt, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var at string
		err := db.QueryRow(`SELECT tried_at FROM core_forge_key_lookups WHERE forge_host = ? AND key_id = '' AND answer = ?`, host, answerNoAnswer).Scan(&at)
		return at, err
	})
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, triedAt)
	return err == nil && time.Since(at) < forgeNoAnswerTTL
}

// writeNoAnswer writes the "no answer" row of the host with the time of now.
func writeNoAnswer(host string) {
	err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT OR REPLACE INTO core_forge_key_lookups (forge_host, key_id, answer, tried_at) VALUES (?, '', ?, ?)`, host, answerNoAnswer, time.Now().UTC().Format(time.RFC3339))
		return err
	})
	if err != nil {
		log.Debug("write the no answer row of a host", "host", host, "error", err)
	}
}

// setTriedAt sets the time of the last commits API request of the waiting commit to now.
func setTriedAt(commit protocol.CommitKey) {
	err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_signatures_waiting SET tried_at = ? WHERE repo_url = ? AND hash = ?`, time.Now().UTC().Format(time.RFC3339), commit.RepoURL, commit.Hash)
		return err
	})
	if err != nil {
		log.Debug("set the time of a waiting signature", "repo", commit.RepoURL, "hash", commit.Hash, "error", err)
	}
}
