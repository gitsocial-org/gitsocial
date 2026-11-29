// sync.go - Memo extension cache sync and fetch processing
package memo

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits from the memo branch.
func SyncWorkspaceBatch(_ gitmsg.Workspace, commits []git.Commit, repoURL, _ string) {
	ProcessWorkspaceBatch(commits, repoURL, MemoBranch)
}

// Processors returns the commit processors for the memo extension. Wired into
// the followed-repo fetch path so inherited/external memos populate memo_items
// (the workspace WorkspaceSyncFunc only covers the workspace itself).
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processMemoCommit}
}

// BackfillSpec describes how the post-fetch backfill detects memo commits
// whose memo_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "memo", ItemsTable: "memo_items"}
}

// SyncTierRepoToCache reads gitmsg/memo from a bare tier repo (personal or
// session) and indexes its commits under repo_url = `local:<path>`.
func SyncTierRepoToCache(repoPath string) error {
	if repoPath == "" || !git.BareRepoExists(repoPath) {
		return nil
	}
	repoURL := LocalRepoURL(repoPath)
	commits, err := git.GetCommits(repoPath, &git.GetCommitsOptions{Branch: MemoBranch})
	if err != nil {
		// Branch may not exist yet on a freshly-init'd repo.
		return nil
	}
	return indexCommits(repoURL, MemoBranch, commits)
}

// SyncAllTierReposToCache syncs the personal repo and each session repo of the workspace; the workspace tier arrives through the workspace sync.
func SyncAllTierReposToCache(ws gitmsg.Workspace) error {
	workdir := ws.Dir
	if path, err := settings.PersonalRepoPath(); err == nil && git.BareRepoExists(path) {
		if err := SyncTierRepoToCache(path); err != nil {
			log.Debug("memo personal sync failed", "path", path, "error", err)
		}
	}
	workspaceURL := gitmsg.ResolveRepoURL(workdir)
	for _, p := range listSessionReposForWorkspace(gitmsg.Workspace{RepoURL: workspaceURL}) {
		if err := SyncTierRepoToCache(p); err != nil {
			log.Debug("memo session sync failed", "path", p, "error", err)
		}
	}
	return nil
}

// ProcessWorkspaceBatch processes pre-fetched commits for memo extension items.
func ProcessWorkspaceBatch(commits []git.Commit, repoURL, branch string) {
	for _, gc := range commits {
		if fetch.CleanRefname(gc.Refname) != branch {
			continue
		}
		msg := protocol.ParseMessage(gc.Message)
		processMemoCommit(gc, msg, repoURL, branch)
	}
}

// indexCommits inserts cache rows and runs version + extension processing for
// every commit in the given list.
func indexCommits(repoURL, branch string, commits []git.Commit) error {
	cacheCommits := make([]cache.Commit, 0, len(commits))
	for _, c := range commits {
		cacheCommits = append(cacheCommits, cache.Commit{
			Hash:        c.Hash,
			RepoURL:     repoURL,
			Branch:      branch,
			AuthorName:  c.Author,
			AuthorEmail: c.Email,
			Message:     c.Message,
			Timestamp:   c.Timestamp,
		})
	}
	if err := cache.InsertCommits(cacheCommits); err != nil {
		return err
	}
	live := make(map[string]bool, len(commits))
	for _, c := range commits {
		live[c.Hash] = true
	}
	_, _ = cache.MarkCommitsStale(repoURL, branch, live)

	for _, gc := range commits {
		msg := protocol.ParseMessage(gc.Message)
		processMemoCommit(gc, msg, repoURL, branch)
	}
	return nil
}

// isMemoMessage reports whether a message is a memo or an edit: an edit takes the type of its original, and a first version is a memo by resolve.ItemType.
func isMemoMessage(msg *protocol.Message) bool {
	return msg != nil && msg.Header.Ext == "memo" && (msg.Header.Fields["edits"] != "" || resolve.ItemType("memo", msg.Header.Fields["type"]) == "memo")
}

// processMemoCommit handles a single commit for memo extension processing.
func processMemoCommit(gc git.Commit, msg *protocol.Message, repoURL, branch string) {
	// GITMSG.md 3.4: gitmsg/memo is the only branch scanned for memo messages.
	if branch != MemoBranch || !isMemoMessage(msg) {
		return
	}
	cache.ProcessVersionFromHeader(msg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: gc.Hash}, Branch: branch})
	if err := InsertMemoItem(MemoItem{RepoURL: repoURL, Hash: gc.Hash, Branch: branch, Type: "memo"}); err != nil {
		log.Debug("insert memo item failed", "hash", gc.Hash, "error", err)
	}
	cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: repoURL, Hash: gc.Hash, Branch: branch}})
}
