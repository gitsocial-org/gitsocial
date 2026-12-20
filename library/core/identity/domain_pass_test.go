// domain_pass_test.go - Tests of the domain pass of a repository: the hosts that it asks, the rows that it writes, and its limits
package identity

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// hostServer answers the request of each host with its handler, status 404 for a host with none, and records the hosts in the order of their requests.
type hostServer struct {
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	hosts    []string
}

// newHostServer sets a domain server whose answers the test sets for each host.
func newHostServer(t *testing.T) *hostServer {
	t.Helper()
	s := &hostServer{handlers: map[string]http.HandlerFunc{}}
	withDomainServer(t, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hosts = append(s.hosts, r.Host)
		handler := s.handlers[r.Host]
		s.mu.Unlock()
		if handler == nil {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	})
	return s
}

// set gives the host a handler.
func (s *hostServer) set(host string, handler http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[host] = handler
}

// requests returns the hosts of the requests in their order.
func (s *hostServer) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.hosts)
}

// documentOf answers with a document that gives the declared key to each name.
func documentOf(declared string, names ...string) http.HandlerFunc {
	entries := make([]string, len(names))
	for i, name := range names {
		entries[i] = fmt.Sprintf("%q:{\"key\":%q}", name, declared)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"identities":{` + strings.Join(entries, ",") + `}}`))
	}
}

// statusOf answers with the status and no body.
func statusOf(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// noAnswer ends the connection with no answer.
func noAnswer(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		_ = conn.Close()
	}
}

// domainRepo opens a new cache with the domain source on and returns the URL of a repository for the pairs of the test.
func domainRepo(t *testing.T) protocol.RepoID {
	t.Helper()
	setupTestCache(t)
	withDNSEnabled(t)
	return protocol.RepoID("https://example.test/team/" + strings.ToLower(strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())))
}

// insertPair writes a commit row of the repository with the signer key and the author email.
func insertPair(t *testing.T, repoURL protocol.RepoID, signerKey, email string) {
	t.Helper()
	key := signerKey
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(signerKey+"\x00"+email)))[:12]
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: "main", AuthorName: "Signer", AuthorEmail: email, Message: "m", Timestamp: time.Now(), SignerKey: &key}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
}

// seedDomain writes the row of a host: the identities, NULL for "<nil>", and the times of its answer and of its request with no answer, NULL for the zero time.
func seedDomain(t *testing.T, host, identities string, answeredAt, triedAt time.Time) {
	t.Helper()
	text := func(at time.Time) any {
		if at.IsZero() {
			return nil
		}
		return at.UTC().Format(domainTimeLayout)
	}
	var stored any = identities
	if identities == "<nil>" {
		stored = nil
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT OR REPLACE INTO core_domain_documents (host, identities, answered_at, tried_at) VALUES (?, ?, ?, ?)`, host, stored, text(answeredAt), text(triedAt))
		return err
	}); err != nil {
		t.Fatalf("seed the row of %s: %v", host, err)
	}
}

// dnsRow returns whether the pair has a dns row, whether it is positive, and its time.
func dnsRow(t *testing.T, signerKey, email string) (bool, bool, string) {
	t.Helper()
	var verified int
	var at string
	_, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		return 0, db.QueryRow(`SELECT verified, resolved_at FROM core_verified_bindings WHERE key_fingerprint = ? AND email = ? AND source = 'dns'`, signerKey, email).Scan(&verified, &at)
	})
	if err == cache.ErrNotFound {
		return false, false, ""
	}
	if err != nil {
		t.Fatalf("read the dns row: %v", err)
	}
	return true, verified == 1, at
}

// positiveDNSRow writes a positive dns row of the pair.
func positiveDNSRow(t *testing.T, signerKey, email string) {
	t.Helper()
	insertTestBinding(t, &Binding{KeyFingerprint: signerKey, Email: email, Source: SourceDNS, ResolvedAt: time.Now().Add(-time.Hour), Verified: true})
}

