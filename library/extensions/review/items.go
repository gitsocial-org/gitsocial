// items.go - Review item queries and cache operations
package review

import (
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type ReviewItem struct {
	RepoURL     protocol.RepoID
	Hash        string
	Branch      string
	Type        string
	State       string
	Draft       bool
	Base        string
	BaseTip     string
	Head        string
	HeadTip     string
	DependsOn   string
	Closes      string
	Reviewers   string
	PullRequest protocol.ResolvedRef
	CommitRef   string
	File        string
	OldLine     int
	NewLine     int
	OldLineEnd  int
	NewLineEnd  int
	ReviewState string
	Suggestion  bool
	Labels      string
	// Derived from core_commits via JOIN
	Origin           *protocol.Origin
	Content          string
	AuthorName       string
	AuthorEmail      string
	Timestamp        time.Time
	ActorName        string
	ActorEmail       string
	ActorTime        time.Time
	GitAuthorName    string
	GitAuthorEmail   string
	EditorName       string // the editor of the latest edit when another person, as resolve.Editor gives it
	EditorEmail      string
	EditOf           string
	IsRetracted      bool
	IsEdited         bool
	HasProposedEdits bool
	IsVirtual        bool
	// Derived from social_interactions
	Comments int
	// Parsed from commit message GitMsg-Ref sections
	References []protocol.Ref
	Adopts     string // the fork pull request ref this copy homes, read from the canonical's adopts header
	// ShowsOriginal is true when resolve.Adopted finds the section of the original in the raw message, so the copy shows the original author
	ShowsOriginal bool
	MergeBase     string // the merge record of a merged pull request, read from the header of the current version
	MergeHead     string
}

// rowKeyOf returns the key of the cache row that a review item was read from or is written to.
func rowKeyOf(item ReviewItem) cache.RowKey {
	return cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}, Branch: item.Branch}
}

const reviewExtColumns = `v.type, v.state, v.draft, v.base, v.base_tip, v.head, v.head_tip, v.depends_on, v.closes, v.reviewers,
       v.pull_request_repo_url, v.pull_request_hash, v.pull_request_branch,
       v.commit_ref, v.file, v.old_line, v.new_line, v.old_line_end, v.new_line_end,
       v.review_state, v.suggestion,
       v.labels, v.actor_name, v.actor_email, v.actor_timestamp, v.git_author_name, v.git_author_email,
       ` + cache.ResolvedEditorColumns

var baseSelectFromView = cache.ResolvedSelect("review_items_resolved", reviewExtColumns)

// InsertReviewItem inserts or updates one review item in the cache database.
func InsertReviewItem(item ReviewItem) error {
	return insertReviewItems([]ReviewItem{item})
}

