// items.go - PM item queries and cache operations
package pm

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type PMItem struct {
	RepoURL          protocol.RepoID
	Hash             string
	Branch           string
	Type             string
	State            string
	Assignees        string
	Due              string
	StartDate        string
	EndDate          string
	MilestoneRepoURL protocol.RepoID
	MilestoneHash    string
	MilestoneBranch  string
	SprintRepoURL    protocol.RepoID
	SprintHash       string
	SprintBranch     string
	ParentRepoURL    protocol.RepoID
	ParentHash       string
	ParentBranch     string
	RootRepoURL      protocol.RepoID
	RootHash         string
	RootBranch       string
	Labels           string
	// Derived from core_commits via JOIN
	Origin           *protocol.Origin
	Content          string
	AuthorName       string
	AuthorEmail      string
	Timestamp        time.Time
	EditOf           string
	IsRetracted      bool
	IsEdited         bool
	HasProposedEdits bool
	IsVirtual        bool
	// Derived from social_interactions
	Comments int
	// Adopts names the original this copy adopts, and AdoptedRefs carries the copy's own GitMsg-Ref trailers, both read from its raw message
	Adopts      string
	AdoptedRefs []protocol.Ref
}

// rowKeyOf returns the key of the cache row that a PM item was read from or is written to.
func rowKeyOf(item PMItem) cache.RowKey {
	return cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}, Branch: item.Branch}
}

var baseSelectFromView = cache.ResolvedSelect("pm_items_resolved", `v.type, v.state,
       v.assignees, v.due, v.start_date, v.end_date,
       v.milestone_repo_url, v.milestone_hash, v.milestone_branch,
       v.sprint_repo_url, v.sprint_hash, v.sprint_branch,
       v.parent_repo_url, v.parent_hash, v.parent_branch,
       v.root_repo_url, v.root_hash, v.root_branch,
       v.labels`)

// InsertPMItem inserts or updates a PM item in the cache database.
// Wrapped in a single transaction with the pm_assignees rebuild so search
// can never observe a stale linking-table state.
func InsertPMItem(item PMItem) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.Exec(`
			INSERT INTO pm_items
			(repo_url, hash, branch, type, state, assignees, due, start_date, end_date, milestone_repo_url, milestone_hash, milestone_branch, sprint_repo_url, sprint_hash, sprint_branch, parent_repo_url, parent_hash, parent_branch, root_repo_url, root_hash, root_branch)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
				type = excluded.type,
				state = excluded.state,
				assignees = excluded.assignees,
				due = excluded.due,
				start_date = excluded.start_date,
				end_date = excluded.end_date,
				milestone_repo_url = excluded.milestone_repo_url,
				milestone_hash = excluded.milestone_hash,
				milestone_branch = excluded.milestone_branch,
				sprint_repo_url = excluded.sprint_repo_url,
				sprint_hash = excluded.sprint_hash,
				sprint_branch = excluded.sprint_branch,
				parent_repo_url = excluded.parent_repo_url,
				parent_hash = excluded.parent_hash,
				parent_branch = excluded.parent_branch,
				root_repo_url = excluded.root_repo_url,
				root_hash = excluded.root_hash,
				root_branch = excluded.root_branch`,
			item.RepoURL, item.Hash, item.Branch,
			item.Type, item.State, cache.ToNullString(item.Assignees),
			cache.ToNullString(item.Due), cache.ToNullString(item.StartDate), cache.ToNullString(item.EndDate),
			cache.ToNullString(string(item.MilestoneRepoURL)), cache.ToNullString(item.MilestoneHash), cache.ToNullString(item.MilestoneBranch),
			cache.ToNullString(string(item.SprintRepoURL)), cache.ToNullString(item.SprintHash), cache.ToNullString(item.SprintBranch),
			cache.ToNullString(string(item.ParentRepoURL)), cache.ToNullString(item.ParentHash), cache.ToNullString(item.ParentBranch),
			cache.ToNullString(string(item.RootRepoURL)), cache.ToNullString(item.RootHash), cache.ToNullString(item.RootBranch),
		); err != nil {
			return err
		}
		if err := cache.RebuildCSVLinkingTable(tx, "pm_assignees", "email",
			rowKeyOf(item), item.Assignees); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// InsertPMItems batch-inserts multiple PM items in a single transaction.
