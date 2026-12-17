// repos.go - Memo tier resolution and bare-repo lifecycle. Personal-tier
// storage delegates to core/settings (single bare repo at
// ~/.config/gitsocial/personal); sessions stay memo-local under
// memo/session of the cache directory.
package memo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// Tier identifies which storage tier a memo lives on.
type Tier string

const (
	TierSession   Tier = "session"
	TierPersonal  Tier = "personal"
	TierProject   Tier = "project"
	TierInherited Tier = "inherited"
	TierExternal  Tier = "external"
)

// MemoBranch is the canonical branch name memos live on within their tier repo.
const MemoBranch = "gitmsg/memo"

// errSessionID is the cause of the refusal of a session id that is no single directory name.
var errSessionID = errors.New("invalid session id")

// LocalRepoURL returns the cache.repo_url representation of a local bare repo.
// Format: `local:<absolute-path>`, the path clean.
func LocalRepoURL(path string) protocol.RepoID {
	if path == "" {
		return ""
	}
	return protocol.RepoID("local:" + filepath.Clean(path))
}

// PathFromLocalURL extracts the bare-repo path from a `local:<path>` URL.
func PathFromLocalURL(local string) string {
	if !strings.HasPrefix(local, "local:") {
		return ""
	}
	return strings.TrimPrefix(local, "local:")
}

// DefaultSessionDir returns the default parent directory for per-session bare repos.
func DefaultSessionDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "gitsocial", "memo", "session"), nil
}

// SessionDir returns the session parent directory: MEMO_SESSION_DIR, then memo/session under the cache directory of the command, then the default.
func SessionDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("MEMO_SESSION_DIR")); v != "" {
		return v, nil
	}
	// The root hook of the CLI sets GITSOCIAL_CACHE_DIR to the cache directory of the command.
	if v := os.Getenv("GITSOCIAL_CACHE_DIR"); v != "" {
		return filepath.Abs(filepath.Join(v, "memo", "session"))
	}
	return DefaultSessionDir()
}

// SessionRepoPath returns the bare-repo path for a specific session id.
func SessionRepoPath(sessionID string) (string, error) {
	dir, err := SessionDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, sessionID), nil
}

// EnsureSessionRepo creates the bare repo for the given session id if missing.
// The id is resolved if empty. The identity of the workspace, when non-empty, is recorded under
// `memo.workspace-url` on first creation so list/filter calls can scope
// sessions to the workspace that created them. Resumed repos keep their
// originally-recorded URL.
func EnsureSessionRepo(ws gitmsg.Workspace, sessionID string) (string, string, error) {
	if sessionID == "" {
		sessionID = ResolveSessionID(ws)
	}
	if sessionID == "." || sessionID == ".." || filepath.Base(sessionID) != sessionID {
		return "", "", fmt.Errorf("%w %q: use a name with no /, such as task-auth-bug", errSessionID, sessionID)
	}
	repoDir, err := SessionRepoPath(sessionID)
	if err != nil {
		return "", "", err
	}
	fresh := !git.BareRepoExists(repoDir)
	if err := git.EnsureBareRepo(repoDir); err != nil {
		return "", "", err
	}
	if fresh && ws.RepoURL != "" {
		_, _ = git.ExecGit(repoDir, []string{"config", "memo.workspace-url", string(ws.RepoURL)})
	}
	return repoDir, sessionID, nil
}

// SessionWorkspaceURL returns the identity of the workspace recorded on the session bare repo at creation time, or "" when none is read.
func SessionWorkspaceURL(repoDir string) protocol.RepoID {
	if repoDir == "" {
		return ""
	}
	out, err := git.ExecGit(repoDir, []string{"config", "--get", "memo.workspace-url"})
	if err != nil {
		return ""
	}
	return protocol.RepoID(strings.TrimSpace(out.Stdout))
}

// ResolveSessionID returns the active session id: MEMO_SESSION_ID, else the session of the workspace and the UTC day.
func ResolveSessionID(ws gitmsg.Workspace) string {
	if v := strings.TrimSpace(os.Getenv("MEMO_SESSION_ID")); v != "" {
		return v
	}
	return generateSessionID(ws)
}

