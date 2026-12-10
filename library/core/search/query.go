// query.go - SQL query building for cross-extension search
package search

import (
	"database/sql"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// searchQuery holds the resolved search parameters for SQL building.
type searchQuery struct {
	RepoURLs  []protocol.RepoID
	Branch    string
	ListID    string
	ListIDs   []string
	ws        gitmsg.Workspace
	timeline  bool       // the source is the lists of ListIDs, the workspace and its registered forks
	noRow     bool       // a typed repository filter names no repository
	Types     []string   // social types (post, comment, etc.)
	ExtFilter *ExtFilter // extension table filter
	Since     *time.Time
	Until     *time.Time
	SQLLimit  int // pushed to SQL LIMIT; 0 = no limit

	// Text search filters (pushed to SQL for performance)
	TextSearch   string   // text to search in message and author fields
	AuthorFilter string   // author name/email substring
	HashPrefix   string   // hash prefix match (from commit:/hash: filter syntax — precise self-lookup)
	HashTerms    []string // bare hash terms; each matches as self-hash OR mention in message

	// Extension-specific SQL filters
	State      string // pm_items.state or review_items.state
	Labels     string // comma-separated labels, any match, case-insensitive
	Assignee   string // assignee email substring (pm)
	Reviewer   string // reviewer email substring (review)
	Draft      bool   // review_items.draft = 1
	Prerelease bool   // release_items.prerelease = 1
	Tag        string // release_items.tag
	Base       string // review_items.base
	Milestone  string // pm milestone name (subquery through core_commits)
	Sprint     string // pm sprint name (subquery through core_commits)
}

// TypeNames gives the values of a type filter: the social types, then each name that extFilterFromType maps.
func TypeNames() []string {
	return []string{"post", "comment", "repost", "quote", "pr", "pull-request", "pullrequest", "issue", "milestone", "sprint", "release", "feedback", "review", "memo"}
}

// extFilterFromType maps user-facing type names to extension table filters.
func extFilterFromType(typ string) *ExtFilter {
	switch strings.ToLower(typ) {
	case "pr", "pull-request", "pullrequest":
		return &ExtFilter{Table: "review_items", Type: "pull-request"}
	case "issue":
		return &ExtFilter{Table: "pm_items", Type: "issue"}
	case "milestone":
		return &ExtFilter{Table: "pm_items", Type: "milestone"}
	case "sprint":
		return &ExtFilter{Table: "pm_items", Type: "sprint"}
	case "release":
		return &ExtFilter{Table: "release_items"}
	case "feedback", "review":
		return &ExtFilter{Table: "review_items", Type: "feedback"}
	case "memo":
		return &ExtFilter{Table: "memo_items", Type: "memo"}
	}
	return nil
}

// extTable describes an extension table that search can LEFT JOIN.
type extTable struct {
	alias   string // SQL alias (si, pi, ri, rli)
	table   string // table name
	typeCol string // column for item type (type or tag)
	extName string // extension name for CASE expression
}

var allExtTables = []extTable{
	{alias: "si", table: "social_items", typeCol: "type", extName: "social"},
	{alias: "pi", table: "pm_items", typeCol: "type", extName: "pm"},
	{alias: "ri", table: "review_items", typeCol: "type", extName: "review"},
	{alias: "rli", table: "release_items", typeCol: "tag", extName: "release"},
	{alias: "mi", table: "memo_items", typeCol: "type", extName: "memo"},
}

// tableExists checks if a table exists in the database.
func tableExists(db *sql.DB, name string) bool {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count)
	return err == nil && count > 0
}

// availableTables returns extension tables that exist in the database.
func availableTables(db *sql.DB) []extTable {
	var tables []extTable
	for _, t := range allExtTables {
		if tableExists(db, t.table) {
			tables = append(tables, t)
		}
	}
	return tables
}

