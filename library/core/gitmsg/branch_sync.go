// branch_sync.go - Push/fetch gitmsg/* branches with auto-merge on divergence.
//
// Every gitmsg extension branch (gitmsg/social, gitmsg/pm, gitmsg/review,
// gitmsg/release, gitmsg/memo, ...) is empty-tree and append-only by protocol
// convention — see core/git CreateCommitOnBranch / CreateCommitTree. That
// means divergent histories on a `gitmsg/*` branch have no conflict surface:
// a merge commit whose tree is the empty tree and whose parents are both tips
// preserves every commit from both sides, and the merge commit itself has no
// extension header so extension processors ignore it.
//
// FetchAndMergeBranches and PushBranchWithMerge automate that merge so naive
// `git push origin <branch>` no longer fails non-fast-forward when two
// clones write between syncs. They're written to be reusable across every
// gitmsg/* caller: the memo session sync, `gitsocial personal sync`, and
// PushWithProgress through pushBranchWithMergeTo.
package gitmsg

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// FetchAndMergeBranches fetches each gitmsg branch of a remote into refs/remotes/<remote>/gitmsg/* and merges it into the local branch; the prune stops a deleted branch from coming back, and a remote with none is no error.
func FetchAndMergeBranches(repoPath, remote string) error {
	prefix := "refs/remotes/" + remote + "/"
	if err := git.FetchRefspecPruned(repoPath, remote, "+refs/heads/gitmsg/*:"+prefix+"gitmsg/*"); err != nil {
		return err
	}
	out, err := git.ExecGit(repoPath, []string{"for-each-ref", "--format=%(refname) %(objectname)", prefix + "gitmsg/"})
	if err != nil {
		return err
	}
	for ref, tip := range parseRefOutput(out.Stdout) {
		branch := strings.TrimPrefix(ref, prefix)
		if err := mergeTip(repoPath, branch, tip); err != nil {
			return fmt.Errorf("merge %s: %w", branch, err)
		}
	}
	return nil
}

// fetchAndMerge fetches branch from a remote name or URL, with more environment entries for git, and merges it into the local branch.
func fetchAndMerge(repoPath, source, branch string, env []string) error {
	// A fetch never triggers the helper's end-of-push maintenance, so it carries
	// no deferral either way.
	if _, err := execGitTransfer(repoPath, []string{"fetch", source, branch}, transfer{env: env}); err != nil {
		return err
	}
	remoteTip := fullHash(repoPath, "FETCH_HEAD")
	if remoteTip == "" {
		return nil
	}
	return mergeTip(repoPath, branch, remoteTip)
}

// mergeTip brings the local branch to a fetched tip: it makes a missing branch, fast-forwards one that is behind, keeps one that is ahead, and writes an empty-tree merge commit for diverged histories.
func mergeTip(repoPath, branch, remoteTip string) error {
	localRef := "refs/heads/" + branch
	localTip := fullHash(repoPath, localRef)

	switch localTip {
	case "":
		return git.WriteRef(repoPath, localRef, remoteTip)
	case remoteTip:
		return nil
	}

	base, err := git.GetMergeBase(repoPath, localTip, remoteTip)
	switch {
	case err != nil:
		// No common ancestor — independent histories. Merge them with both as parents.
		return writeMergeCommit(repoPath, localRef, branch, localTip, remoteTip)
	case base == localTip:
		// Fast-forward.
		return git.WriteRef(repoPath, localRef, remoteTip)
	case base == remoteTip:
		// Local is ahead; nothing to pull.
		return nil
	default:
		// Divergence.
		return writeMergeCommit(repoPath, localRef, branch, localTip, remoteTip)
	}
}

// PushBranchWithMerge pushes branch to a remote; a branch that the local
// repository does not have is nothing to push. On a non-fast-forward
// rejection, it merges the remote tip and retries once. Any non-FF failure on
// the retry surfaces as an error so the caller can report it.
func PushBranchWithMerge(repoPath, remote, branch string) error {
	if fullHash(repoPath, "refs/heads/"+branch) == "" {
		return nil
	}
	return pushBranchWithMergeTo(repoPath, remote, branch, transfer{})
}

// pushBranchWithMergeTo is the push and the retry of PushBranchWithMerge, with
// the multi-transfer signal. The gitsocial-push path threads its resolved
// remote through here so the push and its non-FF merge-retry target the same
// remote; t.more says a later transfer of the same push run surely sends a ref,
// so the helper holds its bucket maintenance for that one. Both the first attempt
// and the post-merge retry are the same logical step and carry the same answer.
func pushBranchWithMergeTo(repoPath, remote, branch string, t transfer) error {
	_, err := execGitTransfer(repoPath, []string{"push", "--quiet", remote, branch}, t)
	if err == nil {
		return nil
	}
	if !isNonFastForward(err) {
		return err
	}
	// The merge reads the target that refused the push: the fetch URL can give older refs.
	source, env := git.PushTarget(repoPath, remote)
	if mergeErr := fetchAndMerge(repoPath, source, branch, env); mergeErr != nil {
		return mergeErr
	}
	_, err = execGitTransfer(repoPath, []string{"push", "--quiet", remote, branch}, t)
	return err
}

// writeMergeCommit creates an empty-tree merge commit with the given parents
// and points branchRef at it.
func writeMergeCommit(repoPath, branchRef, branchLabel, localTip, remoteTip string) error {
	args := []string{
		"commit-tree", git.EmptyTreeHash,
		"-m", "merge " + branchLabel + " (auto-merged on append-only sync)",
		"-p", localTip,
		"-p", remoteTip,
	}
	out, err := git.ExecGit(repoPath, args)
	if err != nil {
		return err
	}
	mergeHash := strings.TrimSpace(out.Stdout)
	if mergeHash == "" {
		return errors.New("commit-tree returned empty hash")
	}
	return git.WriteRef(repoPath, branchRef, mergeHash)
}

// fullHash returns the full (un-abbreviated) commit hash a ref resolves to, or
// "" if the ref doesn't exist. Needed so hash comparisons inside
// mergeTip don't mix `--short` and full forms (git.ReadRef
// abbreviates to 12 chars).
func fullHash(repoPath, ref string) string {
	out, err := git.ExecGit(repoPath, []string{"rev-parse", "--verify", "--quiet", ref})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out.Stdout)
}

// isNonFastForward detects git's non-FF push rejection. Git wording varies
// across versions but always includes one of these phrases on stderr.
func isNonFastForward(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "non-fast-forward") ||
		strings.Contains(msg, "fetch first") ||
		strings.Contains(msg, "rejected")
}