func InsertPMItems(items []PMItem) error {
	if len(items) == 0 {
		return nil
	}
	return cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		stmt, err := tx.Prepare(`
			INSERT INTO pm_items
			(repo_url, hash, branch, type, state, assignees, due, start_date, end_date, milestone_repo_url, milestone_hash, milestone_branch, sprint_repo_url, sprint_hash, sprint_branch, parent_repo_url, parent_hash, parent_branch, root_repo_url, root_hash, root_branch)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
				type = excluded.type,
				state = excluded.state,
				assignees = excluded.assignees,
				due = excluded.due,
				start_date = excluded.start_date,
				end_date = excluded.end_date,
				milestone_repo_url = excluded.milestone_repo_url,
				milestone_hash = excluded.milestone_hash,
				milestone_branch = excluded.milestone_branch,
				sprint_repo_url = excluded.sprint_repo_url,
				sprint_hash = excluded.sprint_hash,
				sprint_branch = excluded.sprint_branch,
				parent_repo_url = excluded.parent_repo_url,
				parent_hash = excluded.parent_hash,
				parent_branch = excluded.parent_branch,
				root_repo_url = excluded.root_repo_url,
				root_hash = excluded.root_hash,
				root_branch = excluded.root_branch`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, item := range items {
			if _, err := stmt.Exec(
				item.RepoURL, item.Hash, item.Branch,
				item.Type, item.State,
				cache.ToNullString(item.Assignees), cache.ToNullString(item.Due), cache.ToNullString(item.StartDate), cache.ToNullString(item.EndDate),
				cache.ToNullString(string(item.MilestoneRepoURL)), cache.ToNullString(item.MilestoneHash), cache.ToNullString(item.MilestoneBranch),
				cache.ToNullString(string(item.SprintRepoURL)), cache.ToNullString(item.SprintHash), cache.ToNullString(item.SprintBranch),
				cache.ToNullString(string(item.ParentRepoURL)), cache.ToNullString(item.ParentHash), cache.ToNullString(item.ParentBranch),
				cache.ToNullString(string(item.RootRepoURL)), cache.ToNullString(item.RootHash), cache.ToNullString(item.RootBranch),
			); err != nil {
				return err
			}
			if err := cache.RebuildCSVLinkingTable(tx, "pm_assignees", "email",
				rowKeyOf(item), item.Assignees); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

// IsItemRetracted reports whether the canonical PM item of this repository
// and hash has a retraction edit recorded, read from its live row first. Bypasses the resolved view's
// is_retracted filter so callers (e.g., CloseIssue from auto-close) can
// distinguish "issue retracted" from "issue not found" — both look the
// same to GetPMItem.
func IsItemRetracted(key protocol.CommitKey) (bool, error) {
	return cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var isRetracted int
		err := db.QueryRow(`
			SELECT c.is_retracted FROM core_commits c
			WHERE c.repo_url = ? AND c.hash = ?
			ORDER BY `+cache.LiveFirstOrder("c")+`, c.branch LIMIT 1`,
			key.RepoURL, key.Hash).Scan(&isRetracted)
		if err != nil {
			return false, err
		}
		return isRetracted == 1, nil
	})
}

// GetPMItem returns an item by its repository and hash, the live row first, then a virtual row, then a stale row.
func GetPMItem(key protocol.CommitKey) (*PMItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*PMItem, error) {
		query := baseSelectFromView + `
			WHERE v.repo_url = ? AND v.hash = ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.branch LIMIT 1`
		row := db.QueryRow(query, key.RepoURL, key.Hash)
		return scanResolvedRow(row)
	})
}

// GetPMItemByRef returns the PM item that a reference from a user names, by gitmsg.UserRef in the standard groups of the workspace.
func GetPMItemByRef(ws gitmsg.Workspace, refStr string) (*PMItem, error) {
	return pmItemByRef(ws, refStr, "", false)
}

// pmItemByRef returns the PM item of a type, "" for each, that a reference from a user names; a write stops when one hash is in two repositories of one group.
func pmItemByRef(ws gitmsg.Workspace, refStr, itemType string, write bool) (*PMItem, error) {
	candidates := func(repo protocol.RepoID, prefix string) ([]protocol.CommitKey, []protocol.CommitKey, error) {
		return cache.ItemCandidates("pm_items_resolved", "(? = '' OR v.type = ?)", []any{itemType, itemType}, repo, prefix)
	}
	key, _, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), refStr, write, candidates)
	if err != nil {
		return nil, err
	}
	item, err := GetPMItem(key)
	if err != nil {
		return nil, err
	}
	if itemType != "" && item.Type != itemType {
		return nil, sql.ErrNoRows
	}
	return item, nil
}

// notFoundMessage names an ambiguous hash prefix, and the ref itself otherwise.
func notFoundMessage(kind, ref string, err error) string {
	if errors.Is(err, sql.ErrNoRows) {
		return kind + " not found: " + ref
	}
	return err.Error()
}

// ResolveHeaderRef returns the workspace-relative ref that a header field stores for a user ref that names a PM item of a type, read as for a write; a ref that names the commit of a stored text of the field is that text, with no lookup, and an item of another type is not found.
func ResolveHeaderRef(ws gitmsg.Workspace, ref, field string, itemType ItemType, stored []string) (string, error) {
	if text, ok := StoredRef(ref, stored, ws.RepoURL); ok {
		return text, nil
	}
	return protocol.HeaderRef(ref, ws.RepoURL, func(ref string) (string, error) {
		item, err := pmItemByRef(ws, ref, string(itemType), true)
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("%s: no %s %s", field, itemType, ref)
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w", field, err)
		}
		return protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch), nil
	})
}

// ResolveHeaderRefs applies ResolveHeaderRef to each ref of a list field.
func ResolveHeaderRefs(ws gitmsg.Workspace, refs []string, field string, itemType ItemType, stored []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		resolved, err := ResolveHeaderRef(ws, ref, field, itemType, stored)
		if err != nil {
			return nil, err
		}
		if resolved != "" {
			out = append(out, resolved)
		}
	}
	return out, nil
}

