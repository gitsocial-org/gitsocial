// items.go - Social item queries and cache operations
package social

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type SocialItem struct {
	RepoURL         protocol.RepoID
	Hash            string
	Type            string
	OriginalRepoURL sql.Null[protocol.RepoID]
	OriginalHash    string
	OriginalBranch  string
	ReplyToRepoURL  protocol.RepoID
	ReplyToHash     string
	ReplyToBranch   string
	// Derived from core_commits via JOIN
	Origin      *protocol.Origin
	Branch      string
	Content     string
	AuthorName  string
	AuthorEmail string
	EditorName  string
	EditorEmail string
	// Latest edit commit's ref, whose marks identity.VerifiedItemBatch reads.
	EditRepoURL      protocol.RepoID
	EditHash         string
	EditBranch       string
	Timestamp        time.Time
	EditOf           string
	IsRetracted      bool
	IsProposal       bool   // in a history, an edit of another repository than that of the item
	HistoryNumber    int    // in a history, the number of resolve.HistoryLabels
	HistoryLabel     string // in a history, the label of resolve.HistoryLabels
	IsEdited         bool
	HasProposedEdits bool
	IsVirtual        bool
	IsStale          bool
	// Labels parsed from the GitMsg `labels` header field.
	Labels []string
	// Derived from social_interactions
	Comments int
	Reposts  int
	Quotes   int
	// Derived from social_followers
	FollowsWorkspace bool
	// Parsed from GitMsg-Ref for cross-extension navigation
	OriginalExtension string
	OriginalType      string
	// Parsed from GitMsg header (the item's own ext/type/state, not referenced item)
	HeaderExt   string
	HeaderType  string
	HeaderState string
	// Action is the timeline action of the commit, ActionSubject the subject of the item it acts on, and Closes the issues a merge closes.
	Action        string
	ActionSubject string
	Closes        []string
}

// rowKeyOf returns the key of the cache row that a social item was read from or is written to.
func rowKeyOf(item SocialItem) cache.RowKey {
	return cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}, Branch: item.Branch}
}

// baseSelectFromView is the SELECT every social_items_resolved query builds on.
var baseSelectFromView = `
	SELECT ` + cache.ResolvedCommonColumns + `,
	       v.type,
	       v.original_repo_url, v.original_hash, v.original_branch,
	       v.reply_to_repo_url, v.reply_to_hash, v.reply_to_branch,
	       v.edits, v.comments, v.reposts, v.quotes,
	       v.is_virtual, v.is_retracted, v.has_edits,
	       v.stale_since,
	       v.editor_name, v.editor_email,
	       v.edit_repo_url, v.edit_hash, v.edit_branch,
	       COALESCE(v.labels, ''),
	       COALESCE(v.action, ''),
	       (sf.repo_url IS NOT NULL) as follows_workspace,
	       ` + cache.HasProposedColumn("v") + `
	FROM social_items_resolved v
	LEFT JOIN social_followers sf ON v.repo_url = sf.repo_url AND sf.workspace_url = ?
`

// baseDirectSelect joins core_commits directly, binding workspace_url before the WHERE params.
var baseDirectSelect = `
	SELECT c.repo_url, c.hash, c.branch,
	       c.effective_author_name,
	       c.effective_author_email,
	       COALESCE(c.resolved_message, c.message),
	       c.message,
	       c.effective_timestamp,
	       COALESCE(s.type, 'post'),
	       s.original_repo_url, s.original_hash, s.original_branch,
	       s.reply_to_repo_url, s.reply_to_hash, s.reply_to_branch,
	       c.edits,
	       COALESCE(i.comments, 0), COALESCE(i.reposts, 0), COALESCE(i.quotes, 0),
	       c.is_virtual,
	       c.is_retracted,
	       c.has_edits,
	       c.stale_since,
	       c.resolved_editor_name, c.resolved_editor_email,
	       c.resolved_edit_repo_url, c.resolved_edit_hash, c.resolved_edit_branch,
	       COALESCE(c.labels, ''),
	       COALESCE(c.action, ''),
	       (sf.repo_url IS NOT NULL),
	       ` + cache.HasProposedColumn("c") + `
	FROM core_commits c
	LEFT JOIN social_items s ON c.repo_url = s.repo_url AND c.hash = s.hash AND c.branch = s.branch
	LEFT JOIN social_interactions i ON c.repo_url = i.repo_url AND c.hash = i.hash AND c.branch = i.branch
	LEFT JOIN social_followers sf ON c.repo_url = sf.repo_url AND sf.workspace_url = ?
`

// getCachedCommit reads one row of a commit by its repository and hash, the live row first, and parses it as a social item.
func getCachedCommit(key protocol.CommitKey) (*SocialItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*SocialItem, error) {
		var item SocialItem
		var ts string
		err := db.QueryRow(`
			SELECT c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp
			FROM core_commits c WHERE c.repo_url = ? AND c.hash = ?
			ORDER BY `+cache.LiveFirstOrder("c")+`, c.branch LIMIT 1`, key.RepoURL, key.Hash).Scan(
			&item.RepoURL, &item.Hash, &item.Branch, &item.AuthorName, &item.AuthorEmail,
			&item.Content, &ts,
		)
		if err != nil {
			return nil, err
		}
		item.Type = "post"
		item.Timestamp, _ = time.Parse(time.RFC3339, ts) // RFC3339 from DB; zero value ok
		if msg := protocol.ParseMessage(item.Content); msg != nil {
			item.Type = string(getPostType(msg))
			item.Content = msg.Content
			item.HeaderExt = msg.Header.Ext
			item.HeaderType = msg.Header.Fields["type"]
			item.HeaderState = msg.Header.Fields["state"]
		}
		return &item, nil
	})
}

