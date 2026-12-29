// interaction.go - Interaction counts (comments, reposts) storage and refresh
package social

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// resolveItem looks up the social item that a write names, by socialItemByRef in the cache, else by the commit of the workspace or the cached commit when the cache has no item; nil when none is found.
func resolveItem(ws gitmsg.Workspace, itemID string) (*SocialItem, error) {
	parsed := protocol.ParseRef(itemID)
	if parsed.Value == "" {
		return nil, nil
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, parsed.Branch)
	item, err := socialItemByRef(ws, ref, true)
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, cache.ErrNotFound) {
		return nil, err
	}
	branch := gitmsg.GetExtBranch(ws.Dir, "social")
	commit, err := git.GetCommit(ws.Dir, parsed.Value)
	if err == nil && commit != nil {
		msg := protocol.ParseMessage(commit.Message)
		postType := "post"
		if msg != nil {
			postType = string(getPostType(msg))
		}
		author, when := cache.ShownAuthor(cache.Commit{AuthorName: commit.Author, AuthorEmail: commit.Email, Message: commit.Message, Timestamp: commit.Timestamp})
		item = &SocialItem{
			RepoURL:     ws.RepoURL,
			Hash:        commit.Hash,
			Branch:      branch,
			AuthorName:  author.Name,
			AuthorEmail: author.Email,
			Content:     protocol.ExtractCleanContent(commit.Message),
			Type:        postType,
			Timestamp:   when,
		}
		var original string
		if msg != nil {
			item.HeaderExt = msg.Header.Ext
			item.HeaderType = msg.Header.Fields["type"]
			item.HeaderState = msg.Header.Fields["state"]
			original = msg.Header.Fields["original"]
		}
		if _, isCommit := resolve.RefKey(original, ws.RepoURL); isCommit {
			normalizedRef := protocol.NormalizeRefWithContext(original, ws.RepoURL, branch)
			origParsed := protocol.ParseRef(normalizedRef)
			if origParsed.Value != "" {
				item.OriginalRepoURL = sql.Null[protocol.RepoID]{V: origParsed.Repository, Valid: true}
				item.OriginalHash = origParsed.Value
			}
		}
		return item, nil
	}
	item, _ = getCachedCommit(protocol.CommitKey{RepoURL: parsed.Repository, Hash: parsed.Value}) // a commit that is not in the cache gives nil
	return item, nil
}

// CreateCommentOptions configures comment creation.
type CreateCommentOptions struct {
	Origin *protocol.Origin
	Labels []string
}

// CreateQuoteOptions configures quote creation.
type CreateQuoteOptions struct {
	Origin *protocol.Origin
	Labels []string
}

// CreateRepostOptions configures repost creation.
type CreateRepostOptions struct {
	Labels []string
}

// CreateComment creates a comment on an existing post.
func CreateComment(ws gitmsg.Workspace, targetPostID, content string, opts *CreateCommentOptions) Result[Post] {
	if err := emptyContentError("comment", content); err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}
	var origin *protocol.Origin
	var labels []string
	if opts != nil {
		origin = opts.Origin
		labels = opts.Labels
	}
	return createInteraction(ws, PostTypeComment, targetPostID, content, origin, labels)
}

// CreateRepost creates a repost of an existing post.
func CreateRepost(ws gitmsg.Workspace, targetPostID string, opts *CreateRepostOptions) Result[Post] {
	var labels []string
	if opts != nil {
		labels = opts.Labels
	}
	return createInteraction(ws, PostTypeRepost, targetPostID, "", nil, labels)
}

// CreateQuote creates a quote post with commentary on an existing post.
func CreateQuote(ws gitmsg.Workspace, targetPostID, content string, opts *CreateQuoteOptions) Result[Post] {
	if err := emptyContentError("quote", content); err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}
	var origin *protocol.Origin
	var labels []string
	if opts != nil {
		origin = opts.Origin
		labels = opts.Labels
	}
	return createInteraction(ws, PostTypeQuote, targetPostID, content, origin, labels)
}

