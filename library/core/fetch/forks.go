// forks.go - Fetch data from registered fork repositories
package fetch

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// ForkDataRefPrefix is where a registered fork's gitmsg branches and decline markers land, under <prefix><urlHash>/.
const ForkDataRefPrefix = "refs/forks/"

// ForkCodeRefPrefix is where the code branches a cross-fork diff borrows land, under <prefix><urlHash>/<branch>.
const ForkCodeRefPrefix = "refs/fork/"

// FetchForks fetches all gitmsg branches from registered forks concurrently, and the code branches that heads names per fork,
// processing commits through all registered extension processors.
func FetchForks(ws gitmsg.Workspace, cacheDir string, processors []CommitProcessor, heads map[protocol.RepoID][]string) Stats {
	addresses := ws.ForkAddresses
	if len(addresses) == 0 {
		return Stats{}
	}
	forks := slices.Sorted(maps.Keys(addresses))
	wsURL := ws.RepoURL
	forkDir, err := storage.EnsureForkRepository(cacheDir, wsURL)
	if err != nil {
		return Stats{Repositories: len(forks), Errors: []Error{{Repository: wsURL, Error: err.Error()}}}
	}
	stats, missingObject := fetchForksInto(ws, forkDir, forks, addresses, processors, heads)
	if !missingObject {
		return stats
	}
	// The fork repo borrows the workspace's object database, so a donor that moved
	// or gc'd leaves it naming objects nobody has. It is a disposable cache:
	// rebuild it and fetch everything once more.
	repaired, repairErr := storage.RepairForkRepository(cacheDir, wsURL)
	if repairErr != nil {
		log.Debug("fork repo repair failed", "dir", forkDir, "error", repairErr)
		return stats
	}
	stats, _ = fetchForksInto(ws, repaired, forks, addresses, processors, heads)
	return stats
}

