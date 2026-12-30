// fetch.go - The fetch sequence every thin client runs: processor lists, forks, the workspace sync and the memo tiers.
package client

import (
	"maps"
	"slices"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// FetchOptions controls one run of Fetch.
type FetchOptions struct {
	ListID           string
	Parallel         int
	FetchAllBranches bool
	NoWait           bool // asks also a remote that did not answer before
	OnProgress       func(repoURL protocol.RepoID, processed, total int)
}

// Fetch runs the one sequence: subscribed repositories, registered forks, the workspace, then the memo tiers; it returns the workspace value after the state refs, with which the caller delivers the new events.
func Fetch(ws gitmsg.Workspace, cacheDir string, opts FetchOptions) (gitmsg.Workspace, fetch.Result, fetch.Stats) {
	ws, result := social.Fetch(ws, cacheDir, &social.FetchOptions{
		Options: fetch.Options{
			Parallel:         opts.Parallel,
			FetchAllBranches: opts.FetchAllBranches,
			NoWait:           opts.NoWait,
			OnProgress:       opts.OnProgress,
			WorkspaceSyncs:   WorkspaceSyncs(),
		},
		ListID:          opts.ListID,
		ExtraProcessors: extraProcessors(),
		ExtraHooks:      review.PostFetchHooks(),
	})
	forkStats := FetchForks(ws, cacheDir, opts.NoWait)
	recordNoAnswers(ws, result.Data, forkStats)
	if err := SyncWorkspace(ws); err != nil {
		log.Debug("workspace sync failed", "error", err)
	}
	if err := memo.SyncAllTierReposToCache(ws); err != nil {
		log.Debug("memo tier sync failed", "error", err)
	}
	return ws, result, forkStats
}

// recordNoAnswers records each remote whose transfer failed in the member pass or the fork pass of one fetch and that answered in neither; with no answer of any remote it records none, because the network of the machine can be down.
func recordNoAnswers(ws gitmsg.Workspace, members, forks fetch.Stats) {
	answered := slices.Concat(members.Answered, forks.Answered)
	if len(answered) == 0 {
		return
	}
	failed := map[protocol.RepoID]string{}
	maps.Copy(failed, forks.Unanswered)
	maps.Copy(failed, members.Unanswered)
	for repoURL, errorText := range failed {
		if slices.Contains(answered, repoURL) {
			continue
		}
		if err := cache.RecordNoAnswer(repoURL, errorText, ws.Now); err != nil {
			log.Warn("record a remote that does not answer", "repo", repoURL, "error", err)
		}
	}
}

// FetchRepository fetches one repository's history from its address with every processor and hook.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) fetch.Result {
	res := fetch.FetchRepository(ws, cacheDir, address, branch, processors(), hooks())
	closeFetch()
	return res
}

// FetchRepositoryRange fetches one repository from its address inside a date window, for pagination.
func FetchRepositoryRange(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch, since, before string) fetch.Result {
	res := fetch.FetchRepositoryRange(ws, cacheDir, address, branch, since, before, processors(), hooks())
	closeFetch()
	return res
}

// FetchForks fetches every registered fork of the value with the full processor set, then
// backfills any extension items row dedup missed. They are paired in one call:
// dedup skips a fork commit already in core_commits, so its extension row would
// never be written.
func FetchForks(ws gitmsg.Workspace, cacheDir string, noWait bool) fetch.Stats {
	procs := processors()
	stats := fetch.FetchForks(ws, cacheDir, procs, review.OpenForkHeads(ws), noWait)
	fetch.BackfillExtensionItems(backfillRepos(ws), backfillSpecs(), procs)
	// Link any just-fetched fork edits to their canonicals so proposals attach.
	if _, err := cache.ReconcileVersions(); err != nil {
		log.Warn("reconcile versions failed", "error", err)
	}
	// A pull request first seen in this pass gets its head now, so the next push can publish it.
	review.FetchMissingForkHeads(ws, cacheDir, stats.Answered)
	// The hook of the origin fetch ran before the fork rows, so a new fork pull request gets its observations here.
	review.RefreshBranchObservations(ws)
	return stats
}

// SyncWorkspace ingests the workspace into the cache and returns when it is current.
func SyncWorkspace(ws gitmsg.Workspace) error {
	err := fetch.SyncWorkspace(ws, WorkspaceSyncs())
	social.SyncWorkspaceLists(ws)
	closeFetch()
	return err
}

