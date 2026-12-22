// verifier.go - Resolves (key, email) bindings against forge or DNS attestations
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

const (
	bindingPositiveTTL = 24 * time.Hour
	bindingNegativeTTL = 1 * time.Hour
	bindingFetchTime   = 12 * time.Second
	forgeBlockTTL      = 24 * time.Hour
	forgeNoAnswerTTL   = 1 * time.Hour
	waitingRetryTTL    = 24 * time.Hour
	forgeLookupTime    = 10 * time.Second
)

// Source labels the path that produced a verified binding.
type Source string

const (
	SourceForgeGPG Source = "forge_gpg"
	SourceForgeAPI Source = "forge_api"
	SourceDNS      Source = "dns"
	// SourceForgeSigned is the row of a key that a forge signs commits with: no email, the forge host, never a binding of a person.
	SourceForgeSigned Source = "forge_signed"
)

// Binding is a verified link between a signing key and an author email.
type Binding struct {
	KeyFingerprint string
	Email          string
	Source         Source
	ForgeHost      string
	ForgeAccount   string
	ResolvedAt     time.Time
	Verified       bool
}

// init registers the verified bindings schema.
func init() {
	cache.RegisterSchema("identity_bindings", bindingsSchema)
}

const bindingsSchema = `
CREATE TABLE IF NOT EXISTS core_verified_bindings (
    key_fingerprint TEXT NOT NULL,
    email TEXT NOT NULL,
    source TEXT NOT NULL,
    forge_host TEXT NOT NULL DEFAULT '',
    forge_account TEXT,
    verified INTEGER NOT NULL,
    resolved_at TEXT NOT NULL,
    PRIMARY KEY (key_fingerprint, email, source, forge_host)
);
CREATE INDEX IF NOT EXISTS idx_core_verified_bindings_email ON core_verified_bindings(email);
`

// inflight de-duplicates concurrent verification attempts for the same binding.
var inflight sync.Map

// dnsEnabled tells whether a pass asks the domain source and a dns row gives a badge; the settings load sets it, true by default.
var dnsEnabled atomic.Bool

// SetDNSVerificationEnabled sets the domain source policy from identity.dns_verification, whose default is true.
func SetDNSVerificationEnabled(enabled bool) { dnsEnabled.Store(enabled) }

// IsDNSVerificationEnabled returns the current DNS verification policy.
func IsDNSVerificationEnabled() bool { return dnsEnabled.Load() }

// dnsSourceFilter returns the SQL fragment and argument extension used to
// suppress DNS-source rows from binding lookups when DNS verification is
// disabled. Returns ("", nil) when no filter is needed.
func dnsSourceFilter() (string, []interface{}) {
	if dnsEnabled.Load() {
		return "", nil
	}
	return " AND source != ?", []interface{}{string(SourceDNS)}
}

// NormalizeSignerKey canonicalizes a key string: GPG hex IDs are uppercased,
// SSH "SHA256:<base64>" forms are preserved (base64 is case-sensitive).
func NormalizeSignerKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "SHA256:") {
		return s
	}
	return strings.ToUpper(s)
}

// forgeSignedCondition returns the SQL condition that the row of the alias in core_verified_bindings is a positive forge_signed row with no email; the empty email reads the rows by the email index.
func forgeSignedCondition(alias string) string {
	return alias + `.email = '' AND ` + alias + `.source = '` + string(SourceForgeSigned) + `' AND ` + alias + `.verified = 1`
}

// forgeSignedKey returns the SQL condition that the row of the alias is a forge_signed row whose key equals the key expression, which is not empty.
func forgeSignedKey(alias, key string) string {
	return forgeSignedCondition(alias) + ` AND ` + key + ` != '' AND ` + alias + `.key_fingerprint = ` + key
}

// forgeKeyMatch returns the SQL condition that the key expression names the key of a forge_signed row, the same key or an end of 16 characters or more of it, as matchesFingerprint compares two keys.
func forgeKeyMatch(key string) string {
	return `EXISTS (SELECT 1 FROM core_verified_bindings f WHERE ` + forgeSignedCondition("f") + `
		AND (` + key + ` = f.key_fingerprint
		     OR (length(f.key_fingerprint) >= 16 AND ` + key + ` LIKE '%' || f.key_fingerprint)
		     OR (length(` + key + `) >= 16 AND f.key_fingerprint LIKE '%' || ` + key + `)))`
}

