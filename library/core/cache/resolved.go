// resolved.go - Shared SELECT/scan scaffolding for extension *_items_resolved views
package cache

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// ResolvedCommonColumns is the commit-level column prefix shared by every
// extension's resolved-view SELECT. Expects the view aliased as v.
const ResolvedCommonColumns = `v.repo_url, v.hash, v.branch,
       v.author_name, v.author_email, v.resolved_message, v.raw_message, v.timestamp`

// ResolvedEditorColumns are the name and the email of the editor of the latest edit of a row of a resolved view aliased v, the columns that the view of social calls editor_name and editor_email.
const ResolvedEditorColumns = `(SELECT ed.resolved_editor_name FROM core_commits ed WHERE ed.repo_url = v.repo_url AND ed.hash = v.hash AND ed.branch = v.branch),
       (SELECT ed.resolved_editor_email FROM core_commits ed WHERE ed.repo_url = v.repo_url AND ed.hash = v.hash AND ed.branch = v.branch)`

// ResolvedFlagColumns are the resolved-state flag columns shared by every
// extension's resolved-view SELECT. Expects the view aliased as v.
const ResolvedFlagColumns = `v.edits, v.is_virtual, v.is_retracted, v.has_edits`

// HasProposedColumn returns the SQL column has_proposed of the rows of itemAlias: an edit of another repository that ProposalState reads as pending; TestHasProposedColumn_equalsProposalState holds the two readers equal.
func HasProposedColumn(itemAlias string) string {
	return `EXISTS(SELECT 1 FROM core_commits_version cve
              WHERE cve.canonical_repo_url = ` + itemAlias + `.repo_url AND cve.canonical_hash = ` + itemAlias + `.hash
                AND cve.edit_repo_url != cve.canonical_repo_url
                AND NOT EXISTS (SELECT 1 FROM core_edit_acceptances d WHERE d.edit_repo_url = cve.edit_repo_url AND d.edit_hash = cve.edit_hash)
                AND NOT EXISTS (SELECT 1 FROM core_edit_declines dd WHERE dd.edit_repo_url = cve.edit_repo_url AND dd.edit_hash = cve.edit_hash)) AS has_proposed`
}

// LiveFirstOrder is the ORDER BY terms that put the live row of a hash first, then a fetched row; a caller ends the order with its preferred branch, then the branch name.
func LiveFirstOrder(alias string) string {
	return alias + ".stale_since IS NOT NULL, " + alias + ".is_virtual"
}

// LiveItemFilter keeps the rows a list shows from a resolved view aliased v: not an edit, not retracted, and live or virtual.
const LiveItemFilter = `NOT v.is_edit_commit AND NOT v.is_retracted AND (v.stale_since IS NULL OR v.is_virtual = 1)`

// PageCursor returns the cursor of a list page from the timestamp and the hash of its last row; AfterCursor reads it.
func PageCursor(timestamp time.Time, hash string) string {
	return timestamp.Format(time.RFC3339) + " " + hash
}

// AfterCursor is the condition, with its arguments, that a row of a view aliased v comes after the row of a cursor in the order timestamp DESC, hash DESC; a cursor of a timestamp alone compares the timestamp.
func AfterCursor(cursor string) (string, []any) {
	timestamp, hash, ok := strings.Cut(cursor, " ")
	if !ok {
		return "v.timestamp < ?", []any{cursor}
	}
	return "(v.timestamp < ? OR (v.timestamp = ? AND v.hash < ?))", []any{timestamp, timestamp, hash}
}

// StateIn is the condition that a state column holds one of the states, with its arguments; an absent or empty state reads as open (resolve.ItemState), in a form that keeps an index on the column usable.
func StateIn(column string, states []string) (string, []any) {
	args := make([]any, 0, len(states))
	for _, s := range states {
		args = append(args, s)
	}
	cond := column + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(states)), ",")
	if !slices.Contains(states, "open") {
		return cond + ")", args
	}
	return "(" + cond + ", '') OR " + column + " IS NULL)", args
}