// createVirtualSocialItem creates a placeholder item from a protocol reference.
func createVirtualSocialItem(ref protocol.Ref, parentRepoURL protocol.RepoID, parentBranch string) *SocialItem {
	if ref.Ext != "social" || ref.Metadata == "" {
		return nil
	}

	postType := "post"
	if t, ok := ref.Fields["type"]; ok {
		postType = t
	}

	content := protocol.UnquoteContent(ref.Metadata)
	if content == "" {
		return nil
	}

	key, ok := resolve.RefKey(ref.Ref, parentRepoURL)
	if !ok {
		return nil
	}

	timestamp, err := time.Parse(time.RFC3339, ref.Time)
	if err != nil {
		return nil
	}

	return &SocialItem{
		RepoURL:     key.RepoURL,
		Hash:        key.Hash,
		Branch:      cmp.Or(key.Branch, parentBranch),
		Type:        postType,
		Content:     content,
		AuthorName:  ref.Author,
		AuthorEmail: ref.Email,
		Timestamp:   timestamp,
		IsVirtual:   true,
	}
}

// socialItemUpsert writes a social item, keeping any ref field the row already has.
const socialItemUpsert = `
	INSERT INTO social_items
	(repo_url, hash, branch, type, original_repo_url, original_hash, original_branch, reply_to_repo_url, reply_to_hash, reply_to_branch)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
		type = excluded.type,
		original_repo_url = COALESCE(NULLIF(original_repo_url, ''), excluded.original_repo_url),
		original_hash = COALESCE(NULLIF(original_hash, ''), excluded.original_hash),
		original_branch = COALESCE(NULLIF(original_branch, ''), excluded.original_branch),
		reply_to_repo_url = COALESCE(NULLIF(reply_to_repo_url, ''), excluded.reply_to_repo_url),
		reply_to_hash = COALESCE(NULLIF(reply_to_hash, ''), excluded.reply_to_hash),
		reply_to_branch = COALESCE(NULLIF(reply_to_branch, ''), excluded.reply_to_branch)`

// socialItemArgs orders an item's columns for socialItemUpsert.
func socialItemArgs(item SocialItem) []interface{} {
	return []interface{}{
		item.RepoURL, item.Hash, item.Branch, item.Type,
		item.OriginalRepoURL, cache.ToNullString(item.OriginalHash), cache.ToNullString(item.OriginalBranch),
		cache.ToNullString(string(item.ReplyToRepoURL)), cache.ToNullString(item.ReplyToHash), cache.ToNullString(item.ReplyToBranch),
	}
}

// insertSocialItems batch-inserts non-virtual items, then recounts each target once.
func insertSocialItems(items []SocialItem) error {
	if len(items) == 0 {
		return nil
	}
	return cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		stmt, err := tx.Prepare(socialItemUpsert)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, item := range items {
			if _, err := stmt.Exec(socialItemArgs(item)...); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		var targets []protocol.ResolvedRef
		seen := make(map[protocol.ResolvedRef]bool)
		for _, item := range items {
			for _, t := range interactionTargets(db, item) {
				if !seen[t] {
					seen[t] = true
					targets = append(targets, t)
				}
			}
		}
		recountInteractions(db, targets)
		return nil
	})
}

// InsertSocialItem inserts or updates a social item in the cache database.
func InsertSocialItem(item SocialItem) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		if item.IsVirtual {
			inserted, err := cache.UpsertVirtualCommit(db, cache.VirtualCommit{
				RepoURL:     item.RepoURL,
				Hash:        item.Hash,
				Branch:      item.Branch,
				AuthorName:  item.AuthorName,
				AuthorEmail: item.AuthorEmail,
				Message:     item.Content,
				Timestamp:   item.Timestamp,
			})
			if err != nil || !inserted {
				return err
			}
			// A virtual item never overwrites a fetched row and never counts.
			_, err = db.Exec(`
				INSERT INTO social_items
				(repo_url, hash, branch, type, original_repo_url, original_hash, original_branch, reply_to_repo_url, reply_to_hash, reply_to_branch)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(repo_url, hash, branch) DO NOTHING`, socialItemArgs(item)...)
			return err
		}

		// A caller that wrote no row through InsertCommits clears the flag here; InsertCommits has cleared it for the others.
		if _, err := db.Exec(`UPDATE core_commits SET is_virtual = 0, fetched_at = datetime('now')
			WHERE repo_url = ? AND hash = ? AND branch = ? AND is_virtual = 1`,
			item.RepoURL, item.Hash, item.Branch); err != nil {
			return err
		}
		if err := dropOtherVirtualRows(db, rowKeyOf(item)); err != nil {
			return err
		}

		_, err := db.Exec(socialItemUpsert, socialItemArgs(item)...)
		if err != nil {
			return err
		}

		recountInteractions(db, interactionTargets(db, item))
		return nil
	})
}

// maxThreadDepth bounds the reply-to walk so a cyclic chain cannot loop.
const maxThreadDepth = 50

// recountInteractionsQuery counts the live comments in a target's thread and the reposts and quotes of it; the original and each reply-to match by repository and hash.
const recountInteractionsQuery = `
	WITH RECURSIVE descendants(repo_url, hash, branch) AS (
		SELECT ?, ?, ?
		UNION
		SELECT s.repo_url, s.hash, s.branch FROM social_items s
		JOIN descendants d ON s.reply_to_repo_url = d.repo_url AND s.reply_to_hash = d.hash
	)
	SELECT COUNT(DISTINCT CASE WHEN s.type = 'comment' THEN s.hash END),
	       COUNT(DISTINCT CASE WHEN s.type = 'repost' AND s.original_hash = ? THEN s.hash END),
	       COUNT(DISTINCT CASE WHEN s.type = 'quote' AND s.original_hash = ? THEN s.hash END)
	FROM social_items s
	JOIN core_commits c ON c.repo_url = s.repo_url AND c.hash = s.hash AND c.branch = s.branch
	WHERE c.is_edit_commit = 0 AND c.is_retracted = 0 AND c.stale_since IS NULL AND s.hash != ?
	  AND ((s.original_repo_url = ? AND s.original_hash = ?)
	       OR (s.repo_url, s.hash, s.branch) IN (SELECT repo_url, hash, branch FROM descendants))
`

