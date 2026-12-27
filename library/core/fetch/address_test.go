// address_test.go - The address a followed repository or fork is fetched from
package fetch

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// pushToNamedBare pushes a repo to a bare repo of the given directory name, and returns its file URL.
// Names here end in .git twice: git's local lookup resolves one .git suffix on its
// own, so a single suffix would leave the identity reachable and prove nothing.
func pushToNamedBare(t *testing.T, repoDir, name string) string {
	t.Helper()
	bareDir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("create bare dir: %v", err)
	}
	if _, err := git.ExecGit(bareDir, []string{"init", "--bare"}); err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	if _, err := git.ExecGit(repoDir, []string{"remote", "add", "origin", bareDir}); err != nil {
		t.Fatalf("add origin: %v", err)
	}
	if _, err := git.ExecGit(repoDir, []string{"push", "origin", "--all"}); err != nil {
		t.Fatalf("push to bare repo: %v", err)
	}
	return "file://" + bareDir
}

// TestFetchAll_followsByAddress fetches a followed repository from the spelling the user gave.
func TestFetchAll_followsByAddress(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	repoDir, _ := initTestRepo(t, 2)
	address := pushToNamedBare(t, repoDir, "followed.git.git")
	identity := protocol.NormalizeURL(address)
	if identity == protocol.RepoID(address) {
		t.Fatalf("identity %q should differ from the address %q", identity, address)
	}

	wsDir, _ := initTestRepo(t, 1)
	cacheDir := t.TempDir()
	_, res := FetchAll(gitmsg.ReadWorkspace(wsDir), cacheDir, &Options{}, []RepoInfo{
		{URL: identity, Address: protocol.Address(address), Branch: "main", ListID: "address-list"},
	}, nil, nil)
	if !res.Success {
		t.Fatalf("FetchAll() failed: %v", res.Error)
	}
	if len(res.Data.Errors) > 0 {
		t.Fatalf("FetchAll() errors = %+v, want none (the address names the only repo that exists)", res.Data.Errors)
	}
	if res.Data.Items < 2 {
		t.Errorf("items = %d, want >= 2", res.Data.Items)
	}

	// The cache is keyed by the identity.
	cached, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow("SELECT COUNT(*) FROM core_commits WHERE repo_url = ?", identity).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("QueryLocked() error = %v", err)
	}
	if cached < 2 {
		t.Errorf("commits cached under %q = %d, want >= 2", identity, cached)
	}

	// Storage is named from the identity and fetches from the address.
	storageDir := storage.GetStorageDir(cacheDir, identity)
	upstream, err := git.ExecGit(storageDir, []string{"config", "--get", "remote.upstream.url"})
	if err != nil {
		t.Fatalf("read remote.upstream.url: %v", err)
	}
	if got := strings.TrimSpace(upstream.Stdout); got != address {
		t.Errorf("remote.upstream.url = %q, want the address %q", got, address)
	}

	// A re-fetch that knows only the identity, as a read argument, leaves the address of the member alone.
	FetchRepository(gitmsg.Workspace{}, cacheDir, protocol.Address(identity), "main", nil, nil)
	if got := upstreamURL(t, storageDir); got != address {
		t.Errorf("remote.upstream.url after a fetch of the identity = %q, want the address %q", got, address)
	}

	// The fetch of a member is the owner of its address, so a new address of the member replaces the remote.
	FetchAll(gitmsg.ReadWorkspace(wsDir), cacheDir, &Options{}, []RepoInfo{
		{URL: identity, Address: protocol.Address(identity), Branch: "main", ListID: "address-list"},
	}, nil, nil)
	if got := upstreamURL(t, storageDir); protocol.RepoID(got) != identity {
		t.Errorf("remote.upstream.url after a member fetch at %q = %q, want that address", identity, got)
	}
}

// upstreamURL returns the URL of the upstream remote of a storage clone.
func upstreamURL(t *testing.T, storageDir string) string {
	t.Helper()
	out, err := git.ExecGit(storageDir, []string{"config", "--get", "remote.upstream.url"})
	if err != nil {
		t.Fatalf("read remote.upstream.url: %v", err)
	}
	return strings.TrimSpace(out.Stdout)
}

