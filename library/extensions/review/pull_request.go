// pull_request.go - Pull request creation and management
package review

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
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
	workdir := ws.Dir
	branch := gitmsg.GetExtBranch(workdir, "review")
	repoURL := gitmsg.ResolveRepoURL(workdir)
	opts.Base = protocol.EnsureBranchRef(opts.Base)
	opts.Head = protocol.EnsureBranchRef(opts.Head)
	opts.Base = protocol.LocalizeRef(opts.Base, repoURL)
	opts.Head = protocol.LocalizeRef(opts.Head, repoURL)
	if err := resolvePRRefs(ws, &opts); err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}

	// Auto-resolve branch tips if not already set
	addresses := gitmsg.ForkAddresses(workdir)
	if opts.BaseTip == "" {
		opts.BaseTip = branchTipForAuthor(ws, opts.Base, repoURL, addresses)
	}
	if opts.HeadTip == "" {
		opts.HeadTip = branchTipForAuthor(ws, opts.Head, repoURL, addresses)
	}

	if opts.Head != "" && opts.HeadTip == "" && !opts.AllowUnpublishedHead {
		return result.Err[PullRequest]("HEAD_NOT_FOUND",
			fmt.Sprintf("head branch %q is not on origin or in the workspace: push it first", opts.Head))
	}

	content := buildPRContentWithState(subject, body, opts, "", PRStateOpen, nil)
	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}); err != nil {
		return result.Err[PullRequest]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[PullRequest]("GET_FAILED", err.Error())
	}
	return result.Ok(ReviewItemToPullRequest(*item))
}

// branchTipForAuthor returns the 12-character tip of the branch that a base or head field of a message of repoURL names, read by resolveTipForAuthor, "" when it does not resolve.
func branchTipForAuthor(ws gitmsg.Workspace, ref, repoURL string, addresses map[string]string) string {
	repo, branch := resolve.BranchTarget(ref, repoURL)
	if tip, err := resolveTipForAuthor(ws, repo, branch, addresses); err == nil && len(tip) >= 12 {
		return tip[:12]
	}
	return ""
}

// resolvePRRefs rewrites closes and depends-on to the workspace-relative refs a header stores.
func resolvePRRefs(ws gitmsg.Workspace, opts *CreatePROptions) error {
	repoURL := ws.RepoURL
	closes, err := pm.ResolveHeaderRefs(ws, opts.Closes)
	if err != nil {
		return err
	}
	dependsOn := make([]string, 0, len(opts.DependsOn))
	for _, ref := range opts.DependsOn {
		resolved, err := protocol.HeaderRef(ref, repoURL, func(ref string) (string, error) {
			item, err := reviewItemByRef(ws, ref, true)
			if err != nil {
				return "", errors.New(notFoundMessage("pull request", ref, err))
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
	res := GetPR(ws, prRef)
	if !res.Success {
		return res
	}
	pr := res.Data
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
	if errors.Is(err, sql.ErrNoRows) {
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
	Attribution *protocol.Ref // a provenance reference, set by an acceptance and by nothing else
}

// UpdatePR edits an existing pull request using core versioning.
func UpdatePR(ws gitmsg.Workspace, prRef string, opts UpdatePROptions) Result[PullRequest] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}

	branch := gitmsg.GetExtBranch(workdir, "review")
	// A change to a registered fork's pull request lands on the workspace copy, adopting it first (GITMSG.md 1.5).
	if existing.RepoURL != repoURL {
		if copied := adoptedPRCopy(gitmsg.ReadWorkspace(workdir), rowKeyOf(*existing).CommitKey); copied != nil {
			existing = copied
		} else if adoptablePR(gitmsg.ReadWorkspace(workdir), existing) {
			hash, err := homeForkPR(ws, repoURL, prRef, existing, ReviewItemToPullRequest(*existing))
			if err != nil {
				return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
			}
			if existing, err = GetReviewItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash}); err != nil {
				return result.Err[PullRequest]("GET_FAILED", err.Error())
			}
		}
	}

	pr := ReviewItemToPullRequest(*existing)
	// A proposal is a message of the workspace, so an inherited relative branch names the repository of the item by URL.
	if existing.RepoURL != repoURL {
		pr.Base, pr.Head = qualifiedBranchRef(pr.Base, existing.RepoURL), qualifiedBranchRef(pr.Head, existing.RepoURL)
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
	}
	if opts.Origin != nil {
		createOpts.Origin = opts.Origin
	} else {
		createOpts.Origin = existing.Origin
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
	if err := resolvePRRefs(ws, &given); err != nil {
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
	addresses := gitmsg.ForkAddresses(workdir)
	if opts.Base != nil && opts.BaseTip == nil {
		createOpts.BaseTip = branchTipForAuthor(ws, createOpts.Base, repoURL, addresses)
	}
	if opts.Head != nil && opts.HeadTip == nil {
		createOpts.HeadTip = branchTipForAuthor(ws, createOpts.Head, repoURL, addresses)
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
	content := buildPRContentWithState(subject, body, createOpts, canonicalRef, state, refs)

	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}

	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}); err != nil {
		return result.Err[PullRequest]("CACHE_FAILED", err.Error())
	}

	item, err := GetReviewItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[PullRequest]("GET_FAILED", err.Error())
	}
	return result.Ok(ReviewItemToPullRequest(*item))
}

