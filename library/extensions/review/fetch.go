// fetch.go - Review extension fetch wrapper over core/fetch
package review

import (
	"slices"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// FetchRepository fetches review data from a remote repository.
func FetchRepository(ws gitmsg.Workspace, cacheDir, repoURL, branch string) fetch.Result {
	if branch == "" {
		branch = ReviewBranch
	}
	return fetch.FetchRepository(ws, cacheDir, repoURL, branch, Processors(), nil)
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
func refreshBranchObservationsHook(ws gitmsg.Workspace, _, repoURL, _ string) {
	if identity := protocol.NormalizeURL(repoURL); identity != ws.RepoURL && !slices.Contains(ws.Forks, identity) {
		return
	}
	if err := refreshOpenPRBranches(ws); err != nil {
		log.Debug("refresh branch observations", "error", err)
	}
}
