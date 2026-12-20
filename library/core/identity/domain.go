// domain.go - The domain source: one stored answer for each host of the domain file, and the result of a pair from the stored answers
package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

const (
	domainRequestTime   = 3 * time.Second
	domainBodyLimit     = 64 << 10
	domainRedirects     = 3
	domainAnswerAge     = 24 * time.Hour                        // an answer of this age makes the host due for a request
	domainAnswerUse     = 7 * 24 * time.Hour                    // a result uses a stored answer until this age
	domainQuietAnswered = 1 * time.Hour                         // no request after "no answer" for a host with a stored answer
	domainQuietNever    = 24 * time.Hour                        // no request after "no answer" for a host that never answered
	domainTimeLayout    = "2006-01-02T15:04:05.000000000Z07:00" // a fixed width, so the text of two times compares as the times
)

// The results of a pair from the stored answers.
const (
	domainUnknown = iota
	domainAttested
	domainDenied
)

// errDomainRedirect is a redirect that is not to the host with https and the default port.
var errDomainRedirect = errors.New("a redirect to another host")

// errDomainRefused is the refusal of the client of a test process with no client set: no request was sent.
var errDomainRefused = errors.New("a test sends no domain request with no client: call identity.SetDomainClient")

// domainClient is the HTTP client of the domain source that SetDomainClient sets.
var domainClient atomic.Pointer[http.Client]

// init registers the schema of the stored answers of the domain source and deletes the table of the older resolve.
func init() {
	cache.RegisterSchema("identity_domain", domainSchema)
}

const domainSchema = `
DROP TABLE IF EXISTS core_identity_dns;
CREATE TABLE IF NOT EXISTS core_domain_documents (
    host TEXT NOT NULL PRIMARY KEY,
    identities TEXT,
    answered_at TEXT,
    tried_at TEXT
);
`

// SetDomainClient sets the HTTP client of the domain source and returns the function that sets the client before it; a test process with no client sends no domain request.
func SetDomainClient(c *http.Client) func() {
	prev := domainClient.Swap(c)
	return func() { domainClient.Store(prev) }
}

// domainHTTPClient returns the client that SetDomainClient set, else the default client outside a test.
func domainHTTPClient() (*http.Client, error) {
	if c := domainClient.Load(); c != nil {
		return c, nil
	}
	if testing.Testing() {
		return nil, errDomainRefused
	}
	return http.DefaultClient, nil
}

// domainHost returns the host of the domain file of an email: the text after the one @ of its person key when it is a DNS name, else "".
func domainHost(email string) string {
	key := resolve.PersonKey(email)
	if strings.Count(key, "@") != 1 {
		return ""
	}
	_, host, _ := strings.Cut(key, "@")
	if !isDNSName(host) {
		return ""
	}
	return host
}

// domainFileAddress returns the address of the domain file of a host, the one form of each request and of the address that id entry prints.
func domainFileAddress(host string) string {
	return "https://" + host + "/.well-known/gitmsg-id.json"
}

// localPart returns the text before the @ of the person key of an email.
func localPart(email string) string {
	local, _, _ := strings.Cut(resolve.PersonKey(email), "@")
	return local
}

// isDNSName reports whether a host has at most 253 characters and two labels or more of 1 to 63 ASCII letters, digits and hyphens with no hyphen at an end, and a last label that is not all digits.
func isDNSName(host string) bool {
	labels := strings.Split(host, ".")
	if len(host) > 253 || len(labels) < 2 || strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			return false
		}
	}
	return true
}

// fetchDomainDocument sends the one request for the domain file of the host and stores its answer: the identities of a document, "" for no document, or the time of a request with no answer. A second call for a host in flight waits for the first and sends nothing. It returns the reason of an answer that is no document.
func fetchDomainDocument(ctx context.Context, host string) error {
	done := make(chan struct{})
	if other, loaded := inflight.LoadOrStore(host, done); loaded {
		select {
		case <-other.(chan struct{}):
		case <-ctx.Done():
		}
		return nil
	}
	defer func() {
		inflight.Delete(host)
		close(done)
	}()
	client, err := domainHTTPClient()
	if err != nil {
		return err
	}
	document, answered, reason := requestDomainDocument(ctx, client, host, domainFileAddress(host))
	now := time.Now().UTC().Format(domainTimeLayout)
	err = cache.ExecLocked(func(db *sql.DB) error {
		if !answered {
			_, err := db.Exec(`INSERT INTO core_domain_documents (host, tried_at) VALUES (?, ?)
				ON CONFLICT(host) DO UPDATE SET tried_at = excluded.tried_at`, host, now)
			return err
		}
		_, err := db.Exec(`INSERT INTO core_domain_documents (host, identities, answered_at) VALUES (?, ?, ?)
			ON CONFLICT(host) DO UPDATE SET identities = excluded.identities, answered_at = excluded.answered_at`, host, document, now)
		return err
	})
	if err != nil {
		return fmt.Errorf("store the answer of %s: %w", host, err)
	}
	return reason
}