// isForgeKey reports whether the signer key is a key that a forge signs commits with, by forgeKeyMatch; such a key makes no pair with an email.
func isForgeKey(signerKey string) bool {
	signerKey = NormalizeSignerKey(signerKey)
	if signerKey == "" {
		return false
	}
	found, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var found bool
		return found, db.QueryRow(`SELECT `+forgeKeyMatch("?1"), signerKey).Scan(&found)
	})
	if err != nil {
		log.Debug("read the forge_signed rows", "error", err)
	}
	return found
}

// ForgeSignedHost returns the forge host of a positive forge_signed row with no email whose key equals the signer key, and "" for none.
func ForgeSignedHost(signerKey string) (string, error) {
	signerKey = NormalizeSignerKey(signerKey)
	if signerKey == "" {
		return "", nil
	}
	host, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var host string
		return host, db.QueryRow(`SELECT MIN(b.forge_host) FROM core_verified_bindings b WHERE `+forgeSignedKey("b", "?1")+` HAVING COUNT(*) > 0`, signerKey).Scan(&host)
	})
	if errors.Is(err, cache.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the forge_signed row: %w", err)
	}
	return host, nil
}

// ForgeSignedStatement returns the statement of a commit that the forge of the host signed with its own key.
func ForgeSignedStatement(host string) string {
	return "Signed by " + host
}

// BindingStatement returns the statement of a verified binding: the email and the host that gave its key, the domain of the email for the domain source, else the forge host.
func BindingStatement(b *Binding) string {
	host := b.ForgeHost
	if b.Source == SourceDNS {
		host = domainHost(b.Email)
	}
	return "Signed by " + b.Email + " with a key from " + host
}

// IsVerified returns true when a positive verified binding exists in the cache
// for the given (signer key, email) pair. Empty inputs and a forge key return false.
func IsVerified(signerKey, email string) bool {
	signerKey = NormalizeSignerKey(signerKey)
	email = NormalizeEmail(email)
	if signerKey == "" || email == "" || isForgeKey(signerKey) {
		return false
	}
	dnsFilter, dnsArgs := dnsSourceFilter()
	found, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var verified int
		args := []interface{}{email, signerKey, signerKey, signerKey, signerKey}
		args = append(args, dnsArgs...)
		err := db.QueryRow(`
			SELECT verified FROM core_verified_bindings
			WHERE email = ? AND verified = 1
			  AND (key_fingerprint = ?
			       OR (length(key_fingerprint) >= 16 AND ? LIKE '%' || key_fingerprint)
			       OR (length(?) >= 16 AND key_fingerprint LIKE '%' || ?))`+dnsFilter+`
			LIMIT 1`, args...).Scan(&verified)
		if err != nil {
			return false, err
		}
		return verified == 1, nil
	})
	return err == nil && found
}

// FindUserSignerKey returns the signer_key of the most recent signed commit
// authored by the given email in the given repo whose key is no forge key, or "" if none. Used by the
// TUI Identity view to look up the user's own binding without guessing the
// fingerprint format from raw git config.
func FindUserSignerKey(repoURL protocol.RepoID, email string) string {
	if repoURL == "" || email == "" {
		return ""
	}
	email = NormalizeEmail(email)
	key, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var sk sql.NullString
		err := db.QueryRow(`
			SELECT c.signer_key FROM core_commits c
			WHERE c.repo_url = ? AND LOWER(c.author_email) = ?
			  AND c.signer_key IS NOT NULL AND c.signer_key != '' AND NOT `+forgeKeyMatch("c.signer_key")+`
			ORDER BY c.timestamp DESC LIMIT 1`, repoURL, email).Scan(&sk)
		if err != nil {
			return "", err
		}
		if !sk.Valid {
			return "", nil
		}
		return sk.String, nil
	})
	if err != nil {
		return ""
	}
	return key
}

