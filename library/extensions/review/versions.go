// versions.go - PR version history, range-diff, and version-aware reviews
package review

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type PRVersion struct {
	Number      int               `json:"number,omitempty"` // the version number from 1; none for a proposal
	Label       string            `json:"label"`
	CommitHash  string            `json:"commit_hash"`
	RepoURL     protocol.RepoID   `json:"repo_url"`
	Branch      string            `json:"branch"`
	AuthorName  string            `json:"author_name"`
	AuthorEmail string            `json:"author_email"`
	Timestamp   time.Time         `json:"timestamp"`
	Subject     string            `json:"subject,omitempty"`
	Body        string            `json:"body,omitempty"`
	BaseTip     string            `json:"base_tip,omitempty"`
	HeadTip     string            `json:"head_tip,omitempty"`
	State       PRState           `json:"state"`
	IsRetracted bool              `json:"is_retracted,omitempty"`
	IsProposal  bool              `json:"is_proposal,omitempty"` // an edit of another repository than that of the pull request
	Fields      map[string]string `json:"-"`                     // the version's parsed header, which rebuilds the pull request as it was
	Actor       resolve.Author    `json:"-"`
	ActorTime   time.Time         `json:"-"`
}

// GetPRVersions retrieves all versions of a PR ordered by timestamp ascending (oldest first).
func GetPRVersions(ws gitmsg.Workspace, prRef string) Result[[]PRVersion] {
	// The item's own row answers where the pull request lives; no branch is guessed.
	item, err := GetReviewItemByRef(ws, prRef)
	if errors.Is(err, cache.ErrNotFound) {
		return result.Err[[]PRVersion]("NOT_FOUND", notFoundMessage("pull request", prRef, err))
	}
	if err != nil {
		return result.Err[[]PRVersion]("RESOLVE_FAILED", err.Error())
	}

	canonical, err := cache.ResolveToCanonical(protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash})
	if err != nil {
		return result.Err[[]PRVersion]("RESOLVE_FAILED", err.Error())
	}

	type rawVersion struct {
		RepoURL     protocol.RepoID
		Hash        string
		Branch      string
		AuthorName  string
		AuthorEmail string
		Message     string
		Timestamp   string
		Edits       sql.NullString
		Actor       resolve.Author
		ActorTime   string
	}

	rows, err := cache.QueryLocked(func(db *sql.DB) ([]rawVersion, error) {
		// ord keeps the canonical first and the hash breaks a same-second tie, so
		// version numbers and the draft-to-ready walk are stable.
		query := `
			SELECT * FROM (
				SELECT 0 AS ord, c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp, c.edits, c.actor_author_name, c.actor_author_email, c.actor_timestamp
				FROM core_commits c
				WHERE c.repo_url = ? AND c.hash = ?
				ORDER BY ` + cache.LiveFirstOrder("c") + `, c.branch LIMIT 1)
			UNION ALL
			SELECT 1 AS ord, c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp, c.edits, c.actor_author_name, c.actor_author_email, c.actor_timestamp
			FROM core_commits c
			WHERE c.rowid IN (` + cache.EditRowids() + `)
			ORDER BY ord ASC, timestamp ASC, hash ASC`
		dbRows, err := db.Query(query, canonical.RepoURL, canonical.Hash, canonical.RepoURL, canonical.Hash)
		if err != nil {
			return nil, err
		}
		defer dbRows.Close()
		var results []rawVersion
		for dbRows.Next() {
			var r rawVersion
			var ord int
			if err := dbRows.Scan(&ord, &r.RepoURL, &r.Hash, &r.Branch, &r.AuthorName, &r.AuthorEmail, &r.Message, &r.Timestamp, &r.Edits, &r.Actor.Name, &r.Actor.Email, &r.ActorTime); err != nil {
				return nil, err
			}
			results = append(results, r)
		}
		return results, dbRows.Err()
	})
	if err != nil {
		return result.Err[[]PRVersion]("QUERY_FAILED", err.Error())
	}
	if len(rows) == 0 {
		return result.Err[[]PRVersion]("NOT_FOUND", "no versions found")
	}

	proposal := make([]bool, len(rows))
	for i, r := range rows {
		proposal[len(rows)-1-i] = r.RepoURL != canonical.RepoURL
	}
	labels := resolve.HistoryLabels(proposal, !rows[0].Edits.Valid || rows[0].Edits.String == "")
	versions := make([]PRVersion, 0, len(rows))
	for i, r := range rows {
		label := labels[len(rows)-1-i]
		ts, _ := time.Parse(time.RFC3339, r.Timestamp)
		actorTime, _ := time.Parse(time.RFC3339, r.ActorTime)
		v := PRVersion{
			Number:      label.Number,
			Label:       label.Label,
			CommitHash:  r.Hash,
			RepoURL:     r.RepoURL,
			Branch:      r.Branch,
			AuthorName:  r.AuthorName,
			AuthorEmail: r.AuthorEmail,
			Timestamp:   ts,
			IsProposal:  r.RepoURL != canonical.RepoURL,
			Actor:       r.Actor,
			ActorTime:   actorTime,
		}
		if msg := protocol.ParseMessage(r.Message); msg != nil {
			v.Fields = msg.Header.Fields
			v.BaseTip = msg.Header.Fields["base-tip"]
			v.HeadTip = msg.Header.Fields["head-tip"]
			v.State = PRState(msg.Header.Fields["state"])
			v.IsRetracted = msg.Header.Fields["retracted"] == "true"
		}
		body := protocol.ExtractCleanContent(r.Message)
		if idx := strings.IndexByte(body, '\n'); idx >= 0 {
			v.Subject = body[:idx]
			v.Body = body[idx+1:]
		} else {
			v.Subject = body
		}
		versions = append(versions, v)
	}
	return result.Ok(versions)
}