// ResolveTierTarget returns the repository path, the cache identity and the branch of a write at tier: those of ws for the project tier, else the bare repository of the personal or session tier, made when it is missing.
func ResolveTierTarget(ws gitmsg.Workspace, tier Tier) (repoDir string, repoURL protocol.RepoID, branch string, err error) {
	switch tier {
	case TierProject, "":
		return ws.Dir, ws.RepoURL, MemoBranch, nil
	case TierPersonal:
		path, perr := settings.EnsurePersonalRepo()
		if perr != nil {
			return "", "", "", perr
		}
		return path, LocalRepoURL(path), MemoBranch, nil
	case TierSession:
		path, _, perr := EnsureSessionRepo(ws, "")
		if perr != nil {
			return "", "", "", perr
		}
		return path, LocalRepoURL(path), MemoBranch, nil
	case TierInherited:
		return "", "", "", fmt.Errorf("inherited tier is read-only")
	case TierExternal:
		return "", "", "", fmt.Errorf("external tier is read-only")
	}
	return "", "", "", fmt.Errorf("unknown tier: %s", tier)
}

// TierForRepoURL maps a (repo_url, branch) pair back to its conceptual tier.
// Sessions are detected by repo_url path layout (under the session dir);
// personal by matching the configured personal repo; project by matching
// the workspace URL; inherited by membership in the supplied URL set;
// everything else is external.
func TierForRepoURL(ws gitmsg.Workspace, repoURL protocol.RepoID, inheritedURLs []protocol.RepoID) Tier {
	if repoURL == "" {
		return TierProject
	}
	if ws.RepoURL != "" && repoURL == ws.RepoURL {
		return TierProject
	}
	if strings.HasPrefix(string(repoURL), "local:") {
		path := PathFromLocalURL(string(repoURL))
		if dir, err := SessionDir(); err == nil && samePath(filepath.Dir(path), dir) {
			return TierSession
		}
		if p, err := settings.PersonalRepoPath(); err == nil && samePath(path, p) {
			return TierPersonal
		}
		return TierExternal
	}
	for _, u := range inheritedURLs {
		if u == repoURL {
			return TierInherited
		}
	}
	return TierExternal
}

// AllTierRepoURLs returns the repo_url of each initialized tier in priority order: workspace, personal, then each session of the workspace.
func AllTierRepoURLs(ws gitmsg.Workspace) []protocol.RepoID {
	urls := make([]protocol.RepoID, 0, 4)
	if ws.RepoURL != "" {
		urls = append(urls, ws.RepoURL)
	}
	if p, err := settings.PersonalRepoPath(); err == nil && git.BareRepoExists(p) {
		urls = append(urls, LocalRepoURL(p))
	}
	for _, p := range listSessionReposForWorkspace(ws) {
		urls = append(urls, LocalRepoURL(p))
	}
	return urls
}

// listSessionRepos returns every session bare-repo path under the session dir.
func listSessionRepos() []string {
	dir, err := SessionDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if git.BareRepoExists(p) {
			paths = append(paths, p)
		}
	}
	return paths
}

// listSessionReposForWorkspace returns the session repos whose memo.workspace-url is the identity of the workspace, or every session when it is empty.
func listSessionReposForWorkspace(ws gitmsg.Workspace) []string {
	all := listSessionRepos()
	if ws.RepoURL == "" {
		return all
	}
	out := make([]string, 0, len(all))
	for _, p := range all {
		if SessionWorkspaceURL(p) == ws.RepoURL {
			out = append(out, p)
		}
	}
	return out
}

// --- internal helpers ---

func samePath(a, b string) bool {
	ar, err := filepath.Abs(a)
	if err != nil {
		ar = a
	}
	br, err := filepath.Abs(b)
	if err != nil {
		br = b
	}
	return ar == br
}

// writeErrorCode returns INVALID_ARGUMENT for a refused session id, else the code of the caller.
func writeErrorCode(err error, code string) string {
	if errors.Is(err, errSessionID) {
		return result.InvalidArgument
	}
	return code
}

// generateSessionID returns a session id from the UTC date of the value and a hash of the identity of the workspace.
func generateSessionID(ws gitmsg.Workspace) string {
	return ws.Now.UTC().Format("20060102") + "-" + text.ShortHash(string(ws.RepoURL))
}
