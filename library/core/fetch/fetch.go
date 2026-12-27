// fetch.go - Generic repository fetch orchestration
package fetch

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// Stats contains fetch operation statistics.
type Stats struct {
	Repositories int
	Items        int
	Errors       []Error
	Clones       map[protocol.RepoID]string         // the clone directory of each repository whose rows a workspace of the cache writes
	Waiting      map[protocol.RepoID]cache.NoAnswer // the fact of each remote that the pass did not ask
	Answered     []protocol.RepoID                  `json:"-"` // each remote whose fetch succeeded
	Unanswered   map[protocol.RepoID]string         `json:"-"` // the error of each remote whose transfer failed
}

// Error records a per-repository fetch failure.
type Error struct {
	Repository protocol.RepoID
	Error      string
}

// Options controls fetch behavior.
type Options struct {
	Parallel         int
	FetchAllBranches bool
	NoWait           bool // asks also a remote that did not answer before
	OnProgress       func(repoURL protocol.RepoID, processed, total int)
	WorkspaceSyncs   []WorkspaceSyncFunc // the workspace sync of each extension; with none, the caller's sync ingests the workspace
}

// errNoAnswer marks a network fetch that failed after a fetch before it, so the store still holds that fetch.
var errNoAnswer = errors.New("the remote did not answer")

// RepoInfo identifies a repository to fetch.
type RepoInfo struct {
	URL     protocol.RepoID
	Address protocol.Address // the spelling git is handed; URL is the identity
	Branch  string
	ListID  string
}

// Result is the return type for fetch operations.
type Result = result.Result[Stats]

// PostFetchHook is called after a repository is fetched and processed.
// Extensions use this for post-fetch operations (e.g., follower detection, list caching).
type PostFetchHook func(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch string)

// SyncWorkspaceOrigin fetches the workspace's origin (code branches, gitmsg refs and their tracking mirrors) and runs the workspace sync; it returns the workspace after the state refs, the origin URL, "" with no origin, and the stats.
func SyncWorkspaceOrigin(ws gitmsg.Workspace, opts *Options, hooks []PostFetchHook) (gitmsg.Workspace, protocol.RepoID, Stats) {
	if opts == nil {
		opts = &Options{}
	}
	stats := Stats{}
	originURL := protocol.IdentityOf(ws.Address)
	if originURL != "" {
		// Always fetch default refspec (configured tracking branches)
		fetchErr := git.FetchRemote(ws.Dir, "origin", nil)
		var err error
		if ws, err = gitmsg.FetchWorkspaceStateRefs(ws, "origin"); err != nil {
			log.Debug("fetch gitmsg refs", "error", err)
		}
		// A decline ref moves no branch, so the gate of the sync below does not read it.
		recordDeclines(gitmsg.ReadDeclines(ws.Dir, gitmsg.DeclinesRefPrefix))
		// No leading "+": git creates missing gitmsg branches, fast-forwards the
		// rest, and leaves a diverged local branch alone.
		if err := git.FetchRefspec(ws.Dir, "origin", "refs/heads/gitmsg/*:refs/heads/gitmsg/*"); err != nil {
			log.Debug("fast-forward gitmsg branches", "error", err)
		}
		// Optionally fetch all upstream branches
		if opts.FetchAllBranches {
			if err := git.FetchRefspec(ws.Dir, "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
				log.Debug("fetch all branches", "error", err)
			}
		}
		if fetchErr == nil {
			if err := cache.InsertRepository(cache.Repository{
				URL:         originURL,
				Branch:      "*",
				StoragePath: ws.Dir,
			}); err != nil {
				log.Warn("insert workspace repository failed", "url", originURL, "error", err)
			}
			// One ingest path, and only with every extension's sync: a sync with fewer would close the gate on them.
			if len(opts.WorkspaceSyncs) > 0 {
				_, wsCount, wsErr := syncWorkspaceHomes(ws, opts.WorkspaceSyncs, 0, nil)
				if wsErr != nil {
					log.Warn("workspace commit processing failed", "url", originURL, "error", wsErr)
				} else {
					stats.Items += wsCount
				}
			}
			if err := cache.UpdateRepositoryLastFetch(originURL); err != nil {
				log.Debug("update last fetch failed", "url", originURL, "error", err)
			}
			runHooks(ws, hooks, ws.Dir, originURL, "*")
			stats.Repositories++
			stats.Answered = append(stats.Answered, originURL)
		}
	}

	return ws, originURL, stats
}

