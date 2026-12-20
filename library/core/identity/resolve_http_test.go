// resolve_http_test.go - Tests of the resolve of an email against a local TLS server of the domain file
package identity

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
)

// withDomainServer sets a client of the domain source that sends the request of each host to a TLS test server with the handler, and restores the client after the test.
func withDomainServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.InsecureSkipVerify = true // the certificate of the test server names no host of example.test
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	restore := SetDomainClient(&http.Client{Transport: transport})
	t.Cleanup(func() {
		restore()
		srv.Close()
	})
}

// wellKnownJSON is a document with one identity.
const wellKnownJSON = `{"identities":{"alice":{"key":"ABCDEF1234567890","repo":"https://example.test/alice/alice"}}}`

// storedDomain returns the stored identities of a host, NULL as "<nil>", whether it has a time of an answer and of a request with no answer, and whether the host has a row.
func storedDomain(t *testing.T, host string) (string, bool, bool, bool) {
	t.Helper()
	var identities, answeredAt, triedAt sql.NullString
	_, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		return 0, db.QueryRow(`SELECT identities, answered_at, tried_at FROM core_domain_documents WHERE host = ?`, host).Scan(&identities, &answeredAt, &triedAt)
	})
	if err == cache.ErrNotFound {
		return "", false, false, false
	}
	if err != nil {
		t.Fatalf("read the row of %s: %v", host, err)
	}
	if !identities.Valid {
		identities.String = "<nil>"
	}
	return identities.String, answeredAt.Valid, triedAt.Valid, true
}

// TestResolveIdentity_success: a resolve gives the entry of the document, and each resolve sends a request, also with the setting off.
func TestResolveIdentity_success(t *testing.T) {
	setupTestCache(t)
	var requests atomic.Int32
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/.well-known/gitmsg-id.json" || r.Host != "example.test" {
			t.Errorf("request = %s%s, want example.test/.well-known/gitmsg-id.json", r.Host, r.URL.Path)
		}
		_, _ = w.Write([]byte(wellKnownJSON))
	})
	for i := 0; i < 2; i++ {
		got, err := ResolveIdentity("Alice@Example.test")
		if err != nil {
			t.Fatalf("ResolveIdentity() error = %v", err)
		}
		if got.Key != "ABCDEF1234567890" || got.Email != "alice@example.test" || got.Repo != "https://example.test/alice/alice" || !got.Resolved {
			t.Errorf("ResolveIdentity() = %+v, want the entry of alice", got)
		}
	}
	if requests.Load() != 2 {
		t.Errorf("server requests = %d, want 2", requests.Load())
	}
}

// TestResolveIdentity_asksAgainWithAStoredAnswer: a resolve sends a request also when the stored answer of the host is younger than 24 hours, and gives the new answer.
func TestResolveIdentity_asksAgainWithAStoredAnswer(t *testing.T) {
	setupTestCache(t)
	var requests atomic.Int32
	withDomainServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(wellKnownJSON))
	})
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_domain_documents (host, identities, answered_at) VALUES (?, ?, ?)`,
			"example.test", `{"alice":{"key":"STALEKEY"}}`, time.Now().UTC().Format(time.RFC3339Nano))
		return err
	}); err != nil {
		t.Fatalf("store an answer: %v", err)
	}
	got, err := ResolveIdentity("alice@example.test")
	if err != nil || got.Key != "ABCDEF1234567890" {
		t.Errorf("ResolveIdentity() = %+v, %v, want the key of the new answer", got, err)
	}
	if requests.Load() != 1 {
		t.Errorf("server requests = %d, want 1", requests.Load())
	}
}

// TestResolveIdentity_mailSubdomainFallback: a mail subdomain with no document gives the entry of the document of its parent.
func TestResolveIdentity_mailSubdomainFallback(t *testing.T) {
	setupTestCache(t)
	var hosts []string
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.Host)
		if r.Host != "example.test" {
			http.Error(w, "not here", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(wellKnownJSON))
	})
	got, err := ResolveIdentity("alice@mail.example.test")
	if err != nil {
		t.Fatalf("ResolveIdentity() error = %v", err)
	}
	if got.Key != "ABCDEF1234567890" {
		t.Errorf("Key = %q, want the key of the parent", got.Key)
	}
	if len(hosts) != 2 || hosts[0] != "mail.example.test" || hosts[1] != "example.test" {
		t.Errorf("hosts = %v, want [mail.example.test example.test]", hosts)
	}
}

func TestResolveIdentity_errors(t *testing.T) {
	tests := []struct {
		name    string
		email   string
		status  int
		body    string
		wantErr string
	}{
		{name: "http error", email: "alice@example.test", status: http.StatusNotFound, body: "nope", wantErr: "HTTP 404"},
		{name: "malformed json", email: "alice@example.test", status: http.StatusOK, body: "{not json", wantErr: "parse"},
		{name: "identity absent", email: "bob@example.test", status: http.StatusOK, body: wellKnownJSON, wantErr: `no identity for "bob"`},
		{name: "identity without key", email: "carol@example.test", status: http.StatusOK, body: `{"identities":{"carol":{"repo":"x"}}}`, wantErr: "has no key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			withDomainServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			})
			got, err := ResolveIdentity(tt.email)
			if err == nil {
				t.Fatalf("ResolveIdentity() = %+v, want an error", got)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestResolveIdentity_invalidEmail(t *testing.T) {
	setupTestCache(t)
	for _, email := range []string{"", "not-an-email", "@example.test", "alice@"} {
		if _, err := ResolveIdentity(email); err == nil {
			t.Errorf("ResolveIdentity(%q) should error", email)
		}
	}
}

// TestResolveIdentity_storesTheAnswer: a resolve stores the identities of a document, an empty text for status 404, and the time of the request alone for status 500, each with the setting off.
func TestResolveIdentity_storesTheAnswer(t *testing.T) {
	setupTestCache(t)
	prev := IsDNSVerificationEnabled()
	SetDNSVerificationEnabled(false)
	t.Cleanup(func() { SetDNSVerificationEnabled(prev) })
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "doc.example.test":
			_, _ = w.Write([]byte(wellKnownJSON))
		case "none.example.test":
			http.NotFound(w, r)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	for _, tt := range []struct {
		host, identities string
		answered, tried  bool
	}{
		{"doc.example.test", `{"alice":{"key":"ABCDEF1234567890","repo":"https://example.test/alice/alice"}}`, true, false},
		{"none.example.test", "", true, false},
		{"down.example.test", "<nil>", false, true},
	} {
		_, _ = ResolveIdentity("alice@" + tt.host) // the row is the result
		identities, answered, tried, ok := storedDomain(t, tt.host)
		if !ok || identities != tt.identities || answered != tt.answered || tried != tt.tried {
			t.Errorf("row of %s = %q, answered %v, tried %v, found %v, want %q, %v, %v", tt.host, identities, answered, tried, ok, tt.identities, tt.answered, tt.tried)
		}
	}
}
