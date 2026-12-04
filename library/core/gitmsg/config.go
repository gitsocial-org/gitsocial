// config.go - Extension configuration stored in git refs
package gitmsg

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

const configVersion = "0.1.0"

var extConfigCache sync.Map // "workdir\x00ext" → map[string]interface{}

var (
	extConfigMu   sync.Mutex
	extConfigGens = map[string]uint64{} // workdir → the count of clears; a read that started before a clear stores nothing
)

// extConfigRef returns the git ref path for an extension's config.
func extConfigRef(ext string) string {
	return fmt.Sprintf("refs/gitmsg/%s/config", ext)
}

// ReadExtConfig reads an extension's configuration from git ref.
func ReadExtConfig(workdir, ext string) (map[string]interface{}, error) {
	key := extConfigKey(workdir, ext)
	if v, ok := extConfigCache.Load(key); ok {
		if v == nil {
			return nil, nil
		}
		return v.(map[string]interface{}), nil
	}
	gen := extConfigGen(workdir)
	config := readExtConfigUncached(workdir, ext)
	extConfigMu.Lock()
	if extConfigGens[workdir] == gen {
		extConfigCache.Store(key, config)
	}
	extConfigMu.Unlock()
	return config, nil
}

// readExtConfigUncached reads an extension's config ref, skipping the cache.
func readExtConfigUncached(workdir, ext string) map[string]interface{} {
	// One git process: a missing ref fails the log as a missing hash did the rev-parse.
	result, err := git.ExecGit(workdir, []string{"log", "-1", "--format=%B", extConfigRef(ext), "--"})
	if err != nil {
		slog.Debug("read ext config message", "error", err, "ext", ext)
		return nil
	}
	msg := result.Stdout
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(msg)), &config); err != nil {
		slog.Warn("ext config JSON parse", "error", err, "ext", ext)
		return nil
	}
	return config
}

// extConfigKey returns the memo key of the config of an extension in a workdir.
func extConfigKey(workdir, ext string) string {
	return workdir + "\x00" + ext
}

// extConfigGen returns the count of clears of the config memo of a workdir.
func extConfigGen(workdir string) uint64 {
	extConfigMu.Lock()
	defer extConfigMu.Unlock()
	return extConfigGens[workdir]
}

// InvalidateExtConfig clears the cached config for an extension.
func InvalidateExtConfig(workdir, ext string) {
	extConfigMu.Lock()
	defer extConfigMu.Unlock()
	extConfigGens[workdir]++
	extConfigCache.Delete(extConfigKey(workdir, ext))
}

// invalidateExtConfigs clears the cached config of each extension in a workdir.
func invalidateExtConfigs(workdir string) {
	extConfigMu.Lock()
	defer extConfigMu.Unlock()
	extConfigGens[workdir]++
	prefix := extConfigKey(workdir, "")
	extConfigCache.Range(func(key, _ any) bool {
		if strings.HasPrefix(key.(string), prefix) {
			extConfigCache.Delete(key)
		}
		return true
	})
}

// WriteExtConfig writes an extension's configuration to git ref. Writing
// content identical to what the ref already holds is a no-op: without that
// guard every repeated set (e.g. under a cron) would grow the config ref by
// one commit each time.
func WriteExtConfig(workdir, ext string, config map[string]interface{}) error {
	if config["version"] == nil {
		config["version"] = configVersion
	}

	content, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	ref := extConfigRef(ext)
	var parent string
	if existingHash, err := git.ReadRef(workdir, ref); err == nil {
		parent = existingHash
		if msg, err := git.GetCommitMessage(workdir, existingHash); err == nil && strings.TrimSpace(msg) == string(content) {
			return nil
		}
	}

	commitHash, err := git.CreateCommitTree(workdir, string(content), parent)
	if err != nil {
		return fmt.Errorf("create config commit: %w", err)
	}

	if err := git.WriteRef(workdir, ref, commitHash); err != nil {
		return fmt.Errorf("write config ref: %w", err)
	}

	InvalidateExtConfig(workdir, ext)
	return nil
}