type PMQuery struct {
	Types     []string
	States    []string
	RepoURL   protocol.RepoID
	RepoURLs  []protocol.RepoID
	Branch    string
	Workspace protocol.RepoID // a row of another repository is not listed when this repository has a live row of its hash
	Labels    []string
	Assignee  string
	Since     *time.Time
	Until     *time.Time
	Limit     int
	Offset    int
	Cursor    string // cache.PageCursor of the last row of the page before (keyset pagination)
	FilterStr string // Query filter string (e.g., "state:open priority:high")
	SortField string // Sort field (priority, created, due)
	SortOrder string // Sort order (asc, desc)
}

// GetPMItems queries PM items with filtering and pagination; the filter string is read with the date of the workspace value.
func GetPMItems(ws gitmsg.Workspace, q PMQuery) ([]PMItem, error) {
	var parsed Query
	if q.FilterStr != "" {
		parsed = ParseQuery(ws, q.FilterStr)
	}
	return pmItems(q, parsed)
}

// pmItems queries PM items with filtering and pagination, with the filter string of q already parsed, in the order of its sort field.
func pmItems(q PMQuery, parsed Query) ([]PMItem, error) {
	sortField, sortOrder := cmp.Or(q.SortField, parsed.SortField), cmp.Or(q.SortOrder, parsed.SortOrder)
	return pmItemsInOrder(q, parsed, buildOrderClause(sortField, sortOrder), cache.AfterCursor)
}

// pmItemsInOrder queries PM items with filtering and pagination in an order, and after reads the cursor of that order.
func pmItemsInOrder(q PMQuery, parsed Query, order string, after func(cursor string) (string, []any)) ([]PMItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]PMItem, error) {
		var args []interface{}
		var where []string
		if q.FilterStr != "" {
			filterWhere, filterArgs := parsed.BuildWhereClause()
			if filterWhere != "" {
				where = append(where, filterWhere)
				args = append(args, filterArgs...)
			}
		}

		if len(q.Types) > 0 {
			ph := strings.Repeat("?,", len(q.Types))
			ph = ph[:len(ph)-1]
			where = append(where, "v.type IN ("+ph+")")
			for _, t := range q.Types {
				args = append(args, t)
			}
		}

		if len(q.States) > 0 {
			cond, stateArgs := stateCondition(q.States)
			where = append(where, cond)
			args = append(args, stateArgs...)
		}

		if q.RepoURL != "" {
			where = append(where, "v.repo_url = ?")
			args = append(args, q.RepoURL)
		}

		if len(q.RepoURLs) > 0 {
			ph := strings.Repeat("?,", len(q.RepoURLs))
			where = append(where, "v.repo_url IN ("+ph[:len(ph)-1]+")")
			for _, u := range q.RepoURLs {
				args = append(args, u)
			}
		}

		if q.Branch != "" {
			where = append(where, "v.branch = ?")
			args = append(args, q.Branch)
		}

		if q.Workspace != "" {
			where = append(where, workspaceRowWins)
			args = append(args, q.Workspace, q.Workspace)
		}

		for _, label := range q.Labels {
			where = append(where, `v.labels LIKE ? ESCAPE '\'`)
			args = append(args, "%"+cache.EscapeLike(label)+"%")
		}

		if q.Assignee != "" {
			where = append(where, `v.assignees LIKE ? ESCAPE '\'`)
			args = append(args, "%"+cache.EscapeLike(q.Assignee)+"%")
		}

		if q.Since != nil {
			where = append(where, "v.timestamp >= ?")
			args = append(args, q.Since.Format(time.RFC3339))
		}

		if q.Until != nil {
			where = append(where, "v.timestamp <= ?")
			args = append(args, q.Until.Format(time.RFC3339))
		}

		if q.Cursor != "" {
			cond, cursorArgs := after(q.Cursor)
			where = append(where, cond)
			args = append(args, cursorArgs...)
		}

		where = append(where, cache.LiveItemFilter)

		sqlQuery := baseSelectFromView
		if len(where) > 0 {
			sqlQuery += " WHERE " + strings.Join(where, " AND ")
		}

		sqlQuery += " ORDER BY " + order

		if q.Limit > 0 {
			sqlQuery += " LIMIT ?"
			args = append(args, q.Limit)
		}
		if q.Offset > 0 && q.Cursor == "" {
			sqlQuery += " OFFSET ?"
			args = append(args, q.Offset)
		}

		rows, err := db.Query(sqlQuery, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var items []PMItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			items = append(items, *item)
		}
		return items, rows.Err()
	})
}

// workspaceHasHash is the condition that the repository of its one argument has a live row of the hash of a row of a view aliased v, with no filter of the query; it reads the key index.
const workspaceHasHash = `EXISTS (SELECT 1 FROM core_commits w WHERE w.repo_url = ? AND w.hash = v.hash
	AND NOT w.is_edit_commit AND NOT w.is_retracted AND (w.stale_since IS NULL OR w.is_virtual = 1))`

