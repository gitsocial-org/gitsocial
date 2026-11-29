// workspace.go - The workspace value of one command: directory, identity, forks, user and time
package gitmsg

import (
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// Workspace is what a command knows about the workspace at its start.
type Workspace struct {
	Dir           string
	RepoURL       string
	Address       string   // the URL of the origin as git has it, else of the first remote
	Forks         []string // the identities of the registered forks, in the order of resolve.Forks
	ForkAddresses map[string]string
	Email         string
	Now           time.Time
	Today         string // the UTC date of Now as YYYY-MM-DD
}

// ReadWorkspace reads the value of dir from git and the clock; with no remote the identity is local:<git root>, a directory that is no repository has no fork, and each other failed read gives an empty field.
func ReadWorkspace(dir string) Workspace {
	address, err := git.ReadOriginURL(dir)
	var forkAddresses []string
	if err == nil {
		forkAddresses = liveForkAddresses(dir)
	}
	forks, addresses := forkIdentities(forkAddresses)
	now := time.Now()
	return Workspace{
		Dir:           dir,
		RepoURL:       repoIdentity(dir, address),
		Address:       address,
		Forks:         forks,
		ForkAddresses: addresses,
		Email:         git.GetUserEmail(dir),
		Now:           now,
		Today:         utcDate(now),
	}
}

// utcDate gives the UTC date of t as YYYY-MM-DD.
func utcDate(t time.Time) string { return t.UTC().Format(time.DateOnly) }