// TestFetchForks_byAddress fetches a registered fork from the spelling the user gave.
func TestFetchForks_byAddress(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	forkDir, _ := initTestRepo(t, 1)
	if _, err := git.ExecGit(forkDir, []string{"checkout", "-b", "gitmsg/social"}); err != nil {
		t.Fatalf("create the fork's gitmsg branch: %v", err)
	}
	if _, err := git.CreateCommit(forkDir, git.CommitOptions{Message: "fork post", AllowEmpty: true}); err != nil {
		t.Fatalf("commit on the fork's gitmsg branch: %v", err)
	}
	address := pushToNamedBare(t, forkDir, "fork.git.git")
	identity := protocol.NormalizeURL(address)

	wsDir, _ := initTestRepo(t, 1)
	cacheDir := t.TempDir()
	// Registered under the identity first, the fork remote is created at a URL that serves nothing.
	if err := gitmsg.AddFork(wsDir, string(identity)); err != nil {
		t.Fatalf("AddFork() by identity error = %v", err)
	}
	if stats := FetchForks(gitmsg.ReadWorkspace(wsDir), cacheDir, nil, nil, false); len(stats.Errors) == 0 {
		t.Fatalf("FetchForks() by identity succeeded, want the fetch to fail at %q", identity)
	}
	if err := gitmsg.RemoveFork(wsDir, string(identity)); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	if err := gitmsg.AddFork(wsDir, address); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if forks := gitmsg.ReadWorkspace(wsDir).Forks; len(forks) != 1 || forks[0] != identity {
		t.Fatalf("ReadWorkspace().Forks = %v, want [%s]", forks, identity)
	}

	stats := FetchForks(gitmsg.ReadWorkspace(wsDir), cacheDir, nil, nil, false)
	if len(stats.Errors) > 0 {
		t.Fatalf("FetchForks() errors = %+v, want none", stats.Errors)
	}
	if stats.Items < 1 {
		t.Errorf("items = %d, want >= 1", stats.Items)
	}

	// The remote name hashes the identity; its URL is the address.
	sharedDir, err := storage.EnsureForkRepository(cacheDir, gitmsg.ReadWorkspace(wsDir).RepoURL)
	if err != nil {
		t.Fatalf("EnsureForkRepository() error = %v", err)
	}
	remote, err := git.ExecGit(sharedDir, []string{"config", "--get", "remote.remote-" + URLHash(identity) + ".url"})
	if err != nil {
		t.Fatalf("read the fork remote URL: %v", err)
	}
	if got := strings.TrimSpace(remote.Stdout); got != address {
		t.Errorf("fork remote URL = %q, want the address %q", got, address)
	}
}

// TestFetchForks_takesTheForksOfTheValue: the fork fetch reads the addresses of the value and not the fork refs, so a fork whose address differs from its identity is fetched from the address.
func TestFetchForks_takesTheForksOfTheValue(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	forkDir, _ := initTestRepo(t, 1)
	if _, err := git.ExecGit(forkDir, []string{"checkout", "-b", "gitmsg/social"}); err != nil {
		t.Fatalf("create the fork's gitmsg branch: %v", err)
	}
	if _, err := git.CreateCommit(forkDir, git.CommitOptions{Message: "fork post", AllowEmpty: true}); err != nil {
		t.Fatalf("commit on the fork's gitmsg branch: %v", err)
	}
	address := pushToNamedBare(t, forkDir, "fork.git.git")
	identity := protocol.NormalizeURL(address)

	notRegistered, _ := initTestRepo(t, 1)
	ws := gitmsg.ReadWorkspace(notRegistered)
	ws.Forks, ws.ForkAddresses = []protocol.RepoID{identity}, map[protocol.RepoID]protocol.Address{identity: protocol.Address(address)}
	stats := FetchForks(ws, t.TempDir(), nil, nil, false)
	if len(stats.Errors) > 0 || stats.Items < 1 {
		t.Errorf("FetchForks() of a value with the fork = %+v, want its items from the address", stats)
	}

	registered, _ := initTestRepo(t, 1)
	if err := gitmsg.AddFork(registered, address); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	stale := gitmsg.ReadWorkspace(registered)
	stale.Forks, stale.ForkAddresses = nil, nil
	if stats := FetchForks(stale, t.TempDir(), nil, nil, false); stats.Repositories != 0 || stats.Items != 0 {
		t.Errorf("FetchForks() of a value with no fork = %+v, want nothing", stats)
	}
}