// liveTarget returns the key of a target's live row, by branch name between two live rows, or the stored key when the target has no row.
func liveTarget(db *sql.DB, k protocol.ResolvedRef) protocol.ResolvedRef {
	var branch string
	if err := db.QueryRow(`SELECT t.branch FROM core_commits t WHERE t.repo_url = ? AND t.hash = ?
		ORDER BY `+cache.LiveFirstOrder("t")+`, t.branch LIMIT 1`, k.RepoURL, k.Hash).Scan(&branch); err != nil {
		return k
	}
	return protocol.ResolvedRef{RepoURL: k.RepoURL, Hash: k.Hash, Branch: branch}
}

// recountInteractions is the one writer of social_interactions: a count follows the live items and sits on the live row of its target.
func recountInteractions(db *sql.DB, targets []protocol.ResolvedRef) {
	seen := make(map[protocol.ResolvedRef]bool, len(targets))
	for _, stored := range targets {
		t := liveTarget(db, stored)
		if seen[t] {
			continue
		}
		seen[t] = true
		var comments, reposts, quotes int
		if err := db.QueryRow(recountInteractionsQuery,
			t.RepoURL, t.Hash, t.Branch, t.Hash, t.Hash, t.Hash, t.RepoURL, t.Hash,
		).Scan(&comments, &reposts, &quotes); err != nil {
			log.Warn("recount interactions failed", "hash", t.Hash, "error", err)
			continue
		}
		if _, err := db.Exec(`
			INSERT INTO social_interactions (repo_url, hash, branch, comments, reposts, quotes)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
				comments = excluded.comments, reposts = excluded.reposts, quotes = excluded.quotes`,
			t.RepoURL, t.Hash, t.Branch, comments, reposts, quotes); err != nil {
			log.Warn("write interaction counts failed", "hash", t.Hash, "error", err)
		}
	}
}

// recountAllInteractionsQuery rebuilds every target's counts in one pass over the live items, each under the live row of its target; the chain step matches each reply-to by repository and hash.
var recountAllInteractionsQuery = `
	WITH RECURSIVE live AS (
		SELECT s.repo_url, s.hash, s.branch, s.type,
		       s.original_repo_url, s.original_hash, s.original_branch,
		       s.reply_to_repo_url, s.reply_to_hash, s.reply_to_branch
		FROM social_items s
		JOIN core_commits c ON c.repo_url = s.repo_url AND c.hash = s.hash AND c.branch = s.branch
		WHERE c.is_edit_commit = 0 AND c.is_retracted = 0 AND c.stale_since IS NULL AND s.type IN ('comment', 'repost', 'quote')
	), chain(repo_url, hash, branch, item_hash) AS (
		SELECT reply_to_repo_url, reply_to_hash, reply_to_branch, hash FROM live
		WHERE type = 'comment' AND reply_to_hash IS NOT NULL
		UNION
		SELECT p.reply_to_repo_url, p.reply_to_hash, p.reply_to_branch, ch.item_hash
		FROM chain ch
		JOIN social_items p ON p.repo_url = ch.repo_url AND p.hash = ch.hash
		WHERE p.reply_to_hash IS NOT NULL
	), pairs AS (
		SELECT original_repo_url AS repo_url, original_hash AS hash, original_branch AS branch, type, hash AS item_hash
		FROM live WHERE original_hash IS NOT NULL
		UNION
		SELECT repo_url, hash, branch, 'comment', item_hash FROM chain
	), targets AS (
		SELECT p.repo_url, p.hash,
		       COALESCE((SELECT t.branch FROM core_commits t WHERE t.repo_url = p.repo_url AND t.hash = p.hash
		                 ORDER BY ` + cache.LiveFirstOrder("t") + `, t.branch LIMIT 1), p.branch) AS branch,
		       p.type, p.item_hash
		FROM pairs p
	)
	INSERT INTO social_interactions (repo_url, hash, branch, comments, reposts, quotes)
	SELECT repo_url, hash, branch,
	       COUNT(DISTINCT CASE WHEN type = 'comment' THEN item_hash END),
	       COUNT(DISTINCT CASE WHEN type = 'repost' THEN item_hash END),
	       COUNT(DISTINCT CASE WHEN type = 'quote' THEN item_hash END)
	FROM targets
	WHERE hash IS NOT NULL AND item_hash != hash
	GROUP BY repo_url, hash, branch
`

// RecountAllInteractions rebuilds every target's counts, for a caller that removed items behind them.
func RecountAllInteractions() error {
	return cache.ExecLocked(recountAllInteractions)
}

