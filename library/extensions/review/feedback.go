// feedback.go - Feedback (code review activity) creation and management
package review

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type CreateFeedbackOptions struct {
	PullRequest string
	Commit      string
	File        string
	OldLine     int
	NewLine     int
	OldLineEnd  int
	NewLineEnd  int
	ReviewState ReviewState
	Suggestion  bool
}

// CreateFeedback creates a new feedback item on the review branch.
func CreateFeedback(ws gitmsg.Workspace, content string, opts CreateFeedbackOptions) Result[Feedback] {
	branch := ReviewBranch
	// Validate: must have code-location fields OR review-state
	hasLocation := opts.File != "" || opts.Commit != "" || opts.OldLine > 0 || opts.NewLine > 0
	hasState := opts.ReviewState != ""
	if !hasLocation && !hasState {
		return result.Err[Feedback](result.InvalidArgument, "feedback must include code location fields or review-state")
	}
	// Inline feedback must include file, commit, and at least one of old-line/new-line
	if hasLocation && (opts.File == "" || opts.Commit == "" || (opts.OldLine == 0 && opts.NewLine == 0)) {
		return result.Err[Feedback](result.InvalidArgument, "inline feedback must include file, commit, and at least one of old-line or new-line")
	}
	// GITREVIEW.md 1.4: a suggestion carries its replacement in a suggestion fence.
	if _, ok := resolve.Suggestion(content); opts.Suggestion && !ok {
		return result.Err[Feedback](result.InvalidArgument, "a suggestion must include a suggestion fenced code block")
	}

	repoURL := ws.RepoURL
	if opts.PullRequest != "" {
		pr, err := pullRequestItem(ws, opts.PullRequest, true)
		if err != nil {
			return result.Err[Feedback]("NOT_FOUND", err.Error())
		}
		opts.PullRequest = protocol.LocalizeRef(protocol.CreateRef(protocol.RefTypeCommit, pr.Hash, pr.RepoURL, pr.Branch), repoURL)
	}

	commitContent, err := buildFeedbackContent(ws, content, opts, "")
	if err != nil {
		return result.Err[Feedback](result.InvalidArgument, err.Error())
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: commitContent, Signing: signing})
	if err != nil {
		return result.Err[Feedback]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Feedback]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Feedback]("GET_FAILED", err.Error())
	}
	return result.Ok(reviewItemToFeedback(*item))
}

// GetFeedback retrieves a single feedback item by reference, full ref or bare hash.
func GetFeedback(ws gitmsg.Workspace, feedbackRef string) Result[Feedback] {
	item, err := GetReviewItemByRef(ws, feedbackRef)
	if err != nil {
		return result.Err[Feedback]("NOT_FOUND", notFoundMessage("feedback", feedbackRef, err))
	}
	if item.Type != string(itemTypeFeedback) {
		return result.Err[Feedback]("NOT_FOUND", "not feedback: "+feedbackRef)
	}
	return result.Ok(reviewItemToFeedback(*item))
}

// feedbackItem reads the reference from a user as a write and refuses an item that is not a feedback.
func feedbackItem(ws gitmsg.Workspace, feedbackRef string) (*ReviewItem, error) {
	item, err := reviewItemByRef(ws, feedbackRef, true)
	if err != nil {
		return nil, errors.New(notFoundMessage("feedback", feedbackRef, err))
	}
	if item.Type != string(itemTypeFeedback) {
		return nil, errors.New("not feedback: " + feedbackRef)
	}
	return item, nil
}

type UpdateFeedbackOptions struct {
	Content     *string
	ReviewState *ReviewState
}

