// provider.go - Review notification provider for fork PRs and feedback
package review

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type reviewNotificationProvider struct{}

// init registers the review notification provider.
func init() {
	notifications.RegisterProvider("review", &reviewNotificationProvider{})
}

// notificationSelectFromView is baseSelectFromView with the read state as a trailing column.
var notificationSelectFromView = cache.ResolvedSelect("review_items_resolved",
	reviewExtColumns+`,
       nr.repo_url`) + `
	` + cache.ReadStateJoin("nr", "v.repo_url", "v.hash") + `
`

// feedbackSelectFromView is notificationSelectFromView with the message of the live row of the pull request of the feedback as the last column.
var feedbackSelectFromView = cache.ResolvedSelect("review_items_resolved",
	reviewExtColumns+`,
       nr.repo_url,
       (SELECT COALESCE(p.resolved_message, p.message) FROM core_commits p WHERE p.repo_url = v.pull_request_repo_url AND p.hash = v.pull_request_hash
        ORDER BY `+cache.LiveFirstOrder("p")+`, p.branch LIMIT 1)`) + `
	` + cache.ReadStateJoin("nr", "v.repo_url", "v.hash") + `
`

// ReviewNotification holds review-specific notification data.
type ReviewNotification struct {
	ID          string
	Type        string // "fork-pr", "feedback", "approved", "changes-requested", "review-requested", "pr-merged", "pr-closed", "pr-ready"
	RepoURL     protocol.RepoID
	Hash        string
	Branch      string
	PRSubject   string
	PRRepoURL   protocol.RepoID
	PRHash      string
	PRBranch    string
	ActorName   string
	ActorEmail  string
	Timestamp   time.Time
	IsRead      bool
	ReviewState string
	Content     string
}

// GetNotifications returns review notifications (fork PRs + feedback on workspace PRs).
func (p *reviewNotificationProvider) GetNotifications(ws gitmsg.Workspace, filter notifications.Filter) ([]notifications.Notification, error) {
	if ws.RepoURL == "" {
		return nil, nil
	}

	var result []notifications.Notification

	// A fork pull request that asks the user for a review stays as review-requested: the first entry of a commit wins.
	rrNotifs, err := getReviewRequestedNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, rrNotifs...)
	}

	forkNotifs, err := getForkPRNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, forkNotifs...)
	}

	fbNotifs, err := getFeedbackNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, fbNotifs...)
	}

	scNotifs, err := getPRStateChangeNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, scNotifs...)
	}

	drNotifs, err := getDraftReadyNotifications(ws, filter.UnreadOnly)
	if err == nil {
		result = append(result, drNotifs...)
	}

	result = append(result, getBranchStateNotifications(ws)...)

	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, nil
}

// getForkPRNotifications returns notifications for PRs created on fork repos targeting the workspace.
func getForkPRNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	forkURLs := ws.Forks
	userEmail := resolve.PersonKey(ws.Email)
	if len(forkURLs) == 0 {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		ph := strings.Repeat("?,", len(forkURLs))
		ph = ph[:len(ph)-1]
		query := notificationSelectFromView + `
			WHERE v.type = 'pull-request'
			  AND v.repo_url IN (` + ph + `)
			  AND LOWER(v.author_email) != ?
			  AND ` + cache.LiveItemFilter + `
			  AND COALESCE(v.draft, 0) = 0`
		args := make([]interface{}, 0, len(forkURLs)+2)
		for _, u := range forkURLs {
			args = append(args, u)
		}
		args = append(args, userEmail)
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.timestamp DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		seen := map[string]bool{}
		for rows.Next() {
			item, isRead, err := scanResolvedRowWithRead(rows)
			if err != nil {
				return nil, err
			}
			if seen[item.Hash] {
				continue
			}
			if !forkPRTargetsWorkspace(ws, *item) {
				continue
			}
			seen[item.Hash] = true
			subject, _ := protocol.SplitSubjectBody(item.Content)
			rn := ReviewNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch),
				Type:       "fork-pr",
				RepoURL:    item.RepoURL,
				Hash:       item.Hash,
				Branch:     item.Branch,
				PRSubject:  subject,
				ActorName:  item.AuthorName,
				ActorEmail: item.AuthorEmail,
				Timestamp:  item.Timestamp,
				IsRead:     isRead,
			}
			result = append(result, notifications.Notification{
				RepoURL:   item.RepoURL,
				Hash:      item.Hash,
				Branch:    item.Branch,
				Type:      "fork-pr",
				Source:    "review",
				Item:      rn,
				Actor:     notifications.Actor{Name: item.AuthorName, Email: item.AuthorEmail},
				ActorRepo: item.RepoURL,
				Timestamp: item.Timestamp,
				IsRead:    isRead,
				Subject:   subject,
				Glyph:     protocol.TypeGlyph("pull-request", item.State),
			})
		}
		return result, rows.Err()
	})
}

