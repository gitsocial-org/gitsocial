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
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// ForkDataRefPrefix is where a registered fork's gitmsg branches and decline markers land, under <prefix><urlHash>/.
const ForkDataRefPrefix = "refs/forks/"

// ForkCodeRefPrefix is where the code branches a cross-fork diff borrows land, under <prefix><urlHash>/<branch>.
const ForkCodeRefPrefix = "refs/fork/"

// FetchForks fetches all gitmsg branches from registered forks concurrently, and the code branches that heads names per fork,
// processing commits through all registered extension processors; a fork that waits is not asked, and noWait asks each.
func FetchForks(ws gitmsg.Workspace, cacheDir string, processors []CommitProcessor, heads map[protocol.RepoID][]string, noWait bool) Stats {
	if len(ws.ForkAddresses) == 0 {
		return Stats{}
	}
	forks := slices.Sorted(maps.Keys(ws.ForkAddresses))
	facts := readNoAnswers()
	asked, waiting := splitWaiting(ws, forks, facts, noWait)
	wsURL := ws.RepoURL
	forkDir, err := storage.EnsureForkRepository(cacheDir, wsURL)
	if err != nil {
		return Stats{Repositories: len(forks), Waiting: waiting, Errors: []Error{repositoryError(wsURL, err)}}
	}
	stats, missingObject := fetchForksInto(ws, forkDir, asked, facts, processors, heads)
	if missingObject {
		// The fork repo borrows the workspace's object database, so a donor that moved
		// or gc'd leaves it naming objects nobody has. It is a disposable cache:
		// rebuild it and fetch everything once more.
		if repaired, err := storage.RepairForkRepository(cacheDir, wsURL); err != nil {
			log.Debug("fork repo repair failed", "dir", forkDir, "error", err)
		} else {
			first := stats
			stats, _ = fetchForksInto(ws, repaired, asked, facts, processors, heads)
			stats = withFirstAnswers(stats, first)
		}
	}
	stats.Repositories, stats.Waiting = len(forks), waiting
	return stats
}