// qualifiedBranchRef renders a base or head field of a message of repoURL as a reference that names its repository, the field as written when it names no branch.
func qualifiedBranchRef(ref, repoURL string) string {
	repo, branch := resolve.BranchTarget(ref, repoURL)
	if branch == "" || repo == "" {
		return ref
	}
	return protocol.CreateRef(protocol.RefTypeBranch, branch, repo, "")
}

// homeForkPR copies a fork-authored pull request onto the workspace review branch and returns its ref.
func homeForkPR(ws gitmsg.Workspace, repoURL, prRef string, existing *ReviewItem, pr PullRequest) (string, error) {
	workdir := ws.Dir
	if existing.RepoURL == repoURL {
		return prRef, nil
	}
	// A repository adopts an original once (GITMSG.md 1.5); a later merge or close reuses the copy.
	if copied := adoptedPRCopy(gitmsg.Workspace{RepoURL: repoURL}, rowKeyOf(*existing).CommitKey); copied != nil {
		return copied.Hash, nil
	}
	branch := gitmsg.GetExtBranch(workdir, "review")
	copyOpts := CreatePROptions{
		Base: protocol.LocalizeRef(qualifiedBranchRef(pr.Base, existing.RepoURL), repoURL),
		// The copy outlives the fork, so its head names the fork by URL.
		Head: protocol.LocalizeRef(qualifiedBranchRef(pr.Head, existing.RepoURL), repoURL),
		// The copy carries the source tips, so its diff pins to the same commits.
		BaseTip:   pr.BaseTip,
		HeadTip:   pr.HeadTip,
		DependsOn: pr.DependsOn,
		Closes:    pr.Closes,
		Reviewers: pr.Reviewers,
		Origin:    existing.Origin,
		// The copy carries the original's full current state, so adopting changes nothing but the owner.
		Draft:     pr.IsDraft,
		Labels:    pr.Labels,
		MergeBase: pr.MergeBase,
		MergeHead: pr.MergeHead,
	}
	for i, ref := range copyOpts.Closes {
		copyOpts.Closes[i] = protocol.LocalizeRef(ref, repoURL)
	}
	forkRef := protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch)
	copyOpts.Adopts = forkRef
	refs := []protocol.Ref{{
		Ext:      "review",
		Author:   pr.Author.Name,
		Email:    pr.Author.Email,
		Time:     pr.Timestamp.Format(time.RFC3339),
		Ref:      forkRef,
		V:        "0.1.0",
		Fields:   map[string]string{"type": string(ItemTypePullRequest)},
		Metadata: protocol.QuoteContent(joinSubjectBody(pr.Subject, pr.Body)),
	}}
	content := buildPRContentWithState(pr.Subject, pr.Body, copyOpts, "", pr.State, refs)
	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return "", fmt.Errorf("copy fork PR: %w", err)
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}); err != nil {
		return "", fmt.Errorf("cache copied PR: %w", err)
	}
	return hash, nil
}