// createInteraction creates a comment, repost, or quote interaction.
func createInteraction(ws gitmsg.Workspace, interactionType PostType, targetPostID, content string, origin *protocol.Origin, labels []string) Result[Post] {
	targetItem, err := resolveItem(ws, targetPostID)
	if err != nil {
		return failure[Post]("NOT_FOUND", err.Error())
	}
	if targetItem == nil {
		return failure[Post]("NOT_FOUND", "target post not found: "+targetPostID)
	}

	// GITSOCIAL.md 1.3: a repost or quote references an original post, never another repost.
	if interactionType == PostTypeRepost && targetItem.Type == "repost" {
		return failure[Post]("INVALID_TARGET", "cannot repost a repost: repost the original post")
	}

	if interactionType == PostTypeQuote && targetItem.Type == "repost" {
		return failure[Post]("INVALID_TARGET", "cannot quote a repost: quote the original post")
	}

	branch, err := WriteBranch(ws)
	if err != nil {
		return failure[Post]("CONFIG_ERROR", err.Error())
	}
	repoURL := ws.RepoURL

	// A ref keeps the item's own branch when it is remote or on another branch.
	getRefBranch := func(item *SocialItem) string {
		if item.RepoURL != "" && item.RepoURL != repoURL {
			return item.Branch
		}
		if item.Branch != "" && item.Branch != branch {
			return item.Branch
		}
		return branch
	}

	fields := map[string]string{
		"type": string(interactionType),
	}

	var refs []protocol.Ref
	isNested := interactionType == PostTypeComment && targetItem.Type == "comment"

	if isNested {
		// GITSOCIAL.md 1.3: original names the thread's first post, not the parent comment.
		if !targetItem.OriginalRepoURL.Valid || targetItem.OriginalHash == "" {
			return failure[Post]("INVALID_TARGET", "the target comment has no root post reference")
		}
		originalID := protocol.CreateRef(protocol.RefTypeCommit, targetItem.OriginalHash, targetItem.OriginalRepoURL.V, targetItem.OriginalBranch)
		originalItem, err := resolveItem(ws, originalID)
		if err != nil {
			return failure[Post]("NOT_FOUND", err.Error())
		}
		if originalItem == nil {
			return failure[Post]("NOT_FOUND", "root post of the comment thread not found")
		}
		if originalItem.Type == "comment" {
			return failure[Post]("INVALID_TARGET", "the comment thread root is another comment")
		}
		fields["reply-to"] = protocol.CreateRef(protocol.RefTypeCommit, targetItem.Hash, targetItem.RepoURL, getRefBranch(targetItem))
		fields["original"] = protocol.CreateRef(protocol.RefTypeCommit, originalItem.Hash, originalItem.RepoURL, getRefBranch(originalItem))
		refs = append(refs, RefSections(targetItem, originalItem)...)
	} else {
		fields["original"] = protocol.CreateRef(protocol.RefTypeCommit, targetItem.Hash, targetItem.RepoURL, getRefBranch(targetItem))
		refs = append(refs, RefSections(targetItem)...)
	}

	if interactionType == PostTypeRepost && content == "" {
		content = generateRepostContentFromItem(ws, targetItem)
	}

	// The written message carries a local ref bare and a remote ref with its URL.
	gitRefs := make([]protocol.Ref, len(refs))
	for i, r := range refs {
		gitRefs[i] = r
		gitRefs[i].Ref = protocol.LocalizeRef(r.Ref, repoURL)
	}
	gitOriginal, gitReplyTo := protocol.LocalizeRef(fields["original"], repoURL), protocol.LocalizeRef(fields["reply-to"], repoURL)
	var message string
	if interactionType == PostTypeComment {
		message, err = CommentMessage(content, gitOriginal, gitReplyTo, gitRefs, CreateCommentOptions{Origin: origin, Labels: labels})
	} else {
		message, err = interactionMessage(interactionType, content, gitOriginal, gitReplyTo, gitRefs, origin, labels)
	}
	if err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}

	signing := gitmsg.SigningOf(ws, false)
	hash, stored, author, authorTime, isUnpushed, err := commitSocialMessage(ws, branch, message, time.Time{}, signing)
	if err != nil {
		return failureWithDetails[Post]("COMMIT_ERROR", "create commit", err)
	}

	originalID := fields["original"]
	replyToID := fields["reply-to"]
	original := parseSocialRefField(originalID, "", branch)
	replyTo := parseSocialRefField(replyToID, "", branch)

	recordSocialCommit(ws, SocialItem{
		RepoURL:         repoURL,
		Hash:            hash,
		Branch:          branch,
		Type:            string(interactionType),
		OriginalRepoURL: sql.Null[protocol.RepoID]{V: original.RepoURL, Valid: original.RepoURL != ""},
		OriginalHash:    original.Hash,
		OriginalBranch:  original.Branch,
		ReplyToRepoURL:  replyTo.RepoURL,
		ReplyToHash:     replyTo.Hash,
		ReplyToBranch:   replyTo.Branch,
	}, stored, author, authorTime, signing)
	storedLabels, storedOrigin := storedLabelsAndOrigin(stored)

	return success(Post{
		ID:              protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
		Repository:      repoURL,
		Branch:          branch,
		Author:          author,
		Timestamp:       authorTime,
		Content:         content,
		Type:            interactionType,
		CleanContent:    content,
		OriginalPostID:  originalID,
		ParentCommentID: replyToID,
		Labels:          storedLabels,
		Origin:          storedOrigin,
		IsWorkspacePost: true,
		Display: Display{
			CommitHash:      hash,
			IsWorkspacePost: true,
			IsUnpushed:      isUnpushed,
		},
	})
}

