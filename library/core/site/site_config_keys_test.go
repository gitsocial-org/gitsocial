// site_config_keys_test.go - Tests for the one-key write of the site config
package site

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// siteTestWorkspace returns the workspace of a new repository with an origin remote.
func siteTestWorkspace(t *testing.T) gitmsg.Workspace {
	t.Helper()
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", "https://example.com/o/r.git"}); err != nil {
		t.Fatal(err)
	}
	return gitmsg.ReadWorkspace(workdir)
}

// configTipOf returns the tip of the core config ref, "" when there is none.
func configTipOf(dir string) string {
	tip, _ := git.ReadRef(dir, "refs/gitmsg/core/config")
	return tip
}

// TestSetWorkspaceSiteValue_eachKey checks that a set of each key stores the value that the push publishes, and that a value that the rule refuses, or an unknown key, writes nothing.
func TestSetWorkspaceSiteValue_eachKey(t *testing.T) {
	ws := siteTestWorkspace(t)
	for _, tt := range []struct{ key, value, stored, refused string }{
		{"title", "  A title  ", "A title", ""},
		{"description", "  One line  ", "One line", strings.Repeat("x", SiteConfigMaxDescription+1)},
		{"accent", "#0a7", "#0a7", "red"},
		{"accentDark", "#00dddd", "#00dddd", "#12"},
		{"favicon", " favicon.png ", "favicon.png", "../x.png"},
		{"image", "https://cdn.example/og.png", "https://cdn.example/og.png", "ftp://x/og.png"},
		{"url", "https://example.com", "https://example.com/", "https://example.com/?q=1"},
		{"publish", " TRUE ", "true", "yes"},
		{"pages", "false", "false", "1"},
		{"forkPullRequests", "true", "true", ""},
		{"objectStore", "false", "false", "off"},
		{"filesInclude", " docs/*.txt , /abs ", "docs/*.txt", "/abs"},
		{"filesExclude", "secret/*", "secret/*", ".."},
	} {
		stored, err := SetWorkspaceSiteValue(ws, tt.key, tt.value)
		if err != nil || stored != tt.stored {
			t.Errorf("SetWorkspaceSiteValue(%s, %q) = %q, %v, want %q", tt.key, tt.value, stored, err, tt.stored)
			continue
		}
		published, err := ReadWorkspaceSiteCustomization(ws)
		if err != nil || SiteValue(published, tt.key) != stored {
			t.Errorf("after the set of %s the push publishes %q (%v), want the stored %q", tt.key, SiteValue(published, tt.key), err, stored)
		}
		if tt.refused == "" {
			continue
		}
		before := configTipOf(ws.Dir)
		if _, err := SetWorkspaceSiteValue(ws, tt.key, tt.refused); err == nil || !strings.Contains(err.Error(), tt.key) {
			t.Errorf("SetWorkspaceSiteValue(%s, %q) error = %v, want a refusal that names the key", tt.key, tt.refused, err)
		}
		if after := configTipOf(ws.Dir); after != before {
			t.Errorf("a refused set of %s moved the config ref", tt.key)
		}
	}
	before := configTipOf(ws.Dir)
	if _, err := SetWorkspaceSiteValue(ws, "avatarManifest", "x"); err == nil || !strings.Contains(err.Error(), "avatarManifest") {
		t.Errorf("SetWorkspaceSiteValue(avatarManifest) error = %v, want an unknown key that names the key", err)
	}
	if after := configTipOf(ws.Dir); after != before {
		t.Error("a set of an unknown key moved the config ref")
	}
}

// TestSetWorkspaceSiteValue_keepsOtherKeys checks that a set of one key keeps each other key of the site object as it is stored, an unknown key, a long description, a JSON boolean and a value that fails validation included, and each other key of the core config.
func TestSetWorkspaceSiteValue_keepsOtherKeys(t *testing.T) {
	ws := siteTestWorkspace(t)
	long := strings.Repeat("d", 320)
	stored := map[string]interface{}{"title": "T", "extra": "x", "description": long, "publish": true, "accent": "red"}
	if err := gitmsg.WriteExtConfig(ws.Dir, "core", map[string]interface{}{"note": "kept", "site": stored}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetWorkspaceSiteValue(ws, "url", "https://example.com"); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(ws.Dir, "core")
	config, err := gitmsg.ReadExtConfig(ws.Dir, "core")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"title": "T", "extra": "x", "description": long, "publish": true, "accent": "red", "url": "https://example.com/"}
	if site, _ := config["site"].(map[string]interface{}); !reflect.DeepEqual(site, want) || config["note"] != "kept" {
		t.Errorf("core config after a set of url = %v, want the site object %v and note kept", config, want)
	}
}

// TestSetWorkspaceSiteValue_emptyRemovesTheKey checks that an empty value removes its key for each key, that the removal of the last key removes the site object, and that an object with an unknown key stays.
func TestSetWorkspaceSiteValue_emptyRemovesTheKey(t *testing.T) {
	ws := siteTestWorkspace(t)
	values := map[string]string{"title": "T", "description": "D", "accent": "#0a7", "accentDark": "#0dd", "favicon": "f.png", "image": "i.png", "url": "https://example.com/", "publish": "true", "pages": "true", "forkPullRequests": "true", "objectStore": "false", "filesInclude": "a/*", "filesExclude": "b/*"}
	for _, key := range SiteKeys() {
		if _, err := SetWorkspaceSiteValue(ws, key, values[key]); err != nil {
			t.Fatal(err)
		}
		if stored, err := SetWorkspaceSiteValue(ws, key, " "); err != nil || stored != "" {
			t.Errorf("SetWorkspaceSiteValue(%s, empty) = %q, %v, want the key removed", key, stored, err)
		}
		gitmsg.InvalidateExtConfig(ws.Dir, "core")
		config, _ := gitmsg.ReadExtConfig(ws.Dir, "core")
		if _, present := config["site"]; present {
			t.Errorf("after the removal of %s, the last key, the core config has site = %v, want no site object", key, config["site"])
		}
	}
	if err := gitmsg.WriteExtConfig(ws.Dir, "core", map[string]interface{}{"site": map[string]interface{}{"title": "T", "extra": "x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetWorkspaceSiteValue(ws, "title", ""); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(ws.Dir, "core")
	config, _ := gitmsg.ReadExtConfig(ws.Dir, "core")
	if site, _ := config["site"].(map[string]interface{}); !reflect.DeepEqual(site, map[string]interface{}{"extra": "x"}) {
		t.Errorf("site after the removal of the last known key = %v, want the unknown key kept", config["site"])
	}
}

// TestReadWorkspaceSiteCustomization_booleanPublish checks that a JSON boolean that an older binary stored for publish reads as "true".
func TestReadWorkspaceSiteCustomization_booleanPublish(t *testing.T) {
	ws := siteTestWorkspace(t)
	if err := gitmsg.WriteExtConfig(ws.Dir, "core", map[string]interface{}{"site": map[string]interface{}{"publish": true, "pages": false}}); err != nil {
		t.Fatal(err)
	}
	c, err := ReadWorkspaceSiteCustomization(ws)
	if err != nil || c.Publish != "true" || c.Pages != "false" {
		t.Errorf("ReadWorkspaceSiteCustomization() = %+v, %v, want publish true and pages false", c, err)
	}
}
