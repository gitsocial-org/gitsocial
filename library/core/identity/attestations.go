// attestations.go - The fact of each signed commit of a repository: the binding of its key to its git author email, or a denial of the domain source
package identity

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// Attestation is the fact of one commit: the email, the source and the forge host of its best positive binding, or Denied for a negative domain row with no positive one.
type Attestation struct {
	Email  string
	Source Source
	Host   string
	Denied bool
}

// sourceRank orders the sources of a positive binding: forge_api, then forge_gpg, then dns.
func sourceRank(s Source) int {
	switch s {
	case SourceForgeAPI:
		return 3
	case SourceForgeGPG:
		return 2
	case SourceDNS:
		return 1
	}
	return 0
}

// Attestations returns the fact of each commit of the repository with a signer key, by its hash of the cache, in one statement: attested when a positive binding of the key (IsVerifiedCommit) names its git author email, else denied by a negative dns row of the pair with the domain source on; no entry for each other commit.
func Attestations(repoURL protocol.RepoID) (map[string]Attestation, error) {
	dnsFilter, dnsArgs := dnsSourceFilter()
	dnsFilter = strings.Replace(dnsFilter, " AND source", " AND b.source", 1)
	query := `WITH pairs AS MATERIALIZED (SELECT k.signer_key AS signer_key, b.email, b.source, b.forge_host, b.verified
		  FROM (SELECT DISTINCT signer_key FROM core_commits WHERE repo_url = ?1 AND signer_key IS NOT NULL AND signer_key != '') k
		  JOIN core_verified_bindings b
		    ON k.signer_key = b.key_fingerprint
		    OR (length(b.key_fingerprint) >= 16 AND k.signer_key LIKE '%' || b.key_fingerprint)
		    OR (length(k.signer_key) >= 16 AND b.key_fingerprint LIKE '%' || k.signer_key)
		  WHERE 1 = 1` + dnsFilter + `)
		SELECT c.hash, c.author_email, p.email, p.source, p.forge_host, p.verified
		FROM core_commits c JOIN pairs p ON p.signer_key = c.signer_key WHERE c.repo_url = ?1`
	args := append([]any{repoURL}, dnsArgs...)
	return cache.QueryLocked(func(db *sql.DB) (map[string]Attestation, error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("query the attestations of commits: %w", err)
		}
		defer rows.Close()
		out := map[string]Attestation{}
		for rows.Next() {
			var hash, authorEmail, email, source, host string
			var verified int
			if err := rows.Scan(&hash, &authorEmail, &email, &source, &host, &verified); err != nil {
				return nil, fmt.Errorf("scan an attestation: %w", err)
			}
			if !resolve.SamePerson(email, authorEmail) {
				continue
			}
			if fact := betterAttestation(out[hash], verified == 1, Attestation{Email: email, Source: Source(source), Host: host}); fact != (Attestation{}) {
				out[hash] = fact
			}
		}
		return out, rows.Err()
	})
}

// betterAttestation folds one binding row of a commit into its fact: a positive row over a denial, the higher source rank, then the lower host; a negative row denies only for the domain source.
func betterAttestation(current Attestation, positive bool, row Attestation) Attestation {
	if !positive {
		if row.Source == SourceDNS && current.Email == "" {
			return Attestation{Denied: true}
		}
		return current
	}
	if current.Email == "" || sourceRank(row.Source) > sourceRank(current.Source) || (row.Source == current.Source && row.Host < current.Host) {
		return row
	}
	return current
}