// workspaceRowWins, with the workspace as its two arguments, keeps each row of the workspace and a row of another repository only when the workspace has no live row of its hash.
const workspaceRowWins = `(v.repo_url = ? OR NOT ` + workspaceHasHash + `)`

// stateCondition returns the SQL condition of a list of states: a state as written, and a canceled state by the prefix cancel so that both spellings match (resolve.IsCanceled).
func stateCondition(states []string) (string, []interface{}) {
	conds := make([]string, 0, len(states))
	var args []interface{}
	for _, state := range states {
		if resolve.IsCanceled(state) {
			conds = append(conds, `substr(v.state, 1, 6) = 'cancel'`)
			continue
		}
		conds = append(conds, "v.state = ?")
		args = append(args, state)
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// GetPMItemsCount returns the total count of items matching the query (ignoring Limit/Cursor/Offset).
func GetPMItemsCount(ws gitmsg.Workspace, q PMQuery) (int, error) {
	q.Limit = 0
	q.Cursor = ""
	q.Offset = 0
	return cache.QueryLocked(func(db *sql.DB) (int, error) {
		var args []interface{}
		var where []string
		if q.FilterStr != "" {
			parsed := ParseQuery(ws, q.FilterStr)
			filterWhere, filterArgs := parsed.BuildWhereClause()
			if filterWhere != "" {
				where = append(where, filterWhere)
				args = append(args, filterArgs...)
			}
		}
		if len(q.Types) > 0 {
			ph := strings.Repeat("?,", len(q.Types))
			ph = ph[:len(ph)-1]
			where = append(where, "v.type IN ("+ph+")")
			for _, t := range q.Types {
				args = append(args, t)
			}
		}
		if len(q.States) > 0 {
			cond, stateArgs := stateCondition(q.States)
			where = append(where, cond)
			args = append(args, stateArgs...)
		}
		if q.RepoURL != "" {
			where = append(where, "v.repo_url = ?")
			args = append(args, q.RepoURL)
		}
		if len(q.RepoURLs) > 0 {
			ph := strings.Repeat("?,", len(q.RepoURLs))
			where = append(where, "v.repo_url IN ("+ph[:len(ph)-1]+")")
			for _, u := range q.RepoURLs {
				args = append(args, u)
			}
		}
		if q.Branch != "" {
			where = append(where, "v.branch = ?")
			args = append(args, q.Branch)
		}
		if q.Workspace != "" {
			where = append(where, workspaceRowWins)
			args = append(args, q.Workspace, q.Workspace)
		}
		where = append(where, cache.LiveItemFilter)
		query := "SELECT COUNT(*) FROM pm_items_resolved v"
		if len(where) > 0 {
			query += " WHERE " + strings.Join(where, " AND ")
		}
		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		return count, err
	})
}

// GetIssues retrieves issues with optional filtering.
func GetIssues(repoURL protocol.RepoID, branch string, states []string, cursor string, limit int) Result[[]Issue] {
	q := PMQuery{
		Types:   []string{string(ItemTypeIssue)},
		States:  states,
		RepoURL: repoURL,
		Branch:  branch,
		Cursor:  cursor,
		Limit:   limit,
	}
	items, err := pmItems(q, Query{})
	if err != nil {
		return result.Err[[]Issue]("QUERY_FAILED", err.Error())
	}
	issues := make([]Issue, len(items))
	for i, item := range items {
		issues[i] = PMItemToIssue(item)
	}
	return result.Ok(issues)
}

// GetWorkspaceIssues returns the issues a query matches in the workspace and its registered forks: a fork row of a hash that the workspace has a live row of is not listed, an adopted fork original collapses into its copy, and the limit counts the returned issues.
func GetWorkspaceIssues(ws gitmsg.Workspace, q PMQuery) ([]Issue, error) {
	workspaceURL := ws.RepoURL
	limit := q.Limit
	q.Types = []string{string(ItemTypeIssue)}
	q.RepoURL = ""
	q.RepoURLs = gitmsg.WorkspaceAndForks(ws)
	if len(ws.Forks) > 0 {
		q.Workspace = workspaceURL
	}
	adopted := adoptedOriginals(ws)
	for {
		items, err := GetPMItems(ws, q)
		if err != nil {
			return nil, err
		}
		seen := make(map[string]bool, len(items))
		issues := make([]Issue, 0, len(items))
		for _, item := range items {
			if (item.RepoURL != workspaceURL && adopted[shortKey(rowKeyOf(item).CommitKey)]) || seen[item.Hash] {
				continue
			}
			seen[item.Hash] = true
			issues = append(issues, PMItemToIssue(item))
		}
		// An adopted original or a hash of two forks drops after the query, so a short page loads again with a larger limit.
		if limit > 0 && len(issues) > limit {
			issues = issues[:limit]
		}
		if limit <= 0 || len(issues) == limit || len(items) < q.Limit {
			return issues, nil
		}
		q.Limit *= 2
	}
}

// GetIssuesWithForks retrieves issues from the workspace and registered forks, newest first.
func GetIssuesWithForks(ws gitmsg.Workspace, states []string, cursor string, limit int) Result[[]Issue] {
	issues, err := GetWorkspaceIssues(ws, PMQuery{States: states, Cursor: cursor, Limit: limit})
	if err != nil {
		return result.Err[[]Issue]("QUERY_FAILED", err.Error())
	}
	return result.Ok(issues)
}

// CountIssuesWithForks counts issues from workspace and forks.
func CountIssuesWithForks(ws gitmsg.Workspace, states []string) int {
	res := GetIssuesWithForks(ws, states, "", 0)
	if !res.Success {
		return 0
	}
	return len(res.Data)
}

// GetMilestones retrieves milestones with optional filtering.
func GetMilestones(repoURL protocol.RepoID, branch string, states []string, cursor string, limit int) Result[[]Milestone] {
	q := PMQuery{
		Types:   []string{string(ItemTypeMilestone)},
		States:  states,
		RepoURL: repoURL,
		Branch:  branch,
		Cursor:  cursor,
		Limit:   limit,
	}
	items, err := pmItems(q, Query{})
	if err != nil {
		return result.Err[[]Milestone]("QUERY_FAILED", err.Error())
	}
	progress := memberProgress("milestone")
	milestones := make([]Milestone, len(items))
	for i, item := range items {
		milestones[i] = PMItemToMilestone(item)
		milestones[i].IssueCount, milestones[i].ClosedCount = progressOf(progress, rowKeyOf(item).CommitKey)
	}
	return result.Ok(milestones)
}

// sprintOrder is the order of the sprint list: the start date descending, then the hash descending, and a sprint with no start date last.
const sprintOrder = `CASE WHEN COALESCE(v.start_date, '') = '' THEN 1 ELSE 0 END, NULLIF(v.start_date, '') DESC, v.hash DESC`

// SprintCursor returns the cursor of a page of the sprint list from its last sprint: its start date, empty for none, and its hash.
func SprintCursor(s Sprint) string {
	start := ""
	if !s.Start.IsZero() {
		start = s.Start.Format("2006-01-02")
	}
	return start + " " + protocol.RefHash(s.ID)
}

// afterSprintCursor is the condition, with its arguments, that a row of a view aliased v comes after the row of a SprintCursor in sprintOrder.
func afterSprintCursor(cursor string) (string, []any) {
	start, hash, _ := strings.Cut(cursor, " ")
	if start == "" {
		return "(COALESCE(v.start_date, '') = '' AND v.hash < ?)", []any{hash}
	}
	return "(COALESCE(v.start_date, '') = '' OR v.start_date < ? OR (v.start_date = ? AND v.hash < ?))", []any{start, start, hash}
}

// GetSprints retrieves sprints with optional filtering in sprintOrder; the cursor is a SprintCursor.
func GetSprints(repoURL protocol.RepoID, branch string, states []string, cursor string, limit int) Result[[]Sprint] {
	q := PMQuery{
		Types:   []string{string(ItemTypeSprint)},
		States:  states,
		RepoURL: repoURL,
		Branch:  branch,
		Cursor:  cursor,
		Limit:   limit,
	}
	items, err := pmItemsInOrder(q, Query{}, sprintOrder, afterSprintCursor)
	if err != nil {
		return result.Err[[]Sprint]("QUERY_FAILED", err.Error())
	}
	progress := memberProgress("sprint")
	sprints := make([]Sprint, len(items))
	for i, item := range items {
		sprints[i] = PMItemToSprint(item)
		sprints[i].IssueCount, sprints[i].ClosedCount = progressOf(progress, rowKeyOf(item).CommitKey)
	}
	return result.Ok(sprints)
}

// progressCounts maps the repository and the 12-character hash of a milestone or sprint to its member issues and those of them in state closed.
type progressCounts map[protocol.CommitKey][2]int

// progressOf returns the member count and the closed count of the milestone or sprint of a commit key.
func progressOf(p progressCounts, key protocol.CommitKey) (int, int) {
	c := p[shortKey(key)]
	return c[0], c[1]
}

// memberProgress counts the live member issues of each milestone or sprint by the repository and the hash its field names, in any state, and those in state closed (resolve.Members); a member is an issue of the repository of the milestone or sprint, field is milestone or sprint, and an error gives no counts.
func memberProgress(field string) progressCounts {
	counts, err := cache.QueryLocked(func(db *sql.DB) (progressCounts, error) {
		rows, err := db.Query(`SELECT v.`+field+`_repo_url, substr(v.`+field+`_hash, 1, 12), COUNT(*), SUM(CASE WHEN v.state = 'closed' THEN 1 ELSE 0 END)
			FROM pm_items_resolved v
			WHERE v.type = ? AND v.`+field+`_hash IS NOT NULL AND v.`+field+`_repo_url = v.repo_url AND `+cache.LiveItemFilter+`
			GROUP BY 1, 2`, string(ItemTypeIssue))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := progressCounts{}
		for rows.Next() {
			var repoURL protocol.RepoID
			var hash string
			var total, closed int
			if err := rows.Scan(&repoURL, &hash, &total, &closed); err != nil {
				return nil, err
			}
			out[shortKey(protocol.CommitKey{RepoURL: repoURL, Hash: hash})] = [2]int{total, closed}
		}
		return out, rows.Err()
	})
	if err != nil {
		log.Debug("count pm members failed", "field", field, "error", err)
	}
	return counts
}

// memberIssues returns the issues of a milestone or sprint reference (resolve.Members): each issue of the repository of the reference whose field names it by repository and hash, a relative reference naming the repository of the issue; field is milestone or sprint.
func memberIssues(ref, field string, states []string) ([]Issue, error) {
	parsed := protocol.ParseRef(ref)
	q := PMQuery{Types: []string{string(ItemTypeIssue)}, States: states, RepoURL: parsed.Repository, Limit: 1000}
	items, err := pmItems(q, Query{})
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, item := range items {
		repo, hash := item.MilestoneRepoURL, item.MilestoneHash
		if field == "sprint" {
			repo, hash = item.SprintRepoURL, item.SprintHash
		}
		if hash != "" && repo == item.RepoURL && shortKey(protocol.CommitKey{RepoURL: repo, Hash: hash}) == shortKey(protocol.CommitKey{RepoURL: item.RepoURL, Hash: parsed.Value}) {
			issues = append(issues, PMItemToIssue(item))
		}
	}
	return issues, nil
}

// scanResolvedRow scans a baseSelectFromView row (single- or multi-row query).
func scanResolvedRow(s cache.RowScanner) (*PMItem, error) {
	var item PMItem
	var assignees, due, startDate, endDate, labels sql.NullString
	var milestone, sprint, parent, root [3]sql.NullString
	meta, err := cache.ScanResolved(s,
		&item.Type, &item.State,
		&assignees, &due, &startDate, &endDate,
		&milestone[0], &milestone[1], &milestone[2],
		&sprint[0], &sprint[1], &sprint[2],
		&parent[0], &parent[1], &parent[2],
		&root[0], &root[1], &root[2],
		&labels,
	)
	if err != nil {
		return nil, err
	}
	item.Assignees, item.Due, item.StartDate, item.EndDate, item.Labels = assignees.String, due.String, startDate.String, endDate.String, labels.String
	setItemRefs(&item, milestone, sprint, parent, root)
	item.RepoURL, item.Hash, item.Branch = meta.RepoURL, meta.Hash, meta.Branch
	item.AuthorName, item.AuthorEmail = meta.AuthorName, meta.AuthorEmail
	item.Content, item.Origin, item.Timestamp = meta.Content, meta.Origin, meta.Timestamp
	item.EditOf, item.Comments = meta.EditOf.String, meta.Comments
	item.IsVirtual, item.IsRetracted = meta.IsVirtual, meta.IsRetracted
	item.IsEdited, item.HasProposedEdits = meta.IsEdited, meta.HasProposed
	if meta.RawMessage.Valid {
		if msg := protocol.ParseMessage(meta.RawMessage.String); msg != nil && msg.Header.Fields["adopts"] != "" {
			item.Adopts, item.AdoptedRefs = msg.Header.Fields["adopts"], msg.References
		}
	}
	return &item, nil
}

// setItemRefs sets the repository, hash and branch of the milestone, sprint, parent and root of an item from their scanned columns, "" for NULL.
func setItemRefs(item *PMItem, milestone, sprint, parent, root [3]sql.NullString) {
	item.MilestoneRepoURL, item.MilestoneHash, item.MilestoneBranch = protocol.RepoID(milestone[0].String), milestone[1].String, milestone[2].String
	item.SprintRepoURL, item.SprintHash, item.SprintBranch = protocol.RepoID(sprint[0].String), sprint[1].String, sprint[2].String
	item.ParentRepoURL, item.ParentHash, item.ParentBranch = protocol.RepoID(parent[0].String), parent[1].String, parent[2].String
	item.RootRepoURL, item.RootHash, item.RootBranch = protocol.RepoID(root[0].String), root[1].String, root[2].String
}

// ParseLabels parses a comma-separated scoped-label string into Label structs.
func ParseLabels(labelsStr string) []Label {
	if labelsStr == "" {
		return nil
	}
	parts := strings.Split(labelsStr, ",")
	labels := make([]Label, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if idx := strings.Index(p, "/"); idx > 0 {
			labels = append(labels, Label{Scope: p[:idx], Value: p[idx+1:]})
		} else {
			labels = append(labels, Label{Value: p})
		}
	}
	return labels
}

// parseAssignees parses comma-separated emails into a string slice.
func parseAssignees(assigneesStr string) []string {
	if assigneesStr == "" {
		return nil
	}
	parts := strings.Split(assigneesStr, ",")
	assignees := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			assignees = append(assignees, p)
		}
	}
	return assignees
}