// TimelineItemFilter is LiveItemFilter for the timeline, which also shows an edit that has an action and whose item is not retracted.
const TimelineItemFilter = `NOT v.is_retracted AND (v.stale_since IS NULL OR v.is_virtual = 1)
	AND (NOT v.is_edit_commit OR (v.action IS NOT NULL AND NOT EXISTS (
		SELECT 1 FROM core_commits_version rv
		JOIN core_commits rc ON rc.repo_url = rv.canonical_repo_url AND rc.hash = rv.canonical_hash
		WHERE rv.edit_repo_url = v.repo_url AND rv.edit_hash = v.hash AND rc.is_retracted = 1)))`

// LiveBranch is a scalar subquery of the branch of the live row of a hash, from the SQL expressions of its repository and hash.
func LiveBranch(repoExpr, hashExpr string) string {
	return `(SELECT lb.branch FROM core_commits lb WHERE lb.repo_url = ` + repoExpr + ` AND lb.hash = ` + hashExpr +
		` ORDER BY ` + LiveFirstOrder("lb") + `, lb.branch LIMIT 1)`
}

// EventStateMatch is the SQL test, on the columns of core_notification_state, that a row is the state of an event: a commit by its hash in each repository that holds it, a follow by its repository.
func EventStateMatch(repoExpr, hashExpr string) string {
	return `hash = ` + hashExpr + ` AND (hash <> 'follow' OR repo_url = ` + repoExpr + `)`
}

// ReadStateJoin is a LEFT JOIN that gives one row under alias only when the event of the repository and hash expressions is read.
func ReadStateJoin(alias, repoExpr, hashExpr string) string {
	return `LEFT JOIN (SELECT repo_url, hash FROM core_notification_state WHERE read_at IS NOT NULL
		GROUP BY CASE WHEN hash = 'follow' THEN repo_url END, hash) ` + alias +
		` ON ` + alias + `.hash = ` + hashExpr + ` AND (` + alias + `.hash <> 'follow' OR ` + alias + `.repo_url = ` + repoExpr + `)`
}

// CanonicalBranch is the branch of the live row of a version row's canonical, or the branch of the reference when the canonical has no row; alias names the core_commits_version row.
func CanonicalBranch(alias string) string {
	return `COALESCE(` + LiveBranch(alias+".canonical_repo_url", alias+".canonical_hash") + `, ` + alias + `.canonical_branch)`
}

// LiveItemBranch is a scalar subquery of the branch of the live row of a hash among the rows of an extension table, from the SQL expressions of its repository and hash.
func LiveItemBranch(table, repoExpr, hashExpr string) string {
	return `(SELECT li.branch FROM ` + table + ` li
		JOIN core_commits lc ON lc.repo_url = li.repo_url AND lc.hash = li.hash AND lc.branch = li.branch
		WHERE li.repo_url = ` + repoExpr + ` AND li.hash = ` + hashExpr +
		` ORDER BY ` + LiveFirstOrder("lc") + `, li.branch LIMIT 1)`
}

// ResolvedSelect builds the standard resolved-view SELECT used by extensions:
// common commit columns, the extension's own columns, flag columns, comments,
// and the has_proposed marker, FROM the given view aliased as v. Rows produced
// by this query are scanned with ScanResolved.
func ResolvedSelect(view, extensionColumns string) string {
	return `
	SELECT ` + ResolvedCommonColumns + `,
	       ` + extensionColumns + `,
	       ` + ResolvedFlagColumns + `,
	       v.comments,
	       ` + HasProposedColumn("v") + `
	FROM ` + view + ` v
`
}

// RowScanner abstracts *sql.Row and *sql.Rows so one scan function serves
// single-row and multi-row queries.
type RowScanner interface {
	Scan(dest ...any) error
}

// ResolvedMeta carries the commit-level fields of a row produced by
// ResolvedSelect. Message and RawMessage hold the unparsed values for
// extensions that parse them differently; Content, Origin and Timestamp hold
// the standard interpretation.
type ResolvedMeta struct {
	RepoURL          protocol.RepoID
	Hash             string
	Branch           string
	AuthorName       string
	AuthorEmail      string
	Message          sql.NullString // resolved_message: the latest edit's
	RawMessage       sql.NullString // raw_message: the commit's own
	Content          string         // clean content extracted from Message
	Origin           *protocol.Origin
	Timestamp        time.Time
	EditOf           sql.NullString
	IsVirtual        bool
	IsRetracted      bool
	IsEdited         bool
	HasProposedEdits bool
	Comments         int
}

