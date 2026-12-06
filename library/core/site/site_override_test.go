// site_override_test.go - per-remote site deployment overrides: precedence and
// normalization of applySiteOverride, the readSiteCustomization boundary, and
// the override stamped into the site-config.json artifact written to a bucket.

package site

import (
	"encoding/json"
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

func TestApplySiteOverride(t *testing.T) {
	base := SiteCustomization{Title: "Demo", URL: "https://primary.example/", Publish: "true", Pages: "true"}

	t.Run("empty override is a passthrough", func(t *testing.T) {
		got, ok := applySiteOverride(base, true, objstore.SiteOverride{})
		if !ok || got != base {
			t.Fatalf("passthrough failed: %+v ok=%v", got, ok)
		}
	})

	t.Run("url override normalizes and wins", func(t *testing.T) {
		got, ok := applySiteOverride(base, true, objstore.SiteOverride{URL: "https://r2.example"})
		if !ok || got.URL != "https://r2.example/" {
			t.Fatalf("url override = %q ok=%v, want https://r2.example/", got.URL, ok)
		}
		if got.Title != "Demo" {
			t.Errorf("identity leaked: title = %q, want Demo", got.Title)
		}
	})

	t.Run("publish override off disables", func(t *testing.T) {
		got, ok := applySiteOverride(base, true, objstore.SiteOverride{Publish: "false"})
		if !ok || got.Publish != "false" {
			t.Fatalf("publish override = %q ok=%v, want false", got.Publish, ok)
		}
	})

	t.Run("pages override off", func(t *testing.T) {
		got, _ := applySiteOverride(base, true, objstore.SiteOverride{Pages: "false"})
		if got.Pages != "false" {
			t.Errorf("pages override = %q, want false", got.Pages)
		}
	})

	t.Run("invalid url override is ignored", func(t *testing.T) {
		got, _ := applySiteOverride(base, true, objstore.SiteOverride{URL: "ftp://nope"})
		if got.URL != "https://primary.example/" {
			t.Errorf("invalid override should keep base url, got %q", got.URL)
		}
	})

	t.Run("override makes an empty base publishable", func(t *testing.T) {
		got, ok := applySiteOverride(SiteCustomization{}, false, objstore.SiteOverride{Publish: "true", URL: "https://only.example"})
		if !ok || got.Publish != "true" || got.URL != "https://only.example/" {
			t.Fatalf("empty-base override = %+v ok=%v", got, ok)
		}
	})
}

func TestReadSiteCustomization_override(t *testing.T) {
	client, _ := testClient(t)
	sha := seedCoreConfigCommit(t, client, `{"version":1,"site":{"title":"Demo","url":"https://primary.example/","publish":"true"}}`)
	refs := map[string]string{"refs/gitmsg/core/config": sha}

	got, ok, err := readSiteCustomization(client, "", refs, objstore.SiteOverride{URL: "https://r2.example"}, nil)
	if err != nil || !ok {
		t.Fatalf("readSiteCustomization: ok=%v err=%v", ok, err)
	}
	if got.URL != "https://r2.example/" {
		t.Errorf("effective url = %q, want the override https://r2.example/", got.URL)
	}
	if got.Title != "Demo" {
		t.Errorf("title = %q, want Demo (identity is not overridable)", got.Title)
	}
}

func TestWriteSiteCustomization_overrideStamped(t *testing.T) {
	client, bucket := testClient(t)
	sha := seedCoreConfigCommit(t, client, `{"version":1,"site":{"title":"Demo","url":"https://primary.example/","publish":"true"}}`)
	refs := map[string]string{"refs/gitmsg/core/config": sha}

	if err := writeSiteCustomization(client, "", refs, objstore.SiteOverride{URL: "https://r2.example"}, nil); err != nil {
		t.Fatalf("writeSiteCustomization: %v", err)
	}
	data, err := client.Get(siteCustomizationKey)
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}
	var got SiteCustomization
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("parse artifact: %v", err)
	}
	if got.URL != "https://r2.example/" {
		t.Fatalf("site-config.json url = %q, want the override so the SPA agrees with the pages", got.URL)
	}
	if bucket.PutCount(siteCustomizationKey) != 1 {
		t.Errorf("expected 1 PUT, got %d", bucket.PutCount(siteCustomizationKey))
	}
}

