// fetch.go - PM extension commit processors and backfill spec for core/fetch
package pm

import "github.com/gitsocial-org/gitsocial/library/core/fetch"

// Processors returns the commit processors for the PM extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processPMCommit}
}

// BackfillSpec describes how the post-fetch backfill detects PM commits
// whose pm_items row is missing.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "pm", ItemsTable: "pm_items"}
}