// PRVersionDiff is the range-diff of two rows of the version history of a pull request.
type PRVersionDiff struct {
	From      PRVersion
	To        PRVersion
	RangeDiff string
}

// versionNumber returns the version number that a value is: a canonical decimal from 1 of fewer than 7 characters.
func versionNumber(value string) (int, bool) {
	n, err := strconv.Atoi(value)
	return n, err == nil && n >= 1 && len(value) < 7 && strconv.Itoa(n) == value
}

// versionValueForm refuses a value that is neither a version number nor a hexadecimal hash prefix of 7 or more characters.
func versionValueForm(value string) *result.Error {
	if _, ok := versionNumber(value); ok {
		return nil
	}
	if len(value) >= 7 && strings.Trim(strings.ToLower(value), "0123456789abcdef") == "" {
		return nil
	}
	return &result.Error{Code: result.InvalidArgument, Message: fmt.Sprintf("version %q: give a version number or a hash prefix of 7 or more characters", value)}
}

// versionRow returns the row that a value of the form of versionValueForm names: the version of a number, else the one row whose commit starts with the first 12 characters of the value.
func versionRow(versions []PRVersion, value string) (PRVersion, *result.Error) {
	if n, ok := versionNumber(value); ok {
		count := 0
		for _, v := range versions {
			if v.Number == n {
				return v, nil
			}
			count = max(count, v.Number)
		}
		return PRVersion{}, &result.Error{Code: "INVALID_VERSION", Message: fmt.Sprintf("version %d is out of range 1-%d", n, count)}
	}
	prefix := strings.ToLower(value)
	prefix = prefix[:min(len(prefix), 12)]
	var rows []PRVersion
	for _, v := range versions {
		if strings.HasPrefix(v.CommitHash, prefix) {
			rows = append(rows, v)
		}
	}
	switch len(rows) {
	case 1:
		return rows[0], nil
	case 0:
		return PRVersion{}, &result.Error{Code: "INVALID_VERSION", Message: fmt.Sprintf("version %q names no row of the pull request", value)}
	}
	return PRVersion{}, &result.Error{Code: "INVALID_VERSION", Message: fmt.Sprintf("version %q names %d rows of the pull request: give a longer hash prefix", value, len(rows))}
}

