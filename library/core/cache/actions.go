// actions.go - The action a commit shows on the timeline, derived from its header and the version before it
package cache

import (
	"database/sql"
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// headerFields returns the header fields of a message, or an empty map when it has no header.
func headerFields(message string) map[string]string {
	if msg := protocol.ParseMessage(message); msg != nil {
		return msg.Header.Fields
	}
	return map[string]string{}
}

// writeEditActions writes the action of each same-repo edit of a canonical to each row of the edit's hash, in the order of the versions.
func writeEditActions(tx sqlExecutor, canonicalRepoURL, canonicalHash, canonicalMessage string) error {
	versions, err := editVersions(tx, canonicalRepoURL, canonicalHash, "")
	if err != nil {
		return fmt.Errorf("apply edit: %w", err)
	}
	headers := make([]map[string]string, 0, len(versions)+1)
	headers = append(headers, headerFields(canonicalMessage))
	for _, version := range versions {
		headers = append(headers, headerFields(version.message))
	}
	actions := resolve.Actions(headers)
	for i, version := range versions {
		action := actions[i+1]
		if _, err := tx.Exec(`UPDATE core_commits SET action = ? WHERE repo_url = ? AND hash = ?`,
			sql.NullString{String: action, Valid: action != ""}, canonicalRepoURL, version.hash); err != nil {
			return fmt.Errorf("apply edit: write action of %s: %w", version.hash, err)
		}
	}
	return nil
}
