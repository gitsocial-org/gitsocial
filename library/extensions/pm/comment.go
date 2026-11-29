// comment.go - PM item comment integration with social extension
package pm

import (
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// CommentOnItem creates a comment on a PM item (issue, milestone, sprint) using the social extension.
func CommentOnItem(ws gitmsg.Workspace, itemRef, content string) Result[social.Post] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	item, err := GetPMItemByRef(itemRef, repoURL)
	if err != nil {
		return result.Err[social.Post]("NOT_FOUND", notFoundMessage("item", itemRef, err))
	}

	itemID := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	socialResult := social.CreateComment(ws, itemID, content, nil)
	if !socialResult.Success {
		return result.ErrFrom[social.Post](socialResult.Error)
	}

	return result.Ok(socialResult.Data)
}

// GetItemComments retrieves all comments on a PM item (issue, milestone, sprint).
func GetItemComments(ws gitmsg.Workspace, itemRef string) Result[[]social.Post] {
	workspaceURL := ws.RepoURL
	item, err := GetPMItemByRef(itemRef, workspaceURL)
	if err != nil {
		return result.Err[[]social.Post]("NOT_FOUND", notFoundMessage("item", itemRef, err))
	}

	itemID := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	posts, err := social.GetComments(rowKeyOf(*item).CommitKey, itemID)
	if err != nil {
		return result.Err[[]social.Post]("QUERY_FAILED", err.Error())
	}
	return result.Ok(posts)
}
