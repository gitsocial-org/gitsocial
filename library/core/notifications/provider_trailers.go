// provider_trailers.go - Notification provider for git trailer references
package notifications

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type trailerProvider struct{}

// targetAuthoredBy holds when any row of the trailer target, by repository and hash, has the given author; parameter: the key of the user's email.
const targetAuthoredBy = `EXISTS (SELECT 1 FROM core_commits ref WHERE ref.repo_url = t.ref_repo_url AND ref.hash = t.ref_hash AND LOWER(ref.author_email) = ?)`

// init registers the trailer notification provider.
func init() {
	RegisterProvider("core", &trailerProvider{})
}

// GetNotifications returns notifications for commits that reference items authored by the current user.
func (p *trailerProvider) GetNotifications(ws gitmsg.Workspace, filter Filter) ([]Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	if userEmail == "" {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]Notification, error) {
		query := `
			SELECT t.repo_url, t.hash, t.branch, t.trailer_key,
			       c.author_name, c.author_email, c.timestamp, c.message,
			       (SELECT COALESCE(ref.resolved_message, ref.message) FROM core_commits ref WHERE ref.repo_url = t.ref_repo_url AND ref.hash = t.ref_hash
			        ORDER BY ` + cache.LiveFirstOrder("ref") + `, ref.branch LIMIT 1),
			       CASE WHEN r.repo_url IS NOT NULL THEN 1 ELSE 0 END as is_read
			FROM core_trailer_refs t
			JOIN core_commits c ON t.repo_url = c.repo_url AND t.hash = c.hash AND t.branch = c.branch
			` + cache.ReadStateJoin("r", "t.repo_url", "t.hash") + `
			WHERE ` + targetAuthoredBy + `
			  AND LOWER(c.author_email) != ?
			  AND c.stale_since IS NULL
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
			var hash, branch, trailerKey, authorName, authorEmail, message string
			var ts, target sql.NullString
			var isRead int
			if err := rows.Scan(&repoURL, &hash, &branch, &trailerKey, &authorName, &authorEmail, &ts, &message, &target, &isRead); err != nil {
				continue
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
				Type:      "reference",
				Source:    "core",
				Actor:     resolve.Author{Name: authorName, Email: authorEmail},
				ActorRepo: repoURL,
				Timestamp: timestamp,
				IsRead:    isRead == 1,
				Subject:   FirstLine(target.String),
				Excerpt:   FirstLine(message),
				Glyph:     commitGlyph(message, branch),
			})
		}
		return results, rows.Err()
	})
}