// recountAllInteractions rebuilds the counter table from live rows in one transaction, so a reader reads the counts of before or of after.
func recountAllInteractions(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("recount interactions: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM social_interactions`); err != nil {
		return fmt.Errorf("clear interaction counts: %w", err)
	}
	if _, err := tx.Exec(recountAllInteractionsQuery); err != nil {
		return fmt.Errorf("recount every interaction target: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("recount interactions: commit transaction: %w", err)
	}
	return nil
}

// interactionTargets returns the items an item changes: itself, for the replies that came before it, its original, its reply-to chain, the canonical's.
func interactionTargets(db *sql.DB, item SocialItem) []protocol.ResolvedRef {
	if item.Hash == "" {
		return nil
	}
	seen := make(map[protocol.ResolvedRef]bool)
	var targets []protocol.ResolvedRef
	add := func(keys []protocol.ResolvedRef) {
		for _, k := range keys {
			if k.Hash == "" || seen[k] {
				continue
			}
			seen[k] = true
			targets = append(targets, k)
		}
	}
	add([]protocol.ResolvedRef{{RepoURL: item.RepoURL, Hash: item.Hash, Branch: item.Branch}})
	add(threadTargets(db, nullKey(item.OriginalRepoURL, cache.ToNullString(item.OriginalHash), cache.ToNullString(item.OriginalBranch)),
		nullKey(sql.Null[protocol.RepoID]{V: item.ReplyToRepoURL, Valid: item.ReplyToRepoURL != ""}, cache.ToNullString(item.ReplyToHash), cache.ToNullString(item.ReplyToBranch))))
	if canonical, ok := canonicalOf(db, protocol.ResolvedRef{RepoURL: item.RepoURL, Hash: item.Hash, Branch: item.Branch}); ok {
		original, replyTo := itemRefs(db, canonical)
		add(threadTargets(db, original, replyTo))
	}
	return targets
}

// threadTargets returns the original plus each ancestor up to it.
func threadTargets(db *sql.DB, original, replyTo protocol.ResolvedRef) []protocol.ResolvedRef {
	targets := []protocol.ResolvedRef{original}
	current := replyTo
	for depth := 0; depth < maxThreadDepth && current.Hash != "" && current != original; depth++ {
		targets = append(targets, current)
		_, current = itemRefs(db, current)
	}
	return targets
}

// itemRefs reads an item's original and reply-to keys, matched by repository and hash, the row of the branch of k first.
func itemRefs(db *sql.DB, k protocol.ResolvedRef) (original, replyTo protocol.ResolvedRef) {
	var oRepo, rRepo sql.Null[protocol.RepoID]
	var oHash, oBranch, rHash, rBranch sql.NullString
	if err := db.QueryRow(`
		SELECT original_repo_url, original_hash, original_branch, reply_to_repo_url, reply_to_hash, reply_to_branch
		FROM social_items WHERE repo_url = ? AND hash = ?
		ORDER BY branch = ? DESC, branch LIMIT 1`,
		k.RepoURL, k.Hash, k.Branch,
	).Scan(&oRepo, &oHash, &oBranch, &rRepo, &rHash, &rBranch); err != nil {
		return protocol.ResolvedRef{}, protocol.ResolvedRef{}
	}
	return nullKey(oRepo, oHash, oBranch), nullKey(rRepo, rHash, rBranch)
}

// canonicalOf returns the canonical an edit or retraction replaces, matched by repository and hash, on the canonical's live row.
func canonicalOf(db *sql.DB, k protocol.ResolvedRef) (protocol.ResolvedRef, bool) {
	var canonical protocol.ResolvedRef
	err := db.QueryRow(`
		SELECT v.canonical_repo_url, v.canonical_hash, `+cache.CanonicalBranch("v")+`
		FROM core_commits_version v
		WHERE v.edit_repo_url = ? AND v.edit_hash = ?
		ORDER BY v.edit_branch = ? DESC LIMIT 1`,
		k.RepoURL, k.Hash, k.Branch,
	).Scan(&canonical.RepoURL, &canonical.Hash, &canonical.Branch)
	return canonical, err == nil
}

// nullKey builds an item key from three nullable columns.
func nullKey(repoURL sql.Null[protocol.RepoID], hash, branch sql.NullString) protocol.ResolvedRef {
	if !repoURL.Valid || !hash.Valid || !branch.Valid {
		return protocol.ResolvedRef{}
	}
	return protocol.ResolvedRef{RepoURL: repoURL.V, Hash: hash.String, Branch: branch.String}
}

// GetSocialItem returns a social item by its repository and hash, the live row first, then a virtual row, then a stale row.
func GetSocialItem(ws gitmsg.Workspace, key protocol.CommitKey) (*SocialItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*SocialItem, error) {
		query := baseSelectFromView + `
			WHERE v.repo_url = ? AND v.hash = ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.branch LIMIT 1`
		row := db.QueryRow(query, ws.RepoURL, key.RepoURL, key.Hash)
		return scanResolvedRow(row)
	})
}

// GetSocialItemByRef returns the social item that a reference from a user names, by gitmsg.UserRef in the standard groups of the workspace.
func GetSocialItemByRef(ws gitmsg.Workspace, refStr string) (*SocialItem, error) {
	return socialItemByRef(ws, refStr, false)
}

// socialItemByRef returns the social item that a reference from a user names; a write stops when one hash is in two repositories of one group.
func socialItemByRef(ws gitmsg.Workspace, refStr string, write bool) (*SocialItem, error) {
	candidates := func(repo protocol.RepoID, prefix string) ([]protocol.CommitKey, []protocol.CommitKey, error) {
		return cache.ItemCandidates("social_items_resolved", "", nil, repo, prefix)
	}
	key, _, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), refStr, write, candidates)
	if err != nil {
		return nil, err
	}
	return GetSocialItem(ws, key)
}

type socialQuery struct {
	RepoURL          protocol.RepoID
	Branch           string
	Limit            int
	Cursor           string // cache.PageCursor of the last row of the page before (keyset pagination)
	ForFollowerCheck string // Workspace URL the FollowsYou mark is read against
}

// socialWhere builds the WHERE clauses and args every social item query shares.
func socialWhere(q socialQuery) ([]string, []interface{}) {
	var where []string
	var args []interface{}

	if q.RepoURL != "" {
		where = append(where, "v.repo_url = ?", "v.branch NOT LIKE 'refs/gitmsg/%'")
		args = append(args, q.RepoURL)
	}

	if q.Branch != "" {
		where = append(where, "v.branch = ?")
		args = append(args, q.Branch)
	}

	if q.Cursor != "" {
		cond, cursorArgs := cache.AfterCursor(q.Cursor)
		where = append(where, cond)
		args = append(args, cursorArgs...)
	}

	where = append(where, cache.LiveItemFilter)
	return where, args
}