// requestDomainDocument sends the request of the location and returns the identities of a document, whether the host answered, and the reason of an answer that is no document.
func requestDomainDocument(ctx context.Context, client *http.Client, host, location string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, domainRequestTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", false, fmt.Errorf("fetch %s: %w", location, err)
	}
	req.Header.Set("User-Agent", "gitsocial")
	sameHost := *client
	sameHost.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" || strings.ToLower(next.URL.Hostname()) != host || (next.URL.Port() != "" && next.URL.Port() != "443") {
			return errDomainRedirect
		}
		if len(via) > domainRedirects {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := sameHost.Do(req)
	if errors.Is(err, errDomainRedirect) {
		return "", true, fmt.Errorf("fetch %s: %w", location, errDomainRedirect)
	}
	if err != nil {
		return "", false, fmt.Errorf("fetch %s: %w", location, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return "", true, fmt.Errorf("fetch %s: HTTP %d", location, resp.StatusCode)
	default:
		return "", false, fmt.Errorf("fetch %s: HTTP %d", location, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, domainBodyLimit+1))
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", location, err)
	}
	if len(body) > domainBodyLimit {
		return "", true, fmt.Errorf("parse %s: a body over %d bytes", location, domainBodyLimit)
	}
	var doc struct {
		Entries map[string]json.RawMessage `json:"identities"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", true, fmt.Errorf("parse %s: %w", location, err)
	}
	if doc.Entries == nil {
		return "", true, fmt.Errorf("parse %s: no identities object", location)
	}
	entries, err := json.Marshal(doc.Entries)
	if err != nil {
		return "", true, fmt.Errorf("parse %s: %w", location, err)
	}
	return string(entries), true, nil
}

// domainRow is the stored answer of a host: the identities of its last answer, not valid when it never answered, and the times of its last answer and of its last request with no answer.
type domainRow struct {
	identities          sql.NullString
	answeredAt, triedAt time.Time
}

// readDomainRows returns the stored row of each host that has one.
func readDomainRows(hosts []string) (map[string]domainRow, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]domainRow, error) {
		out := make(map[string]domainRow, len(hosts))
		for _, host := range hosts {
			if host == "" {
				continue
			}
			var row domainRow
			var answeredAt, triedAt sql.NullString
			err := db.QueryRow(`SELECT identities, answered_at, tried_at FROM core_domain_documents WHERE host = ?`, host).Scan(&row.identities, &answeredAt, &triedAt)
			if errors.Is(err, cache.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read the answer of %s: %w", host, err)
			}
			row.answeredAt, _ = time.Parse(time.RFC3339Nano, answeredAt.String) // NULL gives the zero time
			row.triedAt, _ = time.Parse(time.RFC3339Nano, triedAt.String)
			out[host] = row
		}
		return out, nil
	})
}

// freshAnswer returns the stored answer of a host that is younger than domainAnswerUse: the identities, or "" for no document; false when it has none.
func freshAnswer(row domainRow, now time.Time) (string, bool) {
	if !row.identities.Valid || now.Sub(row.answeredAt) > domainAnswerUse {
		return "", false
	}
	return row.identities.String, true
}

// domainResult gives the result of a pair from the stored answers of the host of its email and of the parent of a mail subdomain, with no request.
func domainResult(signerKey, email string) int {
	host := domainHost(email)
	rows, err := readDomainRows([]string{host, mailParentDomain(host)})
	if err != nil {
		return domainUnknown
	}
	return resultOfRows(rows, host, localPart(email), signerKey, time.Now())
}

// resultOfRows gives the result of the pair of the local part and the signer key at the host from the stored rows: denied with no host, and the parent of a mail subdomain decides only when the host has no document.
func resultOfRows(rows map[string]domainRow, host, local, signerKey string, now time.Time) int {
	if host == "" {
		return domainDenied
	}
	identities, ok := decidingAnswer(rows, host, now)
	if !ok {
		return domainUnknown
	}
	entry, found := documentEntry(identities, local)
	if found && sshKeyMatches(entry.Key, signerKey) {
		return domainAttested
	}
	return domainDenied
}

// decidingAnswer returns the fresh answer that decides for the host: its own, or that of its parent when the host has no document and is a mail subdomain; false when either answer that decides is not fresh.
func decidingAnswer(rows map[string]domainRow, host string, now time.Time) (string, bool) {
	identities, ok := freshAnswer(rows[host], now)
	parent := mailParentDomain(host)
	if !ok || identities != "" || parent == "" {
		return identities, ok
	}
	return freshAnswer(rows[parent], now)
}

// documentEntry returns the one entry of the stored identities whose name has the local part as its person key; two names that differ only in case give none.
func documentEntry(document, local string) (DNSIdentity, bool) {
	var entries map[string]json.RawMessage
	if document == "" || json.Unmarshal([]byte(document), &entries) != nil {
		return DNSIdentity{}, false
	}
	var match json.RawMessage
	count := 0
	for name, raw := range entries {
		if resolve.PersonKey(name) == local {
			match, count = raw, count+1
		}
	}
	var entry DNSIdentity
	if count != 1 || json.Unmarshal(match, &entry) != nil {
		return DNSIdentity{}, false
	}
	return entry, true
}
