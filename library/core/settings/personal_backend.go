// personal_backend.go - Backend reading/writing refs/gitmsg/core/config in
// the personal bare repo. The repo path is resolved via GITSOCIAL_PERSONAL_REPO
// or the default ~/.config/gitsocial/personal/. When the path is unset or the
// repo is missing, Get returns ("", false) and Set returns a clear error;
// resolution then falls through to local/default.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// PersonalConfigExt is the extension name used under refs/gitmsg/<ext>/config.
const PersonalConfigExt = "core"

// PersonalRepoPath returns the configured (or default) path to the personal
// bare repo. The path may not exist yet; callers should check via
// PersonalRepoExists or by attempting an operation.
func PersonalRepoPath() (string, error) {
	if v := strings.TrimSpace(os.Getenv("GITSOCIAL_PERSONAL_REPO")); v != "" {
		return expandHome(v), nil
	}
	dir, err := UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "gitsocial", "personal"), nil
}

// PersonalRepoExists reports whether a bare repo is initialized at the
// resolved personal-repo path.
func PersonalRepoExists() bool {
	path, err := PersonalRepoPath()
	if err != nil {
		return false
	}
	return git.BareRepoExists(path)
}

// EnsurePersonalRepo creates the personal bare repo at the resolved path if
// missing. Returns the resolved path.
func EnsurePersonalRepo() (string, error) {
	path, err := PersonalRepoPath()
	if err != nil {
		return "", err
	}
	if err := git.EnsureBareRepo(path); err != nil {
		return "", err
	}
	return path, nil
}

// personalConfigBackend stores ScopePersonalConfig values in
// refs/gitmsg/core/config of the personal bare repo. The path is resolved
// lazily on each call so a freshly-initialized repo (created between Manager
// construction and a Set) is picked up without re-creating the Manager.
type personalConfigBackend struct{}

// NewPersonalConfigBackend returns the personal-config-ref-backed source.
func NewPersonalConfigBackend() *personalConfigBackend { return &personalConfigBackend{} }

// Scope returns the personal config scope.
func (b *personalConfigBackend) Scope() Scope { return ScopePersonalConfig }

// Get returns the value of key from refs/gitmsg/core/config. Returns ("", false)
// when the personal repo isn't initialized, the ref doesn't exist yet, or the
// key isn't present. The personal repo is a soft dependency — its absence
// must not break Resolve for ScopeLocal keys.
func (b *personalConfigBackend) Get(key string) (string, bool) {
	path, err := PersonalRepoPath()
	if err != nil || !git.BareRepoExists(path) {
		return "", false
	}
	config := gitmsg.ReadExtConfigOrNone(path, PersonalConfigExt)
	if config == nil {
		return "", false
	}
	v, ok := config[key]
	if !ok {
		return "", false
	}
	return jsonValueToString(v), true
}

// Set writes value for key into refs/gitmsg/core/config, auto-initializing
// the bare repo at PersonalRepoPath() if it doesn't exist. This keeps the
// "first write just works" UX: a user setting a pref via the CLI or TUI
// doesn't need to know about `gitsocial personal init` — that command is only
// required when they want to attach a remote and sync.
func (b *personalConfigBackend) Set(key, value string) error {
	if err := Validate(key, value); err != nil {
		return err
	}
	path, err := EnsurePersonalRepo()
	if err != nil {
		return fmt.Errorf("ensure personal repo: %w", err)
	}
	config, err := gitmsg.ReadExtConfig(path, PersonalConfigExt)
	if err != nil {
		return fmt.Errorf("read personal config: %w", err)
	}
	if config == nil {
		config = make(map[string]interface{})
	}
	config[key] = value
	if err := gitmsg.WriteExtConfig(path, PersonalConfigExt, config); err != nil {
		return fmt.Errorf("write personal config: %w", err)
	}
	return nil
}

// GetWorkspaceMode returns the fetch mode recorded for a specific repo URL,
// or "" when nothing has been set. Workspace modes live in personal config
// under the "fetch.workspace_modes" key as a JSON object (repoURL → mode).
func GetWorkspaceMode(repoURL protocol.RepoID) string {
	if repoURL == "" {
		return ""
	}
	return personalObject(workspaceModesKey)[repoURL]
}

