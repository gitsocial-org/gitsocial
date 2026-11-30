// links.go - Issue link operations against pm_links table
package pm

import (
	"cmp"
	"database/sql"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// InsertLinks writes link rows for an issue, replacing any existing links.
func InsertLinks(from cache.RowKey, blocks, blockedBy, related []protocol.ResolvedRef) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		// Delete existing links from this issue
		if _, err := db.Exec(`DELETE FROM pm_links WHERE from_repo_url = ? AND from_hash = ? AND from_branch = ?`,
			from.RepoURL, from.Hash, from.Branch); err != nil {
			return err
		}
		stmt, err := db.Prepare(`INSERT OR IGNORE INTO pm_links (from_repo_url, from_hash, from_branch, to_repo_url, to_hash, to_branch, link_type) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, ref := range blocks {
			if _, err := stmt.Exec(from.RepoURL, from.Hash, from.Branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeBlocks)); err != nil {
				return err
			}
		}
		for _, ref := range blockedBy {
			if _, err := stmt.Exec(from.RepoURL, from.Hash, from.Branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeBlockedBy)); err != nil {
				return err
			}
		}
		for _, ref := range related {
			if _, err := stmt.Exec(from.RepoURL, from.Hash, from.Branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeRelated)); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetLinks returns the links that the live row of the latest version of an issue declares, with the live row of the issue as their source (forward lookup).
func GetLinks(key protocol.CommitKey) ([]Link, error) {
	issue, ok, err := cache.LiveRow(key)
	if err != nil || !ok {
		return nil, err
	}
	latest, err := cache.GetLatestVersion(key)
	if err != nil {
		return nil, fmt.Errorf("resolve latest version of %s: %w", key.Hash, err)
	}
	source := issue
	if latest.CommitKey != key {
		if source, ok, err = cache.LiveRow(latest.CommitKey); err != nil || !ok {
			return nil, err
		}
	}
	links, err := cache.QueryLocked(func(db *sql.DB) ([]Link, error) {
		rows, err := db.Query(`SELECT from_repo_url, from_hash, from_branch, to_repo_url, to_hash, to_branch, link_type FROM pm_links WHERE from_repo_url = ? AND from_hash = ? AND from_branch = ?`,
			source.RepoURL, source.Hash, source.Branch)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanLinks(rows)
	})
	if err != nil {
		return nil, err
	}
	for i := range links {
		links[i].From = issue
	}
	return links, nil
}

// GetLinksTo returns the links to an issue from the latest version of each source that is not stale, with the canonical issue as their source (reverse lookup); a link names its target by repository and hash, and the branch after @ is not read (resolve.Links).
func GetLinksTo(target protocol.CommitKey) ([]Link, error) {
	links, err := cache.QueryLocked(func(db *sql.DB) ([]Link, error) {
		rows, err := db.Query(`SELECT l.from_repo_url, l.from_hash, l.from_branch, l.to_repo_url, l.to_hash, l.to_branch, l.link_type
			FROM pm_links l
			LEFT JOIN core_commits c ON c.repo_url = l.from_repo_url AND c.hash = l.from_hash AND c.branch = l.from_branch
			WHERE l.to_repo_url = ? AND l.to_hash = ? AND c.stale_since IS NULL`,
			target.RepoURL, target.Hash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanLinks(rows)
	})
	if err != nil {
		return nil, err
	}
	var current []Link
	for _, l := range links {
		canonical, ok, err := currentSource(l.From)
		if err != nil {
			return nil, err
		}
		if ok {
			l.From = canonical
			current = append(current, l)
		}
	}
	return current, nil
}

// currentSource returns the live row of the canonical issue of a link source, and false when the source is not the latest version of that issue.
func currentSource(from cache.RowKey) (cache.RowKey, bool, error) {
	var none cache.RowKey
	canonical, err := cache.ResolveToCanonical(from.CommitKey)
	if err != nil {
		return none, false, fmt.Errorf("resolve canonical of %s: %w", from.Hash, err)
	}
	latest, err := cache.GetLatestVersion(canonical)
	if err != nil {
		return none, false, fmt.Errorf("resolve latest version of %s: %w", canonical.Hash, err)
	}
	if latest.CommitKey != from.CommitKey {
		return none, false, nil
	}
	if canonical == from.CommitKey {
		return from, true, nil
	}
	return cache.LiveRow(canonical)
}

// linkSource returns the source row of a link as a reference.
func linkSource(l Link) protocol.ResolvedRef {
	return protocol.ResolvedRef{RepoURL: l.From.RepoURL, Hash: l.From.Hash, Branch: l.From.Branch}
}

// scanLinks reads issue link rows into links.
func scanLinks(rows *sql.Rows) ([]Link, error) {
	var links []Link
	for rows.Next() {
		var l Link
		var linkType string
		if err := rows.Scan(&l.From.RepoURL, &l.From.Hash, &l.From.Branch, &l.To.RepoURL, &l.To.Hash, &l.To.Branch, &linkType); err != nil {
			return nil, err
		}
		l.Type = LinkType(linkType)
		links = append(links, l)
	}
	return links, rows.Err()
}

// ParseRefList reads a comma-separated reference field of a message of defaultRepoURL on defaultBranch through storedRef.
func ParseRefList(refsStr string, defaultRepoURL protocol.RepoID, defaultBranch string) []protocol.ResolvedRef {
	var refs []protocol.ResolvedRef
	for _, part := range splitComma(refsStr) {
		if ref := storedRef(part, defaultRepoURL, defaultBranch); ref.Hash != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

// storedRef returns the stored form of a reference of a message of repoURL on branch: the key of resolve.RefKey with branch as the hint of a reference that has none, else, for a text that RefKey reads as no commit, the value of today, which the read rules keep as written.
func storedRef(ref string, repoURL protocol.RepoID, branch string) protocol.ResolvedRef {
	if key, ok := resolve.RefKey(ref, repoURL); ok {
		key.Branch = cmp.Or(key.Branch, branch)
		return key
	}
	return protocol.ResolveRefWithDefaults(ref, repoURL, branch)
}

// splitComma splits a comma-separated string, trimming whitespace.
func splitComma(s string) []string {
	if s == "" {
		return nil
	}
	var parts []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}
