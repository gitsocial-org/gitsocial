// pull_request.go - Pull request creation and management
package review

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

type CreatePROptions struct {
	Base      string
	BaseTip   string
	Head      string
	HeadTip   string
	DependsOn []string
	Closes    []string
	Reviewers []string
	Labels    []string
	MergeBase string
	MergeHead string
	Draft     bool
	Origin    *protocol.Origin
	// AllowUnpublishedHead records a pull request whose head has no resolvable tip.
	AllowUnpublishedHead bool
	Accepts              string // the cross-repo proposal a mirror edit accepts, GITMSG.md 1.5
	Adopts               string // the fork pull request a homed copy adopts, GITREVIEW.md 1.5
}

// CreatePR creates a new pull request on the review branch.
func CreatePR(ws gitmsg.Workspace, subject, body string, opts CreatePROptions) Result[PullRequest] {
	if strings.TrimSpace(subject) == "" {
		return result.Err[PullRequest](result.InvalidArgument, "pull request subject cannot be empty")
	}
	if err := endsError(opts); err != nil {
		return result.Err[PullRequest](result.InvalidArgument, err.Error())
	}
	branch := ReviewBranch
	repoURL := ws.RepoURL
	opts.Base = protocol.EnsureBranchRef(opts.Base)
	opts.Head = protocol.EnsureBranchRef(opts.Head)
	opts.Base = protocol.LocalizeRef(opts.Base, repoURL)
	opts.Head = protocol.LocalizeRef(opts.Head, repoURL)
	if err := resolvePRRefs(ws, &opts, CreatePROptions{}); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}

	// Auto-resolve branch tips if not already set
	if opts.BaseTip == "" {
		opts.BaseTip = branchTipForAuthor(ws, opts.Base, repoURL)
	}
	if opts.HeadTip == "" {
		opts.HeadTip = branchTipForAuthor(ws, opts.Head, repoURL)
	}

	if opts.Head != "" && opts.HeadTip == "" && !opts.AllowUnpublishedHead {
		return result.Err[PullRequest]("HEAD_NOT_FOUND",
			fmt.Sprintf("head branch %q is not on origin or in the workspace: push it first", opts.Head))
	}

	content, err := PullRequestMessage(subject, body, opts)
	if err != nil {
		return result.Err[PullRequest](result.InvalidArgument, err.Error())
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[PullRequest]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[PullRequest]("GET_FAILED", err.Error())
	}
	return result.Ok(markPullRequests(ws, []PullRequest{ReviewItemToPullRequest(*item)})[0])
}

// branchTipForAuthor returns the 12-character tip of the branch that a base or head field of a message of repoURL names, read by resolveTipForAuthor, "" when it does not resolve.
func branchTipForAuthor(ws gitmsg.Workspace, ref string, repoURL protocol.RepoID) string {
	repo, branch := resolve.BranchTarget(ref, repoURL)
	if tip, err := resolveTipForAuthor(ws, repo, branch); err == nil && len(tip) >= 12 {
		return tip[:12]
	}
	return ""
}

// resolvePRRefs rewrites closes and depends-on to the workspace-relative refs a header stores; a reference to the commit of a value that the pull request stores in that field keeps the stored text.
func resolvePRRefs(ws gitmsg.Workspace, opts *CreatePROptions, stored CreatePROptions) error {
	repoURL := ws.RepoURL
	closes, err := pm.ResolveHeaderRefs(ws, opts.Closes, "closes", pm.ItemTypeIssue, stored.Closes)
	if err != nil {
		return err
	}
	dependsOn := make([]string, 0, len(opts.DependsOn))
	for _, ref := range opts.DependsOn {
		if text, ok := pm.StoredRef(ref, stored.DependsOn, repoURL); ok {
			dependsOn = append(dependsOn, text)
			continue
		}
		resolved, err := protocol.HeaderRef(ref, repoURL, func(ref string) (string, error) {
			item, err := reviewItemByRef(ws, ref, true)
			if errors.Is(err, cache.ErrNotFound) || (err == nil && item.Type != string(ItemTypePullRequest)) {
				return "", fmt.Errorf("depends-on: no pull request %s", ref)
			}
			if err != nil {
				return "", fmt.Errorf("depends-on: %w", err)
			}
			return protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch), nil
		})
		if err != nil {
			return err
		}
		if resolved != "" {
			dependsOn = append(dependsOn, resolved)
		}
	}
	if len(opts.Closes) > 0 {
		opts.Closes = closes
	}
	if len(opts.DependsOn) > 0 {
		opts.DependsOn = dependsOn
	}
	return nil
}

// GetPR retrieves a single pull request by reference, full ref or bare hash.
func GetPR(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	res := getPR(ws, prRef)
	if res.Success {
		res.Data = markPullRequests(ws, []PullRequest{res.Data})[0]
	}
	return res
}

// getPR is GetPR with no unpushed mark.
func getPR(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	item, err := pullRequestItem(ws, prRef, false)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	return result.Ok(ReviewItemToPullRequest(*item))
}

// pullRequestItem looks up the review item of a reference as GetReviewItemByRef does, and refuses an item whose resolved type is not pull-request, so a writer never edits a feedback as a pull request.
func pullRequestItem(ws gitmsg.Workspace, prRef string, write bool) (*ReviewItem, error) {
	item, err := reviewItemByRef(ws, prRef, write)
	if err != nil {
		return nil, errors.New(notFoundMessage("pull request", prRef, err))
	}
	if item.Type != string(ItemTypePullRequest) {
		return nil, errors.New("not a pull request: " + prRef)
	}
	return item, nil
}