// CommentMessage returns the message of a new comment from its original and reply-to refs and its reference sections, each in the written form; it refuses a text of only spaces. The forge import writes it too.
func CommentMessage(content, original, replyTo string, refs []protocol.Ref, opts CreateCommentOptions) (string, error) {
	if err := emptyContentError("comment", content); err != nil {
		return "", err
	}
	return interactionMessage(PostTypeComment, content, original, replyTo, refs, opts.Origin, opts.Labels)
}

// interactionMessage formats the message of a comment, repost or quote from its refs in the written form.
func interactionMessage(interactionType PostType, content, original, replyTo string, refs []protocol.Ref, origin *protocol.Origin, labels []string) (string, error) {
	fields := map[string]string{"type": string(interactionType), "original": original}
	if replyTo != "" {
		fields["reply-to"] = replyTo
	}
	if labelStr := JoinLabels(labels); labelStr != "" {
		fields["labels"] = labelStr
	}
	protocol.ApplyOrigin(fields, origin)
	return protocol.FormatMessage(content, protocol.Header{Ext: "social", V: "0.1.0", Fields: fields, FieldOrder: socialFieldOrder}, refs)
}

// RefSections returns the reference sections of items, which each writer of a comment, a quote or a repost and the import give.
func RefSections(items ...*SocialItem) []protocol.Ref {
	refs := make([]protocol.Ref, len(items))
	for i, item := range items {
		refs[i] = refSection(item)
	}
	return refs
}

// refSection returns the reference section of one item.
func refSection(item *SocialItem) protocol.Ref {
	itemID := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	ext := item.HeaderExt
	if ext == "" {
		ext = "social"
	}
	itemType := item.HeaderType
	if itemType == "" {
		itemType = item.Type
	}
	if itemType == "" {
		itemType = "post"
	}
	fields := map[string]string{"type": itemType}
	if item.HeaderState != "" {
		fields["state"] = item.HeaderState
	}
	return protocol.Ref{
		Ext:      ext,
		Author:   item.AuthorName,
		Email:    item.AuthorEmail,
		Time:     protocol.RefTime(item.Timestamp),
		Ref:      itemID,
		V:        "0.1.0",
		Fields:   fields,
		Metadata: protocol.QuoteContent(item.Content),
	}
}

// generateRepostContentFromItem writes the repost subject of GITSOCIAL.md 1.2, local or remote form.
func generateRepostContentFromItem(ws gitmsg.Workspace, item *SocialItem) string {
	author := item.AuthorName
	if author == "" {
		author = "Unknown"
	}

	firstLine := strings.Split(item.Content, "\n")[0]
	// Runes, not bytes: a byte cut through a multi-byte character writes invalid UTF-8.
	if runes := []rune(firstLine); len(runes) > 50 {
		firstLine = string(runes[:47]) + "..."
	}

	if item.RepoURL == "" || item.RepoURL == ws.RepoURL {
		return "# " + author + ": " + firstLine
	}
	return "# " + author + " @ " + protocol.GetFullDisplayName(string(item.RepoURL)) + ": " + firstLine
}

