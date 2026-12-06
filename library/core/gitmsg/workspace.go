// workspace.go - The workspace value of one command: directory, root, identity, forks, user and time
package gitmsg

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// Workspace is what a command knows about the workspace at its start.
type Workspace struct {
	Dir           string
	Root          string // the root of the work tree as git rev-parse --show-toplevel gives it, else Dir
	CommonDir     string // the common git directory, the one set of refs of each work tree of the repository, as git gives it in absolute form; else Dir as an absolute clean path
	Repository    bool   // Dir is in a git repository, bare or not
	RepoURL       protocol.RepoID
	Address       protocol.Address  // the URL of the origin as git has it, else of the first remote by name
	Forks         []protocol.RepoID // the identities of the registered forks, in the order of resolve.Forks
	ForkAddresses map[protocol.RepoID]protocol.Address
	Email         string
	Now           time.Time
	Today         string // the UTC date of Now as YYYY-MM-DD
}

// ReadWorkspace reads the value of dir with three git processes and the clock; with no remote the identity is local:<git root>, a directory that is no repository has no fork, and a fork read that fails gives no fork.
func ReadWorkspace(dir string) Workspace {
	root, cdup, workTree, commonDir := readRoot(dir)
	address, email, repoConfig := readRemotesAndEmail(dir)
	repository := workTree || repoConfig
	tips, err := ReadStateTips(dir, forksRefPrefix)
	if err != nil && repository {
		slog.Warn("read fork refs", "error", err)
	}
	forks, addresses := forkIdentities(resolve.Forks(tips))
	identity := protocol.IdentityOf(address)
	if identity == "" {
		identity = protocol.RepoID("local:" + localRoot(dir, cdup))
	}
	now := time.Now()
	return Workspace{
		Dir:           dir,
		Root:          root,
		CommonDir:     commonDir,
		Repository:    repository,
		RepoURL:       identity,
		Address:       address,
		Forks:         forks,
		ForkAddresses: addresses,
		Email:         email,
		Now:           now,
		Today:         utcDate(now),
	}
}

// readRoot gives, from one rev-parse, the root of the work tree of dir, the path from dir up to it, whether dir is in a work tree, and the common git directory; out of a work tree dir, "" and false, and git prints the common git directory of a bare repository before it fails on the root.
func readRoot(dir string) (string, string, bool, string) {
	result, err := git.ExecGit(dir, []string{"rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "--show-cdup"})
	var out string
	var gitErr *git.GitError
	if err == nil {
		out = result.Stdout
	} else if errors.As(err, &gitErr) {
		out = gitErr.Stdout
	}
	lines := strings.Split(out, "\n")
	commonDir := localRoot(dir, "")
	if first := strings.TrimSpace(lines[0]); first != "" {
		commonDir = filepath.Clean(first)
	}
	if err != nil || len(lines) < 2 || strings.TrimSpace(lines[1]) == "" {
		return dir, "", false, commonDir
	}
	cdup := ""
	if len(lines) > 2 {
		cdup = strings.TrimSpace(lines[2])
	}
	return strings.TrimSpace(lines[1]), cdup, true, commonDir
}

// localRoot gives the git root of dir in the spelling of dir, from the path up to it, or dir when it is no work tree, as an absolute clean path with no symlink resolved.
func localRoot(dir, cdup string) string {
	if dir == "" {
		return dir
	}
	root := filepath.Join(dir, cdup)
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// readRemotesAndEmail gives, from one git config read, the first fetch URL of the remote origin, else of the first remote by name, with url.<base>.insteadOf applied, user.email, and whether core.bare is set, a key that git writes in each repository; an empty url clears the list of its remote, as in git.
func readRemotesAndEmail(dir string) (protocol.Address, string, bool) {
	result, err := git.ExecGit(dir, []string{"config", "-z", "--get-regexp", `^(remote\..+\.url|url\..+\.insteadof|user\.email|core\.bare)$`})
	if err != nil {
		return "", "", false
	}
	remotes := map[string]string{}
	var rewrites [][2]string
	var email string
	var repoConfig bool
	for _, entry := range strings.Split(result.Stdout, "\x00") {
		key, value, _ := strings.Cut(strings.TrimPrefix(entry, "\n"), "\n")
		switch {
		case key == "core.bare":
			repoConfig = true
		case key == "user.email":
			email = strings.TrimSpace(value)
		case strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".url"):
			name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
			if _, ok := remotes[name]; value == "" {
				delete(remotes, name)
			} else if !ok {
				remotes[name] = value
			}
		case strings.HasPrefix(key, "url.") && strings.HasSuffix(key, ".insteadof"):
			rewrites = append(rewrites, [2]string{strings.TrimSuffix(strings.TrimPrefix(key, "url."), ".insteadof"), value})
		}
	}
	name := "origin"
	if _, ok := remotes[name]; !ok {
		names := make([]string, 0, len(remotes))
		for n := range remotes {
			names = append(names, n)
		}
		if len(names) == 0 {
			return "", email, repoConfig
		}
		name = slices.Min(names)
	}
	return protocol.Address(rewriteURL(remotes[name], rewrites)), email, repoConfig
}

// rewriteURL applies the longest url.<base>.insteadOf prefix that matches, on a tie that of the base with the first line, as git does for a fetch URL.
func rewriteURL(address string, rewrites [][2]string) string {
	firstLine := map[string]int{}
	for i, r := range rewrites {
		if _, ok := firstLine[r[0]]; !ok {
			firstLine[r[0]] = i
		}
	}
	rewrites = slices.Clone(rewrites)
	slices.SortStableFunc(rewrites, func(a, b [2]string) int { return firstLine[a[0]] - firstLine[b[0]] })
	best := -1
	for i, r := range rewrites {
		if strings.HasPrefix(address, r[1]) && (best < 0 || len(r[1]) > len(rewrites[best][1])) {
			best = i
		}
	}
	if best < 0 {
		return address
	}
	return rewrites[best][0] + strings.TrimPrefix(address, rewrites[best][1])
}

// utcDate gives the UTC date of t as YYYY-MM-DD.
func utcDate(t time.Time) string { return t.UTC().Format(time.DateOnly) }

// WorkspaceAndForks gives the identity of the workspace, then of each registered fork: the repositories that the workspace trusts.
func WorkspaceAndForks(ws Workspace) []protocol.RepoID {
	return slices.Concat([]protocol.RepoID{ws.RepoURL}, ws.Forks)
}

// RepositoryOfText gives the identity of a repository that a user types: the workspace for my and workspace, else protocol.NormalizeURL of the text.
func RepositoryOfText(ws Workspace, text string) protocol.RepoID {
	identity := protocol.NormalizeURL(text)
	if identity == "my" || identity == "workspace" {
		return ws.RepoURL
	}
	return identity
}

// IsWorkspaceOrFork reports whether a repository is the workspace or a registered fork.
func IsWorkspaceOrFork(ws Workspace, repoURL protocol.RepoID) bool {
	return slices.Contains(WorkspaceAndForks(ws), repoURL)
}
