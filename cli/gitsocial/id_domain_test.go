// id_domain_test.go - Tests of id verify with the domain source
package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
)

// domainServer sets the client of the domain source to a server that answers each host with the handler.
func domainServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the certificate of the test server has no name of a test host
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	t.Cleanup(identity.SetDomainClient(&http.Client{Transport: transport}))
}

// sshSignedDomainRepo returns a repository with no origin, so no forge is asked, whose HEAD an SSH key signs for alice@example.test, and the public key line.
func sshSignedDomainRepo(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatalf("read the public key: %v", err)
	}
	runGit(t, dir, "-c", "gpg.format=ssh", "-c", "user.signingkey="+key, "-c", "user.email=alice@example.test", "commit", "-q", "--allow-empty", "-S", "-m", "signed")
	fields := strings.Fields(string(public))
	return dir, fields[0] + " " + fields[1]
}

// TestIDVerify_domainSource: id verify of an SSH commit with a domain file and no forge prints Verified with the source dns, a file with no entry prints Unverified with no hint, and a host with no answer prints "Unverified: no answer from <host>" with exit code 1.
func TestIDVerify_domainSource(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	dir, public := sshSignedDomainRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "settings", "set", "identity.dns_verification", "true")
	t.Run("a domain file", func(t *testing.T) {
		domainServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"identities":{"alice":{"key":"` + public + `"}}}`))
		})
		stdout, _, code := runInProcess(t, dir, cacheDir, "id", "verify", "HEAD")
		if want := "Verified: signed by alice@example.test with a key from example.test\n"; stdout != want || code != 0 {
			t.Errorf("id verify = exit %d with %q, want exit 0 with %q", code, stdout, want)
		}
	})
	t.Run("a domain file with no entry", func(t *testing.T) {
		domainServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"identities":{}}`)) })
		stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "id", "verify", "HEAD")
		if stdout != "Unverified\n" || stderr != "" || code != 0 {
			t.Errorf("id verify = exit %d with %q and stderr %q, want exit 0 with Unverified and no hint", code, stdout, stderr)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		domainServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
		stdout, _, code := runInProcess(t, dir, t.TempDir(), "id", "verify", "HEAD")
		if want := "Unverified: no answer from example.test\n"; stdout != want || code != 1 {
			t.Errorf("id verify = exit %d with %q, want exit 1 with %q", code, stdout, want)
		}
	})
}

// TestIDVerify_domainSourceOff: with the domain source off, id verify sends no domain request, prints Unverified with exit code 0, and names the setting on stderr, with --json also.
func TestIDVerify_domainSourceOff(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	enabled := identity.IsDNSVerificationEnabled()
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	dir, _ := sshSignedDomainRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "settings", "set", "identity.dns_verification", "false")
	domainServer(t, func(http.ResponseWriter, *http.Request) { t.Error("a domain request with the source off") })
	hint := "The domain source is off, so the domain of the email was not asked. To turn it on, run: gitsocial settings set identity.dns_verification true\n"
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "id", "verify", "HEAD"); stdout != "Unverified\n" || stderr != hint || code != 0 {
		t.Errorf("id verify = exit %d with %q and stderr %q, want exit 0 with Unverified and the hint", code, stdout, stderr)
	}
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "id", "verify", "HEAD"); !strings.Contains(stdout, `"verified": false`) || stderr != hint || code != 0 {
		t.Errorf("id verify --json = exit %d with %q and stderr %q, want exit 0 with verified false and the hint", code, stdout, stderr)
	}
}
