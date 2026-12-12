// provider.go - PM notification provider for issue assignments
package pm

import (
	"database/sql"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type pmNotificationProvider struct{}

// init registers the pm notification provider.
func init() {
	notifications.RegisterProvider("pm", &pmNotificationProvider{})
}

// PMNotification holds PM-specific notification data.
type PMNotification struct {
	ID         string
	Type       string // "issue-assigned", "fork-issue", etc.
	RepoURL    protocol.RepoID
	Hash       string
	Branch     string
	Subject    string
	State      string
	ActorName  string
	ActorEmail string
	Timestamp  time.Time
	IsRead     bool
}

// GetNotifications returns PM notifications (issues assigned to current user).
func (p *pmNotificationProvider) GetNotifications(ws gitmsg.Workspace, filter notifications.Filter) ([]notifications.Notification, error) {
	if ws.RepoURL == "" || ws.Email == "" {
		return nil, nil
	}
	var result []notifications.Notification
	// An issue from a fork that is assigned to the user stays as issue-assigned: the first entry of a commit wins.
	assigned, err := getAssignedIssueNotifications(ws, filter.UnreadOnly, filter.Limit)
	if err == nil {
		result = append(result, assigned...)
	}
	forkIssues, err := getForkIssueNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, forkIssues...)
	}
	stateChanges, err := getIssueStateChangeNotifications(ws, filter.UnreadOnly, filter.Limit)
	if err == nil {
		result = append(result, stateChanges...)
	}
	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, nil
}

// getForkIssueNotifications returns notifications for new issues filed from registered forks; a fork row of a hash that the workspace has a live row of gives none, as in GetWorkspaceIssues.
func getForkIssueNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	forkURLs := ws.Forks
	userEmail := resolve.PersonKey(ws.Email)
	if len(forkURLs) == 0 {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		ph := strings.Repeat("?,", len(forkURLs))
		ph = ph[:len(ph)-1]
		query := `
			SELECT v.repo_url, v.hash, v.branch,
			       v.actor_name, v.actor_email, v.resolved_message, v.actor_timestamp, v.state,
			       nr.repo_url
			FROM pm_items_resolved v
			` + cache.ReadStateJoin("nr", "v.repo_url", "v.hash") + `
			WHERE v.type = 'issue'
			  AND v.repo_url IN (` + ph + `)
			  AND LOWER(v.actor_email) != ?
			  AND ` + cache.LiveItemFilter + `
			  AND NOT ` + workspaceHasHash
		args := make([]interface{}, 0, len(forkURLs)+2)
		for _, u := range forkURLs {
			args = append(args, u)
		}
		args = append(args, userEmail, ws.RepoURL)
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.actor_timestamp DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		seen := map[string]bool{}
		for rows.Next() {
			var repoURL protocol.RepoID
			var hash, branch, actorName, actorEmail string
			var message, ts, state sql.NullString
			var readRepoURL sql.NullString
			if err := rows.Scan(
				&repoURL, &hash, &branch,
				&actorName, &actorEmail, &message, &ts, &state,
				&readRepoURL,
			); err != nil {
				return nil, err
			}
			if seen[hash] {
				continue
			}
			seen[hash] = true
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
			pn := PMNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
				Type:       "fork-issue",
				RepoURL:    repoURL,
				Hash:       hash,
				Branch:     branch,
				Subject:    subject,
				State:      state.String,
				ActorName:  actorName,
				ActorEmail: actorEmail,
				Timestamp:  timestamp,
				IsRead:     isRead,
			}
			result = append(result, notifications.Notification{
				RepoURL:   repoURL,
				Hash:      hash,
				Branch:    branch,
				Type:      "fork-issue",
				Source:    "pm",
				Item:      pn,
				Actor:     notifications.Actor{Name: actorName, Email: actorEmail},
				ActorRepo: repoURL,
				Timestamp: timestamp,
				IsRead:    isRead,
				Subject:   subject,
				Glyph:     protocol.TypeGlyph("issue", state.String),
			})
		}
		return result, rows.Err()
	})
}

// getAssignedIssueNotifications returns notifications for issues assigned to the user.
func getAssignedIssueNotifications(ws gitmsg.Workspace, unreadOnly bool, limit int) ([]notifications.Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		query := `
			SELECT v.repo_url, v.hash, v.branch,
			       v.actor_name, v.actor_email, v.resolved_message, v.actor_timestamp,
			       v.state, v.assignees,
			       nr.repo_url
			FROM pm_items_resolved v
			` + cache.ReadStateJoin("nr", "v.repo_url", "v.hash") + `
			WHERE v.type = 'issue'
			  AND v.assignees LIKE '%' || ? || '%' ESCAPE '\'
			  AND LOWER(v.actor_email) != ?
			  AND ` + cache.LiveItemFilter
		args := []interface{}{cache.EscapeLike(userEmail), userEmail}
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.actor_timestamp DESC"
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
			var hash, branch, actorName, actorEmail string
			var message, ts, state, assignees sql.NullString
			var readRepoURL sql.NullString
			err := rows.Scan(
				&repoURL, &hash, &branch,
				&actorName, &actorEmail, &message, &ts,
				&state, &assignees,
				&readRepoURL,
			)
			if err != nil {
				return nil, err
			}
			// LIKE ignores the case of the ASCII letters, so the key finds each spelling; HasPerson keeps an entry and drops a part of one.
			if !resolve.HasPerson(text.SplitCSV(assignees.String), userEmail) {
				continue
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
			pn := PMNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
				Type:       "issue-assigned",
				RepoURL:    repoURL,
				Hash:       hash,
				Branch:     branch,
				Subject:    subject,
				State:      state.String,
				ActorName:  actorName,
				ActorEmail: actorEmail,
				Timestamp:  timestamp,
				IsRead:     isRead,
			}
			result = append(result, notifications.Notification{
				RepoURL:   repoURL,
				Hash:      hash,
				Branch:    branch,
				Type:      "issue-assigned",
				Source:    "pm",
				Item:      pn,
				Actor:     notifications.Actor{Name: actorName, Email: actorEmail},
				ActorRepo: repoURL,
				Timestamp: timestamp,
				IsRead:    isRead,
				Subject:   subject,
				Glyph:     protocol.TypeGlyph("issue", state.String),
			})
		}
		return result, rows.Err()
	})
}

