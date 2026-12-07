// fetch.go - The fetch sequence every thin client runs: processor lists, forks, the workspace sync and the memo tiers.
package client

import (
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
	OnProgress       func(repoURL protocol.RepoID, processed, total int)
}

// Fetch runs the one sequence: subscribed repositories, registered forks, the workspace, then the memo tiers; it returns the workspace value after the state refs, with which the caller delivers the new events.
func Fetch(ws gitmsg.Workspace, cacheDir string, opts FetchOptions) (gitmsg.Workspace, fetch.Result, fetch.Stats) {
	ws, result := social.Fetch(ws, cacheDir, &social.FetchOptions{
		ListID:           opts.ListID,
		Parallel:         opts.Parallel,
		FetchAllBranches: opts.FetchAllBranches,
		ExtraProcessors:  extraProcessors(),
		ExtraHooks:       review.PostFetchHooks(),
		WorkspaceSyncs:   workspaceSyncs(),
		OnProgress:       opts.OnProgress,
	})
	forkStats := FetchForks(ws, cacheDir)
	if err := SyncWorkspace(ws); err != nil {
		log.Debug("workspace sync failed", "error", err)
	}
	if err := memo.SyncAllTierReposToCache(ws); err != nil {
		log.Debug("memo tier sync failed", "error", err)
	}
	return ws, result, forkStats
}

// FetchRepository fetches one repository's history from its address with every processor and hook.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) fetch.Result {
	res := fetch.FetchRepository(ws, cacheDir, address, branch, processors(), hooks())
	recountSocialInteractions()
	return res
}

// FetchRepositoryRange fetches one repository from its address inside a date window, for pagination.
func FetchRepositoryRange(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch, since, before string) fetch.Result {
	res := fetch.FetchRepositoryRange(ws, cacheDir, address, branch, since, before, processors(), hooks())
	recountSocialInteractions()
	return res
}

// FetchForks fetches every registered fork of the value with the full processor set, then
// backfills any extension items row dedup missed. They are paired in one call:
// dedup skips a fork commit already in core_commits, so its extension row would
// never be written.
func FetchForks(ws gitmsg.Workspace, cacheDir string) fetch.Stats {
	procs := processors()
	stats := fetch.FetchForks(ws, cacheDir, procs, review.OpenForkHeads(ws))
	fetch.BackfillExtensionItems(backfillRepos(ws), backfillSpecs(), procs)
	// Link any just-fetched fork edits to their canonicals so proposals attach.
	_, _ = cache.ReconcileVersions()
	// A pull request first seen in this pass gets its head now, so the next push can publish it.
	review.FetchMissingForkHeads(ws, cacheDir)
	// The hook of the origin fetch ran before the fork rows, so a new fork pull request gets its observations here.
	review.RefreshBranchObservations(ws)
	return stats
}

// SyncWorkspace ingests the workspace into the cache and returns when it is current.
func SyncWorkspace(ws gitmsg.Workspace) error {
	err := fetch.SyncWorkspace(ws, workspaceSyncs())
	social.SyncWorkspaceLists(ws)
	recountSocialInteractions()
	return err
}

// SyncWorkspaceLocal ingests the workspace without the network identity backfill.
func SyncWorkspaceLocal(ws gitmsg.Workspace) (bool, error) {
	changed, err := fetch.SyncWorkspaceLocal(ws, workspaceSyncs())
	social.SyncWorkspaceLists(ws)
	if changed {
		recountSocialInteractions()
	}
	return changed, err
}

// SyncWorkspaceQuick ingests the most recent workspace commits and returns.
func SyncWorkspaceQuick(ws gitmsg.Workspace) error {
	err := fetch.SyncWorkspaceQuick(ws, workspaceSyncs())
	social.SyncWorkspaceLists(ws)
	return err
}

// SyncWorkspaceContinue ingests the commits older than the quick pass, reporting progress per chunk.
func SyncWorkspaceContinue(ws gitmsg.Workspace, onProgress func(fetch.SyncProgress)) error {
	err := fetch.SyncWorkspaceContinue(ws, workspaceSyncs(), onProgress)
	social.SyncWorkspaceLists(ws)
	recountSocialInteractions()
	return err
}

// recountSocialInteractions refreshes the interaction counters after a pass
// that may have marked commits stale; the counters count only live items, and
// no recount runs inside core/fetch, which cannot see the social extension.
func recountSocialInteractions() {
	if err := social.RecountAllInteractions(); err != nil {
		log.Debug("recount interactions failed", "error", err)
	}
}

// SyncWorkspaceOrigin refreshes the workspace from its own origin, ingests its commits, and returns the workspace value after the state refs.
func SyncWorkspaceOrigin(ws gitmsg.Workspace, opts *fetch.Options) (gitmsg.Workspace, string, fetch.Stats) {
	withSyncs := fetch.Options{}
	if opts != nil {
		withSyncs = *opts
	}
	withSyncs.WorkspaceSyncs = workspaceSyncs()
	ws, originURL, stats := fetch.SyncWorkspaceOrigin(ws, &withSyncs, hooks())
	social.SyncWorkspaceLists(ws)
	recountSocialInteractions()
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

// workspaceSyncs returns the workspace sync of every extension, social first.
func workspaceSyncs() []fetch.WorkspaceSyncFunc {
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