// FetchAll fetches multiple repositories in parallel with commit processing and post-fetch hooks, and returns the workspace value after the state refs of the origin.
// The caller provides the repo list — this function handles workspace sync, parallelism, and version reconciliation.
func FetchAll(ws gitmsg.Workspace, cacheDir string, opts *Options, repos []RepoInfo, processors []CommitProcessor, hooks []PostFetchHook) (gitmsg.Workspace, result.Result[Stats]) {
	if opts == nil {
		opts = &Options{}
	}
	if opts.Parallel == 0 {
		opts.Parallel = 4
	}

	start := time.Now()
	log.Info("fetch started")

	stats := Stats{}

	// Sync workspace origin — workspace always uses all-branch logic
	ws, originURL, wsStats := SyncWorkspaceOrigin(ws, opts, hooks)
	stats.Items += wsStats.Items
	stats.Repositories += wsStats.Repositories
	stats.Answered = wsStats.Answered

	repos = DedupeRepos(repos)

	if len(repos) == 0 {
		log.Info("fetch complete", "repos", stats.Repositories, "items", stats.Items, "duration_ms", time.Since(start).Milliseconds())
		return ws, result.Ok(stats)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, opts.Parallel)
	facts := readNoAnswers()

	// One worker fetches each store, so two members of one identity do not make or fetch its store together.
	for _, group := range groupByIdentity(repos) {
		if originURL != "" && group[0].URL == originURL {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}

		go func(group []RepoInfo) {
			defer wg.Done()
			defer func() { <-sem }()
			if repoURL := group[0].URL; !opts.NoWait && memberWaits(ws, cacheDir, repoURL, facts) {
				log.Debug("wait for a remote that does not answer", "repo", repoURL)
				mu.Lock()
				stats.Waiting = withEntry(stats.Waiting, repoURL, facts[repoURL])
				mu.Unlock()
				return
			}
			for _, r := range group {
				// Every repo here comes from a list, so it takes the followed path.
				count, cloneDir, err := fetchRepository(ws, cacheDir, r.URL, r.Address, true, r.Branch, true, "", "", processors, hooks)

				mu.Lock()
				// A failed network fetch still read the store, so its items count beside its error.
				stats.Items += count
				switch {
				case err != nil:
					log.Warn("fetch failed", "repo", r.URL, "error", err)
					stats = addError(stats, r.URL, err)
				case cloneDir != "":
					stats.Clones = withEntry(stats.Clones, r.URL, cloneDir)
				default:
					log.Debug("fetched repo", "repo", r.URL, "items", count)
					stats.Repositories++
					stats = addAnswered(stats, r.URL, facts)
				}
				processed := stats.Repositories + len(stats.Errors) + len(stats.Clones) + len(stats.Waiting)
				mu.Unlock()

				if opts.OnProgress != nil {
					opts.OnProgress(r.URL, processed, len(repos))
				}
			}
		}(group)
	}

	wg.Wait()

	if reconciled, err := cache.ReconcileVersions(); err != nil {
		log.Warn("reconcile versions failed", "error", err)
	} else if reconciled > 0 {
		log.Debug("reconciled version records", "count", reconciled)
	}

	// Refresh planner stats after a fetch cycle so subsequent reads (timeline,
	// search) get accurate row-count estimates for the new data.
	if err := cache.RunAnalyze(); err != nil {
		log.Debug("post-fetch ANALYZE failed", "error", err)
	}

	log.Info("fetch complete", "repos", stats.Repositories, "items", stats.Items, "errors", len(stats.Errors), "duration_ms", time.Since(start).Milliseconds())
	return ws, result.Ok(stats)
}

// StoreDir returns the directory that holds the objects of an identity: its clone when a workspace of the cache writes its rows, else its store.
func StoreDir(ws gitmsg.Workspace, cacheDir string, identity protocol.RepoID) string {
	if cloneDir := WorkspaceClone(ws, identity); cloneDir != "" {
		return cloneDir
	}
	return storage.GetStorageDir(cacheDir, identity)
}

// repositoryError gives the error of one repository as one line with no user information of an address.
func repositoryError(repoURL protocol.RepoID, err error) Error {
	return Error{Repository: repoURL, Error: result.OneLine(protocol.TextWithoutUserInformation(err.Error()))}
}

