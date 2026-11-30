// settings_test.go - Tests for the settings commands' text and JSON output
package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

// settingsListRepo returns a repo and cache dir with the personal repo pointed at a temp path.
func settingsListRepo(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	return initCLITestRepo(t), t.TempDir()
}

func TestSettingsList_printsDescriptionUnderEachKey(t *testing.T) {
	dir, cacheDir := settingsListRepo(t)
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "settings", "list")
	if code != 0 {
		t.Fatalf("settings list: exit %d\n%s%s", code, stdout, stderr)
	}
	spec, ok := settings.Lookup("fetch.parallel")
	if !ok {
		t.Fatal("Lookup(fetch.parallel) found no registry entry")
	}
	if !strings.Contains(stdout, "fetch.parallel = 4\n  "+spec.Desc+"\n") {
		t.Errorf("settings list does not print fetch.parallel with its description:\n%s", stdout)
	}
	if strings.Contains(stdout, "fetch.workspace_mode = (per-repo)\n\n") {
		t.Errorf("a key with no description printed a blank line:\n%s", stdout)
	}
}

func TestSettingsList_jsonCarriesDescription(t *testing.T) {
	dir, cacheDir := settingsListRepo(t)
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "settings", "list")
	if code != 0 {
		t.Fatalf("settings list --json: exit %d\n%s%s", code, stdout, stderr)
	}
	var items []struct {
		Key         string `json:"key"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(stdout), &items); err != nil {
		t.Fatalf("unmarshal settings list --json: %v\n%s", err, stdout)
	}
	byKey := map[string]string{}
	for _, item := range items {
		byKey[item.Key] = item.Description
	}
	spec, _ := settings.Lookup("fetch.parallel")
	if byKey["fetch.parallel"] != spec.Desc {
		t.Errorf("fetch.parallel description = %q, want %q", byKey["fetch.parallel"], spec.Desc)
	}
	if byKey["fetch.workspace_mode"] != "" {
		t.Errorf("fetch.workspace_mode is outside the registry, description = %q, want empty", byKey["fetch.workspace_mode"])
	}
}

// TestSettings_readTheOldKeyOneTime: the level and the mode of a workspace whose origin has a token move from the key of the old identity rule to the identity at the first command, the old key is gone, and a value under the new key wins.
func TestSettings_readTheOldKeyOneTime(t *testing.T) {
	const old, identity = "https://user:tok@example.invalid/o/r", "https://example.invalid/o/r"
	for _, newLevel := range []string{"", "all 2026-01-02T03:04:05Z"} {
		dir, cacheDir := settingsListRepo(t)
		runGit(t, dir, "remote", "set-url", "origin", "https://User:ToK@example.invalid/o/r.git")
		path, err := settings.EnsurePersonalRepo()
		if err != nil {
			t.Fatal(err)
		}
		levels := map[string]interface{}{old: "off", "https://user:tok@example.invalid/other/r": "off"}
		if newLevel != "" {
			levels[identity] = newLevel
		}
		if err := gitmsg.WriteExtConfig(path, settings.PersonalConfigExt, map[string]interface{}{
			"notifications.levels": levels, "fetch.workspace_modes": map[string]interface{}{old: "*"},
		}); err != nil {
			t.Fatal(err)
		}
		for run := range 3 {
			args := []string{"notifications", "level"}
			if run > 0 {
				args = append(args, "--json")
			}
			stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
			if code != 0 || strings.Contains(stdout+stderr, "user:tok") || strings.Count(stderr, settingsHistoryLine) != map[int]int{0: 1}[run] {
				t.Fatalf("notifications level, run %d: exit %d, stdout %q, stderr %q, want the line about the history at the first run only", run, code, stdout, stderr)
			}
			gitmsg.InvalidateExtConfig(path, settings.PersonalConfigExt)
			config, err := gitmsg.ReadExtConfig(path, settings.PersonalConfigExt)
			raw, _ := json.Marshal(config)
			wantLevel := "off"
			if newLevel != "" {
				wantLevel = newLevel
			}
			if err != nil || strings.Contains(strings.ToLower(string(raw)), "tok") || settings.NotificationLevels()[identity] != wantLevel || settings.GetWorkspaceMode(identity) != "*" || !strings.Contains(string(raw), `"https://example.invalid/other/r":"off"`) {
				t.Errorf("personal config after the command = %s, %v; want the level %q and the mode * under %s", raw, err, wantLevel, identity)
			}
		}
	}
}

// TestSettings_eachKeyByIdentity: in a workspace with a plain origin, a level under a key with user information of another repository is found by its identity, printed one time by its identity, and a write of a level gives each key its identity.
func TestSettings_eachKeyByIdentity(t *testing.T) {
	dir, cacheDir := settingsListRepo(t)
	path, err := settings.EnsurePersonalRepo()
	if err != nil {
		t.Fatal(err)
	}
	const other = "https://example.invalid/other/r"
	if err := gitmsg.WriteExtConfig(path, settings.PersonalConfigExt, map[string]interface{}{
		"notifications.levels":  map[string]interface{}{"https://user:tok@example.invalid/other/r": "off", "https://zed:tok2@example.invalid/other/r": "all 2026-01-02T03:04:05Z"},
		"fetch.workspace_modes": map[string]interface{}{"https://user:tok@example.invalid/other/r": "*"},
	}); err != nil {
		t.Fatal(err)
	}
	if out := mustRunCLI(t, dir, cacheDir, "notifications", "level", other); !strings.Contains(out, other+"  off") {
		t.Errorf("notifications level %s = %q, want the level of the old key", other, out)
	}
	for _, args := range [][]string{{"notifications", "level"}, {"--json", "notifications", "level"}} {
		if out := mustRunCLI(t, dir, cacheDir, args...); strings.Count(out, other) != 1 || strings.Contains(out, "tok") {
			t.Errorf("%v = %q, want the identity one time and no token", args, out)
		}
	}
	if settings.GetWorkspaceMode(other) != "*" {
		t.Errorf("GetWorkspaceMode(%s) = %q, want the mode of the old key", other, settings.GetWorkspaceMode(other))
	}
	mustRunCLI(t, dir, cacheDir, "notifications", "level", "all")
	gitmsg.InvalidateExtConfig(path, settings.PersonalConfigExt)
	config, err := gitmsg.ReadExtConfig(path, settings.PersonalConfigExt)
	raw, _ := json.Marshal(config["notifications.levels"])
	if err != nil || strings.Contains(string(raw), "tok") || !strings.Contains(string(raw), `"`+other+`":"off"`) {
		t.Errorf("levels after a write of a level = %s, %v; want each key as its identity", raw, err)
	}
	if err := settings.WriteWorkspaceMode("https://example.invalid/third/r", "default"); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(path, settings.PersonalConfigExt)
	config, _ = gitmsg.ReadExtConfig(path, settings.PersonalConfigExt)
	if raw, _ := json.Marshal(config); strings.Contains(string(raw), "tok") || !strings.Contains(string(raw), `"`+other+`":"*"`) {
		t.Errorf("personal config after a write of a mode = %s; want each key as its identity", raw)
	}
}
