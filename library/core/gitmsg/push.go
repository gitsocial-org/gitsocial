// push.go - Push operations for branches and refs to remote
package gitmsg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// pushTimeout bounds git invocations that transfer objects over the network.
// The default ExecGit timeout (30s) is sized for local plumbing and kills a
// large transfer mid-flight (an empty-bucket bootstrap pushes the full
// history); 15 minutes matches the clone path's allowance.
const pushTimeout = 15 * time.Minute

// transfer holds what one transfer tells git and the helper: more defers the bucket maintenance, noSite stops the site hook, env adds environment entries, and hookOut gets the stdout of git, which holds what a pre-push hook prints.
type transfer struct {
	more, noSite bool
	env          []string
	hookOut      io.Writer
}

// execGitTransfer runs a network-transfer git command (push/fetch) under
// pushTimeout instead of the default short timeout.
func execGitTransfer(workdir string, args []string, t transfer) (*git.ExecResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
	defer cancel()
	// The s3 remote helper reports its own progress on stderr (object upload, ref
	// writes, post-push maintenance), and a bucket push spends minutes there. Pass
	// our stderr through so that work is visible as it happens rather than being
	// captured and dropped on success. The pushes themselves run --quiet so what
	// comes through is the helper's progress, the stderr of a hook and any real failure, not git's
	// per-ref listing: a repo with one state ref per fork would otherwise print
	// hundreds of "[new reference]" lines over the top of it.
	extra := slices.Clone(t.env)
	// more means a later transfer surely sends a ref, so defer the helper's bucket maintenance.
	if t.more {
		extra = append(extra, git.DeferMaintenanceEnv+"=1")
	}
	// A command line value wins over a GIT_CONFIG_COUNT pair, so --no-site holds under serve too.
	if t.noSite {
		args = append([]string{"-c", "gitsocial.pushSite=false"}, args...)
	}
	return git.ExecGitTransferContext(ctx, workdir, args, os.Stderr, t.hookOut, extra...)
}

type PushResult struct {
	Commits     int    `json:"commits"`
	CodeCommits int    `json:"codeCommits"`
	Refs        int    `json:"refs"`
	Tags        int    `json:"tags"`
	AllBranches int    `json:"allBranches"`
	Remote      string `json:"remote"`
	RemoteURL   string `json:"remoteUrl"`
}

type PushPreview struct {
	Branches []BranchPushCount `json:"branches"`
	Code     []BranchPushCount `json:"code,omitempty"`
	// All lists local non-gitmsg branches that --all-branches publishes beyond the
	// reason-based set (default/PR-head branches already in Code). Empty unless
	// --all-branches was requested. Surfaced so dry-run and the TUI prompt name them.
	All  []string `json:"all,omitempty"`
	Refs int      `json:"refs"`
}

type BranchPushCount struct {
	Branch  string `json:"branch"`
	Commits int    `json:"commits"`
}

// TotalCommits returns the total number of unpushed commits across all branches.
func (p *PushPreview) TotalCommits() int {
	n := 0
	for _, b := range p.Branches {
		n += b.Commits
	}
	return n
}

// GetPushPreview enumerates branches and refs that would be pushed without
// touching the remote. Mirrors the validation and counting of PushWithProgress
// so the breakdown matches what the push does. codeBranches maps workspace
// code branches (open PR heads, the default branch, a branch sent by its tip) to
// their unpushed-commit counts, which can be 0; callers resolve it (client.Push)
// because this package can't depend on extensions. remote is the target to
// count against; "" resolves via git.PushRemote.
//
// Note: a preview can be empty even when a push would still publish new/moved
// tags — git keeps no remote tag-tracking state, so tags are uncountable
// offline. Callers must therefore still offer a push on an empty preview;
// PushWithProgress runs the tags push unconditionally.
//
// allBranches expands the set to every local non-gitmsg branch (refs/heads/*),
// beyond the reason-based codeBranches: those extras land in preview.All so the
// dry-run and TUI prompt can name them.
func GetPushPreview(workdir string, codeBranches map[string]int, remote string, allBranches bool) (*PushPreview, error) {
	preview := &PushPreview{}
	if remote == "" {
		remote = git.PushRemote(workdir)
	}

	for _, branch := range GetExtBranches(workdir) {
		err := git.ValidatePushPreconditions(workdir, remote, branch)
		if err != nil {
			if errors.Is(err, git.ErrDetachedHead) || errors.Is(err, git.ErrGitRemote) {
				return nil, err
			}
			if !errors.Is(err, git.ErrDiverged) {
				continue
			}
		}
		counts, err := GetUnpushedCounts(workdir, branch, remote)
		if err != nil || counts.Posts == 0 {
			continue
		}
		preview.Branches = append(preview.Branches, BranchPushCount{Branch: branch, Commits: counts.Posts})
	}

	localRefs, err := getLocalGitMsgRefs(workdir)
	if err == nil && len(localRefs) > 0 {
		remoteRefs, err := getRemoteGitMsgRefs(workdir, remote)
		if err != nil {
			remoteRefs = make(map[string]string)
		}
		for ref, localHash := range localRefs {
			if remoteHash, exists := remoteRefs[ref]; !exists || localHash != remoteHash {
				preview.Refs++
			}
		}
	}

	names := make([]string, 0, len(codeBranches))
	for b := range codeBranches {
		names = append(names, b)
	}
	sort.Strings(names)
	for _, b := range names {
		preview.Code = append(preview.Code, BranchPushCount{Branch: b, Commits: codeBranches[b]})
	}

	if allBranches {
		preview.All = extraAllBranches(workdir, codeBranches)
	}

	return preview, nil
}

