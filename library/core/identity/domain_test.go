// domain_test.go - Tests of the request of the domain file, the host of an email and the result of a pair from the stored answers
package identity

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// testSSHKey returns a declared SSH key of the seed and the signer key that git gives for it.
func testSSHKey(seed string) (string, string) {
	blob := []byte("test-ssh-key-" + seed)
	digest := sha256.Sum256(blob)
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob), "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(digest[:]), "=")
}

// TestFetchDomainDocument_redirect: a redirect to another host, to http or to another port is "none" with no request to the target; a redirect to the same host is followed at most 3 times, and the fourth is "no answer".
func TestFetchDomainDocument_redirect(t *testing.T) {
	for _, tt := range []struct {
		name, location string
		wantIdentities string
		wantAnswered   bool
		wantRequests   int32
	}{
		{"another host", "https://other.example.test/.well-known/gitmsg-id.json", "", true, 1},
		{"http", "http://example.test/.well-known/gitmsg-id.json", "", true, 1},
		{"another port", "https://example.test:8443/.well-known/gitmsg-id.json", "", true, 1},
		{"the same host 4 times", "https://example.test/again", "<nil>", false, 4},
		{"the same host 2 times", "https://example.test/twice", `{"alice":{"key":"ABCDEF1234567890","repo":"https://example.test/alice/alice"}}`, true, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			var requests, others atomic.Int32
			withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "example.test" {
					others.Add(1)
				}
				if n := requests.Add(1); tt.name == "the same host 2 times" && n == 3 {
					_, _ = w.Write([]byte(wellKnownJSON))
					return
				}
				http.Redirect(w, r, tt.location, http.StatusFound)
			})
			_ = fetchDomainDocument(t.Context(), "example.test") // the row is the result
			identities, answered, _, _ := storedDomain(t, "example.test")
			if identities != tt.wantIdentities || answered != tt.wantAnswered || requests.Load() != tt.wantRequests || others.Load() != 0 {
				t.Errorf("row = %q, answered %v, with %d requests and %d to another host, want %q, %v, %d and none", identities, answered, requests.Load(), others.Load(), tt.wantIdentities, tt.wantAnswered, tt.wantRequests)
			}
		})
	}
}

// TestFetchDomainDocument_userAgent: the request has the user agent gitsocial and no header with a detail of the reader.
func TestFetchDomainDocument_userAgent(t *testing.T) {
	setupTestCache(t)
	var agent string
	var headers http.Header
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		agent, headers = r.UserAgent(), r.Header.Clone()
		_, _ = w.Write([]byte(wellKnownJSON))
	})
	if err := fetchDomainDocument(t.Context(), "example.test"); err != nil {
		t.Fatalf("fetchDomainDocument() error = %v", err)
	}
	if agent != "gitsocial" {
		t.Errorf("user agent = %q, want gitsocial", agent)
	}
	for name := range headers {
		if name != "User-Agent" && name != "Accept-Encoding" {
			t.Errorf("header %s = %q, want no header but the user agent", name, headers.Get(name))
		}
	}
}

// TestDomainClient_refusesInATest: with no client set, a test process sends no domain request and stores no row.
func TestDomainClient_refusesInATest(t *testing.T) {
	setupTestCache(t)
	restore := SetDomainClient(nil)
	t.Cleanup(restore)
	if err := fetchDomainDocument(t.Context(), "example.test"); err == nil {
		t.Error("fetchDomainDocument() with no client = nil, want the refusal")
	}
	if _, err := ResolveIdentity("alice@example.test"); err == nil {
		t.Error("ResolveIdentity() with no client = nil, want the refusal")
	}
	if _, _, _, ok := storedDomain(t, "example.test"); ok {
		t.Error("a refused request stored a row")
	}
}

// TestDomainResult_entryName: an entry matches when the person key of its name is the local part of the email; two names that differ only in case match nothing.
func TestDomainResult_entryName(t *testing.T) {
	declared, signer := testSSHKey("entry")
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{"a name in another case", `{"identities":{"Alice":{"key":"` + declared + `"}}}`, domainAttested},
		{"two names in two cases", `{"identities":{"alice":{"key":"` + declared + `"},"ALICE":{"key":"` + declared + `"}}}`, domainDenied},
		{"another name", `{"identities":{"bob":{"key":"` + declared + `"}}}`, domainDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupTestCache(t)
			withDomainServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tt.body)) })
			if err := fetchDomainDocument(t.Context(), "example.test"); err != nil {
				t.Fatalf("fetchDomainDocument() error = %v", err)
			}
			if got := domainResult(signer, "ALICE@example.test"); got != tt.want {
				t.Errorf("domainResult() = %d, want %d", got, tt.want)
			}
		})
	}
}

// noHostEmails are emails whose text after the @ is no DNS name.
var noHostEmails = []string{
	"alice@example.test:8443", "alice@example.test/path", "alice@example.test?x=1", "a@x@example.test", "alice@127.0.0.1", "alice@[::1]",
	"alice@localhost", "alice@example.test.", "alice@" + strings.Repeat("a", 64) + ".test", "alice@-example.test", "alice@example-.test", "alice@exa_mple.test",
}

// TestDomainHost_noRequest: an email with no host sends no request through ResolveIdentity and the pass, and the pass makes its positive row negative; a DNS name of an email is its host in lower case.
func TestDomainHost_noRequest(t *testing.T) {
	var mu sync.Mutex
	var requested []string
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.Host)
		mu.Unlock()
		_, _ = w.Write([]byte(wellKnownJSON))
	})
	for _, email := range noHostEmails {
		if host := domainHost(email); host != "" {
			t.Errorf("domainHost(%q) = %q, want none", email, host)
		}
		if _, err := ResolveIdentity(email); err == nil {
			t.Errorf("ResolveIdentity(%q) = nil error, want an error", email)
		}
	}
	repoURL := domainRepo(t)
	_, signer := testSSHKey("no host")
	for _, email := range noHostEmails {
		insertPair(t, repoURL, signer, email)
		positiveDNSRow(t, signer, NormalizeEmail(email))
	}
	CheckDomains(repoURL)
	for _, email := range noHostEmails {
		if _, positive, _ := dnsRow(t, signer, NormalizeEmail(email)); positive {
			t.Errorf("the positive row of %q stays after the pass", email)
		}
	}
	if len(requested) != 0 {
		t.Errorf("requests = %v, want none", requested)
	}
	for email, want := range map[string]string{"Alice@Mail.Example.TEST": "mail.example.test", "a@" + strings.Repeat("a", 63) + ".x-1.test": strings.Repeat("a", 63) + ".x-1.test"} {
		if got := domainHost(email); got != want {
			t.Errorf("domainHost(%q) = %q, want %q", email, got, want)
		}
	}
}