// TestCheckDomains_fileAfterTheFetch: a file that is published after the first pass gives the badge at the first pass after the stored answer is 24 hours old.
func TestCheckDomains_fileAfterTheFetch(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("later")
	server := newHostServer(t)
	insertPair(t, repoURL, signer, "alice@example.test")
	CheckDomains(repoURL)
	server.set("example.test", documentOf(declared, "alice"))
	CheckDomains(repoURL)
	if IsVerified(signer, "alice@example.test") || len(server.requests()) != 1 {
		t.Fatalf("after two passes: verified %v with requests %v, want no badge and one request", IsVerified(signer, "alice@example.test"), server.requests())
	}
	seedDomain(t, "example.test", "", time.Now().Add(-25*time.Hour), time.Time{})
	CheckDomains(repoURL)
	if !IsVerified(signer, "alice@example.test") || len(server.requests()) != 2 {
		t.Errorf("after the answer is 24 hours old: verified %v with requests %v, want the badge and two requests", IsVerified(signer, "alice@example.test"), server.requests())
	}
}

// TestCheckDomains_oneRequestForAHost: a pass sends one request for a host for each count of pairs, a pass within 24 hours sends none, two passes at the same time send one, and two passes of two repositories that share a host send one, also when the first pass computed its hosts before the second asked.
func TestCheckDomains_oneRequestForAHost(t *testing.T) {
	for _, pairs := range []int{1, 5} {
		t.Run(fmt.Sprintf("%d pairs", pairs), func(t *testing.T) {
			repoURL := domainRepo(t)
			declared, _ := testSSHKey("one")
			server := newHostServer(t)
			server.set("example.test", documentOf(declared, "alice"))
			for i := 0; i < pairs; i++ {
				_, signer := testSSHKey(fmt.Sprint(i))
				insertPair(t, repoURL, signer, fmt.Sprintf("user%d@example.test", i))
			}
			CheckDomains(repoURL)
			CheckDomains(repoURL)
			if got := server.requests(); len(got) != 1 {
				t.Errorf("requests = %v, want one", got)
			}
		})
	}
	t.Run("two passes at the same time", func(t *testing.T) {
		repoURL := domainRepo(t)
		declared, signer := testSSHKey("same time")
		server := newHostServer(t)
		server.set("example.test", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			documentOf(declared, "alice")(w, r)
		})
		insertPair(t, repoURL, signer, "alice@example.test")
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				CheckDomains(repoURL)
			}()
		}
		wg.Wait()
		if got := server.requests(); len(got) != 1 || !IsVerified(signer, "alice@example.test") {
			t.Errorf("requests = %v, verified %v, want one request and the badge", got, IsVerified(signer, "alice@example.test"))
		}
	})
	t.Run("two repositories that share a host", func(t *testing.T) {
		repoA := domainRepo(t)
		repoB := repoA + "-b"
		_, signer := testSSHKey("two repositories")
		server := newHostServer(t)
		release := make(chan struct{})
		server.set("aslow.example.test", func(w http.ResponseWriter, r *http.Request) { <-release; http.NotFound(w, r) })
		insertPair(t, repoA, signer, "a@aslow.example.test")
		insertPair(t, repoA, signer, "a@shared.example.test")
		insertPair(t, repoB, signer, "b@shared.example.test")
		seedDomain(t, "shared.example.test", "<nil>", time.Time{}, time.Now().Add(-25*time.Hour))
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			CheckDomains(repoA)
		}()
		for len(server.requests()) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		CheckDomains(repoB)
		close(release)
		wg.Wait()
		shared := 0
		for _, host := range server.requests() {
			if host == "shared.example.test" {
				shared++
			}
		}
		if shared != 1 {
			t.Errorf("requests = %v, want one of shared.example.test for the two passes", server.requests())
		}
	})
}

