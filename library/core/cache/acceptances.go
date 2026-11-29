// acceptances.go - Acceptance state: a cross-repo proposal was accepted, keyed on
// the proposing edit. Derived from the mirror edit's accepts= header; local-only
// bookkeeping that clears the proposed-edit marker and gives accept idempotency.
package cache

import (
	"database/sql"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// RecordAcceptance records that the proposing edit was accepted (idempotent).
func RecordAcceptance(edit protocol.CommitKey) error {
	return recordEditMarker("core_edit_acceptances", edit)
}

// HasAcceptance reports whether the proposing edit has already been accepted.
func HasAcceptance(edit protocol.CommitKey) (bool, error) {
	return hasEditMarker("core_edit_acceptances", edit)
}

// recordEditMarker adds one row for an edit to a marker table, under the branch of the live row of the edit, when no row of its repository and hash exists.
func recordEditMarker(table string, edit protocol.CommitKey) error {
	row, _, err := LiveRow(edit)
	if err != nil {
		return err
	}
	return ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`
			INSERT OR IGNORE INTO `+table+` (edit_repo_url, edit_hash, edit_branch)
			SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM `+table+` WHERE edit_repo_url = ? AND edit_hash = ?)`,
			edit.RepoURL, edit.Hash, row.Branch, edit.RepoURL, edit.Hash)
		return err
	})
}

// hasEditMarker reports whether a marker table has a row of the repository and the hash of an edit.
func hasEditMarker(table string, edit protocol.CommitKey) (bool, error) {
	return QueryLocked(func(db *sql.DB) (bool, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE edit_repo_url = ? AND edit_hash = ?`,
			edit.RepoURL, edit.Hash).Scan(&n)
		return n > 0, err
	})
}
