// post.go - Post creation, editing, retraction, and comments
package social

import (
	"database/sql"
	"errors"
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
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// SyncWorkspaceBatch ingests pre-fetched workspace commits; the lists reach the cache by SyncWorkspaceLists.
func SyncWorkspaceBatch(_ gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, defaultBranch string) {
	processWorkspaceBatch(commits, repoURL, defaultBranch)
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

// GetPostsOptions are the page options of a reader of the posts.
type GetPostsOptions struct {
	Limit        int
	Cursor       string // cache.PageCursor of the last post of the page before (keyset pagination)
	SkipUnpushed bool   // skip unpushed decoration for fast initial load
}

// pageOptions returns the options of a reader, with no limit and no cursor for nil.
func pageOptions(opts *GetPostsOptions) GetPostsOptions {
	if opts == nil {
		return GetPostsOptions{}
	}
	return *opts
}

// CreatePostOptions configures post creation.
type CreatePostOptions struct {
	Origin *protocol.Origin
	Labels []string
}

// CreatePost creates a new post as a git commit in the workspace.
func CreatePost(ws gitmsg.Workspace, content string, opts *CreatePostOptions) Result[Post] {
	if err := emptyContentError("post", content); err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}

	branch, err := WriteBranch(ws)
	if err != nil {
		return failure[Post]("CONFIG_ERROR", err.Error())
	}
	repoURL := ws.RepoURL

	var postOpts CreatePostOptions
	if opts != nil {
		postOpts = *opts
	}
	message, err := PostMessage(content, postOpts)
	if err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}

	signing := gitmsg.SigningOf(ws, false)
	hash, stored, author, authorTime, isUnpushed, err := commitSocialMessage(ws, branch, message, time.Time{}, signing)
	if err != nil {
		return failureWithDetails[Post]("COMMIT_ERROR", "create commit", err)
	}

	recordSocialCommit(ws, SocialItem{
		RepoURL: repoURL,
		Hash:    hash,
		Branch:  branch,
		Type:    "post",
	}, stored, author, authorTime, signing)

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

// PostMessage returns the message of a new post: the text alone when opts has no origin and no labels, else the text and its header; it refuses a text of only spaces. The forge import writes it too.
func PostMessage(content string, opts CreatePostOptions) (string, error) {
	if err := emptyContentError("post", content); err != nil {
		return "", err
	}
	if err := protocol.CheckText(content); err != nil {
		return "", err
	}
	labels := JoinLabels(opts.Labels)
	if opts.Origin == nil && labels == "" {
		return content, nil
	}
	fields := map[string]string{"type": "post"}
	protocol.ApplyOrigin(fields, opts.Origin)
	if labels != "" {
		fields["labels"] = labels
	}
	return protocol.FormatMessage(content, protocol.Header{Ext: "social", V: "0.1.0", Fields: fields, FieldOrder: socialFieldOrder}, nil)
}

// emptyContentError returns the error of a text of only spaces, with the kind of the item, else nil.
func emptyContentError(kind, content string) error {
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("%s content is empty", kind)
	}
	return nil
}

// WriteBranch returns the social branch of the workspace for a write, or the error of a social config that cannot be read, so no write goes to the default branch of a damaged config.
func WriteBranch(ws gitmsg.Workspace) (string, error) {
	if _, err := gitmsg.ReadExtConfig(ws.Dir, "social"); err != nil && ws.Repository {
		return "", err
	}
	return gitmsg.GetExtBranch(ws.Dir, "social"), nil
}

// commitSocialMessage commits a message on the social branch at the author time at (zero is the time of the commit) with the signing of its writer, and reads back the message as git gives it, its author, its author time and its push state.
func commitSocialMessage(ws gitmsg.Workspace, branch, message string, at time.Time, signing git.Signing) (string, string, resolve.Author, time.Time, bool, error) {
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: message, AuthorTime: at, Signing: signing})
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

// recordSocialCommit caches a commit that a writer made in the workspace, its mentions and its social item, and stores the signer key of a signed write.
func recordSocialCommit(ws gitmsg.Workspace, item SocialItem, message string, author resolve.Author, timestamp time.Time, signing git.Signing) {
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
	identity.StoreKeyOfWrite(ws.Dir, protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}, signing)
	notifications.MentionProcessor()(git.Commit{Hash: item.Hash, Message: message}, protocol.ParseMessage(message), item.RepoURL, item.Branch)
	if err := InsertSocialItem(item); err != nil {
		log.Warn("insert social item failed", "hash", item.Hash, "error", err)
	}
}

// GetTimelinePosts reads the posts of the timeline: the lists, the workspace and its forks, newest first.
func GetTimelinePosts(ws gitmsg.Workspace, options *GetPostsOptions) Result[[]Post] {
	opts := pageOptions(options)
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
	annotateVerified(posts)
	return success(posts)
}

// CountTimeline returns the total number of timeline posts for the workspace.
func CountTimeline(ws gitmsg.Workspace) int {
	listIDs, _ := cache.GetListIDs(ws.CommonDir)
	count, _ := getTimelineCount(ws, listIDs)
	return count
}

// CountRepository returns the total number of posts of a repository, zero for no identity; an empty branch counts every branch.
func CountRepository(repo protocol.RepoID, branch string) int {
	if repo == "" {
		return 0
	}
	count, _ := getAllItemsCount(socialQuery{RepoURL: repo, Branch: branch})
	return count
}

