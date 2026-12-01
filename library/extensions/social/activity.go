// activity.go - The activity events of the repositories that the user set to the notification level all
package social

import (
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

// getActivityNotifications returns one activity event for each timeline row of the workspace, a registered fork or a list repository at the level all, newer than the set time and not by the user.
func getActivityNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]Notification, error) {
	levels := settings.NotificationLevels()
	if len(levels) == 0 {
		return nil, nil
	}
	listRepos, err := listRepositories(ws)
	if err != nil {
		return nil, err
	}
	var out []Notification
	seen := make(map[string]bool)
	for _, repoURL := range slices.Concat(gitmsg.WorkspaceAndForks(ws), listRepos) {
		if seen[string(repoURL)] {
			continue
		}
		seen[string(repoURL)] = true
		level, setAt := settings.NotificationLevel(levels, repoURL, ws.RepoURL, ws.Forks)
		if level != settings.LevelAll {
			continue
		}
		events, err := activityEvents(ws, repoURL, slices.Contains(ws.Forks, repoURL), setAt, unreadOnly)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}

// listRepositories returns the repositories of the lists of the workspace, which the cache keeps under its git root.
func listRepositories(ws gitmsg.Workspace) ([]protocol.RepoID, error) {
	gitRoot := ws.Root
	return cache.QueryLocked(func(db *sql.DB) ([]protocol.RepoID, error) {
		rows, err := db.Query(`SELECT DISTINCT lr.repo_url FROM core_list_repositories lr
			JOIN core_lists l ON lr.list_id = l.id WHERE l.workdir = ?`, gitRoot)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var urls []protocol.RepoID
		for rows.Next() {
			var url protocol.RepoID
			if err := rows.Scan(&url); err != nil {
				return nil, err
			}
			urls = append(urls, url)
		}
		return urls, rows.Err()
	})
}

// activityEvents reads the timeline rows of one repository with their read state: the source of a fork drops a copy of a workspace commit.
func activityEvents(ws gitmsg.Workspace, repoURL protocol.RepoID, isFork bool, setAt time.Time, unreadOnly bool) ([]Notification, error) {
	where, sourceArgs := repoTimelineWhere(repoURL)
	if isFork {
		where, sourceArgs = forkTimelineWhere(ws, []protocol.RepoID{repoURL})
	}
	where, sourceArgs = timelineSource(where, sourceArgs, "")
	query := `SELECT t.*, r.hash IS NOT NULL FROM (` + baseSelectFromView + where +
		` AND v.timestamp > ? AND LOWER(v.author_email) != ?) t ` + cache.ReadStateJoin("r", "t.repo_url", "t.hash")
	if unreadOnly {
		query += " WHERE r.hash IS NULL"
	}
	args := slices.Concat([]interface{}{ws.RepoURL}, sourceArgs, []interface{}{setAt.UTC().Format(time.RFC3339), resolve.PersonKey(ws.Email)})
	return cache.QueryLocked(func(db *sql.DB) ([]Notification, error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var events []Notification
		for rows.Next() {
			var isRead bool
			item, err := scanResolvedRow(rows, &isRead)
			if err != nil {
				return nil, err
			}
			post := timelinePost(*item)
			post.Display.IsWorkspacePost = item.RepoURL == ws.RepoURL
			events = append(events, Notification{
				ID:        post.ID,
				Type:      NotificationTypeActivity,
				Item:      &post,
				Actor:     post.Author,
				ActorRepo: item.RepoURL,
				Timestamp: item.Timestamp,
				IsRead:    isRead,
			})
		}
		return events, rows.Err()
	})
}

// activityKind returns the kind of the item of a timeline row: the header type for pm and review, the extension for release and memo, a commit for a code branch commit with no header, else the post type.
func activityKind(post Post) string {
	switch post.HeaderExt {
	case "pm", "review":
		if post.HeaderType != "" {
			return post.HeaderType
		}
	case "release", "memo":
		return post.HeaderExt
	case "":
		if !strings.HasPrefix(post.Branch, "gitmsg/") {
			return "commit"
		}
	}
	return string(post.Type)
}

// activityGlyph returns the glyph of a timeline row as the timeline shows it: the icon of a review, else the item in its state; a code commit has none.
func activityGlyph(post Post) string {
	switch post.Action {
	case "approved":
		return "✓"
	case "changes-requested":
		return "✗"
	}
	return protocol.TypeGlyph(activityKind(post), post.HeaderState)
}
