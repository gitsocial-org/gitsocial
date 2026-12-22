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
		forged, err := forgeSignedCommits(db, repoURL, nil)
		if err != nil {
			return out, err
		}
		for hash, host := range forged {
			if _, ok := out[hash]; !ok {
				out[hash] = Attestation{Source: SourceForgeSigned, Host: host}
			}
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

// ForgeSignedCommits returns the forge host of each commit of the repository, by its hash of the cache, whose signer key or the key of its merge row equals the key of a forge_signed row; no hashes reads each commit of the repository.
func ForgeSignedCommits(repoURL protocol.RepoID, hashes []string) (map[string]string, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		return forgeSignedCommits(db, repoURL, hashes)
	})
}

// forgeHashListLimit is the longest list of hashes that the statement filters; a longer list reads each commit, which is faster and has no parameter limit.
const forgeHashListLimit = 500

// forgeSignedCommits is the one statement of ForgeSignedCommits, on an open database.
func forgeSignedCommits(db *sql.DB, repoURL protocol.RepoID, hashes []string) (map[string]string, error) {
	args := []any{repoURL}
	filter := ""
	if len(hashes) > 0 && len(hashes) <= forgeHashListLimit {
		params := make([]string, len(hashes))
		for i, h := range hashes {
			params[i] = fmt.Sprintf("?%d", i+2)
			args = append(args, h)
		}
		filter = ` AND hash IN (` + strings.Join(params, ",") + `)`
	}
	rows, err := db.Query(`SELECT k.hash, MIN(b.forge_host) FROM (
			SELECT hash, signer_key FROM core_commits WHERE repo_url = ?1`+filter+`
			UNION SELECT hash, signer_key FROM core_merge_signers WHERE repo_url = ?1`+filter+`) k
		JOIN core_verified_bindings b ON `+forgeSignedKey("b", "k.signer_key")+`
		GROUP BY k.hash`, args...)
	if err != nil {
		return nil, fmt.Errorf("query the commits that a forge signed: %w", err)
	}
	defer rows.Close()
	wanted := map[string]bool{}
	if len(hashes) > forgeHashListLimit {
		for _, h := range hashes {
			wanted[h] = true
		}
	}
	out := map[string]string{}
	for rows.Next() {
		var hash, host string
		if err := rows.Scan(&hash, &host); err != nil {
			return nil, fmt.Errorf("scan a commit that a forge signed: %w", err)
		}
		if len(wanted) == 0 || wanted[hash] {
			out[hash] = host
		}
	}
	return out, rows.Err()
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
