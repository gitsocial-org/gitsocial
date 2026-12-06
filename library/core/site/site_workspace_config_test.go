// site_workspace_config_test.go - The workspace site config round trip: every json key survives the writer and the reader.
package site

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// siteConfigJSONKeys lists the json tag names SiteCustomization declares, less avatarManifest, which only the push sets.
func siteConfigJSONKeys() []string {
	t := reflect.TypeOf(SiteCustomization{})
	keys := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		if tag, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); tag != "avatarManifest" {
			keys = append(keys, tag)
		}
	}
	sort.Strings(keys)
	return keys
}

// sortedKeys returns a map's keys in order.
func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestWorkspaceSiteCustomizationRoundTrip checks that a full customization survives the writer and the reader with every key intact.
func TestWorkspaceSiteCustomizationRoundTrip(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })

	want := SiteCustomization{
		Title:            "Thread Demo",
		Accent:           "#0a7",
		AccentDark:       "#0dd",
		Favicon:          "favicon.png",
		Image:            "og-card.png",
		URL:              "https://example.com/",
		Description:      "A demo site",
		Publish:          "true",
		Pages:            "true",
		ForkPullRequests: "true",
		ObjectStore:      "false",
		FilesInclude:     "*.txt",
		FilesExclude:     "secret/*",
	}
	if err := WriteWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir), want); err != nil {
		t.Fatalf("WriteWorkspaceSiteCustomization() error = %v", err)
	}
	got, err := ReadWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir))
	if err != nil {
		t.Fatalf("ReadWorkspaceSiteCustomization() error = %v", err)
	}
	if got != want {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}

	keys := siteConfigJSONKeys()
	config, err := gitmsg.ReadExtConfig(workdir, "core")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	stored, _ := config[coreConfigSiteKey].(map[string]interface{})
	if diff := sortedKeys(stored); !reflect.DeepEqual(diff, keys) {
		t.Errorf("stored site sub-object keys = %v, want %v", diff, keys)
	}

	// The published site-config.json artifact carries the same key set.
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var artifact map[string]interface{}
	if err := json.Unmarshal(data, &artifact); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if diff := sortedKeys(artifact); !reflect.DeepEqual(diff, keys) {
		t.Errorf("%s keys = %v, want %v", siteCustomizationKey, diff, keys)
	}
}

// TestWorkspaceSiteCustomizationDropsEmpty checks that an empty customization removes the sub-object.
func TestWorkspaceSiteCustomizationDropsEmpty(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })

	if err := WriteWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir), SiteCustomization{Title: "Gone"}); err != nil {
		t.Fatalf("WriteWorkspaceSiteCustomization() error = %v", err)
	}
	if err := WriteWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir), SiteCustomization{}); err != nil {
		t.Fatalf("WriteWorkspaceSiteCustomization(empty) error = %v", err)
	}
	config, err := gitmsg.ReadExtConfig(workdir, "core")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if _, present := config[coreConfigSiteKey]; present {
		t.Error("empty customization left the site sub-object in place")
	}
}

// TestWriteSiteCustomization_refusesAnUnreadableConfig checks that a write over a core config that cannot be read gives the error and writes nothing, and that the read gives the error.
func TestWriteSiteCustomization_refusesAnUnreadableConfig(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })
	ws := gitmsg.ReadWorkspace(workdir)
	if err := WriteWorkspaceSiteCustomization(ws, SiteCustomization{Title: "Kept"}); err != nil {
		t.Fatalf("WriteWorkspaceSiteCustomization() error = %v", err)
	}
	testutil.DamageExtConfig(t, workdir, "core")
	gitmsg.InvalidateExtConfig(workdir, "core")
	before := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/core/config"))
	if err := WriteWorkspaceSiteCustomization(ws, SiteCustomization{Title: "Other"}); err == nil || !strings.Contains(err.Error(), "refs/gitmsg/core/config") {
		t.Errorf("WriteWorkspaceSiteCustomization() over an unreadable config error = %v, want the error of the read", err)
	}
	if _, err := ReadWorkspaceSiteCustomization(ws); err == nil {
		t.Error("ReadWorkspaceSiteCustomization() over an unreadable config gave no error")
	}
	if after := testutil.Must(git.ReadRef(workdir, "refs/gitmsg/core/config")); after != before {
		t.Errorf("the core config ref moved from %s to %s", before, after)
	}
}

// TestRebuild_unreadableConfigNamesTheCause checks that a site step over a core config that cannot be read publishes nothing, prints the cause and no command that then refuses, and logs one warn line.
func TestRebuild_unreadableConfigNamesTheCause(t *testing.T) {
	workdir, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })
	if err := WriteWorkspaceSiteCustomization(gitmsg.ReadWorkspace(workdir), SiteCustomization{Publish: "true"}); err != nil {
		t.Fatal(err)
	}
	testutil.DamageExtConfig(t, workdir, "core")
	gitmsg.InvalidateExtConfig(workdir, "core")
	bucket := membucket.New()
	bucket.Seed(siteVersionKey, []byte("1"))
	srv := httptest.NewServer(bucket)
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	var lines []string
	progress := func(phase string, _, _ int) { lines = append(lines, phase) }
	var logged bytes.Buffer
	previous := slog.Default()
	log.Init(log.Config{Level: log.ParseLevel("warn"), Output: &logged})
	published, _, _, err := Rebuild(gitmsg.ReadWorkspace(workdir), "s3://"+strings.TrimPrefix(srv.URL, "http://")+"/b/", objstore.HelperEnv{GitDir: filepath.Join(workdir, ".git")}, t.TempDir(), objstore.SiteOverride{}, progress, nil)
	log.Init(log.Config{Level: log.ParseLevel("info")})
	slog.SetDefault(previous)
	text := strings.Join(lines, "\n")
	if err != nil || published || !strings.Contains(text, "refs/gitmsg/core/config") || strings.Contains(text, "config site set") {
		t.Errorf("Rebuild() = %v, %v with the lines %q, want no site, the cause and no command", published, err, text)
	}
	if n := strings.Count(logged.String(), "level=WARN"); n != 1 || !strings.Contains(logged.String(), "refs/gitmsg/core/config") {
		t.Errorf("Rebuild() logged %q, want one warn line with the cause", logged.String())
	}
}
