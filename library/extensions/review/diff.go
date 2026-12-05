// diff.go - Cross-repository diff resolution for pull requests
package review

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// DiffContext holds resolved parameters for git diff operations.
type DiffContext struct {
	DiffDir  string // git repo to run operations in (workspace or fork bare repo)
	Base     string // resolved git ref for base
	Head     string // resolved git ref for head
	LiveBase string // the base branch before the pin and the merge base; the behind count reads it
	Error    string // non-empty when diff resolution failed
}

var fetchedRefs sync.Map // "forkDir\x00remote\x00branch" → true

// ResolveDiffContext returns the workspace for a local pull request, or the fork bare repo it fetched both sides into.
func ResolveDiffContext(ws gitmsg.Workspace, cacheDir, baseRef, headRef string) DiffContext {
	baseParsed := protocol.ParseRef(baseRef)
	headParsed := protocol.ParseRef(headRef)
	baseLocal := baseParsed.Repository == ""
	headLocal := headParsed.Repository == ""
	// Refs matching the workspace URL are effectively local
	wsURL := ws.RepoURL
	if !baseLocal && baseParsed.Repository == wsURL {
		baseLocal = true
	}
	if !headLocal && headParsed.Repository == wsURL {
		headLocal = true
	}
	baseBranch := branchValue(baseParsed, baseRef)
	headBranch := branchValue(headParsed, headRef)
	if baseLocal && headLocal {
		return DiffContext{DiffDir: ws.Dir, Base: resolveLocalRef(ws, baseBranch), Head: resolveLocalRef(ws, headBranch)}
	}
	// One side is remote, so a fork bare repo keyed by the base repository holds both.
	forkKey := wsURL
	if !baseLocal {
		forkKey = baseParsed.Repository
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, forkKey)
	if err != nil {
		return DiffContext{DiffDir: ws.Dir, Base: baseBranch, Head: headBranch}
	}
	// Populate and read as a unit, so a repo whose borrowed objects went missing can be retried.
	resolve := func(forkDir string) (DiffContext, bool) {
		// An unreachable upstream, or a workspace with no address, leaves a local base on the borrowed workspace branch.
		var baseUpstream protocol.RepoID
		var baseAddress protocol.Address
		if !baseLocal {
			baseUpstream, baseAddress = baseParsed.Repository, social.RepositoryAddress(ws, baseParsed.Repository)
		} else if !headLocal && ws.Address != "" {
			baseUpstream, baseAddress = wsURL, ws.Address
		}
		// Git locks the config file for each remote that it adds, so the remotes are set before the parallel fetches.
		remoteErrs := make([]error, 2)
		if baseUpstream != "" {
			remoteErrs[0] = setUpstreamRemote(forkDir, baseUpstream, baseAddress, baseBranch)
		}
		if !headLocal {
			remoteErrs[1] = setUpstreamRemote(forkDir, headParsed.Repository, social.RepositoryAddress(ws, headParsed.Repository), headBranch)
		}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if baseLocal {
				errs[0] = lendWorkspaceBranch(ws, forkDir, baseBranch)
			}
			if baseUpstream != "" {
				errs[0] = errors.Join(errs[0], fetchFromUpstream(forkDir, baseUpstream, baseBranch, remoteErrs[0]))
			}
		}()
		go func() {
			defer wg.Done()
			if headLocal {
				errs[1] = lendWorkspaceBranch(ws, forkDir, headBranch)
			} else {
				errs[1] = fetchFromUpstream(forkDir, headParsed.Repository, headBranch, remoteErrs[1])
			}
		}()
		wg.Wait()
		ctx := DiffContext{DiffDir: forkDir}
		broken := storage.IsMissingObjectError(errors.Join(errs...))
		if baseLocal {
			ctx.Base = "refs/workspace/" + baseBranch
			if !headLocal {
				upstreamRef := fetch.ForkCodeRefPrefix + fetch.URLHash(wsURL) + "/" + baseBranch
				if _, err := git.ReadRef(forkDir, upstreamRef); err == nil {
					ctx.Base = upstreamRef
				}
			}
		} else {
			ctx.Base = fetch.ForkCodeRefPrefix + fetch.URLHash(baseParsed.Repository) + "/" + baseBranch
		}
		if headLocal {
			ctx.Head = "refs/workspace/" + headBranch
		} else {
			ctx.Head = fetch.ForkCodeRefPrefix + fetch.URLHash(headParsed.Repository) + "/" + headBranch
		}
		var missing []string
		if ok, objectMissing := refResolves(forkDir, ctx.Base); !ok {
			missing = append(missing, fmt.Sprintf("base branch %q", baseBranch))
			ctx.Base = ""
			broken = broken || objectMissing
		}
		if ok, objectMissing := refResolves(forkDir, ctx.Head); !ok {
			missing = append(missing, fmt.Sprintf("head branch %q", headBranch))
			ctx.Head = ""
			broken = broken || objectMissing
		}
		if len(missing) > 0 {
			ctx.Error = "cannot fetch " + strings.Join(missing, " and ")
		}
		return ctx, broken
	}
	ctx, broken := resolve(forkDir)
	if !broken {
		return ctx
	}
	// The borrower is a disposable cache, so a missing object rebuilds it and retries once.
	repaired, repairErr := storage.RepairForkRepository(cacheDir, forkKey)
	if repairErr != nil {
		log.Debug("fork repo repair failed", "dir", forkDir, "error", repairErr)
		return ctx
	}
	forgetFetchedRefs(forkDir)
	ctx, _ = resolve(repaired)
	return ctx
}