// extraAllBranches returns local non-gitmsg branches that --all-branches publishes beyond
// the reason-based code set (already covered by codeBranches). Sorted for a
// stable preview.
func extraAllBranches(workdir string, codeBranches map[string]int) []string {
	locals, err := git.ListLocalBranches(workdir)
	if err != nil {
		return nil
	}
	extra := make([]string, 0, len(locals))
	for _, b := range locals {
		if _, already := codeBranches[b]; already {
			continue
		}
		extra = append(extra, b)
	}
	sort.Strings(extra)
	return extra
}

// PushBranchProgress reports which branch is being pushed and its position in
// the batch (done, total), for a coarse per-branch UI indicator (the TUI status
// line). It is called just before each branch's push. nil = no reporting.
// The object/site-shard granularity below the branch push lives in the git
// remote helper's stderr (see core/objstore), which git relays to the terminal;
// callers that go through a subprocess (`gitsocial push`, `git push`) see that
// directly, so this callback stays coarse on purpose.
type PushBranchProgress func(branch string, done, total int)

// PushWithProgress pushes the code branches, the extension branches, the gitmsg refs and the tags to remote ("" is git.PushRemote), reports each branch to onBranch, and copies what a pre-push hook prints to hookOut, nil for none; each entry of codeBranches must send a ref, because an earlier transfer defers the bucket maintenance to it.
func PushWithProgress(workdir string, dryRun bool, codeBranches map[string]int, remote string, allBranches, force, noSite bool, onBranch PushBranchProgress, hookOut io.Writer) (*PushResult, error) {
	if remote == "" {
		remote = git.PushRemote(workdir)
	}
	preview, err := GetPushPreview(workdir, codeBranches, remote, allBranches)
	if err != nil {
		return nil, err
	}
	result := &PushResult{Refs: preview.Refs, Remote: remote, RemoteURL: protocol.WithoutUserInformation(git.PushURL(workdir, remote))}

	// One coarse step per branch push plus the tags push and, when state refs
	// have moved, the refs/gitmsg/* push.
	total := len(preview.Code) + len(preview.All) + len(preview.Branches) + 1
	if preview.Refs > 0 {
		total++
	}
	// A transfer defers only to a later one that surely sends a ref: git starts no helper push for a transfer that sends none, and the tags cannot be known offline.
	lastSure := len(preview.Code)
	for i, branch := range preview.All {
		if BranchSends(workdir, remote, branch) {
			lastSure = len(preview.Code) + i + 1
		}
	}
	if preview.Refs > 0 || len(preview.Branches) > 0 {
		lastSure = total
	}
	done := 0
	next := func() transfer { return transfer{more: done < lastSure, noSite: noSite, hookOut: hookOut} }
	step := func(branch string) {
		done++
		if onBranch != nil {
			onBranch(branch, done, total)
		}
	}

	for _, bp := range preview.Code {
		result.CodeCommits += bp.Commits
		step(bp.Branch)
		if !dryRun {
			if _, err := execGitTransfer(workdir, pushArgs(remote, git.BranchRef(workdir, bp.Branch), force), next()); err != nil {
				return nil, wrapCodePushError(remote, bp.Branch, err)
			}
		}
	}

	// --all-branches: publish every remaining local branch. Plain push, no auto-merge —
	// a non-FF here is reported per-branch (rebased/diverged branch), same rule
	// as code branches; the user reconciles explicitly.
	for _, branch := range preview.All {
		result.AllBranches++
		step(branch)
		if !dryRun {
			if _, err := execGitTransfer(workdir, pushArgs(remote, branch, force), next()); err != nil {
				return nil, wrapCodePushError(remote, branch, err)
			}
		}
	}

	step("tags")
	tags, err := pushTags(workdir, remote, dryRun, force, next())
	if err != nil {
		return nil, err
	}
	result.Tags = tags

	for _, bp := range preview.Branches {
		result.Commits += bp.Commits
		step(bp.Branch)
		if !dryRun {
			if err := pushExtBranch(workdir, remote, bp.Branch, force, next()); err != nil {
				return nil, fmt.Errorf("push %s: %w", bp.Branch, err)
			}
		}
	}

	if preview.Refs > 0 {
		step("refs/gitmsg/*")
		if !dryRun {
			if _, err := execGitTransfer(workdir, pushArgs(remote, "refs/gitmsg/*:refs/gitmsg/*", force), next()); err != nil {
				return nil, wrapStateRefPushError(workdir, remote, err)
			}
			// The just-pushed state refs now match the remote; mirror them into the
			// remote-tracking namespace so the next offline push preview doesn't
			// re-report them as unpushed before the following fetch.
			mirrorGitMsgRefsToTracking(workdir, remote)
		}
	}

	return result, nil
}