// buildSelect constructs the SELECT with LEFT JOINs for available extension tables.
func buildSelect(tables []extTable, hasInteractions bool) string {
	var socialTypeExpr, extCaseExpr, itemTypeExpr string

	// Build COALESCE for social type
	socialTypeExpr = "'unknown'"
	for _, t := range tables {
		if t.extName == "social" {
			socialTypeExpr = "COALESCE(si.type, 'unknown')"
			break
		}
	}

	// Build CASE for extension detection (prefer specific extensions over social)
	caseParts := make([]string, 0, len(tables))
	for _, t := range tables {
		if t.extName != "social" {
			caseParts = append(caseParts, "WHEN "+t.alias+".repo_url IS NOT NULL THEN '"+t.extName+"'")
		}
	}
	for _, t := range tables {
		if t.extName == "social" {
			caseParts = append(caseParts, "WHEN "+t.alias+".repo_url IS NOT NULL THEN '"+t.extName+"'")
		}
	}
	if len(caseParts) > 0 {
		extCaseExpr = "CASE " + strings.Join(caseParts, " ") + " ELSE 'unknown' END"
	} else {
		extCaseExpr = "'unknown'"
	}

	// Build COALESCE for item type (prefer specific extensions over social)
	typeParts := make([]string, 0, len(tables))
	for _, t := range tables {
		if t.extName != "social" {
			typeParts = append(typeParts, t.alias+"."+t.typeCol)
		}
	}
	for _, t := range tables {
		if t.extName == "social" {
			typeParts = append(typeParts, t.alias+"."+t.typeCol)
		}
	}
	if len(typeParts) > 0 {
		itemTypeExpr = "COALESCE(" + strings.Join(typeParts, ", ") + ", 'unknown')"
	} else {
		itemTypeExpr = "'unknown'"
	}

	has := aliasSet(tables)
	stateExpr := buildResolvedStateExpr(has)
	assigneesExpr := coalesceStr(has, [][2]string{{"pi", "assignees"}})
	dueExpr := coalesceStr(has, [][2]string{{"pi", "due"}})
	draftExpr := coalesceInt(has, [][2]string{{"ri", "draft"}})
	baseExpr := coalesceStr(has, [][2]string{{"ri", "base"}})
	headExpr := coalesceStr(has, [][2]string{{"ri", "head"}})
	reviewersExpr := coalesceStr(has, [][2]string{{"ri", "reviewers"}})
	tagExpr := coalesceStr(has, [][2]string{{"rli", "tag"}})
	versionExpr := coalesceStr(has, [][2]string{{"rli", "version"}})
	prereleaseExpr := coalesceInt(has, [][2]string{{"rli", "prerelease"}})
	sbomExpr := coalesceStr(has, [][2]string{{"rli", "sbom"}})
	milestoneExpr := buildMilestoneExpr(has)

	commentsExpr := "0"
	if hasInteractions {
		commentsExpr = "COALESCE(sic.comments, 0)"
	}

	query := `SELECT r.repo_url, r.hash, r.branch,
	       r.effective_author_name, r.effective_author_email, r.effective_message, r.effective_timestamp,
	       r.message as raw_message,
	       r.is_virtual, r.stale_since, r.has_edits,
	       ` + socialTypeExpr + ` as social_type,
	       ` + extCaseExpr + ` as extension,
	       ` + itemTypeExpr + ` as item_type,
	       ` + stateExpr + ` as item_state,
	       COALESCE(r.labels, '') as item_labels,
	       ` + assigneesExpr + ` as item_assignees,
	       ` + dueExpr + ` as item_due,
	       ` + draftExpr + ` as item_draft,
	       ` + baseExpr + ` as item_base,
	       ` + headExpr + ` as item_head,
	       ` + reviewersExpr + ` as item_reviewers,
	       ` + tagExpr + ` as item_tag,
	       ` + versionExpr + ` as item_version,
	       ` + prereleaseExpr + ` as item_prerelease,
	       ` + sbomExpr + ` as item_sbom,
	       ` + commentsExpr + ` as item_comments,
	       ` + milestoneExpr + ` as item_milestone,
	       ` + cache.HasProposedColumn("r") + `,
	       r.author_name, r.author_email
	` + buildFrom(tables, hasInteractions)

	return query
}

