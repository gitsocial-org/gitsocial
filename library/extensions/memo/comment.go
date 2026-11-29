// comment.go - Memo comment integration with social extension
package memo

import (
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// GetMemoComments retrieves all social comments on a memo.
func GetMemoComments(ws gitmsg.Workspace, memoRef string) Result[[]social.Post] {
	workspaceURL := ws.RepoURL
	item, err := GetMemoItemByRef(memoRef, workspaceURL)
	if err != nil {
		return result.Err[[]social.Post]("NOT_FOUND", notFoundMessage("memo not found: "+memoRef, err))
	}
	itemID := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	posts, err := social.GetComments(rowKeyOf(*item).CommitKey, itemID)
	if err != nil {
		return result.Err[[]social.Post]("QUERY_FAILED", err.Error())
	}
	return result.Ok(posts)
}
