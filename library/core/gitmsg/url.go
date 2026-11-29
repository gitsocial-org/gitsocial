// url.go - Workspace repository URL resolution
package gitmsg

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

var repoURLCache sync.Map // workdir → string

// ResolveRepoURL returns the normalized repo URL for a workspace,
// falling back to "local:<git root>" for repos without a remote.
func ResolveRepoURL(workdir string) string {
	if v, ok := repoURLCache.Load(workdir); ok {
		return v.(string)
	}
	repoURL := repoIdentity(workdir, git.GetOriginURL(workdir))
	repoURLCache.Store(workdir, repoURL)
	return repoURL
}

// repoIdentity gives the identity of the origin address of workdir, or "local:<git root>" when it has none.
func repoIdentity(workdir, address string) string {
	if identity := protocol.NormalizeURL(address); identity != "" {
		return identity
	}
	return "local:" + localRoot(workdir)
}

// localRoot gives the git root of workdir in the spelling of workdir, or workdir when it is no work tree.
func localRoot(workdir string) string {
	if workdir == "" {
		return workdir
	}
	result, err := git.ExecGit(workdir, []string{"rev-parse", "--show-cdup"})
	if err != nil {
		return workdir
	}
	if up := strings.TrimSpace(result.Stdout); up != "" {
		return filepath.Clean(filepath.Join(workdir, up))
	}
	return workdir
}