// GetPRDetail retrieves a pull request with its review summary for the trusted repositories and, for a merged or closed one, the author and time of the edit that changed its state, with the merge record of a merge.
func GetPRDetail(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	res := getPR(ws, prRef)
	if !res.Success {
		return res
	}
	pr := markPullRequests(ws, []PullRequest{res.Data})[0]
	hash := protocol.RefHash(pr.ID)
	pr.ReviewSummary = GetReviewSummary(ws, protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}, pr.Reviewers)
	if pr.State != PRStateMerged && pr.State != PRStateClosed {
		return result.Ok(pr)
	}
	// A state with no edit that changed it, such as a first version written merged, has no author to show.
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}, pr.State)
	if err != nil {
		return result.Ok(pr)
	}
	by := &resolve.Author{Name: info.AuthorName, Email: info.AuthorEmail}
	if pr.State == PRStateMerged {
		pr.MergedBy, pr.MergedAt, pr.MergeBase, pr.MergeHead = by, info.Timestamp, info.MergeBase, info.MergeHead
	} else {
		pr.ClosedBy, pr.ClosedAt = by, info.Timestamp
	}
	return result.Ok(pr)
}

// notFoundMessage names an ambiguous hash prefix, and the ref itself otherwise.
func notFoundMessage(kind, ref string, err error) string {
	if errors.Is(err, cache.ErrNotFound) {
		return kind + " not found: " + ref
	}
	return err.Error()
}

type UpdatePROptions struct {
	State       *PRState
	Draft       *bool
	Base        *string
	BaseTip     *string
	Head        *string
	HeadTip     *string
	DependsOn   *[]string
	Closes      *[]string
	Reviewers   *[]string
	Labels      *[]string
	Subject     *string
	Body        *string
	MergeBase   *string
	MergeHead   *string
	Origin      *protocol.Origin
	AuthorTime  time.Time     // the author time of the edit, such as the forge time of an import; zero is the time of the commit
	Imported    bool          // a write of the forge import, which has no signature and no unpushed mark
	Attribution *protocol.Ref // a provenance reference, set by an acceptance and by nothing else
}

// UpdatePR edits an existing pull request using core versioning; a write of the import gets no unpushed mark, because its caller reads no value.
func UpdatePR(ws gitmsg.Workspace, prRef string, opts UpdatePROptions) Result[PullRequest] {
	res := updatePR(ws, prRef, opts)
	if res.Success && !opts.Imported {
		res.Data = markPullRequests(ws, []PullRequest{res.Data})[0]
	}
	return res
}

