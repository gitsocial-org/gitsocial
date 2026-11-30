// fetch.go - Release extension fetch wrapper over core/fetch
package release

import (
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// FetchRepository fetches release data from the address of a remote repository.
func FetchRepository(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) fetch.Result {
	if branch == "" {
		branch = ReleaseBranch
	}
	return fetch.FetchRepository(ws, cacheDir, address, branch, Processors(), nil)
}

// Processors returns the commit processors for the release extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processReleaseCommit}
}

// BackfillSpec describes how the post-fetch backfill detects release commits
// whose release_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "release", ItemsTable: "release_items"}
}