// addThreadFields carries an item's original and reply-to onto the edit or retraction that replaces it.
func addThreadFields(ws gitmsg.Workspace, fields map[string]string, item *SocialItem) {
	if ref := LocalItemRef(ws, protocol.ResolvedRef{RepoURL: item.OriginalRepoURL.V, Hash: item.OriginalHash, Branch: item.OriginalBranch}); ref != "" {
		fields["original"] = ref
	}
	if ref := LocalItemRef(ws, protocol.ResolvedRef{RepoURL: item.ReplyToRepoURL, Hash: item.ReplyToHash, Branch: item.ReplyToBranch}); ref != "" {
		fields["reply-to"] = ref
	}
}

// LocalItemRef builds the text of a stored reference of an item, with no repository when it is the workspace; a reference with no repository or no hash gives "".
func LocalItemRef(ws gitmsg.Workspace, ref protocol.ResolvedRef) string {
	if ref.RepoURL == "" || ref.Hash == "" {
		return ""
	}
	if ref.RepoURL == ws.RepoURL {
		ref.RepoURL = ""
	}
	return protocol.CreateRef(protocol.RefTypeCommit, ref.Hash, ref.RepoURL, ref.Branch)
}

// canonicalRef returns the commit key of the canonical of a post and its reference under the branch of its live row, or under the given branch when it has no row.
func canonicalRef(target protocol.CommitKey, branch string) (protocol.CommitKey, string, error) {
	canonical, err := cache.ResolveToCanonical(target)
	if err != nil {
		return protocol.CommitKey{}, "", fmt.Errorf("resolve the canonical of %s: %w", target.Hash, err)
	}
	if row, ok, err := cache.LiveRow(canonical); err == nil && ok {
		branch = row.Branch
	}
	return canonical, protocol.CreateRef(protocol.RefTypeCommit, canonical.Hash, canonical.RepoURL, branch), nil
}

// EditPostOptions configures post edits; a nil Labels keeps the labels of the current version, and an empty one clears them.
type EditPostOptions struct {
	Labels     *[]string
	Origin     *protocol.Origin // the origin of the edit, such as the forge of an import
	AuthorTime time.Time        // the author time of the edit, such as the forge time of an import; zero is the time of the commit
	Imported   bool             // a write of the forge import, which has no signature
}

// EditPost creates a new version of an existing post with updated content.
func EditPost(ws gitmsg.Workspace, targetPostID, newContent string, opts *EditPostOptions) Result[Post] {
	if err := emptyContentError("post", newContent); err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}

	targetItem, err := resolveItem(ws, targetPostID)
	if err != nil {
		return failure[Post]("NOT_FOUND", err.Error())
	}
	if targetItem == nil {
		return failure[Post]("NOT_FOUND", "target post not found: "+targetPostID)
	}
	branch, err := WriteBranch(ws)
	if err != nil {
		return failure[Post]("CONFIG_ERROR", err.Error())
	}
	repoURL := ws.RepoURL

	// GITMSG.md 1.5: the edit is stored on the branch of the message it edits.
	if targetItem.Branch != "" && targetItem.Branch != branch {
		return failure[Post]("INVALID_TARGET", "cannot edit a post on a code branch: reply with a comment")
	}

	if targetItem.RepoURL != "" && targetItem.RepoURL != repoURL {
		return failure[Post]("INVALID_TARGET", "cannot edit a post owned by another repository")
	}

	targetRepoURL := targetItem.RepoURL
	if targetRepoURL == "" {
		targetRepoURL = repoURL
	}
	canonical, canonicalID, err := canonicalRef(protocol.CommitKey{RepoURL: targetRepoURL, Hash: targetItem.Hash}, branch)
	if err != nil {
		return failureWithDetails[Post]("CACHE_ERROR", "read the post", err)
	}
	if err := cache.CheckOnBranch(canonical); err != nil {
		return failure[Post]("NOT_FOUND", err.Error())
	}

	editsRef := protocol.LocalizeRef(canonicalID, repoURL)

	fields := map[string]string{
		"type":  targetItem.Type,
		"edits": editsRef,
	}
	addThreadFields(ws, fields, targetItem)
	labels := targetItem.Labels
	if opts != nil && opts.Labels != nil {
		labels = *opts.Labels
	}
	if labelStr := JoinLabels(labels); labelStr != "" {
		fields["labels"] = labelStr
	}
	var editTime time.Time
	imported := false
	if opts != nil {
		protocol.ApplyOrigin(fields, opts.Origin)
		editTime = opts.AuthorTime
		imported = opts.Imported
	}

	header := protocol.Header{
		Ext:        "social",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: socialFieldOrder,
	}

	message, err := protocol.FormatMessage(newContent, header, nil)
	if err != nil {
		return failure[Post](result.InvalidArgument, err.Error())
	}
	if editTime.IsZero() {
		cache.WaitForSecondAfterLatestVersion(canonical)
	}

	signing := gitmsg.SigningOf(ws, imported)
	hash, stored, author, authorTime, isUnpushed, err := commitSocialMessage(ws, branch, message, editTime, signing)
	if err != nil {
		return failureWithDetails[Post]("COMMIT_ERROR", "create commit", err)
	}

	recordSocialCommit(ws, SocialItem{
		RepoURL:         repoURL,
		Hash:            hash,
		Branch:          branch,
		Type:            targetItem.Type,
		OriginalRepoURL: targetItem.OriginalRepoURL,
		OriginalHash:    targetItem.OriginalHash,
		OriginalBranch:  targetItem.OriginalBranch,
		ReplyToRepoURL:  targetItem.ReplyToRepoURL,
		ReplyToHash:     targetItem.ReplyToHash,
		ReplyToBranch:   targetItem.ReplyToBranch,
	}, stored, author, authorTime, signing)
	storedLabels, _ := storedLabelsAndOrigin(stored)

	return success(Post{
		ID:              protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, branch),
		Repository:      repoURL,
		Branch:          branch,
		Author:          author,
		Timestamp:       authorTime,
		Content:         newContent,
		Type:            PostType(targetItem.Type),
		CleanContent:    newContent,
		EditOf:          canonicalID,
		Labels:          storedLabels,
		Origin:          targetItem.Origin,
		IsWorkspacePost: true,
		Display: Display{
			CommitHash:      hash,
			IsWorkspacePost: true,
			IsUnpushed:      isUnpushed,
		},
	})
}