// updatePR is UpdatePR with no unpushed mark.
func updatePR(ws gitmsg.Workspace, prRef string, opts UpdatePROptions) Result[PullRequest] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[PullRequest](result.InvalidArgument, "pull request subject cannot be empty")
	}
	repoURL := ws.RepoURL
	// A given base or head is checked before the adoption of a fork pull request, which writes a copy.
	if err := givenBranchError(opts); err != nil {
		return result.Err[PullRequest](result.InvalidArgument, err.Error())
	}
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}

	branch := ReviewBranch
	// A change to a registered fork's pull request lands on the workspace copy, adopting it first (GITMSG.md 1.5).
	if existing.RepoURL != repoURL {
		if copied := adoptedPRCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
			existing = copied
		}
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL && adoptablePR(ws, existing) {
		hash, herr := homeForkPR(ws, prRef, existing, ReviewItemToPullRequest(*existing))
		if herr != nil {
			return result.Err[PullRequest](herr.Code, herr.Message)
		}
		var err error
		if existing, err = GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash}); err != nil {
			return result.Err[PullRequest]("GET_FAILED", err.Error())
		}
	}

	pr := ReviewItemToPullRequest(*existing)
	// A proposal is a message of the workspace, so an inherited relative branch or commit names the repository of the item by URL.
	if existing.RepoURL != repoURL {
		pr.Base, pr.Head = qualifiedBranchRef(pr.Base, existing.RepoURL), qualifiedBranchRef(pr.Head, existing.RepoURL)
		pr.DependsOn, pr.Closes = qualifiedCommitRefs(pr.DependsOn, existing.RepoURL), qualifiedCommitRefs(pr.Closes, existing.RepoURL)
	}
	createOpts := CreatePROptions{
		Base:      pr.Base,
		BaseTip:   pr.BaseTip,
		Head:      pr.Head,
		HeadTip:   pr.HeadTip,
		DependsOn: pr.DependsOn,
		Closes:    pr.Closes,
		Reviewers: pr.Reviewers,
		Labels:    pr.Labels,
		Draft:     pr.IsDraft,
		// An edit of a merged pull request keeps its merge record unless opts replaces it.
		MergeBase: pr.MergeBase,
		MergeHead: pr.MergeHead,
		// An edit writes only the origin that its caller gives; homeForkPR writes the origin of a copy.
		Origin: opts.Origin,
	}
	subject := pr.Subject
	body := pr.Body
	state := pr.State

	if opts.State != nil {
		state = *opts.State
	}
	if opts.Draft != nil {
		createOpts.Draft = *opts.Draft
	}
	if opts.Base != nil {
		createOpts.Base = *opts.Base
	}
	if opts.BaseTip != nil {
		createOpts.BaseTip = *opts.BaseTip
	}
	if opts.Head != nil {
		createOpts.Head = *opts.Head
	}
	if opts.HeadTip != nil {
		createOpts.HeadTip = *opts.HeadTip
	}
	// A given depends-on or closes is a reference from a user; a carried one keeps the text of the message.
	given := CreatePROptions{}
	if opts.DependsOn != nil {
		given.DependsOn = *opts.DependsOn
	}
	if opts.Closes != nil {
		given.Closes = *opts.Closes
	}
	if err := resolvePRRefs(ws, &given, createOpts); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if opts.DependsOn != nil {
		createOpts.DependsOn = given.DependsOn
	}
	if opts.Closes != nil {
		createOpts.Closes = given.Closes
	}
	if opts.Reviewers != nil {
		createOpts.Reviewers = *opts.Reviewers
	}
	if opts.Labels != nil {
		createOpts.Labels = *opts.Labels
	}
	if opts.MergeBase != nil {
		createOpts.MergeBase = *opts.MergeBase
	}
	if opts.MergeHead != nil {
		createOpts.MergeHead = *opts.MergeHead
	}
	if opts.Subject != nil {
		subject = *opts.Subject
	}
	if opts.Body != nil {
		body = *opts.Body
	}

	// GITREVIEW.md 1.5: a state="merged" edit MUST carry merge-base and merge-head.
	if state == PRStateMerged {
		if createOpts.MergeBase == "" {
			return result.Err[PullRequest]("MERGE_INCOMPLETE",
				"cannot record state=merged without merge-base")
		}
		if createOpts.MergeHead == "" {
			return result.Err[PullRequest]("MERGE_INCOMPLETE",
				"cannot record state=merged without merge-head")
		}
	}

	// Normalize and localize refs before committing
	createOpts.Base = protocol.EnsureBranchRef(createOpts.Base)
	createOpts.Head = protocol.EnsureBranchRef(createOpts.Head)
	createOpts.Base = protocol.LocalizeRef(createOpts.Base, repoURL)
	createOpts.Head = protocol.LocalizeRef(createOpts.Head, repoURL)
	// A new base or head with no tip from the caller takes the tip of its new branch, as CreatePR does.
	if opts.Base != nil && opts.BaseTip == nil {
		createOpts.BaseTip = branchTipForAuthor(ws, createOpts.Base, repoURL)
	}
	if opts.Head != nil && opts.HeadTip == nil {
		createOpts.HeadTip = branchTipForAuthor(ws, createOpts.Head, repoURL)
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	refs := existing.References
	if opts.Attribution != nil {
		refs = append(append([]protocol.Ref{}, existing.References...), *opts.Attribution)
		createOpts.Accepts = opts.Attribution.Ref
	}
	content, err := buildPRContentWithState(subject, body, createOpts, canonicalRef, state, refs)
	if err != nil {
		return result.Err[PullRequest](result.InvalidArgument, err.Error())
	}

	if opts.AuthorTime.IsZero() {
		cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	}
	signing := gitmsg.SigningOf(ws, opts.Imported)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, AuthorTime: opts.AuthorTime, Signing: signing})
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}

	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[PullRequest]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[PullRequest]("GET_FAILED", err.Error())
	}
	return result.Ok(ReviewItemToPullRequest(*item))
}

// qualifiedBranchRef renders a base or head field of a message of repoURL as a reference that names its repository, the field as written when it names no branch.
func qualifiedBranchRef(ref string, repoURL protocol.RepoID) string {
	repo, branch := resolve.BranchTarget(ref, repoURL)
	if branch == "" || repo == "" {
		return ref
	}
	return protocol.CreateRef(protocol.RefTypeBranch, branch, repo, "")
}

// qualifiedCommitRefs renders each commit reference of a message of repoURL with the repository that resolve.RefKey reads, and keeps a text that names no commit.
func qualifiedCommitRefs(refs []string, repoURL protocol.RepoID) []string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref
		if key, ok := resolve.RefKey(ref, repoURL); ok {
			out[i] = protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, key.Branch)
		}
	}
	return out
}

// homeForkPR copies a fork-authored pull request onto the workspace review branch and returns its ref, or an error with INVALID_ARGUMENT for a value that the copy cannot write and COMMIT_FAILED else.
func homeForkPR(ws gitmsg.Workspace, prRef string, existing *ReviewItem, pr PullRequest) (string, *result.Error) {
	if existing.RepoURL == ws.RepoURL {
		return prRef, nil
	}
	// A repository adopts an original once (GITMSG.md 1.5); a later merge or close reuses the copy.
	if copied := adoptedPRCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
		return copied.Hash, nil
	}
	branch := ReviewBranch
	copyOpts := CreatePROptions{
		Base: protocol.LocalizeRef(qualifiedBranchRef(pr.Base, existing.RepoURL), ws.RepoURL),
		// The copy outlives the fork, so its head names the fork by URL.
		Head: protocol.LocalizeRef(qualifiedBranchRef(pr.Head, existing.RepoURL), ws.RepoURL),
		// The copy carries the source tips, so its diff pins to the same commits.
		BaseTip: pr.BaseTip,
		HeadTip: pr.HeadTip,
		// A relative reference of the original names an item of the fork, so the copy names the fork by URL.
		DependsOn: qualifiedCommitRefs(pr.DependsOn, existing.RepoURL),
		Closes:    qualifiedCommitRefs(pr.Closes, existing.RepoURL),
		Reviewers: pr.Reviewers,
		Origin:    existing.Origin,
		// The copy carries the original's full current state, so adopting changes nothing but the owner.
		Draft:     pr.IsDraft,
		Labels:    pr.Labels,
		MergeBase: pr.MergeBase,
		MergeHead: pr.MergeHead,
	}
	for i, ref := range copyOpts.Closes {
		copyOpts.Closes[i] = protocol.LocalizeRef(ref, ws.RepoURL)
	}
	forkRef := protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch)
	copyOpts.Adopts = forkRef
	refs := []protocol.Ref{{
		Ext:      "review",
		Author:   pr.Author.Name,
		Email:    pr.Author.Email,
		Time:     protocol.RefTime(pr.Timestamp),
		Ref:      forkRef,
		V:        "0.1.0",
		Fields:   map[string]string{"type": string(ItemTypePullRequest)},
		Metadata: protocol.QuoteContent(joinSubjectBody(pr.Subject, pr.Body)),
	}}
	content, err := buildPRContentWithState(pr.Subject, pr.Body, copyOpts, "", pr.State, refs)
	if err != nil {
		return "", &result.Error{Code: result.InvalidArgument, Message: "copy fork PR: " + err.Error()}
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return "", &result.Error{Code: "COMMIT_FAILED", Message: "copy fork PR: " + err.Error()}
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return "", &result.Error{Code: "COMMIT_FAILED", Message: "cache copied PR: " + err.Error()}
	}
	return hash, nil
}