// getFeedbackNotifications returns notifications for feedback on the user's PRs (workspace, adopted original or authored).
func getFeedbackNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	workspaceURL := ws.RepoURL
	userEmail := resolve.PersonKey(ws.Email)
	// The LIKE only narrows the rows; the parse of adoptionTargets reads the field.
	originals, err := adoptionTargets(`v.repo_url = ? AND v.raw_message LIKE '%adopts="%' AND `+cache.LiveItemFilter, []interface{}{workspaceURL})
	if err != nil {
		return nil, err
	}
	adopted, adoptedArgs := "", []interface{}(nil)
	if len(originals) > 0 {
		targets := make([]prTarget, 0, len(originals))
		for _, t := range originals {
			targets = append(targets, t)
		}
		cond, args := feedbackCondition(targets)
		adopted, adoptedArgs = "OR "+cond, args
	}
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		query := feedbackSelectFromView + `
			WHERE v.type = 'feedback'
			  AND (
			    v.pull_request_repo_url = ?
			    OR EXISTS (
			      SELECT 1 FROM review_items_resolved pr
			      WHERE pr.repo_url = v.pull_request_repo_url
			        AND pr.hash = v.pull_request_hash
			        AND pr.type = 'pull-request'
			        AND LOWER(pr.author_email) = ?
			    )
			    ` + adopted + `
			  )
			  AND LOWER(v.author_email) != ?
			  AND ` + cache.LiveItemFilter
		args := append([]interface{}{workspaceURL, userEmail}, adoptedArgs...)
		args = append(args, userEmail)
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.timestamp DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		for rows.Next() {
			var readRepoURL, prMessage sql.NullString
			item, err := scanReviewRow(rows, &readRepoURL, &prMessage)
			if err != nil {
				return nil, err
			}
			isRead := readRepoURL.Valid
			notifType := "feedback"
			reviewState := item.ReviewStateField
			switch ReviewState(reviewState) {
			case ReviewStateApproved:
				notifType = "approved"
			case ReviewStateChangesRequested:
				notifType = "changes-requested"
			}
			subject, _ := protocol.SplitSubjectBody(item.Content)
			rn := ReviewNotification{
				ID:          protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch),
				Type:        notifType,
				RepoURL:     item.RepoURL,
				Hash:        item.Hash,
				Branch:      item.Branch,
				Content:     subject,
				PRRepoURL:   item.PullRequestRepoURL,
				PRHash:      item.PullRequestHash,
				PRBranch:    item.PullRequestBranch,
				ActorName:   item.AuthorName,
				ActorEmail:  item.AuthorEmail,
				Timestamp:   item.Timestamp,
				IsRead:      isRead,
				ReviewState: reviewState,
			}
			result = append(result, notifications.Notification{
				RepoURL:   item.RepoURL,
				Hash:      item.Hash,
				Branch:    item.Branch,
				Type:      notifType,
				Source:    "review",
				Item:      rn,
				Actor:     notifications.Actor{Name: item.AuthorName, Email: item.AuthorEmail},
				ActorRepo: item.RepoURL,
				Timestamp: item.Timestamp,
				IsRead:    isRead,
				Subject:   feedbackTarget(prMessage.String, item.References),
				Excerpt:   subject,
				Glyph:     feedbackGlyph(notifType),
			})
		}
		return result, rows.Err()
	})
}

