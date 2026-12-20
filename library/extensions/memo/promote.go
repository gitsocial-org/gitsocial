// promote.go - Memo cross-tier promotion (copy semantics)
package memo

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// promoteRank returns the durability rank used for promotion direction:
// session(0) → personal(1) → project(2). Other tiers can't participate in
// promotion (sources of inherited/external are read-only; targets must be
// a writable local tier).
func promoteRank(t Tier) int {
	switch t {
	case TierSession:
		return 0
	case TierPersonal:
		return 1
	case TierProject:
		return 2
	}
	return -1
}

// PromoteMemo copies a memo to the target tier as a fresh commit. The source
// stays put — there is no edit chain or back-reference. The same memo can
// therefore appear at multiple tiers; this is intentional so that `memo list`
// reflects where each version lives.
func PromoteMemo(ws gitmsg.Workspace, memoRef string, target Tier) Result[Memo] {
	if target != TierPersonal && target != TierProject {
		return result.Err[Memo](result.InvalidArgument, "promote target must be personal or project")
	}
	inheritedURLs := ListInherits(ws)
	existing, err := memoItemByRef(ws, memoRef, inheritedURLs, true)
	if err != nil {
		return result.Err[Memo]("NOT_FOUND", notFoundMessage("memo not found", err))
	}
	sourceTier := TierForRepoURL(ws, existing.RepoURL, inheritedURLs)
	srcRank := promoteRank(sourceTier)
	if srcRank < 0 {
		return result.Err[Memo]("READONLY_TIER", string(sourceTier)+"-tier memos cannot be promoted")
	}
	if srcRank >= promoteRank(target) {
		return result.Err[Memo](result.InvalidArgument, "promotion must move to a more durable tier")
	}
	memo := MemoItemToMemo(ws, *existing, inheritedURLs)
	content, cerr := buildMemoContent(memo.Subject, memo.Body, CreateMemoOptions{
		Tier:   target,
		Labels: memo.Labels,
		Origin: existing.Origin,
	}, "")
	if cerr != nil {
		return result.Err[Memo](result.InvalidArgument, cerr.Error())
	}
	repoDir, repoURL, branch, terr := ResolveTierTarget(ws, target)
	if terr != nil {
		return result.Err[Memo]("TIER_INIT_FAILED", terr.Error())
	}
	signing := tierSigning(ws, target)
	hash, err := git.CreateCommitOnBranch(repoDir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Memo]("COMMIT_FAILED", err.Error())
	}
	if err := cacheMemoFromCommit(repoDir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, target, signing); err != nil {
		return result.Err[Memo]("CACHE_FAILED", err.Error())
	}
	item, err := GetMemoItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Memo]("GET_FAILED", err.Error())
	}
	return result.Ok(MemoItemToMemo(ws, *item, inheritedURLs))
}
