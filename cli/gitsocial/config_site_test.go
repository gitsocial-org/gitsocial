// config_site_test.go - Tests for config site: the keys, the one-key write and the values that a push publishes
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// storeRawSite writes a site object into the core config as a hand edit or an older binary does.
func storeRawSite(t *testing.T, dir string, raw map[string]interface{}) {
	t.Helper()
	config, err := gitmsg.ReadExtConfig(dir, "core")
	if err != nil {
		t.Fatal(err)
	}
	if config == nil {
		config = map[string]interface{}{}
	}
	config["site"] = raw
	if err := gitmsg.WriteExtConfig(dir, "core", config); err != nil {
		t.Fatal(err)
	}
}

// siteListJSON runs config site list --json with the args and returns the decoded object.
func siteListJSON(t *testing.T, dir, cacheDir string, args ...string) map[string]interface{} {
	t.Helper()
	out := mustRunCLI(t, dir, cacheDir, append([]string{"--json", "config", "site", "list"}, args...)...)
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("config site list --json is not a JSON object: %v\n%s", err, out)
	}
	return got
}

// TestConfigSite_effectiveEqualsThePush: config site get and list with --remote give the values that a push to that remote writes into site-config.json: no value that fails validation, and an override only when it is valid.
func TestConfigSite_effectiveEqualsThePush(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	fixture := &s3Fixture{bucket: "site-bucket", objects: map[string][]byte{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "add", "bucket", s3FixtureRemote(server.URL, "site-bucket/repo"))
	storeRawSite(t, dir, map[string]interface{}{"title": "T", "url": "https://a.example/", "publish": "false", "accent": "red"})
	for k, v := range map[string]string{"url": "ftp://bad", "pages": "true", "publish": " true "} {
		gitIn(t, dir, env, "config", "remote.bucket.gitsocial-site-"+k, v)
	}
	push := exec.Command(cliBinary(t), "-C", dir, "--cache-dir", t.TempDir(), "push", "bucket")
	push.Env = env
	if out, err := push.CombinedOutput(); err != nil {
		t.Fatalf("gitsocial push bucket: %v\n%s", err, out)
	}
	data, ok := fixture.object("repo/.gitsocial/site/site-config.json")
	var published map[string]interface{}
	if !ok || json.Unmarshal(data, &published) != nil {
		t.Fatalf("the push wrote no site-config.json: %q", data)
	}
	delete(published, "avatarManifest")
	if published["title"] != "T" || published["url"] != "https://a.example/" || published["publish"] != "true" {
		t.Fatalf("site-config.json = %v, want the case of the test: the shared title and url, publish by the override", published)
	}
	if got := siteListJSON(t, dir, cacheDir, "--remote", "bucket"); !reflect.DeepEqual(got, published) {
		t.Errorf("config site list --remote bucket --json = %v, want what the push published %v", got, published)
	}
	var text strings.Builder
	for _, k := range site.SiteKeys() {
		if v, ok := published[k]; ok {
			fmt.Fprintf(&text, "%s = %v\n", k, v)
		}
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "list", "--remote", "bucket"); out != text.String() {
		t.Errorf("config site list --remote bucket = %q, want %q", out, text.String())
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "get", "url", "--remote", "bucket"); out != fmt.Sprintf("%v\n", published["url"]) {
		t.Errorf("config site get url --remote bucket = %q, want the published %v", out, published["url"])
	}
}

// TestConfigSite_invalidStoredValueIsNotShown: a stored value that fails validation is not in config site get or list, as the push publishes nothing for it.
func TestConfigSite_invalidStoredValueIsNotShown(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	storeRawSite(t, dir, map[string]interface{}{"title": "T", "accent": "red"})
	_, stderr, code := runInProcess(t, dir, cacheDir, "config", "site", "get", "accent")
	if code != ExitError || !strings.Contains(stderr, "key not found: accent") {
		t.Errorf("config site get accent of a value that is not valid: exit %d, stderr %q, want key not found", code, stderr)
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "list"); out != "title = T\n" {
		t.Errorf("config site list = %q, want only the valid title", out)
	}
}

// TestConfigSiteSet_emptyLastKeyRemovesTheObject: config site set of the last key to an empty value removes the site object, as the TUI does.
func TestConfigSiteSet_emptyLastKeyRemovesTheObject(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "T")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "")
	config, err := gitmsg.ReadExtConfig(dir, "core")
	if err != nil {
		t.Fatal(err)
	}
	if site, present := config["site"]; present {
		t.Errorf("the core config has site = %v after the last key was set to empty, want no site object", site)
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "list"); out != "No site customization set\n" {
		t.Errorf("config site list = %q, want no customization", out)
	}
}

// TestConfigSiteList_jsonHasTheFields: config site list --json gives the site keys as strings, a stored JSON boolean as "true", and no other key of the site object, also not avatarManifest.
func TestConfigSiteList_jsonHasTheFields(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	storeRawSite(t, dir, map[string]interface{}{"title": "T", "publish": true, "avatarManifest": "abc", "extra": "x"})
	got := siteListJSON(t, dir, cacheDir)
	if len(got) != 2 || got["title"] != "T" || got["publish"] != "true" {
		t.Errorf("config site list --json = %v, want title T and publish \"true\" only", got)
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "get", "publish"); out != "true\n" {
		t.Errorf("config site get publish of a stored JSON boolean = %q, want true", out)
	}
	if _, _, code := runInProcess(t, dir, cacheDir, "config", "site", "get", "avatarManifest"); code != ExitError {
		t.Errorf("config site get avatarManifest: exit %d, want 1, because the push sets it", code)
	}
}