// MessageToPMItem builds the PMItem of a row from its parsed PM message: each reference field through storedRef.
func MessageToPMItem(msg *protocol.Message, row cache.RowKey) PMItem {
	itemType := msg.Header.Fields["type"]
	if itemType == "" {
		itemType = string(ItemTypeIssue)
	}
	state := msg.Header.Fields["state"]
	if state == "" {
		state = string(StateOpen)
	}
	item := PMItem{
		RepoURL:   row.RepoURL,
		Hash:      row.Hash,
		Branch:    row.Branch,
		Type:      itemType,
		State:     state,
		Assignees: msg.Header.Fields["assignees"],
		Due:       msg.Header.Fields["due"],
		StartDate: msg.Header.Fields["start"],
		EndDate:   msg.Header.Fields["end"],
		Labels:    msg.Header.Fields["labels"],
	}
	setRef := func(field string, repo *protocol.RepoID, h, br *string) {
		if ref := storedRef(msg.Header.Fields[field], row.RepoURL, row.Branch); ref.Hash != "" {
			*repo, *h, *br = ref.RepoURL, ref.Hash, ref.Branch
		}
	}
	setRef("milestone", &item.MilestoneRepoURL, &item.MilestoneHash, &item.MilestoneBranch)
	setRef("sprint", &item.SprintRepoURL, &item.SprintHash, &item.SprintBranch)
	setRef("parent", &item.ParentRepoURL, &item.ParentHash, &item.ParentBranch)
	setRef("root", &item.RootRepoURL, &item.RootHash, &item.RootBranch)
	return item
}