// CountListPosts returns the total number of posts in a list of the workspace.
func CountListPosts(ws gitmsg.Workspace, listID string) int {
	count, _ := countTimeline(listTimelineWheres(ws, []string{listID}, ""))
	return count
}

// GetRepositoryPosts reads the posts of one repository, newest first, with the marks of the workspace when it is the workspace; an empty branch reads every branch, and no identity is INVALID_ARGUMENT.
func GetRepositoryPosts(ws gitmsg.Workspace, repo protocol.RepoID, branch string, options *GetPostsOptions) Result[[]Post] {
	if repo == "" {
		return failure[[]Post](result.InvalidArgument, "the repository has no identity")
	}
	opts := pageOptions(options)
	isWorkspace := repo == ws.RepoURL
	var unpushed map[string]struct{}
	if isWorkspace {
		unpushed, _ = git.GetAllUnpushedCommits(ws.Dir)
	}
	items, err := getSocialItems(socialQuery{
		RepoURL:          repo,
		Branch:           branch,
		Limit:            opts.Limit,
		Cursor:           opts.Cursor,
		ForFollowerCheck: string(ws.RepoURL),
	})
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		post := SocialItemToPost(item)
		if isWorkspace {
			post.Display.IsWorkspacePost = true
			_, post.Display.IsUnpushed = unpushed[item.Hash]
		}
		posts = append(posts, post)
	}
	annotateVerified(posts)
	return success(posts)
}

// GetListPosts reads the posts of the members of a list of the workspace, newest first.
func GetListPosts(ws gitmsg.Workspace, listID string, options *GetPostsOptions) Result[[]Post] {
	opts := pageOptions(options)
	// A list scope reads the lists alone; the follower mark still reads against the workspace.
	wheres, whereArgs := listTimelineWheres(ws, []string{listID}, opts.Cursor)
	items, err := queryTimeline(wheres, whereArgs, ws.RepoURL, opts.Limit)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read posts", err)
	}

	posts := make([]Post, 0, len(items))
	for _, item := range items {
		posts = append(posts, timelinePost(item))
	}
	annotateVerified(posts)
	return success(posts)
}

// GetPost reads the post that a reference from a user names, by gitmsg.UserRef, as its first version; a reference of no post is NOT_FOUND.
func GetPost(ws gitmsg.Workspace, ref string) Result[Post] {
	item, err := GetSocialItemByRef(ws, cache.ResolveRefToCanonical(ref))
	if errors.Is(err, cache.ErrNotFound) {
		return failure[Post]("NOT_FOUND", "post not found: "+ref)
	}
	if err != nil {
		return failureWithDetails[Post]("CACHE_ERROR", "read post", err)
	}
	posts := []Post{SocialItemToPost(*item)}
	posts[0].Display.IsWorkspacePost = item.RepoURL == ws.RepoURL
	annotateVerified(posts)
	return success(posts[0])
}

// GetThread reads a post, its ancestors and its replies as a thread; the commit key of the reference is that of resolve.RefKey, so a retracted root keeps its replies.
func GetThread(ws gitmsg.Workspace, ref string) Result[[]Post] {
	given, ok := resolve.RefKey(ref, "")
	if !ok {
		return failure[[]Post]("INVALID_REF", "invalid post ID: "+ref)
	}
	key := protocol.CommitKey{RepoURL: given.RepoURL, Hash: given.Hash}
	if canonical, err := cache.ResolveToCanonical(key); err == nil && canonical.Hash != "" && canonical.RepoURL != "" {
		key = canonical
	}

	// The root is the live row of the hash, whatever branch the ref names.
	branch := given.Branch
	if root, err := cache.GetCommit(key); err == nil {
		branch = root.Branch
	}
	rootID := protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, branch)

	// Every unpushed commit, so a cross-extension item in the thread gets the badge.
	unpushed, _ := git.GetAllUnpushedCommits(ws.Dir)
	toPost := func(item SocialItem) Post {
		p := SocialItemToPost(item)
		if item.RepoURL == ws.RepoURL {
			p.Display.IsWorkspacePost = true
			_, p.Display.IsUnpushed = unpushed[item.Hash]
		}
		return p
	}

	items, err := getThread(ws, key)
	if err != nil {
		return failureWithDetails[[]Post]("CACHE_ERROR", "read thread", err)
	}

	// A failed ancestor read drops the thread context, not the thread.
	parentItems, _ := getParentChain(ws, key)

	posts := make([]Post, 0, len(items))
	var rootPost Post
	for _, item := range items {
		p := toPost(item)
		if item.RepoURL == key.RepoURL && item.Hash == key.Hash {
			p.Depth = 0
			rootPost = p
		}
		posts = append(posts, p)
	}

	// The view LEFT JOINs social_items, so a root with no social item still reads.
	if rootPost.ID == "" {
		if item, err := GetSocialItem(ws, key); err == nil && item != nil {
			rootPost = toPost(*item)
			rootPost.Depth = 0
		}
	}

	sorted := sortThreadTree(rootID, posts)

	result := make([]Post, 0, len(parentItems)+len(sorted)+1)
	for _, item := range parentItems {
		result = append(result, toPost(item))
	}
	if rootPost.ID != "" {
		result = append(result, rootPost)
	}
	result = append(result, sorted...)
	annotateVerified(result)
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
