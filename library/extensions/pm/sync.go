// sync.go - PM extension sync and commit processing
package pm

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits from the pm branch.
func SyncWorkspaceBatch(ws gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, _ string) {
	ProcessWorkspaceBatch(commits, repoURL, gitmsg.GetExtBranch(ws.Dir, "pm"))
}

// ProcessWorkspaceBatch processes pre-fetched commits for PM extension items.
// Used by the unified workspace sync to avoid redundant git log calls.
func ProcessWorkspaceBatch(commits []git.Commit, repoURL protocol.RepoID, branch string) {
	var pmItems []PMItem
	var links []pmLinkEntry
	for _, gc := range commits {
		if fetch.CleanRefname(gc.Refname) != branch {
			continue
		}
		msg := protocol.ParseMessage(gc.Message)
		if msg == nil || msg.Header.Ext != "pm" {
			continue
		}
		item, lnk := buildPMItem(gc, msg, repoURL, branch)
		if item != nil {
			pmItems = append(pmItems, *item)
		}
		if lnk != nil {
			links = append(links, *lnk)
		}
	}
	if err := InsertPMItems(pmItems); err != nil {
		log.Debug("batch insert pm items failed", "error", err)
	}
	syncEditFields(pmItems)
	for _, lnk := range links {
		if err := InsertLinks(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: lnk.hash}, Branch: branch}, lnk.blocks, lnk.blockedBy, lnk.related); err != nil {
			log.Debug("insert pm links failed", "hash", lnk.hash, "error", err)
		}
	}
}

// syncEditFields propagates extension fields from edit items to their canonicals.
func syncEditFields(items []PMItem) {
	edits := make([]protocol.ResolvedRef, 0, len(items))
	for _, item := range items {
		edits = append(edits, protocol.ResolvedRef{RepoURL: item.RepoURL, Hash: item.Hash, Branch: item.Branch})
	}
	cache.SyncEditExtensionFields(edits)
}

// pmLinkEntry holds link data for batch processing.
type pmLinkEntry struct {
	hash                       string
	blocks, blockedBy, related []protocol.ResolvedRef
}

// buildPMItem builds a PMItem from a commit and message without inserting.
// Returns nil item if the commit is not a PM item.
func buildPMItem(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) (*PMItem, *pmLinkEntry) {
	row := cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: gc.Hash}, Branch: branch}
	cache.ProcessVersionFromHeader(msg, row)
	// An edit with no type gets its own row; the canonical keeps the type of its first version, which applyEditToCanonical does not copy.
	item := MessageToPMItem(msg, row)

	blocks := ParseRefList(msg.Header.Fields["blocks"], repoURL, branch)
	blockedBy := ParseRefList(msg.Header.Fields["blocked-by"], repoURL, branch)
	related := ParseRefList(msg.Header.Fields["related"], repoURL, branch)

	var lnk *pmLinkEntry
	if len(blocks) > 0 || len(blockedBy) > 0 || len(related) > 0 {
		lnk = &pmLinkEntry{hash: gc.Hash, blocks: blocks, blockedBy: blockedBy, related: related}
	}

	return &item, lnk
}

// processPMCommit handles a single commit for PM extension processing.
// Matches fetch.CommitProcessor signature for use as a core fetch callback.
// Runs SyncEditExtensionFields after InsertPMItem so the canonical's
// pm_items columns (state, assignees, …) catch up — buildPMItem already
// inserted the version row via ProcessVersionFromHeader, but the
// applyEditToCanonical inside InsertVersion fires BEFORE the edit's
// pm_items row exists and skips the column propagation. Memo's
// processor follows the same pattern.
func processPMCommit(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) {
	// GITMSG.md 3.4: gitmsg/pm is the only branch scanned for pm messages.
	if branch != PMBranch || msg == nil || msg.Header.Ext != "pm" {
		return
	}
	item, lnk := buildPMItem(gc, msg, repoURL, branch)
	if item == nil {
		return
	}
	if err := InsertPMItem(*item); err != nil {
		log.Debug("insert pm item failed", "hash", gc.Hash, "error", err)
		return
	}
	if lnk != nil {
		if err := InsertLinks(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: lnk.hash}, Branch: branch}, lnk.blocks, lnk.blockedBy, lnk.related); err != nil {
			log.Debug("insert pm links failed", "hash", gc.Hash, "error", err)
		}
	}
	cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: repoURL, Hash: gc.Hash, Branch: branch}})
}