// SyncWorkspaceLocal ingests the workspace without the network identity backfill.
func SyncWorkspaceLocal(ws gitmsg.Workspace) (bool, error) {
	changed, err := fetch.SyncWorkspaceLocal(ws, WorkspaceSyncs())
	social.SyncWorkspaceLists(ws)
	if changed {
		closeFetch()
	}
	return changed, err
}

// SyncWorkspaceQuick ingests the most recent workspace commits and returns.
func SyncWorkspaceQuick(ws gitmsg.Workspace) error {
	err := fetch.SyncWorkspaceQuick(ws, WorkspaceSyncs())
	social.SyncWorkspaceLists(ws)
	return err
}

// SyncWorkspaceContinue ingests the commits older than the quick pass, reporting progress per chunk.
func SyncWorkspaceContinue(ws gitmsg.Workspace, onProgress func(fetch.SyncProgress)) error {
	err := fetch.SyncWorkspaceContinue(ws, WorkspaceSyncs(), onProgress)
	social.SyncWorkspaceLists(ws)
	closeFetch()
	return err
}

// closeFetch ends each fetch: it writes the version row of an edit that came before its original, then recounts the social interactions.
func closeFetch() {
	if _, err := cache.ReconcileVersions(); err != nil {
		log.Warn("reconcile versions failed", "error", err)
	}
	if err := social.RecountAllInteractions(); err != nil {
		log.Warn("recount interactions failed", "error", err)
	}
}

// SyncWorkspaceOrigin refreshes the workspace from its own origin, ingests its commits, and returns the workspace value after the state refs.
func SyncWorkspaceOrigin(ws gitmsg.Workspace, opts *fetch.Options) (gitmsg.Workspace, string, fetch.Stats) {
	withSyncs := fetch.Options{}
	if opts != nil {
		withSyncs = *opts
	}
	withSyncs.WorkspaceSyncs = WorkspaceSyncs()
	ws, originURL, stats := fetch.SyncWorkspaceOrigin(ws, &withSyncs, hooks())
	social.SyncWorkspaceLists(ws)
	closeFetch()
	return ws, string(originURL), stats
}

// BackfillWorkspaceIdentity extracts signer keys for the workspace and verifies their bindings.
func BackfillWorkspaceIdentity(ws gitmsg.Workspace) {
	fetch.BackfillWorkspaceIdentity(ws)
}

// processors returns every extension's commit processors plus the notification ones.
func processors() []fetch.CommitProcessor {
	return append(extraProcessors(), social.Processors()...)
}

// extraProcessors returns the processor set without social, which social.Fetch adds itself.
func extraProcessors() []fetch.CommitProcessor {
	procs := append(pm.Processors(), review.Processors()...)
	procs = append(procs, memo.Processors()...)
	procs = append(procs, release.Processors()...)
	return append(procs, notifications.MentionProcessor(), notifications.TrailerProcessor())
}

// hooks returns the post-fetch hooks every fetch runs.
func hooks() []fetch.PostFetchHook {
	return append(social.Hooks(), review.PostFetchHooks()...)
}

// WorkspaceSyncs returns the workspace sync of every extension, social first.
func WorkspaceSyncs() []fetch.WorkspaceSyncFunc {
	return []fetch.WorkspaceSyncFunc{
		social.SyncWorkspaceBatch,
		pm.SyncWorkspaceBatch,
		review.SyncWorkspaceBatch,
		release.SyncWorkspaceBatch,
		memo.SyncWorkspaceBatch,
		fetch.ProcessorSync([]fetch.CommitProcessor{notifications.MentionProcessor(), notifications.TrailerProcessor()}),
	}
}

// backfillSpecs enumerates the extension items tables the post-fetch backfill scans.
func backfillSpecs() []fetch.ExtBackfillSpec {
	return []fetch.ExtBackfillSpec{
		social.BackfillSpec(),
		pm.BackfillSpec(),
		release.BackfillSpec(),
		review.BackfillSpec(),
		memo.BackfillSpec(),
	}
}

// backfillRepos returns the workspace URL plus every registered fork URL, the
// set whose cached commits may carry an orphaned extension row.
func backfillRepos(ws gitmsg.Workspace) []protocol.RepoID {
	repos := make([]protocol.RepoID, 0, 8)
	if ws.RepoURL != "" {
		repos = append(repos, ws.RepoURL)
	}
	return append(repos, ws.Forks...)
}
