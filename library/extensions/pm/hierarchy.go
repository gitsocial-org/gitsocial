// hierarchy.go - Issue parent/root derivation and children queries (GITPM.md §1.7)
package pm

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// DeriveHierarchy resolves the parent and root header refs for a child issue
// from a user-supplied parent ref, per GITPM.md §1.7: a direct child of a
// top-level issue carries only root (which references that parent, no parent
// field), while a nested child carries both parent (immediate) and root
// (top-level ancestor). Returns localized "#commit:" ref strings ready for
// CreateIssueOptions/UpdateIssueOptions. An empty parentRef yields empty refs
// (clears hierarchy). selfRef, when non-empty, is the issue being edited; the
// parent must not be it nor appear anywhere in its ancestry (cycle prevention).
func DeriveHierarchy(ws gitmsg.Workspace, parentRef, selfRef string) (parent, root string, err error) {
	defaultRepoURL := ws.RepoURL
	if strings.TrimSpace(parentRef) == "" {
		return "", "", nil
	}
	parentItem, err := pmItemByRef(ws, parentRef, string(ItemTypeIssue), true)
	if err != nil {
		return "", "", errors.New(notFoundMessage("parent issue", parentRef, err))
	}
	if selfRef != "" {
		if selfItem, err := GetPMItemByRef(ws, selfRef); err == nil {
			selfKey := itemKey(*selfItem)
			if itemKey(*parentItem) == selfKey {
				return "", "", fmt.Errorf("an issue cannot be its own parent")
			}
			if err := ensureNoCycle(parentItem, selfKey); err != nil {
				return "", "", err
			}
		}
	}
	parentRefStr := localizedCommitRef(protocol.ResolvedRef{RepoURL: parentItem.RepoURL, Hash: parentItem.Hash, Branch: parentItem.Branch}, defaultRepoURL)
	if parentItem.RootHash != "" {
		rootRefStr := localizedCommitRef(protocol.ResolvedRef{RepoURL: parentItem.RootRepoURL, Hash: parentItem.RootHash, Branch: parentItem.RootBranch}, defaultRepoURL)
		return parentRefStr, rootRefStr, nil
	}
	// Parent is top-level: the child is a direct child carrying only root.
	return "", parentRefStr, nil
}

// resolveHierarchy fills a child issue's root when the caller named only a
// parent. GITPM.md §1.7 keeps `root` alone at the first level (parent and root
// are the same commit there) and both fields below it, and DeriveHierarchy
// reads a missing root as "this parent is top-level", so a caller that skips
// the derivation mis-roots every level beneath it.
func resolveHierarchy(ws gitmsg.Workspace, opts *CreateIssueOptions, selfRef string) error {
	parent, root, err := DeriveHierarchy(ws, opts.Parent, selfRef)
	if err != nil {
		return err
	}
	opts.Parent, opts.Root = parent, root
	return nil
}

// localizedCommitRef builds the "#commit:" text of a stored reference, with no repository when it is the workspace, so a header stays workspace-relative.
func localizedCommitRef(ref protocol.ResolvedRef, defaultRepoURL protocol.RepoID) string {
	if ref.RepoURL == defaultRepoURL {
		ref.RepoURL = ""
	}
	return protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
}

// itemKey returns the commit key of a PM item row.
func itemKey(item PMItem) protocol.CommitKey {
	return protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}
}

// ensureNoCycle walks the candidate parent's ancestry (immediate parent, then
// root) and errors if selfKey appears — preventing an edit that would make an
// issue a descendant of itself. The hierarchy is shallow, so the walk is short;
// a visited guard defends against malformed data.
func ensureNoCycle(start *PMItem, selfKey protocol.CommitKey) error {
	visited := map[protocol.CommitKey]bool{}
	cur := start
	for cur != nil {
		key := itemKey(*cur)
		if key == selfKey {
			return fmt.Errorf("parent would create a hierarchy cycle")
		}
		if visited[key] {
			return nil
		}
		visited[key] = true
		var next *PMItem
		if cur.ParentHash != "" {
			next, _ = GetPMItem(protocol.CommitKey{RepoURL: cur.ParentRepoURL, Hash: cur.ParentHash})
		} else if cur.RootHash != "" {
			next, _ = GetPMItem(protocol.CommitKey{RepoURL: cur.RootRepoURL, Hash: cur.RootHash})
		}
		cur = next
	}
	return nil
}

