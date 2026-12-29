// stack.go - Stacked PR query and traversal functions
package review

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// StackEntry represents a PR in a stack with its position.
type StackEntry struct {
	PullRequest PullRequest
	Position    int
}

// GetStack reconstructs a stack from any member, root first.
func GetStack(ws gitmsg.Workspace, prRef string) Result[[]StackEntry] {
	res := getStack(ws, prRef)
	prs := make([]PullRequest, len(res.Data))
	for i, entry := range res.Data {
		prs[i] = entry.PullRequest
	}
	for i, pr := range markPullRequests(ws, prs) {
		res.Data[i].PullRequest = pr
	}
	return res
}

// getStack is GetStack with no unpushed mark.
func getStack(ws gitmsg.Workspace, prRef string) Result[[]StackEntry] {
	startResult := getPR(ws, prRef)
	if !startResult.Success {
		return result.ErrFrom[[]StackEntry](startResult.Error)
	}
	start := startResult.Data

	// Walk down to find the root (PR with no depends-on or all merged deps)
	root := start
	visited := map[string]bool{root.ID: true}
	for len(root.DependsOn) > 0 {
		depRef := qualifyRefWithRepo(root.DependsOn[0], root.Repository)
		depResult := getPR(ws, depRef)
		if !depResult.Success {
			break
		}
		dep := depResult.Data
		if visited[dep.ID] {
			break
		}
		visited[dep.ID] = true
		root = dep
	}

	// Walk up from root, collecting the stack
	var entries []StackEntry
	entries = append(entries, StackEntry{PullRequest: root, Position: 0})
	visited = map[string]bool{root.ID: true}

	current := root
	for {
		dependents := getDependents(protocol.CommitKey{RepoURL: current.Repository, Hash: protocol.RefHash(current.ID)})
		var next *PullRequest
		for _, dep := range dependents {
			if !visited[dep.ID] {
				next = &dep
				break
			}
		}
		if next == nil {
			break
		}
		visited[next.ID] = true
		entries = append(entries, StackEntry{PullRequest: *next, Position: len(entries)})
		current = *next
	}

	if len(entries) <= 1 {
		return result.Err[[]StackEntry]("NOT_A_STACK", "pull request is not part of a stack")
	}

	return result.Ok(entries)
}

// FindPRByHead finds the open pull requests of repoURL whose head is the given branch ref, so a relative head of another repository does not match.
func FindPRByHead(ws gitmsg.Workspace, repoURL protocol.RepoID, headRef string) []PullRequest {
	if headRef == "" {
		return nil
	}
	items, err := cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		open, args := stateCondition([]string{string(PRStateOpen)})
		query := baseSelectFromView + `
			WHERE v.type = 'pull-request'
			  AND ` + open + `
			  AND v.repo_url = ? AND v.head = ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted`
		rows, err := db.Query(query, append(args, repoURL, headRef)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []ReviewItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			result = append(result, *item)
		}
		return result, rows.Err()
	})
	if err != nil {
		return nil
	}
	prs := make([]PullRequest, 0, len(items))
	for _, item := range items {
		prs = append(prs, ReviewItemToPullRequest(item))
	}
	return markPullRequests(ws, prs)
}

// RebaseStack rebases every pull request above the given one, stopping at the first failure.
func RebaseStack(ws gitmsg.Workspace, prRef string) Result[[]PullRequest] {
	startItem, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[[]PullRequest]("NOT_FOUND", err.Error())
	}
	start := ReviewItemToPullRequest(*startItem)
	if start.State != PRStateOpen {
		return result.Err[[]PullRequest]("INVALID_STATE", "cannot rebase stack: pull request is "+string(start.State))
	}

	// Collect the upward chain from this PR
	var chain []PullRequest
	current := start
	visited := map[string]bool{current.ID: true}
	for {
		dependents := getDependents(protocol.CommitKey{RepoURL: current.Repository, Hash: protocol.RefHash(current.ID)})
		var next *PullRequest
		for _, dep := range dependents {
			if !visited[dep.ID] && dep.State == PRStateOpen {
				next = &dep
				break
			}
		}
		if next == nil {
			break
		}
		visited[next.ID] = true
		chain = append(chain, *next)
		current = *next
	}

	if len(chain) == 0 {
		return result.Err[[]PullRequest]("NO_DEPENDENTS", "no open dependents to rebase")
	}

	var updated []PullRequest
	for _, dep := range chain {
		syncResult := syncPRBranch(ws, dep.ID, "rebase")
		if !syncResult.Success {
			return result.Err[[]PullRequest]("REBASE_FAILED",
				fmt.Sprintf("rebase failed on \"%s\": %s", dep.Subject, syncResult.Error.Message))
		}
		updated = append(updated, syncResult.Data)
	}

	return result.Ok(markPullRequests(ws, updated))
}