// refResolves reports whether a ref names an object the fork repo can read, and which half failed.
func refResolves(forkDir, ref string) (ok bool, objectMissing bool) {
	sha, err := git.ReadRef(forkDir, ref)
	if err != nil || sha == "" {
		return false, false
	}
	if _, err := git.ExecGit(forkDir, []string{"cat-file", "-e", sha}); err != nil {
		return false, true
	}
	return true, false
}

// forgetFetchedRefs drops a fork repo's memoized fetches, so a rebuilt repo is populated again.
func forgetFetchedRefs(forkDir string) {
	prefix := forkDir + "\x00"
	fetchedRefs.Range(func(key, _ any) bool {
		if name, ok := key.(string); ok && strings.HasPrefix(name, prefix) {
			fetchedRefs.Delete(key)
		}
		return true
	})
}

// resolveLocalRef resolves a branch name locally, falling back to its tracking ref.
func resolveLocalRef(ws gitmsg.Workspace, branch string) string {
	if _, err := git.ExecGit(ws.Dir, []string{"rev-parse", "--verify", "--quiet", branch}); err == nil {
		return branch
	}
	result, err := git.ExecGit(ws.Dir, []string{"for-each-ref", "--format=%(refname:short)", "refs/remotes/*/" + branch, "--count=1"})
	if err == nil && strings.TrimSpace(result.Stdout) != "" {
		return strings.TrimSpace(result.Stdout)
	}
	return branch
}

// branchValue extracts the branch name from a parsed ref or raw string.
func branchValue(parsed protocol.ParsedRef, raw string) string {
	if parsed.Type == protocol.RefTypeBranch {
		return parsed.Value
	}
	return raw
}

// setUpstreamRemote sets the remote of a repository to the address, unless the branch is fetched; the
// remote name hashes the identity, so it is stable across spellings.
func setUpstreamRemote(forkDir string, repoURL protocol.RepoID, address protocol.Address, branch string) error {
	if _, ok := fetchedRefs.Load(forkDir + "\x00" + string(repoURL) + "\x00" + branch); ok {
		return nil
	}
	if err := git.EnsureRemote(forkDir, "remote-"+fetch.URLHash(repoURL), address); err != nil {
		return fmt.Errorf("fork remote: %w", err)
	}
	return nil
}