// childSelectColumns selects the extension and effective commit columns needed
// to build an Issue from a direct pm_items/core_commits join.
const childSelectColumns = `c.repo_url, c.hash, c.branch,
	       c.effective_author_name, c.effective_author_email, c.effective_message, c.effective_timestamp,
	       p.state, p.assignees, p.due,
	       p.milestone_repo_url, p.milestone_hash, p.milestone_branch,
	       p.sprint_repo_url, p.sprint_hash, p.sprint_branch,
	       p.parent_repo_url, p.parent_hash, p.parent_branch,
	       p.root_repo_url, p.root_hash, p.root_branch,
	       c.labels`

// GetChildIssues returns the direct children of the given issue (GITPM.md §1.7):
// issues whose parent is the issue, plus direct children of a top-level issue
// that carry only root = the issue (no parent field), each matched by repository and hash. Drives from pm_items
// joined to core_commits — the WHERE is highly selective on extension columns,
// so this bypasses the resolved view per the cache guidelines. Excludes edit,
// retracted, stale, and virtual commits, mirroring GetIssues filtering.
func GetChildIssues(key protocol.CommitKey) Result[[]Issue] {
	items, err := cache.QueryLocked(func(db *sql.DB) ([]PMItem, error) {
		query := `SELECT ` + childSelectColumns + `
			FROM pm_items p
			JOIN core_commits c ON p.repo_url = c.repo_url AND p.hash = c.hash AND p.branch = c.branch
			WHERE p.type = ?
			  AND (
			    (p.parent_repo_url = ? AND p.parent_hash = ?)
			    OR (p.root_repo_url = ? AND p.root_hash = ?
			        AND (p.parent_hash IS NULL OR p.parent_hash = ''))
			  )
			  AND NOT c.is_edit_commit AND NOT c.is_retracted
			  AND c.is_virtual = 0 AND c.stale_since IS NULL
			ORDER BY c.effective_timestamp ASC`
		rows, err := db.Query(query, string(ItemTypeIssue), key.RepoURL, key.Hash, key.RepoURL, key.Hash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []PMItem
		for rows.Next() {
			item, err := scanChildRow(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, *item)
		}
		return out, rows.Err()
	})
	if err != nil {
		return result.Err[[]Issue]("QUERY_FAILED", err.Error())
	}
	issues := make([]Issue, len(items))
	for i, item := range items {
		issues[i] = PMItemToIssue(item)
	}
	return result.Ok(issues)
}

// scanChildRow scans a childSelectColumns row into a PMItem.
func scanChildRow(rows *sql.Rows) (*PMItem, error) {
	var item PMItem
	var content, ts, assignees, due, labels sql.NullString
	var milestone, sprint, parent, root [3]sql.NullString
	if err := rows.Scan(
		&item.RepoURL, &item.Hash, &item.Branch,
		&item.AuthorName, &item.AuthorEmail, &content, &ts,
		&item.State, &assignees, &due,
		&milestone[0], &milestone[1], &milestone[2],
		&sprint[0], &sprint[1], &sprint[2],
		&parent[0], &parent[1], &parent[2],
		&root[0], &root[1], &root[2],
		&labels,
	); err != nil {
		return nil, err
	}
	item.Assignees, item.Due, item.Labels = assignees.String, due.String, labels.String
	setItemRefs(&item, milestone, sprint, parent, root)
	item.Type = string(ItemTypeIssue)
	if content.Valid {
		item.Content = protocol.ExtractCleanContent(content.String)
	}
	if ts.Valid {
		item.Timestamp, _ = time.Parse(time.RFC3339, ts.String)
	}
	return &item, nil
}
