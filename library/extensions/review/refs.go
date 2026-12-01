// refs.go - The merged head ref and branch-tip resolution for the workspace and for fork URLs
package review

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// MergedHeadRefPrefix is the namespace of the refs that keep each merged pull request's merge head reachable, keyed by its 12-character hash (GITREVIEW.md 1.5).
const MergedHeadRefPrefix = "refs/gitmsg/review/merged/"

// resolveBranchTip returns branch's remote tip in repoURL; a branch gone from the remote is an error.
func resolveBranchTip(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) (string, error) {
	if branch == "" {
		return "", errors.New("branch required")
	}
	if isWorkspaceURL(ws, repoURL) {
		if tip, err := git.ReadRef(ws.Dir, "refs/remotes/origin/"+branch); err == nil && tip != "" {
			return tip, nil
		}
		return "", fmt.Errorf("branch %q is not in refs/remotes/origin: run git fetch", branch)
	}
	if remote := findRemoteForURL(ws, repoURL); remote.Name != "" {
		if tip, err := git.ReadRef(ws.Dir, "refs/remotes/"+remote.Name+"/"+branch); err == nil && tip != "" {
			return tip, nil
		}
	}
	if repoURL != "" {
		tip, err := git.ReadRemoteRef(ws.Dir, social.RepositoryAddress(ws, repoURL), branch)
		if err == nil && tip != "" {
			return tip, nil
		}
		// A remote that git cannot read keeps the error of git as the cause.
		var gitErr *git.GitError
		if errors.As(err, &gitErr) {
			return "", fmt.Errorf("branch %q not found on remote %s: %s", branch, repoURL, protocol.TextWithoutUserInformation(err.Error()))
		}
	}
	return "", fmt.Errorf("branch %q not found on remote %s", branch, repoURL)
}

// resolveTipForWrite returns the remote tip of branch in repoURL, falling back to a local workspace branch.
func resolveTipForWrite(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) (string, error) {
	if branch == "" {
		return "", fmt.Errorf("not a branch ref")
	}
	if tip, err := resolveBranchTip(ws, repoURL, branch); err == nil {
		return tip, nil
	} else if !isWorkspaceURL(ws, repoURL) {
		return "", err
	}
	return git.ReadRef(ws.Dir, branch)
}

// resolveTipForAuthor prefers a local workspace branch, so an unpushed tip is the proposed state.
func resolveTipForAuthor(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) (string, error) {
	if branch == "" {
		return "", fmt.Errorf("not a branch ref")
	}
	if isWorkspaceURL(ws, repoURL) {
		if tip, err := git.ReadRef(ws.Dir, branch); err == nil && tip != "" {
			return tip, nil
		}
	}
	return resolveBranchTip(ws, repoURL, branch)
}

// recordedHeadTip returns the first 12 characters of a stored head-tip by the hash rule of a commit reference, "" for each other value.
func recordedHeadTip(value string) string {
	if strings.Contains(value, "@") {
		return ""
	}
	return resolve.RefTarget("#commit:"+value, "")
}

// HeadTipBehind reports whether the commit of the head-tip tip is in the object store and branchTip is an ancestor of it, so the branch is behind the recorded tip.
func HeadTipBehind(ws gitmsg.Workspace, branchTip, tip string) bool {
	branchTip, tip = recordedHeadTip(branchTip), recordedHeadTip(tip)
	if branchTip == "" || tip == "" || branchTip == tip {
		return false
	}
	_, err := git.ExecGit(ws.Dir, []string{"merge-base", "--is-ancestor", branchTip, tip})
	return err == nil
}

// findRemoteForURL returns the git remote whose URL has the identity, or a remote with no name.
func findRemoteForURL(ws gitmsg.Workspace, identity protocol.RepoID) git.Remote {
	if identity == "" {
		return git.Remote{}
	}
	remotes, err := git.ListRemotes(ws.Dir)
	if err != nil {
		return git.Remote{}
	}
	for _, r := range remotes {
		if protocol.NormalizeURL(r.URL) == identity {
			return r
		}
	}
	return git.Remote{}
}

// RemoteBranchRef rewrites a base or head value <remote>:<branch> to a branch reference of that git remote: the relative form for the repository of the workspace, else the identity of the remote; a value with a # or with no : is returned as it is.
func RemoteBranchRef(ws gitmsg.Workspace, value string) Result[string] {
	if strings.Contains(value, "#") || !strings.Contains(value, ":") {
		return result.Ok(value)
	}
	name, branch, _ := strings.Cut(value, ":")
	if name == "" || branch == "" {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("%q has an empty remote or branch: write <remote>:<branch>", value))
	}
	if strings.ContainsAny(branch, ": \t\n\r\v\f") {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("the branch %q in %q has a : or a space", branch, value))
	}
	remoteURL := git.RemoteURL(ws.Dir, name)
	if remoteURL == "" {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("no git remote %q: write the full reference <url>#branch:%s", name, branch))
	}
	repoURL := ws.RepoURL
	identity := protocol.NormalizeURL(remoteURL)
	if identity == "" {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("git remote %q has no repository URL: write the full reference <url>#branch:%s", name, branch))
	}
	return result.Ok(protocol.LocalizeRef(protocol.CreateRef(protocol.RefTypeBranch, branch, identity, ""), repoURL))
}

// isWorkspaceURL reports whether an identity, or the empty shorthand, names the origin of the workspace.
func isWorkspaceURL(ws gitmsg.Workspace, identity protocol.RepoID) bool {
	return identity == "" || ws.RepoURL == identity
}
