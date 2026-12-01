// provider_branches.go - The head and base notifications driven by review_branch_observations
package review

import (
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// getBranchStateNotifications reports every open pull request whose branch moved or vanished.
func getBranchStateNotifications(ws gitmsg.Workspace) []notifications.Notification {
	workspaceURL := ws.RepoURL
	if workspaceURL == "" {
		return nil
	}
	branch := gitmsg.GetExtBranch(ws.Dir, "review")
	prRes := GetPullRequestsWithForks(ws, branch, []string{"open"}, "", 0)
	if !prRes.Success {
		return nil
	}
	var result []notifications.Notification
	for _, pr := range prRes.Data {
		if !prStakeholder(ws, pr) {
			continue
		}
		notifs := branchStateForPR(pr)
		result = append(result, notifs...)
	}
	return result
}

// branchStateForPR compares one pull request's stored tips to their observations.
func branchStateForPR(pr PullRequest) []notifications.Notification {
	headRepo, headBranch := resolve.BranchTarget(pr.Head, pr.Repository)
	baseRepo, baseBranch := resolve.BranchTarget(pr.Base, pr.Repository)
	headObs, _ := getBranchObservation(headRepo, headBranch)
	baseObs, _ := getBranchObservation(baseRepo, baseBranch)
	prRef := protocol.CreateRef(protocol.RefTypeCommit, protocol.ParseRef(pr.ID).Value, pr.Repository, pr.Branch)
	if headObs != nil && !headObs.Exists {
		return []notifications.Notification{branchStateNotif(prRef, pr,
			"head-deleted", pr.Head, pr.HeadTip, "", false)}
	}
	if baseObs != nil && !baseObs.Exists {
		return []notifications.Notification{branchStateNotif(prRef, pr,
			"base-deleted", pr.Base, pr.BaseTip, "", false)}
	}
	var result []notifications.Notification
	if headObs != nil && headObs.Tip != "" && headObs.Tip != pr.HeadTip {
		result = append(result, branchStateNotif(prRef, pr,
			"head-advanced", pr.Head, pr.HeadTip, headObs.Tip, true))
	}
	if baseObs != nil && baseObs.Tip != "" && baseObs.Tip != pr.BaseTip {
		result = append(result, branchStateNotif(prRef, pr,
			"base-advanced", pr.Base, pr.BaseTip, baseObs.Tip, true))
	}
	return result
}

// prStakeholder returns true when the user of the workspace authored the PR or is one of its reviewers, by the key of the person.
func prStakeholder(ws gitmsg.Workspace, pr PullRequest) bool {
	return resolve.SamePerson(pr.Author.Email, ws.Email) || resolve.HasPerson(pr.Reviewers, ws.Email)
}

// branchStateNotif assembles one branch state notification.
func branchStateNotif(prRef string, pr PullRequest, notifType, branchRef,
	storedTip, observedTip string, includeContent bool) notifications.Notification {
	prHash := protocol.ParseRef(pr.ID).Value
	rn := ReviewNotification{
		ID:         prRef,
		Type:       notifType,
		RepoURL:    pr.Repository,
		Hash:       prHash,
		Branch:     pr.Branch,
		PRSubject:  pr.Subject,
		ActorName:  pr.Author.Name,
		ActorEmail: pr.Author.Email,
		Timestamp:  pr.Timestamp,
	}
	if includeContent {
		rn.Content = branchRef + ": " + storedTip + " → " + observedTip
	} else {
		rn.Content = branchRef
	}
	return notifications.Notification{
		RepoURL:   pr.Repository,
		Hash:      prHash,
		Branch:    pr.Branch,
		Type:      notifType,
		Source:    "review",
		Item:      rn,
		Actor:     notifications.Actor{Name: pr.Author.Name, Email: pr.Author.Email},
		ActorRepo: pr.Repository,
		Timestamp: pr.Timestamp,
		Condition: true,
		Subject:   pr.Subject,
		Glyph:     protocol.TypeGlyph("branch", ""),
	}
}