// TestCheckDomains_noAnswerKeepsTheBadge: a network error, status 500 and status 403 keep a positive row, write no negative row, and give the quiet time: 1 hour for a host with a stored answer, 24 hours for a host that never answered.
func TestCheckDomains_noAnswerKeepsTheBadge(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{"a network error": noAnswer, "status 500": statusOf(500), "status 403": statusOf(403)} {
		t.Run(name, func(t *testing.T) {
			repoURL := domainRepo(t)
			declared, signer := testSSHKey("kept")
			server := newHostServer(t)
			server.set("kept.example.test", handler)
			server.set("never.example.test", handler)
			insertPair(t, repoURL, signer, "alice@kept.example.test")
			insertPair(t, repoURL, signer, "bob@never.example.test")
			positiveDNSRow(t, signer, "alice@kept.example.test")
			seedDomain(t, "kept.example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-25*time.Hour), time.Time{})
			CheckDomains(repoURL)
			if _, positive, _ := dnsRow(t, signer, "alice@kept.example.test"); !positive {
				t.Error("the positive row is gone after no answer")
			}
			if found, _, _ := dnsRow(t, signer, "bob@never.example.test"); found {
				t.Error("no answer wrote a row of a host that never answered")
			}
			CheckDomains(repoURL)
			if got := server.requests(); len(got) != 2 {
				t.Errorf("requests in the quiet time = %v, want the two of the first pass", got)
			}
			seedDomain(t, "kept.example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-25*time.Hour), time.Now().Add(-61*time.Minute))
			seedDomain(t, "never.example.test", "<nil>", time.Time{}, time.Now().Add(-2*time.Hour))
			CheckDomains(repoURL)
			if got := server.requests(); len(got) != 3 || got[2] != "kept.example.test" {
				t.Errorf("requests after 1 hour = %v, want a third one of kept.example.test", got)
			}
			seedDomain(t, "never.example.test", "<nil>", time.Time{}, time.Now().Add(-25*time.Hour))
			CheckDomains(repoURL)
			if got := server.requests(); len(got) != 4 || got[3] != "never.example.test" {
				t.Errorf("requests after 24 hours = %v, want a fourth one of never.example.test", got)
			}
		})
	}
}

// TestCheckDomains_noAnswerForSevenDays: a positive row whose host gave no answer for 7 days becomes negative.
func TestCheckDomains_noAnswerForSevenDays(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("old")
	server := newHostServer(t)
	server.set("example.test", statusOf(500))
	insertPair(t, repoURL, signer, "alice@example.test")
	positiveDNSRow(t, signer, "alice@example.test")
	seedDomain(t, "example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-8*24*time.Hour), time.Time{})
	CheckDomains(repoURL)
	if found, positive, _ := dnsRow(t, signer, "alice@example.test"); !found || positive {
		t.Errorf("dns row = found %v, positive %v, want a negative row", found, positive)
	}
}

// TestCheckDomains_deniedRemovesTheBadge: a document with another key, a document with no entry, status 404, status 410, a body that is no JSON and a body over 64 KiB each make the positive row negative.
func TestCheckDomains_deniedRemovesTheBadge(t *testing.T) {
	other, _ := testSSHKey("other")
	for name, handler := range map[string]http.HandlerFunc{
		"another key": documentOf(other, "alice"),
		"no entry":    documentOf(other, "bob"),
		"status 404":  statusOf(404),
		"status 410":  statusOf(410),
		"no JSON":     func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"a body over 64KiB": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"identities":{},"x":"` + strings.Repeat("a", 64<<10) + `"}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			repoURL := domainRepo(t)
			_, signer := testSSHKey("denied")
			server := newHostServer(t)
			server.set("example.test", handler)
			insertPair(t, repoURL, signer, "alice@example.test")
			positiveDNSRow(t, signer, "alice@example.test")
			CheckDomains(repoURL)
			if found, positive, _ := dnsRow(t, signer, "alice@example.test"); !found || positive || IsVerified(signer, "alice@example.test") {
				t.Errorf("dns row = found %v, positive %v, want a negative row and no badge", found, positive)
			}
		})
	}
}

// TestCheckDomains_deniedCoversTheShortKey: a denial also makes negative a positive row of the email whose key is the end of 16 characters of the key of the pair.
func TestCheckDomains_deniedCoversTheShortKey(t *testing.T) {
	repoURL := domainRepo(t)
	const fingerprint = "0123456789ABCDEF0123456789ABCDEF01234567"
	server := newHostServer(t)
	server.set("example.test", documentOf("gpg:FEDCBA9876543210FEDCBA9876543210FEDCBA98", "alice"))
	insertPair(t, repoURL, fingerprint, "alice@example.test")
	positiveDNSRow(t, fingerprint[24:], "alice@example.test")
	CheckDomains(repoURL)
	if _, positive, _ := dnsRow(t, fingerprint[24:], "alice@example.test"); positive || IsVerified(fingerprint, "alice@example.test") {
		t.Error("the positive row of the short key stays after the denial")
	}
}