// getSocialItems queries social items with filtering and pagination.
func getSocialItems(q socialQuery) ([]SocialItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]SocialItem, error) {
		where, whereArgs := socialWhere(q)
		args := append([]interface{}{q.ForFollowerCheck}, whereArgs...)
		query := baseSelectFromView + " WHERE " + strings.Join(where, " AND ") + " ORDER BY v.timestamp DESC, v.hash DESC"
		if q.Limit > 0 {
			query += " LIMIT ?"
			args = append(args, q.Limit)
		}

		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		return scanResolvedRows(rows)
	})
}

// placeholders returns n comma-separated SQL placeholders.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// mergeCloseFilter hides the closed action of an issue when its actor, by the key of the person, merged a pull request that closes it in the 60 seconds before, by the actor columns of both rows.
const mergeCloseFilter = ` AND NOT (v.action = 'closed' AND EXISTS (
	SELECT 1 FROM core_commits_version cv
	JOIN core_commits mc ON mc.repo_url = v.repo_url AND mc.action = 'merged'
	 AND LOWER(mc.actor_author_email) = LOWER(v.actor_email)
	 AND mc.actor_timestamp <= v.actor_timestamp
	 AND mc.actor_timestamp >= strftime('%Y-%m-%dT%H:%M:%SZ', v.actor_timestamp, '-60 seconds')
	 AND instr(mc.message, 'closes="') > 0 AND instr(mc.message, cv.canonical_hash) > 0
	WHERE cv.edit_repo_url = v.repo_url AND cv.edit_hash = v.hash))`

// timelineBranchFilter leaves the state refs out of each timeline source.
const timelineBranchFilter = " AND v.branch NOT LIKE 'refs/gitmsg/%'"

// listTimelineWhere selects the rows of the repositories of the lists of the workspace.
func listTimelineWhere(ws gitmsg.Workspace, listIDs []string) (string, []interface{}) {
	args := make([]interface{}, 0, len(listIDs)+1)
	args = append(args, ws.CommonDir)
	for _, id := range listIDs {
		args = append(args, id)
	}
	return " WHERE v.repo_url IN (SELECT repo_url FROM core_list_repositories WHERE git_dir = ? AND list_id IN (" +
		placeholders(len(listIDs)) + "))" + timelineBranchFilter, args
}

// repoTimelineWhere selects the rows of one repository.
func repoTimelineWhere(repoURL protocol.RepoID) (string, []interface{}) {
	return " WHERE v.repo_url = ?" + timelineBranchFilter, []interface{}{repoURL}
}

// forkTimelineWhere selects the rows of the forks whose hash is not in the workspace.
func forkTimelineWhere(ws gitmsg.Workspace, forks []protocol.RepoID) (string, []interface{}) {
	// A fork fetches the workspace's gitmsg/* branches verbatim, so only a fork commit whose hash is not in the workspace is new.
	dedup := " AND NOT EXISTS (SELECT 1 FROM core_commits c2 WHERE c2.hash = v.hash AND c2.repo_url = ?)"
	args := make([]interface{}, 0, len(forks)+2)
	for _, u := range forks {
		args = append(args, u)
	}
	args = append(args, ws.RepoURL)
	return " WHERE v.repo_url IN (" + placeholders(len(forks)) + ")" + timelineBranchFilter + dedup, args
}

// timelineSource adds the item filter of the timeline and the cursor to the WHERE clause of one source.
func timelineSource(where string, args []interface{}, cursor string) (string, []interface{}) {
	where += " AND " + cache.TimelineItemFilter + mergeCloseFilter
	if cursor != "" {
		cond, cursorArgs := cache.AfterCursor(cursor)
		where += " AND " + cond
		args = append(args, cursorArgs...)
	}
	return where, args
}

// listTimelineWheres returns the WHERE clause of the source of the lists of the workspace alone, with its args.
func listTimelineWheres(ws gitmsg.Workspace, listIDs []string, cursor string) ([]string, [][]interface{}) {
	if len(listIDs) == 0 {
		return nil, nil
	}
	where, args := listTimelineWhere(ws, listIDs)
	where, args = timelineSource(where, args, cursor)
	return []string{where}, [][]interface{}{args}
}

// timelineWheres returns one WHERE clause per timeline source, with its args: the lists, the workspace and its forks.
func timelineWheres(ws gitmsg.Workspace, listIDs []string, cursor string) ([]string, [][]interface{}) {
	wheres, args := listTimelineWheres(ws, listIDs, cursor)
	appendSource := func(where string, sourceArgs []interface{}) {
		where, sourceArgs = timelineSource(where, sourceArgs, cursor)
		wheres = append(wheres, where)
		args = append(args, sourceArgs)
	}
	if ws.RepoURL != "" {
		appendSource(repoTimelineWhere(ws.RepoURL))
	}
	if len(ws.Forks) > 0 {
		appendSource(forkTimelineWhere(ws, ws.Forks))
	}
	return wheres, args
}

// getTimeline reads the lists, the workspace and the forks; followerURL carries the FollowsYou mark.
func getTimeline(ws gitmsg.Workspace, listIDs []string, followerURL protocol.RepoID, limit int, cursor string) ([]SocialItem, error) {
	wheres, whereArgs := timelineWheres(ws, listIDs, cursor)
	return queryTimeline(wheres, whereArgs, followerURL, limit)
}

// timelineQuery returns the text and the args of the read of the union of the timeline sources, newest first.
func timelineQuery(wheres []string, whereArgs [][]interface{}, followerURL protocol.RepoID, limit int) (string, []interface{}) {
	unions := make([]string, 0, len(wheres))
	var args []interface{}
	for i, where := range wheres {
		unions = append(unions, baseSelectFromView+where)
		args = append(args, followerURL)
		args = append(args, whereArgs[i]...)
	}
	query := strings.Join(unions, " UNION ") + " ORDER BY timestamp DESC, hash DESC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	return query, args
}

// queryTimeline reads the union of the timeline sources, newest first; followerURL carries the FollowsYou mark.
func queryTimeline(wheres []string, whereArgs [][]interface{}, followerURL protocol.RepoID, limit int) ([]SocialItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]SocialItem, error) {
		if len(wheres) == 0 {
			return nil, nil
		}
		query, args := timelineQuery(wheres, whereArgs, followerURL, limit)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		return scanResolvedRows(rows)
	})
}

