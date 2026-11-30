// fetch.go - Review extension fetch wrapper over core/fetch
package review

import (
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// FetchRepository fetches review data from the address of a remote repository.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) fetch.Result {
	if branch == "" {
		branch = ReviewBranch
	}
	return fetch.FetchRepository(ws, cacheDir, address, branch, Processors(), nil)
}

// Processors returns the commit processors for the review extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processReviewCommit}
}

// BackfillSpec describes how the post-fetch backfill finds review commits whose review_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "review", ItemsTable: "review_items"}
}

// PostFetchHooks returns post-fetch hooks for the review extension.
func PostFetchHooks() []fetch.PostFetchHook {
	return []fetch.PostFetchHook{refreshBranchObservationsHook}
}

// refreshBranchObservationsHook records the live tips of the branches of each open pull request of the workspace after a fetch of the workspace or a registered fork.
func refreshBranchObservationsHook(ws gitmsg.Workspace, _ string, repoURL protocol.RepoID, _ string) {
	if !gitmsg.IsWorkspaceOrFork(ws, repoURL) {
		return
	}
	if err := refreshOpenPRBranches(ws); err != nil {
		log.Debug("refresh branch observations", "error", err)
	}
}