// fetchForksInto fetches every fork into one bare repo, reporting whether any
// failure named a missing or bad object.
func fetchForksInto(ws gitmsg.Workspace, forkDir string, forks []protocol.RepoID, facts map[protocol.RepoID]cache.NoAnswer, processors []CommitProcessor, heads map[protocol.RepoID][]string) (Stats, bool) {
	stats := Stats{}
	missingObject := false
	// A head fetch negotiates against the borrowed workspace objects, so it brings only the commits the workspace lacks.
	if len(heads) > 0 {
		if err := storage.SetAlternate(forkDir, ws.Dir); err != nil {
			log.Debug("fork repo alternate failed", "dir", forkDir, "error", err)
		}
	}
	// Git locks the config file for each remote write, so the remotes are set one at a time before the parallel fetches.
	ready := make([]protocol.RepoID, 0, len(forks))
	for _, forkURL := range forks {
		if err := git.EnsureRemote(forkDir, "remote-"+URLHash(forkURL), ws.ForkAddresses[forkURL]); err != nil {
			log.Debug("fork remote failed", "fork", forkURL, "error", err)
			stats = addError(stats, forkURL, fmt.Errorf("fork remote: %w", err))
			continue
		}
		ready = append(ready, forkURL)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, forkURL := range ready {
		wg.Add(1)
		sem <- struct{}{}
		go func(url protocol.RepoID) {
			defer wg.Done()
			defer func() { <-sem }()
			count, cloneDir, fetchErr := fetchFork(ws, forkDir, url, processors, heads[url])
			mu.Lock()
			switch {
			case fetchErr != nil:
				log.Debug("fork fetch failed", "fork", url, "error", fetchErr)
				stats = addError(stats, url, fetchErr)
				missingObject = missingObject || storage.IsMissingObjectError(fetchErr)
			case cloneDir != "":
				stats.Clones = withEntry(stats.Clones, url, cloneDir)
				stats = addAnswered(stats, url, facts)
			default:
				stats.Items += count
				stats = addAnswered(stats, url, facts)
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

// fetchFork fetches all gitmsg data and the named code branches of a fork in one fetch, from its remote in the shared bare repo, and gives the clone directory with no row written when a workspace of the cache writes the rows of the fork.
// The remote name hashes the identity, so it is stable across spellings; the caller sets the remote URL to the address.
func fetchFork(ws gitmsg.Workspace, forkDir string, forkURL protocol.RepoID, processors []CommitProcessor, branches []string) (int, string, error) {
	hash := URLHash(forkURL)
	remoteName := "remote-" + hash
	refspec := "+refs/heads/gitmsg/*:" + ForkDataRefPrefix + hash + "/gitmsg/*"
	// Also mirror the fork's published decline markers so we can learn which of our
	// cross-repo proposals the fork (as owner) has declined. Acceptance needs no
	// marker: it rides the fork's mirror edit on the gitmsg/* branches above.
	declineRefspec := "+" + gitmsg.DeclinesRefPrefix + "*:" + ForkDataRefPrefix + hash + "/declines/*"
	args := []string{"fetch", remoteName, refspec, declineRefspec, "--no-tags"}
	if _, err := git.ExecGit(forkDir, append(args, forkCodeRefspecs(hash, branches)...)); err != nil {
		// A head branch gone from the fork fails the command, so the data is fetched alone.
		if len(branches) == 0 {
			return 0, "", forkFetchError(err)
		}
		log.Debug("fork head fetch failed", "fork", forkURL, "branches", branches, "error", err)
		if _, err := git.ExecGit(forkDir, args); err != nil {
			return 0, "", forkFetchError(err)
		}
	}
	syncForkDeclines(forkDir, hash)
	if cloneDir := WorkspaceClone(ws, forkURL); cloneDir != "" {
		log.Info("read a fork from its clone in this cache", "fork", forkURL, "clone", cloneDir)
		return 0, cloneDir, nil
	}
	defer openWorkspaceGate(forkURL)
	// List all fetched gitmsg branches for this fork
	prefix := ForkDataRefPrefix + hash + "/gitmsg/"
	refList, err := git.ExecGit(forkDir, []string{"for-each-ref", "--format=%(refname)", prefix})
	if err != nil {
		return 0, "", fmt.Errorf("list fork refs: %w", err)
	}
	totalCount := 0
	for _, ref := range strings.Fields(refList.Stdout) {
		branch := ref[len(ForkDataRefPrefix+hash+"/"):]
		gitCommits, err := git.GetCommits(forkDir, &git.GetCommitsOptions{Branch: ref})
		if err != nil {
			// A ref whose objects are gone means the shared repo needs rebuilding,
			// which only the caller can do — every other read failure is per-ref.
			if storage.IsMissingObjectError(err) {
				return 0, "", fmt.Errorf("read fork commits: %w", err)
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
	identity.CheckRepository(forkDir, forkURL)
	if err := cache.UpdateRepositoryLastFetch(forkURL); err != nil {
		log.Debug("update last fetch failed", "url", forkURL, "error", err)
	}
	return totalCount, "", nil
}

// forkFetchError wraps the error of the git fetch of a fork as a transfer failure, except a missing object, which is a fault of the fork repository.
func forkFetchError(err error) error {
	if !storage.IsMissingObjectError(err) {
		err = transferError{err}
	}
	return fmt.Errorf("fetch fork: %w", err)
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

// syncForkDeclines records the decline refs of a fork, fetched into refs/forks/<hash>/declines/*, so a proposal of this workspace that the fork declined stops showing as pending.
func syncForkDeclines(forkDir, hash string) {
	recordDeclines(gitmsg.ReadDeclines(forkDir, ForkDataRefPrefix+hash+"/declines/"))
}

// recordDeclines records each declined proposal in the cache, so it stops showing as pending; a failed read records none.
func recordDeclines(proposals []protocol.CommitKey, err error) {
	if err != nil {
		log.Debug("read decline refs failed", "error", err)
		return
	}
	for _, proposal := range proposals {
		_ = cache.RecordDecline(proposal)
	}
}

// URLHash returns a short hash of an identity for differentiating fork remote names.
func URLHash(url protocol.RepoID) string {
	return text.ShortHash(string(url))
}