// GetExtConfigValue retrieves a single config value for an extension.
func GetExtConfigValue(workdir, ext, key string) (string, bool) {
	config, _ := ReadExtConfig(workdir, ext)
	if config == nil {
		return "", false
	}

	val, ok := config[key]
	if !ok {
		return "", false
	}

	switch v := val.(type) {
	case string:
		return v, v != ""
	case float64:
		return fmt.Sprintf("%v", v), true
	case bool:
		return fmt.Sprintf("%v", v), true
	default:
		return fmt.Sprintf("%v", v), true
	}
}

// SetExtConfigValue sets a single config value for an extension; true and false are stored as JSON booleans, and a key that holds an object or a list, stored or by its definition, is refused.
func SetExtConfigValue(workdir, ext, key, value string) error {
	config, _ := ReadExtConfig(workdir, ext)
	if config == nil {
		config = make(map[string]interface{})
	}
	switch {
	case ext == "core" && key == "site":
		return fmt.Errorf("site holds an object: set its values with gitsocial config site set <key> <value>")
	case ext == "pm" && key == "boards":
		return fmt.Errorf("boards holds a list of boards: the board config has no command yet")
	case IsStructuredConfigValue(config[key]):
		return fmt.Errorf("%s holds an object or a list: set it with the commands of the %s extension", key, ext)
	}

	switch value {
	case "true":
		config[key] = true
	case "false":
		config[key] = false
	default:
		config[key] = value
	}

	return WriteExtConfig(workdir, ext, config)
}

// DeleteExtConfigKey removes a config key from an extension.
func DeleteExtConfigKey(workdir, ext, key string) error {
	config, _ := ReadExtConfig(workdir, ext)
	if config == nil {
		return nil
	}

	delete(config, key)

	return WriteExtConfig(workdir, ext, config)
}

// IsStructuredConfigValue reports whether a stored config value is a JSON object or array, which no text edit replaces.
func IsStructuredConfigValue(value interface{}) bool {
	switch value.(type) {
	case map[string]interface{}, []interface{}:
		return true
	}
	return false
}

type ConfigKeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ListExtConfig returns all config key-value pairs for an extension, sorted by key.
func ListExtConfig(workdir, ext string) []ConfigKeyValue {
	config, _ := ReadExtConfig(workdir, ext)
	if config == nil {
		return nil
	}

	result := make([]ConfigKeyValue, 0, len(config))
	for key, val := range config {
		var value string
		switch v := val.(type) {
		case string:
			value = v
		default:
			value = fmt.Sprintf("%v", v)
		}
		result = append(result, ConfigKeyValue{Key: key, Value: value})
	}
	slices.SortFunc(result, func(a, b ConfigKeyValue) int { return strings.Compare(a.Key, b.Key) })
	return result
}

// IsBranchConfigurable reports whether an extension may store its content on a configured branch.
func IsBranchConfigurable(ext string) bool {
	return ext == "social"
}

// GetExtBranch returns an extension's content branch, honoring a configured one only where it is configurable.
func GetExtBranch(workdir, ext string) string {
	if IsBranchConfigurable(ext) {
		if val, ok := GetExtConfigValue(workdir, ext, "branch"); ok {
			return val
		}
	}
	return "gitmsg/" + ext
}

// IsExtInitialized reports whether an extension's config carries the version every config requires.
func IsExtInitialized(workdir, ext string) bool {
	_, ok := GetExtConfigValue(workdir, ext, "version")
	return ok
}

// GetExtBranches returns all local gitmsg/* branch names.
func GetExtBranches(workdir string) []string {
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref", "--format=%(refname:short)", "refs/heads/gitmsg/",
	})
	if err != nil || result.Stdout == "" {
		return nil
	}
	var branches []string
	for _, line := range strings.Split(strings.TrimSpace(result.Stdout), "\n") {
		if line != "" {
			branches = append(branches, line)
		}
	}
	return branches
}