// MergePR merges the head branch into the base branch, then updates PR state to merged.
func MergePR(ws gitmsg.Workspace, prRef string, strategy MergeStrategy) Result[PullRequest] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	userRef := prRef
	existing, prRef = throughAdoptedCopy(ws, existing, prRef)
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot merge: pull request is %s", pr.State))
	}
	if pr.IsDraft {
		return result.Err[PullRequest]("DRAFT_PR", "cannot merge: pull request is a draft")
	}

	// GITREVIEW.md 1.5 requires merge-base and merge-head, which a malformed ref cannot produce.
	baseRepo, baseName := resolve.BranchTarget(pr.Base, existing.RepoURL)
	if baseName == "" {
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			"cannot merge: base ref missing or not a branch ref")
	}
	if baseRepo != repoURL {
		return result.Err[PullRequest]("INVALID_TARGET", "cannot merge: pull request targets a different repository")
	}
	if !gitmsg.IsWorkspaceOrFork(ws, existing.RepoURL) {
		return result.Err[PullRequest]("NOT_A_FORK", notRegisteredMessage("merge", existing.RepoURL))
	}

	// A review config that cannot be read could hide require-review, so the merge refuses before any write.
	if _, err := gitmsg.ReadExtConfig(ws.Dir, "review"); err != nil {
		return result.Err[PullRequest]("CONFIG_ERROR", "cannot merge: "+err.Error())
	}
	// GITREVIEW.md 1.8 and 2: require-review makes an approving verdict a merge condition; the workspace is the repository of the pull request, so only a trusted repository gives a verdict.
	if GetReviewConfig(ws).RequireReview {
		feedback := feedbackForPR(ws, rowKeyOf(*existing).CommitKey, repoURL)
		if !feedback.Success {
			return result.ErrFrom[PullRequest](feedback.Error)
		}
		if !ComputeReviewSummary(ws, feedback.Data, repoURL, pr.Reviewers).IsApproved {
			return result.Err[PullRequest]("REVIEW_REQUIRED",
				"cannot merge: require-review is on and the pull request is not approved")
		}
		versions := GetPRVersions(ws, prRef)
		if !versions.Success {
			return result.ErrFrom[PullRequest](versions.Error)
		}
		// An approval counts only for the version that it reviewed; a stale change request keeps its block above.
		if stale := staleApprovers(ws, feedback.Data, repoURL, pr.Reviewers, versions.Data); len(stale) > 0 {
			return result.Err[PullRequest]("REVIEW_STALE",
				fmt.Sprintf("cannot merge: the approval of %s is of an older version of the code: each must approve again", strings.Join(stale, ", ")))
		}
	}

	// Enforce merge ordering: all depends-on targets must be merged first
	for _, depRef := range pr.DependsOn {
		depResult := getPR(ws, depRef)
		if !depResult.Success {
			return result.Err[PullRequest]("UNMET_DEPENDENCY",
				fmt.Sprintf("cannot merge: dependency %s not found", depRef))
		}
		if depResult.Data.State != PRStateMerged {
			return result.Err[PullRequest]("UNMET_DEPENDENCY",
				fmt.Sprintf("cannot merge: dependency \"%s\" is %s, merge it first", depResult.Data.Subject, depResult.Data.State))
		}
	}

	// The fast-forward and the adoption move a ref before a signed commit, so a key that cannot sign stops the merge here.
	if err := gitmsg.CheckSigning(ws); err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", "cannot merge: "+err.Error())
	}
	headSourceURL, headBranch := resolve.BranchTarget(pr.Head, existing.RepoURL)
	if headBranch == "" {
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			"cannot merge: head ref missing or not a branch ref")
	}
	mergeTip := ""
	if pr.HeadTip != "" {
		if mergeTip = recordedHeadTip(pr.HeadTip); mergeTip == "" {
			return result.Err[PullRequest]("HEAD_NOT_FOUND",
				fmt.Sprintf("cannot merge: head-tip %q is not a commit hash of 12 or more hex characters", pr.HeadTip))
		}
	}
	// The head is read as pr update records it, so a merge takes only the commit that the pull request records.
	headNow, err := resolveTipForWrite(ws, headSourceURL, headBranch)
	if err != nil {
		if isWorkspaceURL(ws, headSourceURL) {
			err = fmt.Errorf("branch %q not found locally", headBranch)
		}
		return result.Err[PullRequest]("HEAD_NOT_FOUND",
			fmt.Sprintf("cannot fetch head branch %q from %s: %s", headBranch, headSourceURL, err))
	}
	if mergeTip == "" {
		mergeTip = headNow
	} else if shortTip(headNow) != mergeTip {
		return headMovedError(ws, headSourceURL, headBranch, headNow, mergeTip, userRef)
	}
	// The temporary branch is written and deleted only when no branch of the user has its name.
	const tempHeadBranch = "_gitmsg-merge-tmp"
	if _, err := git.ReadRef(ws.Dir, "refs/heads/"+tempHeadBranch); err == nil {
		return result.Err[PullRequest]("MERGE_FAILED",
			fmt.Sprintf("cannot merge: the branch %s exists: rename or delete it, then run pr merge again", tempHeadBranch))
	}

	// The merge record is same-repo, so a fork pull request is adopted first.
	homedRef, herr := homeForkPR(ws, prRef, existing, pr)
	if herr != nil {
		return result.Err[PullRequest](herr.Code, herr.Message)
	}
	prRef = homedRef

	defer func() { _, _ = git.ExecGit(ws.Dir, []string{"branch", "-D", tempHeadBranch}) }()
	if err := commitIntoTemp(ws, headSourceURL, headBranch, mergeTip, tempHeadBranch); err != nil {
		return result.Err[PullRequest]("HEAD_NOT_FOUND",
			fmt.Sprintf("cannot fetch head branch %q from %s: %s", headBranch, headSourceURL, err))
	}
	headName := tempHeadBranch
	if _, err := git.ReadRef(ws.Dir, baseName); err != nil {
		return result.Err[PullRequest]("BASE_NOT_FOUND",
			fmt.Sprintf("base branch %q not found locally", baseName))
	}

	// Both fields are computed before the merge, so a failure here leaves nothing half merged.
	mergeBaseFull, err := git.GetMergeBase(ws.Dir, baseName, headName)
	if err != nil || mergeBaseFull == "" {
		errMsg := "no common ancestor"
		if err != nil {
			errMsg = err.Error()
		}
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			fmt.Sprintf("cannot compute merge-base for %s..%s: %s", baseName, headBranch, errMsg))
	}
	mergeHeadFull, err := git.ReadRef(ws.Dir, headName)
	if err != nil || mergeHeadFull == "" {
		errMsg := "ref not found"
		if err != nil {
			errMsg = err.Error()
		}
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			fmt.Sprintf("cannot resolve merge-head from %s: %s", headBranch, errMsg))
	}
	mergeBase := mergeBaseFull
	if len(mergeBase) > 12 {
		mergeBase = mergeBase[:12]
	}
	mergeHead := mergeHeadFull
	if len(mergeHead) > 12 {
		mergeHead = mergeHead[:12]
	}

	// Perform actual git merge of head into base
	var mergeErr error
	signing := gitmsg.SigningOf(ws, false)
	switch strategy {
	case MergeStrategySquash:
		_, mergeErr = git.SquashMerge(ws.Dir, baseName, headName, pr.Subject, signing)
	case MergeStrategyRebase:
		_, mergeErr = git.RebaseMerge(ws.Dir, baseName, headName, signing)
	case MergeStrategyMerge:
		_, mergeErr = git.ForceMerge(ws.Dir, baseName, headName, signing)
	default:
		_, mergeErr = git.MergeBranches(ws.Dir, baseName, headName, signing)
	}
	if mergeErr != nil {
		return result.Err[PullRequest]("MERGE_FAILED", mergeErr.Error())
	}

	merged := PRStateMerged
	opts := UpdatePROptions{
		State:     &merged,
		MergeBase: &mergeBase,
		MergeHead: &mergeHead,
	}
	// Capture branch tips at merge time
	if tip, err := git.ReadRef(ws.Dir, baseName); err == nil && len(tip) >= 12 {
		baseTip := tip[:12]
		opts.BaseTip = &baseTip
	}
	if tip, err := git.ReadRef(ws.Dir, headName); err == nil && len(tip) >= 12 {
		headTip := tip[:12]
		opts.HeadTip = &headTip
	}
	res := updatePR(ws, prRef, opts)
	if !res.Success {
		return res
	}
	// The ref outlives the temporary branch, so the merged range stays reconstructable (GITREVIEW.md 1.5).
	if err := git.WriteRef(ws.Dir, MergedHeadRefPrefix+protocol.RefHash(res.Data.ID), mergeHeadFull); err != nil {
		log.Warn("write merged head ref failed", "pr", res.Data.ID, "error", err)
	}

	// The caller's workspace sync keeps the pm rows this reads current.
	if len(res.Data.Closes) > 0 {
		for _, closeRef := range res.Data.Closes {
			closeResult := pm.CloseIssue(ws, closeRef)
			if !closeResult.Success {
				log.Warn("auto-close issue failed",
					"ref", closeRef,
					"code", closeResult.Error.Code,
					"error", closeResult.Error.Message)
			}
		}
	}

	// A dependent left naming the merged head is reported, not hidden: the merge stands.
	for _, failure := range retargetDependents(ws, res.Data) {
		log.Warn("retarget dependent pull request failed",
			"code", failure.Code, "error", failure.Message)
	}

	return result.Ok(markPullRequests(ws, []PullRequest{res.Data})[0])
}