// MergePR merges the head branch into the base branch, then updates PR state to merged.
func MergePR(ws gitmsg.Workspace, prRef string, strategy MergeStrategy) Result[PullRequest] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	existing, prRef = throughAdoptedCopy(gitmsg.ReadWorkspace(workdir), existing, prRef)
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
	if !RegisteredRepository(gitmsg.ReadWorkspace(workdir), existing.RepoURL) {
		return result.Err[PullRequest]("NOT_A_FORK", notRegisteredMessage("merge", existing.RepoURL))
	}

	// GITREVIEW.md 1.8 and 2: require-review makes an approving verdict a merge condition; the workspace is the repository of the pull request, so only a trusted repository gives a verdict.
	if GetReviewConfig(ws).RequireReview {
		trusted := TrustedRepositories(ws)
		feedback := feedbackForPR(gitmsg.Workspace{RepoURL: trusted[0], Forks: trusted[1:]}, rowKeyOf(*existing).CommitKey, repoURL)
		if !feedback.Success {
			return result.ErrFrom[PullRequest](feedback.Error)
		}
		if !ComputeReviewSummary(gitmsg.Workspace{RepoURL: trusted[0], Forks: trusted[1:]}, feedback.Data, repoURL, pr.Reviewers).IsApproved {
			return result.Err[PullRequest]("REVIEW_REQUIRED",
				"cannot merge: require-review is on and the pull request is not approved")
		}
	}

	// Enforce merge ordering: all depends-on targets must be merged first
	for _, depRef := range pr.DependsOn {
		depResult := GetPR(ws, depRef)
		if !depResult.Success {
			return result.Err[PullRequest]("UNMET_DEPENDENCY",
				fmt.Sprintf("cannot merge: dependency %s not found", depRef))
		}
		if depResult.Data.State != PRStateMerged {
			return result.Err[PullRequest]("UNMET_DEPENDENCY",
				fmt.Sprintf("cannot merge: dependency \"%s\" is %s, merge it first", depResult.Data.Subject, depResult.Data.State))
		}
	}

	// The merge record is same-repo, so a fork pull request is adopted first.
	homedRef, err := homeForkPR(ws, repoURL, prRef, existing, pr)
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}
	prRef = homedRef

	// Snapshot merge-base and head hash before the merge (lost after FF merge)
	headSourceURL, headBranch := resolve.BranchTarget(pr.Head, existing.RepoURL)
	if headBranch == "" {
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			"cannot merge: head ref missing or not a branch ref")
	}

	// The head lands in a temporary branch, so the merge reads one ref shape on both paths.
	const tempHeadBranch = "_gitmsg-merge-tmp"
	if err := fetchHeadIntoTemp(ws, headSourceURL, headBranch, tempHeadBranch); err != nil {
		return result.Err[PullRequest]("HEAD_NOT_FOUND",
			fmt.Sprintf("cannot fetch head branch %q from %s: %s", headBranch, headSourceURL, err))
	}
	defer func() { _, _ = git.ExecGit(workdir, []string{"branch", "-D", tempHeadBranch}) }()
	headName := tempHeadBranch
	if _, err := git.ReadRef(workdir, baseName); err != nil {
		return result.Err[PullRequest]("BASE_NOT_FOUND",
			fmt.Sprintf("base branch %q not found locally", baseName))
	}

	// Both fields are computed before the merge, so a failure here leaves nothing half merged.
	mergeBaseFull, err := git.GetMergeBase(workdir, baseName, headName)
	if err != nil || mergeBaseFull == "" {
		errMsg := "no common ancestor"
		if err != nil {
			errMsg = err.Error()
		}
		return result.Err[PullRequest]("MERGE_INCOMPLETE",
			fmt.Sprintf("cannot compute merge-base for %s..%s: %s", baseName, headBranch, errMsg))
	}
	mergeHeadFull, err := git.ReadRef(workdir, headName)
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
	switch strategy {
	case MergeStrategySquash:
		_, mergeErr = git.SquashMerge(workdir, baseName, headName, pr.Subject)
	case MergeStrategyRebase:
		_, mergeErr = git.RebaseMerge(workdir, baseName, headName)
	case MergeStrategyMerge:
		_, mergeErr = git.ForceMerge(workdir, baseName, headName)
	default:
		_, mergeErr = git.MergeBranches(workdir, baseName, headName)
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
	if tip, err := git.ReadRef(workdir, baseName); err == nil && len(tip) >= 12 {
		baseTip := tip[:12]
		opts.BaseTip = &baseTip
	}
	if tip, err := git.ReadRef(workdir, headName); err == nil && len(tip) >= 12 {
		headTip := tip[:12]
		opts.HeadTip = &headTip
	}
	res := UpdatePR(ws, prRef, opts)
	if !res.Success {
		return res
	}
	// The ref outlives the temporary branch, so the merged range stays reconstructable (GITREVIEW.md 1.5).
	if err := git.WriteRef(workdir, MergedHeadRefPrefix+protocol.RefHash(res.Data.ID), mergeHeadFull); err != nil {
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

	return res
}

// ClosePR sets a pull request's state to closed, adopting a fork pull request first.
func ClosePR(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	existing, prRef = throughAdoptedCopy(gitmsg.ReadWorkspace(workdir), existing, prRef)
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot close: pull request is %s", pr.State))
	}
	// The owner of the base closes a pull request, and the author closes the own one in its repository.
	if existing.RepoURL != repoURL && !TargetsRepository(pr.Base, existing.RepoURL, repoURL) {
		return result.Err[PullRequest]("INVALID_TARGET", "cannot close: pull request targets a different repository")
	}
	if !RegisteredRepository(gitmsg.ReadWorkspace(workdir), existing.RepoURL) {
		return result.Err[PullRequest]("NOT_A_FORK", notRegisteredMessage("close", existing.RepoURL))
	}
	homedRef, err := homeForkPR(ws, repoURL, prRef, existing, pr)
	if err != nil {
		return result.Err[PullRequest]("COMMIT_FAILED", err.Error())
	}
	closed := PRStateClosed
	return UpdatePR(ws, homedRef, UpdatePROptions{State: &closed})
}

