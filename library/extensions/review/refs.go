// refs.go - The merged head ref and branch-tip resolution for the workspace and for fork URLs
package review

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// MergedHeadRefPrefix is the namespace of the refs that keep each merged pull request's merge head reachable, keyed by its 12-character hash (GITREVIEW.md 1.5).
const MergedHeadRefPrefix = "refs/gitmsg/review/merged/"

// resolveBranchTip returns branch's remote tip in repoURL; a branch gone from the remote is an error. addresses is gitmsg.ForkAddresses, read once by the caller.
func resolveBranchTip(ws gitmsg.Workspace, repoURL, branch string, addresses map[string]string) (string, error) {
	workdir := ws.Dir
	if branch == "" {
		return "", errors.New("branch required")
	}
	normalizedURL := protocol.NormalizeURL(repoURL)
	if isWorkspaceURL(ws, normalizedURL) {
		if tip, err := git.ReadRef(workdir, "refs/remotes/origin/"+branch); err == nil && tip != "" {
			return tip, nil
		}
		return "", fmt.Errorf("branch %q is not in refs/remotes/origin: run git fetch", branch)
	}
	if remoteName := findRemoteForURL(ws, normalizedURL); remoteName != "" {
		if tip, err := git.ReadRef(workdir, "refs/remotes/"+remoteName+"/"+branch); err == nil && tip != "" {
			return tip, nil
		}
	}
	if normalizedURL != "" {
		// A registered fork is reached at its address, which may be the only URL that serves it.
		address := fetch.ForkAddress(addresses, normalizedURL)
		if tip, err := git.ReadRemoteRef(workdir, address, branch); err == nil && tip != "" {
			return tip, nil
		}
	}
	return "", fmt.Errorf("branch %q not found on remote %s", branch, repoURL)
}

// resolveTipForWrite returns the remote tip of branch in repoURL, falling back to a local workspace branch.
func resolveTipForWrite(ws gitmsg.Workspace, repoURL, branch string, addresses map[string]string) (string, error) {
	workdir := ws.Dir
	if branch == "" {
		return "", fmt.Errorf("not a branch ref")
	}
	if tip, err := resolveBranchTip(ws, repoURL, branch, addresses); err == nil {
		return tip, nil
	} else if !isWorkspaceURL(ws, protocol.NormalizeURL(repoURL)) {
		return "", err
	}
	return git.ReadRef(workdir, branch)
}

// resolveTipForAuthor prefers a local workspace branch, so an unpushed tip is the proposed state.
func resolveTipForAuthor(ws gitmsg.Workspace, repoURL, branch string, addresses map[string]string) (string, error) {
	workdir := ws.Dir
	if branch == "" {
		return "", fmt.Errorf("not a branch ref")
	}
	if isWorkspaceURL(ws, protocol.NormalizeURL(repoURL)) {
		if tip, err := git.ReadRef(workdir, branch); err == nil && tip != "" {
			return tip, nil
		}
	}
	return resolveBranchTip(ws, repoURL, branch, addresses)
}

// findRemoteForURL returns the remote whose URL matches normalizedURL, or the empty string.
func findRemoteForURL(ws gitmsg.Workspace, normalizedURL string) string {
	workdir := ws.Dir
	if normalizedURL == "" {
		return ""
	}
	remotes, err := git.ListRemotes(workdir)
	if err != nil {
		return ""
	}
	for _, r := range remotes {
		if protocol.NormalizeURL(r.URL) == normalizedURL || remoteIdentity(r.URL) == normalizedURL {
			return r.Name
		}
	}
	return ""
}

// RemoteBranchRef rewrites a base or head value <remote>:<branch> to a branch reference of that git remote: the relative form for the repository of the workspace, else the identity of the remote; a value with a # or with no : is returned as it is.
func RemoteBranchRef(ws gitmsg.Workspace, value string) Result[string] {
	workdir := ws.Dir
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
	remoteURL := git.RemoteURL(workdir, name)
	if remoteURL == "" {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("no git remote %q: write the full reference <url>#branch:%s", name, branch))
	}
	repoURL := gitmsg.ResolveRepoURL(workdir)
	identity := remoteIdentity(remoteURL)
	if protocol.NormalizeURL(remoteURL) == repoURL {
		identity = repoURL
	}
	if identity == "" {
		return result.Err[string]("INVALID_REF", fmt.Sprintf("git remote %q has no repository URL: write the full reference <url>#branch:%s", name, branch))
	}
	return result.Ok(protocol.LocalizeRef(protocol.CreateRef(protocol.RefTypeBranch, branch, identity, ""), repoURL))
}

// remoteIdentity returns the identity of a git remote URL with its user information removed, so a token in the URL reaches no message; an ssh:// URL keeps its user, a login name, as gitmsg.ResolveRepoURL does.
func remoteIdentity(remoteURL string) string {
	if scheme, rest, ok := strings.Cut(strings.TrimSpace(remoteURL), "://"); ok && !strings.EqualFold(scheme, "ssh") {
		host, path, _ := strings.Cut(rest, "/")
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		remoteURL = scheme + "://" + host + "/" + path
	}
	return protocol.NormalizeURL(remoteURL)
}

// isWorkspaceURL reports whether normalizedURL, or the empty shorthand, names the origin of the workspace.
func isWorkspaceURL(ws gitmsg.Workspace, normalizedURL string) bool {
	workdir := ws.Dir
	if normalizedURL == "" {
		return true
	}
	wsURL := gitmsg.ResolveRepoURL(workdir)
	return wsURL == normalizedURL
}