// ClosePR sets a pull request's state to closed, adopting a fork pull request first.
func ClosePR(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	existing, prRef = throughAdoptedCopy(ws, existing, prRef)
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot close: pull request is %s", pr.State))
	}
	// The owner of the base closes a pull request, and the author closes the own one in its repository.
	if existing.RepoURL != repoURL && !TargetsRepository(pr.Base, existing.RepoURL, repoURL) {
		return result.Err[PullRequest]("INVALID_TARGET", "cannot close: pull request targets a different repository")
	}
	if !gitmsg.IsWorkspaceOrFork(ws, existing.RepoURL) {
		return result.Err[PullRequest]("NOT_A_FORK", notRegisteredMessage("close", existing.RepoURL))
	}
	homedRef, herr := homeForkPR(ws, prRef, existing, pr)
	if herr != nil {
		return result.Err[PullRequest](herr.Code, herr.Message)
	}
	closed := PRStateClosed
	return UpdatePR(ws, homedRef, UpdatePROptions{State: &closed})
}

// notRegisteredMessage names a pull request of a repository that is not a registered fork, and the command that registers it.
func notRegisteredMessage(verb string, repoURL protocol.RepoID) string {
	return fmt.Sprintf("cannot %s: %s is not a registered fork: run gitsocial fork add %s", verb, repoURL, repoURL)
}

