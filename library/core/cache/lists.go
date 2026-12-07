// lists.go - List metadata and repository membership operations
package cache

import (
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// WorkspaceListRepositories is the one SQL subquery of the repositories of the lists of a workspace; its one parameter is the common git directory.
const WorkspaceListRepositories = `SELECT lr.repo_url FROM core_list_repositories lr
	JOIN core_lists l ON l.git_dir = lr.git_dir AND l.id = lr.list_id WHERE lr.git_dir = ?`

type CachedList struct {
	ID           string
	Name         string
	Source       sql.NullString
	Version      string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	GitDir       string // the common git directory of the workspace of the list
	Repositories []ListRepository
}

type ListRepository struct {
	ListID  string
	RepoURL protocol.RepoID
	Branch  string
	AddedAt time.Time
}

// InsertList stores a list of the common git directory in its GitDir with all its repositories.
func InsertList(list CachedList) error {
	db := dbPtr.Load()
	if db == nil {
		return ErrNotOpen
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := writeList(tx, list.GitDir, list); err != nil {
		return err
	}
	return tx.Commit()
}

// ReplaceLists stores the lists as all the lists of the common git directory, in one transaction: each list with its repositories, and each other list of the directory goes with its members.
func ReplaceLists(gitDir string, lists []CachedList) error {
	db := dbPtr.Load()
	if db == nil {
		return ErrNotOpen
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	args := []interface{}{gitDir}
	for _, list := range lists {
		if err := writeList(tx, gitDir, list); err != nil {
			return err
		}
		args = append(args, list.ID)
	}
	kept := "(" + strings.TrimSuffix(strings.Repeat("?,", len(lists)), ",") + ")"
	if _, err := tx.Exec("DELETE FROM core_list_repositories WHERE git_dir = ? AND list_id NOT IN "+kept, args...); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM core_lists WHERE git_dir = ? AND id NOT IN "+kept, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// writeList stores one list of the common git directory with its repositories, in place of the list of the same ID.
func writeList(tx *sql.Tx, gitDir string, list CachedList) error {
	_, err := tx.Exec(`
		INSERT OR REPLACE INTO core_lists (git_dir, id, name, source, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		gitDir,
		list.ID,
		list.Name,
		list.Source,
		list.Version,
		list.CreatedAt.Format(time.RFC3339),
		list.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return err
	}

	_, err = tx.Exec("DELETE FROM core_list_repositories WHERE git_dir = ? AND list_id = ?", gitDir, list.ID)
	if err != nil {
		return err
	}

	for _, repo := range list.Repositories {
		_, err = tx.Exec(`
			INSERT OR REPLACE INTO core_list_repositories (git_dir, list_id, repo_url, branch, added_at)
			VALUES (?, ?, ?, ?, ?)`,
			gitDir,
			list.ID,
			repo.RepoURL,
			repo.Branch,
			repo.AddedAt.Format(time.RFC3339),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// GetLists returns the lists of a common git directory with their repositories.
func GetLists(gitDir string) ([]CachedList, error) {
	db := dbPtr.Load()
	if db == nil {
		return nil, ErrNotOpen
	}
	rows, err := db.Query(`SELECT id, name, source, version, created_at, updated_at, git_dir FROM core_lists WHERE git_dir = ? ORDER BY name`, gitDir)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lists []CachedList
	listIndex := make(map[string]int)

	for rows.Next() {
		var list CachedList
		var createdAt, updatedAt string

		err := rows.Scan(
			&list.ID,
			&list.Name,
			&list.Source,
			&list.Version,
			&createdAt,
			&updatedAt,
			&list.GitDir,
		)
		if err != nil {
			return nil, err
		}

		if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
			list.CreatedAt = t
		}
		if t, err := time.Parse(time.RFC3339, updatedAt); err == nil {
			list.UpdatedAt = t
		}

		listIndex[list.ID] = len(lists)
		lists = append(lists, list)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(lists) == 0 {
		return lists, nil
	}

	repoRows, err := db.Query(`SELECT list_id, repo_url, branch, added_at FROM core_list_repositories WHERE git_dir = ?`, gitDir)
	if err != nil {
		return nil, err
	}
	defer repoRows.Close()

	for repoRows.Next() {
		var repo ListRepository
		var addedAt string
		if err := repoRows.Scan(&repo.ListID, &repo.RepoURL, &repo.Branch, &addedAt); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, addedAt); err == nil {
			repo.AddedAt = t
		}
		if idx, ok := listIndex[repo.ListID]; ok {
			lists[idx].Repositories = append(lists[idx].Repositories, repo)
		}
	}

	return lists, repoRows.Err()
}

// AddRepositoryToList adds a repository to a list of a common git directory.
func AddRepositoryToList(gitDir, listID string, repoURL protocol.RepoID, branch string) error {
	db := dbPtr.Load()
	if db == nil {
		return ErrNotOpen
	}
	_, err := db.Exec(`
		INSERT OR REPLACE INTO core_list_repositories (git_dir, list_id, repo_url, branch, added_at)
		VALUES (?, ?, ?, ?, ?)`,
		gitDir, listID, repoURL, branch, time.Now().Format(time.RFC3339))
	if err != nil {
		return err
	}

	_, err = db.Exec("UPDATE core_lists SET updated_at = ? WHERE git_dir = ? AND id = ?",
		time.Now().Format(time.RFC3339), gitDir, listID)
	return err
}

// RemoveRepositoryFromList removes a repository from a list of a common git directory.
func RemoveRepositoryFromList(gitDir, listID string, repoURL protocol.RepoID) error {
	db := dbPtr.Load()
	if db == nil {
		return ErrNotOpen
	}
	_, err := db.Exec("DELETE FROM core_list_repositories WHERE git_dir = ? AND list_id = ? AND repo_url = ?",
		gitDir, listID, repoURL)
	if err != nil {
		return err
	}

	_, err = db.Exec("UPDATE core_lists SET updated_at = ? WHERE git_dir = ? AND id = ?",
		time.Now().Format(time.RFC3339), gitDir, listID)
	return err
}

// GetListIDs returns the list IDs of a common git directory.
func GetListIDs(gitDir string) ([]string, error) {
	db := dbPtr.Load()
	if db == nil {
		return nil, ErrNotOpen
	}
	rows, err := db.Query("SELECT id FROM core_lists WHERE git_dir = ?", gitDir)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListIDOf returns the ID of the list of a common git directory that a text names: the ID, else the exact name, else a name with no case, the first by ID; with no match, or a cache that cannot be read, it returns the text.
func ListIDOf(gitDir, text string) string {
	lists, err := GetLists(gitDir)
	if err != nil {
		return text
	}
	slices.SortFunc(lists, func(a, b CachedList) int { return strings.Compare(a.ID, b.ID) })
	lower := strings.ToLower(text)
	matches := []func(CachedList) bool{
		func(l CachedList) bool { return l.ID == text },
		func(l CachedList) bool { return l.Name == text },
		func(l CachedList) bool { return strings.ToLower(l.Name) == lower },
	}
	for _, match := range matches {
		for _, l := range lists {
			if match(l) {
				return l.ID
			}
		}
	}
	return text
}