// FetchRepository fetches a followed repository's history, keyed by the identity of the address; the address serves a new clone only.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string, processors []CommitProcessor, hooks []PostFetchHook) result.Result[Stats] {
	if branch == "" {
		branch = "main"
	}

	repoURL := protocol.IdentityOf(address)
	count, cloneDir, err := fetchRepository(ws, cacheDir, repoURL, address, false, branch, true, "", "", processors, hooks)
	if errors.Is(err, errNoAnswer) {
		return result.Ok(Stats{Items: count, Errors: []Error{repositoryError(repoURL, err)}})
	}
	if err != nil {
		return result.ErrWithDetails[Stats]("FETCH_ERROR", "fetch repository", err)
	}
	if cloneDir != "" {
		return result.Ok(Stats{Clones: withEntry(nil, repoURL, cloneDir)})
	}

	clearNoAnswer(repoURL)
	return result.Ok(Stats{
		Repositories: 1,
		Items:        count,
	})
}

// FetchRepositoryRange fetches a repository within a date range (for pagination), keyed by the identity of the address; the address serves a new clone only.
func FetchRepositoryRange(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch, since, before string, processors []CommitProcessor, hooks []PostFetchHook) result.Result[Stats] {
	if branch == "" {
		branch = "main"
	}

	repoURL := protocol.IdentityOf(address)
	count, cloneDir, err := fetchRepository(ws, cacheDir, repoURL, address, false, branch, false, since, before, processors, hooks)
	if err != nil {
		return result.ErrWithDetails[Stats]("FETCH_ERROR", "fetch repository", err)
	}
	if cloneDir != "" {
		return result.Ok(Stats{Clones: withEntry(nil, repoURL, cloneDir)})
	}

	return result.Ok(Stats{
		Repositories: 1,
		Items:        count,
	})
}

// fetchRepository clones or updates a repository and processes its commits, and returns the count with the error of a failed network fetch, after it read the store; setRemote is true when the caller owns the address. A repository whose rows a workspace of the cache writes is not fetched: it gives the clone directory, and the hooks read the clone; after a failed network fetch no hook runs.
func fetchRepository(ws gitmsg.Workspace, cacheDir string, repoURL protocol.RepoID, address protocol.Address, setRemote bool, branch string, isFollowed bool, defaultSince, defaultBefore string, processors []CommitProcessor, hooks []PostFetchHook) (int, string, error) {
	if cloneDir := WorkspaceClone(ws, repoURL); cloneDir != "" {
		log.Info("read a repository from its clone in this cache", "repo", repoURL, "clone", cloneDir)
		runHooks(ws, hooks, cloneDir, repoURL, branch)
		return 0, cloneDir, nil
	}
	// The gate empties after the last write, so a clone that syncs during this fetch compares each row that it marked.
	defer openWorkspaceGate(repoURL)
	storageDir, err := storage.EnsureRepository(cacheDir, repoURL, address, branch, &storage.EnsureOptions{
		IsPersistent: isFollowed,
		SetRemote:    setRemote,
	})
	if err != nil {
		return 0, "", fmt.Errorf("ensure repository: %w", err)
	}
	if err := storage.FitFilter(storageDir, address); err != nil {
		log.Debug("fit partial clone filter", "url", repoURL, "error", err)
	}

	if err := cache.InsertRepository(cache.Repository{
		URL:         repoURL,
		Branch:      branch,
		StoragePath: storageDir,
	}); err != nil {
		log.Debug("insert repository to cache failed", "url", repoURL, "error", err)
	}

	meta, err := cache.GetRepositoryFetchMeta(repoURL)
	if err != nil {
		return 0, "", fmt.Errorf("get fetch meta: %w", err)
	}

	// storage.FetchRepository pulls all gitmsg/* refs regardless of `branch`,
	// so git log --all returns commits across multiple branches. Always use
	// per-commit branch tracking so each commit lands under its actual refname.
	var count int
	var fetchErr error
	if isFollowed {
		shallow, shallowErr := storage.IsShallow(storageDir)
		if shallowErr != nil {
			return 0, "", fmt.Errorf("read shallow state: %w", shallowErr)
		}
		var since *time.Time
		switch {
		case shallow:
			// A followed repository has its full history, so a shallow store is fetched in full again, also with no fetched row.
			if err := storage.FetchRepository(storageDir, branch, &storage.FetchOptions{Unshallow: true}); err != nil {
				// A transport that refuses a shallow request, such as dumb http, still gives the new commits to a plain fetch.
				log.Warn("unshallow fetch failed, fetching the new commits only", "url", repoURL, "error", err)
				if err := storage.FetchRepository(storageDir, branch, nil); err != nil {
					fetchErr = fmt.Errorf("fetch shallow store: %w: %w", errNoAnswer, transferError{err})
				}
			}
			if shallow, err = storage.IsShallow(storageDir); err != nil {
				return 0, "", fmt.Errorf("read shallow state: %w", err)
			}
		case !meta.HasCommits:
			// A plain fetch keeps a complete store complete, so the stale mark reads the full history.
			if err := storage.FetchRepository(storageDir, branch, nil); err != nil {
				fetchErr = fmt.Errorf("fetch full: %w", transferError{err})
			}
		default:
			// A plain fetch of a complete store brings only the new objects, and the store stays complete.
			if err := storage.FetchRepository(storageDir, branch, nil); err != nil {
				fetchErr = fmt.Errorf("fetch: %w: %w", errNoAnswer, transferError{err})
			}
			since = sinceWithOverlap(meta.NewestCommitTime)
		}
		count, err = fetchAllBranches(storageDir, repoURL, branch, since, !shallow, processors)
	} else {
		fetchOpts := &storage.FetchOptions{Since: defaultSince}
		if err := storage.FetchRepository(storageDir, branch, fetchOpts); err != nil {
			return 0, "", fmt.Errorf("fetch window: %w", err)
		}
		count, err = fetch30DayWindow(ws, storageDir, repoURL, branch, defaultSince, defaultBefore, processors)
	}
	// A store that cannot be read is a hard error, also after a network failure.
	if err != nil && fetchErr != nil {
		return 0, "", fmt.Errorf("%s: %w", fetchErr, err)
	}
	if err != nil {
		return 0, "", err
	}

	// A failed network fetch keeps the last fetch time, so the time says when the remote last answered.
	if fetchErr == nil {
		if err := cache.UpdateRepositoryLastFetch(repoURL); err != nil {
			log.Debug("update last fetch failed", "url", repoURL, "error", err)
		}
	}
	// A hook reads the lists of the store as all its lists, so a store that a failed fetch left partial is not given to it.
	if fetchErr == nil {
		runHooks(ws, hooks, storageDir, repoURL, branch)
	}
	identity.CheckRepository(storageDir, repoURL)
	return count, "", fetchErr
}