// MarkReady removes the draft flag from a pull request.
func MarkReady(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[PullRequest]("INVALID_TARGET", "cannot mark a pull request owned by another repository as ready")
	}
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot mark ready: pull request is %s", pr.State))
	}
	if !pr.IsDraft {
		return result.Err[PullRequest]("NOT_DRAFT", "pull request is not a draft")
	}
	draft := false
	return UpdatePR(ws, prRef, UpdatePROptions{Draft: &draft})
}

// ConvertToDraft sets the draft flag on a pull request.
func ConvertToDraft(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[PullRequest]("INVALID_TARGET", "cannot convert a pull request owned by another repository to a draft")
	}
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot convert to draft: pull request is %s", pr.State))
	}
	if pr.IsDraft {
		return result.Err[PullRequest]("ALREADY_DRAFT", "pull request is already a draft")
	}
	draft := true
	return UpdatePR(ws, prRef, UpdatePROptions{Draft: &draft})
}

// UpdatePRTips records the current branch tips as a new version, or the pull request unchanged.
func UpdatePRTips(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	res := updatePRTips(ws, prRef)
	if res.Success {
		res.Data = markPullRequests(ws, []PullRequest{res.Data})[0]
	}
	return res
}

// updatePRTips is UpdatePRTips with no unpushed mark.
func updatePRTips(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	existing, prRef = throughAdoptedCopy(ws, existing, prRef)
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot update: pull request is %s", pr.State))
	}
	opts := UpdatePROptions{}
	if baseRepo, baseBranch := resolve.BranchTarget(pr.Base, existing.RepoURL); baseBranch != "" {
		tip, err := resolveTipForWrite(ws, baseRepo, baseBranch)
		if err != nil {
			return result.Err[PullRequest]("BASE_UNRESOLVED",
				fmt.Sprintf("cannot resolve base %q: %s", pr.Base, err))
		}
		if len(tip) >= 12 {
			baseTip := tip[:12]
			if baseTip != pr.BaseTip {
				opts.BaseTip = &baseTip
			}
		}
	}
	if headRepo, headBranch := resolve.BranchTarget(pr.Head, existing.RepoURL); headBranch != "" {
		tip, err := resolveTipForWrite(ws, headRepo, headBranch)
		if err != nil {
			return result.Err[PullRequest]("HEAD_UNRESOLVED",
				fmt.Sprintf("cannot resolve head %q: %s", pr.Head, err))
		}
		if len(tip) >= 12 {
			headTip := tip[:12]
			if headTip != pr.HeadTip {
				opts.HeadTip = &headTip
			}
		}
	}
	if opts.BaseTip == nil && opts.HeadTip == nil {
		return result.Ok(pr)
	}
	return updatePR(ws, prRef, opts)
}

// SyncPRBranch updates the head branch with changes from the base branch.
func SyncPRBranch(ws gitmsg.Workspace, prRef, strategy string) Result[PullRequest] {
	res := syncPRBranch(ws, prRef, strategy)
	if res.Success {
		res.Data = markPullRequests(ws, []PullRequest{res.Data})[0]
	}
	return res
}