// getTimelineCount returns the total number of timeline items (without pagination).
func getTimelineCount(ws gitmsg.Workspace, listIDs []string) (int, error) {
	return countTimeline(timelineWheres(ws, listIDs, ""))
}

// timelineCountQuery returns the text and the args of the count of the rows in the union of the timeline sources.
func timelineCountQuery(wheres []string, whereArgs [][]interface{}) (string, []interface{}) {
	unions := make([]string, 0, len(wheres))
	var args []interface{}
	for i, where := range wheres {
		unions = append(unions, "SELECT v.repo_url, v.hash, v.branch FROM social_items_resolved v"+where)
		args = append(args, whereArgs[i]...)
	}
	return "SELECT COUNT(*) FROM (" + strings.Join(unions, " UNION ") + ")", args
}

// countTimeline returns the number of rows in the union of the timeline sources.
func countTimeline(wheres []string, whereArgs [][]interface{}) (int, error) {
	return cache.QueryLocked(func(db *sql.DB) (int, error) {
		if len(wheres) == 0 {
			return 0, nil
		}
		query, args := timelineCountQuery(wheres, whereArgs)
		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		return count, err
	})
}

// getAllItemsCount returns the total count of items matching the query (ignoring Limit and Cursor).
func getAllItemsCount(q socialQuery) (int, error) {
	q.Limit = 0
	q.Cursor = ""
	return cache.QueryLocked(func(db *sql.DB) (int, error) {
		where, args := socialWhere(q)
		query := "SELECT COUNT(*) FROM social_items_resolved v WHERE " + strings.Join(where, " AND ")
		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		return count, err
	})
}

// uniqueURLs returns root plus each non-empty extra URL, without repeats.
func uniqueURLs(root protocol.RepoID, extras []protocol.RepoID) []protocol.RepoID {
	out := []protocol.RepoID{root}
	for _, u := range extras {
		if u != "" && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// threadQuery reads one root and its comments: the comments whose original has its hash in matchCount repo URLs, and the comments down its reply chain, each reply-to matched by repository and hash.
func threadQuery(matchCount int) string {
	// One matches CTE, not an OR: the OR made the outer query scan core_commits; the + keeps the planner off idx_social_type.
	return `
		WITH RECURSIVE descendants AS (
			SELECT ? as repo_url, ? as hash, ` + cache.LiveBranch("?", "?") + ` as branch
			UNION
			SELECT si.repo_url, si.hash, si.branch FROM social_items si
			INNER JOIN descendants d ON si.reply_to_repo_url = d.repo_url AND si.reply_to_hash = d.hash
			WHERE +si.type = 'comment'
		), matches AS (
			SELECT repo_url, hash, branch FROM descendants
			UNION
			SELECT repo_url, hash, branch FROM social_items
			WHERE original_hash = ? AND +type = 'comment'
			  AND original_repo_url IN (` + placeholders(matchCount) + `)
		)` + baseDirectSelect + `
		WHERE (c.repo_url, c.hash, c.branch) IN (SELECT repo_url, hash, branch FROM matches)
		   AND c.is_edit_commit = 0
		   AND c.is_retracted = 0
		ORDER BY c.effective_timestamp`
}

// getThread returns the replies to a root post from its repository, and from the workspace and each of its forks when the root is one of them.
func getThread(ws gitmsg.Workspace, root protocol.CommitKey) ([]SocialItem, error) {
	matchURLs := []protocol.RepoID{root.RepoURL}
	// A thread on the workspace or one of its forks is one conversation; a followed repo's is not.
	if gitmsg.IsWorkspaceOrFork(ws, root.RepoURL) {
		matchURLs = uniqueURLs(root.RepoURL, gitmsg.WorkspaceAndForks(ws))
	}
	return cache.QueryLocked(func(db *sql.DB) ([]SocialItem, error) {
		query := threadQuery(len(matchURLs))

		args := make([]interface{}, 0, 5+len(matchURLs)+1)
		args = append(args, root.RepoURL, root.Hash, root.RepoURL, root.Hash, root.Hash)
		for _, u := range matchURLs {
			args = append(args, u)
		}
		args = append(args, ws.RepoURL)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		return scanResolvedRows(rows)
	})
}

// getEditHistory returns every version of a post, matched by repository and hash, latest first.
func getEditHistory(ws gitmsg.Workspace, key protocol.CommitKey) ([]SocialItem, error) {
	canonicalID := protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, "")
	versions, err := gitmsg.GetHistory(canonicalID, ws.RepoURL)
	if err != nil {
		return nil, err
	}
	var items []SocialItem
	for _, v := range versions {
		original := parseSocialRefField(v.Fields["original"], v.RepoURL, v.Branch)
		replyTo := parseSocialRefField(v.Fields["reply-to"], v.RepoURL, v.Branch)
		items = append(items, SocialItem{
			RepoURL:         v.RepoURL,
			Hash:            v.CommitHash,
			Branch:          v.Branch,
			Type:            v.Type,
			Content:         v.Content,
			AuthorName:      v.AuthorName,
			AuthorEmail:     v.AuthorEmail,
			Timestamp:       v.Timestamp,
			IsRetracted:     v.IsRetracted,
			IsProposal:      v.IsProposal,
			HistoryNumber:   v.Number,
			HistoryLabel:    v.Label,
			EditOf:          v.EditOf,
			Labels:          v.Labels,
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: original.RepoURL, Valid: original.RepoURL != ""},
			OriginalHash:    original.Hash,
			OriginalBranch:  original.Branch,
			ReplyToRepoURL:  replyTo.RepoURL,
			ReplyToHash:     replyTo.Hash,
			ReplyToBranch:   replyTo.Branch,
		})
	}
	return items, nil
}

