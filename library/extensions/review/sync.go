// sync.go - Review extension sync and commit processing
package review

import (
	"cmp"
	"strconv"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits from the review branch.
func SyncWorkspaceBatch(ws gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, _ string) {
	processWorkspaceBatch(commits, repoURL, gitmsg.GetExtBranch(ws.Dir, "review"))
}

// processWorkspaceBatch processes pre-fetched commits into review items.
func processWorkspaceBatch(commits []git.Commit, repoURL protocol.RepoID, branch string) {
	var reviewItems []ReviewItem
	for _, gc := range commits {
		if fetch.CleanRefname(gc.Refname) != branch {
			continue
		}
		msg := protocol.ParseMessage(gc.Message)
		if item := buildReviewItem(gc, msg, repoURL, branch); item != nil {
			reviewItems = append(reviewItems, *item)
		}
	}
	if err := insertReviewItems(reviewItems); err != nil {
		log.Debug("batch insert review items failed", "error", err)
	}
	syncEditFields(reviewItems)
}

// syncEditFields propagates extension fields from edit items to their canonicals.
func syncEditFields(items []ReviewItem) {
	edits := make([]protocol.ResolvedRef, 0, len(items))
	for _, item := range items {
		edits = append(edits, protocol.ResolvedRef{RepoURL: item.RepoURL, Hash: item.Hash, Branch: item.Branch})
	}
	cache.SyncEditExtensionFields(edits)
}

// buildReviewItem builds a ReviewItem from a commit, nil when the commit is not one.
func buildReviewItem(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) *ReviewItem {
	if msg == nil || msg.Header.Ext != "review" {
		return nil
	}

	row := cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: gc.Hash}, Branch: branch}
	cache.ProcessVersionFromHeader(msg, row)

	item := MessageToReviewItem(msg, row)
	return &item
}

// MessageToReviewItem builds the ReviewItem of a row from its parsed review message; the pull-request field, read through resolve.PullRequestRef, is stored by resolve.RefKey with the branch of the row as the hint of a reference that has none.
func MessageToReviewItem(msg *protocol.Message, row cache.RowKey) ReviewItem {
	// An edit with no type gets its own row; the canonical keeps the type of its first version, which applyEditToCanonical does not copy.
	item := ReviewItem{
		RepoURL:          row.RepoURL,
		Hash:             row.Hash,
		Branch:           row.Branch,
		Type:             cmp.Or(msg.Header.Fields["type"], resolve.DefaultType("review")),
		State:            msg.Header.Fields["state"],
		Draft:            boolToInt(msg.Header.Fields["draft"] == "true"),
		Base:             msg.Header.Fields["base"],
		BaseTip:          msg.Header.Fields["base-tip"],
		Head:             msg.Header.Fields["head"],
		HeadTip:          msg.Header.Fields["head-tip"],
		DependsOn:        msg.Header.Fields["depends-on"],
		Closes:           msg.Header.Fields["closes"],
		Reviewers:        msg.Header.Fields["reviewers"],
		CommitRef:        msg.Header.Fields["commit"],
		File:             msg.Header.Fields["file"],
		ReviewStateField: msg.Header.Fields["review-state"],
		Suggestion:       boolToInt(msg.Header.Fields["suggestion"] == "true"),
	}

	if v, err := strconv.Atoi(msg.Header.Fields["old-line"]); err == nil && v > 0 {
		item.OldLine = v
	}
	if v, err := strconv.Atoi(msg.Header.Fields["new-line"]); err == nil && v > 0 {
		item.NewLine = v
	}
	if v, err := strconv.Atoi(msg.Header.Fields["old-line-end"]); err == nil && v > 0 {
		item.OldLineEnd = v
	}
	if v, err := strconv.Atoi(msg.Header.Fields["new-line-end"]); err == nil && v > 0 {
		item.NewLineEnd = v
	}

	if pr, ok := resolve.RefKey(resolve.PullRequestRef(msg.Header.Fields["pull-request"]), row.RepoURL); ok {
		item.PullRequestRepoURL = pr.RepoURL
		item.PullRequestHash = pr.Hash
		item.PullRequestBranch = cmp.Or(pr.Branch, row.Branch)
	}

	return item
}

// processReviewCommit ingests one commit, matching the fetch.CommitProcessor signature.
func processReviewCommit(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) {
	// GITMSG.md 3.4: gitmsg/review is the only branch scanned for review messages.
	if branch != ReviewBranch {
		return
	}
	if item := buildReviewItem(gc, msg, repoURL, branch); item != nil {
		if err := InsertReviewItem(*item); err != nil {
			log.Debug("insert review item failed", "hash", gc.Hash, "error", err)
		}
		cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: repoURL, Hash: gc.Hash, Branch: branch}})
	}
}

// boolToInt maps a bool to the 0 or 1 the cache stores.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
