// url.go - Workspace repository URL resolution
package gitmsg

import (
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

var repoURLCache sync.Map // workdir → string

// ResolveRepoURL returns the normalized repo URL for a workspace,
// falling back to "local:<workdir>" for repos without a remote.
func ResolveRepoURL(workdir string) string {
	if v, ok := repoURLCache.Load(workdir); ok {
		return v.(string)
	}
	repoURL := repoIdentity(workdir, git.GetOriginURL(workdir))
	repoURLCache.Store(workdir, repoURL)
	return repoURL
}

// repoIdentity gives the identity of the origin address of workdir, or "local:<workdir>" when it has none.
func repoIdentity(workdir, address string) string {
	if identity := protocol.NormalizeURL(address); identity != "" {
		return identity
	}
	return "local:" + workdir
}