// SyncStackTips updates base-tip/head-tip for all open PRs in the stack.
func SyncStackTips(ws gitmsg.Workspace, prRef string) Result[[]PullRequest] {
	stackResult := getStack(ws, prRef)
	if !stackResult.Success {
		return result.ErrFrom[[]PullRequest](stackResult.Error)
	}

	var updated []PullRequest
	for _, entry := range stackResult.Data {
		if entry.PullRequest.State != PRStateOpen {
			continue
		}
		tipResult := updatePRTips(ws, entry.PullRequest.ID)
		if !tipResult.Success {
			continue
		}
		updated = append(updated, tipResult.Data)
	}

	return result.Ok(markPullRequests(ws, updated))
}

// qualifyRefWithRepo fills a ref's missing repository from defaultRepo.
func qualifyRefWithRepo(ref string, defaultRepo protocol.RepoID) string {
	if defaultRepo == "" {
		return ref
	}
	parsed := protocol.ParseRef(ref)
	if parsed.Repository != "" {
		return ref
	}
	return protocol.CreateRef(parsed.Type, parsed.Value, defaultRepo, parsed.Branch)
}

// getDependents finds the pull requests whose depends-on names the given pull request by repository and hash, each reference read in the repository of its row.
func getDependents(target protocol.CommitKey) []PullRequest {
	if len(target.Hash) < 12 {
		return nil
	}
	hash := target.Hash[:12]
	items, err := cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		query := baseSelectFromView + `
			WHERE v.type = 'pull-request'
			  AND v.depends_on LIKE ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted`
		rows, err := db.Query(query, "%"+hash+"%")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []ReviewItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			result = append(result, *item)
		}
		return result, rows.Err()
	})
	if err != nil {
		return nil
	}
	// A copy and the original it adopts both carry the depends-on, so the original collapses into its copy.
	adopted := map[protocol.CommitKey]bool{}
	for _, item := range items {
		if key, ok := resolve.RefKey(item.Adopts, item.RepoURL); ok {
			adopted[protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}] = true
		}
	}
	prs := make([]PullRequest, 0, len(items))
	for _, item := range items {
		if adopted[adoptedPRKey(rowKeyOf(item).CommitKey)] {
			continue
		}
		// The LIKE match is broad, so each candidate is checked against the commit keys of its depends-on.
		if dependsOnTarget(item, protocol.CommitKey{RepoURL: target.RepoURL, Hash: hash}) {
			prs = append(prs, ReviewItemToPullRequest(item))
		}
	}
	return prs
}

// dependsOnTarget reports whether a depends-on of a pull request row names the target, by the reference rule of resolve.RefTargets in the repository of the row; a copy reads a relative reference also in the repository of the original that it adopts, whose text it carries.
func dependsOnTarget(item ReviewItem, target protocol.CommitKey) bool {
	repos := []protocol.RepoID{item.RepoURL}
	if adopts, ok := resolve.RefKey(item.Adopts, item.RepoURL); ok {
		repos = append(repos, adopts.RepoURL)
	}
	for _, repo := range repos {
		for _, key := range resolve.RefTargets(item.DependsOn, repo) {
			dep := protocol.CommitKey{RepoURL: repo, Hash: key}
			if strings.Contains(key, "#") {
				named := protocol.ParseRef(key).Repository
				dep = protocol.CommitKey{RepoURL: named, Hash: resolve.RefTarget(key, named)}
			}
			if dep == target {
				return true
			}
		}
	}
	return false
}