// insertReviewItems inserts or updates review items and rebuilds review_reviewers in one transaction, so search reads no half-linked state.
func insertReviewItems(items []ReviewItem) error {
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
			INSERT INTO review_items
			(repo_url, hash, branch, type, state, draft, base, base_tip, head, head_tip, depends_on, closes, reviewers,
			 pull_request_repo_url, pull_request_hash, pull_request_branch,
			 commit_ref, file, old_line, new_line, old_line_end, new_line_end, review_state, suggestion)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
				type = excluded.type,
				state = excluded.state,
				draft = excluded.draft,
				base = excluded.base,
				base_tip = excluded.base_tip,
				head = excluded.head,
				head_tip = excluded.head_tip,
				depends_on = excluded.depends_on,
				closes = excluded.closes,
				reviewers = excluded.reviewers,
				pull_request_repo_url = excluded.pull_request_repo_url,
				pull_request_hash = excluded.pull_request_hash,
				pull_request_branch = excluded.pull_request_branch,
				commit_ref = excluded.commit_ref,
				file = excluded.file,
				old_line = excluded.old_line,
				new_line = excluded.new_line,
				old_line_end = excluded.old_line_end,
				new_line_end = excluded.new_line_end,
				review_state = excluded.review_state,
				suggestion = excluded.suggestion`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, item := range items {
			if _, err := stmt.Exec(
				item.RepoURL, item.Hash, item.Branch,
				item.Type, cache.ToNullString(item.State), item.Draft, cache.ToNullString(item.Base), cache.ToNullString(item.BaseTip),
				cache.ToNullString(item.Head), cache.ToNullString(item.HeadTip), cache.ToNullString(item.DependsOn), cache.ToNullString(item.Closes), cache.ToNullString(item.Reviewers),
				cache.ToNullString(string(item.PullRequest.RepoURL)), cache.ToNullString(item.PullRequest.Hash), cache.ToNullString(item.PullRequest.Branch),
				cache.ToNullString(item.CommitRef), cache.ToNullString(item.File),
				cache.ToNullInt64(item.OldLine), cache.ToNullInt64(item.NewLine), cache.ToNullInt64(item.OldLineEnd), cache.ToNullInt64(item.NewLineEnd),
				cache.ToNullString(item.ReviewState), item.Suggestion,
			); err != nil {
				return err
			}
			if err := cache.RebuildCSVLinkingTable(tx, "review_reviewers", "email",
				rowKeyOf(item), item.Reviewers); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

// GetReviewItem returns an item by its repository and hash, the live row first, then a virtual row, then a stale row.
func GetReviewItem(key protocol.CommitKey) (*ReviewItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*ReviewItem, error) {
		query := baseSelectFromView + `
			WHERE v.repo_url = ? AND v.hash = ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.branch LIMIT 1`
		row := db.QueryRow(query, key.RepoURL, key.Hash)
		return scanResolvedRow(row)
	})
}

// GetReviewItemByRef returns the review item that a reference from a user names, by gitmsg.UserRef in the standard groups of the workspace.
func GetReviewItemByRef(ws gitmsg.Workspace, refStr string) (*ReviewItem, error) {
	return reviewItemByRef(ws, refStr, false)
}

// prKeyOf returns the commit key of a pull request: its repository and the hash of its ID.
func prKeyOf(pr PullRequest) protocol.CommitKey {
	return protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.RefHash(pr.ID)}
}

// reviewItemByRef returns the review item that a reference from a user names; a write stops when one hash is in two repositories of one group.
func reviewItemByRef(ws gitmsg.Workspace, refStr string, write bool) (*ReviewItem, error) {
	candidates := func(repo protocol.RepoID, prefix string) ([]protocol.CommitKey, []protocol.CommitKey, error) {
		return cache.ItemCandidates("review_items_resolved", "", nil, repo, prefix)
	}
	key, _, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), refStr, write, candidates)
	if err != nil {
		return nil, err
	}
	return GetReviewItem(key)
}

type reviewQuery struct {
	Types   []string
	States  []string
	RepoURL protocol.RepoID
	Branch  string
	Targets []prTarget
	Limit   int
	Cursor  string // cache.PageCursor of the last row of the page before, for keyset paging
}

// getReviewItems queries review items with filtering and pagination.
func getReviewItems(q reviewQuery) ([]ReviewItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		var args []interface{}
		var where []string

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

		if q.Branch != "" {
			where = append(where, "v.branch = ?")
			args = append(args, q.Branch)
		}

		if len(q.Targets) > 0 {
			cond, targetArgs := feedbackCondition(q.Targets)
			where = append(where, cond)
			args = append(args, targetArgs...)
		}

		if q.Cursor != "" {
			cond, cursorArgs := cache.AfterCursor(q.Cursor)
			where = append(where, cond)
			args = append(args, cursorArgs...)
		}

		where = append(where, cache.LiveItemFilter)

		sqlQuery := baseSelectFromView
		if len(where) > 0 {
			sqlQuery += " WHERE " + strings.Join(where, " AND ")
		}

		sqlQuery += " ORDER BY v.timestamp DESC, v.hash DESC"

		if q.Limit > 0 {
			sqlQuery += " LIMIT ?"
			args = append(args, q.Limit)
		}

		rows, err := db.Query(sqlQuery, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var items []ReviewItem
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

// CountPullRequests returns the number of pull requests in one repository matching the states, the set GetPullRequests lists.
func CountPullRequests(repoURL protocol.RepoID, states []string) (int, error) {
	return cache.QueryLocked(func(db *sql.DB) (int, error) {
		query := `SELECT COUNT(*) FROM review_items_resolved v
			WHERE v.type = 'pull-request' AND ` + cache.LiveItemFilter
		var args []interface{}
		if repoURL != "" {
			query += " AND v.repo_url = ?"
			args = append(args, repoURL)
		}
		if len(states) > 0 {
			cond, stateArgs := stateCondition(states)
			query += " AND " + cond
			args = append(args, stateArgs...)
		}
		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		return count, err
	})
}

// GetPullRequests retrieves pull requests with optional filtering.
func GetPullRequests(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string, states []string, cursor string, limit int) Result[[]PullRequest] {
	res := getPullRequests(repoURL, branch, states, cursor, limit)
	res.Data = markPullRequests(ws, res.Data)
	return res
}

// getPullRequests is GetPullRequests with no unpushed mark.
func getPullRequests(repoURL protocol.RepoID, branch string, states []string, cursor string, limit int) Result[[]PullRequest] {
	q := reviewQuery{
		Types:   []string{string(ItemTypePullRequest)},
		States:  states,
		RepoURL: repoURL,
		Branch:  branch,
		Cursor:  cursor,
		Limit:   limit,
	}
	items, err := getReviewItems(q)
	if err != nil {
		return result.Err[[]PullRequest]("QUERY_FAILED", err.Error())
	}
	prs := make([]PullRequest, len(items))
	for i, item := range items {
		prs[i] = ReviewItemToPullRequest(item)
	}
	return result.Ok(prs)
}

// CountPRsWithForks counts the pull requests that GetPullRequestsWithForks lists with no limit.
func CountPRsWithForks(ws gitmsg.Workspace, workspaceBranch string, states []string) int {
	workspaceURL := ws.RepoURL
	forkURLs := ws.Forks
	if len(forkURLs) == 0 {
		count, _ := CountPullRequests(workspaceURL, states)
		return count
	}
	res := getPullRequestsWithForks(ws, workspaceBranch, states, "", 0)
	if !res.Success {
		return 0
	}
	return len(res.Data)
}

// GetPullRequestsWithForks lists the workspace's pull requests and the registered forks' ones that target the workspace; the limit counts the listed pull requests, so further rows load while fewer passed the filter.
func GetPullRequestsWithForks(ws gitmsg.Workspace, workspaceBranch string, states []string, cursor string, limit int) Result[[]PullRequest] {
	res := getPullRequestsWithForks(ws, workspaceBranch, states, cursor, limit)
	res.Data = markPullRequests(ws, res.Data)
	return res
}

// getPullRequestsWithForks is GetPullRequestsWithForks with no unpushed mark.
func getPullRequestsWithForks(ws gitmsg.Workspace, workspaceBranch string, states []string, cursor string, limit int) Result[[]PullRequest] {
	workspaceURL := ws.RepoURL
	forkURLs := ws.Forks
	if len(forkURLs) == 0 {
		return getPullRequests(workspaceURL, workspaceBranch, states, cursor, limit)
	}
	// A homed copy carries the terminal state, so its fork original collapses into it whatever state the list asks for.
	homed, err := getReviewItems(reviewQuery{Types: []string{string(ItemTypePullRequest)}, RepoURL: workspaceURL})
	if err != nil {
		return result.Err[[]PullRequest]("QUERY_FAILED", err.Error())
	}
	adopted := adoptedOriginals(ws, homed)
	// Deduplicate by hash: a mirror clone carries the same commit under two URLs.
	seen := map[string]bool{}
	prs := []PullRequest{}
	for offset := 0; ; {
		items, err := forkListRows(ws, states, cursor, limit, offset)
		if err != nil {
			return result.Err[[]PullRequest]("QUERY_FAILED", err.Error())
		}
		for _, item := range items {
			if seen[item.Hash] || limit > 0 && len(prs) == limit {
				continue
			}
			if item.RepoURL != workspaceURL && (!forkPRTargetsWorkspace(ws, item) || adopted[adoptedPRKey(protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash})]) {
				continue
			}
			seen[item.Hash] = true
			prs = append(prs, ReviewItemToPullRequest(item))
		}
		offset += len(items)
		if limit <= 0 || len(prs) == limit || len(items) < limit {
			return result.Ok(prs)
		}
	}
}

// forkListRows loads one page of the pull request rows of the workspace and of the forks whose base names a repository, newest first; the exact target check is the caller's.
func forkListRows(ws gitmsg.Workspace, states []string, cursor string, limit, offset int) ([]ReviewItem, error) {
	workspaceURL := ws.RepoURL
	forkURLs := ws.Forks
	return cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(forkURLs)), ",")
		// A fork row is for the workspace only when its base has a repository part.
		where := []string{"v.type = ?", "(v.repo_url = ? OR (v.repo_url IN (" + ph + ") AND instr(COALESCE(v.base, ''), '#') > 1))"}
		args := []interface{}{string(ItemTypePullRequest), workspaceURL}
		for _, u := range forkURLs {
			args = append(args, u)
		}
		if len(states) > 0 {
			cond, stateArgs := stateCondition(states)
			where = append(where, cond)
			args = append(args, stateArgs...)
		}
		if cursor != "" {
			cond, cursorArgs := cache.AfterCursor(cursor)
			where = append(where, cond)
			args = append(args, cursorArgs...)
		}
		where = append(where, cache.LiveItemFilter)
		// The rows of one hash are together, so each row after the listed one of a hash is a row that seen drops; the cursor skips them.
		sqlQuery := baseSelectFromView + " WHERE " + strings.Join(where, " AND ") + " ORDER BY v.timestamp DESC, v.hash DESC, v.repo_url, v.branch"
		if limit > 0 {
			sqlQuery += " LIMIT ? OFFSET ?"
			args = append(args, limit, offset)
		}
		rows, err := db.Query(sqlQuery, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []ReviewItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, *item)
		}
		return out, rows.Err()
	})
}

// CountForkPRsForOtherRepositories counts the open pull requests of the registered forks that are for no repository of the workspace, by hash; the repository of the git remote upstream is left out, because its own pull requests are for itself.
func CountForkPRsForOtherRepositories(ws gitmsg.Workspace) Result[int] {
	upstream := git.RemoteURL(ws.Dir, "upstream")
	var forks []string
	for _, fork := range ws.Forks {
		if fork == ws.RepoURL || upstream != "" && fork == protocol.NormalizeURL(upstream) {
			continue
		}
		forks = append(forks, string(fork))
	}
	if len(forks) == 0 {
		return result.Ok(0)
	}
	items, err := cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		open, args := stateCondition([]string{string(PRStateOpen)})
		ph := strings.TrimSuffix(strings.Repeat("?,", len(forks)), ",")
		args = append([]interface{}{string(ItemTypePullRequest)}, args...)
		for _, u := range forks {
			args = append(args, u)
		}
		rows, err := db.Query(baseSelectFromView+" WHERE v.type = ? AND "+open+" AND v.repo_url IN ("+ph+") AND "+cache.LiveItemFilter, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []ReviewItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, *item)
		}
		return out, rows.Err()
	})
	if err != nil {
		return result.Err[int]("QUERY_FAILED", err.Error())
	}
	elsewhere := map[string]bool{}
	for _, item := range items {
		if !forkPRTargetsWorkspace(ws, item) {
			elsewhere[item.Hash] = true
		}
	}
	return result.Ok(len(elsewhere))
}

// adoptedOriginals keys the fork originals that a workspace copy adopts, by repository and hash.
func adoptedOriginals(ws gitmsg.Workspace, items []ReviewItem) map[protocol.CommitKey]bool {
	workspaceURL := ws.RepoURL
	adopted := make(map[protocol.CommitKey]bool)
	for _, item := range items {
		if item.RepoURL != workspaceURL || item.Adopts == "" {
			continue
		}
		if key, ok := resolve.RefKey(item.Adopts, item.RepoURL); ok {
			adopted[protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}] = true
		}
	}
	return adopted
}

// forkPRTargetsWorkspace reports whether a fork pull request is for the workspace.
func forkPRTargetsWorkspace(ws gitmsg.Workspace, item ReviewItem) bool {
	workspaceURL := ws.RepoURL
	return TargetsRepository(item.Base, item.RepoURL, workspaceURL)
}

// TargetsRepository reports whether a pull request of prRepo with this base is for repoURL: a pull request is for the repository of its base, read by resolve.BranchTarget in prRepo (GITREVIEW.md 1.2).
func TargetsRepository(base string, prRepo, repoURL protocol.RepoID) bool {
	target, _ := resolve.BranchTarget(base, prRepo)
	return target != "" && target == repoURL
}

// BranchLabel returns the label of a base or head of a pull request of prRepo, by resolve.BranchLabel.
func BranchLabel(ref string, prRepo protocol.RepoID) string {
	return resolve.BranchLabel(ref, prRepo)
}

// GetFeedbackForPR retrieves the feedback of a pull request and of the fork original it adopts, matched by feedbackCondition, one row per feedback: of the rows of one hash, the first that resolve.CanReview admits for the trusted repositories, else the first.
func GetFeedbackForPR(ws gitmsg.Workspace, pr protocol.CommitKey) Result[[]Feedback] {
	return feedbackForPR(ws, pr, pr.RepoURL)
}

// feedbackForPR is GetFeedbackForPR with reviewRepo as the repository of the pull request in resolve.CanReview for the row choice.
func feedbackForPR(ws gitmsg.Workspace, pr protocol.CommitKey, reviewRepo protocol.RepoID) Result[[]Feedback] {
	trusted := gitmsg.WorkspaceAndForks(ws)
	targets, err := pullRequestTargets([]PRKey{{CommitKey: pr}})
	if err != nil {
		return result.Err[[]Feedback]("QUERY_FAILED", err.Error())
	}
	items, err := getReviewItems(reviewQuery{Types: []string{string(itemTypeFeedback)}, Targets: targets})
	if err != nil {
		return result.Err[[]Feedback]("QUERY_FAILED", err.Error())
	}
	// A registered fork that shares history has each feedback under a second URL.
	at := make(map[string]int, len(items))
	feedback := make([]Feedback, 0, len(items))
	for _, item := range items {
		i, seen := at[item.Hash]
		if !seen {
			at[item.Hash] = len(feedback)
			feedback = append(feedback, reviewItemToFeedback(item))
		} else if !resolve.CanReview(feedback[i].Repository, reviewRepo, trusted) && resolve.CanReview(item.RepoURL, reviewRepo, trusted) {
			feedback[i] = reviewItemToFeedback(item)
		}
	}
	return result.Ok(feedback)
}

// inHashes is the condition that a column holds one of the hashes, with its arguments.
func inHashes(column string, hashes []string) (string, []interface{}) {
	args := make([]interface{}, len(hashes))
	for i, h := range hashes {
		args[i] = h
	}
	return column + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(hashes)), ",") + ")", args
}

// stateCondition is the condition that the state of a pull request is one of the states, an absent state read as open (cache.StateIn), with its arguments.
func stateCondition(states []string) (string, []interface{}) {
	return cache.StateIn("v.state", states)
}

// prTarget is a commit that the pull-request reference of a feedback names for a pull request: the pull request itself in its repository, or the fork original it adopts in the repository of that original.
type prTarget struct {
	pr, hash string
	repo     protocol.RepoID
}

// feedbackCondition is the condition that a feedback names one of the targets, as resolve.Feedback reads it: the hash of a target, named in the repository of the target or by a reference to the repository of the feedback, with its arguments.
func feedbackCondition(targets []prTarget) (string, []interface{}) {
	conds := make([]string, len(targets))
	args := make([]interface{}, 0, 2*len(targets))
	for i, t := range targets {
		conds[i] = "(v.pull_request_hash = ? AND (v.pull_request_repo_url = v.repo_url OR v.pull_request_repo_url = ?))"
		args = append(args, t.hash, t.repo)
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// targetOf returns the pull request that the pull-request key of a feedback row of repo names among the targets, "" for none.
func targetOf(targets []prTarget, named protocol.CommitKey, repo protocol.RepoID) string {
	for _, t := range targets {
		if t.hash == named.Hash && (named.RepoURL == repo || named.RepoURL == t.repo) {
			return t.pr
		}
	}
	return ""
}

// pullRequestTargets returns the targets of each pull request: its hash in its repository, and the fork original it adopts in the repository of that original.
func pullRequestTargets(keys []PRKey) ([]prTarget, error) {
	targets := make([]prTarget, 0, len(keys))
	listed := make(map[string]bool, len(keys))
	prHashes := make([]string, len(keys))
	for i, k := range keys {
		targets = append(targets, prTarget{pr: k.Hash, hash: k.Hash, repo: k.RepoURL})
		listed[k.Hash] = true
		prHashes[i] = k.Hash
	}
	originals, err := adoptionTargets(inHashes("v.hash", prHashes))
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		// A listed original keeps its own feedback.
		if orig, ok := originals[k.Hash]; ok && !listed[orig.hash] {
			targets = append(targets, orig)
		}
	}
	return targets, nil
}

// adoptionTargets returns, by the hash of each pull request that cond selects in the view v, the fork original that it adopts as its target.
func adoptionTargets(cond string, args []interface{}) (map[string]prTarget, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]prTarget, error) {
		rows, err := db.Query(`SELECT DISTINCT v.hash, v.raw_message FROM review_items_resolved v
			WHERE v.type = 'pull-request' AND `+cond, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]prTarget{}
		for rows.Next() {
			var hash string
			var message sql.NullString
			if err := rows.Scan(&hash, &message); err != nil {
				return nil, err
			}
			msg := protocol.ParseMessage(message.String)
			if msg == nil {
				continue
			}
			if orig, ok := resolve.RefKey(msg.Header.Fields["adopts"], ""); ok {
				out[hash] = prTarget{pr: hash, hash: orig.Hash, repo: orig.RepoURL}
			}
		}
		return out, rows.Err()
	})
}

// StateChangeInfo holds author, timestamp, and metadata for a PR state transition.
type StateChangeInfo struct {
	Author    resolve.Author
	Timestamp time.Time
	MergeBase string
	MergeHead string
}

// GetStateChangeInfo finds who triggered a state change (merged/closed) for a PR, by the actor columns of the edit row, matched by repository and hash: a live row first, then the latest edit that changed the state, not a later edit that keeps it, then the higher hash and the branch name.
func GetStateChangeInfo(pr protocol.CommitKey, state PRState) (*StateChangeInfo, error) {
	return cache.QueryLocked(func(db *sql.DB) (*StateChangeInfo, error) {
		var name, email, ts, message string
		err := db.QueryRow(`
			SELECT c.actor_author_name, c.actor_author_email, c.actor_timestamp, c.message
			FROM core_commits_version v
			JOIN core_commits c ON v.edit_repo_url = c.repo_url AND v.edit_hash = c.hash AND v.edit_branch = c.branch
			JOIN review_items ri ON v.edit_repo_url = ri.repo_url AND v.edit_hash = ri.hash AND v.edit_branch = ri.branch
			WHERE v.canonical_repo_url = ? AND v.canonical_hash = ?
			AND ri.state = ?
			ORDER BY `+cache.LiveFirstOrder("c")+`, COALESCE(c.action = ri.state, 0) DESC, c.timestamp DESC, c.hash DESC, c.branch
			LIMIT 1`,
			pr.RepoURL, pr.Hash, string(state),
		).Scan(&name, &email, &ts, &message)
		if err != nil {
			return nil, err
		}
		t, _ := time.Parse(time.RFC3339, ts)
		info := &StateChangeInfo{Author: resolve.Author{Name: name, Email: email}, Timestamp: t}
		if msg := protocol.ParseMessage(message); msg != nil {
			info.MergeBase = msg.Header.Fields["merge-base"]
			info.MergeHead = msg.Header.Fields["merge-head"]
		}
		return info, nil
	})
}

// scanResolvedRow scans a baseSelectFromView row (single- or multi-row query).
func scanResolvedRow(s cache.RowScanner) (*ReviewItem, error) {
	return scanReviewRow(s)
}

// scanReviewRow scans a resolved review row; extra takes each column that a query adds after the review columns.
func scanReviewRow(s cache.RowScanner, extra ...any) (*ReviewItem, error) {
	var item ReviewItem
	var state, base, baseTip, head, headTip, dependsOn, closes, reviewers sql.NullString
	var prRepoURL sql.Null[protocol.RepoID]
	var prHash, prBranch, commitRef, file, reviewState, labels, actorTime sql.NullString
	var oldLine, newLine, oldLineEnd, newLineEnd sql.NullInt64
	var editorName, editorEmail sql.NullString
	dest := []any{
		&item.Type, &state, &item.Draft, &base, &baseTip, &head, &headTip, &dependsOn, &closes, &reviewers,
		&prRepoURL, &prHash, &prBranch,
		&commitRef, &file, &oldLine, &newLine, &oldLineEnd, &newLineEnd,
		&reviewState, &item.Suggestion,
		&labels, &item.ActorName, &item.ActorEmail, &actorTime, &item.GitAuthorName, &item.GitAuthorEmail, &editorName, &editorEmail,
	}
	meta, err := cache.ScanResolved(s, append(dest, extra...)...)
	if err != nil {
		return nil, err
	}
	item.EditorName, item.EditorEmail = editorName.String, editorEmail.String
	item.State, item.Base, item.BaseTip, item.Head, item.HeadTip = state.String, base.String, baseTip.String, head.String, headTip.String
	item.DependsOn, item.Closes, item.Reviewers, item.Labels = dependsOn.String, closes.String, reviewers.String, labels.String
	item.PullRequest = protocol.ResolvedRef{RepoURL: prRepoURL.V, Hash: prHash.String, Branch: prBranch.String}
	item.CommitRef, item.File, item.ReviewState = commitRef.String, file.String, reviewState.String
	item.OldLine, item.NewLine = int(oldLine.Int64), int(newLine.Int64)
	item.OldLineEnd, item.NewLineEnd = int(oldLineEnd.Int64), int(newLineEnd.Int64)
	item.RepoURL, item.Hash, item.Branch = meta.RepoURL, meta.Hash, meta.Branch
	item.AuthorName, item.AuthorEmail = meta.AuthorName, meta.AuthorEmail
	item.Origin, item.Timestamp = meta.Origin, meta.Timestamp
	item.ActorTime, _ = time.Parse(time.RFC3339, actorTime.String) // RFC3339 from the cache; a zero time is fine
	item.EditOf, item.Comments = meta.EditOf.String, meta.Comments
	item.IsVirtual, item.IsRetracted = meta.IsVirtual, meta.IsRetracted
	item.IsEdited, item.HasProposedEdits = meta.IsEdited, meta.HasProposedEdits
	if meta.Message.Valid {
		if msg := protocol.ParseMessage(meta.Message.String); msg != nil {
			item.Content = msg.Content
			item.References = msg.References
			item.MergeBase, item.MergeHead = msg.Header.Fields["merge-base"], msg.Header.Fields["merge-head"]
		} else {
			item.Content = meta.Content
		}
	}
	if meta.RawMessage.Valid {
		if msg := protocol.ParseMessage(meta.RawMessage.String); msg != nil {
			item.Adopts = msg.Header.Fields["adopts"]
			_, item.ShowsOriginal = resolve.Adopted(msg.Header.Fields, msg.References)
		}
	}
	return &item, nil
}

// ReviewItemToPullRequest converts a ReviewItem to a PullRequest.
func ReviewItemToPullRequest(item ReviewItem) PullRequest {
	subject, body := protocol.SplitSubjectBody(item.Content)
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	pr := PullRequest{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author: resolve.Author{
				Name:  item.AuthorName,
				Email: item.AuthorEmail,
			},
			Timestamp:   item.Timestamp,
			Subject:     subject,
			Body:        body,
			Labels:      text.SplitCSV(item.Labels),
			IsEdited:    item.IsEdited,
			IsRetracted: item.IsRetracted,
		},
		State:            PRState(resolve.ItemState(item.State)),
		IsDraft:          resolve.IsDraft(item.State, strconv.FormatBool(item.Draft)),
		MergeBase:        item.MergeBase,
		MergeHead:        item.MergeHead,
		Base:             item.Base,
		BaseTip:          item.BaseTip,
		Head:             item.Head,
		HeadTip:          item.HeadTip,
		DependsOn:        parseCSV(item.DependsOn),
		Closes:           parseCSV(item.Closes),
		Reviewers:        parseCSV(item.Reviewers),
		HasProposedEdits: item.HasProposedEdits,
		Comments:         item.Comments,
	}
	pr.Origin = item.Origin
	pr.Adopts = item.Adopts
	if item.EditorName != "" || item.EditorEmail != "" {
		pr.Editor = &resolve.Author{Name: item.EditorName, Email: item.EditorEmail}
	}
	if item.ShowsOriginal {
		pr.Adopter = &resolve.Author{Name: item.GitAuthorName, Email: item.GitAuthorEmail}
	}
	return pr
}

// markPullRequests sets the unpushed mark of each pull request: a pull request of the workspace whose commit no branch of the push remote has.
func markPullRequests(ws gitmsg.Workspace, prs []PullRequest) []PullRequest {
	unpushed := gitmsg.UnpushedItems(ws, ReviewBranch)
	for i := range prs {
		prs[i].IsUnpushed = unpushed(protocol.CommitKey{RepoURL: prs[i].Repository, Hash: protocol.RefHash(prs[i].ID)})
	}
	return prs
}

// reviewItemToFeedback converts a ReviewItem to a Feedback; Content is the text of the message, with no split and no join.
func reviewItemToFeedback(item ReviewItem) Feedback {
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	subject, body := protocol.SplitSubjectBody(item.Content)
	return Feedback{
		ItemHead: resolve.ItemHead{
			ID:         id,
			Repository: item.RepoURL,
			Branch:     item.Branch,
			Author: resolve.Author{
				Name:  item.AuthorName,
				Email: item.AuthorEmail,
			},
			Timestamp:   item.Timestamp,
			Subject:     subject,
			Body:        body,
			Labels:      text.SplitCSV(item.Labels),
			Origin:      item.Origin,
			IsEdited:    item.IsEdited,
			IsRetracted: item.IsRetracted,
		},
		Content:     item.Content,
		PullRequest: item.PullRequest,
		Commit:      item.CommitRef,
		File:        item.File,
		OldLine:     item.OldLine,
		NewLine:     item.NewLine,
		OldLineEnd:  item.OldLineEnd,
		NewLineEnd:  item.NewLineEnd,
		ReviewState: ReviewState(item.ReviewState),
		Suggestion:  item.Suggestion,
		Comments:    item.Comments,
	}
}

// joinSubjectBody joins a subject and an optional body with a blank line.
func joinSubjectBody(subject, body string) string {
	if body != "" {
		return subject + "\n\n" + body
	}
	return subject
}

// parseCSV splits a comma-separated column into its values, nil when empty.
func parseCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