// fetchFromUpstream fetches a branch into namespaced refs, from the remote that setUpstreamRemote set, or returns its error.
func fetchFromUpstream(forkDir string, repoURL protocol.RepoID, branch string, remoteErr error) error {
	if remoteErr != nil {
		return remoteErr
	}
	key := forkDir + "\x00" + string(repoURL) + "\x00" + branch
	if _, ok := fetchedRefs.Load(key); ok {
		return nil
	}
	hash := fetch.URLHash(repoURL)
	refspec := fmt.Sprintf("+refs/heads/%s:%s%s/%s", branch, fetch.ForkCodeRefPrefix, hash, branch)
	if _, err := git.ExecGit(forkDir, []string{"fetch", "remote-" + hash, refspec, "--no-tags"}); err != nil {
		return fmt.Errorf("fetch %s from %s: %w", branch, repoURL, err)
	}
	fetchedRefs.Store(key, true)
	return nil
}

// lendWorkspaceBranch makes a workspace branch resolvable in the fork repo.
func lendWorkspaceBranch(ws gitmsg.Workspace, forkDir, branch string) error {
	if storage.IsPartialClone(ws.Dir) {
		return fetchFromWorkspace(ws, forkDir, branch)
	}
	if err := storage.SetAlternate(forkDir, ws.Dir); err != nil {
		log.Debug("borrowing workspace objects failed, fetching instead", "workdir", ws.Dir, "error", err)
		return fetchFromWorkspace(ws, forkDir, branch)
	}
	tip := workspaceTip(ws, branch)
	if tip == "" {
		return fetchFromWorkspace(ws, forkDir, branch)
	}
	if _, err := git.ExecGit(forkDir, []string{"update-ref", "refs/workspace/" + branch, tip}); err != nil {
		return fmt.Errorf("write workspace ref %s: %w", branch, err)
	}
	return nil
}

// workspaceTip resolves a workspace branch to a full sha, or its tracking ref.
func workspaceTip(ws gitmsg.Workspace, branch string) string {
	for _, ref := range []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch} {
		result, err := git.ExecGit(ws.Dir, []string{"rev-parse", "--verify", "--quiet", ref})
		if err == nil && strings.TrimSpace(result.Stdout) != "" {
			return strings.TrimSpace(result.Stdout)
		}
	}
	return ""
}

// fetchFromWorkspace fetches a workspace branch into refs/workspace/, or its tracking ref.
func fetchFromWorkspace(ws gitmsg.Workspace, forkDir, branch string) error {
	key := forkDir + "\x00" + ws.Dir + "\x00" + branch
	if _, ok := fetchedRefs.Load(key); ok {
		return nil
	}
	refspec := fmt.Sprintf("+refs/heads/%s:refs/workspace/%s", branch, branch)
	if _, err := git.ExecGit(forkDir, []string{"fetch", ws.Dir, refspec, "--no-tags"}); err == nil {
		fetchedRefs.Store(key, true)
		return nil
	}
	refspec = fmt.Sprintf("+refs/remotes/origin/%s:refs/workspace/%s", branch, branch)
	if _, err := git.ExecGit(forkDir, []string{"fetch", ws.Dir, refspec, "--no-tags"}); err != nil {
		return fmt.Errorf("fetch %s from workspace: %w", branch, err)
	}
	fetchedRefs.Store(key, true)
	return nil
}

// ResolvePRDiff resolves the diff range for a pull request, in the repository that holds it.
func ResolvePRDiff(ws gitmsg.Workspace, cacheDir string, pr *PullRequest, commit string) DiffContext {
	baseRef, headRef := qualifyPRRefs(ws, pr)
	ctx := ResolveDiffContext(ws, cacheDir, baseRef, headRef)
	ctx.LiveBase = ctx.Base
	if commit != "" {
		diffDir := ctx.DiffDir
		if !git.CommitExists(diffDir, commit) {
			diffDir = ws.Dir
		}
		return DiffContext{DiffDir: diffDir, Base: commit + "^", Head: commit}
	}
	if pr.State == PRStateMerged {
		resolveMergedDiff(ws, &ctx, pr)
	} else {
		isForkPR := ctx.DiffDir != ws.Dir
		applyPinPolicy(ws, &ctx, pr, isForkPR)
	}
	if ctx.Base == "" || ctx.Head == "" {
		return ctx
	}
	if mb, err := git.GetMergeBase(ctx.DiffDir, ctx.Base, ctx.Head); err == nil {
		ctx.Base = mb
	}
	return ctx
}