// RetractPost marks a post as retracted (soft delete).
func RetractPost(ws gitmsg.Workspace, targetPostID string) Result[bool] {
	targetItem, err := resolveItem(ws, targetPostID)
	if err != nil {
		return failure[bool]("NOT_FOUND", err.Error())
	}
	if targetItem == nil {
		return failure[bool]("NOT_FOUND", "target post not found: "+targetPostID)
	}
	branch, err := WriteBranch(ws)
	if err != nil {
		return failure[bool]("CONFIG_ERROR", err.Error())
	}
	repoURL := ws.RepoURL

	// GITMSG.md 1.5: the retraction is stored on the branch of the message it retracts.
	if targetItem.Branch != "" && targetItem.Branch != branch {
		return failure[bool]("INVALID_TARGET", "cannot retract a post on a code branch")
	}

	if targetItem.RepoURL != "" && targetItem.RepoURL != repoURL {
		return failure[bool]("INVALID_TARGET", "cannot retract a post owned by another repository")
	}

	targetRepoURL := targetItem.RepoURL
	if targetRepoURL == "" {
		targetRepoURL = repoURL
	}
	canonical, canonicalID, err := canonicalRef(protocol.CommitKey{RepoURL: targetRepoURL, Hash: targetItem.Hash}, branch)
	if err != nil {
		return failureWithDetails[bool]("CACHE_ERROR", "read the post", err)
	}

	editsRef := protocol.LocalizeRef(canonicalID, repoURL)

	fields := map[string]string{}
	addThreadFields(ws, fields, targetItem)
	message, err := protocol.RetractionMessage("social", editsRef, fields, socialFieldOrder)
	if err != nil {
		return failure[bool](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(canonical)
	signing := gitmsg.SigningOf(ws, false)
	hash, stored, author, authorTime, _, err := commitSocialMessage(ws, branch, message, time.Time{}, signing)
	if err != nil {
		return failureWithDetails[bool]("COMMIT_ERROR", "create commit", err)
	}

	recordSocialCommit(ws, SocialItem{
		RepoURL:         repoURL,
		Hash:            hash,
		Branch:          branch,
		Type:            targetItem.Type,
		OriginalRepoURL: targetItem.OriginalRepoURL,
		OriginalHash:    targetItem.OriginalHash,
		OriginalBranch:  targetItem.OriginalBranch,
		ReplyToRepoURL:  targetItem.ReplyToRepoURL,
		ReplyToHash:     targetItem.ReplyToHash,
		ReplyToBranch:   targetItem.ReplyToBranch,
	}, stored, author, authorTime, signing)

	return success(true)
}
