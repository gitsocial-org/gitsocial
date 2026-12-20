// workspace.go - The workspace value of one command: directory, root, identity, forks, user and time
package gitmsg

import (
	"errors"
	"log/slog"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	PushAddress   protocol.Address  // the push URL of the remote of Address
	Forks         []protocol.RepoID // the identities of the registered forks, in the order of resolve.Forks
	ForkAddresses map[protocol.RepoID]protocol.Address
	Email         string
	Sign          bool // the value of commit.gpgsign
	Now           time.Time
	Today         string // the UTC date of Now as YYYY-MM-DD
}

// ReadWorkspace reads the value of dir with three git processes and the clock; with no remote the identity is local:<git root>, a directory that is no repository has no fork, and a fork read that fails gives no fork.
func ReadWorkspace(dir string) Workspace {
	root, cdup, workTree, commonDir := readRoot(dir)
	address, pushAddress, email, sign, repoConfig := readRemotesAndEmail(dir)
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
		PushAddress:   pushAddress,
		Forks:         forks,
		ForkAddresses: addresses,
		Email:         email,
		Sign:          sign,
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

// readRemotesAndEmail gives, from one git config read, the fetch URL and the push URL of the remote origin by the rule of git.ParseRemotes, else of the first remote by name, user.email, the last commit.gpgsign as a boolean, and whether core.bare is set, a key that git writes in each repository.
func readRemotesAndEmail(dir string) (protocol.Address, protocol.Address, string, bool, bool) {
	result, err := git.ExecGit(dir, []string{"config", "-z", "--get-regexp", `^(` + git.RemoteKeysPattern + `|user\.email|` + regexp.QuoteMeta(signKey) + `|core\.bare)$`})
	if err != nil {
		return "", "", "", false, false
	}
	var email string
	var sign, repoConfig bool
	for _, entry := range strings.Split(result.Stdout, "\x00") {
		key, value, hasValue := strings.Cut(strings.TrimPrefix(entry, "\n"), "\n")
		switch key {
		case "core.bare":
			repoConfig = true
		case "user.email":
			email = strings.TrimSpace(value)
		case signKey:
			sign = gitBool(value, hasValue)
		}
	}
	remotes := git.ParseRemotes(result.Stdout)
	if len(remotes) == 0 {
		return "", "", email, sign, repoConfig
	}
	remote := remotes[0]
	for _, r := range remotes {
		if r.Name == "origin" {
			remote = r
		}
	}
	return protocol.Address(remote.URL), protocol.Address(remote.PushURL), email, sign, repoConfig
}

// signKey is the config key that makes git sign each commit.
const signKey = "commit.gpgsign"

// gitBool reads a config value as git reads a boolean: a key with no value, true, yes, on, and an integer that is not 0 with an optional k, m or g and a value in the 32-bit range of git are true; each other text is false.
func gitBool(value string, hasValue bool) bool {
	if !hasValue {
		return true
	}
	lower := strings.ToLower(value)
	switch lower {
	case "true", "yes", "on":
		return true
	}
	number := strings.TrimLeft(lower, " \t\n\v\f\r")
	if digits := strings.TrimLeft(number, "+-"); strings.Contains(number, "_") || strings.HasPrefix(digits, "0b") || strings.HasPrefix(digits, "0o") {
		return false
	}
	factor := int64(1)
	if unit := len(number) - 1; unit > 0 && strings.ContainsRune("kmg", rune(number[unit])) {
		factor = int64(1) << (10 * (strings.IndexByte("kmg", number[unit]) + 1))
		number = number[:unit]
	}
	n, err := strconv.ParseInt(number, 0, 64)
	return err == nil && n != 0 && n >= math.MinInt32/factor && n <= math.MaxInt32/factor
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

// SigningOf gives the signing of a write: Unsigned for an import, else Signed when the workspace signs.
func SigningOf(ws Workspace, imported bool) git.Signing {
	if ws.Sign && !imported {
		return git.Signed
	}
	return git.Unsigned
}

// CheckSigning writes the test signature of git.CheckSign when the workspace signs, so a write of several steps fails before its first change; nil when it does not sign.
func CheckSigning(ws Workspace) error {
	if !ws.Sign {
		return nil
	}
	_, err := git.CheckSign(ws.Dir, git.SignHint)
	return err
}