// TestConfigSiteList_warnOverAnUnreadableConfig: config site get and list over a core config that cannot be read exit 0 with no value and a warn line that names the ref.
func TestConfigSiteList_warnOverAnUnreadableConfig(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "T")
	damageConfig(t, dir, "core")
	out, stderr, code := runInProcess(t, dir, cacheDir, "config", "site", "list")
	if code != 0 || out != "No site customization set\n" || !strings.Contains(stderr, "WARN") || !strings.Contains(stderr, "refs/gitmsg/core/config") {
		t.Errorf("config site list over an unreadable config: exit %d, stdout %q, stderr %q, want no customization and a warn line that names the ref", code, out, stderr)
	}
}

// TestSiteKeys_oneDefinition: the site keys are the fields of SiteCustomization less avatarManifest and verified, and the help text of config site and config site set names each key and no other word as a key.
func TestSiteKeys_oneDefinition(t *testing.T) {
	keys := site.SiteKeys()
	var fields []string
	typ := reflect.TypeOf(site.SiteCustomization{})
	for i := range typ.NumField() {
		if tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ","); tag != "avatarManifest" && tag != "verified" {
			fields = append(fields, tag)
		}
	}
	if !reflect.DeepEqual(sortedCopy(keys), sortedCopy(fields)) {
		t.Errorf("site.SiteKeys() = %v, want the fields of SiteCustomization %v", keys, fields)
	}
	_, table, _ := strings.Cut(newSiteConfigCmd().Long, "Keys:\n")
	table, _, _ = strings.Cut(table, "\n\n")
	lines := strings.Split(table, "\n")
	helpKeys := make([]string, 0, len(lines))
	for _, line := range lines {
		helpKeys = append(helpKeys, strings.Fields(line)[0])
	}
	if !reflect.DeepEqual(sortedCopy(helpKeys), sortedCopy(keys)) {
		t.Errorf("the keys of config site --help = %v, want %v", helpKeys, keys)
	}
	_, valid, _ := strings.Cut(newSiteConfigSetCmd().Long, "Valid keys: ")
	valid, _, _ = strings.Cut(valid, ".\n")
	if setKeys := strings.Split(strings.ReplaceAll(valid, "\n", " "), ", "); !reflect.DeepEqual(sortedCopy(setKeys), sortedCopy(keys)) {
		t.Errorf("the valid keys of config site set --help = %v, want %v", setKeys, keys)
	}
}

// sortedCopy returns the strings in sorted order, with the input unchanged.
func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// TestConfigSiteSet_remoteOverride: config site set --remote stores the override by the rule of the key, prints it with the remote, and refuses a key that a remote cannot override.
func TestConfigSiteSet_remoteOverride(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "set", "url", "https://n.example", "--remote", "origin"); !strings.Contains(out, `remote "origin": url = https://n.example/`) {
		t.Errorf("config site set url --remote origin = %q, want the remote and the stored value", out)
	}
	if out := mustRunCLI(t, dir, cacheDir, "config", "site", "get", "url", "--remote", "origin"); out != "https://n.example/\n" {
		t.Errorf("config site get url --remote origin = %q, want the override with a trailing slash", out)
	}
	out := mustRunCLI(t, dir, cacheDir, "--json", "config", "site", "set", "pages", "TRUE", "--remote", "origin")
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil || got["remote"] != "origin" || got["key"] != "pages" || got["value"] != "true" {
		t.Errorf("config site set pages --remote origin --json = %s, want remote, key and the stored value", out)
	}
	if _, stderr, code := runInProcess(t, dir, cacheDir, "config", "site", "set", "title", "x", "--remote", "origin"); code != ExitError || !strings.Contains(stderr, "not overridable per remote") {
		t.Errorf("config site set title --remote origin: exit %d, stderr %q, want a refusal", code, stderr)
	}
}

// TestSiteWriters_keepAnUnknownKey: the site writes of mirror and config site set change one key and keep a key of the site object that is no site key; config site set of an empty value removes its key.
func TestSiteWriters_keepAnUnknownKey(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	storeRawSite(t, dir, map[string]interface{}{"extra": "x", "accent": "#0a7"})
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cfg := &Config{WorkDir: dir, CacheDir: cacheDir, JSONOutput: true, Workspace: gitmsg.ReadWorkspace(dir)}
	if _, err := applyMirrorSiteConfig(cmd, cfg, &mirrorFlags{url: "https://m.example"}); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(dir, "core")
	if config, _ := gitmsg.ReadExtConfig(dir, "core"); config["site"].(map[string]interface{})["extra"] != "x" {
		t.Errorf("site after mirror = %v, want the unknown key kept", config["site"])
	}
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "accent", "")
	gitmsg.InvalidateExtConfig(dir, "core")
	config, err := gitmsg.ReadExtConfig(dir, "core")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"extra": "x", "url": "https://m.example/", "pages": "true"}
	if got, _ := config["site"].(map[string]interface{}); !reflect.DeepEqual(got, want) {
		t.Errorf("site after mirror and config site set accent \"\" = %v, want %v", config["site"], want)
	}
}