// openWorkspaceGate deletes the gate of the workspace sync of an identity, so the next sync of a clone compares each row; an identity with no gate costs one statement.
func openWorkspaceGate(repoURL protocol.RepoID) {
	if err := cache.DeleteSyncTip(workspaceTipKey(repoURL)); err != nil {
		log.Debug("empty the gate of the workspace sync", "repo", repoURL, "error", err)
	}
}

// sinceWithOverlap returns the newest cached commit time less a minute, the overlap that keeps a same-second commit in; the repeats cost an insert-ignore.
func sinceWithOverlap(newest time.Time) *time.Time {
	start := newest.Add(-time.Minute)
	return &start
}

// fetchAllBranches processes commits with per-commit branch tracking, from since when it is set, and reads the commits with no row and marks stale only from a complete store; it writes no fetch range.
func fetchAllBranches(storageDir string, repoURL protocol.RepoID, fallbackBranch string, since *time.Time, complete bool, processors []CommitProcessor) (int, error) {
	gitCommits, err := git.GetCommits(storageDir, &git.GetCommitsOptions{All: true, Since: since})
	if err != nil {
		return 0, fmt.Errorf("get commits: %w", err)
	}
	count, err := processAllBranchCommits(storageDir, gitCommits, repoURL, fallbackBranch, processors)
	if err != nil {
		return 0, err
	}
	// A commit that a shallow store does not hold is not known to be gone.
	if !complete {
		log.Debug("skip stale mark of a shallow store", "repo", repoURL)
	} else if liveHashes, err := git.GetAllCommitHashes(storageDir); err != nil {
		log.Warn("list live commits", "error", err, "repo", repoURL)
	} else if staled, err := cache.MarkCommitsStaleByRepo(repoURL, liveHashes); err != nil {
		log.Warn("mark stale commits", "error", err, "repo", repoURL)
	} else {
		if staled > 0 {
			log.Debug("marked stale commits", "repo", repoURL, "count", staled)
		}
		// The time read misses a commit with an older committer time, so a read from a time also reads each commit with no row.
		if since != nil {
			late, err := fetchMissingCommits(storageDir, repoURL, fallbackBranch, liveHashes, processors)
			if err != nil {
				log.Warn("read missing commits", "error", err, "repo", repoURL)
			}
			count += late
		}
	}
	return count, nil
}