// syncPRBranch is SyncPRBranch with no unpushed mark.
func syncPRBranch(ws gitmsg.Workspace, prRef, strategy string) Result[PullRequest] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot sync: pull request is %s", pr.State))
	}
	baseRepo, baseName := resolve.BranchTarget(pr.Base, existing.RepoURL)
	headSourceURL, headName := resolve.BranchTarget(pr.Head, existing.RepoURL)
	if baseName == "" || headName == "" {
		return result.Err[PullRequest]("INVALID_REFS", "base or head branch not set")
	}
	// Syncing moves a branch, so it is refused on a head this workspace does not own.
	if headSourceURL != repoURL {
		return result.Err[PullRequest]("INVALID_TARGET",
			fmt.Sprintf("cannot sync: head branch %q is in %s", headName, headSourceURL))
	}
	// Each strategy moves the head before the signed tips are recorded, a fast-forward also, so a key that cannot sign stops the sync here.
	if err := gitmsg.CheckSigning(ws); err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", "cannot sync: "+err.Error())
	}
	baseLabel := baseName
	if baseRepo != repoURL {
		tip, label, err := remoteBaseTip(ws, baseRepo, baseName)
		if err != nil {
			return result.Err[PullRequest]("BASE_UNRESOLVED", "cannot sync: "+err.Error())
		}
		// The temporary branch is written and deleted only when no branch of the user has its name.
		if _, err := git.ReadRef(ws.Dir, "refs/heads/"+syncBaseBranch); err == nil {
			return result.Err[PullRequest]("SYNC_FAILED",
				fmt.Sprintf("cannot sync: the branch %s exists: rename or delete it, then run pr sync again", syncBaseBranch))
		}
		if err := git.WriteRef(ws.Dir, "refs/heads/"+syncBaseBranch, tip); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", err.Error())
		}
		defer func() { _, _ = git.ExecGit(ws.Dir, []string{"branch", "-D", syncBaseBranch}) }()
		baseName, baseLabel = syncBaseBranch, label
	}
	switch strategy {
	case "merge":
		if _, err := git.MergeBranchesNamed(ws.Dir, headName, baseName, baseLabel, gitmsg.SigningOf(ws, false)); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", fmt.Sprintf("cannot merge %s into %s: %s", baseLabel, headName, err))
		}
	default:
		if _, err := git.RebaseBranch(ws.Dir, baseName, headName, gitmsg.SigningOf(ws, false)); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", fmt.Sprintf("cannot rebase %s on %s: %s", headName, baseLabel, err))
		}
	}
	return updatePRTips(ws, prRef)
}

// syncBaseBranch is the temporary branch that pr sync rebases on when the base is in a different repository.
const syncBaseBranch = "_gitmsg-sync-base"

// remoteBaseTip returns the tip of branch in the tracking ref of the git remote whose identity is repoURL, with the name <remote>/<branch> of that ref.
func remoteBaseTip(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) (string, string, error) {
	remote := findRemoteForURL(ws, repoURL).Name
	if remote == "" {
		return "", "", fmt.Errorf("no git remote has the base repository %s: run git remote add upstream %s", repoURL, repoURL)
	}
	tip, err := git.ReadRef(ws.Dir, "refs/remotes/"+remote+"/"+branch)
	if err != nil || tip == "" {
		return "", "", fmt.Errorf("base branch %q is not in refs/remotes/%s: run git fetch %s", branch, remote, remote)
	}
	return tip, remote + "/" + branch, nil
}

// RetractPR marks a pull request as retracted.
func RetractPR(ws gitmsg.Workspace, prRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract a pull request owned by another repository")
	}

	branch := ReviewBranch

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content, err := protocol.RetractionMessage("review", canonicalRef, nil, nil)
	if err != nil {
		return result.Err[bool](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}
	return result.Ok(true)
}

// ReviewBranch is the branch review content lives on; it is not configurable (GITREVIEW.md).
const ReviewBranch = "gitmsg/review"

// ReviewConfig holds review extension configuration.
type ReviewConfig struct {
	Version       string `json:"version"`
	RequireReview bool   `json:"require-review,omitempty"`
}

// SaveReviewConfig saves the review extension configuration.
func SaveReviewConfig(ws gitmsg.Workspace, config ReviewConfig) error {
	if config.Version == "" {
		config.Version = "0.1.0"
	}
	raw := map[string]interface{}{"version": config.Version}
	if config.RequireReview {
		raw["require-review"] = true
	}
	return gitmsg.WriteExtConfig(ws.Dir, "review", raw)
}

// GetReviewConfig reads the review extension configuration.
func GetReviewConfig(ws gitmsg.Workspace) ReviewConfig {
	configMap := gitmsg.ReadExtConfigOrNone(ws.Dir, "review")
	if configMap == nil {
		return ReviewConfig{}
	}
	var config ReviewConfig
	if v, ok := configMap["version"].(string); ok {
		config.Version = v
	}
	// A config written before booleans were typed holds the string "true".
	config.RequireReview = fmt.Sprint(configMap["require-review"]) == "true"
	return config
}

// commitIntoTemp points refs/heads/<tempBranch> at the full commit of tip, after a fetch of branch from the address of sourceURL when the workspace does not have that commit.
func commitIntoTemp(ws gitmsg.Workspace, sourceURL protocol.RepoID, branch, tip, tempBranch string) error {
	if !git.CommitExists(ws.Dir, tip) {
		refspec := fmt.Sprintf("+refs/heads/%s:refs/heads/%s", branch, tempBranch)
		if err := git.FetchRefspecFrom(ws.Dir, social.RepositoryAddress(ws, sourceURL), refspec); err != nil {
			return err
		}
	}
	full, err := git.ExecGit(ws.Dir, []string{"rev-parse", "--verify", tip + "^{commit}"})
	if err != nil {
		return fmt.Errorf("commit %s not found", shortTip(tip))
	}
	return git.WriteRef(ws.Dir, "refs/heads/"+tempBranch, strings.TrimSpace(full.Stdout))
}

// headMovedError refuses a merge whose head branch is not at the stored head-tip: a branch behind the tip is pushed or fetched, each other move is recorded by pr update.
func headMovedError(ws gitmsg.Workspace, headRepo protocol.RepoID, branch, branchTip, tip, userRef string) Result[PullRequest] {
	if HeadTipBehind(ws, branchTip, tip) {
		action := "fetch"
		if isWorkspaceURL(ws, headRepo) {
			action = "push or fetch"
		}
		return result.Err[PullRequest]("HEAD_MOVED",
			fmt.Sprintf("cannot merge: head %q on the remote is at %s, behind head-tip %s: %s the branch, then merge again",
				branch, shortTip(branchTip), tip, action))
	}
	return result.Err[PullRequest]("HEAD_MOVED",
		fmt.Sprintf("cannot merge: head %q is at %s, not at head-tip %s: run gitsocial review pr update %s first",
			branch, shortTip(branchTip), tip, userRef))
}

