// repo_lists.go - External repository list caching and queries
package cache

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

type ExternalRepoList struct {
	RepoURL      protocol.RepoID
	ListID       string
	Name         string
	Version      string
	CommitHash   string
	CachedAt     time.Time
	Repositories []ListRepository
}

// ReplaceExternalRepoLists stores the lists as all the lists of an owner repository, in one transaction, so a list that the owner deleted leaves the cache.
func ReplaceExternalRepoLists(owner protocol.RepoID, lists []ExternalRepoList) error {
	return ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		for _, q := range []string{"DELETE FROM social_repo_list_repositories WHERE owner_repo_url = ?", "DELETE FROM social_repo_lists WHERE repo_url = ?"} {
			if _, err := tx.Exec(q, owner); err != nil {
				return err
			}
		}
		for _, list := range lists {
			if _, err := tx.Exec(`
				INSERT OR REPLACE INTO social_repo_lists (repo_url, list_id, name, version, commit_hash, cached_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
				owner, list.ListID, list.Name, list.Version, list.CommitHash, list.CachedAt.Format(time.RFC3339)); err != nil {
				return err
			}
			for _, repo := range list.Repositories {
				if _, err := tx.Exec(`
					INSERT OR REPLACE INTO social_repo_list_repositories (owner_repo_url, list_id, repo_url, branch)
					VALUES (?, ?, ?, ?)`,
					owner, list.ListID, repo.RepoURL, repo.Branch); err != nil {
					return err
				}
			}
		}
		return tx.Commit()
	})
}

// GetExternalRepoLists returns all lists defined by a repository.
func GetExternalRepoLists(repoURL protocol.RepoID) ([]ExternalRepoList, error) {
	db := dbPtr.Load()
	if db == nil {
		return nil, ErrNotOpen
	}
	rows, err := db.Query(`
		SELECT repo_url, list_id, name, version, commit_hash, cached_at
		FROM social_repo_lists WHERE repo_url = ?
		ORDER BY name`, repoURL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lists []ExternalRepoList
	listIndex := make(map[string]int)

	for rows.Next() {
		var list ExternalRepoList
		var cachedAt string
		var commitHash *string

		err := rows.Scan(
			&list.RepoURL,
			&list.ListID,
			&list.Name,
			&list.Version,
			&commitHash,
			&cachedAt,
		)
		if err != nil {
			return nil, err
		}

		if t, err := time.Parse(time.RFC3339, cachedAt); err == nil {
			list.CachedAt = t
		}
		if commitHash != nil {
			list.CommitHash = *commitHash
		}

		key := string(list.RepoURL) + ":" + list.ListID
		listIndex[key] = len(lists)
		lists = append(lists, list)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(lists) == 0 {
		return lists, nil
	}

	repoQuery := `SELECT owner_repo_url, list_id, repo_url, branch
		FROM social_repo_list_repositories
		WHERE owner_repo_url = ?`

	repoRows, err := db.Query(repoQuery, repoURL)
	if err != nil {
		return nil, err
	}
	defer repoRows.Close()

	for repoRows.Next() {
		var ownerURL, listID, branch string
		var repoURLVal protocol.RepoID
		if err := repoRows.Scan(&ownerURL, &listID, &repoURLVal, &branch); err != nil {
			return nil, err
		}
		key := ownerURL + ":" + listID
		if idx, ok := listIndex[key]; ok {
			lists[idx].Repositories = append(lists[idx].Repositories, ListRepository{
				ListID:  listID,
				RepoURL: repoURLVal,
				Branch:  branch,
			})
		}
	}

	return lists, repoRows.Err()
}
