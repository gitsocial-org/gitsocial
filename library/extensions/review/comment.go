// comment.go - PR comment integration with social extension
package review

import (
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// GetCommentsByKey reads a review item's comments on any branch, from its known composite key.
func GetCommentsByKey(item protocol.CommitKey, rootRef string) Result[[]social.Post] {
	posts, err := social.GetComments(item, rootRef)
	if err != nil {
		return result.Err[[]social.Post]("QUERY_FAILED", err.Error())
	}
	return result.Ok(posts)
}