// TestCheckDomains_timeLimits: one request ends after 3 seconds, and a pass ends its requests after 10 seconds.
func TestCheckDomains_timeLimits(t *testing.T) {
	repoURL := domainRepo(t)
	_, signer := testSSHKey("slow")
	server := newHostServer(t)
	for i := 0; i < 6; i++ {
		host := fmt.Sprintf("slow%d.example.test", i)
		server.set(host, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		insertPair(t, repoURL, signer, "alice@"+host)
	}
	start := time.Now()
	CheckDomains(repoURL)
	took := time.Since(start)
	if got := server.requests(); len(got) != 4 || took < 9500*time.Millisecond || took > 12*time.Second {
		t.Errorf("pass = %v with requests %v, want about 10 seconds and four requests of 3 seconds", took, got)
	}
}

// TestCheckDomains_orderOfTheHosts: a pass sends at most 20 requests, the oldest last attempt first, a host that was never asked before each, so a host that failed last goes to the end; with hosts with a stored answer and hosts with none both due, each group gets at most 10.
func TestCheckDomains_orderOfTheHosts(t *testing.T) {
	t.Run("at most 20", func(t *testing.T) {
		repoURL := domainRepo(t)
		_, signer := testSSHKey("limit")
		server := newHostServer(t)
		for i := 0; i < 25; i++ {
			insertPair(t, repoURL, signer, fmt.Sprintf("alice@h%02d.example.test", i))
		}
		CheckDomains(repoURL)
		if got := server.requests(); len(got) != 20 {
			t.Errorf("requests = %v, want 20", got)
		}
	})
	t.Run("the oldest attempt first", func(t *testing.T) {
		repoURL := domainRepo(t)
		_, signer := testSSHKey("order")
		server := newHostServer(t)
		for _, host := range []string{"failed", "older", "newer", "never"} {
			insertPair(t, repoURL, signer, "alice@"+host+".example.test")
		}
		seedDomain(t, "older.example.test", "", time.Now().Add(-27*time.Hour), time.Time{})
		seedDomain(t, "newer.example.test", "", time.Now().Add(-26*time.Hour), time.Time{})
		seedDomain(t, "failed.example.test", "", time.Now().Add(-28*time.Hour), time.Now().Add(-25*time.Hour))
		CheckDomains(repoURL)
		if got, want := server.requests(), []string{"never.example.test", "older.example.test", "newer.example.test", "failed.example.test"}; !slices.Equal(got, want) {
			t.Errorf("requests = %v, want %v", got, want)
		}
	})
	t.Run("ten of each group", func(t *testing.T) {
		repoURL := domainRepo(t)
		_, signer := testSSHKey("groups")
		server := newHostServer(t)
		for i := 0; i < 15; i++ {
			insertPair(t, repoURL, signer, fmt.Sprintf("alice@a%02d.example.test", i))
			insertPair(t, repoURL, signer, fmt.Sprintf("alice@n%02d.example.test", i))
			seedDomain(t, fmt.Sprintf("a%02d.example.test", i), "", time.Now().Add(-25*time.Hour), time.Time{})
		}
		CheckDomains(repoURL)
		answered, never := 0, 0
		for _, h := range server.requests() {
			if strings.HasPrefix(h, "a") {
				answered++
			} else {
				never++
			}
		}
		if answered != 10 || never != 10 {
			t.Errorf("requests = %d of hosts with an answer and %d of hosts with none, want 10 and 10", answered, never)
		}
	})
}

// TestCheckDomains_mailSubdomain: the parent decides only when the exact host has no document, one level only; a document of the parent with no entry is a denial; no answer of either host keeps a positive row while the answer that decides is younger than 7 days, and makes it negative after that, also for a parent that never answered.
func TestCheckDomains_mailSubdomain(t *testing.T) {
	declared, signer := testSSHKey("mail")
	other, _ := testSSHKey("other")
	for _, tt := range []struct {
		name, email     string
		exact, parent   http.HandlerFunc
		wantFound, want bool
		seeded          bool
		parentAge       time.Duration
	}{
		{"the parent decides for no document", "alice@mail.example.test", statusOf(404), documentOf(declared, "alice"), true, true, false, 0},
		{"a document of the exact host decides", "alice@mail.example.test", documentOf(other, "alice"), documentOf(declared, "alice"), true, false, false, 0},
		{"a parent with no entry denies", "alice@mail.example.test", statusOf(404), documentOf(declared, "bob"), true, false, false, 0},
		{"one level only", "alice@mail.mail.example.test", statusOf(404), statusOf(404), true, false, false, 0},
		{"no answer of the exact host", "alice@mail.example.test", statusOf(500), documentOf(declared, "alice"), false, false, false, 0},
		{"no answer of the parent", "alice@mail.example.test", statusOf(404), statusOf(500), false, false, false, 0},
		{"no answer of the parent that attested 2 days ago keeps a positive row", "alice@mail.example.test", statusOf(404), statusOf(500), true, true, true, 2 * 24 * time.Hour},
		{"no answer of the parent that attested 8 days ago", "alice@mail.example.test", statusOf(404), statusOf(500), true, false, true, 8 * 24 * time.Hour},
		{"no answer of a parent that never answered", "alice@mail.example.test", statusOf(404), statusOf(500), true, false, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repoURL := domainRepo(t)
			server := newHostServer(t)
			_, host, _ := strings.Cut(tt.email, "@")
			server.set(host, tt.exact)
			server.set(mailParentDomain(host), tt.parent)
			insertPair(t, repoURL, signer, tt.email)
			if tt.seeded {
				positiveDNSRow(t, signer, tt.email)
			}
			if tt.parentAge > 0 {
				seedDomain(t, mailParentDomain(host), fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-tt.parentAge), time.Time{})
			}
			CheckDomains(repoURL)
			if found, positive, _ := dnsRow(t, signer, tt.email); found != tt.wantFound || positive != tt.want {
				t.Errorf("dns row = found %v, positive %v, want %v, %v", found, positive, tt.wantFound, tt.want)
			}
		})
	}
}

