// thread.go - Comment reading, thread building and comment tree sorting
package social

import (
	"database/sql"
	"sort"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// commentsQuery joins social_items directly, so idx_social_original drives the plan; the original matches by repository and hash.
var commentsQuery = baseDirectSelect + `
		WHERE s.type = 'comment' AND s.original_repo_url = ? AND s.original_hash = ?
		  AND c.is_edit_commit = 0
		  AND c.is_retracted = 0
		  AND (c.stale_since IS NULL OR c.is_virtual = 1)
		ORDER BY c.effective_timestamp DESC`

// GetComments reads the live comments on an item, on any branch of its reference, sorted into the reply tree under rootRef, each with its marks.
func GetComments(item protocol.CommitKey, rootRef string) ([]Post, error) {
	items, err := cache.QueryLocked(func(db *sql.DB) ([]SocialItem, error) {
		// The empty workspace URL leaves the FollowsYou mark unset, as each comment reader already does.
		rows, err := db.Query(commentsQuery, "", item.RepoURL, item.Hash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		return scanResolvedRows(rows)
	})
	if err != nil {
		return nil, err
	}
	posts := make([]Post, len(items))
	for i, item := range items {
		posts[i] = SocialItemToPost(item)
	}
	if len(posts) > 0 {
		posts = sortThreadTree(rootRef, posts)
	}
	markItems(posts)
	return posts, nil
}

// normalizedKey keys a post ID by repository and hash, so each branch value of a reference names one post (resolve.RefTarget); an ID with no hash is its own key.
func normalizedKey(id string) protocol.CommitKey {
	part, _, _ := strings.Cut(id, "#")
	repo := protocol.NormalizeURL(part)
	if hash := resolve.RefTarget(id, repo); hash != "" {
		return protocol.CommitKey{RepoURL: repo, Hash: hash}
	}
	parsed := protocol.ParseRef(id)
	if parsed.Value == "" {
		return protocol.CommitKey{Hash: id}
	}
	return protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value}
}

// SamePost reports whether two post IDs name one commit, whatever branch each names.
func SamePost(a, b string) bool {
	return normalizedKey(a) == normalizedKey(b)
}

// oneRowPerPost keeps one post per key, the live fetched row over a stale or virtual one.
func oneRowPerPost(posts []Post) []Post {
	index := make(map[protocol.CommitKey]int, len(posts))
	out := make([]Post, 0, len(posts))
	for _, p := range posts {
		key := normalizedKey(p.ID)
		i, seen := index[key]
		if !seen {
			index[key] = len(out)
			out = append(out, p)
			continue
		}
		if (out[i].IsStale || out[i].IsVirtual) && !p.IsStale && !p.IsVirtual {
			out[i] = p
		}
	}
	return out
}

// sortThreadTree organizes posts into a depth-first tree under rootID, oldest first and then by hash at each depth: a comment whose reply-to names no other post of the input, or whose reply-to chain comes back to it, has the root as its parent (resolve.Threads).
func sortThreadTree(rootID string, posts []Post) []Post {
	normalizedRootID := normalizedKey(rootID)
	posts = oneRowPerPost(posts)
	keys := make(map[protocol.CommitKey]bool, len(posts))
	for _, p := range posts {
		keys[normalizedKey(p.ID)] = true
	}
	// The key of a reference is made as the key of a post ID, so a stored hash of more than 12 characters or a repository in another spelling names the same post.
	refKey := func(ref *protocol.ResolvedRef) protocol.CommitKey {
		return normalizedKey(protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ""))
	}
	parentOf := make(map[protocol.CommitKey]protocol.CommitKey, len(posts))
	for _, p := range posts {
		key := normalizedKey(p.ID)
		if key == normalizedRootID {
			continue
		}
		if p.ReplyTo != nil && keys[refKey(p.ReplyTo)] && refKey(p.ReplyTo) != key {
			parentOf[key] = refKey(p.ReplyTo)
		} else if p.Type == PostTypeComment {
			parentOf[key] = normalizedRootID
		} else if p.Original != nil && p.Type != PostTypeRepost {
			parentOf[key] = refKey(p.Original)
		}
	}
	childrenMap := make(map[protocol.CommitKey][]Post)
	for _, p := range posts {
		key := normalizedKey(p.ID)
		parent, ok := parentOf[key]
		if !ok {
			continue
		}
		up := parent
		for steps := 0; up != key && steps < len(posts); steps++ {
			next, ok := parentOf[up]
			if !ok {
				break
			}
			up = next
		}
		if up == key {
			parent = normalizedRootID
		}
		childrenMap[parent] = append(childrenMap[parent], p)
	}
	var walk func(id string, depth int, seen map[protocol.CommitKey]bool) []Post
	walk = func(id string, depth int, seen map[protocol.CommitKey]bool) []Post {
		directChildren := childrenMap[normalizedKey(id)]
		if directChildren == nil {
			return nil
		}
		sort.Slice(directChildren, func(i, j int) bool {
			if !directChildren[i].Timestamp.Equal(directChildren[j].Timestamp) {
				return directChildren[i].Timestamp.Before(directChildren[j].Timestamp)
			}
			return normalizedKey(directChildren[i].ID).Hash < normalizedKey(directChildren[j].ID).Hash
		})
		var result []Post
		for _, child := range directChildren {
			childKey := normalizedKey(child.ID)
			if seen[childKey] {
				continue
			}
			seen[childKey] = true
			child.Depth = depth
			result = append(result, child)
			result = append(result, walk(child.ID, depth+1, seen)...)
		}
		return result
	}
	seen := make(map[protocol.CommitKey]bool)
	return walk(rootID, 1, seen)
}