// shortTip returns the first 12 characters of a commit hash.
func shortTip(tip string) string {
	if len(tip) > 12 {
		return tip[:12]
	}
	return tip
}

// retargetDependents retargets open dependents onto the merged pull request's base and returns one error per failed edit.
func retargetDependents(ws gitmsg.Workspace, merged PullRequest) []*result.Error {
	var failures []*result.Error
	for _, dep := range getDependents(protocol.CommitKey{RepoURL: merged.Repository, Hash: protocol.RefHash(merged.ID)}) {
		if dep.State != PRStateOpen || dep.Base != merged.Head {
			continue
		}
		newBase := merged.Base
		res := updatePR(ws, dep.ID, UpdatePROptions{Base: &newBase})
		if !res.Success {
			failures = append(failures, &result.Error{
				Code:    res.Error.Code,
				Message: fmt.Sprintf("retarget %q onto %s: %s", dep.Subject, newBase, res.Error.Message),
				Details: dep.ID,
			})
			continue
		}
		log.Debug("auto-retarget dependent PR", "pr", dep.Subject, "new_base", newBase)
	}
	return failures
}

// endsError returns the error of a new pull request with no base or no head (GITREVIEW.md 1.2), or with a branch that no reference holds.
func endsError(opts CreatePROptions) error {
	if opts.Base == "" {
		return errors.New("field base is empty: give the target branch")
	}
	if opts.Head == "" {
		return errors.New("field head is empty: give the source branch")
	}
	if err := branchFieldError("base", opts.Base); err != nil {
		return err
	}
	return branchFieldError("head", opts.Head)
}

// givenBranchError returns the error of the base, then of the head, that an edit gives.
func givenBranchError(opts UpdatePROptions) error {
	if opts.Base != nil {
		if err := branchFieldError("base", *opts.Base); err != nil {
			return err
		}
	}
	if opts.Head != nil {
		return branchFieldError("head", *opts.Head)
	}
	return nil
}

// branchFieldError returns an error that names the field when a base or head value, as the branch reference that the writer stores, names no branch.
func branchFieldError(name, value string) error {
	if protocol.ParseRef(protocol.EnsureBranchRef(value)).Value == "" {
		return fmt.Errorf("field %s names no branch: remove each space, tab, line break or #", name)
	}
	return nil
}

// PullRequestMessage returns the message of a new open pull request from options whose references are in the header form, or the error of endsError; the forge import writes it too.
func PullRequestMessage(subject, body string, opts CreatePROptions) (string, error) {
	if err := endsError(opts); err != nil {
		return "", err
	}
	return buildPRContentWithState(subject, body, opts, "", PRStateOpen, nil)
}

// buildPRContentWithState builds a pull request's commit message with the given state and references.
func buildPRContentWithState(subject, body string, opts CreatePROptions, editsRef string, state PRState, refs []protocol.Ref) (string, error) {
	content := joinSubjectBody(subject, body)
	fields := map[string]string{
		"type":  string(ItemTypePullRequest),
		"state": string(state),
	}
	if opts.Draft {
		fields["draft"] = "true"
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if opts.Accepts != "" {
		fields["accepts"] = opts.Accepts
	}
	if opts.Adopts != "" {
		fields["adopts"] = opts.Adopts
	}
	if opts.Base != "" {
		fields["base"] = opts.Base
	}
	if len(opts.DependsOn) > 0 {
		fields["depends-on"] = strings.Join(opts.DependsOn, ",")
	}
	if len(opts.Closes) > 0 {
		fields["closes"] = strings.Join(opts.Closes, ",")
	}
	if opts.Head != "" {
		fields["head"] = opts.Head
	}
	if len(opts.Reviewers) > 0 {
		fields["reviewers"] = strings.Join(opts.Reviewers, ",")
	}
	if len(opts.Labels) > 0 {
		fields["labels"] = strings.Join(opts.Labels, ",")
	}
	if opts.BaseTip != "" {
		fields["base-tip"] = opts.BaseTip
	}
	if opts.HeadTip != "" {
		fields["head-tip"] = opts.HeadTip
	}
	if opts.MergeBase != "" {
		fields["merge-base"] = opts.MergeBase
	}
	if opts.MergeHead != "" {
		fields["merge-head"] = opts.MergeHead
	}
	protocol.ApplyOrigin(fields, opts.Origin)

	header := protocol.Header{
		Ext:        "review",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: prFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// cacheReviewFromCommit inserts a freshly written commit, its mentions and the review item it carries, and stores the signer key of a signed write.
func cacheReviewFromCommit(ws gitmsg.Workspace, row cache.RowKey, signing git.Signing) error {
	repoURL, hash, branch := row.RepoURL, row.Hash, row.Branch
	commit, err := git.GetCommit(ws.Dir, hash)
	if err != nil {
		return err
	}
	if commit == nil {
		return fmt.Errorf("commit not found: %s", hash)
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
	identity.StoreKeyOfWrite(ws.Dir, row.CommitKey, signing)

	msg := protocol.ParseMessage(commit.Message)
	notifications.MentionProcessor()(*commit, msg, repoURL, branch)
	if msg == nil || msg.Header.Ext != "review" {
		return nil
	}

	processReviewCommit(*commit, msg, repoURL, branch)
	return nil
}
