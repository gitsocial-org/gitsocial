// adopt.go - Adopting a registered fork's pull request as a workspace copy (GITMSG.md 1.5)
package review

import (
	"database/sql"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// adoptedPRCopy returns the workspace pull request adopting the given original, or nil.
func adoptedPRCopy(ws gitmsg.Workspace, original protocol.CommitKey) *ReviewItem {
	items, err := cache.QueryLocked(func(db *sql.DB) ([]ReviewItem, error) {
		rows, err := db.Query(baseSelectFromView+`
			WHERE v.repo_url = ? AND v.type = ? AND v.raw_message LIKE ? ESCAPE '\'
			  AND NOT v.is_edit_commit AND NOT v.is_retracted`,
			ws.RepoURL, string(ItemTypePullRequest), "%"+cache.EscapeLike(`adopts="`)+"%")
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
		return nil
	}
	want := adoptedPRKey(original)
	for i := range items {
		if key, ok := resolve.RefKey(items[i].Adopts, items[i].RepoURL); ok && (protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}) == want {
			return &items[i]
		}
	}
	return nil
}

// adoptedPRKey names an adopted original by repository identity and short hash.
func adoptedPRKey(original protocol.CommitKey) protocol.CommitKey {
	return protocol.CommitKey{RepoURL: original.RepoURL, Hash: original.Hash[:min(len(original.Hash), 12)]}
}

// throughAdoptedCopy resolves a fork pull request the workspace has adopted to its copy, which carries the state a writer checks.
func throughAdoptedCopy(ws gitmsg.Workspace, existing *ReviewItem, prRef string) (*ReviewItem, string) {
	if existing.RepoURL == ws.RepoURL {
		return existing, prRef
	}
	if copied := adoptedPRCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
		return copied, protocol.CreateRef(protocol.RefTypeCommit, copied.Hash, copied.RepoURL, copied.Branch)
	}
	return existing, prRef
}

// adoptablePR reports whether a change from the workspace adopts this pull request: a registered fork's, targeting the workspace.
func adoptablePR(ws gitmsg.Workspace, existing *ReviewItem) bool {
	return existing.RepoURL != ws.RepoURL && gitmsg.IsWorkspaceOrFork(ws, existing.RepoURL) && forkPRTargetsWorkspace(ws, *existing)
}

// AdoptPR adopts a registered fork's pull request as a workspace copy without changing it; a pull request adopted before returns its copy.
func AdoptPR(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	existing, err := reviewItemByRef(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", notFoundMessage("pull request", prRef, err))
	}
	if existing.RepoURL == ws.RepoURL {
		return result.Err[PullRequest]("NOT_FOREIGN", "the pull request is already in this repository")
	}
	if copied := adoptedPRCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
		return result.Ok(markPullRequests(ws, []PullRequest{ReviewItemToPullRequest(*copied)})[0])
	}
	if !adoptablePR(ws, existing) {
		return result.Err[PullRequest]("NOT_A_FORK", "only a registered fork's pull request to this repository can be adopted")
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	hash, herr := homeForkPR(ws, prRef, existing, ReviewItemToPullRequest(*existing))
	if herr != nil {
		return result.Err[PullRequest](herr.Code, herr.Message)
	}
	copied, err := GetReviewItem(protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash})
	if err != nil {
		return result.Err[PullRequest]("GET_FAILED", err.Error())
	}
	return result.Ok(markPullRequests(ws, []PullRequest{ReviewItemToPullRequest(*copied)})[0])
}
