// links.go - Issue link operations against pm_links table
package pm

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// InsertLinks writes link rows for an issue, replacing any existing links.
func InsertLinks(repoURL, hash, branch string, blocks, blockedBy, related []protocol.ResolvedRef) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		// Delete existing links from this issue
		if _, err := db.Exec(`DELETE FROM pm_links WHERE from_repo_url = ? AND from_hash = ? AND from_branch = ?`,
			repoURL, hash, branch); err != nil {
			return err
		}
		stmt, err := db.Prepare(`INSERT OR IGNORE INTO pm_links (from_repo_url, from_hash, from_branch, to_repo_url, to_hash, to_branch, link_type) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, ref := range blocks {
			if _, err := stmt.Exec(repoURL, hash, branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeBlocks)); err != nil {
				return err
			}
		}
		for _, ref := range blockedBy {
			if _, err := stmt.Exec(repoURL, hash, branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeBlockedBy)); err != nil {
				return err
			}
		}
		for _, ref := range related {
			if _, err := stmt.Exec(repoURL, hash, branch, ref.RepoURL, ref.Hash, ref.Branch, string(LinkTypeRelated)); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetLinks returns the links the latest version of an issue declares, with the issue as their source (forward lookup).
func GetLinks(repoURL, hash, branch string) ([]Link, error) {
	latest, err := cache.GetLatestVersion(repoURL, hash, branch)
	if err != nil {
		return nil, fmt.Errorf("resolve latest version of %s: %w", hash, err)
	}
	links, err := cache.QueryLocked(func(db *sql.DB) ([]Link, error) {
		rows, err := db.Query(`SELECT from_repo_url, from_hash, from_branch, to_repo_url, to_hash, to_branch, link_type FROM pm_links WHERE from_repo_url = ? AND from_hash = ? AND from_branch = ?`,
			latest.RepoURL, latest.Hash, latest.Branch)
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
		links[i].From = protocol.ResolvedRef{RepoURL: repoURL, Hash: hash, Branch: branch}
	}
	return links, nil
}

// GetLinksTo returns the links to an issue from the latest version of each source that is not stale, with the canonical issue as their source (reverse lookup); a link names its target by repository and hash, and the branch after @ is not read (resolve.Links).
func GetLinksTo(repoURL, hash string) ([]Link, error) {
	links, err := cache.QueryLocked(func(db *sql.DB) ([]Link, error) {
		rows, err := db.Query(`SELECT l.from_repo_url, l.from_hash, l.from_branch, l.to_repo_url, l.to_hash, l.to_branch, l.link_type
			FROM pm_links l
			LEFT JOIN core_commits c ON c.repo_url = l.from_repo_url AND c.hash = l.from_hash AND c.branch = l.from_branch
			WHERE l.to_repo_url = ? AND l.to_hash = ? AND c.stale_since IS NULL`,
			repoURL, hash)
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

// currentSource returns the canonical issue of a link source, and false when the source is not the latest version of that issue.
func currentSource(from protocol.ResolvedRef) (protocol.ResolvedRef, bool, error) {
	repoURL, hash, branch, err := cache.ResolveToCanonical(from.RepoURL, from.Hash, from.Branch)
	if err != nil {
		return protocol.ResolvedRef{}, false, fmt.Errorf("resolve canonical of %s: %w", from.Hash, err)
	}
	latest, err := cache.GetLatestVersion(repoURL, hash, branch)
	if err != nil {
		return protocol.ResolvedRef{}, false, fmt.Errorf("resolve latest version of %s: %w", hash, err)
	}
	if latest.RepoURL != from.RepoURL || latest.Hash != from.Hash {
		return protocol.ResolvedRef{}, false, nil
	}
	return protocol.ResolvedRef{RepoURL: repoURL, Hash: hash, Branch: branch}, true, nil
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

// ParseRefList parses a comma-separated ref string into forward refs.
func ParseRefList(refsStr, defaultRepoURL, defaultBranch string) []protocol.ResolvedRef {
	if refsStr == "" {
		return nil
	}
	var refs []protocol.ResolvedRef
	for _, part := range splitComma(refsStr) {
		resolved := protocol.ResolveRefWithDefaults(part, defaultRepoURL, defaultBranch)
		if resolved.Hash != "" {
			refs = append(refs, resolved)
		}
	}
	return refs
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
