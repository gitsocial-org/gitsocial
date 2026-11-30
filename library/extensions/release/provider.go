// provider.go - Release notification provider for new releases from followed repos
package release

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type releaseNotificationProvider struct{}

// init registers the release notification provider.
func init() {
	notifications.RegisterProvider("release", &releaseNotificationProvider{})
}

// ReleaseNotification holds release-specific notification data.
type ReleaseNotification struct {
	ID         string
	Type       string // "new-release"
	RepoURL    protocol.RepoID
	Hash       string
	Branch     string
	Version    string
	Tag        string
	Prerelease bool
	Subject    string
	ActorName  string
	ActorEmail string
	Timestamp  time.Time
	IsRead     bool
}

// GetNotifications returns release notifications (new releases from followed repos).
func (p *releaseNotificationProvider) GetNotifications(ws gitmsg.Workspace, filter notifications.Filter) ([]notifications.Notification, error) {
	if ws.RepoURL == "" {
		return nil, nil
	}
	return getNewReleaseNotifications(ws, filter.UnreadOnly, filter.Limit)
}

// getNewReleaseNotifications returns notifications for releases from repos in user's lists, read under the git root of the workspace as the list writers store them.
func getNewReleaseNotifications(ws gitmsg.Workspace, unreadOnly bool, limit int) ([]notifications.Notification, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		query := `
			SELECT v.repo_url, v.hash, v.branch,
			       v.author_name, v.author_email, v.resolved_message, v.timestamp,
			       v.tag, v.version, v.prerelease,
			       nr.repo_url
			FROM release_items_resolved v
			` + cache.ReadStateJoin("nr", "v.repo_url", "v.hash") + `
			WHERE v.repo_url != ?
			  AND v.repo_url IN (SELECT lr.repo_url FROM core_list_repositories lr
			                     JOIN core_lists l ON lr.list_id = l.id WHERE l.workdir = ?)
			  AND ` + cache.LiveItemFilter
		args := []interface{}{ws.RepoURL, ws.Root}
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.timestamp DESC"
		if limit > 0 {
			query += " LIMIT ?"
			args = append(args, limit)
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		for rows.Next() {
			var repoURL protocol.RepoID
			var hash, branch, authorName, authorEmail string
			var message, ts, tag, version sql.NullString
			var prerelease int
			var readRepoURL sql.NullString
			err := rows.Scan(
				&repoURL, &hash, &branch,
				&authorName, &authorEmail, &message, &ts,
				&tag, &version, &prerelease,
				&readRepoURL,
			)
			if err != nil {
				return nil, err
			}
			var timestamp time.Time
			if ts.Valid {
				timestamp, _ = time.Parse(time.RFC3339, ts.String)
			}
			subject := ""
			if message.Valid {
				content := protocol.ExtractCleanContent(message.String)
				subject, _ = protocol.SplitSubjectBody(content)
			}
			isRead := readRepoURL.Valid
			rn := ReleaseNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
				Type:       "new-release",
				RepoURL:    repoURL,
				Hash:       hash,
				Branch:     branch,
				Version:    version.String,
				Tag:        tag.String,
				Prerelease: prerelease == 1,
				Subject:    subject,
				ActorName:  authorName,
				ActorEmail: authorEmail,
				Timestamp:  timestamp,
				IsRead:     isRead,
			}
			result = append(result, notifications.Notification{
				RepoURL:   repoURL,
				Hash:      hash,
				Branch:    branch,
				Type:      "new-release",
				Source:    "release",
				Item:      rn,
				Actor:     notifications.Actor{Name: authorName, Email: authorEmail},
				ActorRepo: repoURL,
				Timestamp: timestamp,
				IsRead:    isRead,
				Subject:   releaseSubject(subject, tag.String),
				Phrase:    releasePhrase(tag.String, version.String, prerelease == 1),
				Glyph:     protocol.TypeGlyph("release", ""),
			})
		}
		return result, rows.Err()
	})
}

// releasePhrase returns "released" and the tag, else the label of the version (resolve.VersionLabel), with "(pre-release)"; with neither it returns "" for the verb of the type.
func releasePhrase(tag, version string, prerelease bool) string {
	label := tag
	if label == "" {
		label = resolve.VersionLabel(resolve.VersionOf("", version))
	}
	if label == "" {
		return ""
	}
	if prerelease {
		label += " (pre-release)"
	}
	return "released " + label
}

// releaseSubject returns the subject of a release, or "" when it is the tag.
func releaseSubject(subject, tag string) string {
	if subject == tag {
		return ""
	}
	return subject
}
