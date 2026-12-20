// memo.go - Memo public API: create, edit, retract
package memo

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// memoFieldOrder declares the spec-defined header field order: labels.
// (Project and expires are now plain labels — no dedicated header fields.)
var memoFieldOrder = []string{"labels"}

// CreateMemoOptions captures user-provided memo metadata.
type CreateMemoOptions struct {
	Tier   Tier             // empty defaults to TierSession
	Labels []string         // protocol-level labels (kind/*, priority/*, expires/<date>, ...)
	Origin *protocol.Origin // optional, for imports
}

// EditMemoOptions configures EditMemo. Pointer fields participate only when set.
type EditMemoOptions struct {
	Subject *string
	Body    *string
	Labels  *[]string
}

// CreateMemo creates a new memo on the requested tier (default: session).
func CreateMemo(ws gitmsg.Workspace, subject, body string, opts CreateMemoOptions) Result[Memo] {
	if strings.TrimSpace(subject) == "" {
		return result.Err[Memo](result.InvalidArgument, "memo subject cannot be empty")
	}
	if err := validateLabels(opts.Labels); err != nil {
		return result.Err[Memo](result.InvalidArgument, err.Error())
	}
	content, err := buildMemoContent(subject, body, opts, "")
	if err != nil {
		return result.Err[Memo](result.InvalidArgument, err.Error())
	}
	tier := opts.Tier
	if tier == "" {
		tier = TierSession
	}
	repoDir, repoURL, branch, err := ResolveTierTarget(ws, tier)
	if err != nil {
		return result.Err[Memo](writeErrorCode(err, "TIER_INIT_FAILED"), err.Error())
	}
	signing := tierSigning(ws, tier)
	hash, err := git.CreateCommitOnBranch(repoDir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Memo]("COMMIT_FAILED", err.Error())
	}
	if err := cacheMemoFromCommit(repoDir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, tier, signing); err != nil {
		return result.Err[Memo]("CACHE_FAILED", err.Error())
	}
	item, err := GetMemoItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Memo]("GET_FAILED", err.Error())
	}
	return result.Ok(MemoItemToMemo(ws, *item, ListInherits(ws)))
}

// EditMemo updates an existing memo on its source tier via the core edit chain.
// Inherited and external memos (memos in repos owned by other parties) are read-only.
func EditMemo(ws gitmsg.Workspace, memoRef string, opts EditMemoOptions) Result[Memo] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[Memo](result.InvalidArgument, "memo subject cannot be empty")
	}
	if opts.Labels != nil {
		if err := validateLabels(*opts.Labels); err != nil {
			return result.Err[Memo](result.InvalidArgument, err.Error())
		}
	}
	inheritedURLs := ListInherits(ws)
	existing, err := memoItemByRef(ws, memoRef, inheritedURLs, true)
	if err != nil {
		return result.Err[Memo]("NOT_FOUND", notFoundMessage("memo not found", err))
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Memo]("NOT_FOUND", err.Error())
	}

	sourceTier := TierForRepoURL(ws, existing.RepoURL, inheritedURLs)
	if sourceTier == TierExternal || sourceTier == TierInherited {
		return result.Err[Memo]("READONLY_TIER", string(sourceTier)+"-tier memos are read-only")
	}
	repoDir, repoURL, err := memoRepository(ws, sourceTier, existing.RepoURL)
	if err != nil {
		return result.Err[Memo]("TIER_INIT_FAILED", err.Error())
	}
	branch := existing.Branch
	if branch == "" {
		branch = MemoBranch
	}

	memo := MemoItemToMemo(ws, *existing, inheritedURLs)
	subject := memo.Subject
	body := memo.Body
	if opts.Subject != nil {
		subject = *opts.Subject
	}
	if opts.Body != nil {
		body = *opts.Body
	}
	createOpts := CreateMemoOptions{
		Tier:   sourceTier,
		Labels: memo.Labels,
	}
	if opts.Labels != nil {
		createOpts.Labels = *opts.Labels
	}

	// Short-circuit no-op edits — a call where every applied field matches the
	// existing memo would still write a fresh commit and flip is_edited, just
	// to record nothing. Compare after applying opts so an explicit "set to
	// current value" also no-ops.
	if subject == memo.Subject && body == memo.Body && labelsEqual(createOpts.Labels, memo.Labels) {
		return result.Err[Memo]("NO_CHANGES", "no changes to apply")
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content, err := buildMemoContent(subject, body, createOpts, canonicalRef)
	if err != nil {
		return result.Err[Memo](result.InvalidArgument, err.Error())
	}
	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := tierSigning(ws, sourceTier)
	hash, err := git.CreateCommitOnBranch(repoDir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Memo]("COMMIT_FAILED", err.Error())
	}
	if err := cacheMemoFromCommit(repoDir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, sourceTier, signing); err != nil {
		return result.Err[Memo]("CACHE_FAILED", err.Error())
	}
	item, err := GetMemoItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Memo]("GET_FAILED", err.Error())
	}
	return result.Ok(MemoItemToMemo(ws, *item, inheritedURLs))
}

