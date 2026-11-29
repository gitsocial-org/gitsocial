// fetch.go - Review extension fetch wrapper over core/fetch
package review

import (
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
)

// FetchRepository fetches review data from a remote repository.
func FetchRepository(cacheDir, repoURL, branch string) fetch.Result {
	if branch == "" {
		branch = ReviewBranch
	}
	return fetch.FetchRepository(gitmsg.Workspace{}, cacheDir, repoURL, branch, Processors(), nil)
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

// refreshBranchObservationsHook records the live tips of every open pull request's branches after a fetch.
func refreshBranchObservationsHook(ws gitmsg.Workspace, storageDir, _, _ string) {
	// REMOVE(workspace-value): the hook must use ws.Dir, see the correction commit
	workdir := storageDir
	if err := refreshOpenPRBranches(gitmsg.ReadWorkspace(workdir)); err != nil {
		log.Debug("refresh branch observations", "error", err)
	}
}
