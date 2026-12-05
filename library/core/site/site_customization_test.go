// site_customization_test.go - the site customization artifact: strict
// per-field validation of the core config's `site` sub-object, and the
// push-time writer that publishes (or deletes) .gitsocial/site/site-config.json.

package site

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

func TestValidateSiteCustomization(t *testing.T) {
	t.Run("all valid fields survive", func(t *testing.T) {
		c, ok := validateSiteCustomization(map[string]interface{}{
			"title":      "My Project",
			"accent":     "#0a7",
			"accentDark": "#00dddd",
			"favicon":    "favicon.png",
		})
		if !ok {
			t.Fatal("valid config rejected")
		}
		if c.Title != "My Project" || c.Accent != "#0a7" || c.AccentDark != "#00dddd" || c.Favicon != "favicon.png" {
			t.Fatalf("valid config = %+v", c)
		}
	})

	t.Run("bad accent dropped, good title kept", func(t *testing.T) {
		c, ok := validateSiteCustomization(map[string]interface{}{"title": "Keep", "accent": "red"})
		if !ok || c.Title != "Keep" || c.Accent != "" {
			t.Fatalf("field-by-field drop failed: %+v ok=%v", c, ok)
		}
	})

	t.Run("all invalid yields ok=false (artifact deleted)", func(t *testing.T) {
		if _, ok := validateSiteCustomization(map[string]interface{}{"accent": "notahex", "favicon": "/leading-slash.png"}); ok {
			t.Fatal("all-invalid config reported valid")
		}
	})

	t.Run("empty object yields ok=false", func(t *testing.T) {
		if _, ok := validateSiteCustomization(map[string]interface{}{}); ok {
			t.Fatal("empty config reported valid")
		}
	})

	t.Run("overlong favicon rejected", func(t *testing.T) {
		big := strings.Repeat("a", siteConfigMaxURL+1) + ".png"
		if _, ok := validateSiteCustomization(map[string]interface{}{"favicon": big}); ok {
			t.Fatal("overlong favicon accepted")
		}
	})

	t.Run("favicon path traversal rejected", func(t *testing.T) {
		if _, ok := validateSiteCustomization(map[string]interface{}{"favicon": "../evil.png"}); ok {
			t.Fatal("traversal favicon accepted")
		}
	})

	t.Run("forkPullRequests is a guard", func(t *testing.T) {
		c, ok := validateSiteCustomization(map[string]interface{}{"forkPullRequests": true, "pages": "maybe"})
		if !ok || c.ForkPullRequests != "true" || c.Pages != "" {
			t.Fatalf("guard validation = %+v ok=%v", c, ok)
		}
	})

	t.Run("the config ref cannot set the avatar manifest digest", func(t *testing.T) {
		c, ok := validateSiteCustomization(map[string]interface{}{"title": "Keep", "avatarManifest": "abcdef012345"})
		if !ok || c.AvatarManifest != "" {
			t.Fatalf("avatarManifest from the config = %+v ok=%v", c, ok)
		}
	})

	t.Run("long title truncated", func(t *testing.T) {
		c, ok := validateSiteCustomization(map[string]interface{}{"title": strings.Repeat("x", siteConfigMaxTitle+50)})
		if !ok || len(c.Title) != siteConfigMaxTitle {
			t.Fatalf("title truncation failed: len=%d ok=%v", len(c.Title), ok)
		}
	})

	t.Run("a cut keeps whole characters", func(t *testing.T) {
		title := strings.Repeat("x", siteConfigMaxTitle-1) + "€"
		description := strings.Repeat("x", SiteConfigMaxDescription-1) + "€"
		c, ok := validateSiteCustomization(map[string]interface{}{"title": title, "description": description})
		if !ok || c.Title != title[:siteConfigMaxTitle-1] || c.Description != description[:SiteConfigMaxDescription-1] {
			t.Fatalf("cut = %q, %q, ok=%v; want the text before the cut character", c.Title, c.Description, ok)
		}
	})
}

func TestValidSiteAccentAndFavicon(t *testing.T) {
	for _, v := range []string{"#0a7", "#0A7", "#00dddd", "#FFFFFF"} {
		if !ValidSiteAccent(v) {
			t.Errorf("valid accent %q rejected", v)
		}
	}
	for _, v := range []string{"0a7", "#00d7", "#gggggg", "red", "", "#0a7;x"} {
		if ValidSiteAccent(v) {
			t.Errorf("invalid accent %q accepted", v)
		}
	}
	for _, v := range []string{"favicon.png", "assets/icon.svg", "https://example.com/i.png"} {
		if _, ok := NormalizeSiteImage(v); !ok {
			t.Errorf("valid favicon %q rejected", v)
		}
	}
	for _, v := range []string{"../evil.png", "/leading-slash.png", "ftp://x/i.png", ""} {
		if _, ok := NormalizeSiteImage(v); ok {
			t.Errorf("invalid favicon %q accepted", v)
		}
	}
}

