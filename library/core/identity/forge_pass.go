// forge_pass.go - The forge pass of a repository: the due pairs, the sample of each, the request of the commits API and the rows of its answer
package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

const (
	forgePassTime     = 20 * time.Second
	forgePairRetry    = 7 * 24 * time.Hour
	forgePassNotFound = 5
	forgePassWorkers  = 4
	forgePairRows     = 5
)

// forgeSample is a commit of a pair that the forge pass can name: its full hash and the commit time of its row.
type forgeSample struct {
	hash string
	at   time.Time
}

// forgeDue is a due pair of the forge pass with its samples, the newest first, and the time of its negative forge_api row, zero for none.
type forgeDue struct {
	key, email string
	samples    []forgeSample
	denied     time.Time
}

// CheckForges runs the forge pass of a repository in 20 seconds: each pair with no positive forge row gets the stored key blocks, then each due pair gets the commits API request of its samples, with 4 workers.
func CheckForges(dir string, repoURL protocol.RepoID) {
	ctx, cancel := context.WithTimeout(context.Background(), forgePassTime)
	defer cancel()
	checkForges(ctx, dir, repoURL)
}

// checkForges is CheckForges in the context; it does nothing for a host with no forge adapter or with a "no answer" row younger than 1 hour, it first gets the block of the signing login so that no pair of a forge key is asked, and it ends at no answer and after 5 pairs with no found commit.
func checkForges(ctx context.Context, dir string, repoURL protocol.RepoID) {
	f, owner, repoName, err := forge.LookupForRepo(string(repoURL))
	if err != nil || f == nil || owner == "" || repoName == "" {
		return
	}
	host := hostOf(repoURL)
	if hostGaveNoAnswer(host) {
		return
	}
	if login := strings.ToLower(f.SigningLogin()); login != "" && loginBlock(ctx, f, strings.ToLower(f.Host()), login, "") == loginStop {
		return
	}
	due, err := forgeDuePairs(dir, repoURL, host, time.Now())
	if err != nil {
		log.Warn("forge pass: read the pairs", "repo", repoURL, "error", err)
		return
	}
	if len(due) == 0 {
		return
	}
	log.Debug("forge pass", "repo", repoURL, "due", len(due))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	work := make(chan forgeDue)
	var notFound atomic.Int32
	var wg sync.WaitGroup
	for range min(forgePassWorkers, len(due)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pair := range work {
				if ctx.Err() == nil {
					askPair(ctx, cancel, f, repoURL, host, pair, &notFound)
				}
			}
		}()
	}
	for _, pair := range due {
		if ctx.Err() != nil {
			break
		}
		work <- pair
	}
	close(work)
	wg.Wait()
}

// askPair asks the newest sample of a pair that is still due, and the oldest after ErrNotFound, and writes a denial when the forge holds neither; no answer ends the pass, and so does the fifth pair with no found commit.
func askPair(ctx context.Context, cancel context.CancelFunc, f forge.Forge, repoURL protocol.RepoID, host string, pair forgeDue, notFound *atomic.Int32) {
	if knownForgeBinding(pair.key, pair.email) != nil || !forgePairDue(forgeDenial(pair.key, pair.email, host), pair.samples[0].at, time.Now()) {
		return
	}
	asked := []forgeSample{pair.samples[0]}
	if len(pair.samples) > 1 {
		asked = append(asked, pair.samples[len(pair.samples)-1])
	}
	for _, sample := range asked {
		switch result, _ := askForge(ctx, f, protocol.CommitKey{RepoURL: repoURL, Hash: sample.hash}, pair.key, pair.email); result {
		case askStopped:
			cancel()
			return
		case askNotFound:
			continue
		}
		return
	}
	storeDenial(&Binding{KeyFingerprint: pair.key, Email: pair.email, Source: SourceForgeAPI, ForgeHost: host, ResolvedAt: time.Now().UTC()})
	if notFound.Add(1) >= forgePassNotFound {
		cancel()
	}
}

// forgeDuePairs returns the due pairs of the repository in the order of the pass: the pairs with no forge_api row of the host, the newest sample first, then the others, the oldest row first; a pair that the stored key blocks bind gets its row here and is not due, and a pair that its rows show as not due starts no git process.
func forgeDuePairs(dir string, repoURL protocol.RepoID, host string, now time.Time) ([]forgeDue, error) {
	pairs, err := repositoryPairs(repoURL)
	if err != nil {
		return nil, err
	}
	var open [][2]string
	for _, pair := range pairs {
		if knownForgeBinding(pair[0], pair[1]) != nil {
			continue
		}
		if b := tryForgeGPG(repoURL, pair[0], pair[1]); b != nil {
			storeBinding(b)
			continue
		}
		open = append(open, pair)
	}
	if len(open) == 0 {
		return nil, nil
	}
	rows, err := pairRows(repoURL, open)
	if err != nil {
		return nil, err
	}
	// A sample is never newer than the newest row of its pair, so a pair that this drops is not due by any sample.
	open = slices.DeleteFunc(open, func(pair [2]string) bool {
		denied := forgeDenial(pair[0], pair[1], host)
		return len(rows[pair]) == 0 || (!denied.IsZero() && now.Sub(denied) <= forgePairRetry && !denied.Before(rows[pair][0].at))
	})
	if len(open) == 0 {
		return nil, nil
	}
	samples, err := pairSamples(dir, open, rows)
	if err != nil {
		return nil, err
	}
	var due []forgeDue
	for _, pair := range open {
		s := samples[pair]
		if len(s) == 0 {
			continue
		}
		if denied := forgeDenial(pair[0], pair[1], host); forgePairDue(denied, s[0].at, now) {
			due = append(due, forgeDue{key: pair[0], email: pair[1], samples: s, denied: denied})
		}
	}
	slices.SortStableFunc(due, func(a, b forgeDue) int {
		switch {
		case a.denied.IsZero() != b.denied.IsZero() && a.denied.IsZero():
			return -1
		case a.denied.IsZero() != b.denied.IsZero():
			return 1
		case a.denied.IsZero():
			return b.samples[0].at.Compare(a.samples[0].at)
		}
		return a.denied.Compare(b.denied)
	})
	return due, nil
}