// IsVerifiedCommit returns true when the commit's stored signer key is bound
// to the author email via a positive verified record, and is no forge key. The single SQL roundtrip
// is suitable for per-card render lookups.
func IsVerifiedCommit(commit protocol.CommitKey, email string) bool {
	if commit.RepoURL == "" || commit.Hash == "" || email == "" {
		return false
	}
	email = NormalizeEmail(email)
	dnsFilter, dnsArgs := dnsSourceFilter()
	// dnsSourceFilter returns "AND source != ?" but here we need to qualify the
	// column with the table alias `b` since core_commits is also in the join.
	dnsFilter = strings.Replace(dnsFilter, " AND source", " AND b.source", 1)
	found, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var n int
		args := []interface{}{email, commit.RepoURL, commit.Hash}
		// dnsArgs append after the WHERE positions; the filter applies inside the JOIN ON
		// so we need to inject before the WHERE. Restructure:
		query := `
			SELECT 1 FROM core_commits c
			JOIN core_verified_bindings b
			  ON b.email = ?
			 AND b.verified = 1
			 AND (c.signer_key = b.key_fingerprint
			      OR (length(b.key_fingerprint) >= 16 AND c.signer_key LIKE '%' || b.key_fingerprint)
			      OR (length(c.signer_key) >= 16 AND b.key_fingerprint LIKE '%' || c.signer_key))` + dnsFilter + `
			WHERE c.repo_url = ? AND c.hash = ? AND c.signer_key IS NOT NULL AND NOT ` + forgeKeyMatch("c.signer_key") + `
			LIMIT 1`
		// dnsArgs slot in between b.email and c.repo_url
		if len(dnsArgs) > 0 {
			args = append([]interface{}{email}, dnsArgs...)
			args = append(args, commit.RepoURL, commit.Hash)
		}
		err := db.QueryRow(query, args...).Scan(&n)
		if err != nil {
			return false, err
		}
		return n == 1, nil
	})
	return err == nil && found
}