// GetEditHistoryPosts returns all versions of a post, matched by repository and hash, as Post structs; a row has the mark of its own commit and git author.
func GetEditHistoryPosts(ws gitmsg.Workspace, key protocol.CommitKey) ([]Post, error) {
	items, err := getEditHistory(ws, key)
	if err != nil {
		return nil, err
	}
	var posts []Post
	for _, item := range items {
		post := SocialItemToPost(item)
		post.Display.IsVerified = identity.IsVerifiedCommit(protocol.CommitKey{RepoURL: post.Repository, Hash: post.Display.CommitHash}, post.Author.Email)
		posts = append(posts, post)
	}
	return posts, nil
}

// extractOriginalExtType reads the first GitMsg-Ref's ext and type, for cross-extension navigation.
func extractOriginalExtType(rawMessage string) (ext, typ string) {
	msg := protocol.ParseMessage(rawMessage)
	if msg == nil || len(msg.References) == 0 {
		return "", ""
	}
	ref := msg.References[0]
	return ref.Ext, ref.Fields["type"]
}

// extractHeaderFields extracts the extension, type, and state from the GitMsg header.
func extractHeaderFields(rawMessage string) (ext, typ, state string) {
	msg := protocol.ParseMessage(rawMessage)
	if msg == nil {
		return "", "", ""
	}
	return msg.Header.Ext, msg.Header.Fields["type"], msg.Header.Fields["state"]
}

// actionTarget returns the subject of the item an action commit acts on, and the issues that a merge closes.
func actionTarget(rawMessage, action string) (subject string, closes []string) {
	msg := protocol.ParseMessage(rawMessage)
	if msg == nil {
		return "", nil
	}
	// An edit carries the subject of its item; a review names its pull request in the first reference, and has no subject without one.
	subject = msg.Content
	if msg.Header.Fields["type"] == "feedback" {
		subject = ""
		if len(msg.References) > 0 {
			subject = strings.TrimPrefix(strings.TrimSpace(msg.References[0].Metadata), ">")
		}
	}
	subject, _, _ = strings.Cut(strings.TrimSpace(subject), "\n")
	if action == "merged" && msg.Header.Fields["closes"] != "" {
		closes = strings.Split(msg.Header.Fields["closes"], ",")
	}
	return subject, closes
}

// scanResolvedRows scans every row an item query returns.
func scanResolvedRows(rows *sql.Rows) ([]SocialItem, error) {
	var items []SocialItem
	for rows.Next() {
		item, err := scanResolvedRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// scanResolvedRow scans one baseSelectFromView or baseDirectSelect row, and into extra each column that a caller adds after them.
func scanResolvedRow(s cache.RowScanner, extra ...any) (*SocialItem, error) {
	var item SocialItem
	var ts, message, originalMessage, staleSince, editorName, editorEmail sql.NullString
	var editRepoURL, replyToRepoURL sql.Null[protocol.RepoID]
	var editHash, editBranch sql.NullString
	var labelsStr, originalHash, originalBranch, replyToHash, replyToBranch, editOf sql.NullString
	var isVirtual, isRetracted, hasEdits, followsWorkspace, hasProposed int
	dest := append(make([]any, 0, 32+len(extra)),
		&item.RepoURL, &item.Hash, &item.Branch,
		&item.AuthorName, &item.AuthorEmail, &message, &originalMessage, &ts,
		&item.Type,
		&item.OriginalRepoURL, &originalHash, &originalBranch,
		&replyToRepoURL, &replyToHash, &replyToBranch,
		&editOf, &item.Comments, &item.Reposts, &item.Quotes,
		&isVirtual, &isRetracted, &hasEdits, &staleSince,
		&editorName, &editorEmail,
		&editRepoURL, &editHash, &editBranch,
		&labelsStr,
		&item.Action,
		&followsWorkspace, &hasProposed,
	)
	if err := s.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	item.OriginalHash, item.OriginalBranch, item.EditOf = originalHash.String, originalBranch.String, editOf.String
	item.ReplyToRepoURL, item.ReplyToHash, item.ReplyToBranch = replyToRepoURL.V, replyToHash.String, replyToBranch.String
	if message.Valid {
		item.Content = protocol.ExtractCleanContent(message.String)
		item.OriginalExtension, item.OriginalType = extractOriginalExtType(message.String)
		item.HeaderExt, item.HeaderType, item.HeaderState = extractHeaderFields(message.String)
	}
	if item.Action != "" && originalMessage.Valid {
		item.ActionSubject, item.Closes = actionTarget(originalMessage.String, item.Action)
	}
	if originalMessage.Valid {
		if msg := protocol.ParseMessage(originalMessage.String); msg != nil {
			item.Origin = protocol.ExtractOrigin(&msg.Header)
		}
	}
	if ts.Valid {
		item.Timestamp, _ = time.Parse(time.RFC3339, ts.String)
	}
	item.EditorName = editorName.String
	item.EditorEmail = editorEmail.String
	item.EditRepoURL = editRepoURL.V
	item.EditHash = editHash.String
	item.EditBranch = editBranch.String
	item.IsVirtual = isVirtual == 1
	item.IsRetracted = isRetracted == 1
	item.IsEdited = hasEdits == 1
	item.IsStale = staleSince.Valid
	if labelsStr.Valid {
		item.Labels = text.SplitCSV(labelsStr.String)
	}
	item.FollowsWorkspace = followsWorkspace == 1
	item.HasProposedEdits = hasProposed == 1
	return &item, nil
}

// timelinePost converts a timeline row to a Post with its action; only a timeline entry carries one, so each other view shows a review as the item it is.
func timelinePost(item SocialItem) Post {
	post := SocialItemToPost(item)
	post.Action, post.ActionSubject, post.Closes = item.Action, item.ActionSubject, item.Closes
	return post
}

// SocialItemToPost converts a SocialItem to a Post for API responses.
func SocialItemToPost(item SocialItem) Post {
	postType := PostType(resolve.ItemType("social", item.Type))

	originalPostID := ""
	if item.OriginalRepoURL.Valid && item.OriginalHash != "" {
		originalPostID = protocol.CreateRef(protocol.RefTypeCommit, item.OriginalHash, item.OriginalRepoURL.V, item.OriginalBranch)
	}

	parentCommentID := ""
	if item.ReplyToRepoURL != "" && item.ReplyToHash != "" {
		parentCommentID = protocol.CreateRef(protocol.RefTypeCommit, item.ReplyToHash, item.ReplyToRepoURL, item.ReplyToBranch)
	}

	content := strings.ReplaceAll(item.Content, "\r", "")
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)

	return Post{
		ID:         id,
		Repository: item.RepoURL,
		Branch:     item.Branch,
		Author: resolve.Author{
			Name:  item.AuthorName,
			Email: item.AuthorEmail,
		},
		Timestamp:         item.Timestamp,
		Content:           content,
		Type:              postType,
		CleanContent:      content,
		OriginalPostID:    originalPostID,
		ParentCommentID:   parentCommentID,
		EditOf:            item.EditOf,
		EditorName:        item.EditorName,
		EditorEmail:       item.EditorEmail,
		EditRepoURL:       item.EditRepoURL,
		EditHash:          item.EditHash,
		EditBranch:        item.EditBranch,
		IsRetracted:       item.IsRetracted,
		IsProposal:        item.IsProposal,
		HistoryNumber:     item.HistoryNumber,
		HistoryLabel:      item.HistoryLabel,
		IsEdited:          item.IsEdited,
		HasProposedEdits:  item.HasProposedEdits,
		IsVirtual:         item.IsVirtual,
		IsStale:           item.IsStale,
		OriginalExtension: item.OriginalExtension,
		OriginalType:      item.OriginalType,
		HeaderExt:         item.HeaderExt,
		HeaderType:        item.HeaderType,
		HeaderState:       item.HeaderState,
		Labels:            item.Labels,
		Origin:            item.Origin,
		Interactions: Interactions{
			Comments: item.Comments,
			Reposts:  item.Reposts,
			Quotes:   item.Quotes,
		},
		Display: Display{
			CommitHash:   item.Hash,
			TotalReposts: item.Reposts + item.Quotes,
			FollowsYou:   item.FollowsWorkspace,
		},
	}
}

// getParentChain retrieves the ancestors of a commit, the root first: in a thread each parent of resolve.Threads up to the root, then the ancestors of the root by the same rule.
func getParentChain(ws gitmsg.Workspace, key protocol.CommitKey) ([]SocialItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]SocialItem, error) {
		cur, err := chainItem(db, ws, key)
		seen := map[protocol.CommitKey]bool{key: true}
		var up []SocialItem
		for cur != nil && err == nil && len(up) < 50 {
			if cur.Type == "comment" {
				up = append(up, threadParents(db, ws, *cur)...)
			}
			root := protocol.CommitKey{RepoURL: cur.OriginalRepoURL.V, Hash: cur.OriginalHash}
			if !cur.OriginalRepoURL.Valid || seen[root] {
				break
			}
			seen[root] = true
			if cur, err = chainItem(db, ws, root); cur != nil {
				up = append(up, *cur)
			}
		}
		slices.Reverse(up)
		return up, err
	})
}