// TestFetchRepository_keysByIdentity fetches a repository at an address with a .git suffix, with and without a date window: the storage directory, the repository row and the fetch range of the window are those of its identity.
func TestFetchRepository_keysByIdentity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	since := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	fetches := map[string]func(cacheDir string, address protocol.Address) Result{
		"keyed.git": func(cacheDir string, address protocol.Address) Result {
			return FetchRepository(gitmsg.Workspace{}, cacheDir, address, "main", nil, nil)
		},
		"ranged.git": func(cacheDir string, address protocol.Address) Result {
			return FetchRepositoryRange(gitmsg.Workspace{}, cacheDir, address, "main", since, "", nil, nil)
		},
	}
	for name, fetchAt := range fetches {
		repoDir, _ := initTestRepo(t, 2)
		// The window fetch needs a gitmsg branch.
		git.ExecGit(repoDir, []string{"branch", "gitmsg/social/posts"})
		address := pushToNamedBare(t, repoDir, name)
		identity := protocol.NormalizeURL(address)
		if identity == protocol.RepoID(address) {
			t.Fatalf("identity %q should differ from the address %q", identity, address)
		}
		cacheDir := t.TempDir()
		if res := fetchAt(cacheDir, protocol.Address(address)); !res.Success {
			t.Fatalf("fetch of %s failed: %v", name, res.Error)
		}
		if _, err := os.Stat(storage.GetStorageDir(cacheDir, identity)); err != nil {
			t.Errorf("%s: storage of the identity: %v", name, err)
		}
		if _, err := os.Stat(storage.GetStorageDir(cacheDir, protocol.RepoID(address))); err == nil {
			t.Errorf("%s: a storage directory is keyed by the address, want the identity only", name)
		}
		for _, query := range []string{"SELECT COUNT(*) FROM core_repositories WHERE url = ?", "SELECT COUNT(*) FROM core_fetch_ranges WHERE repo_url = ?"} {
			for key, want := range map[string]bool{string(identity): true, address: false} {
				count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
					var c int
					err := db.QueryRow(query, key).Scan(&c)
					return c, err
				})
				if err != nil {
					t.Fatalf("%s: %v", query, err)
				}
				// Only the window fetch writes a range.
				want = want && (name == "ranged.git" || !strings.Contains(query, "core_fetch_ranges"))
				if (count > 0) != want {
					t.Errorf("%s: %s with %q = %d rows, want rows: %v", name, query, key, count, want)
				}
			}
		}
	}
}

// TestFetchAll_entryWithNoAddress: a list entry with no address is an error of that repository alone, and the other entries are fetched.
func TestFetchAll_entryWithNoAddress(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	missingDir, _ := initTestRepo(t, 1)
	missing := pushToBare(t, missingDir, false)
	presentDir, _ := initTestRepo(t, 2)
	present := pushToBare(t, presentDir, false)
	wsDir, _ := initTestRepo(t, 1)
	_, res := FetchAll(gitmsg.ReadWorkspace(wsDir), t.TempDir(), &Options{}, []RepoInfo{
		{URL: protocol.RepoID(missing), Branch: "main", ListID: "address-list"},
		{URL: protocol.RepoID(present), Address: protocol.Address(present), Branch: "main", ListID: "address-list"},
	}, nil, nil)
	if !res.Success {
		t.Fatalf("FetchAll() failed: %v", res.Error)
	}
	if len(res.Data.Errors) != 1 || res.Data.Errors[0].Repository != protocol.RepoID(missing) || !strings.Contains(res.Data.Errors[0].Error, "no address") {
		t.Errorf("FetchAll() errors = %+v, want one no address error for %s", res.Data.Errors, missing)
	}
	if res.Data.Items < 2 {
		t.Errorf("items = %d, want the items of the entry with an address", res.Data.Items)
	}
}
