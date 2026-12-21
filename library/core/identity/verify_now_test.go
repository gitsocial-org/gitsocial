// verify_now_test.go - Tests of VerifyNow: the forge sources, then one domain request with no 24 hour rule and no quiet time
package identity

import (
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestVerifyNow_domain: a forge that attests sends no domain request; the host is asked also within 24 hours and in the quiet time; "no answer" keeps a positive row, and with no positive row it is the error of the host; a request that the test client refuses is no answer of the host.
func TestVerifyNow_domain(t *testing.T) {
	const email = "alice@example.test"
	declared, signer := testSSHKey("now")
	t.Run("a forge attests", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		server.set("example.test", documentOf(declared, "alice"))
		insertTestBinding(t, &Binding{KeyFingerprint: signer, Email: email, Source: SourceForgeAPI, ForgeHost: "github.com", ResolvedAt: time.Now().Add(-48 * time.Hour), Verified: true})
		b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash})
		if err != nil || b == nil || b.Source != SourceForgeAPI || len(server.requests()) != 0 {
			t.Errorf("VerifyNow() = %+v, %v with requests %v, want the forge row and no request", b, err, server.requests())
		}
	})
	t.Run("within 24 hours and in the quiet time", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		server.set("example.test", documentOf(declared, "alice"))
		seedDomain(t, "example.test", "", time.Now().Add(-time.Hour), time.Now().Add(-time.Minute))
		b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash})
		if err != nil || b == nil || !b.Verified || b.Source != SourceDNS || len(server.requests()) != 1 {
			t.Errorf("VerifyNow() = %+v, %v with requests %v, want a positive dns binding after one request", b, err, server.requests())
		}
		if _, positive, _ := dnsRow(t, signer, email); !positive {
			t.Error("VerifyNow wrote no positive dns row")
		}
	})
	t.Run("no answer keeps a positive row", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		server.set("example.test", statusOf(500))
		seedDomain(t, "example.test", fmt.Sprintf(`{"alice":{"key":%q}}`, declared), time.Now().Add(-8*24*time.Hour), time.Time{})
		positiveDNSRow(t, signer, email)
		b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash})
		if err != nil || b == nil || !b.Verified || b.Source != SourceDNS {
			t.Errorf("VerifyNow() = %+v, %v, want the positive dns row", b, err)
		}
		if _, positive, _ := dnsRow(t, signer, email); !positive {
			t.Error("the positive row is gone after no answer")
		}
	})
	t.Run("no answer and no positive row", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		server.set("example.test", statusOf(500))
		b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash})
		if b == nil || b.Verified || err == nil || err.Error() != "no answer from example.test" {
			t.Errorf("VerifyNow() = %+v, %v, want no binding and the error %q", b, err, "no answer from example.test")
		}
		if found, _, _ := dnsRow(t, signer, email); found {
			t.Error("no answer wrote a dns row")
		}
	})
	t.Run("a denial", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		server.set("example.test", statusOf(404))
		b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash})
		if err != nil || b == nil || b.Verified {
			t.Errorf("VerifyNow() = %+v, %v, want not verified with no error", b, err)
		}
		if found, positive, _ := dnsRow(t, signer, email); !found || positive {
			t.Error("a denial wrote no negative dns row")
		}
	})
	t.Run("a refused request is no answer of the host", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		t.Cleanup(SetDomainClient(nil))
		if b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash}); err != nil || b == nil || b.Verified {
			t.Errorf("VerifyNow() with no client = %+v, %v, want not verified with no error", b, err)
		}
		if found, _, _ := dnsRow(t, signer, email); found {
			t.Error("a refused request wrote a dns row")
		}
	})
	t.Run("the source is off", func(t *testing.T) {
		setupTestCache(t)
		defer SetDNSVerificationEnabled(IsDNSVerificationEnabled())
		SetDNSVerificationEnabled(false)
		server := newHostServer(t)
		server.set("example.test", documentOf(declared, "alice"))
		if b, err := VerifyNow(signer, email, protocol.CommitKey{Hash: testFullHash}); err != nil || b == nil || b.Verified || len(server.requests()) != 0 {
			t.Errorf("VerifyNow() = %+v, %v with requests %v, want not verified and no request", b, err, server.requests())
		}
	})
	t.Run("an email with no host", func(t *testing.T) {
		setupTestCache(t)
		withDNSEnabled(t)
		server := newHostServer(t)
		for _, noHost := range noHostEmails {
			if b, err := VerifyNow(signer, noHost, protocol.CommitKey{Hash: testFullHash}); err != nil || b == nil || b.Verified {
				t.Errorf("VerifyNow(%q) = %+v, %v, want not verified with no error", noHost, b, err)
			}
		}
		if got := server.requests(); len(got) != 0 {
			t.Errorf("requests = %v, want none", got)
		}
	})
}

// TestVerifyNow_longHashAsksTheDomain: the hash of 64 characters of a SHA-256 repository sends no forge request, and the domain document that attests the pair gives the dns binding.
func TestVerifyNow_longHashAsksTheDomain(t *testing.T) {
	const email = "alice@example.test"
	declared, signer := testSSHKey("long")
	setupTestCache(t)
	withDNSEnabled(t)
	rf := &recordingForge{host: "long-hash.example.test", verResult: &forge.CommitVerification{Verified: true, AuthorEmail: email, CommitterEmail: email}}
	forge.Register(rf)
	server := newHostServer(t)
	server.set("example.test", documentOf(declared, "alice"))
	b, err := VerifyNow(signer, email, protocol.CommitKey{RepoURL: protocol.RepoID("https://" + rf.host + "/team/repo"), Hash: testFullHash + testFullHash[:24]})
	if err != nil || b == nil || !b.Verified || b.Source != SourceDNS {
		t.Errorf("VerifyNow() = %+v, %v, want the positive dns binding", b, err)
	}
	if rf.verCalls != 0 {
		t.Errorf("forge requests = %d, want none", rf.verCalls)
	}
}