// TestSiteRebuild_URLOverrideStamped confirms a full site rebuild with a URL override
// stamps that bucket's own URL into the crawlable page layer's absolute-URL
// artifacts (robots sitemap line, the Atom feed) and site-config.json, so the
// pages and the SPA agree on the bucket's identity.
func TestSiteRebuild_URLOverrideStamped(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://primary.example/", "title": "Override"})
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "hello post\n\nbody"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := rebuildSite(client, "", nil, objstore.SiteOverride{URL: "https://r2.example"}, nil, ""); err != nil {
		t.Fatalf("rebuildSite: %v", err)
	}

	robots := getKey(t, client, sitePagesRobotsKey)
	if !strings.Contains(robots, "Sitemap: https://r2.example/sitemap.xml") {
		t.Errorf("robots.txt used the config url, not the override:\n%s", robots)
	}
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(getKey(t, client, sitePagesFeedKey)), &f); err != nil {
		t.Fatalf("feed xml: %v", err)
	}
	if f.ID != "https://r2.example/" {
		t.Errorf("feed id = %q, want the override https://r2.example/", f.ID)
	}
	var sc SiteCustomization
	if err := json.Unmarshal([]byte(getKey(t, client, siteCustomizationKey)), &sc); err != nil {
		t.Fatalf("site-config: %v", err)
	}
	if sc.URL != "https://r2.example/" {
		t.Errorf("site-config.json url = %q, want the override", sc.URL)
	}
}

// TestSiteRebuild_PublishOverrideDisablesPagesOnly confirms a publish=false override
// (no config-ref change) deletes that bucket's page set on the next rebuild while
// leaving the data artifacts (the refs manifest) intact: the override must
// invalidate the skip marker even though no bucket ref moved.
func TestSiteRebuild_PublishOverrideDisablesPagesOnly(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "a post\n\nbody"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	// First rebuild (no override) builds the page set and stamps the skip marker.
	if _, err := rebuildSite(client, "", nil, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite build: %v", err)
	}
	if !keyExists(client, sitePagesManifestKey) {
		t.Fatal("expected a page set after the first rebuild")
	}
	// A publish=false override, with the config ref and all branch tips unchanged,
	// must still run a full pass (the folded digest differs) and delete the pages.
	if _, err := rebuildSite(client, "", nil, objstore.SiteOverride{Publish: "false"}, nil, ""); err != nil {
		t.Fatalf("rebuildSite disable: %v", err)
	}
	for _, key := range []string{sitePagesManifestKey, sitePagesRobotsKey, sitePagesFeedKey} {
		if keyExists(client, key) {
			t.Errorf("publish-override off must delete the page set: %s survived", key)
		}
	}
	if !keyExists(client, bucketRefsKey) {
		t.Error("the data refs manifest must survive a page-set-only disable")
	}
}

// TestSiteOverride_oneReader checks that the override that SetRemoteSiteOverride writes is what objstore.ReadSiteOverride gives to the helper, the push step and the CLI, and that no other code names the git config keys of the override.
func TestSiteOverride_oneReader(t *testing.T) {
	ws := siteTestWorkspace(t)
	for _, kv := range [][3]string{{"url", "https://next.example", "https://next.example/"}, {"publish", " false", "false"}, {"pages", "TRUE", "true"}} {
		if stored, err := SetRemoteSiteOverride(ws, "origin", kv[0], kv[1]); err != nil || stored != kv[2] {
			t.Errorf("SetRemoteSiteOverride(%s, %q) = %q, %v, want %q", kv[0], kv[1], stored, err, kv[2])
		}
	}
	want := objstore.SiteOverride{URL: "https://next.example/", Publish: "false", Pages: "true"}
	if got := objstore.ReadSiteOverride(ws.Dir, "origin"); got != want {
		t.Errorf("ReadSiteOverride(origin) = %+v, want %+v", got, want)
	}
	if got := objstore.ReadSiteOverride(ws.Dir, ""); got != (objstore.SiteOverride{}) {
		t.Errorf("ReadSiteOverride(\"\") = %+v, want none", got)
	}
	for _, tt := range []struct{ remote, key, value, msg string }{
		{"origin", "title", "x", "not overridable"},
		{"nope", "url", "https://x.example/", "does not exist"},
		{"origin", "url", "ftp://x", "url"},
	} {
		if _, err := SetRemoteSiteOverride(ws, tt.remote, tt.key, tt.value); err == nil || !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("SetRemoteSiteOverride(%s, %s, %q) error = %v, want %q", tt.remote, tt.key, tt.value, err, tt.msg)
		}
	}
	if got := objstore.ReadSiteOverride(ws.Dir, "origin"); got != want {
		t.Errorf("a refused override changed the override to %+v", got)
	}
	root := filepath.Join("..", "..", "..")
	allowed := map[string]bool{
		filepath.Join("library", "core", "objstore", "helper_push.go"):       true,
		filepath.Join("library", "core", "site", "site_workspace_config.go"): true,
		filepath.Join("cli", "gitsocial", "serve.go"):                        true,
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(data)
		if !allowed[rel] && (strings.Contains(text, "SiteOverrideURLKey") || strings.Contains(text, "SiteOverridePublishKey") || strings.Contains(text, "SiteOverridePagesKey") || strings.Contains(text, `"gitsocial-site-`)) {
			t.Errorf("%s names a git config key of the override: read it with objstore.ReadSiteOverride and write it with site.SetRemoteSiteOverride", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
