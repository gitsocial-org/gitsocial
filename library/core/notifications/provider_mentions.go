// provider_mentions.go - Notification provider for @email mentions in commit messages
package notifications

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type mentionProvider struct{}

// init registers the mention notification provider.
func init() {
	RegisterProvider("core", &mentionProvider{})
}

// GetNotifications returns mention notifications for the current user, with none from a retracted item or an edit of one.
func (p *mentionProvider) GetNotifications(ws gitmsg.Workspace, filter Filter) ([]Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	if userEmail == "" {
		return nil, nil
	}

	return cache.QueryLocked(func(db *sql.DB) ([]Notification, error) {
		query := `
			SELECT m.repo_url, m.hash, m.branch,
			       c.author_name, c.author_email, c.timestamp, c.message,
			       CASE WHEN r.repo_url IS NOT NULL THEN 1 ELSE 0 END as is_read
			FROM core_mentions m
			JOIN core_commits c ON m.repo_url = c.repo_url AND m.hash = c.hash AND m.branch = c.branch
			` + cache.ReadStateJoin("r", "m.repo_url", "m.hash") + `
			WHERE m.email = ?
			  AND LOWER(c.author_email) != ?
			  AND c.stale_since IS NULL
			  AND NOT c.is_retracted
			  AND NOT EXISTS (
			      SELECT 1 FROM core_commits_version cv
			      JOIN core_commits item ON item.repo_url = cv.canonical_repo_url AND item.hash = cv.canonical_hash
			      WHERE cv.edit_repo_url = m.repo_url AND cv.edit_hash = m.hash AND item.is_retracted = 1)
		`
		args := []interface{}{userEmail, userEmail}

		if filter.UnreadOnly {
			query += " AND r.repo_url IS NULL"
		}

		query += " ORDER BY c.timestamp DESC"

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
			var repoURL protocol.RepoID
			var hash, branch, authorName, authorEmail, message string
			var ts sql.NullString
			var isRead int
			if err := rows.Scan(&repoURL, &hash, &branch, &authorName, &authorEmail, &ts, &message, &isRead); err != nil {
				return nil, err
			}
			var timestamp time.Time
			if ts.Valid {
				if t, err := time.Parse(time.RFC3339, ts.String); err == nil {
					timestamp = t
				}
			}
			results = append(results, Notification{
				RepoURL:   repoURL,
				Hash:      hash,
				Branch:    branch,
				Type:      "mention",
				Source:    "core",
				Actor:     resolve.Author{Name: authorName, Email: authorEmail},
				ActorRepo: repoURL,
				Timestamp: timestamp,
				IsRead:    isRead == 1,
				Excerpt:   FirstLine(message),
				Glyph:     commitGlyph(message, branch),
			})
		}
		return results, rows.Err()
	})
}
