// fork_pulls.go - The open pull requests of registered forks: their heads for the fork fetch and the site seam
package review

import (
	"fmt"
	"slices"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/site"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// openForkPulls returns the open pull requests of the registered forks whose base is this repository, the set pr list shows.
func openForkPulls(ws gitmsg.Workspace) ([]PullRequest, error) {
	if ws.RepoURL == "" || len(ws.Forks) == 0 {
		return nil, nil
	}
	res := GetPullRequestsWithForks(ws, ReviewBranch, []string{string(PRStateOpen)}, "", 0)
	if !res.Success {
		return nil, fmt.Errorf("list fork pull requests: %s", res.Error.Message)
	}
	pulls := make([]PullRequest, 0, len(res.Data))
	for _, pr := range res.Data {
		if pr.Repository != ws.RepoURL {
			pulls = append(pulls, pr)
		}
	}
	return pulls, nil
}

// forkHeadBranch returns the head branch of a fork pull request when the head is on the fork itself, "" otherwise.
func forkHeadBranch(pr PullRequest) string {
	if repo, branch := resolve.BranchTarget(pr.Head, pr.Repository); repo == pr.Repository {
		return branch
	}
	return ""
}

// forkHeadRef is the ref a fetched fork head is at in the fork repository.
func forkHeadRef(forkURL protocol.RepoID, branch string) string {
	return fetch.ForkCodeRefPrefix + fetch.URLHash(forkURL) + "/" + branch
}

// forkHeadSHA returns the full sha of a fetched fork head, "" when the fork repository does not have it.
func forkHeadSHA(forkDir string, forkURL protocol.RepoID, branch string) string {
	out, err := git.ExecGit(forkDir, []string{"rev-parse", "--verify", "--quiet", forkHeadRef(forkURL, branch)})
	if err != nil {
		return ""
	}
	return out.Stdout
}

// OpenForkHeads returns the head branches of the open fork pull requests per fork, the code branches the fork fetch adds.
func OpenForkHeads(ws gitmsg.Workspace) map[protocol.RepoID][]string {
	pulls, err := openForkPulls(ws)
	if err != nil {
		log.Debug("open fork heads", "error", err)
		return nil
	}
	heads := map[protocol.RepoID][]string{}
	for _, pr := range pulls {
		repo := pr.Repository
		if branch := forkHeadBranch(pr); branch != "" && !slices.Contains(heads[repo], branch) {
			heads[repo] = append(heads[repo], branch)
		}
	}
	return heads
}

// FetchMissingForkHeads fetches the head of each open fork pull request that the fork repository does not have yet, one fetch per fork, and asks only a fork that answered in the fork pass of the run.
func FetchMissingForkHeads(ws gitmsg.Workspace, cacheDir string, answered []protocol.RepoID) {
	pulls, err := openForkPulls(ws)
	if err != nil || len(pulls) == 0 {
		return
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		log.Debug("fork repository", "error", err)
		return
	}
	// The fork repository borrows the workspace objects, so the fetch brings only the commits the workspace lacks.
	if err := storage.SetAlternate(forkDir, ws.Dir); err != nil {
		log.Debug("fork repo alternate failed", "dir", forkDir, "error", err)
	}
	missing := map[protocol.RepoID][]string{}
	for _, pr := range pulls {
		branch := forkHeadBranch(pr)
		if branch == "" || !slices.Contains(answered, pr.Repository) || slices.Contains(missing[pr.Repository], branch) || forkHeadSHA(forkDir, pr.Repository, branch) != "" {
			continue
		}
		missing[pr.Repository] = append(missing[pr.Repository], branch)
	}
	for forkURL, branches := range missing {
		address, ok := fetch.ForkAddress(ws.ForkAddresses, forkURL)
		if !ok {
			log.Debug("fetch fork heads: no registered address", "fork", forkURL)
			continue
		}
		if err := fetch.FetchForkBranches(forkDir, forkURL, address, branches); err != nil {
			log.Debug("fetch fork heads", "fork", forkURL, "error", err)
		}
	}
}

// OpenForkPulls returns the open fork pull requests for the site: the fork, the fork repository, the fetched head and the review commits in version order.
func OpenForkPulls(ws gitmsg.Workspace, cacheDir string) ([]site.ForkPull, error) {
	pulls, err := openForkPulls(ws)
	if err != nil || len(pulls) == 0 {
		return nil, err
	}
	forkDir, err := storage.EnsureForkRepository(cacheDir, ws.RepoURL)
	if err != nil {
		return nil, fmt.Errorf("fork repository: %w", err)
	}
	out := make([]site.ForkPull, 0, len(pulls))
	for _, pr := range pulls {
		versions := GetPRVersions(ws, pr.ID)
		if !versions.Success {
			return nil, fmt.Errorf("versions of %s: %s", pr.ID, versions.Error.Message)
		}
		commits := make([]string, len(versions.Data))
		for i, v := range versions.Data {
			commits[i] = v.CommitHash
		}
		head := ""
		if branch := forkHeadBranch(pr); branch != "" {
			head = forkHeadSHA(forkDir, pr.Repository, branch)
		}
		out = append(out, site.ForkPull{Repo: pr.Repository, Dir: forkDir, Head: head, Commits: commits})
	}
	return out, nil
}
