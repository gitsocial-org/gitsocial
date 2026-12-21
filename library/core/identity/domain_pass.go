// domain_pass.go - The domain pass of a repository: the requests of its due hosts and the dns rows of its pairs
package identity

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const (
	domainPassTime     = 10 * time.Second
	domainPassRequests = 20
	domainHostKeep     = 30 * 24 * time.Hour
)

// CheckDomains asks the due hosts of the signed pairs of a repository and writes the dns row of each pair whose result changed; it does nothing when the domain source is off.
func CheckDomains(repoURL protocol.RepoID) {
	if !dnsEnabled.Load() {
		return
	}
	pairs, err := repositoryPairs(repoURL)
	if err != nil {
		log.Warn("domain pass: read the pairs", "repo", repoURL, "error", err)
		return
	}
	var hosts []string
	for _, pair := range pairs {
		host := domainHost(pair[1])
		hosts = append(hosts, host, mailParentDomain(host))
	}
	if err := askDueHosts(hosts, time.Now()); err != nil {
		log.Warn("domain pass: ask the hosts", "repo", repoURL, "error", err)
		return
	}
	rows, err := readDomainRows(hosts)
	if err != nil {
		log.Warn("domain pass: read the answers", "repo", repoURL, "error", err)
		return
	}
	now := time.Now()
	for _, pair := range pairs {
		host := domainHost(pair[1])
		result := resultOfRows(rows, host, localPart(pair[1]), pair[0], now)
		if _, attempted := rows[host]; result == domainUnknown && !attempted {
			continue // a host that no pass asked keeps its rows until its first attempt
		}
		if err := writeDomainResult(pair[0], pair[1], result, now); err != nil {
			log.Warn("domain pass: write the row", "repo", repoURL, "email", pair[1], "error", err)
		}
	}
	if err := deleteOldDomainAnswers(now); err != nil {
		log.Warn("domain pass: delete old hosts", "error", err)
	}
}

// repositoryPairs returns each distinct pair of signer key and normalized author email of the commits of a repository, stale rows also; a forge key makes no pair.
func repositoryPairs(repoURL protocol.RepoID) ([][2]string, error) {
	return cache.QueryLocked(func(db *sql.DB) ([][2]string, error) {
		rows, err := db.Query(`SELECT DISTINCT c.signer_key, LOWER(c.author_email) FROM core_commits c
			WHERE c.repo_url = ? AND c.signer_key IS NOT NULL AND c.signer_key != '' AND NOT `+forgeKeyMatch("c.signer_key"), repoURL)
		if err != nil {
			return nil, fmt.Errorf("query the pairs: %w", err)
		}
		defer rows.Close()
		seen := map[[2]string]bool{}
		var out [][2]string
		for rows.Next() {
			var key, email string
			if err := rows.Scan(&key, &email); err != nil {
				return nil, fmt.Errorf("scan a pair: %w", err)
			}
			pair := [2]string{NormalizeSignerKey(key), NormalizeEmail(email)}
			if pair[0] == "" || pair[1] == "" || seen[pair] {
				continue
			}
			seen[pair] = true
			out = append(out, pair)
		}
		return out, rows.Err()
	})
}

// askDueHosts sends the request of each due host, serially in one context of 10 seconds, at most 20, the oldest last attempt first, and reads the row of a host again before its request, so a host that another pass asked meanwhile is skipped; when hosts with a stored answer and hosts with none are both due, each group gets at most 10.
func askDueHosts(hosts []string, now time.Time) error {
	rows, err := readDomainRows(hosts)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var answered, never []string
	for _, host := range hosts {
		row, found := rows[host]
		if host == "" || seen[host] || !domainDue(row, found, now) {
			continue
		}
		seen[host] = true
		if row.identities.Valid {
			answered = append(answered, host)
		} else {
			never = append(never, host)
		}
	}
	lastAttempt := func(host string) time.Time {
		row := rows[host]
		if row.triedAt.After(row.answeredAt) {
			return row.triedAt
		}
		return row.answeredAt
	}
	byAttempt := func(list []string) {
		sort.SliceStable(list, func(i, j int) bool { return lastAttempt(list[i]).Before(lastAttempt(list[j])) })
	}
	byAttempt(answered)
	byAttempt(never)
	if len(answered) > 0 && len(never) > 0 {
		answered, never = answered[:min(len(answered), domainPassRequests/2)], never[:min(len(never), domainPassRequests/2)]
	}
	due := slices.Concat(answered, never)
	byAttempt(due)
	due = due[:min(len(due), domainPassRequests)]
	ctx, cancel := context.WithTimeout(context.Background(), domainPassTime)
	defer cancel()
	for _, host := range due {
		if ctx.Err() != nil {
			break
		}
		if again, err := readDomainRows([]string{host}); err != nil || !domainDue(again[host], len(again) > 0, time.Now()) {
			continue
		}
		if err := fetchDomainDocument(ctx, host); err != nil {
			log.Debug("domain pass: request", "host", host, "error", err)
		}
	}
	return nil
}

// domainDue reports whether a host is due for a request: never asked, or its answer is older than 24 hours, and not within the quiet time after its last request with no answer.
func domainDue(row domainRow, found bool, now time.Time) bool {
	if !found {
		return true
	}
	quiet := domainQuietNever
	if row.identities.Valid {
		quiet = domainQuietAnswered
	}
	if row.triedAt.After(row.answeredAt) && now.Sub(row.triedAt) < quiet {
		return false
	}
	return !row.identities.Valid || now.Sub(row.answeredAt) > domainAnswerAge
}

// writeDomainResult writes the dns row of a pair only when its result differs from the row: attested writes a positive row; denied writes a negative row and makes negative each positive row of the email whose key matches the pair; unknown makes those positive rows negative, but CheckDomains keeps the rows of a host with no attempt.
func writeDomainResult(signerKey, email string, result int, now time.Time) error {
	at := now.UTC().Format(time.RFC3339)
	return cache.ExecLocked(func(db *sql.DB) error {
		if result == domainAttested {
			_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'dns', '', 1, ?)
				ON CONFLICT(key_fingerprint, email, source, forge_host) DO UPDATE SET verified = 1, resolved_at = excluded.resolved_at WHERE verified = 0`, signerKey, email, at)
			return err
		}
		if _, err := db.Exec(`UPDATE core_verified_bindings SET verified = 0, resolved_at = ?
			WHERE email = ? AND source = 'dns' AND verified = 1
			  AND (key_fingerprint = ?
			       OR (length(key_fingerprint) >= 16 AND ? LIKE '%' || key_fingerprint)
			       OR (length(?) >= 16 AND key_fingerprint LIKE '%' || ?))`, at, email, signerKey, signerKey, signerKey, signerKey); err != nil {
			return err
		}
		if result == domainDenied {
			_, err := db.Exec(`INSERT OR IGNORE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'dns', '', 0, ?)`, signerKey, email, at)
			return err
		}
		return nil
	})
}

// deleteOldDomainAnswers deletes the stored answer of each host whose last attempt is older than 30 days.
func deleteOldDomainAnswers(now time.Time) error {
	limit := now.Add(-domainHostKeep).UTC().Format(domainTimeLayout)
	return cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM core_domain_documents WHERE max(coalesce(answered_at, ''), coalesce(tried_at, '')) < ?`, limit)
		return err
	})
}
