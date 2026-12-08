// followers.go - Follower tracking and detection from remote lists
package social

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// insertFollower records a repository that follows the workspace, with the commit of the list that names it.
func insertFollower(ws gitmsg.Workspace, listCommit protocol.CommitKey, listID string, followedAt time.Time) error {
	repoURL, commitHash := listCommit.RepoURL, listCommit.Hash
	ts := followedAt.UTC().Format(time.RFC3339)
	return cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`
			INSERT OR REPLACE INTO social_followers (repo_url, workspace_url, detected_at, list_id, commit_hash)
			VALUES (?, ?, ?, ?, ?)
		`, repoURL, ws.RepoURL, ts, listID, commitHash)
		return err
	})
}

// deleteFollower removes the record of a repository that follows the workspace.
func deleteFollower(ws gitmsg.Workspace, repoURL protocol.RepoID) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM social_followers WHERE repo_url = ? AND workspace_url = ?`, repoURL, ws.RepoURL)
		return err
	})
}

// GetFollowers returns the repository URLs that follow the workspace, newest first.
func GetFollowers(ws gitmsg.Workspace) ([]protocol.RepoID, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]protocol.RepoID, error) {
		rows, err := db.Query(`
			SELECT repo_url FROM social_followers WHERE workspace_url = ? ORDER BY detected_at DESC
		`, ws.RepoURL)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var followers []protocol.RepoID
		for rows.Next() {
			var repoURL protocol.RepoID
			if err := rows.Scan(&repoURL); err != nil {
				continue
			}
			followers = append(followers, repoURL)
		}
		return followers, nil
	})
}

// GetFollowerSet returns the same repository URLs as a lookup set.
func GetFollowerSet(ws gitmsg.Workspace) (map[protocol.RepoID]bool, error) {
	urls, err := GetFollowers(ws)
	if err != nil {
		return nil, err
	}
	followers := make(map[protocol.RepoID]bool, len(urls))
	for _, url := range urls {
		followers[url] = true
	}
	return followers, nil
}