// RetractMemo marks a memo as retracted via the core edit chain.
// Inherited and external memos are read-only.
func RetractMemo(ws gitmsg.Workspace, memoRef string) Result[bool] {
	inheritedURLs := ListInherits(ws)
	existing, err := memoItemByRef(ws, memoRef, inheritedURLs, true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", notFoundMessage("memo not found", err))
	}
	sourceTier := TierForRepoURL(ws, existing.RepoURL, inheritedURLs)
	if sourceTier == TierExternal || sourceTier == TierInherited {
		return result.Err[bool]("READONLY_TIER", string(sourceTier)+"-tier memos are read-only")
	}
	repoDir, repoURL, err := memoRepository(ws, sourceTier, existing.RepoURL)
	if err != nil {
		return result.Err[bool]("TIER_INIT_FAILED", err.Error())
	}
	branch := existing.Branch
	if branch == "" {
		branch = MemoBranch
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content, err := protocol.RetractionMessage("memo", canonicalRef, nil, nil)
	if err != nil {
		return result.Err[bool](result.InvalidArgument, err.Error())
	}
	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := tierSigning(ws, sourceTier)
	hash, err := git.CreateCommitOnBranch(repoDir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheMemoFromCommit(repoDir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, sourceTier, signing); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}
	return result.Ok(true)
}

// tierSigning returns the signing of a write of the user on a tier: a project memo by gitmsg.SigningOf, a memo of a repository of the machine with no signature.
func tierSigning(ws gitmsg.Workspace, tier Tier) git.Signing {
	if tier == TierProject {
		return gitmsg.SigningOf(ws, false)
	}
	return git.Unsigned
}

// memoRepository returns the repository path and the cache identity that an edit of a memo writes to: the session repository of the memo itself for the session tier, else the repository of the tier.
func memoRepository(ws gitmsg.Workspace, tier Tier, repoURL protocol.RepoID) (string, protocol.RepoID, error) {
	if tier == TierSession {
		path := PathFromLocalURL(string(repoURL))
		if !git.BareRepoExists(path) {
			return "", "", fmt.Errorf("session repository not found: %s", path)
		}
		return path, repoURL, nil
	}
	repoDir, tierURL, _, err := ResolveTierTarget(ws, tier)
	return repoDir, tierURL, err
}

// buildMemoContent assembles a memo commit body and GitMsg trailer.
func buildMemoContent(subject, body string, opts CreateMemoOptions, editsRef string) (string, error) {
	content := subject
	if body != "" {
		content += "\n\n" + body
	}
	fields := map[string]string{
		"type": "memo",
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if labelStr := social.JoinLabels(opts.Labels); labelStr != "" {
		fields["labels"] = labelStr
	}
	protocol.ApplyOrigin(fields, opts.Origin)

	header := protocol.Header{
		Ext:        "memo",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: memoFieldOrder,
	}
	return protocol.FormatMessage(content, header, nil)
}

// validateLabels rejects malformed special-form labels.
// `expires/<date>` must be `YYYY-MM-DD` or RFC3339; otherwise the label
// passes the SQL date filter and the memo never expires.
func validateLabels(labels []string) error {
	for _, l := range labels {
		l = strings.TrimSpace(l)
		v, ok := strings.CutPrefix(l, "expires/")
		if !ok {
			continue
		}
		if _, err := time.Parse("2006-01-02", v); err == nil {
			continue
		}
		if _, err := time.Parse(time.RFC3339, v); err == nil {
			continue
		}
		return fmt.Errorf("label %q: expected expires/YYYY-MM-DD or expires/<RFC3339>", l)
	}
	return nil
}

// labelsEqual returns true when two label slices contain the same set of
// labels after trimming and ignoring duplicates and order. Memo.Labels is
// already normalized (sorted, deduped, trimmed via social.JoinLabels); the user-
// supplied slice in opts.Labels might not be, so we normalize both sides.
func labelsEqual(a, b []string) bool {
	return social.JoinLabels(a) == social.JoinLabels(b)
}

// cacheMemoFromCommit reads a freshly-written commit and inserts it into cache, with its mentions for the project tier, and stores the signer key of a signed write.
func cacheMemoFromCommit(repoDir string, row cache.RowKey, tier Tier, signing git.Signing) error {
	repoURL, hash, branch := row.RepoURL, row.Hash, row.Branch
	commit, err := git.GetCommit(repoDir, hash)
	if err != nil {
		return fmt.Errorf("get commit: %w", err)
	}
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     repoURL,
		Branch:      branch,
		AuthorName:  commit.Author,
		AuthorEmail: commit.Email,
		Message:     commit.Message,
		Timestamp:   commit.Timestamp,
	}}); err != nil {
		return fmt.Errorf("insert commit: %w", err)
	}
	identity.StoreKeyOfWrite(repoDir, row.CommitKey, signing)

	msg := protocol.ParseMessage(commit.Message)
	if tier == TierProject {
		notifications.MentionProcessor()(*commit, msg, repoURL, branch)
	}
	if !isMemoMessage(msg) {
		return nil
	}
	cache.ProcessVersionFromHeader(msg, row)
	if err := InsertMemoItem(MemoItem{RepoURL: repoURL, Hash: hash, Branch: branch, Type: "memo"}); err != nil {
		return fmt.Errorf("insert memo item: %w", err)
	}
	cache.SyncEditExtensionFields([]protocol.CommitKey{{RepoURL: repoURL, Hash: hash}})
	return nil
}