// WriteWorkspaceMode persists the fetch mode for a repo URL, auto-initializing
// the personal repo as Set does. Pass mode="" to remove the entry.
func WriteWorkspaceMode(repoURL protocol.RepoID, mode string) error {
	if repoURL == "" {
		return fmt.Errorf("repo URL required")
	}
	return writePersonalObjectEntry(workspaceModesKey, string(repoURL), mode)
}

// workspaceModesKey is the personal-config key under which the per-repo mode
// map is stored. Kept private — callers use Get/WriteWorkspaceMode.
const workspaceModesKey = "fetch.workspace_modes"

// LoadWorkspaceModes reads the entire per-repo mode map. Used by overlay to
// populate Settings.Fetch.WorkspaceModes so legacy readers see synced values.
func LoadWorkspaceModes() map[protocol.RepoID]string {
	return personalObject(workspaceModesKey)
}

// notificationLevelsKey is the personal-config key of the object from repository identity to notification level.
const notificationLevelsKey = "notifications.levels"

// The notification levels of a repository; no entry is the level default.
const (
	LevelAll     = "all"
	LevelDefault = "default"
	LevelOff     = "off"
)

// NotificationLevels reads the stored level of each repository, after a clear of the config memo so a level that another process wrote is seen.
func NotificationLevels() map[protocol.RepoID]string {
	if path, err := PersonalRepoPath(); err == nil {
		gitmsg.InvalidateExtConfig(path, PersonalConfigExt)
	}
	return personalObject(notificationLevelsKey)
}

// WriteNotificationLevel stores the level of a repository under its identity, all with its set time; default removes the entry.
func WriteNotificationLevel(identity protocol.RepoID, level string, setAt time.Time) error {
	if identity == "" {
		return fmt.Errorf("repository required")
	}
	switch level {
	case LevelAll:
		return writePersonalObjectEntry(notificationLevelsKey, string(identity), LevelAll+" "+setAt.UTC().Format(time.RFC3339))
	case LevelOff:
		return writePersonalObjectEntry(notificationLevelsKey, string(identity), LevelOff)
	case LevelDefault:
		return writePersonalObjectEntry(notificationLevelsKey, string(identity), "")
	}
	return fmt.Errorf("invalid level %q: use all, default or off", level)
}

// NotificationLevel returns the level of a repository and the set time of all: its own entry, else the entry of the workspace for a registered fork, else default.
func NotificationLevel(levels map[protocol.RepoID]string, repoURL, workspaceURL protocol.RepoID, forks []protocol.RepoID) (string, time.Time) {
	value, ok := levels[repoURL]
	if !ok && slices.Contains(forks, repoURL) {
		value = levels[workspaceURL]
	}
	word, setTime, _ := strings.Cut(value, " ")
	switch word {
	case LevelOff:
		return LevelOff, time.Time{}
	case LevelAll:
		if at, err := time.Parse(time.RFC3339, setTime); err == nil {
			return LevelAll, at
		}
	}
	return LevelDefault, time.Time{}
}

// MoveOldWorkspaceKeys gives each key of the notification levels and the fetch modes that has user information its identity, one time, for a workspace whose address has user information; a value under the identity wins. It returns the identity of the workspace by the old rule when that differs, so the caller can remove the cache rows of it, and true when it removed a key with user information, which stays in the history of the settings ref.
func MoveOldWorkspaceKeys(address protocol.Address) (protocol.RepoID, bool, error) {
	old := oldIdentityRule(address)
	if old == protocol.IdentityOf(address) {
		return "", false, nil
	}
	path, err := PersonalRepoPath()
	if err != nil || !git.BareRepoExists(path) {
		return old, false, nil
	}
	gitmsg.InvalidateExtConfig(path, PersonalConfigExt)
	config, err := gitmsg.ReadExtConfig(path, PersonalConfigExt)
	if err != nil || config == nil {
		return old, false, err
	}
	moved := false
	for _, key := range []string{notificationLevelsKey, workspaceModesKey} {
		if object, ok := config[key].(map[string]interface{}); ok {
			if identities, changed := identityKeys(object); changed {
				config[key], moved = identities, true
			}
		}
	}
	if !moved {
		return old, false, nil
	}
	if err := gitmsg.WriteExtConfig(path, PersonalConfigExt, config); err != nil {
		return old, false, fmt.Errorf("move the settings of the workspace: %w", err)
	}
	return old, true, nil
}