// LookupBinding returns the best stored binding for display: a positive row of each age, forge_api before forge_gpg before dns, else the latest negative row younger than 1 hour, else nil; a forge key has none.
func LookupBinding(signerKey, email string) *Binding {
	signerKey = NormalizeSignerKey(signerKey)
	email = NormalizeEmail(email)
	if signerKey == "" || email == "" || isForgeKey(signerKey) {
		return nil
	}
	var rows []Binding
	for _, b := range loadBindings(email, signerKey) {
		if b.Verified || b.ResolvedAt.IsZero() || time.Since(b.ResolvedAt) <= bindingNegativeTTL {
			rows = append(rows, b)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	var best *Binding
	for i := range rows {
		r := &rows[i]
		if best == nil {
			best = r
			continue
		}
		if r.Verified && !best.Verified {
			best = r
			continue
		}
		if r.Verified == best.Verified {
			if r.Verified && sourceRank(r.Source) > sourceRank(best.Source) {
				best = r
			} else if !r.Verified && r.ResolvedAt.After(best.ResolvedAt) {
				best = r
			}
		}
	}
	return best
}

// lookupPerSource returns the cached binding for an exact (key, email, source, host)
// tuple if present and fresh, nil otherwise.
func lookupPerSource(signerKey, email string, src Source, host string) *Binding {
	rows := loadFreshBindings(email, signerKey)
	for i := range rows {
		r := &rows[i]
		if r.Source == src && r.ForgeHost == host {
			return r
		}
	}
	return nil
}

// knownForgeBinding returns a positive binding of a forge source of the pair with no age limit, so a known pair sends no request, and nil when there is none.
func knownForgeBinding(signerKey, email string) *Binding {
	signerKey, email = NormalizeSignerKey(signerKey), NormalizeEmail(email)
	if signerKey == "" || email == "" {
		return nil
	}
	rows := loadBindings(email, signerKey)
	for i := range rows {
		if rows[i].Verified && (rows[i].Source == SourceForgeAPI || rows[i].Source == SourceForgeGPG) {
			return &rows[i]
		}
	}
	return nil
}

// loadFreshBindings returns the binding rows of the pair that are younger than the time limit of their result.
func loadFreshBindings(email, signerKey string) []Binding {
	var out []Binding
	for _, b := range loadBindings(email, signerKey) {
		ttl := bindingPositiveTTL
		if !b.Verified {
			ttl = bindingNegativeTTL
		}
		if b.ResolvedAt.IsZero() || time.Since(b.ResolvedAt) <= ttl {
			out = append(out, b)
		}
	}
	return out
}

// loadBindings returns each binding row of the pair with no age limit; a key matches by an end of 16 characters or more, and a domain row only when the domain source is on.
func loadBindings(email, signerKey string) []Binding {
	dnsFilter, dnsArgs := dnsSourceFilter()
	args := make([]interface{}, 0, 5+len(dnsArgs))
	args = append(args, email, signerKey, signerKey, signerKey, signerKey)
	args = append(args, dnsArgs...)
	rows, err := cache.QueryLocked(func(db *sql.DB) ([]Binding, error) {
		r, err := db.Query(`
			SELECT key_fingerprint, email, source, forge_host, forge_account, verified, resolved_at
			FROM core_verified_bindings
			WHERE email = ?
			  AND (key_fingerprint = ?
			       OR (length(key_fingerprint) >= 16 AND ? LIKE '%' || key_fingerprint)
			       OR (length(?) >= 16 AND key_fingerprint LIKE '%' || ?))`+dnsFilter,
			args...)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []Binding
		for r.Next() {
			var fp, em, src, host string
			var account sql.NullString
			var verified int
			var resolvedAt string
			if err := r.Scan(&fp, &em, &src, &host, &account, &verified, &resolvedAt); err != nil {
				continue
			}
			t, _ := time.Parse(time.RFC3339, resolvedAt)
			b := Binding{
				KeyFingerprint: fp,
				Email:          em,
				Source:         Source(src),
				ForgeHost:      host,
				ResolvedAt:     t,
				Verified:       verified == 1,
			}
			if account.Valid {
				b.ForgeAccount = account.String
			}
			out = append(out, b)
		}
		return out, r.Err()
	})
	if err != nil {
		return nil
	}
	return rows
}

// VerifyBinding checks a pair against the forge sources of the repository for id verify, by the full hash of its commit, and gives the unverified binding with no request for another hash and for a forge key: the stored key blocks, then the commits API for the commit, also after a denial and a "no answer" row; a known positive forge row sends no request, and a repository with no forge adapter gets no row.
func VerifyBinding(signerKey, email string, repoURL protocol.RepoID, sha string) (*Binding, error) {
	signerKey = strings.TrimSpace(signerKey)
	email = NormalizeEmail(email)
	if signerKey == "" || email == "" {
		return nil, fmt.Errorf("signer key and email are required")
	}

	if isForgeKey(signerKey) {
		return &Binding{KeyFingerprint: NormalizeSignerKey(signerKey), Email: email, ResolvedAt: time.Now().UTC()}, nil
	}
	if known := knownForgeBinding(signerKey, email); known != nil {
		return known, nil
	}
	host := hostOf(repoURL)
	f, owner, repoName, err := forge.LookupForRepo(string(repoURL))
	// A hash that is not 40 hex characters, such as one of a SHA-256 repository, gets no forge request.
	fullHash := len(sha) == 40 && strings.Trim(strings.ToLower(sha), "0123456789abcdef") == ""
	if err != nil || f == nil || owner == "" || repoName == "" || !fullHash {
		return &Binding{KeyFingerprint: NormalizeSignerKey(signerKey), Email: email, ResolvedAt: time.Now().UTC()}, nil
	}

	flightKey := NormalizeSignerKey(signerKey) + "\x00" + email
	if _, loaded := inflight.LoadOrStore(flightKey, struct{}{}); loaded {
		time.Sleep(50 * time.Millisecond)
		if known := knownForgeBinding(signerKey, email); known != nil {
			return known, nil
		}
	}
	defer inflight.Delete(flightKey)

	var gpg *Binding
	if cached := lookupPerSource(signerKey, email, SourceForgeGPG, host); cached != nil {
		gpg = cached
	} else if gpg = tryForgeGPG(repoURL, signerKey, email); gpg == nil {
		gpg = &Binding{KeyFingerprint: NormalizeSignerKey(signerKey), Email: email, Source: SourceForgeGPG, ForgeHost: host, ResolvedAt: time.Now().UTC()}
		storeBinding(gpg)
	} else {
		storeBinding(gpg)
	}

	ctx, cancel := context.WithTimeout(context.Background(), bindingFetchTime)
	defer cancel()
	_, api := askForge(ctx, f, protocol.CommitKey{RepoURL: repoURL, Hash: sha}, signerKey, email)
	for _, b := range []*Binding{gpg, api} {
		if b != nil && b.Verified {
			return b, nil
		}
	}
	return &Binding{KeyFingerprint: NormalizeSignerKey(signerKey), Email: email, ResolvedAt: time.Now().UTC()}, nil
}

// hostOf extracts the lowercase host from a repo URL, returning "" on failure.
func hostOf(repoURL protocol.RepoID) string {
	if repoURL == "" {
		return ""
	}
	host, _, _, err := forge.ParseRepoURL(string(repoURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(host)
}

// tryForgeGPG binds the pair when a stored key block of the login of a noreply email holds the signer key; it sends no request.
func tryForgeGPG(repoURL protocol.RepoID, signerKey, email string) *Binding {
	host, login := hostOf(repoURL), noreplyLogin(email)
	if host == "" || login == "" {
		return nil
	}
	fingerprints, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT fingerprint FROM core_forge_keys WHERE forge_host = ? AND login = ? AND fingerprint != ''`, host, login)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var fp string
			if err := rows.Scan(&fp); err != nil {
				return nil, err
			}
			out = append(out, fp)
		}
		return out, rows.Err()
	})
	if err != nil {
		log.Debug("forge GPG keys", "host", host, "user", login, "error", err)
		return nil
	}
	signerNorm := NormalizeSignerKey(signerKey)
	for _, fp := range fingerprints {
		if matchesFingerprint(signerNorm, fp) {
			return &Binding{
				KeyFingerprint: signerNorm,
				Email:          email,
				Source:         SourceForgeGPG,
				ForgeHost:      host,
				ForgeAccount:   login,
				ResolvedAt:     time.Now().UTC(),
				Verified:       true,
			}
		}
	}
	return nil
}

// answerBinds reports whether a commits API answer binds the author email of the commit: verified, a committer that is the author, and an author of the answer that is empty or the author.
func answerBinds(cv *forge.CommitVerification, email string) bool {
	return cv.Verified && resolve.SamePerson(cv.CommitterEmail, email) && (cv.AuthorEmail == "" || resolve.SamePerson(cv.AuthorEmail, email))
}

// minFingerprintSuffix is the shortest key-identifier suffix accepted as a
// match (a GPG long key ID, 16 hex chars / 64 bits). Anything shorter is too
// collision-prone to attest identity.
const minFingerprintSuffix = 16

// matchesFingerprint reports whether two key identifiers name the same key:
// exact match, or one is a long-key-ID-or-longer suffix of the other.
func matchesFingerprint(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if len(b) >= minFingerprintSuffix && strings.HasSuffix(a, b) {
		return true
	}
	if len(a) >= minFingerprintSuffix && strings.HasSuffix(b, a) {
		return true
	}
	return false
}

// sshKeyMatches compares an SSH public key (algorithm + base64) against a
// commit signer key (typically "SHA256:<base64>"). Falls back to GPG suffix
// match when the DNS document declares a "gpg:<fingerprint>" key.
func sshKeyMatches(declaredKey, signerKey string) bool {
	if declaredKey == "" || signerKey == "" {
		return false
	}
	if strings.HasPrefix(declaredKey, "gpg:") {
		fp := strings.ToUpper(strings.TrimPrefix(declaredKey, "gpg:"))
		return matchesFingerprint(NormalizeSignerKey(signerKey), fp)
	}
	parts := strings.Fields(declaredKey)
	if len(parts) < 2 {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	digest := sha256.Sum256(raw)
	expected := "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(digest[:]), "=")
	return signerKey == expected
}

// storeBinding writes a binding to the cache.
func storeBinding(b *Binding) {
	verified := 0
	if b.Verified {
		verified = 1
	}
	_ = cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(
			`INSERT OR REPLACE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, forge_account, verified, resolved_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			b.KeyFingerprint, b.Email, string(b.Source),
			b.ForgeHost, nullableString(b.ForgeAccount),
			verified, b.ResolvedAt.UTC().Format(time.RFC3339),
		)
		return err
	})
}

// nullableString returns nil for an empty string, for a nullable column.
func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// noreplyLogin returns the login of a GitHub noreply email, login@ or <digits>+login@users.noreply.github.com, in lower case, and "" for each other email; a login has 1 to 39 ASCII letters, digits and hyphens.
func noreplyLogin(email string) string {
	login, ok := strings.CutSuffix(resolve.PersonKey(email), "@users.noreply.github.com")
	if id, rest, found := strings.Cut(login, "+"); found {
		if id == "" || strings.Trim(id, "0123456789") != "" {
			return ""
		}
		login = rest
	}
	if !ok || len(login) == 0 || len(login) > 39 || strings.Trim(login, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
		return ""
	}
	return login
}
