// post.go - Post creation, editing, retraction, and comments
package social

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits and the workspace lists.
func SyncWorkspaceBatch(ws gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, defaultBranch string) {
	processWorkspaceBatch(commits, repoURL, defaultBranch)
	if result := GetLists(ws); result.Success {
		syncListsToCache(ws, result.Data)
	}
}

// processWorkspaceBatch ingests pre-fetched workspace commits as social items.
func processWorkspaceBatch(commits []git.Commit, repoURL protocol.RepoID, defaultBranch string) {
	var socialItems []SocialItem
	var virtualItems []SocialItem
	for _, gc := range commits {
		branch := fetch.CleanRefname(gc.Refname)
		if branch == "" {
			branch = defaultBranch
		}
		msg := protocol.ParseMessage(gc.Message)
		if msg != nil && msg.Header.Ext == "social" {
			socialItems = append(socialItems, buildSocialItem(gc, msg, repoURL, branch))
			for _, ref := range msg.References {
				if vi := createVirtualSocialItem(ref, repoURL, branch); vi != nil {
					virtualItems = append(virtualItems, *vi)
				}
			}
		} else {
			upgradeVirtualItem(gc, repoURL, branch)
		}
	}
	if err := insertSocialItems(socialItems); err != nil {
		log.Warn("batch insert social items failed", "error", err)
	}
	for _, vi := range virtualItems {
		if err := InsertSocialItem(vi); err != nil {
			log.Debug("insert virtual social item failed", "hash", vi.Hash, "error", err)
		}
	}
}

// buildSocialItem constructs a SocialItem from a parsed commit and message.
func buildSocialItem(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) SocialItem {
	original := parseSocialRefField(msg.Header.Fields["original"], repoURL, branch)
	replyTo := parseSocialRefField(msg.Header.Fields["reply-to"], repoURL, branch)
	return SocialItem{
		RepoURL:         repoURL,
		Hash:            gc.Hash,
		Branch:          branch,
		Type:            string(getPostType(msg)),
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: original.RepoURL, Valid: original.RepoURL != ""},
		OriginalHash:    original.Hash,
		OriginalBranch:  original.Branch,
		ReplyToRepoURL:  replyTo.RepoURL,
		ReplyToHash:     replyTo.Hash,
		ReplyToBranch:   replyTo.Branch,
	}
}

// upgradeVirtualItem drops the virtual rows of a fetched commit under other branches; InsertCommits has taken over the row under its own branch.
func upgradeVirtualItem(gc git.Commit, repoURL protocol.RepoID, branch string) {
	if err := cache.ExecLocked(func(db *sql.DB) error {
		return dropOtherVirtualRows(db, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: gc.Hash}, Branch: branch})
	}); err != nil {
		log.Debug("upgrade virtual item failed", "hash", gc.Hash, "error", err)
	}
}

