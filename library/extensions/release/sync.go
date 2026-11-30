// sync.go - Release extension sync and commit processing
package release

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits from the release branch.
func SyncWorkspaceBatch(ws gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, _ string) {
	ProcessWorkspaceBatch(commits, repoURL, gitmsg.GetExtBranch(ws.Dir, "release"))
}

// isReleaseEdit reports whether a parsed message is a release edit commit.
func isReleaseEdit(msg *protocol.Message) bool {
	return msg != nil && msg.Header.Ext == "release" && msg.Header.Fields["edits"] != ""
}

// ProcessWorkspaceBatch processes pre-fetched commits for release extension items.
// Used by the unified workspace sync to avoid redundant git log calls.
func ProcessWorkspaceBatch(commits []git.Commit, repoURL protocol.RepoID, branch string) {
	var editKeys []protocol.ResolvedRef
	for _, gc := range commits {
		if fetch.CleanRefname(gc.Refname) != branch {
			continue
		}
		msg := protocol.ParseMessage(gc.Message)
		processReleaseCommit(gc, msg, repoURL, branch)
		if isReleaseEdit(msg) {
			editKeys = append(editKeys, protocol.ResolvedRef{RepoURL: repoURL, Hash: gc.Hash, Branch: branch})
		}
	}
	// Re-propagate after the batch so processing order cannot leave a
	// canonical with its raw, pre-edit fields.
	cache.SyncEditExtensionFields(editKeys)
}

// isReleaseMessage reports whether a message is a release or an edit: an edit takes the type of its original, and a first version is a release by resolve.ItemType.
func isReleaseMessage(msg *protocol.Message) bool {
	return msg != nil && msg.Header.Ext == "release" && (msg.Header.Fields["edits"] != "" || resolve.ItemType("release", msg.Header.Fields["type"]) == "release")
}

// processReleaseCommit handles a single commit for release extension processing.
func processReleaseCommit(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) {
	// GITMSG.md 3.4: gitmsg/release is the only branch scanned for release messages.
	if branch != ReleaseBranch || !isReleaseMessage(msg) {
		return
	}

	cache.ProcessVersionFromHeader(msg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: gc.Hash}, Branch: branch})

	prerelease := msg.Header.Fields["prerelease"] == "true"

	item := ReleaseItem{
		RepoURL:     repoURL,
		Hash:        gc.Hash,
		Branch:      branch,
		Tag:         msg.Header.Fields["tag"],
		Version:     msg.Header.Fields["version"],
		Prerelease:  prerelease,
		Artifacts:   msg.Header.Fields["artifacts"],
		ArtifactURL: msg.Header.Fields["artifact-url"],
		Checksums:   msg.Header.Fields["checksums"],
		SignedBy:    msg.Header.Fields["signed-by"],
		SBOM:        msg.Header.Fields["sbom"],
	}

	if err := InsertReleaseItem(item); err != nil {
		log.Debug("insert release item failed", "hash", gc.Hash, "error", err)
	}

	// Propagate mutable fields from edit to canonical
	cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: repoURL, Hash: gc.Hash, Branch: branch}})
}