// fetchForksInto fetches every fork into one bare repo, reporting whether any
// failure named a missing or bad object.
func fetchForksInto(ws gitmsg.Workspace, forkDir string, forks []protocol.RepoID, addresses map[protocol.RepoID]protocol.Address, processors []CommitProcessor, heads map[protocol.RepoID][]string) (Stats, bool) {
	stats := Stats{Repositories: len(forks)}
	missingObject := false
	// A head fetch negotiates against the borrowed workspace objects, so it brings only the commits the workspace lacks.
	if len(heads) > 0 {
		if err := storage.SetAlternate(forkDir, ws.Dir); err != nil {
			log.Debug("fork repo alternate failed", "dir", forkDir, "error", err)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, forkURL := range forks {
		wg.Add(1)
		sem <- struct{}{}
		go func(url protocol.RepoID) {
			defer wg.Done()
			defer func() { <-sem }()
			count, fetchErr := fetchFork(forkDir, url, addresses[url], processors, heads[url])
			mu.Lock()
			if fetchErr != nil {
				log.Debug("fork fetch failed", "fork", url, "error", fetchErr)
				stats.Errors = append(stats.Errors, Error{Repository: url, Error: fetchErr.Error()})
				missingObject = missingObject || storage.IsMissingObjectError(fetchErr)
			} else {
				stats.Items += count
			}
			mu.Unlock()
		}(forkURL)
	}
	wg.Wait()
	return stats, missingObject
}

// ForkAddress returns the address registered for a fork identity, and false when the identity is no registered fork.
func ForkAddress(addresses map[protocol.RepoID]protocol.Address, identity protocol.RepoID) (protocol.Address, bool) {
	address := addresses[identity]
	return address, address != ""
}

// fetchFork adds a remote for a fork in the shared bare repo and fetches all
// gitmsg data and the named code branches in one fetch. The remote name hashes
// the identity, so it is stable across spellings; the remote URL is the address.
func fetchFork(forkDir string, forkURL protocol.RepoID, address protocol.Address, processors []CommitProcessor, branches []string) (int, error) {
	hash := URLHash(forkURL)
	remoteName := "remote-" + hash
	if err := git.EnsureRemote(forkDir, remoteName, address); err != nil {
		return 0, fmt.Errorf("fork remote: %w", err)
	}
	refspec := "+refs/heads/gitmsg/*:" + ForkDataRefPrefix + hash + "/gitmsg/*"
	// Also mirror the fork's published decline markers so we can learn which of our
	// cross-repo proposals the fork (as owner) has declined. Acceptance needs no
	// marker: it rides the fork's mirror edit on the gitmsg/* branches above.
	declineRefspec := "+" + gitmsg.DeclinesRefPrefix + "*:" + ForkDataRefPrefix + hash + "/declines/*"
	args := []string{"fetch", remoteName, refspec, declineRefspec, "--no-tags"}
	if _, err := git.ExecGit(forkDir, append(args, forkCodeRefspecs(hash, branches)...)); err != nil {
		// A head branch gone from the fork fails the command, so the data is fetched alone.
		if len(branches) == 0 {
			return 0, fmt.Errorf("fetch fork: %w", err)
		}
		log.Debug("fork head fetch failed", "fork", forkURL, "branches", branches, "error", err)
		if _, err := git.ExecGit(forkDir, args); err != nil {
			return 0, fmt.Errorf("fetch fork: %w", err)
		}
	}
	syncForkDeclines(forkDir, hash)
	// List all fetched gitmsg branches for this fork
	prefix := ForkDataRefPrefix + hash + "/gitmsg/"
	refList, err := git.ExecGit(forkDir, []string{"for-each-ref", "--format=%(refname)", prefix})
	if err != nil {
		return 0, fmt.Errorf("list fork refs: %w", err)
	}
	totalCount := 0
	for _, ref := range strings.Fields(refList.Stdout) {
		branch := ref[len(ForkDataRefPrefix+hash+"/"):]
		gitCommits, err := git.GetCommits(forkDir, &git.GetCommitsOptions{Branch: ref})
		if err != nil {
			// A ref whose objects are gone means the shared repo needs rebuilding,
			// which only the caller can do — every other read failure is per-ref.
			if storage.IsMissingObjectError(err) {
				return 0, fmt.Errorf("read fork commits: %w", err)
			}
			log.Debug("get fork commits failed", "fork", forkURL, "ref", ref, "error", err)
			continue
		}
		if err := cache.InsertRepository(cache.Repository{
			URL:         forkURL,
			Branch:      branch,
			StoragePath: forkDir,
		}); err != nil {
			log.Debug("insert fork repository failed", "url", forkURL, "branch", branch, "error", err)
		}
		count, err := ProcessCommits(forkDir, gitCommits, forkURL, branch, processors)
		if err != nil {
			log.Debug("process fork commits failed", "fork", forkURL, "branch", branch, "error", err)
			continue
		}
		totalCount += count
		liveHashes := make(map[string]bool, len(gitCommits))
		for _, c := range gitCommits {
			liveHashes[c.Hash] = true
		}
		if staled, err := cache.MarkCommitsStale(forkURL, branch, liveHashes); err == nil && staled > 0 {
			log.Debug("marked stale fork commits", "fork", forkURL, "branch", branch, "count", staled)
		}
	}
	if err := cache.UpdateRepositoryLastFetch(forkURL); err != nil {
		log.Debug("update last fetch failed", "url", forkURL, "error", err)
	}
	return totalCount, nil
}

// FetchForkBranches fetches the named code branches of a registered fork into refs/fork/<urlHash>/<branch>, in one fetch.
func FetchForkBranches(forkDir string, forkURL protocol.RepoID, address protocol.Address, branches []string) error {
	if len(branches) == 0 {
		return nil
	}
	hash := URLHash(forkURL)
	remoteName := "remote-" + hash
	if err := git.EnsureRemote(forkDir, remoteName, address); err != nil {
		return fmt.Errorf("fork remote: %w", err)
	}
	args := append([]string{"fetch", remoteName}, forkCodeRefspecs(hash, branches)...)
	if _, err := git.ExecGit(forkDir, append(args, "--no-tags")); err != nil {
		return fmt.Errorf("fetch fork branches: %w", err)
	}
	return nil
}

// forkCodeRefspecs maps each branch of a fork to its ref under ForkCodeRefPrefix.
func forkCodeRefspecs(hash string, branches []string) []string {
	refspecs := make([]string, 0, len(branches))
	for _, branch := range branches {
		refspecs = append(refspecs, "+refs/heads/"+branch+":"+ForkCodeRefPrefix+hash+"/"+branch)
	}
	return refspecs
}

// syncForkDeclines records the fork's published decline markers (fetched into
// refs/forks/<hash>/declines/*) into the local decline table, so a proposal this
// workspace made that the fork declined stops showing as pending.
func syncForkDeclines(forkDir, hash string) {
	out, err := git.ExecGit(forkDir, []string{
		"for-each-ref", "--format=%(contents:subject)",
		ForkDataRefPrefix + hash + "/declines/",
	})
	if err != nil || out.Stdout == "" {
		return
	}
	for _, line := range strings.Fields(out.Stdout) {
		if p, ok := resolve.RefKey(line, ""); ok {
			_ = cache.RecordDecline(protocol.CommitKey{RepoURL: p.RepoURL, Hash: p.Hash})
		}
	}
}

// URLHash returns a short hash of an identity for differentiating fork remote names.
func URLHash(url protocol.RepoID) string {
	return text.ShortHash(string(url))
}
