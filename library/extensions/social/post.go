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
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits and the workspace lists.
func SyncWorkspaceBatch(ws gitmsg.Workspace, commits []git.Commit, repoURL, defaultBranch string) {
	processWorkspaceBatch(commits, repoURL, defaultBranch)
	syncListsToCache(ws)
}

// processWorkspaceBatch ingests pre-fetched workspace commits as social items.
func processWorkspaceBatch(commits []git.Commit, repoURL, defaultBranch string) {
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

// syncListsToCache persists all workspace lists to the cache database.
func syncListsToCache(ws gitmsg.Workspace) {
	result := GetLists(ws)
	if !result.Success {
		return
	}
	for _, list := range result.Data {
		syncListToCache(ws, list)
	}
}

// buildSocialItem constructs a SocialItem from a parsed commit and message.
func buildSocialItem(gc git.Commit, msg *protocol.Message, repoURL, branch string) SocialItem {
	original := parseSocialRefField(msg.Header.Fields["original"], repoURL, branch)
	replyTo := parseSocialRefField(msg.Header.Fields["reply-to"], repoURL, branch)
	return SocialItem{
		RepoURL:         repoURL,
		Hash:            gc.Hash,
		Branch:          branch,
		Type:            string(getPostType(msg)),
		OriginalRepoURL: cache.ToNullString(original.RepoURL),
		OriginalHash:    original.Hash,
		OriginalBranch:  original.Branch,
		ReplyToRepoURL:  replyTo.RepoURL,
		ReplyToHash:     replyTo.Hash,
		ReplyToBranch:   replyTo.Branch,
	}
}

// upgradeVirtualItem drops the virtual rows of a fetched commit under other branches; InsertCommits has taken over the row under its own branch.
func upgradeVirtualItem(gc git.Commit, repoURL, branch string) {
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
	workdir := ws.Dir
	if opts == nil {
		opts = &GetPostsOptions{}
	}

	var result Result[[]Post]
	switch {
	case scope == "timeline":
		result = getTimelinePosts(gitmsg.ReadWorkspace(workdir), opts)
	case strings.HasPrefix(scope, "repository:"):
		repoURL, branch, _ := strings.Cut(strings.TrimPrefix(scope, "repository:"), "@")
		if repoURL == "my" || repoURL == "workspace" {
			result = getWorkspacePosts(gitmsg.ReadWorkspace(workdir), branch, opts)
		} else {
			result = getRepositoryPosts(gitmsg.ReadWorkspace(workdir), repoURL, branch, opts)
		}
	case strings.HasPrefix(scope, "list:"):
		listID := strings.TrimPrefix(scope, "list:")
		result = getListPosts(gitmsg.ReadWorkspace(workdir), listID, opts)
	case strings.HasPrefix(scope, "post:"):
		postID := strings.TrimPrefix(scope, "post:")
		result = getSinglePost(gitmsg.ReadWorkspace(workdir), postID)
	case strings.HasPrefix(scope, "thread:"):
		postID := strings.TrimPrefix(scope, "thread:")
		result = getThreadPosts(gitmsg.ReadWorkspace(workdir), postID)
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
	Cursor       string // RFC3339 timestamp for keyset pagination (items older than this)
	GitRoot      string // pre-computed git root to avoid subprocess on hot path
	SkipUnpushed bool   // skip unpushed decoration for fast initial load
}

// CreatePostOptions configures post creation.
type CreatePostOptions struct {
	Origin *protocol.Origin
	Labels []string
}

// CreatePost creates a new post as a git commit in the workspace.
func CreatePost(ws gitmsg.Workspace, content string, opts *CreatePostOptions) Result[Post] {
	workdir := ws.Dir
	if strings.TrimSpace(content) == "" {
		return failure[Post]("EMPTY_CONTENT", "post content is empty")
	}

	branch := gitmsg.GetExtBranch(workdir, "social")
	repoURL := gitmsg.ResolveRepoURL(workdir)

	var labelStr string
	if opts != nil {
		labelStr = joinSocialLabels(opts.Labels)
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
		message = protocol.FormatMessage(content, header, nil)
	}

	hash, author, isUnpushed, err := commitSocialMessage(ws, branch, message)
	if err != nil {
		return failureWithDetails[Post]("COMMIT_ERROR", "create commit", err)
	}

	now := time.Now()
	recordSocialCommit(SocialItem{
		RepoURL: repoURL,
		Hash:    hash,
		Branch:  branch,
		Type:    "post",
	}, message, author, now)

	return success(Post{
		ID:              protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
		Repository:      repoURL,
		Branch:          branch,
		Author:          author,
		Timestamp:       now,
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

// commitSocialMessage commits a message on the social branch and reads back its author and push state.
func commitSocialMessage(ws gitmsg.Workspace, branch, message string) (string, resolve.Author, bool, error) {
	workdir := ws.Dir
	hash, err := git.CreateCommitOnBranch(workdir, branch, message)
	if err != nil {
		return "", resolve.Author{}, false, fmt.Errorf("create commit on %s: %w", branch, err)
	}
	commit, err := git.GetCommit(workdir, hash)
	if err != nil {
		return "", resolve.Author{}, false, fmt.Errorf("read commit %s: %w", hash, err)
	}
	var author resolve.Author
	if commit != nil {
		author = resolve.Author{Name: commit.Author, Email: commit.Email}
	}
	unpushed, _ := git.GetUnpushedCommits(workdir, branch)
	_, isUnpushed := unpushed[hash[:12]]
	return hash, author, isUnpushed, nil
}

// recordSocialCommit caches a written commit and its social item.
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
	if err := InsertSocialItem(item); err != nil {
		log.Warn("insert social item failed", "hash", item.Hash, "error", err)
	}
}

// getTimelinePosts retrieves posts from all subscribed lists and workspace.
func getTimelinePosts(ws gitmsg.Workspace, opts *GetPostsOptions) Result[[]Post] {
	workdir := ws.Dir
	workspaceURL := ws.RepoURL
	gitRoot := opts.GitRoot
	if gitRoot == "" {
		var err error
		gitRoot, err = git.GetRootDir(workdir)
		if err != nil || gitRoot == "" {
			gitRoot = workdir
		}
	}

	// Every unpushed commit, so a cross-extension or feature-branch item gets the badge.
	var unpushed map[string]struct{}
	if !opts.SkipUnpushed {
		unpushed, _ = git.GetAllUnpushedCommits(workdir)
	}

	listIDs, _ := cache.GetListIDs(gitRoot)
	items, err := getTimeline(gitmsg.ReadWorkspace(workdir), listIDs, workspaceURL, opts.Limit, opts.Cursor)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read timeline", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := timelinePost(item)
		if item.RepoURL == workspaceURL {
			post.Display.IsWorkspacePost = true
			_, post.Display.IsUnpushed = unpushed[item.Hash]
		}
		posts = append(posts, post)
	}

	return success(posts)
}

// CountTimeline returns the total number of timeline posts for the workspace.
func CountTimeline(ws gitmsg.Workspace, gitRoot string) int {
	workdir := ws.Dir
	if gitRoot == "" {
		var err error
		gitRoot, err = git.GetRootDir(workdir)
		if err != nil || gitRoot == "" {
			gitRoot = workdir
		}
	}
	listIDs, _ := cache.GetListIDs(gitRoot)
	count, _ := getTimelineCount(gitmsg.ReadWorkspace(workdir), listIDs)
	return count
}

// CountRepository returns the total number of posts for a repository scope; an empty branch counts every branch.
func CountRepository(ws gitmsg.Workspace, repoURL, branch string, isWorkspace bool) int {
	workdir := ws.Dir
	if isWorkspace {
		repoURL = gitmsg.ResolveRepoURL(workdir)
	}
	count, _ := getAllItemsCount(socialQuery{RepoURL: repoURL, Branch: branch})
	return count
}

// CountListPosts returns the total number of posts in a list.
func CountListPosts(listID string) int {
	count, _ := getTimelineCount(gitmsg.Workspace{}, []string{listID})
	return count
}

// getWorkspacePosts retrieves posts from the workspace repository; an empty branch reads every branch.
func getWorkspacePosts(ws gitmsg.Workspace, branch string, opts *GetPostsOptions) Result[[]Post] {
	workdir := ws.Dir
	workspaceURL := ws.RepoURL
	unpushed, _ := git.GetAllUnpushedCommits(workdir)

	items, err := getSocialItems(socialQuery{
		RepoURL:          workspaceURL,
		Branch:           branch,
		Limit:            opts.Limit,
		Cursor:           opts.Cursor,
		Since:            opts.Since,
		Until:            opts.Until,
		ForFollowerCheck: workspaceURL,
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
func getRepositoryPosts(ws gitmsg.Workspace, repoURL, branch string, opts *GetPostsOptions) Result[[]Post] {
	workspaceURL := ws.RepoURL
	items, err := getSocialItems(socialQuery{
		RepoURL:          repoURL,
		Branch:           branch,
		Limit:            opts.Limit,
		Cursor:           opts.Cursor,
		Since:            opts.Since,
		Until:            opts.Until,
		ForFollowerCheck: workspaceURL,
	})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := SocialItemToPost(item)
		if item.RepoURL == workspaceURL {
			post.Display.IsWorkspacePost = true
		}
		posts = append(posts, post)
	}

	return success(posts)
}

// getListPosts retrieves posts from repositories in a specific list.
func getListPosts(ws gitmsg.Workspace, listID string, opts *GetPostsOptions) Result[[]Post] {
	workspaceURL := ws.RepoURL
	limit := 0
	cursor := ""
	if opts != nil {
		limit = opts.Limit
		cursor = opts.Cursor
	}
	// The empty workspace leaves workspace posts out of a list scope; the follower mark still reads against it.
	items, err := getTimeline(gitmsg.Workspace{}, []string{listID}, workspaceURL, limit, cursor)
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
	workspaceURL := ws.RepoURL
	postID = cache.ResolveRefToCanonical(postID)
	item, err := GetSocialItemByRef(ws, postID)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read post", err)
	}

	if item == nil {
		return success([]Post{})
	}
	post := SocialItemToPost(*item)
	if item.RepoURL == workspaceURL {
		post.Display.IsWorkspacePost = true
	}
	return success([]Post{post})
}

// isInFamily reports whether url is the workspace or one of its registered forks.
func isInFamily(ws gitmsg.Workspace, url string, forks []string) bool {
	workspaceURL := ws.RepoURL
	if url == workspaceURL {
		return true
	}
	for _, f := range forks {
		if url == f {
			return true
		}
	}
	return false
}

// getThreadPosts retrieves a post, its ancestors and all its replies as a thread.
func getThreadPosts(ws gitmsg.Workspace, postID string) Result[[]Post] {
	workdir := ws.Dir
	workspaceURL := ws.RepoURL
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
	unpushed, _ := git.GetAllUnpushedCommits(workdir)

	// A thread on the workspace or one of its forks is one conversation; a followed repo's is not.
	forks := gitmsg.GetForks(workdir)
	var forkURLs []string
	if isInFamily(ws, parsed.Repository, forks) {
		forkURLs = append([]string{workspaceURL}, forks...)
	}
	items, err := getThread(gitmsg.Workspace{RepoURL: workspaceURL, Forks: forkURLs}, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read thread", err)
	}

	// A failed ancestor read drops the thread context, not the thread.
	parentItems, _ := getParentChain(ws, protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value})

	posts := make([]Post, 0, len(items))
	var rootPost Post
	for _, item := range items {
		p := SocialItemToPost(item)
		if item.RepoURL == workspaceURL {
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
			if item.RepoURL == workspaceURL {
				rootPost.Display.IsWorkspacePost = true
				_, rootPost.Display.IsUnpushed = unpushed[item.Hash]
			}
		}
	}

	sorted := sortThreadTree(rootID, posts)

	result := make([]Post, 0, len(parentItems)+len(sorted)+1)
	for _, item := range parentItems {
		p := SocialItemToPost(item)
		if item.RepoURL == workspaceURL {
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
	groups := make(map[string]map[string][]int)
	hashes := make([]string, len(posts))
	for i := range posts {
		commit, email := key(&posts[i])
		if commit.RepoURL == "" || commit.Hash == "" || email == "" {
			continue
		}
		email = identity.NormalizeEmail(email)
		if email == "" {
			continue
		}
		byEmail := groups[commit.RepoURL]
		if byEmail == nil {
			byEmail = make(map[string][]int)
			groups[commit.RepoURL] = byEmail
		}
		byEmail[email] = append(byEmail[email], i)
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
