// domain_pass_test.go - Tests that each fetch of a repository, the fork fetch and the workspace backfill run the domain pass one time
package fetch

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// domainHosts is more than the 20 requests of one pass, so a second pass in a fetch asks the other hosts.
const domainHosts = 25

// countDomainRequests turns the domain source on with a server that answers 404 for each host, and returns the count of its requests.
func countDomainRequests(t *testing.T) func() int {
	t.Helper()
	var mu sync.Mutex
	count := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the certificate of the test server has no name of a test host
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	t.Cleanup(identity.SetDomainClient(&http.Client{Transport: transport}))
	enabled := identity.IsDNSVerificationEnabled()
	identity.SetDNSVerificationEnabled(true)
	t.Cleanup(func() { identity.SetDNSVerificationEnabled(enabled) })
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
}

// signedPairs writes a commit row of the repository with a signer key for each of domainHosts hosts.
func signedPairs(t *testing.T, repoURL protocol.RepoID) {
	t.Helper()
	commits := make([]cache.Commit, domainHosts)
	for i := range commits {
		key := fmt.Sprintf("SHA256:pass-test-key-%02d", i)
		commits[i] = cache.Commit{Hash: fmt.Sprintf("%040d", i+1), RepoURL: repoURL, Branch: "gitmsg/old", AuthorName: "Signer", AuthorEmail: fmt.Sprintf("alice@h%02d.example.test", i), Message: "m", Timestamp: time.Now(), SignerKey: &key}
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
}

// repoWithBranches makes a bare repository with the given count of gitmsg branches, so a fetch has that count of ingests.
func repoWithBranches(t *testing.T, branches int) string {
	t.Helper()
	dir, _ := initTestRepo(t, 2)
	for i := 0; i < branches; i++ {
		git.ExecGit(dir, []string{"checkout", "-q", "-b", fmt.Sprintf("gitmsg/ext%d", i), "main"})
		if _, err := git.CreateCommit(dir, git.CommitOptions{Message: fmt.Sprintf("data %d", i), AllowEmpty: true}); err != nil {
			t.Fatalf("CreateCommit: %v", err)
		}
	}
	git.ExecGit(dir, []string{"checkout", "-q", "main"})
	return pushToBare(t, dir, true)
}

// TestFetchRepository_oneDomainPass: the fetch of a repository runs the pass one time for each count of ingests, so it sends the 20 requests of one pass.
func TestFetchRepository_oneDomainPass(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	for _, branches := range []int{1, 3} {
		t.Run(fmt.Sprintf("%d branches", branches), func(t *testing.T) {
			setupTestCache(t)
			requests := countDomainRequests(t)
			bare := repoWithBranches(t, branches)
			signedPairs(t, protocol.RepoID(bare))
			if _, _, err := fetchRepository(gitmsg.Workspace{}, t.TempDir(), protocol.RepoID(bare), protocol.Address(bare), false, "main", true, "", "", nil, nil); err != nil {
				t.Fatalf("fetchRepository: %v", err)
			}
			if got := requests(); got != 20 {
				t.Errorf("requests = %d, want the 20 of one pass", got)
			}
		})
	}
}

// TestFetchForks_oneDomainPass: the fetch of a fork with three branches runs the pass one time.
func TestFetchForks_oneDomainPass(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestCache(t)
	requests := countDomainRequests(t)
	bare := repoWithBranches(t, 3)
	ws := workspaceWithForks(t, []string{bare})
	signedPairs(t, ws.Forks[0])
	stats := FetchForks(ws, t.TempDir(), nil, nil, false)
	if len(stats.Errors) > 0 {
		t.Fatalf("FetchForks() errors = %+v", stats.Errors)
	}
	if got := requests(); got != 20 {
		t.Errorf("requests = %d, want the 20 of one pass", got)
	}
}

// TestBackfillWorkspaceIdentity_domainPass: the backfill of the workspace runs the pass one time.
func TestBackfillWorkspaceIdentity_domainPass(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	setupTestCache(t)
	requests := countDomainRequests(t)
	dir, _ := initTestRepo(t, 2)
	ws := gitmsg.Workspace{Dir: dir, RepoURL: protocol.RepoID("https://example.test/team/workspace")}
	signedPairs(t, ws.RepoURL)
	BackfillWorkspaceIdentity(ws)
	if got := requests(); got != 20 {
		t.Errorf("requests = %d, want the 20 of one pass", got)
	}
}