// ComparePRVersions returns a git range-diff between the two rows that from and to name, each a version number or a hash prefix; the form of each value is checked before the read.
func ComparePRVersions(ws gitmsg.Workspace, cacheDir, prRef, fromValue, toValue string) Result[PRVersionDiff] {
	for _, value := range []string{fromValue, toValue} {
		if e := versionValueForm(value); e != nil {
			return result.ErrFrom[PRVersionDiff](e)
		}
	}
	res := GetPRVersions(ws, prRef)
	if !res.Success {
		return result.ErrFrom[PRVersionDiff](res.Error)
	}
	from, e := versionRow(res.Data, fromValue)
	if e != nil {
		return result.ErrFrom[PRVersionDiff](e)
	}
	to, e := versionRow(res.Data, toValue)
	if e != nil {
		return result.ErrFrom[PRVersionDiff](e)
	}
	if from.BaseTip == "" || from.HeadTip == "" {
		return result.Err[PRVersionDiff]("MISSING_TIPS", fmt.Sprintf("version %s has no base-tip/head-tip", fromValue))
	}
	if to.BaseTip == "" || to.HeadTip == "" {
		return result.Err[PRVersionDiff]("MISSING_TIPS", fmt.Sprintf("version %s has no base-tip/head-tip", toValue))
	}
	diff := PRVersionDiff{From: from, To: to}
	// Identical tips mean the edit changed no code, so there is no range-diff.
	if from.BaseTip == to.BaseTip && from.HeadTip == to.HeadTip {
		return result.Ok(diff)
	}
	// A fork pull request's head commits live in the fork, so both sides resolve there.
	diffDir := ws.Dir
	if !tipsPresent(ws.Dir, from, to) {
		if pr := GetPR(ws, prRef); pr.Success {
			baseRef, headRef := qualifyPRRefs(ws, &pr.Data)
			if ctx := ResolveDiffContext(ws, cacheDir, baseRef, headRef); ctx.DiffDir != "" {
				diffDir = ctx.DiffDir
			}
		}
	}
	if !tipsPresent(diffDir, from, to) {
		return result.Err[PRVersionDiff]("TIPS_UNAVAILABLE", "version tips are not available locally: open the files-changed view with d")
	}
	output, err := git.RangeDiff(diffDir, from.BaseTip, from.HeadTip, to.BaseTip, to.HeadTip)
	if err != nil {
		return result.Err[PRVersionDiff]("RANGE_DIFF_FAILED", err.Error())
	}
	diff.RangeDiff = output
	return result.Ok(diff)
}

// tipsPresent reports whether all four version tips resolve as commits in diffDir.
func tipsPresent(diffDir string, from, to PRVersion) bool {
	return git.CommitExists(diffDir, from.BaseTip) && git.CommitExists(diffDir, from.HeadTip) &&
		git.CommitExists(diffDir, to.BaseTip) && git.CommitExists(diffDir, to.HeadTip)
}

type VersionAwareReview struct {
	ReviewerName    string      `json:"reviewer_name"`
	ReviewerEmail   string      `json:"reviewer_email"`
	State           ReviewState `json:"state"`
	ReviewedAt      time.Time   `json:"reviewed_at"`
	ReviewedVersion int         `json:"reviewed_version,omitempty"` // the version number of the reviewed row; none for a proposal
	ReviewedLabel   string      `json:"reviewed_label"`
	CurrentVersion  int         `json:"current_version,omitempty"` // the version number of the current row; none for a proposal
	CurrentLabel    string      `json:"current_label"`
	HeadChanged     bool        `json:"head_changed"`
	CodeChanged     bool        `json:"code_changed"`
	Stale           bool        `json:"stale"`
}