// ScanResolved scans a row produced by ResolvedSelect: the shared commit
// columns wrap the extension's own columns, which land in extensionDest in order.
func ScanResolved(s RowScanner, extensionDest ...any) (*ResolvedMeta, error) {
	var m ResolvedMeta
	var ts sql.NullString
	var isVirtual, isRetracted, hasEdits, hasProposed int
	dest := make([]any, 0, 14+len(extensionDest))
	dest = append(dest, &m.RepoURL, &m.Hash, &m.Branch,
		&m.AuthorName, &m.AuthorEmail, &m.Message, &m.RawMessage, &ts)
	dest = append(dest, extensionDest...)
	dest = append(dest, &m.EditOf, &isVirtual, &isRetracted, &hasEdits, &m.Comments, &hasProposed)
	if err := s.Scan(dest...); err != nil {
		return nil, err
	}
	if m.Message.Valid {
		m.Content = protocol.ExtractCleanContent(m.Message.String)
	}
	if m.RawMessage.Valid {
		if msg := protocol.ParseMessage(m.RawMessage.String); msg != nil {
			m.Origin = protocol.ExtractOrigin(&msg.Header)
		}
	}
	if ts.Valid {
		m.Timestamp, _ = time.Parse(time.RFC3339, ts.String)
	}
	m.IsVirtual = isVirtual == 1
	m.IsRetracted = isRetracted == 1
	m.IsEdited = hasEdits == 1
	m.HasProposedEdits = hasProposed == 1
	return &m, nil
}

// itemCandidateCap is the most rows of (repository, hash) that ItemCandidates reads; one more is an error.
const itemCandidateCap = 500

// ItemCandidates returns the keys of a resolved view aliased v whose hash starts with prefix, in repo or in each repository for "", each read by its item: the item of an edit is its canonical, cond applies to the item, and a retracted item gives none. live holds each key whose item has a live or a virtual row, stale each key whose item has only stale rows, both by repository and hash; more than itemCandidateCap keys is an error.
func ItemCandidates(view, cond string, condArgs []any, repo protocol.RepoID, prefix string) (live, stale []protocol.CommitKey, err error) {
	match, args := HashPrefixMatch("m.hash", prefix)
	query := `SELECT m.repo_url, m.hash, MIN(v.stale_since IS NOT NULL AND v.is_virtual = 0) FROM ` + view + ` m
		LEFT JOIN core_commits_version cv ON cv.edit_repo_url = m.repo_url AND cv.edit_hash = m.hash
		JOIN ` + view + ` v ON v.repo_url = COALESCE(cv.canonical_repo_url, m.repo_url) AND v.hash = COALESCE(cv.canonical_hash, m.hash) AND NOT v.is_edit_commit
		WHERE ` + match + ` AND NOT v.is_retracted`
	if repo != "" {
		query += ` AND m.repo_url = ?`
		args = append(args, repo)
	}
	if cond != "" {
		query += ` AND ` + cond
		args = append(args, condArgs...)
	}
	query += fmt.Sprintf(` GROUP BY m.repo_url, m.hash ORDER BY m.repo_url, m.hash LIMIT %d`, itemCandidateCap+1)
	found, err := QueryLocked(func(db *sql.DB) ([2][]protocol.CommitKey, error) {
		var out [2][]protocol.CommitKey
		rows, err := db.Query(query, args...)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var key protocol.CommitKey
			var onlyStale bool
			if err := rows.Scan(&key.RepoURL, &key.Hash, &onlyStale); err != nil {
				return out, err
			}
			if onlyStale {
				out[1] = append(out[1], key)
			} else {
				out[0] = append(out[0], key)
			}
		}
		return out, rows.Err()
	})
	if err != nil {
		return nil, nil, fmt.Errorf("item candidates: %w", err)
	}
	if len(found[0])+len(found[1]) > itemCandidateCap {
		if len(prefix) < 12 {
			return nil, nil, fmt.Errorf("hash %q matches more than %d items: use a longer prefix", prefix, itemCandidateCap)
		}
		return nil, nil, fmt.Errorf("hash %q is in more than %d repositories: give a reference with a repository", prefix, itemCandidateCap)
	}
	return found[0], found[1], nil
}
