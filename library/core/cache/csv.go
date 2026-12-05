// csv.go - Helpers for normalizing comma-separated header fields (labels,
// assignees, reviewers) into linking-table rows for indexed search.
package cache

import (
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// RebuildCSVLinkingTable replaces the rows in linkTable for the given commit
// with one row per value in csv. Idempotent. valueCol is the column on
// linkTable that holds the value (e.g., "label", "email"). The table must
// have the standard (repo_url, hash, branch, valueCol) shape.
//
// Callers must invoke this in the same transaction as the comma-string
// column write so search can never observe a stale linking-table state.
func RebuildCSVLinkingTable(tx sqlExecutor, linkTable, valueCol string, row RowKey, csv string) error {
	if _, err := tx.Exec(`DELETE FROM `+linkTable+` WHERE repo_url = ? AND hash = ? AND branch = ?`,
		row.RepoURL, row.Hash, row.Branch); err != nil {
		return err
	}
	for _, v := range text.SplitCSV(csv) {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO `+linkTable+` (repo_url, hash, branch, `+valueCol+`) VALUES (?, ?, ?, ?)`,
			row.RepoURL, row.Hash, row.Branch, v); err != nil {
			return err
		}
	}
	return nil
}