// buildFrom constructs the FROM clause with the LEFT JOINs the list and the count query share.
func buildFrom(tables []extTable, hasInteractions bool) string {
	joins := make([]string, 0, len(tables)+1)
	if hasInteractions {
		joins = append(joins, "LEFT JOIN social_interactions sic ON r.repo_url = sic.repo_url AND r.hash = sic.hash AND r.branch = sic.branch")
	}
	// Each extension row joins its own commit row, so a hash with a stale row gives one result.
	for _, t := range tables {
		joins = append(joins, "LEFT JOIN "+t.table+" "+t.alias+" ON r.repo_url = "+t.alias+".repo_url AND r.hash = "+t.alias+".hash AND r.branch = "+t.alias+".branch")
	}
	return "FROM core_commits r\n\t" + strings.Join(joins, "\n\t")
}

// aliasSet maps the alias of each available extension table to true.
func aliasSet(tables []extTable) map[string]bool {
	has := make(map[string]bool, len(tables))
	for _, t := range tables {
		has[t.alias] = true
	}
	return has
}

// buildMilestoneExpr builds an expression for the message of an item's milestone.
func buildMilestoneExpr(has map[string]bool) string {
	if !has["pi"] {
		return "''"
	}
	return `COALESCE((SELECT mc.effective_message FROM core_commits mc
		WHERE mc.repo_url = pi.milestone_repo_url AND mc.hash = pi.milestone_hash
		ORDER BY ` + cache.LiveFirstOrder("mc") + `, mc.branch LIMIT 1), '')`
}

// buildResolvedStateExpr builds a state expression that resolves through the version chain.
// Prefers the latest edit's state, falls back to the canonical's raw extension state.
func buildResolvedStateExpr(has map[string]bool) string {
	// Build subquery that gets state from the latest edit's extension row
	var editJoins []string
	var editCols []string
	if has["ri"] {
		editJoins = append(editJoins, "LEFT JOIN review_items _re ON v.edit_repo_url = _re.repo_url AND v.edit_hash = _re.hash AND v.edit_branch = _re.branch")
		editCols = append(editCols, "_re.state")
	}
	if has["pi"] {
		editJoins = append(editJoins, "LEFT JOIN pm_items _pe ON v.edit_repo_url = _pe.repo_url AND v.edit_hash = _pe.hash AND v.edit_branch = _pe.branch")
		editCols = append(editCols, "_pe.state")
	}

	// Fallback: canonical's raw state
	var rawFallbacks []string
	if has["ri"] {
		rawFallbacks = append(rawFallbacks, "ri.state")
	}
	if has["pi"] {
		rawFallbacks = append(rawFallbacks, "pi.state")
	}
	// A pull request with no state is open, the rule of resolve.ItemState that cache.StateIn holds for the review readers.
	if has["ri"] {
		rawFallbacks = append(rawFallbacks, "CASE WHEN ri.type = 'pull-request' THEN 'open' END")
	}

	if len(editJoins) == 0 {
		if len(rawFallbacks) == 0 {
			return "''"
		}
		return "COALESCE(" + strings.Join(rawFallbacks, ", ") + ", '')"
	}

	editStateExpr := "COALESCE(" + strings.Join(editCols, ", ") + ")"
	// The latest edit with a state, by its time, then its live row, then the hash, as applyEditToCanonical picks it.
	subquery := "(SELECT " + editStateExpr +
		" FROM core_commits_version v JOIN core_commits ec ON ec.repo_url = v.edit_repo_url AND ec.hash = v.edit_hash AND ec.branch = v.edit_branch " +
		strings.Join(editJoins, " ") +
		" WHERE v.canonical_repo_url = r.repo_url AND v.canonical_hash = r.hash" +
		" AND v.is_retracted = 0" +
		" AND v.edit_repo_url = v.canonical_repo_url" +
		" AND " + editStateExpr + " IS NOT NULL" +
		" ORDER BY ec.timestamp DESC, " + cache.LiveFirstOrder("ec") + ", v.edit_hash DESC LIMIT 1)"

	parts := make([]string, 0, 1+len(rawFallbacks))
	parts = append(parts, subquery)
	parts = append(parts, rawFallbacks...)
	return "COALESCE(" + strings.Join(parts, ", ") + ", '')"
}