// identityKeys returns a copy of an object whose keys are repositories, with the identity in place of each key that has user information, and true when it changed a key; a value under the identity wins, else the value of the first such key in sorted order.
func identityKeys(object map[string]interface{}) (map[string]interface{}, bool) {
	out := make(map[string]interface{}, len(object))
	var moved []string
	for key, value := range object {
		if protocol.WithoutUserInformation(key) != key {
			moved = append(moved, key)
		} else {
			out[key] = value
		}
	}
	slices.Sort(moved)
	for _, key := range moved {
		if identity := protocol.NormalizeURL(key); identity != "" {
			if _, has := out[string(identity)]; !has {
				out[string(identity)] = object[key]
			}
		}
	}
	return out, len(moved) > 0
}

// oldIdentityRule returns the identity of an address by the rule before the identity lost its user information, which never kept it for s3; it serves only MoveOldWorkspaceKeys.
func oldIdentityRule(address protocol.Address) protocol.RepoID {
	identity := protocol.IdentityOf(address)
	stripped, removed := protocol.StripUserInformation(address)
	scheme, rest, ok := strings.Cut(string(identity), "://")
	if !removed || !ok || scheme == "s3" {
		return identity
	}
	_, textRest, _ := strings.Cut(string(address), "://")
	_, strippedRest, _ := strings.Cut(string(stripped), "://")
	return protocol.RepoID(scheme + "://" + strings.ToLower(textRest[:len(textRest)-len(strippedRest)]) + rest)
}

// personalObject returns the string entries of the object under key in the personal config, each key with user information as its identity, or nil.
func personalObject(key string) map[protocol.RepoID]string {
	path, err := PersonalRepoPath()
	if err != nil || !git.BareRepoExists(path) {
		return nil
	}
	config := gitmsg.ReadExtConfigOrNone(path, PersonalConfigExt)
	if config == nil {
		return nil
	}
	raw, ok := config[key].(map[string]interface{})
	if !ok {
		return nil
	}
	raw, _ = identityKeys(raw)
	out := make(map[protocol.RepoID]string, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			out[protocol.RepoID(k)] = s
		}
	}
	return out
}

// writePersonalObjectEntry sets one entry of the object under key in the personal config, or removes it for an empty value, and gives each key with user information its identity; an empty object is removed.
func writePersonalObjectEntry(key, entry, value string) error {
	path, err := EnsurePersonalRepo()
	if err != nil {
		return fmt.Errorf("ensure personal repo: %w", err)
	}
	config, err := gitmsg.ReadExtConfig(path, PersonalConfigExt)
	if err != nil {
		return fmt.Errorf("read personal config: %w", err)
	}
	if config == nil {
		config = make(map[string]interface{})
	}
	object, _ := config[key].(map[string]interface{})
	object, _ = identityKeys(object)
	if value == "" {
		delete(object, entry)
	} else {
		object[entry] = value
	}
	if len(object) == 0 {
		delete(config, key)
	} else {
		config[key] = object
	}
	if err := gitmsg.WriteExtConfig(path, PersonalConfigExt, config); err != nil {
		return fmt.Errorf("write personal config: %w", err)
	}
	return nil
}

// --- helpers ---

// expandHome resolves a leading "~/" or bare "~" against $HOME.
func expandHome(p string) string {
	if !strings.HasPrefix(p, "~/") && p != "~" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}

// jsonValueToString renders a JSON-decoded value (string/bool/number) back to
// the canonical string form the legacy Get returns, so callers see consistent
// strings regardless of which backend serviced the read.
func jsonValueToString(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		// json.Unmarshal decodes numbers as float64; render ints without ".0".
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%v", x)
	}
	return fmt.Sprintf("%v", v)
}