// GetVersionAwareReviews computes per-reviewer review staleness against PR versions, in the order of the key of the person, with the verdicts that resolve.CanReview admits for the trusted repositories of the workspace.
func GetVersionAwareReviews(ws gitmsg.Workspace, prRef string) Result[[]VersionAwareReview] {
	vRes := GetPRVersions(ws, prRef)
	if !vRes.Success {
		return result.ErrFrom[[]VersionAwareReview](vRes.Error)
	}
	versions := vRes.Data
	if len(versions) == 0 {
		return result.Ok([]VersionAwareReview{})
	}

	// Get the canonical PR to fetch feedback
	prRes := GetPR(ws, prRef)
	if !prRes.Success {
		return result.ErrFrom[[]VersionAwareReview](prRes.Error)
	}
	pr := prRes.Data
	feedbackRes := GetFeedbackForPR(ws, prKeyOf(pr))
	if !feedbackRes.Success {
		return result.ErrFrom[[]VersionAwareReview](feedbackRes.Error)
	}

	currentVersion := currentVersionOf(versions)
	var reviews []VersionAwareReview
	verdict := func(f Feedback) resolve.Verdict {
		return feedbackVerdict(ws, f, pr.Repository)
	}
	latest := resolve.LatestVerdicts(feedbackRes.Data, verdict)
	for _, key := range slices.Sorted(maps.Keys(latest)) {
		info := latest[key]
		reviewedVersion, headChanged, codeChanged := reviewedVersionOf(ws, versions, currentVersion, info.Timestamp)
		reviews = append(reviews, VersionAwareReview{
			ReviewerName:    info.Author.Name,
			ReviewerEmail:   info.Author.Email,
			State:           info.ReviewState,
			ReviewedAt:      info.Timestamp,
			ReviewedVersion: versions[reviewedVersion].Number,
			ReviewedLabel:   versions[reviewedVersion].Label,
			CurrentVersion:  versions[currentVersion].Number,
			CurrentLabel:    versions[currentVersion].Label,
			HeadChanged:     headChanged,
			CodeChanged:     codeChanged,
			Stale:           codeChanged && reviewedVersion < currentVersion,
		})
	}
	return result.Ok(reviews)
}

// countsForReview reports whether a review can be of the version: a version of the owner, or an accepted proposal.
func countsForReview(v PRVersion) bool {
	return !v.IsProposal || cache.ProposalState(protocol.CommitKey{RepoURL: v.RepoURL, Hash: v.CommitHash}) == cache.ProposalAccepted
}

// currentVersionOf returns the index of the last version that a review can be of, so a pending or declined proposal is never the current version.
func currentVersionOf(versions []PRVersion) int {
	for i := len(versions) - 1; i > 0; i-- {
		if countsForReview(versions[i]) {
			return i
		}
	}
	return 0
}

// reviewedVersionOf returns the last version that a review can be of whose time is not after the time of a review, the first version when none is, and whether the head-tip and the patches changed from it to the current version.
func reviewedVersionOf(ws gitmsg.Workspace, versions []PRVersion, current int, at time.Time) (int, bool, bool) {
	reviewed := 0
	for i, v := range versions[:current+1] {
		if !v.Timestamp.After(at) && countsForReview(v) {
			reviewed = i
		}
	}
	rv, latest := versions[reviewed], versions[current]
	headChanged := rv.HeadTip != latest.HeadTip
	codeChanged := headChanged
	if headChanged && rv.BaseTip != "" && rv.HeadTip != "" && latest.BaseTip != "" && latest.HeadTip != "" {
		if equal, err := git.PatchesEqual(ws.Dir, rv.BaseTip, rv.HeadTip, latest.BaseTip, latest.HeadTip); err == nil {
			codeChanged = !equal
		} else {
			// Without the patch comparison a rebase reads as a code change, the safe direction.
			log.Debug("PatchesEqual failed; treating head move as code change",
				"reviewedHead", rv.HeadTip, "latestHead", latest.HeadTip, "error", err)
		}
	}
	return reviewed, headChanged, codeChanged
}

// staleApprovers returns, sorted, the email of each latest approval of an older version that the merge gate needs again: each of a declared reviewer, and each one when no approval is of the present version; a review is stale as GetVersionAwareReviews decides it.
func staleApprovers(ws gitmsg.Workspace, feedback []Feedback, prRepo protocol.RepoID, reviewers []string, versions []PRVersion) []string {
	declared := map[string]bool{}
	for _, email := range reviewers {
		declared[resolve.PersonKey(email)] = true
	}
	var needed, others []string
	fresh := false
	current := currentVersionOf(versions)
	verdict := func(f Feedback) resolve.Verdict { return feedbackVerdict(ws, f, prRepo) }
	for key, f := range resolve.LatestVerdicts(feedback, verdict) {
		if f.ReviewState != ReviewStateApproved {
			continue
		}
		reviewed, _, codeChanged := reviewedVersionOf(ws, versions, current, f.Timestamp)
		switch {
		case !codeChanged || reviewed == current:
			fresh = true
		case declared[key]:
			needed = append(needed, f.Author.Email)
		default:
			others = append(others, f.Author.Email)
		}
	}
	if !fresh {
		needed = append(needed, others...)
	}
	slices.Sort(needed)
	return needed
}