// fetchMissingCommits reads by hash each commit of the walk that the repository has no fetched row of, under the ref that the walk gives it; it runs after the stale mark.
func fetchMissingCommits(storageDir string, repoURL protocol.RepoID, fallbackBranch string, liveHashes map[string]bool, processors []CommitProcessor) (int, error) {
	missing, err := missingHashes(repoURL, liveHashes)
	if err != nil || len(missing) == 0 {
		return 0, err
	}
	sources, err := git.GetCommitSources(storageDir)
	if err != nil {
		return 0, err
	}
	var commits []git.Commit
	for start := 0; start < len(missing); start += noWalkLimit {
		read, err := git.GetCommits(storageDir, &git.GetCommitsOptions{Hashes: missing[start:min(start+noWalkLimit, len(missing))]})
		if err != nil {
			return 0, err
		}
		for k := range read {
			read[k].Refname = sources[read[k].Hash]
		}
		commits = append(commits, read...)
	}
	if len(commits) < len(missing) {
		read := make(map[string]bool, len(commits))
		for _, c := range commits {
			read[c.Hash] = true
		}
		var unread []string
		for _, h := range missing {
			if !read[h] {
				unread = append(unread, h)
			}
		}
		log.Warn("commits with no row cannot be read, each fetch reads them again", "repo", repoURL, "count", len(unread), "first", unread[:min(5, len(unread))])
	}
	log.Debug("read missing commits", "repo", repoURL, "missing", len(missing), "read", len(commits))
	return processAllBranchCommits(storageDir, commits, repoURL, fallbackBranch, processors)
}

// missingHashes returns the live hashes that the repository has no fetched row of; a count of the live rows that is not lower reads no hash.
func missingHashes(repoURL protocol.RepoID, liveHashes map[string]bool) ([]string, error) {
	// After the stale mark only a live hash has a live row, so an equal count means that no commit is missing.
	if live, err := cache.CountLiveCommitsByRepo(repoURL); err != nil || live >= len(liveHashes) {
		return nil, err
	}
	return cache.FilterUnfetchedCommitsByRepo(repoURL, slices.Collect(maps.Keys(liveHashes)))
}

// fetch30DayWindow retrieves commits within a specified date range; a range with no end ends at the UTC date of the command.
func fetch30DayWindow(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, branch, since, before string, processors []CommitProcessor) (int, error) {
	sinceTime, _ := time.Parse("2006-01-02", since)
	opts := &git.GetCommitsOptions{
		All:   true,
		Since: &sinceTime,
	}
	if before != "" {
		beforeTime, _ := time.Parse("2006-01-02", before)
		opts.Until = &beforeTime
	}
	gitCommits, err := git.GetCommits(storageDir, opts)
	if err != nil {
		return 0, fmt.Errorf("get commits: %w", err)
	}
	count, err := processAllBranchCommits(storageDir, gitCommits, repoURL, branch, processors)
	if err != nil {
		return 0, err
	}
	endDate := before
	if endDate == "" {
		endDate = ws.Today
	}
	if rangeID, err := cache.InsertFetchRange(repoURL, since, endDate); err == nil {
		if err := cache.UpdateFetchRangeStatus(rangeID, "complete", count, ""); err != nil {
			log.Debug("update fetch range status", "error", err, "rangeID", rangeID)
		}
	}
	return count, nil
}

// DedupeRepos removes duplicate repositories from the list by URL and branch.
func DedupeRepos(repos []RepoInfo) []RepoInfo {
	seen := make(map[string]bool)
	deduped := make([]RepoInfo, 0, len(repos))
	for _, r := range repos {
		key := string(r.URL) + "#" + r.Branch
		if !seen[key] {
			seen[key] = true
			deduped = append(deduped, r)
		}
	}
	return deduped
}

// groupByIdentity groups the repositories by identity, in the order of the first of each.
func groupByIdentity(repos []RepoInfo) [][]RepoInfo {
	index := map[protocol.RepoID]int{}
	var groups [][]RepoInfo
	for _, r := range repos {
		i, ok := index[r.URL]
		if !ok {
			i = len(groups)
			index[r.URL] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], r)
	}
	return groups
}

// runHooks executes all post-fetch hooks for a repository.
func runHooks(ws gitmsg.Workspace, hooks []PostFetchHook, storageDir string, repoURL protocol.RepoID, branch string) {
	for _, hook := range hooks {
		hook(ws, storageDir, repoURL, branch)
	}
}
