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

// listRepositories returns the repositories of the lists of the workspace, which the cache keeps under its common git directory.
func listRepositories(ws gitmsg.Workspace) ([]protocol.RepoID, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]protocol.RepoID, error) {
		rows, err := db.Query(`SELECT DISTINCT repo_url FROM (`+cache.WorkspaceListRepositories+`)`, ws.CommonDir)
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

// activityEvents reads the timeline rows of one repository with their read state and marks: the source of a fork drops a copy of a workspace commit.
func activityEvents(ws gitmsg.Workspace, repoURL protocol.RepoID, isFork bool, setAt time.Time, unreadOnly bool) ([]Notification, error) {
	where, sourceArgs := repoTimelineWhere(repoURL)
	if isFork {
		where, sourceArgs = forkTimelineWhere(ws, []protocol.RepoID{repoURL})
	}
	where, sourceArgs = timelineSource(where, sourceArgs, "")
	// The event is an act, so its filter, its actor and its time read the actor columns of the view.
	withActor := strings.Replace(baseSelectFromView, "FROM social_items_resolved v", ", v.actor_name, v.actor_email, v.actor_timestamp\n\tFROM social_items_resolved v", 1)
	query := `SELECT t.*, r.hash IS NOT NULL FROM (` + withActor + where +
		` AND v.actor_timestamp > ? AND LOWER(v.actor_email) != ?) t ` + cache.ReadStateJoin("r", "t.repo_url", "t.hash")
	if unreadOnly {
		query += " WHERE r.hash IS NULL"
	}
	args := slices.Concat([]interface{}{ws.RepoURL}, sourceArgs, []interface{}{setAt.UTC().Format(time.RFC3339), resolve.PersonKey(ws.Email)})
	events, err := cache.QueryLocked(func(db *sql.DB) ([]Notification, error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var events []Notification
		for rows.Next() {
			var isRead bool
			var actor resolve.Author
			var actorTime string
			item, err := scanResolvedRow(rows, &actor.Name, &actor.Email, &actorTime, &isRead)
			if err != nil {
				return nil, err
			}
			at, _ := time.Parse(time.RFC3339, actorTime) // the cache writes RFC3339; a zero time sorts last
			post := timelinePost(*item)
			post.Display.IsWorkspacePost = item.RepoURL == ws.RepoURL
			events = append(events, Notification{
				ID:        post.ID,
				Type:      NotificationTypeActivity,
				Item:      &post,
				Actor:     actor,
				ActorRepo: item.RepoURL,
				Timestamp: at,
				IsRead:    isRead,
			})
		}
		return events, rows.Err()
	})
	if err != nil {
		return nil, err
	}
	posts := make([]Post, len(events))
	for i, e := range events {
		posts[i] = *e.Item
	}
	markItems(posts)
	for i := range events {
		events[i].Item = &posts[i]
	}
	return events, nil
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
		if IsCodeCommit(post) {
			return "commit"
		}
	}
	return string(post.Type)
}

// IsCodeCommit reports whether a post is a commit of a code branch with no GitMsg header, not an item.
func IsCodeCommit(post Post) bool {
	return post.HeaderExt == "" && !strings.HasPrefix(post.Branch, "gitmsg/")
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