// applyPinPolicy pins the diff to the pull request's stored tips, so it reads the same everywhere.
func applyPinPolicy(ws gitmsg.Workspace, ctx *DiffContext, pr *PullRequest, isForkPR bool) {
	if pr.HeadTip == "" {
		return
	}
	// A fork pull request resolves only in the fork bare repo.
	dirs := []string{ctx.DiffDir}
	if !isForkPR {
		dirs = append(dirs, ws.Dir)
	}
	// An imported pull request keeps the forge's tips, so its branches never stand in for them.
	if pr.Origin != nil {
		pinImportedTips(ctx, dirs, pr)
		return
	}
	if pr.BaseTip != "" {
		for _, diffDir := range dirs {
			if !git.CommitExists(diffDir, pr.BaseTip) {
				continue
			}
			if !git.CommitExists(diffDir, pr.HeadTip) {
				continue
			}
			ctx.Base = pr.BaseTip
			ctx.Head = pr.HeadTip
			ctx.DiffDir = diffDir
			return
		}
	}
	for _, diffDir := range dirs {
		if git.CommitExists(diffDir, pr.HeadTip) {
			ctx.Head = pr.HeadTip
			ctx.DiffDir = diffDir
			return
		}
	}
}

// pinImportedTips pins an imported pull request to its stored tips, or reports the commit it needs.
func pinImportedTips(ctx *DiffContext, dirs []string, pr *PullRequest) {
	for _, diffDir := range dirs {
		if !git.CommitExists(diffDir, pr.HeadTip) {
			continue
		}
		if pr.BaseTip != "" {
			if !git.CommitExists(diffDir, pr.BaseTip) {
				continue
			}
			ctx.Base = pr.BaseTip
		}
		ctx.Head = pr.HeadTip
		ctx.DiffDir = diffDir
		return
	}
	ctx.Base, ctx.Head = "", ""
	ctx.Error = missingTipError(dirs, pr)
}

// missingTipError names the stored tip no candidate repository holds, and the fetch that brings it.
func missingTipError(dirs []string, pr *PullRequest) string {
	missing := pr.HeadTip
	for _, diffDir := range dirs {
		if git.CommitExists(diffDir, pr.HeadTip) {
			missing = pr.BaseTip
			break
		}
	}
	return "commit " + missing + " is missing: run git fetch origin " + missing
}

// resolveMergedDiff resolves diff refs for merged PRs using stored merge-base/merge-head.
func resolveMergedDiff(ws gitmsg.Workspace, ctx *DiffContext, pr *PullRequest) {
	hash := protocol.ParseRef(pr.ID).Value
	info, err := GetStateChangeInfo(protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}, PRStateMerged)
	if err != nil {
		log.Debug("GetStateChangeInfo failed for merged PR", "hash", hash, "error", err)
		return
	}
	mBase, mHead := info.MergeBase, info.MergeHead
	if mBase == "" {
		mBase = pr.BaseTip
	}
	if mHead == "" {
		mHead = pr.HeadTip
	}
	if mBase == "" || mHead == "" {
		return
	}
	for _, diffDir := range []string{ws.Dir, ctx.DiffDir} {
		if !git.CommitExists(diffDir, mBase) {
			continue
		}
		if !git.CommitExists(diffDir, mHead) {
			continue
		}
		ctx.Base = mBase
		ctx.Head = mHead
		ctx.DiffDir = diffDir
		ctx.Error = ""
		return
	}
	log.Debug("could not resolve merged diff refs in any directory", "mergeBase", mBase, "mergeHead", mHead)
}

// qualifyPRRefs qualifies a pull request's relative refs with the repository that holds it.
func qualifyPRRefs(ws gitmsg.Workspace, pr *PullRequest) (baseRef, headRef string) {
	if pr.Repository == "" || pr.Repository == ws.RepoURL {
		return pr.Base, pr.Head
	}
	return qualifiedBranchRef(pr.Base, pr.Repository), qualifiedBranchRef(pr.Head, pr.Repository)
}