// getReviewRequestedNotifications returns notifications for PRs where the user is a requested reviewer.
func getReviewRequestedNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	if userEmail == "" {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		open, args := stateCondition([]string{string(PRStateOpen)})
		query := notificationSelectFromView + `
			WHERE v.type = 'pull-request'
			  AND ` + open + `
			  AND COALESCE(v.draft, 0) = 0
			  AND v.reviewers LIKE '%' || ? || '%' ESCAPE '\'
			  AND LOWER(v.author_email) != ?
			  AND ` + cache.LiveItemFilter
		args = append(args, cache.EscapeLike(userEmail), userEmail)
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY v.timestamp DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		for rows.Next() {
			item, isRead, err := scanResolvedRowWithRead(rows)
			if err != nil {
				return nil, err
			}
			// LIKE ignores the case of the ASCII letters, so the key finds each spelling; HasPerson keeps an entry and drops a part of one.
			if !resolve.HasPerson(text.SplitCSV(item.Reviewers), userEmail) {
				continue
			}
			subject, _ := protocol.SplitSubjectBody(item.Content)
			rn := ReviewNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch),
				Type:       "review-requested",
				RepoURL:    item.RepoURL,
				Hash:       item.Hash,
				Branch:     item.Branch,
				PRSubject:  subject,
				ActorName:  item.AuthorName,
				ActorEmail: item.AuthorEmail,
				Timestamp:  item.Timestamp,
				IsRead:     isRead,
			}
			result = append(result, notifications.Notification{
				RepoURL:   item.RepoURL,
				Hash:      item.Hash,
				Branch:    item.Branch,
				Type:      "review-requested",
				Source:    "review",
				Item:      rn,
				Actor:     notifications.Actor{Name: item.AuthorName, Email: item.AuthorEmail},
				ActorRepo: item.RepoURL,
				Timestamp: item.Timestamp,
				IsRead:    isRead,
				Subject:   subject,
				Glyph:     protocol.TypeGlyph("pull-request", item.State),
			})
		}
		return result, rows.Err()
	})
}