// UpdateFeedback edits a feedback of the workspace repository using core versioning; a feedback of another repository is INVALID_TARGET, because a copy would count its verdict under the email of the owner.
func UpdateFeedback(ws gitmsg.Workspace, feedbackRef string, opts UpdateFeedbackOptions) Result[Feedback] {
	repoURL := ws.RepoURL
	existing, err := feedbackItem(ws, feedbackRef)
	if err != nil {
		return result.Err[Feedback]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[Feedback]("INVALID_TARGET", "cannot edit a feedback owned by another repository")
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Feedback]("NOT_FOUND", err.Error())
	}

	branch := ReviewBranch

	rv := reviewItemToFeedback(*existing)
	// The stored reference keeps its hint; the text is written with no second parse.
	pullRequest := rv.PullRequest
	if pullRequest.RepoURL == repoURL {
		pullRequest.RepoURL = ""
	}
	createOpts := CreateFeedbackOptions{
		PullRequest: protocol.CreateRef(protocol.RefTypeCommit, pullRequest.Hash, pullRequest.RepoURL, pullRequest.Branch),
		Commit:      rv.Commit,
		File:        rv.File,
		OldLine:     rv.OldLine,
		NewLine:     rv.NewLine,
		OldLineEnd:  rv.OldLineEnd,
		NewLineEnd:  rv.NewLineEnd,
		ReviewState: rv.ReviewState,
		Suggestion:  rv.Suggestion,
	}
	content := rv.Content
	if opts.Content != nil {
		content = *opts.Content
	}
	if opts.ReviewState != nil {
		createOpts.ReviewState = *opts.ReviewState
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	commitContent, err := buildFeedbackContent(ws, content, createOpts, canonicalRef)
	if err != nil {
		return result.Err[Feedback](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: commitContent, Signing: signing})
	if err != nil {
		return result.Err[Feedback]("COMMIT_FAILED", err.Error())
	}

	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Feedback]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Feedback]("GET_FAILED", err.Error())
	}
	return result.Ok(reviewItemToFeedback(*item))
}

// RetractFeedback marks a feedback item as retracted.
func RetractFeedback(ws gitmsg.Workspace, feedbackRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, err := feedbackItem(ws, feedbackRef)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract a feedback owned by another repository")
	}

	branch := ReviewBranch

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content, err := protocol.RetractionMessage("review", canonicalRef, nil, nil)
	if err != nil {
		return result.Err[bool](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}
	return result.Ok(true)
}

// GetReviewSummary computes the aggregate review state for a pull request, with the verdicts of the feedback that resolve.CanReview admits for the trusted repositories.
func GetReviewSummary(ws gitmsg.Workspace, pr protocol.CommitKey, reviewers []string) ReviewSummary {
	res := GetFeedbackForPR(ws, pr)
	if !res.Success {
		return ReviewSummary{}
	}
	return ComputeReviewSummary(ws, res.Data, pr.RepoURL, reviewers)
}

// feedbackVerdict reads the reviewer, state, time and hash of a feedback for resolve.LatestVerdicts; a feedback that resolve.CanReview does not admit for the pull request of prRepo has no state.
func feedbackVerdict(ws gitmsg.Workspace, f Feedback, prRepo protocol.RepoID) resolve.Verdict {
	v := resolve.Verdict{Email: f.Author.Email, State: string(f.ReviewState), Time: f.Timestamp.Unix(), Hash: protocol.RefHash(f.ID)}
	if !resolve.CanReview(f.Repository, prRepo, gitmsg.WorkspaceAndForks(ws)) {
		v.State = ""
	}
	return v
}

// ComputeReviewSummary builds a ReviewSummary from an already-fetched feedback slice of a pull request of prRepo through resolve.ReviewSummary.
func ComputeReviewSummary(ws gitmsg.Workspace, feedback []Feedback, prRepo protocol.RepoID, reviewers []string) ReviewSummary {
	verdicts := make([]resolve.Verdict, len(feedback))
	for i, f := range feedback {
		verdicts[i] = feedbackVerdict(ws, f, prRepo)
	}
	s := resolve.ReviewSummary(verdicts, reviewers)
	return ReviewSummary{Approved: s.Approved, ChangesRequested: s.ChangesRequested, Pending: s.Pending, IsBlocked: s.IsBlocked, IsApproved: s.IsApproved}
}

// PRKey identifies a pull request for batch operations: its commit key and its declared reviewers.
type PRKey struct {
	protocol.CommitKey
	Reviewers []string
}