// notRegisteredMessage names a pull request of a repository that is not a registered fork, and the command that registers it.
func notRegisteredMessage(verb, repoURL string) string {
	return fmt.Sprintf("cannot %s: %s is not a registered fork: run gitsocial fork add %s", verb, repoURL, repoURL)
}

// MarkReady removes the draft flag from a pull request.
func MarkReady(ws gitmsg.Workspace, prRef string) Result[PullRequest] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[PullRequest]("NOT_AUTHOR", "cannot mark ready: a pull request's draft state is the author's to set")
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
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[PullRequest]("NOT_AUTHOR", "cannot convert to draft: a pull request's draft state is the author's to set")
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
	workdir := ws.Dir
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[PullRequest]("NOT_FOUND", err.Error())
	}
	existing, prRef = throughAdoptedCopy(gitmsg.ReadWorkspace(workdir), existing, prRef)
	pr := ReviewItemToPullRequest(*existing)
	if pr.State != PRStateOpen {
		return result.Err[PullRequest]("INVALID_STATE", fmt.Sprintf("cannot update: pull request is %s", pr.State))
	}
	opts := UpdatePROptions{}
	addresses := gitmsg.ForkAddresses(workdir)
	if baseRepo, baseBranch := resolve.BranchTarget(pr.Base, existing.RepoURL); baseBranch != "" {
		tip, err := resolveTipForWrite(ws, baseRepo, baseBranch, addresses)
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
		tip, err := resolveTipForWrite(ws, headRepo, headBranch, addresses)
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
	return UpdatePR(ws, prRef, opts)
}

// SyncPRBranch updates the head branch with changes from the base branch.
func SyncPRBranch(ws gitmsg.Workspace, prRef, strategy string) Result[PullRequest] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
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
	baseLabel := baseName
	if baseRepo != repoURL {
		tip, label, err := remoteBaseTip(ws, baseRepo, baseName)
		if err != nil {
			return result.Err[PullRequest]("BASE_UNRESOLVED", "cannot sync: "+err.Error())
		}
		// The temporary branch is written and deleted only when no branch of the user has its name.
		if _, err := git.ReadRef(workdir, "refs/heads/"+syncBaseBranch); err == nil {
			return result.Err[PullRequest]("SYNC_FAILED",
				fmt.Sprintf("cannot sync: the branch %s exists: rename or delete it, then run pr sync again", syncBaseBranch))
		}
		if err := git.WriteRef(workdir, "refs/heads/"+syncBaseBranch, tip); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", err.Error())
		}
		defer func() { _, _ = git.ExecGit(workdir, []string{"branch", "-D", syncBaseBranch}) }()
		baseName, baseLabel = syncBaseBranch, label
	}
	switch strategy {
	case "merge":
		if _, err := git.MergeBranchesNamed(workdir, headName, baseName, baseLabel); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", fmt.Sprintf("cannot merge %s into %s: %s", baseLabel, headName, err))
		}
	default:
		if _, err := git.RebaseBranch(workdir, baseName, headName); err != nil {
			return result.Err[PullRequest]("SYNC_FAILED", fmt.Sprintf("cannot rebase %s on %s: %s", headName, baseLabel, err))
		}
	}
	return UpdatePRTips(ws, prRef)
}

// syncBaseBranch is the temporary branch that pr sync rebases on when the base is in a different repository.
const syncBaseBranch = "_gitmsg-sync-base"