// seedCoreConfigCommit uploads a refs/gitmsg/core/config commit whose message is
// the given JSON and returns its sha (as the refs map would carry it).
func seedCoreConfigCommit(t *testing.T, client *objstore.Client, jsonMsg string) string {
	t.Helper()
	sha, loose := makeLooseCommit(t, "", jsonMsg, 1000)
	if err := client.Put("objects/"+sha[:2]+"/"+sha[2:], loose); err != nil {
		t.Fatalf("seed core config commit: %v", err)
	}
	return sha
}

func TestWriteSiteCustomization(t *testing.T) {
	t.Run("valid site config publishes the artifact", func(t *testing.T) {
		client, bucket := testClient(t)
		sha := seedCoreConfigCommit(t, client, `{"version":1,"site":{"title":"Demo","accent":"#0a7","accentDark":"#0dd"}}`)
		refs := map[string]string{"refs/gitmsg/core/config": sha}
		if err := writeSiteCustomization(client, "", refs, objstore.SiteOverride{}, nil); err != nil {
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
		if got.Title != "Demo" || got.Accent != "#0a7" || got.AccentDark != "#0dd" {
			t.Fatalf("artifact = %+v", got)
		}
		if bucket.PutCount(siteCustomizationKey) != 1 {
			t.Fatalf("expected 1 PUT, got %d", bucket.PutCount(siteCustomizationKey))
		}
		if got.AvatarManifest != "" {
			t.Fatalf("a bucket with no avatar manifest publishes a digest: %q", got.AvatarManifest)
		}
	})

	t.Run("an avatar manifest publishes its digest", func(t *testing.T) {
		client, _ := testClient(t)
		if err := WriteAvatarManifest(client, "", []string{"aaaaaaaaaaaaaaaa"}); err != nil {
			t.Fatal(err)
		}
		_, digest, err := readAvatarManifest(client, "")
		if err != nil || digest == "" {
			t.Fatalf("read manifest: %q %v", digest, err)
		}
		sha := seedCoreConfigCommit(t, client, `{"version":1,"site":{"title":"Demo"}}`)
		if err := writeSiteCustomization(client, "", map[string]string{"refs/gitmsg/core/config": sha}, objstore.SiteOverride{}, nil); err != nil {
			t.Fatalf("writeSiteCustomization: %v", err)
		}
		data, err := client.Get(siteCustomizationKey)
		if err != nil {
			t.Fatal(err)
		}
		var got SiteCustomization
		if err := json.Unmarshal(data, &got); err != nil || got.AvatarManifest != digest {
			t.Fatalf("artifact = %s, want avatarManifest %q", data, digest)
		}
	})

	t.Run("absent ref deletes/skips the artifact", func(t *testing.T) {
		client, _ := testClient(t)
		if err := writeSiteCustomization(client, "", map[string]string{}, objstore.SiteOverride{}, nil); err != nil {
			t.Fatalf("writeSiteCustomization (absent): %v", err)
		}
		if _, err := client.Get(siteCustomizationKey); err == nil {
			t.Fatal("artifact present after absent-ref write")
		}
	})

	t.Run("malformed config JSON deletes the artifact", func(t *testing.T) {
		client, _ := testClient(t)
		if err := client.Put(siteCustomizationKey, []byte(`{"stale":true}`)); err != nil {
			t.Fatalf("seed stale artifact: %v", err)
		}
		sha := seedCoreConfigCommit(t, client, `{not valid json`)
		refs := map[string]string{"refs/gitmsg/core/config": sha}
		if err := writeSiteCustomization(client, "", refs, objstore.SiteOverride{}, nil); err != nil {
			t.Fatalf("writeSiteCustomization (malformed): %v", err)
		}
		if _, err := client.Get(siteCustomizationKey); err == nil {
			t.Fatal("stale artifact survived a malformed config")
		}
	})

	t.Run("no site sub-object deletes the artifact", func(t *testing.T) {
		client, _ := testClient(t)
		if err := client.Put(siteCustomizationKey, []byte(`{"stale":true}`)); err != nil {
			t.Fatalf("seed stale artifact: %v", err)
		}
		sha := seedCoreConfigCommit(t, client, `{"version":1,"branch":"gitmsg/core"}`)
		refs := map[string]string{"refs/gitmsg/core/config": sha}
		if err := writeSiteCustomization(client, "", refs, objstore.SiteOverride{}, nil); err != nil {
			t.Fatalf("writeSiteCustomization (no site): %v", err)
		}
		if _, err := client.Get(siteCustomizationKey); err == nil {
			t.Fatal("stale artifact survived a config without a site sub-object")
		}
	})
}

// TestSiteCustomizationCacheControl confirms the artifact seals no key of its
// own, so it falls through to the no-cache class and a change is picked up next load.
func TestSiteCustomizationCacheControl(t *testing.T) {
	if got := siteCacheControl(siteCustomizationKey); got != "" {
		t.Fatalf("site-config.json cache class = %q, want the key default (no-cache)", got)
	}
}