// threadParents returns the parents of a comment in its thread, nearest first: each step is the comment of the same original that the reply-to names, and a reply-to chain that comes back to a step ends at that step.
func threadParents(db *sql.DB, ws gitmsg.Workspace, comment SocialItem) []SocialItem {
	at := map[protocol.CommitKey]int{{RepoURL: comment.RepoURL, Hash: comment.Hash}: 0}
	var path []SocialItem
	for x := comment; x.ReplyToHash != "" && len(path) < 50; {
		next := protocol.CommitKey{RepoURL: x.ReplyToRepoURL, Hash: x.ReplyToHash}
		if j, ok := at[next]; ok {
			return path[:j]
		}
		p, err := chainItem(db, ws, next)
		if err != nil || p == nil || p.Type != "comment" || p.OriginalRepoURL != comment.OriginalRepoURL || p.OriginalHash != comment.OriginalHash {
			break
		}
		path = append(path, *p)
		at[next] = len(path)
		x = *p
	}
	return path
}

// chainItem reads the live row of a commit for the reply chain, a retracted one included; nil when the cache has no row.
func chainItem(db *sql.DB, ws gitmsg.Workspace, key protocol.CommitKey) (*SocialItem, error) {
	row := db.QueryRow(baseDirectSelect+` WHERE c.repo_url = ? AND c.hash = ? AND c.branch = `+cache.LiveBranch("?", "?"),
		ws.RepoURL, key.RepoURL, key.Hash, key.RepoURL, key.Hash)
	item, err := scanResolvedRow(row)
	if err == cache.ErrNotFound {
		return nil, nil
	}
	return item, err
}

// RefreshInteractionCounts returns the interaction counts of a post by its repository and hash, from the counts of its live row first.
func RefreshInteractionCounts(key protocol.CommitKey) (Interactions, error) {
	return cache.QueryLocked(func(db *sql.DB) (Interactions, error) {
		var counts Interactions
		err := db.QueryRow(`
			SELECT COALESCE(comments, 0), COALESCE(reposts, 0), COALESCE(quotes, 0)
			FROM social_interactions i
			LEFT JOIN core_commits c ON c.repo_url = i.repo_url AND c.hash = i.hash AND c.branch = i.branch
			WHERE i.repo_url = ? AND i.hash = ?
			ORDER BY c.repo_url IS NULL, `+cache.LiveFirstOrder("c")+`, i.branch LIMIT 1`, key.RepoURL, key.Hash).Scan(&counts.Comments, &counts.Reposts, &counts.Quotes)
		if err == cache.ErrNotFound {
			return Interactions{}, nil
		}
		return counts, err
	})
}