// TestCheckDomains_negativeForgeRowStopsNothing: a pair with a negative forge row gets its domain row.
func TestCheckDomains_negativeForgeRowStopsNothing(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("forge")
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	insertPair(t, repoURL, signer, "alice@example.test")
	insertTestBinding(t, &Binding{KeyFingerprint: signer, Email: "alice@example.test", Source: SourceForgeAPI, ForgeHost: "github.com", ResolvedAt: time.Now(), Verified: false})
	CheckDomains(repoURL)
	if _, positive, _ := dnsRow(t, signer, "alice@example.test"); !positive {
		t.Error("the pair with a negative forge row has no positive dns row")
	}
}

// TestCheckDomains_writesOnlyAChange: a pass whose result is the result of the row writes no row.
func TestCheckDomains_writesOnlyAChange(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("change")
	_, deniedSigner := testSSHKey("denied")
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	insertPair(t, repoURL, signer, "alice@example.test")
	insertPair(t, repoURL, deniedSigner, "bob@example.test")
	CheckDomains(repoURL)
	_, _, positiveAt := dnsRow(t, signer, "alice@example.test")
	_, _, negativeAt := dnsRow(t, deniedSigner, "bob@example.test")
	time.Sleep(1100 * time.Millisecond)
	seedDomain(t, "example.test", "", time.Now().Add(-25*time.Hour), time.Time{})
	CheckDomains(repoURL)
	if len(server.requests()) != 2 {
		t.Fatalf("requests = %v, want two", server.requests())
	}
	if _, positive, at := dnsRow(t, signer, "alice@example.test"); !positive || at != positiveAt {
		t.Errorf("positive row = %v at %s, want the row of the first pass at %s", positive, at, positiveAt)
	}
	if _, positive, at := dnsRow(t, deniedSigner, "bob@example.test"); positive || at != negativeAt {
		t.Errorf("negative row = %v at %s, want the row of the first pass at %s", positive, at, negativeAt)
	}
}

// TestCheckDomains_deletesOldHosts: a row of a host with no attempt for 30 days is deleted, and a row with a younger attempt stays.
func TestCheckDomains_deletesOldHosts(t *testing.T) {
	repoURL := domainRepo(t)
	newHostServer(t)
	seedDomain(t, "old.example.test", "", time.Now().Add(-31*24*time.Hour), time.Time{})
	seedDomain(t, "tried.example.test", "", time.Now().Add(-40*24*time.Hour), time.Now().Add(-29*24*time.Hour))
	CheckDomains(repoURL)
	if _, _, _, ok := storedDomain(t, "old.example.test"); ok {
		t.Error("the row of a host with no attempt for 31 days stays")
	}
	if _, _, _, ok := storedDomain(t, "tried.example.test"); !ok {
		t.Error("the row of a host with an attempt 29 days ago is gone")
	}
}

