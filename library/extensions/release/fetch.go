// fetch.go - Release extension commit processors and backfill spec for core/fetch
package release

import "github.com/gitsocial-org/gitsocial/library/core/fetch"

// Processors returns the commit processors for the release extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processReleaseCommit}
}

// BackfillSpec describes how the post-fetch backfill detects release commits
// whose release_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "release", ItemsTable: "release_items"}
}
