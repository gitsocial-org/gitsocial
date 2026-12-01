// provider_edits.go - Notification provider for edits to items authored by the current user
package notifications

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type editProvider struct{}

// init registers the edit notification provider.
func init() {
	RegisterProvider("core", &editProvider{})
}

// EditNotification carries the canonical ref alongside the edit commit so
// display layers can render "X edited your <item>" without a follow-up query.
type EditNotification struct {
	CanonicalRepoURL protocol.RepoID
	CanonicalHash    string
	CanonicalBranch  string
	IsRetracted      bool
}

// editNotificationsFrom joins each edit to its live row and keeps the edits of the user's canonicals by others; it takes the key of the user's email twice.
var editNotificationsFrom = `FROM core_commits_version v
	JOIN core_commits ec ON v.edit_repo_url = ec.repo_url
	                    AND v.edit_hash = ec.hash
	                    AND v.edit_branch = ec.branch
	` + cache.ReadStateJoin("r", "v.edit_repo_url", "v.edit_hash") + `
	WHERE v.edit_branch = ` + cache.LiveBranch("v.edit_repo_url", "v.edit_hash") + `
	  AND EXISTS (SELECT 1 FROM core_commits cc WHERE cc.repo_url = v.canonical_repo_url AND cc.hash = v.canonical_hash AND LOWER(cc.author_email) = ?)
	  AND LOWER(ec.author_email) != ?`

// GetNotifications returns notifications for edit commits authored by someone
// other than the current user, where the canonical item being edited was
// authored by the current user.
func (p *editProvider) GetNotifications(ws gitmsg.Workspace, filter Filter) ([]Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	if userEmail == "" {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]Notification, error) {
		query := `
			SELECT v.edit_repo_url, v.edit_hash, v.edit_branch,
			       v.canonical_repo_url, v.canonical_hash, ` + cache.CanonicalBranch("v") + `,
			       v.is_retracted,
			       ec.author_name, ec.author_email, ec.timestamp, ec.message,
			       (SELECT cm.message FROM core_commits cm WHERE cm.repo_url = v.canonical_repo_url AND cm.hash = v.canonical_hash
			        ORDER BY ` + cache.LiveFirstOrder("cm") + `, cm.branch LIMIT 1),
			       CASE WHEN r.repo_url IS NOT NULL THEN 1 ELSE 0 END as is_read
			` + editNotificationsFrom
		args := []interface{}{userEmail, userEmail}
		if filter.UnreadOnly {
			query += " AND r.repo_url IS NULL"
		}
		query += " ORDER BY ec.timestamp DESC"
		if filter.Limit > 0 {
			query += " LIMIT ?"
			args = append(args, filter.Limit)
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var results []Notification
		for rows.Next() {
			var editRepoURL protocol.RepoID
			var editHash, editBranch string
			var canonicalRepoURL protocol.RepoID
			var canonicalHash, canonicalBranch string
			var isRetracted int
			var authorName, authorEmail, message string
			var ts, canonicalMessage sql.NullString
			var isRead int
			if err := rows.Scan(
				&editRepoURL, &editHash, &editBranch,
				&canonicalRepoURL, &canonicalHash, &canonicalBranch,
				&isRetracted,
				&authorName, &authorEmail, &ts, &message, &canonicalMessage,
				&isRead,
			); err != nil {
				continue
			}
			var timestamp time.Time
			if ts.Valid {
				if t, err := time.Parse(time.RFC3339, ts.String); err == nil {
					timestamp = t
				}
			}
			results = append(results, Notification{
				RepoURL: editRepoURL,
				Hash:    editHash,
				Branch:  editBranch,
				Type:    "edit",
				Source:  "core",
				Item: EditNotification{
					CanonicalRepoURL: canonicalRepoURL,
					CanonicalHash:    canonicalHash,
					CanonicalBranch:  canonicalBranch,
					IsRetracted:      isRetracted == 1,
				},
				Actor:     Actor{Name: authorName, Email: authorEmail},
				ActorRepo: editRepoURL,
				Timestamp: timestamp,
				IsRead:    isRead == 1,
				Subject:   FirstLine(canonicalMessage.String),
				Phrase:    editPhrase(isRetracted == 1, editRepoURL != canonicalRepoURL),
				Glyph:     commitGlyph(message, editBranch),
			})
		}
		return results, rows.Err()
	})
}

// editPhrase returns the phrase of a retraction or of a proposal from a different repository, or "" for an edit.
func editPhrase(retracted, proposal bool) string {
	switch {
	case retracted:
		return "retracted your item"
	case proposal:
		return "proposed an edit to your item"
	}
	return ""
}
