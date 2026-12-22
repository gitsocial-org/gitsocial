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

// Attestation is the fact of one commit: the email, the source and the forge host of its best positive binding, Denied for a negative domain row with no positive one, or ForgeKey for a key of a forge with no other fact; the source forge_signed has the forge host and no email.
type Attestation struct {
	Email    string
	Source   Source
	Host     string
	Denied   bool
	ForgeKey bool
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

// Attestations returns the fact of each commit of the repository with a signer key, by its hash of the cache: attested when a positive binding of a key that is no forge key (IsVerifiedCommit) names its git author email, else denied by a negative dns row of the pair with the domain source on, else forge_signed when its key, or the key of its merge row, equals the key of a forge_signed row, else ForgeKey when its key names the key of a forge_signed row (forgeKeyMatch); no entry for each other commit.
func Attestations(repoURL protocol.RepoID) (map[string]Attestation, error) {
	dnsFilter, dnsArgs := dnsSourceFilter()
	dnsFilter = strings.Replace(dnsFilter, " AND source", " AND b.source", 1)
	query := `WITH pairs AS MATERIALIZED (SELECT k.signer_key AS signer_key, b.email, b.source, b.forge_host, b.verified
		  FROM (SELECT DISTINCT cc.signer_key FROM core_commits cc WHERE cc.repo_url = ?1 AND cc.signer_key IS NOT NULL AND cc.signer_key != '' AND NOT ` + forgeKeyMatch("cc.signer_key") + `) k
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
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if err := forgeSignedFacts(db, repoURL, out); err != nil {
			return out, err
		}
		return out, forgeKeyFacts(db, repoURL, out)
	})
}

// forgeKeyFacts adds the ForgeKey fact to each commit of the repository with no fact whose signer key names the key of a forge_signed row.
func forgeKeyFacts(db *sql.DB, repoURL protocol.RepoID, out map[string]Attestation) error {
	rows, err := db.Query(`SELECT DISTINCT c.hash FROM core_commits c
		WHERE c.repo_url = ? AND c.signer_key IS NOT NULL AND c.signer_key != '' AND `+forgeKeyMatch("c.signer_key"), repoURL)
	if err != nil {
		return fmt.Errorf("query the commits of a forge key: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return fmt.Errorf("scan a commit of a forge key: %w", err)
		}
		if _, ok := out[hash]; !ok {
			out[hash] = Attestation{ForgeKey: true}
		}
	}
	return rows.Err()
}

// forgeSignedFacts adds the forge_signed fact of the forge host to each commit and merge commit of the repository with no fact whose signer key equals the key of a forge_signed row.
func forgeSignedFacts(db *sql.DB, repoURL protocol.RepoID, out map[string]Attestation) error {
	rows, err := db.Query(`SELECT k.hash, MIN(b.forge_host) FROM (
			SELECT hash, signer_key FROM core_commits WHERE repo_url = ?1
			UNION SELECT hash, signer_key FROM core_merge_signers WHERE repo_url = ?1) k
		JOIN core_verified_bindings b ON b.source = ?2 AND b.verified = 1 AND b.key_fingerprint = k.signer_key
		GROUP BY k.hash`, repoURL, string(SourceForgeSigned))
	if err != nil {
		return fmt.Errorf("query the forge_signed facts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var hash, host string
		if err := rows.Scan(&hash, &host); err != nil {
			return fmt.Errorf("scan a forge_signed fact: %w", err)
		}
		if _, ok := out[hash]; !ok {
			out[hash] = Attestation{Source: SourceForgeSigned, Host: host}
		}
	}
	return rows.Err()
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
