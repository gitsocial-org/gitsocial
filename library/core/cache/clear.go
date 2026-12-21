// clear.go - Cache clearing operations for database and repositories
package cache

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// repoRowDeletes removes the rows of one repository from each table keyed by it; the FTS rows go first, while core_commits still names their rowids.
var repoRowDeletes = []string{
	"DELETE FROM core_fts WHERE rowid IN (SELECT rowid FROM core_commits WHERE repo_url = ?)",
	"DELETE FROM pm_assignees WHERE repo_url = ?",
	"DELETE FROM pm_links WHERE from_repo_url = ? OR to_repo_url = ?",
	"DELETE FROM pm_items WHERE repo_url = ?",
	"DELETE FROM review_reviewers WHERE repo_url = ?",
	"DELETE FROM review_branch_observations WHERE repo_url = ?",
	"DELETE FROM review_items WHERE repo_url = ?",
	"DELETE FROM release_sbom_cache WHERE repo_url = ?",
	"DELETE FROM release_items WHERE repo_url = ?",
	"DELETE FROM memo_items WHERE repo_url = ?",
	"DELETE FROM social_items WHERE repo_url = ?",
	"DELETE FROM social_interactions WHERE repo_url = ?",
	"DELETE FROM core_commits_version WHERE edit_repo_url = ? OR canonical_repo_url = ?",
	"DELETE FROM core_edit_acceptances WHERE edit_repo_url = ?",
	"DELETE FROM core_edit_declines WHERE edit_repo_url = ?",
	"DELETE FROM core_notification_state WHERE repo_url = ?",
	"DELETE FROM core_mentions WHERE repo_url = ?",
	"DELETE FROM core_trailer_refs WHERE repo_url = ?",
	"DELETE FROM core_labels WHERE repo_url = ?",
	"DELETE FROM core_signatures_waiting WHERE repo_url = ?",
	"DELETE FROM core_merge_signers WHERE repo_url = ?",
	"DELETE FROM core_commits WHERE repo_url = ?",
}

// repoRecordDeletes removes the repository itself: its record, its meta rows, its fetch ranges, its follower rows, its lists, its sync gate and its clone fact; a member row of a list stays.
var repoRecordDeletes = []string{
	"DELETE FROM core_sync_tips WHERE key = 'workspace:' || ? OR key = 'workspace-dir:' || ?",
	"DELETE FROM social_followers WHERE repo_url = ? OR workspace_url = ?",
	"DELETE FROM social_repo_list_repositories WHERE owner_repo_url = ?",
	"DELETE FROM social_repo_lists WHERE repo_url = ?",
	"DELETE FROM core_fetch_ranges WHERE repo_url = ?",
	"DELETE FROM core_repository_meta WHERE repo_url = ?",
	"DELETE FROM core_repositories WHERE url = ?",
}

// deleteRepoRows runs each delete with the repository URL in every placeholder; a table of an extension that is not registered is skipped.
func deleteRepoRows(tx *sql.Tx, repoURL protocol.RepoID, deletes []string) error {
	for _, q := range deletes {
		args := make([]interface{}, strings.Count(q, "?"))
		for i := range args {
			args[i] = repoURL
		}
		if _, err := tx.Exec(q, args...); err != nil && !strings.Contains(err.Error(), "no such table") {
			return fmt.Errorf("delete %q: %w", q, err)
		}
	}
	return nil
}

// ClearDatabase closes the pool of this process and deletes the cache files under the exclusive pool lock, as a reseed does; while another process holds the pool it deletes nothing and opens the pool of this process again.
func ClearDatabase(cacheDir string) error {
	wasOpen := DB() != nil
	Reset()
	if _, err := os.Stat(cacheDir); os.IsNotExist(err) {
		return nil
	}
	openLock, _ := takeLock(filepath.Join(cacheDir, "open.lock"), true, true)
	lock, err := takeLock(filepath.Join(cacheDir, "cache.lock"), true, false)
	if err != nil {
		// The own pool holds the shared lock, so it closes before the exclusive lock; Open takes the open lock again.
		closeLock(openLock)
		if wasOpen {
			if openErr := Open(cacheDir); openErr != nil {
				log.Warn("cache not opened again after a refused clear", "error", openErr)
			}
		}
		return errCacheHeld
	}
	defer closeLock(openLock)
	defer closeLock(lock)
	return removeCacheFiles(filepath.Join(cacheDir, "cache.db"))
}

// ClearRepositories removes all cached repository directories.
func ClearRepositories(cacheDir string) error {
	reposDir := filepath.Join(cacheDir, "repositories")
	if err := os.RemoveAll(reposDir); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ClearForks removes all fork bare repo directories.
func ClearForks(cacheDir string) error {
	forksDir := filepath.Join(cacheDir, "forks")
	if err := os.RemoveAll(forksDir); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeleteRepository deletes every row of one repository, its record included.
func DeleteRepository(repoURL protocol.RepoID) error {
	return ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := deleteRepoRows(tx, repoURL, repoRowDeletes); err != nil {
			return err
		}
		if err := deleteRepoRows(tx, repoURL, repoRecordDeletes); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// DeleteOldIdentity deletes each row of an identity that older code gave the workspace, its record, its sync tip and its clone fact included, and moves the read state of notifications, which is found by the hash, to the identity; a cache with no row of it is not written.
func DeleteOldIdentity(oldIdentity, identity protocol.RepoID) error {
	return ExecLocked(func(db *sql.DB) error {
		var found bool
		if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM core_commits WHERE repo_url = ?) OR EXISTS(SELECT 1 FROM core_repositories WHERE url = ?) OR EXISTS(SELECT 1 FROM core_sync_tips WHERE key IN ('workspace:' || ?, 'workspace-dir:' || ?)) OR EXISTS(SELECT 1 FROM core_notification_state WHERE repo_url = ?)`, oldIdentity, oldIdentity, oldIdentity, oldIdentity, oldIdentity).Scan(&found); err != nil || !found {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		var deletes []string
		for _, q := range append(append([]string{}, repoRowDeletes...), repoRecordDeletes...) {
			if !strings.Contains(q, "core_notification_state") {
				deletes = append(deletes, q)
			}
		}
		// A member row with the old identity holds its user information, and the next list sync writes the member again.
		deletes = append(deletes, "DELETE FROM core_list_repositories WHERE repo_url = ?")
		if err := deleteRepoRows(tx, oldIdentity, deletes); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE OR IGNORE core_notification_state SET repo_url = ? WHERE repo_url = ?`, identity, oldIdentity); err != nil {
			return fmt.Errorf("move the read state: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM core_notification_state WHERE repo_url = ?`, oldIdentity); err != nil {
			return fmt.Errorf("move the read state: %w", err)
		}
		return tx.Commit()
	})
}

// ClearAll clears database, repositories, and forks.
func ClearAll(cacheDir string) error {
	if err := ClearDatabase(cacheDir); err != nil {
		return err
	}
	if err := ClearRepositories(cacheDir); err != nil {
		return err
	}
	return ClearForks(cacheDir)
}