// PMItemToIssue converts a PMItem to an Issue.
func PMItemToIssue(item PMItem) Issue {
	var due *time.Time
	if item.Due != "" {
		if t, err := time.Parse("2006-01-02", item.Due); err == nil {
			due = &t
		}
	}

	var milestone *protocol.ResolvedRef
	if item.MilestoneRepoURL != "" && item.MilestoneHash != "" {
		milestone = &protocol.ResolvedRef{
			RepoURL: item.MilestoneRepoURL,
			Hash:    item.MilestoneHash,
			Branch:  item.MilestoneBranch,
		}
	}

	var sprint *protocol.ResolvedRef
	if item.SprintRepoURL != "" && item.SprintHash != "" {
		sprint = &protocol.ResolvedRef{
			RepoURL: item.SprintRepoURL,
			Hash:    item.SprintHash,
			Branch:  item.SprintBranch,
		}
	}

	var parent *protocol.ResolvedRef
	if item.ParentRepoURL != "" && item.ParentHash != "" {
		parent = &protocol.ResolvedRef{
			RepoURL: item.ParentRepoURL,
			Hash:    item.ParentHash,
			Branch:  item.ParentBranch,
		}
	}

	var root *protocol.ResolvedRef
	if item.RootRepoURL != "" && item.RootHash != "" {
		root = &protocol.ResolvedRef{
			RepoURL: item.RootRepoURL,
			Hash:    item.RootHash,
			Branch:  item.RootBranch,
		}
	}

	// Each link type also takes the reverse links (resolve.Links): blocks and blocked-by are inverses, related goes both ways, and each target by repository and hash is one entry.
	var blocks, blockedBy, related []protocol.ResolvedRef
	seenBlocks := map[protocol.CommitKey]bool{}
	seenBlockedBy := map[protocol.CommitKey]bool{}
	seenRelated := map[protocol.CommitKey]bool{}
	refKey := func(r protocol.ResolvedRef) protocol.CommitKey {
		return protocol.CommitKey{RepoURL: r.RepoURL, Hash: r.Hash}
	}
	if links, err := GetLinks(protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}); err == nil {
		for _, l := range links {
			switch l.Type {
			case LinkTypeBlocks:
				if k := refKey(l.To); !seenBlocks[k] {
					seenBlocks[k] = true
					blocks = append(blocks, l.To)
				}
			case LinkTypeBlockedBy:
				if k := refKey(l.To); !seenBlockedBy[k] {
					seenBlockedBy[k] = true
					blockedBy = append(blockedBy, l.To)
				}
			case LinkTypeRelated:
				if k := refKey(l.To); !seenRelated[k] {
					seenRelated[k] = true
					related = append(related, l.To)
				}
			}
		}
	}
	if reverse, err := GetLinksTo(rowKeyOf(item).CommitKey); err == nil {
		for _, l := range reverse {
			switch l.Type {
			case LinkTypeBlocks:
				if k := l.From.CommitKey; !seenBlockedBy[k] {
					seenBlockedBy[k] = true
					blockedBy = append(blockedBy, linkSource(l))
				}
			case LinkTypeBlockedBy:
				if k := l.From.CommitKey; !seenBlocks[k] {
					seenBlocks[k] = true
					blocks = append(blocks, linkSource(l))
				}
			case LinkTypeRelated:
				if k := l.From.CommitKey; !seenRelated[k] {
					seenRelated[k] = true
					related = append(related, linkSource(l))
				}
			}
		}
	}

	subject, body := protocol.SplitSubjectBody(item.Content)
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)

	issue := Issue{
		ID:         id,
		Repository: item.RepoURL,
		Branch:     item.Branch,
		Author: resolve.Author{
			Name:  item.AuthorName,
			Email: item.AuthorEmail,
		},
		Timestamp:        item.Timestamp,
		Subject:          subject,
		Body:             body,
		State:            State(item.State),
		Assignees:        parseAssignees(item.Assignees),
		Due:              due,
		Milestone:        milestone,
		Sprint:           sprint,
		Parent:           parent,
		Root:             root,
		Blocks:           blocks,
		BlockedBy:        blockedBy,
		Related:          related,
		Labels:           ParseLabels(item.Labels),
		IsEdited:         item.IsEdited,
		HasProposedEdits: item.HasProposedEdits,
		IsRetracted:      item.IsRetracted,
		Comments:         item.Comments,
		Origin:           item.Origin,
	}
	if item.Adopts != "" {
		issue.Adopts = item.Adopts
		issue.OriginalAuthor, issue.OriginalTime = adoptedAuthor(item.Adopts, item.AdoptedRefs)
	}
	return issue
}