// getPRStateChangeNotifications returns one notification per edit whose action merges or closes a pull request the user authored.
func getPRStateChangeNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	userEmail := resolve.PersonKey(ws.Email)
	if userEmail == "" {
		return nil, nil
	}
	return cache.QueryLocked(func(db *sql.DB) ([]notifications.Notification, error) {
		query := `
			SELECT ec.repo_url, ec.hash, ec.branch,
			       COALESCE(ec.origin_author_name, ec.author_name),
			       COALESCE(ec.origin_author_email, ec.author_email),
			       COALESCE(ec.origin_time, ec.timestamp),
			       ri.state,
			       pr.resolved_message,
			       pr.repo_url, pr.hash, pr.branch,
			       CASE WHEN nr.repo_url IS NOT NULL THEN 1 ELSE 0 END
			FROM core_commits_version cv
			JOIN core_commits ec ON cv.edit_repo_url = ec.repo_url AND cv.edit_hash = ec.hash AND cv.edit_branch = ec.branch
			JOIN review_items ri ON cv.edit_repo_url = ri.repo_url AND cv.edit_hash = ri.hash AND cv.edit_branch = ri.branch
			JOIN review_items_resolved pr ON cv.canonical_repo_url = pr.repo_url AND cv.canonical_hash = pr.hash
			 AND pr.branch = ` + cache.LiveItemBranch("review_items", "cv.canonical_repo_url", "cv.canonical_hash") + `
			` + cache.ReadStateJoin("nr", "ec.repo_url", "ec.hash") + `
			WHERE cv.edit_branch = ` + cache.LiveItemBranch("review_items", "cv.edit_repo_url", "cv.edit_hash") + `
			  AND ec.action IN ('merged', 'closed')
			  AND pr.type = 'pull-request'
			  AND LOWER(pr.author_email) = ?
			  AND LOWER(COALESCE(ec.origin_author_email, ec.author_email)) != ?
			  AND ec.stale_since IS NULL
			  AND NOT pr.is_retracted`
		args := []interface{}{userEmail, userEmail}
		if unreadOnly {
			query += " AND nr.repo_url IS NULL"
		}
		query += " ORDER BY ec.timestamp DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []notifications.Notification
		for rows.Next() {
			var ecRepoURL protocol.RepoID
			var ecHash, ecBranch, actorName, actorEmail string
			var ts, state sql.NullString
			var prMessage sql.NullString
			var prRepoURL protocol.RepoID
			var prHash, prBranch string
			var isRead int
			if err := rows.Scan(
				&ecRepoURL, &ecHash, &ecBranch,
				&actorName, &actorEmail, &ts,
				&state, &prMessage,
				&prRepoURL, &prHash, &prBranch,
				&isRead,
			); err != nil {
				return nil, err
			}
			var timestamp time.Time
			if ts.Valid {
				timestamp, _ = time.Parse(time.RFC3339, ts.String)
			}
			notifType := "pr-merged"
			if state.String == "closed" {
				notifType = "pr-closed"
			}
			subject := ""
			if prMessage.Valid {
				content := protocol.ExtractCleanContent(prMessage.String)
				subject, _ = protocol.SplitSubjectBody(content)
			}
			rn := ReviewNotification{
				ID:         protocol.CreateRef(protocol.RefTypeCommit, ecHash, ecRepoURL, ecBranch),
				Type:       notifType,
				RepoURL:    ecRepoURL,
				Hash:       ecHash,
				Branch:     ecBranch,
				PRSubject:  subject,
				PRRepoURL:  prRepoURL,
				PRHash:     prHash,
				PRBranch:   prBranch,
				ActorName:  actorName,
				ActorEmail: actorEmail,
				Timestamp:  timestamp,
				IsRead:     isRead == 1,
			}
			result = append(result, notifications.Notification{
				RepoURL:   ecRepoURL,
				Hash:      ecHash,
				Branch:    ecBranch,
				Type:      notifType,
				Source:    "review",
				Item:      rn,
				Actor:     notifications.Actor{Name: actorName, Email: actorEmail},
				ActorRepo: ecRepoURL,
				Timestamp: timestamp,
				IsRead:    isRead == 1,
				Subject:   subject,
				Glyph:     protocol.TypeGlyph("pull-request", state.String),
			})
		}
		return result, rows.Err()
	})
}

// getDraftReadyNotifications returns one notification per draft-to-ready edit on a fork pull request.
func getDraftReadyNotifications(ws gitmsg.Workspace, unreadOnly bool) ([]notifications.Notification, error) {
	workspaceURL := ws.RepoURL
	forkURLs := ws.Forks
	if len(forkURLs) == 0 {
		return nil, nil
	}
	branch := gitmsg.GetExtBranch(ws.Dir, "review")
	prRes := GetPullRequestsWithForks(ws, branch, nil, "", 0)
	if !prRes.Success {
		return nil, errors.New(prRes.Error.Message)
	}
	var result []notifications.Notification
	for _, pr := range prRes.Data {
		if pr.Repository == workspaceURL {
			continue
		}
		vRes := GetPRVersions(ws, pr.ID)
		if !vRes.Success {
			continue
		}
		for _, edit := range draftReadyEdits(vRes.Data) {
			notif, ok := draftReadyNotif(ws, pr, edit, unreadOnly)
			if ok {
				result = append(result, notif)
			}
		}
	}
	return result, nil
}