// getIssueStateChangeNotifications returns one notification per edit whose action closes, cancels or reopens an issue assigned to the user.
func getIssueStateChangeNotifications(ws gitmsg.Workspace, unreadOnly bool, limit int) ([]notifications.Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	query, args := issueStateChangeQuery(ws, unreadOnly, limit)
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		for rows.Next() {
			var ecRepoURL protocol.RepoID
			var ecHash, ecBranch, actorName, actorEmail string
			var ts, state, message, assignees sql.NullString
			var isRead int
			if err := rows.Scan(
				&ecRepoURL, &ecHash, &ecBranch,
				&actorName, &actorEmail, &ts,
				&state, &message, &assignees,
				&isRead,
			); err != nil {
				return nil, err
			}
			if !resolve.HasPerson(text.SplitCSV(assignees.String), userEmail) {
				continue
			}
			var timestamp time.Time
			if ts.Valid {
				timestamp, _ = time.Parse(time.RFC3339, ts.String)
			}
			notifType := "issue-closed"
			if state.String == "open" {
				notifType = "issue-reopened"
			}
			subject := ""
			if message.Valid {
				content := protocol.ExtractCleanContent(message.String)
				subject, _ = protocol.SplitSubjectBody(content)
			}
			pn := PMNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, ecHash, ecRepoURL, ecBranch),
				Type:       notifType,
				RepoURL:    ecRepoURL,
				Hash:       ecHash,
				Branch:     ecBranch,
				Subject:    subject,
				State:      state.String,
				ActorName:  actorName,
				ActorEmail: actorEmail,
				Timestamp:  timestamp,
				IsRead:     isRead == 1,
			}
			result = append(result, notifications.Notification{
				RepoURL:   ecRepoURL,
				Hash:      ecHash,
				Branch:    ecBranch,
				Type:      notifType,
				Source:    "pm",
				Item:      pn,
				Actor:     notifications.Actor{Name: actorName, Email: actorEmail},
				ActorRepo: ecRepoURL,
				Timestamp: timestamp,
				IsRead:    isRead == 1,
				Subject:   subject,
				Phrase:    canceledPhrase(state.String),
				Glyph:     protocol.TypeGlyph("issue", state.String),
			})
		}
		return result, rows.Err()
	})
}

// issueStateChangeQuery returns the query of the edits that change the state of an issue assigned to a user by another person, newest act first, with its args.
func issueStateChangeQuery(ws gitmsg.Workspace, unreadOnly bool, limit int) (string, []interface{}) {
	userEmail := resolve.PersonKey(ws.Email)
	query := `
			SELECT ec.repo_url, ec.hash, ec.branch,
			       ec.actor_author_name,
			       ec.actor_author_email,
			       ec.actor_timestamp,
			       pi.state,
			       pr.resolved_message, pr.assignees,
			       CASE WHEN nr.repo_url IS NOT NULL THEN 1 ELSE 0 END
			FROM core_commits_version cv
			JOIN core_commits ec ON cv.edit_repo_url = ec.repo_url AND cv.edit_hash = ec.hash AND cv.edit_branch = ec.branch
			JOIN pm_items pi ON cv.edit_repo_url = pi.repo_url AND cv.edit_hash = pi.hash AND cv.edit_branch = pi.branch
			JOIN pm_items_resolved pr ON cv.canonical_repo_url = pr.repo_url AND cv.canonical_hash = pr.hash
			 AND pr.branch = ` + cache.LiveItemBranch("pm_items", "cv.canonical_repo_url", "cv.canonical_hash") + `
			` + cache.ReadStateJoin("nr", "ec.repo_url", "ec.hash") + `
			WHERE cv.edit_branch = ` + cache.LiveItemBranch("pm_items", "cv.edit_repo_url", "cv.edit_hash") + `
			  AND (ec.action IN ('closed', 'reopened') OR substr(ec.action, 1, 6) = 'cancel')
			  AND pr.type = 'issue'
			  AND pr.assignees LIKE '%' || ? || '%' ESCAPE '\'
			  AND LOWER(ec.actor_author_email) != ?
			  AND ec.stale_since IS NULL
			  AND NOT pr.is_retracted`
	args := []interface{}{cache.EscapeLike(userEmail), userEmail}
	if unreadOnly {
		query += " AND nr.repo_url IS NULL"
	}
	query += " ORDER BY ec.actor_timestamp DESC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	return query, args
}

// canceledPhrase returns the phrase of an edit that cancels an issue (resolve.IsCanceled), or "" for another state.
func canceledPhrase(state string) string {
	if resolve.IsCanceled(state) {
		return "canceled an issue of yours"
	}
	return ""
}