// PMItemToMilestone converts a PMItem to a Milestone.
func PMItemToMilestone(item PMItem) Milestone {
	var due *time.Time
	if item.Due != "" {
		if t, err := time.Parse("2006-01-02", item.Due); err == nil {
			due = &t
		}
	}

	title, body := protocol.SplitSubjectBody(item.Content)
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)

	return Milestone{
		ID:         id,
		Repository: item.RepoURL,
		Branch:     item.Branch,
		Author: resolve.Author{
			Name:  item.AuthorName,
			Email: item.AuthorEmail,
		},
		Timestamp:        item.Timestamp,
		Title:            title,
		Body:             body,
		State:            State(item.State),
		Due:              due,
		Labels:           text.SplitCSV(item.Labels),
		IsEdited:         item.IsEdited,
		HasProposedEdits: item.HasProposedEdits,
		IsRetracted:      item.IsRetracted,
		Origin:           item.Origin,
	}
}

// PMItemToSprint converts a PMItem to a Sprint.
func PMItemToSprint(item PMItem) Sprint {
	var start, end time.Time
	if item.StartDate != "" {
		start, _ = time.Parse("2006-01-02", item.StartDate)
	}
	if item.EndDate != "" {
		end, _ = time.Parse("2006-01-02", item.EndDate)
	}

	title, body := protocol.SplitSubjectBody(item.Content)
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)

	return Sprint{
		ID:         id,
		Repository: item.RepoURL,
		Branch:     item.Branch,
		Author: resolve.Author{
			Name:  item.AuthorName,
			Email: item.AuthorEmail,
		},
		Timestamp:        item.Timestamp,
		Title:            title,
		Body:             body,
		State:            SprintState(item.State),
		Start:            start,
		End:              end,
		Labels:           text.SplitCSV(item.Labels),
		IsEdited:         item.IsEdited,
		HasProposedEdits: item.HasProposedEdits,
		IsRetracted:      item.IsRetracted,
		Origin:           item.Origin,
	}
}