// coalesceStr builds a COALESCE expression for text columns from available aliases.
func coalesceStr(has map[string]bool, aliasCols [][2]string) string {
	var parts []string
	for _, ac := range aliasCols {
		if has[ac[0]] {
			parts = append(parts, ac[0]+"."+ac[1])
		}
	}
	if len(parts) == 0 {
		return "''"
	}
	return "COALESCE(" + strings.Join(parts, ", ") + ", '')"
}

// coalesceInt builds a COALESCE expression for integer columns from available aliases.
func coalesceInt(has map[string]bool, aliasCols [][2]string) string {
	var parts []string
	for _, ac := range aliasCols {
		if has[ac[0]] {
			parts = append(parts, ac[0]+"."+ac[1])
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return "COALESCE(" + strings.Join(parts, ", ") + ", 0)"
}

// buildWhere constructs WHERE clause and args for search queries.
func buildWhere(q searchQuery, db *sql.DB, tables []extTable) (string, []interface{}) {
	var args []interface{}
	var where []string

	// Exclude refs/gitmsg/ config branches
	where = append(where, "r.branch NOT LIKE 'refs/gitmsg/%'")
	if q.noRow {
		where = append(where, "0")
	}

	if q.Branch != "" {
		where = append(where, "r.branch = ?")
		args = append(args, q.Branch)
	}

	if len(q.RepoURLs) > 0 {
		ph := strings.Repeat("?,", len(q.RepoURLs))
		ph = ph[:len(ph)-1]
		where = append(where, "r.repo_url IN ("+ph+")")
		for _, url := range q.RepoURLs {
			args = append(args, url)
		}
	}

	if q.ListID != "" {
		where = append(where, "r.repo_url IN (SELECT repo_url FROM core_list_repositories WHERE git_dir = ? AND list_id = ?)")
		args = append(args, q.ws.CommonDir, q.ListID)
	}

	ownRepo := q.timeline && q.ws.RepoURL != ""
	forkRepos := q.timeline && len(q.ws.Forks) > 0
	if len(q.ListIDs) > 0 || ownRepo || forkRepos {
		var orClauses []string
		if len(q.ListIDs) > 0 {
			ph := strings.Repeat("?,", len(q.ListIDs))
			ph = ph[:len(ph)-1]
			orClauses = append(orClauses, "r.repo_url IN (SELECT repo_url FROM core_list_repositories WHERE git_dir = ? AND list_id IN ("+ph+"))")
			args = append(args, q.ws.CommonDir)
			for _, id := range q.ListIDs {
				args = append(args, id)
			}
		}
		if ownRepo {
			orClauses = append(orClauses, "r.repo_url = ?")
			args = append(args, q.ws.RepoURL)
		}
		if forkRepos {
			ph := strings.Repeat("?,", len(q.ws.Forks))
			ph = ph[:len(ph)-1]
			orClauses = append(orClauses, "r.repo_url IN ("+ph+")")
			for _, url := range q.ws.Forks {
				args = append(args, url)
			}
		}
		where = append(where, "("+strings.Join(orClauses, " OR ")+")")
	}

	if q.Since != nil {
		where = append(where, "r.effective_timestamp >= ?")
		args = append(args, q.Since.Format(time.RFC3339))
	}

	if q.Until != nil {
		where = append(where, "r.effective_timestamp <= ?")
		args = append(args, q.Until.Format(time.RFC3339))
	}

	// Text search: use FTS5 index when available, fall back to LIKE
	if q.TextSearch != "" {
		if ftsAvailable(db) {
			where = append(where, "r.rowid IN (SELECT rowid FROM core_fts WHERE core_fts MATCH ?)")
			args = append(args, ftsQuery(q.TextSearch))
		} else {
			where = append(where, "(r.effective_message LIKE '%' || ? || '%' COLLATE NOCASE OR r.effective_author_name LIKE '%' || ? || '%' COLLATE NOCASE OR r.effective_author_email LIKE '%' || ? || '%' COLLATE NOCASE)")
			args = append(args, q.TextSearch, q.TextSearch, q.TextSearch)
		}
	}
	if q.AuthorFilter != "" {
		// Author search via FTS5 column-restricted MATCH ('author:term').
		// FTS5 has the author column already indexed; the LIKE fallback only
		// runs when FTS5 isn't compiled in (e.g., minimal SQLite builds).
		if ftsAvailable(db) {
			where = append(where, "r.rowid IN (SELECT rowid FROM core_fts WHERE core_fts MATCH ?)")
			args = append(args, "author:("+ftsQuery(q.AuthorFilter)+")")
		} else {
			where = append(where, "(r.effective_author_name LIKE '%' || ? || '%' COLLATE NOCASE OR r.effective_author_email LIKE '%' || ? || '%' COLLATE NOCASE)")
			args = append(args, q.AuthorFilter, q.AuthorFilter)
		}
	}
	if q.HashPrefix != "" {
		cond, condArgs := cache.HashPrefixMatch("r.hash", q.HashPrefix)
		where = append(where, cond)
		args = append(args, condArgs...)
	}
	// Bare hash terms match either the commit at that hash (self) or any commit
	// whose message mentions the hash (cherry-pick / revert / trailer / prose).
	// Each term contributes a (self OR mention) pair; pairs across terms are OR'd.
	if len(q.HashTerms) > 0 {
		var orClauses []string
		for _, h := range q.HashTerms {
			cond, condArgs := cache.HashPrefixMatch("r.hash", h)
			orClauses = append(orClauses, cond)
			args = append(args, condArgs...)
			if ftsAvailable(db) {
				orClauses = append(orClauses, "r.rowid IN (SELECT rowid FROM core_fts WHERE core_fts MATCH ?)")
				args = append(args, ftsQuery(h))
			} else {
				orClauses = append(orClauses, "r.effective_message LIKE '%' || ? || '%' COLLATE NOCASE")
				args = append(args, h)
			}
		}
		where = append(where, "("+strings.Join(orClauses, " OR ")+")")
	}

	// Social-level type filter (post, comment, repost, quote)
	if len(q.Types) > 0 {
		ph := strings.Repeat("?,", len(q.Types))
		ph = ph[:len(ph)-1]
		where = append(where, "si.type IN ("+ph+")")
		for _, t := range q.Types {
			args = append(args, t)
		}
	}

	// Cross-extension type filter (issue, pr, release, etc.)
	if q.ExtFilter != nil {
		subq := "EXISTS (SELECT 1 FROM " + q.ExtFilter.Table + " e WHERE e.repo_url = r.repo_url AND e.hash = r.hash AND e.branch = r.branch"
		if q.ExtFilter.Type != "" {
			subq += " AND e.type = ?"
			args = append(args, q.ExtFilter.Type)
		}
		subq += ")"
		where = append(where, subq)
	}

	// The state filter reads the resolved state, the same expression the list query shows; a canceled state matches each spelling (resolve.IsCanceled).
	if q.State != "" && resolve.IsCanceled(q.State) {
		where = append(where, "substr("+buildResolvedStateExpr(aliasSet(tables))+", 1, 6) = 'cancel'")
	} else if q.State != "" {
		where = append(where, buildResolvedStateExpr(aliasSet(tables))+" = ?")
		args = append(args, q.State)
	}
	if q.Draft {
		where = append(where, "EXISTS (SELECT 1 FROM review_items rir2 WHERE rir2.repo_url = r.repo_url AND rir2.hash = r.hash AND rir2.branch = r.branch AND rir2.draft = 1)")
	}
	if q.Prerelease {
		where = append(where, "EXISTS (SELECT 1 FROM release_items rli2 WHERE rli2.repo_url = r.repo_url AND rli2.hash = r.hash AND rli2.branch = r.branch AND rli2.prerelease = 1)")
	}
	if q.Tag != "" {
		where = append(where, "EXISTS (SELECT 1 FROM release_items rli3 WHERE rli3.repo_url = r.repo_url AND rli3.hash = r.hash AND rli3.branch = r.branch AND rli3.tag = ?)")
		args = append(args, q.Tag)
	}
	if q.Base != "" {
		where = append(where, "EXISTS (SELECT 1 FROM review_items rir3 WHERE rir3.repo_url = r.repo_url AND rir3.hash = r.hash AND rir3.branch = r.branch AND rir3.base = ?)")
		args = append(args, q.Base)
	}
	if q.Milestone != "" {
		where = append(where, `EXISTS (SELECT 1 FROM pm_items pir2 WHERE pir2.repo_url = r.repo_url AND pir2.hash = r.hash AND pir2.branch = r.branch
			AND pir2.milestone_hash IS NOT NULL
			AND EXISTS (SELECT 1 FROM core_commits mc WHERE mc.repo_url = pir2.milestone_repo_url AND mc.hash = pir2.milestone_hash AND mc.message LIKE ? || '%'))`)
		args = append(args, q.Milestone)
	}
	if q.Sprint != "" {
		where = append(where, `EXISTS (SELECT 1 FROM pm_items pir3 WHERE pir3.repo_url = r.repo_url AND pir3.hash = r.hash AND pir3.branch = r.branch
			AND pir3.sprint_hash IS NOT NULL
			AND EXISTS (SELECT 1 FROM core_commits sc WHERE sc.repo_url = pir3.sprint_repo_url AND sc.hash = pir3.sprint_hash AND sc.message LIKE ? || '%'))`)
		args = append(args, q.Sprint)
	}
	if q.Labels != "" {
		labelList := text.SplitCSV(q.Labels)
		labelClauses := make([]string, 0, len(labelList))
		for _, label := range labelList {
			// The site matches a label facet without case; core_labels does the same here.
			labelClauses = append(labelClauses,
				"EXISTS (SELECT 1 FROM core_labels cl WHERE cl.repo_url = r.repo_url AND cl.hash = r.hash AND cl.branch = r.branch AND cl.label = ? COLLATE NOCASE)")
			args = append(args, label)
		}
		where = append(where, "("+strings.Join(labelClauses, " OR ")+")")
	}
	// An email facet matches a part of the email, without case.
	if q.Assignee != "" {
		where = append(where, `EXISTS (SELECT 1 FROM pm_assignees pa WHERE pa.repo_url = r.repo_url AND pa.hash = r.hash AND pa.branch = r.branch AND pa.email LIKE '%' || ? || '%' ESCAPE '\' COLLATE NOCASE)`)
		args = append(args, cache.EscapeLike(q.Assignee))
	}
	if q.Reviewer != "" {
		where = append(where, `EXISTS (SELECT 1 FROM review_reviewers rr WHERE rr.repo_url = r.repo_url AND rr.hash = r.hash AND rr.branch = r.branch AND rr.email LIKE '%' || ? || '%' ESCAPE '\' COLLATE NOCASE)`)
		args = append(args, cache.EscapeLike(q.Reviewer))
	}

	// Standard exclusions
	where = append(where, "NOT r.is_edit_commit")
	where = append(where, "NOT r.is_retracted")
	where = append(where, "(r.stale_since IS NULL OR r.is_virtual = 1)")

	return " WHERE " + strings.Join(where, " AND "), args
}

// ftsAvailable checks whether the core_fts FTS5 table exists.
func ftsAvailable(db *sql.DB) bool {
	if db == nil {
		return false
	}
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='core_fts'").Scan(&count)
	return err == nil && count > 0
}

// ftsQuery converts a text search string to an FTS5 MATCH query.
// Each word becomes a quoted term; multiple words are ANDed (FTS5 default).
func ftsQuery(text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = `"` + strings.ReplaceAll(w, `"`, `""`) + `"*`
	}
	return strings.Join(quoted, " ")
}