// TestCheckDomains_off: with the setting off, a pass sends no request and writes no row.
func TestCheckDomains_off(t *testing.T) {
	repoURL := domainRepo(t)
	SetDNSVerificationEnabled(false)
	declared, signer := testSSHKey("off")
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	insertPair(t, repoURL, signer, "alice@example.test")
	CheckDomains(repoURL)
	if found, _, _ := dnsRow(t, signer, "alice@example.test"); found || len(server.requests()) != 0 {
		t.Errorf("pass with the setting off: row %v, requests %v, want none", found, server.requests())
	}
}

// TestVerifyBinding_noAdapterWritesNoForgeRow: a repository on a host with no forge adapter gets no forge row.
func TestVerifyBinding_noAdapterWritesNoForgeRow(t *testing.T) {
	setupTestCache(t)
	b, err := VerifyBinding("ABCDEF1234567890", "alice@example.test", "https://no-adapter.example.test/team/repo", "abc123def456")
	if err != nil || b == nil || b.Verified {
		t.Errorf("VerifyBinding() = %+v, %v, want not verified", b, err)
	}
	if got := storedEmails(t, "core_verified_bindings"); len(got) != 0 {
		t.Errorf("binding rows = %v, want none", got)
	}
}

// TestCheckDomains_mailHostWithdraws: a mail host that answers no document after its document, with a parent that never answered, and a parent that attested and then gave no answer for 8 days, each make the positive row negative.
func TestCheckDomains_mailHostWithdraws(t *testing.T) {
	t.Run("the host withdraws and the parent never answered", func(t *testing.T) {
		repoURL := domainRepo(t)
		declared, signer := testSSHKey("withdraws")
		server := newHostServer(t)
		server.set("mail.example.test", documentOf(declared, "alice"))
		server.set("example.test", statusOf(500))
		insertPair(t, repoURL, signer, "alice@mail.example.test")
		CheckDomains(repoURL)
		if _, positive, _ := dnsRow(t, signer, "alice@mail.example.test"); !positive {
			t.Fatal("no positive row after the document of the mail host")
		}
		server.set("mail.example.test", statusOf(404))
		seedDomain(t, "mail.example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-25*time.Hour), time.Time{})
		seedDomain(t, "example.test", "<nil>", time.Time{}, time.Now().Add(-9*24*time.Hour))
		CheckDomains(repoURL)
		if _, positive, _ := dnsRow(t, signer, "alice@mail.example.test"); positive {
			t.Errorf("requests %v: the positive row stays after the mail host withdrew its document", server.requests())
		}
	})
	t.Run("the parent that attested is silent for 8 days", func(t *testing.T) {
		repoURL := domainRepo(t)
		declared, signer := testSSHKey("silent parent")
		server := newHostServer(t)
		server.set("mail.example.test", statusOf(404))
		server.set("example.test", statusOf(500))
		insertPair(t, repoURL, signer, "alice@mail.example.test")
		positiveDNSRow(t, signer, "alice@mail.example.test")
		seedDomain(t, "example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-8*24*time.Hour), time.Time{})
		CheckDomains(repoURL)
		if _, positive, _ := dnsRow(t, signer, "alice@mail.example.test"); positive {
			t.Error("the positive row stays after the parent that attested gave no answer for 8 days")
		}
	})
}

// TestCheckDomains_limitKeepsTheRowsOfHostsNotAsked: with 25 hosts and the limit of 20 requests, the positive rows of the 5 hosts that the pass did not ask stay.
func TestCheckDomains_limitKeepsTheRowsOfHostsNotAsked(t *testing.T) {
	repoURL := domainRepo(t)
	declared, signer := testSSHKey("limit")
	server := newHostServer(t)
	for i := 0; i < 25; i++ {
		host := fmt.Sprintf("h%02d.example.test", i)
		server.set(host, documentOf(declared, "alice"))
		insertPair(t, repoURL, signer, "alice@"+host)
		positiveDNSRow(t, signer, "alice@"+host)
	}
	CheckDomains(repoURL)
	lost := 0
	for i := 0; i < 25; i++ {
		if _, positive, _ := dnsRow(t, signer, fmt.Sprintf("alice@h%02d.example.test", i)); !positive {
			lost++
		}
	}
	if got := len(server.requests()); got != 20 || lost != 0 {
		t.Errorf("requests = %d, lost rows = %d, want 20 requests and no lost row", got, lost)
	}
}