// remoteBaseTip returns the tip of branch in the tracking ref of the git remote whose identity is repoURL, with the name <remote>/<branch> of that ref.
func remoteBaseTip(ws gitmsg.Workspace, repoURL, branch string) (string, string, error) {
	workdir := ws.Dir
	remote := findRemoteForURL(ws, repoURL)
	if remote == "" {
		return "", "", fmt.Errorf("no git remote has the base repository %s: run git remote add upstream %s", repoURL, repoURL)
	}
	tip, err := git.ReadRef(workdir, "refs/remotes/"+remote+"/"+branch)
	if err != nil || tip == "" {
		return "", "", fmt.Errorf("base branch %q is not in refs/remotes/%s: run git fetch %s", branch, remote, remote)
	}
	return tip, remote + "/" + branch, nil
}

// RetractPR marks a pull request as retracted.
func RetractPR(ws gitmsg.Workspace, prRef string) Result[bool] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pullRequestItem(ws, prRef, true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", err.Error())
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("NOT_AUTHOR", "cannot retract: only the author can retract their pull request")
	}

	branch := gitmsg.GetExtBranch(workdir, "review")

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content := buildRetractContent(canonicalRef)

	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReviewFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}); err != nil {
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
	workdir := ws.Dir
	if config.Version == "" {
		config.Version = "0.1.0"
	}
	raw := map[string]interface{}{"version": config.Version}
	if config.RequireReview {
		raw["require-review"] = true
	}
	return gitmsg.WriteExtConfig(workdir, "review", raw)
}

// GetReviewConfig reads the review extension configuration.
func GetReviewConfig(ws gitmsg.Workspace) ReviewConfig {
	workdir := ws.Dir
	configMap, err := gitmsg.ReadExtConfig(workdir, "review")
	if err != nil || configMap == nil {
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

// fetchHeadIntoTemp points refs/heads/<tempBranch> at branch's tip on sourceURL.
func fetchHeadIntoTemp(ws gitmsg.Workspace, sourceURL, branch, tempBranch string) error {
	workdir := ws.Dir
	normalized := protocol.NormalizeURL(sourceURL)
	if remoteName := findRemoteForURL(ws, normalized); remoteName != "" {
		// The data is already local, so the tracking ref is copied, or the local branch.
		if tip, err := git.ReadRef(workdir, "refs/remotes/"+remoteName+"/"+branch); err == nil && tip != "" {
			return git.WriteRef(workdir, "refs/heads/"+tempBranch, tip)
		}
		if tip, err := git.ReadRef(workdir, branch); err == nil && tip != "" {
			return git.WriteRef(workdir, "refs/heads/"+tempBranch, tip)
		}
		return fmt.Errorf("branch %q not found locally", branch)
	}
	refspec := fmt.Sprintf("+refs/heads/%s:refs/heads/%s", branch, tempBranch)
	_, err := git.ExecGit(workdir, []string{"fetch", sourceURL, refspec, "--no-tags"})
	return err
}

// retargetDependents retargets open dependents onto the merged pull request's base and returns one error per failed edit.
func retargetDependents(ws gitmsg.Workspace, merged PullRequest) []*result.Error {
	var failures []*result.Error
	for _, dep := range getDependents(protocol.CommitKey{RepoURL: merged.Repository, Hash: protocol.RefHash(merged.ID)}) {
		if dep.State != PRStateOpen || dep.Base != merged.Head {
			continue
		}
		newBase := merged.Base
		res := UpdatePR(ws, dep.ID, UpdatePROptions{Base: &newBase})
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

// buildPRContentWithState builds a pull request's commit message with the given state and references.
func buildPRContentWithState(subject, body string, opts CreatePROptions, editsRef string, state PRState, refs []protocol.Ref) string {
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

// buildRetractContent builds the commit message that retracts a pull request.
func buildRetractContent(editsRef string) string {
	header := protocol.Header{
		Ext: "review",
		V:   "0.1.0",
		Fields: map[string]string{
			"edits":     editsRef,
			"retracted": "true",
		},
	}
	return protocol.FormatMessage("", header, nil)
}

// cacheReviewFromCommit inserts the review item a freshly written commit carries.
func cacheReviewFromCommit(ws gitmsg.Workspace, row cache.RowKey) error {
	workdir := ws.Dir
	repoURL, hash, branch := row.RepoURL, row.Hash, row.Branch
	commit, err := git.GetCommit(workdir, hash)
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

	msg := protocol.ParseMessage(commit.Message)
	if msg == nil || msg.Header.Ext != "review" {
		return nil
	}

	processReviewCommit(*commit, msg, repoURL, branch)
	return nil
}