// forgePairDue reports whether a pair with no positive forge row is due: no denial, a denial older than 7 days, or a denial older than the time of its sample when that time is not after now.
func forgePairDue(denied, sampleAt, now time.Time) bool {
	return denied.IsZero() || now.Sub(denied) > forgePairRetry || (!sampleAt.After(now) && denied.Before(sampleAt))
}

// forgeDenial returns the time of the latest negative forge_api row of the pair on the host, zero for none.
func forgeDenial(signerKey, email, host string) time.Time {
	var at time.Time
	for _, b := range loadBindings(email, signerKey) {
		if b.Source == SourceForgeAPI && b.ForgeHost == host && !b.Verified && b.ResolvedAt.After(at) {
			at = b.ResolvedAt
		}
	}
	return at
}

// pairSamples returns the samples of each pair, the newest first: of the rows of the pair, each commit that the directory holds by an unambiguous name, with the pair email as author and as committer, whose signer key, read now from the directory, is the key of the pair.
func pairSamples(dir string, pairs [][2]string, rows map[[2]string][]forgeSample) (map[[2]string][]forgeSample, error) {
	var names []string
	for _, pair := range pairs {
		for _, row := range rows[pair] {
			names = append(names, row.hash)
		}
	}
	raws, err := git.ReadRawCommits(dir, names)
	if err != nil {
		return nil, fmt.Errorf("read the commits of the pairs: %w", err)
	}
	byName := make(map[string]git.RawCommit, len(raws))
	var full []string
	for _, raw := range raws {
		if resolve.SamePerson(raw.CommitterEmail, raw.AuthorEmail) && len(raw.Name) == 40 {
			byName[raw.Hash] = raw
			full = append(full, raw.Name)
		}
	}
	keys, _, err := readSignerKeys(dir, full, map[string]bool{})
	if err != nil {
		return nil, fmt.Errorf("read the signer keys of the pairs: %w", err)
	}
	out := make(map[[2]string][]forgeSample, len(pairs))
	for _, pair := range pairs {
		for _, row := range rows[pair] {
			raw, ok := byName[row.hash]
			if ok && resolve.SamePerson(raw.AuthorEmail, pair[1]) && matchesFingerprint(NormalizeSignerKey(keys[raw.Name]), pair[0]) {
				out[pair] = append(out[pair], forgeSample{hash: raw.Name, at: row.at})
			}
		}
	}
	return out, nil
}

// pairRows returns the 5 newest commit rows of each pair of the repository, a hash one time, stale rows also.
func pairRows(repoURL protocol.RepoID, pairs [][2]string) (map[[2]string][]forgeSample, error) {
	wanted := make(map[[2]string]bool, len(pairs))
	for _, pair := range pairs {
		wanted[pair] = true
	}
	return cache.QueryLocked(func(db *sql.DB) (map[[2]string][]forgeSample, error) {
		rows, err := db.Query(`SELECT hash, signer_key, author_email, timestamp FROM core_commits
			WHERE repo_url = ? AND signer_key IS NOT NULL AND signer_key != '' ORDER BY timestamp DESC, hash`, repoURL)
		if err != nil {
			return nil, fmt.Errorf("query the rows of the pairs: %w", err)
		}
		defer rows.Close()
		out := map[[2]string][]forgeSample{}
		for rows.Next() {
			var hash, key, email, at string
			if err := rows.Scan(&hash, &key, &email, &at); err != nil {
				return nil, fmt.Errorf("scan a row of a pair: %w", err)
			}
			pair := [2]string{NormalizeSignerKey(key), NormalizeEmail(email)}
			if !wanted[pair] || len(out[pair]) >= forgePairRows || slices.ContainsFunc(out[pair], func(s forgeSample) bool { return s.hash == hash }) {
				continue
			}
			when, _ := time.Parse(time.RFC3339, at) // a time that does not parse is the zero time
			out[pair] = append(out[pair], forgeSample{hash: hash, at: when})
		}
		return out, rows.Err()
	})
}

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
