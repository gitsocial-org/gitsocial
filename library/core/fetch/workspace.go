// workspace.go - Workspace sync: the cache follows the home branch of each commit, with a ref gate and parallel extension processing
package fetch

import (
	"fmt"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// firstPageLimit is how many recent commits of each stable branch the quick pass loads: one page of the timeline.
const firstPageLimit = 100

// ingestChunkSize is how many commits one ingest of the sync takes, with one progress report after each.
const ingestChunkSize = 10000

// noWalkLimit is how many missing commits of a branch are read by hash, and how many hashes one read takes; above it the branch is walked as a range.
const noWalkLimit = 500

// homeMarker prefixes a sync tip written by the home sync, so a tip from older code earns one sync that repairs its rows.
const homeMarker = "home\x00"

// WorkspaceSyncFunc processes pre-fetched workspace commits for one extension, which resolves its own branch.
type WorkspaceSyncFunc func(ws gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, defaultBranch string)

// workspaceSyncContext bundles the resolved state of one sync: the gate string, the branches, and the last tips of the stable branches on the fast path.
type workspaceSyncContext struct {
	ws            gitmsg.Workspace
	repoURL       protocol.RepoID
	defaultBranch string
	procs         []WorkspaceSyncFunc
	combinedTip   string
	tipKey        string
	stable        []homeBranch
	code          []homeBranch
	since         map[string][]string
	recordClone   bool
}

// resolveWorkspaceSyncContext gathers the per-sync state, or returns nil when the walked refs match the last full sync.
func resolveWorkspaceSyncContext(ws gitmsg.Workspace, procs []WorkspaceSyncFunc) (*workspaceSyncContext, error) {
	repoURL := ws.RepoURL
	// A failed listing stops the sync: with no branches, the finalize would mark each row stale.
	combinedTip, err := listHomeRefs(ws)
	if err != nil {
		return nil, err
	}
	tipKey := workspaceTipKey(repoURL)
	persisted, err := cache.GetSyncTip(tipKey)
	recordClone, firstFact := workspaceCloneFact(ws)
	// The first fact of a clone opens the gate one time, so the rows that a fetch of its origin marked stale are compared again.
	if firstFact {
		persisted = ""
	}
	if err == nil && persisted == homeMarker+combinedTip {
		if recordClone {
			recordWorkspaceClone(ws)
		}
		return nil, nil
	}

	_ = cache.InsertRepository(cache.Repository{URL: repoURL, Branch: "*", StoragePath: ws.Dir})

	stable, code := parseHomeRefs(combinedTip)
	ctx := &workspaceSyncContext{
		ws:            ws,
		repoURL:       repoURL,
		defaultBranch: "main",
		procs:         procs,
		combinedTip:   combinedTip,
		tipKey:        tipKey,
		stable:        stable,
		code:          code,
		recordClone:   recordClone,
	}
	if name := defaultOfStable(stable); name != "" {
		ctx.defaultBranch = name
	}
	// The fast path needs a tip that this sync wrote and a cache that still has its rows.
	if lastGate, ok := strings.CutPrefix(persisted, homeMarker); ok {
		if meta, merr := cache.GetRepositoryFetchMeta(repoURL); merr == nil && meta.HasCommits {
			ctx.since = stableSince(ws, lastGate, stable)
		}
	}
	return ctx, nil
}

// workspaceTipKey returns the key of the gate of the workspace sync of an identity.
func workspaceTipKey(repoURL protocol.RepoID) string {
	return "workspace:" + string(repoURL)
}

// workspaceCloneKey returns the key of the fact that names the clone whose sync writes the rows of an identity.
func workspaceCloneKey(repoURL protocol.RepoID) string {
	return "workspace-dir:" + string(repoURL)
}

// workspaceCloneFact reports whether the clone fact of a workspace with a remote is not its common git directory, and whether the identity has no fact yet.
func workspaceCloneFact(ws gitmsg.Workspace) (bool, bool) {
	if ws.Address == "" {
		return false, false
	}
	stored, err := cache.GetSyncTip(workspaceCloneKey(ws.RepoURL))
	if err == nil && stored == ws.CommonDir {
		return false, false
	}
	return true, stored == ""
}

// recordWorkspaceClone stores the common git directory of a workspace as the clone of its identity; only a pass that finishes calls it.
func recordWorkspaceClone(ws gitmsg.Workspace) {
	if err := cache.SetSyncTip(workspaceCloneKey(ws.RepoURL), ws.CommonDir); err != nil {
		log.Debug("record the clone of the workspace", "repo", ws.RepoURL, "error", err)
	}
}

// WorkspaceClone returns the common git directory of the clone of this cache whose sync writes the rows of an identity, else ""; a stored directory that is no longer that clone empties the fact.
func WorkspaceClone(ws gitmsg.Workspace, identity protocol.RepoID) string {
	if ws.Address != "" && identity == ws.RepoURL {
		return ws.CommonDir
	}
	key := workspaceCloneKey(identity)
	cloneDir, err := cache.GetSyncTip(key)
	if err != nil || cloneDir == "" {
		return ""
	}
	if clone := gitmsg.ReadWorkspace(cloneDir); clone.Repository && clone.RepoURL == identity && clone.CommonDir == cloneDir {
		return cloneDir
	}
	log.Info("the clone of a repository is gone, it is fetched from its address", "repo", identity, "clone", cloneDir)
	if err := cache.SetSyncTip(key, ""); err != nil {
		log.Debug("empty the clone fact", "repo", identity, "error", err)
	}
	return ""
}

// IngestWorkspaceCommits reads the commits of hashes from the workspace and stores each under branch through the ingest of the workspace sync, for a writer that makes many commits at once.
func IngestWorkspaceCommits(ws gitmsg.Workspace, branch string, hashes []string, procs []WorkspaceSyncFunc) error {
	for start := 0; start < len(hashes); start += noWalkLimit {
		batch := hashes[start:min(start+noWalkLimit, len(hashes))]
		commits, _, err := git.ReadCommits(ws.Dir, &git.GetCommitsOptions{Hashes: batch})
		if err != nil {
			return fmt.Errorf("read commits: %w", err)
		}
		if len(commits) != len(batch) {
			return fmt.Errorf("read commits: %d of %d", len(commits), len(batch))
		}
		for k := range commits {
			commits[k].Refname = localRefPrefix + branch
		}
		if err := ingestCommits(ws, branch, commits, procs); err != nil {
			return err
		}
	}
	return nil
}

// ingestCommits inserts git commits into the cache of the workspace and runs each extension sync against them; a commit with no branch in its refname takes defaultBranch.
func ingestCommits(ws gitmsg.Workspace, defaultBranch string, commits []git.Commit, procs []WorkspaceSyncFunc) error {
	if len(commits) == 0 {
		return nil
	}
	cacheCommits := make([]cache.Commit, 0, len(commits))
	for _, gc := range commits {
		branch := CleanRefname(gc.Refname)
		if branch == "" {
			branch = defaultBranch
		}
		cacheCommits = append(cacheCommits, cache.Commit{
			Hash:        gc.Hash,
			RepoURL:     ws.RepoURL,
			Branch:      branch,
			AuthorName:  gc.Author,
			AuthorEmail: gc.Email,
			Message:     gc.Message,
			Timestamp:   gc.Timestamp,
		})
	}
	// No extension row is written for a batch whose core rows are absent.
	if err := cache.InsertCommits(cacheCommits); err != nil {
		return fmt.Errorf("insert commits: %w", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		log.Warn("workspace sync reconcile failed", "error", err)
	}
	// Identity backfill runs in BackfillWorkspaceIdentity, off this path: it waits on forge round-trips.
	var wg sync.WaitGroup
	for _, proc := range procs {
		proc := proc
		wg.Add(1)
		go func() {
			defer wg.Done()
			proc(ws, commits, ws.RepoURL, defaultBranch)
		}()
	}
	wg.Wait()
	return nil
}

// SyncWorkspace brings the cache to the state of the workspace refs, then runs the identity backfill.
func SyncWorkspace(ws gitmsg.Workspace, procs []WorkspaceSyncFunc) error {
	if err := SyncWorkspaceContinue(ws, procs, nil); err != nil {
		return err
	}
	BackfillWorkspaceIdentity(ws)
	return nil
}

// SyncWorkspaceLocal runs the sync without the network identity backfill and reports whether the refs had changed.
func SyncWorkspaceLocal(ws gitmsg.Workspace, procs []WorkspaceSyncFunc) (bool, error) {
	ran, _, err := syncWorkspaceHomes(ws, procs, 0, nil)
	return ran, err
}

// BackfillWorkspaceIdentity extracts signer keys for the workspace, checks its waiting signatures and runs the domain pass of the workspace.
func BackfillWorkspaceIdentity(ws gitmsg.Workspace) {
	backfillRepoSignerKeys(ws.Dir, ws.RepoURL)
	resolveRepoWaiting(ws.Dir, ws.RepoURL)
	identity.CheckDomains(ws.RepoURL)
}

// SyncWorkspaceQuick processes the most recent firstPageLimit commits of each stable branch, with the originals of their edits, and returns, for callers that need a view to render.
func SyncWorkspaceQuick(ws gitmsg.Workspace, procs []WorkspaceSyncFunc) error {
	_, _, err := syncWorkspaceHomes(ws, procs, firstPageLimit, nil)
	return err
}

// SyncProgress is reported by SyncWorkspaceContinue with zero before the first chunk and after each chunk.
type SyncProgress struct {
	Processed int
	Total     int
}

// SyncWorkspaceContinue processes every missing commit in chunks, calling onProgress with zero before the first and after each one, and finalizes the sync.
func SyncWorkspaceContinue(ws gitmsg.Workspace, procs []WorkspaceSyncFunc, onProgress func(SyncProgress)) error {
	_, _, err := syncWorkspaceHomes(ws, procs, 0, onProgress)
	return err
}

// syncWorkspaceHomes inserts each commit that has no row under its home branch and reports whether it ran and how many it inserted; a limit makes it the quick pass, with no finalize.
func syncWorkspaceHomes(ws gitmsg.Workspace, procs []WorkspaceSyncFunc, limit int, onProgress func(SyncProgress)) (bool, int, error) {
	ctx, err := resolveWorkspaceSyncContext(ws, procs)
	if err != nil || ctx == nil {
		return false, 0, err
	}
	recordDeclines(gitmsg.ReadDeclines(ws.Dir, gitmsg.DeclinesRefPrefix))
	lists, err := stableHashes(ctx.ws, ctx.stable, ctx.since, limit)
	if err != nil {
		return true, 0, err
	}
	ordered, codeLists, err := codeHomes(ctx.ws, ctx.stable, ctx.code)
	if err != nil {
		return true, 0, err
	}
	branches := append(append([]homeBranch(nil), ctx.stable...), ordered...)
	lists = append(lists, codeLists...)
	missing := make([][]string, len(lists))
	var commits []git.Commit
	// A long list is read as a range walk of its branch; the short lists of all branches share the reads by hash.
	var byHash []string
	homeOf := make(map[string]string)
	for i, hashes := range lists {
		if missing[i], err = cache.FilterUnfetchedCommits(ctx.repoURL, branches[i].name, hashes); err != nil {
			return true, 0, err
		}
		if len(missing[i]) > noWalkLimit {
			commits = append(commits, walkHomeCommits(ctx, branches, i, missing[i], limit)...)
			continue
		}
		for _, hash := range missing[i] {
			byHash = append(byHash, hash)
			homeOf[hash] = branches[i].name
		}
	}
	for start := 0; start < len(byHash); start += noWalkLimit {
		read, rerr := git.GetCommits(ctx.ws.Dir, &git.GetCommitsOptions{Hashes: byHash[start:min(start+noWalkLimit, len(byHash))]})
		if rerr != nil {
			log.Debug("workspace sync read failed", "error", rerr)
		}
		for k := range read {
			read[k].Refname = localRefPrefix + homeOf[read[k].Hash]
		}
		commits = append(commits, read...)
	}
	// The quick pass reads the originals of its edits, so no edit of the first page is an orphan.
	if limit > 0 {
		originals, oerr := readEditOriginals(ctx, branches, codeLists, lists, commits)
		if oerr != nil {
			return true, 0, oerr
		}
		commits = append(originals, commits...)
	}
	// A report of zero before the first chunk lets a reader show the sync before a chunk ends.
	if onProgress != nil && len(commits) > 0 {
		onProgress(SyncProgress{Processed: 0, Total: len(commits)})
	}
	for start := 0; start < len(commits); start += ingestChunkSize {
		end := min(start+ingestChunkSize, len(commits))
		if err := ingestCommits(ctx.ws, ctx.defaultBranch, commits[start:end], ctx.procs); err != nil {
			log.Warn("workspace sync insert failed", "error", err)
		}
		if onProgress != nil {
			onProgress(SyncProgress{Processed: end, Total: len(commits)})
		}
	}
	if limit == 0 {
		finalizeWorkspaceSync(ctx, branches, lists, missing)
	}
	return true, len(commits), nil
}

// readEditOriginals reads each original of this repository that an edit of the quick pass names and the window does not have, under its home branch, so the first page shows each edited item.
func readEditOriginals(ctx *workspaceSyncContext, branches []homeBranch, codeLists, window [][]string, commits []git.Commit) ([]git.Commit, error) {
	inWindow := make(map[string]bool)
	for _, hashes := range window {
		for _, hash := range hashes {
			inWindow[hash] = true
		}
	}
	wanted := make(map[string]bool)
	for _, c := range commits {
		msg := protocol.ParseMessage(c.Message)
		if msg == nil {
			continue
		}
		if ref, ok := resolve.RefKey(msg.Header.Fields["edits"], ctx.repoURL); ok && ref.RepoURL == ctx.repoURL && !inWindow[ref.Hash] {
			wanted[ref.Hash] = true
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	full, err := stableHashes(ctx.ws, ctx.stable, ctx.since, 0)
	if err != nil {
		return nil, err
	}
	var byHash []string
	homeOf := make(map[string]string)
	// The home of an original is the branch whose full list has it; an original in no list is skipped.
	for i, hashes := range append(full, codeLists...) {
		var found []string
		for _, hash := range hashes {
			if wanted[hash] {
				found = append(found, hash)
				delete(wanted, hash)
			}
		}
		missing, err := cache.FilterUnfetchedCommits(ctx.repoURL, branches[i].name, found)
		if err != nil {
			return nil, err
		}
		for _, hash := range missing {
			byHash = append(byHash, hash)
			homeOf[hash] = branches[i].name
		}
	}
	var originals []git.Commit
	for start := 0; start < len(byHash); start += noWalkLimit {
		read, rerr := git.GetCommits(ctx.ws.Dir, &git.GetCommitsOptions{Hashes: byHash[start:min(start+noWalkLimit, len(byHash))]})
		if rerr != nil {
			log.Debug("workspace sync read of originals failed", "error", rerr)
		}
		for k := range read {
			read[k].Refname = localRefPrefix + homeOf[read[k].Hash]
		}
		originals = append(originals, read...)
	}
	return originals, nil
}

// walkHomeCommits reads the missing commits of one branch as a range walk and gives each the branch as its refname.
func walkHomeCommits(ctx *workspaceSyncContext, branches []homeBranch, i int, missing []string, limit int) []git.Commit {
	branch := branches[i]
	// A stable branch excludes the stable branches before it; a code branch excludes each stable branch.
	exclude := branchRefs(ctx.stable)
	if i < len(ctx.stable) {
		exclude = append(branchRefs(ctx.stable[:i]), ctx.since[branch.name]...)
	} else {
		limit = 0
	}
	walked, err := git.GetCommits(ctx.ws.Dir, &git.GetCommitsOptions{
		Branch: branch.refs[0], IncludeRefs: branch.refs[1:], Exclude: exclude, Limit: limit,
	})
	if err != nil {
		log.Debug("workspace sync walk failed", "error", err, "branch", branch.name)
	}
	commits := filterCommitsByHash(walked, missing)
	for k := range commits {
		commits[k].Refname = localRefPrefix + branch.name
	}
	return commits
}

// filterCommitsByHash keeps the commits whose hash is in the given set.
func filterCommitsByHash(commits []git.Commit, keep []string) []git.Commit {
	set := make(map[string]bool, len(keep))
	for _, h := range keep {
		set[h] = true
	}
	kept := make([]git.Commit, 0, len(keep))
	for _, c := range commits {
		if set[c.Hash] {
			kept = append(kept, c)
		}
	}
	return kept
}

// finalizeWorkspaceSync marks each row stale whose branch is not the home of its commit, and records the sync tip.
func finalizeWorkspaceSync(ctx *workspaceSyncContext, branches []homeBranch, lists, missing [][]string) {
	// The tip advances only when every commit has its home row, so a failed read retries on the next sync.
	homes := make(map[string]string)
	for i, hashes := range lists {
		name := branches[i].name
		if len(missing[i]) > 0 {
			left, err := cache.FilterUnfetchedCommits(ctx.repoURL, name, missing[i])
			if err != nil || len(left) > 0 {
				log.Warn("sync finalize skipped, rows missing", "repo", ctx.repoURL, "branch", name, "missing", len(left), "error", err)
				return
			}
		}
		for _, hash := range hashes {
			homes[hash] = name
		}
	}
	// A ref that moved during the sync has rows this home map does not know; the next sync finalizes.
	if now, err := listHomeRefs(ctx.ws); err != nil || now != ctx.combinedTip {
		return
	}
	// On the fast path a stable branch only grew, so its rows stay live and are not read.
	var settled []string
	if ctx.since != nil {
		for _, branch := range ctx.stable {
			settled = append(settled, branch.name)
		}
	}
	if _, err := cache.MarkCommitsStaleByHome(ctx.repoURL, homes, settled); err != nil {
		log.Warn("mark stale commits", "error", err, "repo", ctx.repoURL)
	}
	_ = cache.SetSyncTip(ctx.tipKey, homeMarker+ctx.combinedTip)
	if ctx.recordClone {
		recordWorkspaceClone(ctx.ws)
	}
}