// dropOtherVirtualRows deletes the virtual rows of a hash under other branches, with their social items, once a fetched row of it is under branch.
func dropOtherVirtualRows(db *sql.DB, row cache.RowKey) error {
	// One seek on idx_core_commits_virtual; a hash with no other virtual row stops here.
	var other bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM core_commits WHERE is_virtual = 1 AND repo_url = ? AND hash = ? AND branch != ?)`,
		row.RepoURL, row.Hash, row.Branch).Scan(&other); err != nil || !other {
		return err
	}
	others := `SELECT repo_url, hash, branch FROM core_commits WHERE is_virtual = 1 AND repo_url = ? AND hash = ? AND branch != ?
		AND EXISTS (SELECT 1 FROM core_commits WHERE repo_url = ? AND hash = ? AND branch = ? AND is_virtual = 0)`
	args := []interface{}{row.RepoURL, row.Hash, row.Branch, row.RepoURL, row.Hash, row.Branch}
	if _, err := db.Exec(`DELETE FROM social_items WHERE (repo_url, hash, branch) IN (`+others+`)`, args...); err != nil {
		return fmt.Errorf("drop virtual social items: %w", err)
	}
	if _, err := db.Exec(`DELETE FROM core_commits WHERE (repo_url, hash, branch) IN (`+others+`)`, args...); err != nil {
		return fmt.Errorf("drop virtual commits: %w", err)
	}
	return nil
}

// GetPosts retrieves posts based on scope (timeline, repository, list, etc.).
func GetPosts(ws gitmsg.Workspace, scope string, opts *GetPostsOptions) Result[[]Post] {
	if opts == nil {
		opts = &GetPostsOptions{}
	}

	var result Result[[]Post]
	switch {
	case scope == "timeline":
		result = getTimelinePosts(ws, opts)
	case strings.HasPrefix(scope, "repository:"):
		typed, branch, _ := strings.Cut(strings.TrimPrefix(scope, "repository:"), "@")
		if typed == "my" || typed == "workspace" {
			result = getWorkspacePosts(ws, branch, opts)
		} else {
			result = getRepositoryPosts(ws, protocol.NormalizeURL(typed), branch, opts)
		}
	case strings.HasPrefix(scope, "list:"):
		listID := strings.TrimPrefix(scope, "list:")
		result = getListPosts(ws, listID, opts)
	case strings.HasPrefix(scope, "post:"):
		postID := strings.TrimPrefix(scope, "post:")
		result = getSinglePost(ws, postID)
	case strings.HasPrefix(scope, "thread:"):
		postID := strings.TrimPrefix(scope, "thread:")
		result = getThreadPosts(ws, postID)
	default:
		return failure[[]Post]("INVALID_SCOPE", "unknown scope: "+scope)
	}
	if result.Success {
		annotateVerified(result.Data)
	}
	return result
}

type GetPostsOptions struct {
	Types        []PostType
	Since        *time.Time
	Until        *time.Time
	Limit        int
	Cursor       string // cache.PageCursor of the last post of the page before (keyset pagination)
	SkipUnpushed bool   // skip unpushed decoration for fast initial load
}

// CreatePostOptions configures post creation.
type CreatePostOptions struct {
	Origin *protocol.Origin
	Labels []string
}

// CreatePost creates a new post as a git commit in the workspace.
func CreatePost(ws gitmsg.Workspace, content string, opts *CreatePostOptions) Result[Post] {
	if strings.TrimSpace(content) == "" {
		return failure[Post]("EMPTY_CONTENT", "post content is empty")
	}

	branch, err := WriteBranch(ws)
	if err != nil {
		return failure[Post]("CONFIG_ERROR", err.Error())
	}
	repoURL := ws.RepoURL

	var labelStr string
	if opts != nil {
		labelStr = joinSocialLabels(opts.Labels)
	}

	if err := protocol.CheckText(content); err != nil {
		return failure[Post]("INVALID_ARGUMENT", err.Error())
	}
	message := content
	if (opts != nil && opts.Origin != nil) || labelStr != "" {
		fields := map[string]string{"type": "post"}
		if opts != nil {
			protocol.ApplyOrigin(fields, opts.Origin)
		}
		if labelStr != "" {
			fields["labels"] = labelStr
		}
		header := protocol.Header{Ext: "social", V: "0.1.0", Fields: fields, FieldOrder: socialFieldOrder}
		formatted, err := protocol.FormatMessage(content, header, nil)
		if err != nil {
			return failure[Post]("INVALID_ARGUMENT", err.Error())
		}
		message = formatted
	}

	hash, stored, author, authorTime, isUnpushed, err := commitSocialMessage(ws, branch, message, time.Time{})
	if err != nil {
		return failureWithDetails[Post]("COMMIT_ERROR", "create commit", err)
	}

	recordSocialCommit(SocialItem{
		RepoURL: repoURL,
		Hash:    hash,
		Branch:  branch,
		Type:    "post",
	}, stored, author, authorTime)

	return success(Post{
		ID:              protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
		Repository:      repoURL,
		Branch:          branch,
		Author:          author,
		Timestamp:       authorTime,
		Content:         content,
		Type:            PostTypePost,
		CleanContent:    content,
		IsWorkspacePost: true,
		Display: Display{
			CommitHash:      hash,
			IsWorkspacePost: true,
			IsUnpushed:      isUnpushed,
		},
	})
}

// WriteBranch returns the social branch of the workspace for a write, or the error of a social config that cannot be read, so no write goes to the default branch of a damaged config.
func WriteBranch(ws gitmsg.Workspace) (string, error) {
	if _, err := gitmsg.ReadExtConfig(ws.Dir, "social"); err != nil && ws.Repository {
		return "", err
	}
	return gitmsg.GetExtBranch(ws.Dir, "social"), nil
}

// commitSocialMessage commits a message on the social branch at the author time at (zero is the time of the commit) and reads back the message as git gives it, its author, its author time and its push state.
func commitSocialMessage(ws gitmsg.Workspace, branch, message string, at time.Time) (string, string, resolve.Author, time.Time, bool, error) {
	hash, err := git.CreateCommitOnBranchAt(ws.Dir, branch, message, at)
	if err != nil {
		return "", "", resolve.Author{}, time.Time{}, false, fmt.Errorf("create commit on %s: %w", branch, err)
	}
	commit, err := git.GetCommit(ws.Dir, hash)
	if err != nil {
		return "", "", resolve.Author{}, time.Time{}, false, fmt.Errorf("read commit %s: %w", hash, err)
	}
	var author resolve.Author
	var authorTime time.Time
	if commit != nil {
		message, author, authorTime = commit.Message, resolve.Author{Name: commit.Author, Email: commit.Email}, commit.Timestamp
	}
	unpushed, _ := git.GetUnpushedCommits(ws.Dir, branch)
	_, isUnpushed := unpushed[hash[:12]]
	return hash, message, author, authorTime, isUnpushed, nil
}

// recordSocialCommit caches a written commit, its mentions and its social item.
func recordSocialCommit(item SocialItem, message string, author resolve.Author, timestamp time.Time) {
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        item.Hash,
		RepoURL:     item.RepoURL,
		Branch:      item.Branch,
		AuthorName:  author.Name,
		AuthorEmail: author.Email,
		Message:     message,
		Timestamp:   timestamp,
	}}); err != nil {
		log.Warn("insert commit failed", "hash", item.Hash, "error", err)
	}
	notifications.MentionProcessor()(git.Commit{Hash: item.Hash, Message: message}, protocol.ParseMessage(message), item.RepoURL, item.Branch)
	if err := InsertSocialItem(item); err != nil {
		log.Warn("insert social item failed", "hash", item.Hash, "error", err)
	}
}

// getTimelinePosts retrieves posts from all subscribed lists and workspace.
func getTimelinePosts(ws gitmsg.Workspace, opts *GetPostsOptions) Result[[]Post] {
	// Every unpushed commit, so a cross-extension or feature-branch item gets the badge.
	var unpushed map[string]struct{}
	if !opts.SkipUnpushed {
		unpushed, _ = git.GetAllUnpushedCommits(ws.Dir)
	}

	listIDs, _ := cache.GetListIDs(ws.CommonDir)
	items, err := getTimeline(ws, listIDs, ws.RepoURL, opts.Limit, opts.Cursor)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read timeline", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := timelinePost(item)
		if item.RepoURL == ws.RepoURL {
			post.Display.IsWorkspacePost = true
			_, post.Display.IsUnpushed = unpushed[item.Hash]
		}
		posts = append(posts, post)
	}

	return success(posts)
}

// CountTimeline returns the total number of timeline posts for the workspace.
func CountTimeline(ws gitmsg.Workspace) int {
	listIDs, _ := cache.GetListIDs(ws.CommonDir)
	count, _ := getTimelineCount(ws, listIDs)
	return count
}

// CountRepository returns the total number of posts for a repository scope; an empty branch counts every branch.
func CountRepository(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string, isWorkspace bool) int {
	if isWorkspace {
		repoURL = ws.RepoURL
	}
	count, _ := getAllItemsCount(socialQuery{RepoURL: repoURL, Branch: branch})
	return count
}

// CountListPosts returns the total number of posts in a list of the workspace.
func CountListPosts(ws gitmsg.Workspace, listID string) int {
	count, _ := countTimeline(listTimelineWheres(ws, []string{listID}, ""))
	return count
}

// getWorkspacePosts retrieves posts from the workspace repository; an empty branch reads every branch.
func getWorkspacePosts(ws gitmsg.Workspace, branch string, opts *GetPostsOptions) Result[[]Post] {
	unpushed, _ := git.GetAllUnpushedCommits(ws.Dir)

	items, err := getSocialItems(socialQuery{
		RepoURL:          ws.RepoURL,
		Branch:           branch,
		Limit:            opts.Limit,
		Cursor:           opts.Cursor,
		Since:            opts.Since,
		Until:            opts.Until,
		ForFollowerCheck: string(ws.RepoURL),
	})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := SocialItemToPost(item)
		_, post.Display.IsUnpushed = unpushed[item.Hash]
		post.Display.IsWorkspacePost = true
		posts = append(posts, post)
	}

	return success(posts)
}

// getRepositoryPosts retrieves posts from a specific external repository.
func getRepositoryPosts(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string, opts *GetPostsOptions) Result[[]Post] {
	items, err := getSocialItems(socialQuery{
		RepoURL:          repoURL,
		Branch:           branch,
		Limit:            opts.Limit,
		Cursor:           opts.Cursor,
		Since:            opts.Since,
		Until:            opts.Until,
		ForFollowerCheck: string(ws.RepoURL),
	})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := SocialItemToPost(item)
		if item.RepoURL == ws.RepoURL {
			post.Display.IsWorkspacePost = true
		}
		posts = append(posts, post)
	}

	return success(posts)
}

// getListPosts retrieves posts from repositories in a specific list of the workspace.
func getListPosts(ws gitmsg.Workspace, listID string, opts *GetPostsOptions) Result[[]Post] {
	limit := 0
	cursor := ""
	if opts != nil {
		limit = opts.Limit
		cursor = opts.Cursor
	}
	// A list scope reads the lists alone; the follower mark still reads against the workspace.
	wheres, whereArgs := listTimelineWheres(ws, []string{listID}, cursor)
	items, err := queryTimeline(wheres, whereArgs, ws.RepoURL, limit)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		posts = append(posts, timelinePost(item))
	}

	return success(posts)
}

// getSinglePost retrieves a single post by its ID.
func getSinglePost(ws gitmsg.Workspace, postID string) Result[[]Post] {
	postID = cache.ResolveRefToCanonical(postID)
	item, err := GetSocialItemByRef(ws, postID)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read post", err)
	}

	if item == nil {
		return success([]Post{})
	}
	post := SocialItemToPost(*item)
	if item.RepoURL == ws.RepoURL {
		post.Display.IsWorkspacePost = true
	}
	return success([]Post{post})
}

// getThreadPosts retrieves a post, its ancestors and all its replies as a thread.
func getThreadPosts(ws gitmsg.Workspace, postID string) Result[[]Post] {
	canonicalPostID := cache.ResolveRefToCanonical(postID)
	parsed := protocol.ParseRef(canonicalPostID)
	if parsed.Value == "" {
		return failure[[]Post]("INVALID_REF", "invalid post ID: "+postID)
	}

	// The root is the live row of the hash, whatever branch the ref names.
	branch := parsed.Branch
	if root, err := cache.GetCommit(protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value}); err == nil {
		branch = root.Branch
	}
	rootID := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, branch)

	// Every unpushed commit, so a cross-extension item in the thread gets the badge.
	unpushed, _ := git.GetAllUnpushedCommits(ws.Dir)

	items, err := getThread(ws, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read thread", err)
	}

	// A failed ancestor read drops the thread context, not the thread.
	parentItems, _ := getParentChain(ws, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})

	posts := make([]Post, 0, len(items))
	var rootPost Post
	for _, item := range items {
		p := SocialItemToPost(item)
		if item.RepoURL == ws.RepoURL {
			p.Display.IsWorkspacePost = true
			_, p.Display.IsUnpushed = unpushed[item.Hash]
		}
		if item.RepoURL == parsed.Repository && item.Hash == parsed.Value {
			p.Depth = 0
			rootPost = p
		}
		posts = append(posts, p)
	}

	// The view LEFT JOINs social_items, so a root with no social item still reads.
	if rootPost.ID == "" {
		item, err := GetSocialItem(ws, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})
		if err == nil && item != nil {
			rootPost = SocialItemToPost(*item)
			rootPost.Depth = 0
			if item.RepoURL == ws.RepoURL {
				rootPost.Display.IsWorkspacePost = true
				_, rootPost.Display.IsUnpushed = unpushed[item.Hash]
			}
		}
	}

	sorted := sortThreadTree(rootID, posts)

	result := make([]Post, 0, len(parentItems)+len(sorted)+1)
	for _, item := range parentItems {
		p := SocialItemToPost(item)
		if item.RepoURL == ws.RepoURL {
			p.Display.IsWorkspacePost = true
			_, p.Display.IsUnpushed = unpushed[item.Hash]
		}
		result = append(result, p)
	}
	if rootPost.ID != "" {
		result = append(result, rootPost)
	}
	result = append(result, sorted...)

	return success(result)
}

// annotateVerified stamps Display.IsVerified and IsEditorVerified in two batched passes.
func annotateVerified(posts []Post) {
	canonVerified := batchVerify(posts, func(p *Post) (protocol.CommitKey, string) {
		if p.Repository == "" || p.Author.Email == "" || p.Display.CommitHash == "" {
			return protocol.CommitKey{}, ""
		}
		return protocol.CommitKey{RepoURL: p.Repository, Hash: p.Display.CommitHash}, p.Author.Email
	})
	editVerified := batchVerify(posts, func(p *Post) (protocol.CommitKey, string) {
		if p.EditHash == "" || p.EditRepoURL == "" {
			return protocol.CommitKey{}, ""
		}
		email := p.EditorEmail
		if email == "" {
			email = p.Author.Email
		}
		return protocol.CommitKey{RepoURL: p.EditRepoURL, Hash: p.EditHash}, email
	})
	for i := range posts {
		if posts[i].EditHash == "" {
			posts[i].Display.IsVerified = canonVerified[i]
			continue
		}
		if posts[i].EditorEmail == "" {
			posts[i].Display.IsVerified = canonVerified[i] && editVerified[i]
			continue
		}
		posts[i].Display.IsVerified = canonVerified[i]
		posts[i].Display.IsEditorVerified = editVerified[i]
	}
}

// batchVerify runs one IsVerifiedCommitBatch per repository and email group that key names.
func batchVerify(posts []Post, key func(*Post) (protocol.CommitKey, string)) []bool {
	groups := make(map[protocol.RepoID]map[string][]int)
	hashes := make([]string, len(posts))
	for i := range posts {
		commit, email := key(&posts[i])
		if commit.RepoURL == "" || commit.Hash == "" || email == "" {
			continue
		}
		person := identity.NormalizeEmail(email)
		if person == "" {
			continue
		}
		byEmail := groups[commit.RepoURL]
		if byEmail == nil {
			byEmail = make(map[string][]int)
			groups[commit.RepoURL] = byEmail
		}
		byEmail[person] = append(byEmail[person], i)
		hashes[i] = commit.Hash
	}
	out := make([]bool, len(posts))
	for repo, byEmail := range groups {
		for email, indices := range byEmail {
			groupHashes := make([]string, 0, len(indices))
			for _, i := range indices {
				groupHashes = append(groupHashes, hashes[i])
			}
			res := identity.IsVerifiedCommitBatch(repo, groupHashes, email)
			for _, i := range indices {
				if res[hashes[i]] {
					out[i] = true
				}
			}
		}
	}
	return out
}