// priorityRank is the SQL sort rank of a row of a view aliased v by its complete labels, without case: 1 to 4 for priority/critical, high, medium and low (the known values of resolve), else 5.
const priorityRank = `COALESCE((SELECT MIN(CASE LOWER(pl.label) WHEN 'priority/critical' THEN 1 WHEN 'priority/high' THEN 2 WHEN 'priority/medium' THEN 3 WHEN 'priority/low' THEN 4 END)
	FROM core_labels pl WHERE pl.repo_url = v.repo_url AND pl.hash = v.hash AND pl.branch = v.branch), 5)`

// buildOrderClause creates SQL ORDER BY clause from sort parameters.
func buildOrderClause(sortField, sortOrder string) string {
	col := "v.timestamp"
	switch sortField {
	case "created":
		col = "v.timestamp"
	case "updated":
		col = "v.timestamp"
	case "due":
		col = "v.due"
	case "start":
		col = "v.start_date"
	case "priority":
		col = priorityRank
	}

	order := "DESC"
	if sortOrder == "asc" {
		order = "ASC"
	}

	// For date fields, put NULLs last
	if sortField == "due" || sortField == "start" {
		return "CASE WHEN " + col + " IS NULL THEN 1 ELSE 0 END, " + col + " " + order
	}

	if col == "v.timestamp" {
		return col + " " + order + ", v.hash " + order
	}
	return col + " " + order
}

// buildRetractContent creates a retraction commit message using protocol functions.
func buildRetractContent(editsRef string) (string, error) {
	header := protocol.Header{
		Ext: "pm",
		V:   "0.1.0",
		Fields: map[string]string{
			"edits":     editsRef,
			"retracted": "true",
		},
	}
	return protocol.FormatMessage("", header, nil)
}

// StoredRef returns the stored text of a reference field that names the commit that a given reference names, each read by resolve.RefKey in the repository of the workspace, where an edit writes the stored texts.
func StoredRef(given string, stored []string, repo protocol.RepoID) (string, bool) {
	key, ok := resolve.RefKey(strings.TrimSpace(given), repo)
	if !ok {
		return "", false
	}
	for _, text := range stored {
		if storedKey, ok := resolve.RefKey(text, repo); ok && storedKey.RepoURL == key.RepoURL && storedKey.Hash == key.Hash {
			return text, true
		}
	}
	return "", false
}