// draftReadyEdits returns the versions that clear draft where the version before them set it.
func draftReadyEdits(versions []PRVersion) []PRVersion {
	var out []PRVersion
	for i := 1; i < len(versions); i++ {
		if versions[i-1].Fields["draft"] == "true" && versions[i].Fields["draft"] != "true" && !versions[i].IsRetracted {
			out = append(out, versions[i])
		}
	}
	return out
}

// draftReadyNotif builds the pr-ready notification for one transition edit, keyed by the edit hash.
func draftReadyNotif(ws gitmsg.Workspace, pr PullRequest, edit PRVersion, unreadOnly bool) (notifications.Notification, bool) {
	userKey := resolve.PersonKey(ws.Email)
	actorName, actorEmail := edit.AuthorName, edit.AuthorEmail
	if name := edit.Fields["origin-author-name"]; name != "" {
		actorName = name
	}
	if email := edit.Fields["origin-author-email"]; email != "" {
		actorEmail = email
	}
	if resolve.PersonKey(actorEmail) == userKey {
		return notifications.Notification{}, false
	}
	timestamp := edit.Timestamp
	if originTime, err := time.Parse(time.RFC3339, edit.Fields["origin-time"]); err == nil {
		timestamp = originTime
	}
	isRead := isNotificationRead(edit.RepoURL, edit.CommitHash)
	if unreadOnly && isRead {
		return notifications.Notification{}, false
	}
	prParsed := protocol.ParseRef(pr.ID)
	rn := ReviewNotification{
		ID:         protocol.CreateRef(protocol.RefTypeCommit, edit.CommitHash, edit.RepoURL, edit.Branch),
		Type:       "pr-ready",
		RepoURL:    edit.RepoURL,
		Hash:       edit.CommitHash,
		Branch:     edit.Branch,
		PRSubject:  pr.Subject,
		PRRepoURL:  pr.Repository,
		PRHash:     prParsed.Value,
		PRBranch:   pr.Branch,
		ActorName:  actorName,
		ActorEmail: actorEmail,
		Timestamp:  timestamp,
		IsRead:     isRead,
	}
	return notifications.Notification{
		RepoURL:   edit.RepoURL,
		Hash:      edit.CommitHash,
		Branch:    edit.Branch,
		Type:      "pr-ready",
		Source:    "review",
		Item:      rn,
		Actor:     notifications.Actor{Name: actorName, Email: actorEmail},
		ActorRepo: edit.RepoURL,
		Timestamp: timestamp,
		IsRead:    isRead,
		Subject:   pr.Subject,
		Glyph:     protocol.TypeGlyph("pull-request", string(pr.State)),
	}, true
}

// isNotificationRead reports whether the event of a commit is read.
func isNotificationRead(repoURL protocol.RepoID, hash string) bool {
	read, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_notification_state
			WHERE `+cache.EventStateMatch("?1", "?2")+` AND read_at IS NOT NULL`, repoURL, hash).Scan(&count)
		return count > 0, err
	})
	return err == nil && read
}

// scanResolvedRowWithRead scans a notificationSelectFromView row and its read state.
func scanResolvedRowWithRead(s cache.RowScanner) (*ReviewItem, bool, error) {
	var readRepoURL sql.NullString
	item, err := scanReviewRow(s, &readRepoURL)
	if err != nil {
		return nil, false, err
	}
	return item, readRepoURL.Valid, nil
}

// feedbackTarget returns the first line of the pull request of a feedback, else the subject that its first reference quotes.
func feedbackTarget(prMessage string, refs []protocol.Ref) string {
	if subject := notifications.FirstLine(prMessage); subject != "" {
		return subject
	}
	if len(refs) == 0 {
		return ""
	}
	subject, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(refs[0].Metadata), ">"), "\n")
	return strings.TrimSpace(subject)
}

// feedbackGlyph returns the icon of a review as the timeline shows it, else the feedback glyph.
func feedbackGlyph(notifType string) string {
	switch notifType {
	case "approved":
		return "✓"
	case "changes-requested":
		return "✗"
	}
	return protocol.TypeGlyph("feedback", "")
}