// GetBatchReviewSummaries computes the review summaries of several pull requests in one query, with the feedback that GetFeedbackForPR selects; each row of a feedback is a verdict when resolve.CanReview admits its repository.
func GetBatchReviewSummaries(ws gitmsg.Workspace, keys []PRKey) map[string]ReviewSummary {
	result := make(map[string]ReviewSummary, len(keys))
	if len(keys) == 0 {
		return result
	}
	targets, err := pullRequestTargets(keys)
	if err != nil {
		return result
	}
	byPR, err := cache.QueryLocked(func(db *sql.DB) (map[string][]Feedback, error) {
		cond, args := feedbackCondition(targets)
		query := `SELECT v.pull_request_hash, COALESCE(v.pull_request_repo_url, ''), v.repo_url, v.hash, v.author_email, v.review_state, v.timestamp
			FROM review_items_resolved v
			WHERE v.type = 'feedback' AND ` + cond + ` AND ` + cache.LiveItemFilter + `
			  AND v.review_state IS NOT NULL AND v.review_state != ''`
		dbRows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer dbRows.Close()
		grouped := map[string][]Feedback{}
		for dbRows.Next() {
			var prRepo, repo protocol.RepoID
			var target, hash, authorEmail, reviewState string
			var ts sql.NullString
			if err := dbRows.Scan(&target, &prRepo, &repo, &hash, &authorEmail, &reviewState, &ts); err != nil {
				return nil, err
			}
			f := Feedback{ItemHead: resolve.ItemHead{ID: protocol.CreateRef(protocol.RefTypeCommit, hash, "", ""), Repository: repo, Author: resolve.Author{Email: authorEmail}}, ReviewState: ReviewState(reviewState)}
			if ts.Valid {
				f.Timestamp, _ = time.Parse(time.RFC3339, ts.String)
			}
			pr := targetOf(targets, protocol.CommitKey{RepoURL: prRepo, Hash: target}, repo)
			grouped[pr] = append(grouped[pr], f)
		}
		return grouped, dbRows.Err()
	})
	if err != nil {
		return result
	}
	for _, k := range keys {
		result[k.Hash] = ComputeReviewSummary(ws, byPR[k.Hash], k.RepoURL, k.Reviewers)
	}
	return result
}

// buildFeedbackContent builds a feedback commit's message from its options.
func buildFeedbackContent(ws gitmsg.Workspace, content string, opts CreateFeedbackOptions, editsRef string) (string, error) {
	fields := map[string]string{
		"type":         string(itemTypeFeedback),
		"pull-request": opts.PullRequest,
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if opts.Commit != "" {
		fields["commit"] = opts.Commit
	}
	if opts.File != "" {
		fields["file"] = opts.File
	}
	if opts.NewLine > 0 {
		fields["new-line"] = fmt.Sprintf("%d", opts.NewLine)
	}
	if opts.NewLineEnd > 0 {
		fields["new-line-end"] = fmt.Sprintf("%d", opts.NewLineEnd)
	}
	if opts.OldLine > 0 {
		fields["old-line"] = fmt.Sprintf("%d", opts.OldLine)
	}
	if opts.OldLineEnd > 0 {
		fields["old-line-end"] = fmt.Sprintf("%d", opts.OldLineEnd)
	}
	if opts.ReviewState != "" {
		fields["review-state"] = string(opts.ReviewState)
	}
	if opts.Suggestion {
		fields["suggestion"] = "true"
	}

	// Build GitMsg-Ref for the pull request
	var refs []protocol.Ref
	if opts.PullRequest != "" {
		parsed := protocol.ParseRef(opts.PullRequest)
		if parsed.Value != "" {
			// Try to look up PR metadata for the ref section
			if item, err := GetReviewItemByRef(ws, opts.PullRequest); err == nil {
				refs = append(refs, protocol.Ref{
					Ext:      "review",
					Ref:      opts.PullRequest,
					V:        "0.1.0",
					Author:   item.AuthorName,
					Email:    item.AuthorEmail,
					Time:     protocol.RefTime(item.Timestamp),
					Fields:   map[string]string{"type": string(ItemTypePullRequest)},
					Metadata: protocol.QuoteContent(subjectOf(item.Content)),
				})
			}
		}
	}

	header := protocol.Header{
		Ext:        "review",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: feedbackFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// subjectOf returns a message's first line.
func subjectOf(content string) string {
	subject, _ := protocol.SplitSubjectBody(content)
	return subject
}
