// process.go - Generic commit processing with extension dispatch
package fetch

import (
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// CommitProcessor is called for each newly fetched commit after it's inserted into core_commits.
// Extensions register processors to handle their own commit types (e.g., social posts, PM issues).
// The msg parameter may be nil if the commit has no GitMsg header.
type CommitProcessor func(commit git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string)

// ProcessCommits filters unfetched commits, inserts them into core_commits, and dispatches to processors.
func ProcessCommits(storageDir string, gitCommits []git.Commit, repoURL protocol.RepoID, branch string, processors []CommitProcessor) (int, error) {
	hashes := make([]string, len(gitCommits))
	for i, c := range gitCommits {
		hashes[i] = c.Hash
	}
	unfetchedHashes, err := cache.FilterUnfetchedCommits(repoURL, branch, hashes)
	if err != nil {
		return 0, err
	}
	return insertAndDispatch(storageDir, repoURL, keepUnfetched(gitCommits, unfetchedHashes), func(git.Commit) string {
		return branch
	}, processors)
}

// keepUnfetched returns the commits whose hash is in the unfetched set.
func keepUnfetched(gitCommits []git.Commit, unfetchedHashes []string) []git.Commit {
	unfetchedSet := make(map[string]bool, len(unfetchedHashes))
	for _, h := range unfetchedHashes {
		unfetchedSet[h] = true
	}
	kept := make([]git.Commit, 0, len(unfetchedHashes))
	for _, gc := range gitCommits {
		if unfetchedSet[gc.Hash] {
			kept = append(kept, gc)
		}
	}
	return kept
}

// insertAndDispatch inserts new commits under the branch branchOf gives each
// one, verifies their signers, runs the processors over them, then checks the waiting signatures.
func insertAndDispatch(storageDir string, repoURL protocol.RepoID, newGitCommits []git.Commit, branchOf func(git.Commit) string, processors []CommitProcessor) (int, error) {
	newHashes := make([]string, len(newGitCommits))
	for i, gc := range newGitCommits {
		newHashes[i] = gc.Hash
	}
	signerKeys, lookedUp := lookupSignerKeys(storageDir, repoURL, newHashes)
	newCommits := make([]cache.Commit, 0, len(newGitCommits))
	candidates := make([]identity.VerifyCandidate, 0, len(newGitCommits))
	for _, gc := range newGitCommits {
		var signerPtr *string
		var signer string
		if lookedUp {
			signer = signerKeys[gc.Hash]
			signerPtr = &signer
		}
		newCommits = append(newCommits, cache.Commit{
			Hash:        gc.Hash,
			RepoURL:     repoURL,
			Branch:      branchOf(gc),
			AuthorName:  gc.Author,
			AuthorEmail: gc.Email,
			Message:     gc.Message,
			Timestamp:   gc.Timestamp,
			SignerKey:   signerPtr,
		})
		if signer != "" && gc.Email != "" {
			candidates = append(candidates, identity.VerifyCandidate{
				RepoURL:   repoURL,
				Hash:      gc.Hash,
				SignerKey: signer,
				Email:     gc.Email,
			})
		}
	}

	if err := cache.InsertCommits(newCommits); err != nil {
		return 0, err
	}

	identity.VerifyCandidates(candidates, 4)
	backfillRepoSignerKeys(storageDir, repoURL)

	for _, gc := range newGitCommits {
		msg := protocol.ParseMessage(gc.Message)
		for _, proc := range processors {
			proc(gc, msg, repoURL, branchOf(gc))
		}
	}
	resolveRepoWaiting(storageDir, repoURL)

	return len(newCommits), nil
}

// ProcessorSync adapts per-commit processors to a workspace sync function.
func ProcessorSync(processors []CommitProcessor) WorkspaceSyncFunc {
	return func(_ gitmsg.Workspace, commits []git.Commit, repoURL protocol.RepoID, defaultBranch string) {
		for _, gc := range commits {
			branch := CleanRefname(gc.Refname)
			if branch == "" {
				branch = defaultBranch
			}
			msg := protocol.ParseMessage(gc.Message)
			for _, proc := range processors {
				proc(gc, msg, repoURL, branch)
			}
		}
	}
}

// CleanRefname strips ref prefixes to a short branch name; a tag ref gives "", and the caller uses its fallback branch.
func CleanRefname(ref string) string {
	if ref == "" || ref == "HEAD" || strings.HasSuffix(ref, "/HEAD") {
		return ""
	}
	if strings.HasPrefix(ref, "refs/heads/") {
		return strings.TrimPrefix(ref, "refs/heads/")
	}
	if strings.HasPrefix(ref, "refs/remotes/origin/") {
		return strings.TrimPrefix(ref, "refs/remotes/origin/")
	}
	if strings.HasPrefix(ref, "refs/remotes/") {
		return strings.TrimPrefix(ref, "refs/remotes/")
	}
	if strings.HasPrefix(ref, "refs/tags/") {
		return ""
	}
	return ref
}

// processAllBranchCommits processes commits storing each with its actual refname branch, a gitmsg branch first.
func processAllBranchCommits(storageDir string, gitCommits []git.Commit, repoURL protocol.RepoID, fallbackBranch string, processors []CommitProcessor) (int, error) {
	hashes := make([]string, len(gitCommits))
	for i, c := range gitCommits {
		hashes[i] = c.Hash
	}
	unfetchedHashes, err := cache.FilterUnfetchedCommitsByRepo(repoURL, hashes)
	if err != nil {
		return 0, err
	}
	return insertAndDispatch(storageDir, repoURL, preferContentBranches(storageDir, keepUnfetched(gitCommits, unfetchedHashes)), func(gc git.Commit) string {
		if branch := CleanRefname(gc.Refname); branch != "" {
			return branch
		}
		return fallbackBranch
	}, processors)
}

// preferContentBranches gives each commit that git names by a code branch and that a gitmsg branch also reaches the first such gitmsg branch by name.
func preferContentBranches(storageDir string, commits []git.Commit) []git.Commit {
	codeHashes := make(map[string]bool)
	for _, gc := range commits {
		if branch := CleanRefname(gc.Refname); branch != "" && !strings.HasPrefix(branch, "gitmsg/") {
			codeHashes[gc.Hash] = true
		}
	}
	if len(codeHashes) == 0 {
		return commits
	}
	result, err := git.ExecGit(storageDir, []string{"log", "--glob=refs/heads/gitmsg/*", "--source", "--abbrev=12", "--format=%h %S"})
	if err != nil {
		log.Debug("walk the gitmsg branches", "error", err, "dir", storageDir)
		return commits
	}
	content := make(map[string]string)
	for _, line := range strings.Split(result.Stdout, "\n") {
		hash, ref, _ := strings.Cut(strings.TrimSpace(line), " ")
		if codeHashes[hash] && strings.HasPrefix(ref, "refs/heads/gitmsg/") {
			content[hash] = ref
		}
	}
	out := make([]git.Commit, len(commits))
	for i, gc := range commits {
		if ref, ok := content[gc.Hash]; ok {
			gc.Refname = ref
		}
		out[i] = gc
	}
	return out
}

// backfillRepoSignerKeys retries the rows a failed signer lookup left NULL, in batches until none is left or the time limit is over, and feeds each key it finds to the verifier.
func backfillRepoSignerKeys(storageDir string, repoURL protocol.RepoID) {
	if storageDir == "" || repoURL == "" {
		return
	}
	updated, candidates := identity.BackfillSignerKeys(storageDir, repoURL)
	if updated > 0 {
		log.Debug("backfilled signer keys", "repo", repoURL, "count", updated, "candidates", len(candidates))
	}
	identity.VerifyCandidates(candidates, 4)
}

// resolveRepoWaiting checks the waiting signatures of the repository and feeds each key it finds to the verifier.
func resolveRepoWaiting(storageDir string, repoURL protocol.RepoID) {
	identity.VerifyCandidates(identity.ResolveWaiting(storageDir, repoURL), 4)
}

// lookupSignerKeys returns the signer key of each commit that has one, and false when the read fails, so the rows stay NULL and the backfill retries them.
func lookupSignerKeys(storageDir string, repoURL protocol.RepoID, hashes []string) (map[string]string, bool) {
	if storageDir == "" || len(hashes) == 0 {
		return map[string]string{}, true
	}
	keys, err := identity.SignerKeys(storageDir, repoURL, hashes)
	if err != nil {
		log.Debug("batch signer key lookup", "error", err, "count", len(hashes))
		return nil, false
	}
	return keys, true
}