// BranchSends reports whether a push of branch sends a ref: its tip differs from the tracking ref of remote, or that ref is absent.
func BranchSends(workdir, remote, branch string) bool {
	tip := fullHash(workdir, "refs/heads/"+branch)
	return tip != "" && tip != fullHash(workdir, "refs/remotes/"+remote+"/"+branch)
}

// pushArgs returns the arguments of a quiet push of refspec to remote, forced when force is set.
func pushArgs(remote, refspec string, force bool) []string {
	if force {
		return []string{"push", "--quiet", "--force", remote, refspec}
	}
	return []string{"push", "--quiet", remote, refspec}
}

// pushExtBranch pushes an extension branch: forced it replaces the remote branch and writes nothing to the workspace, otherwise a diverged branch merges first.
func pushExtBranch(workdir, remote, branch string, force bool, t transfer) error {
	if !force {
		return pushBranchWithMergeTo(workdir, remote, branch, t)
	}
	_, err := execGitTransfer(workdir, pushArgs(remote, branch, true), t)
	return err
}

// RemoteIsEmpty reports whether the resolved remote advertises zero refs — the
// first-publish (bootstrap) case. One `git ls-remote` of the push target (for
// s3 remotes this is a single refs listing through the helper). remote ""
// resolves via git.PushRemote. A remote that isn't configured, or a listing
// error, is treated as non-empty (false) so bootstrap never triggers on a bad
// probe; the push itself will surface any real remote error.
func RemoteIsEmpty(workdir, remote string) bool {
	if remote == "" {
		remote = git.PushRemote(workdir)
	}
	if git.PushURL(workdir, remote) == "" {
		return false
	}
	refs, err := git.ListPushTarget(workdir, remote)
	if err != nil {
		return false
	}
	return refs == ""
}

// pushTags pushes each local tag to remote with --porcelain and returns how many were new or moved, counting only porcelain ref lines; a remote with no URL is a no-op.
func pushTags(workdir, remote string, dryRun, force bool, t transfer) (int, error) {
	if git.PushURL(workdir, remote) == "" {
		return 0, nil
	}
	// No local tags: nothing can be sent, and a dry run against an empty
	// remote would fail with "No refs in common and none specified".
	if out, err := git.ExecGit(workdir, []string{"for-each-ref", "--count=1", "refs/tags"}); err == nil && strings.TrimSpace(out.Stdout) == "" {
		return 0, nil
	}
	args := []string{"push", remote, "--tags", "--porcelain"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	if force {
		args = append(args, "--force")
	}
	// The caller reads this stdout, so the terminal gets none of it.
	t.hookOut = nil
	out, err := execGitTransfer(workdir, args, t)
	if err != nil {
		return 0, fmt.Errorf("push tags: %w", err)
	}
	count := 0
	for _, line := range strings.Split(out.Stdout, "\n") {
		if len(line) < 2 || line[1] != '\t' || line[0] == '=' || line[0] == '!' {
			continue
		}
		fields := strings.SplitN(line[2:], "\t", 2)
		if _, to, ok := strings.Cut(fields[0], ":"); ok && len(fields) == 2 && strings.HasPrefix(to, "refs/tags/") {
			count++
		}
	}
	return count, nil
}

// mirrorGitMsgRefsToTracking points each local refs/gitmsg/* ref's tracking
// mirror (see TrackingRefPrefix) at the local hash. Called after a push so the
// push preview reflects the new remote state without a fetch.
func mirrorGitMsgRefsToTracking(workdir, remote string) {
	localRefs, err := getLocalGitMsgRefs(workdir)
	if err != nil {
		return
	}
	for ref, hash := range localRefs {
		tracking := TrackingRefPrefix(remote) + strings.TrimPrefix(ref, "refs/gitmsg/")
		if err := git.WriteRef(workdir, tracking, hash); err != nil {
			// Best-effort: a stale preview is harmless, so don't fail the push.
			continue
		}
	}
}

// wrapCodePushError names the branch a failed code-branch push was for.
func wrapCodePushError(remote, branch string, err error) error {
	if isNonFastForward(err) {
		return fmt.Errorf("push %s: run git push --force-with-lease %s %s: %w", branch, remote, branch, err)
	}
	return fmt.Errorf("push %s: %w", branch, err)
}

// wrapStateRefPushError names the repair for a refused refs/gitmsg/* push: the fetch of origin applies state refs by rule, a different remote has only the forced fetch, from the target that refused the push.
func wrapStateRefPushError(workdir, remote string, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first") || strings.Contains(msg, "rejected") {
		if remote == "origin" {
			return fmt.Errorf("push refs: a state ref conflicts: run gitsocial fetch: %w", err)
		}
		repository, _ := git.PushTarget(workdir, remote)
		return fmt.Errorf("push refs: a state ref conflicts: run git fetch %s +refs/gitmsg/*:refs/gitmsg/*: %w", protocol.WithoutUserInformation(repository), err)
	}
	return fmt.Errorf("push refs: %w", err)
}
