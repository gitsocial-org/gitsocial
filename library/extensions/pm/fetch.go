// fetch.go - PM extension fetch wrapper over core/fetch
package pm

import (
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// FetchRepository fetches PM data from the address of a remote repository.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) fetch.Result {
	if branch == "" {
		branch = PMBranch
	}
	return fetch.FetchRepository(ws, cacheDir, address, branch, Processors(), nil)
}

// Processors returns the commit processors for the PM extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processPMCommit}
}

// BackfillSpec describes how the post-fetch backfill detects PM commits
// whose pm_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "pm", ItemsTable: "pm_items"}
}
