// site_workspace_config.go - read/write the workspace's site customization.
//
// The site customization the static site serves lives in the `site` sub-object
// of the core config commit at refs/gitmsg/core/config (see site_customization.go
// for the push-time reader/writer that resolves it from a bucket). These helpers
// are the workspace-side source of truth; a push that sends the config ref publishes
// what they store, and `--site-only` rebuilds from the config ref the bucket holds. Fields are validated
// with the same strict rules the push writer and the browser reader apply.

package site

import (
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// coreConfigSiteKey is the sub-object under the core config that holds the site
// customization.
const coreConfigSiteKey = "site"

// ReadWorkspaceSiteCustomization returns the `site` sub-object of the workspace's
// core config, keeping only fields that pass validation. Missing config or a
// missing/empty site sub-object returns a zero-value customization (no error).
func ReadWorkspaceSiteCustomization(ws gitmsg.Workspace) (SiteCustomization, error) {
	config, err := gitmsg.ReadExtConfig(ws.Dir, "core")
	if err != nil {
		return SiteCustomization{}, err
	}
	site, _ := config[coreConfigSiteKey].(map[string]interface{})
	valid, _ := validateSiteCustomization(site)
	return valid, nil
}

// EffectiveSiteCustomization returns the site customization that a push with the override publishes: the workspace values with the valid override values over them.
func EffectiveSiteCustomization(ws gitmsg.Workspace, ov objstore.SiteOverride) (SiteCustomization, error) {
	c, err := ReadWorkspaceSiteCustomization(ws)
	if err != nil {
		return SiteCustomization{}, err
	}
	c, _ = applySiteOverride(c, c != SiteCustomization{}, ov)
	return c, nil
}

// siteFields returns each site key in its print order with the field of c that holds it.
func siteFields(c *SiteCustomization) []struct {
	key   string
	field *string
} {
	return []struct {
		key   string
		field *string
	}{
		{"title", &c.Title}, {"accent", &c.Accent}, {"accentDark", &c.AccentDark}, {"favicon", &c.Favicon}, {"image", &c.Image},
		{"url", &c.URL}, {"description", &c.Description}, {"publish", &c.Publish}, {"pages", &c.Pages},
		{"forkPullRequests", &c.ForkPullRequests}, {"objectStore", &c.ObjectStore}, {"filesInclude", &c.FilesInclude}, {"filesExclude", &c.FilesExclude},
	}
}

// siteField returns the field of c that holds a site key, nil for a key that is not a site key.
func siteField(c *SiteCustomization, key string) *string {
	for _, f := range siteFields(c) {
		if f.key == key {
			return f.field
		}
	}
	return nil
}

// SiteKeys returns the keys of the site config in their print order.
func SiteKeys() []string {
	fields := siteFields(&SiteCustomization{})
	keys := make([]string, 0, len(fields))
	for _, f := range fields {
		keys = append(keys, f.key)
	}
	return keys
}

// SiteValue returns the value of a site key in c, "" for a key that is not set or not a site key.
func SiteValue(c SiteCustomization, key string) string {
	if field := siteField(&c, key); field != nil {
		return *field
	}
	return ""
}

// SetWorkspaceSiteValue stores one site key in the core config by the rule of the key and returns the stored value; an empty value removes the key, and each other key of the site object stays as it is stored.
func SetWorkspaceSiteValue(ws gitmsg.Workspace, key, value string) (string, error) {
	if siteField(&SiteCustomization{}, key) == nil {
		return "", fmt.Errorf("unknown site key %q: run gitsocial config site set --help", key)
	}
	stored := ""
	if strings.TrimSpace(value) != "" {
		var err error
		if stored, err = normalizeSiteValue(key, value); err != nil {
			return "", err
		}
	}
	config, err := gitmsg.ReadExtConfig(ws.Dir, "core")
	if err != nil {
		return "", err
	}
	updated := map[string]interface{}{}
	for k, v := range config {
		updated[k] = v
	}
	site := map[string]interface{}{}
	if old, ok := config[coreConfigSiteKey].(map[string]interface{}); ok {
		for k, v := range old {
			site[k] = v
		}
	}
	if stored == "" {
		delete(site, key)
	} else {
		site[key] = stored
	}
	if len(site) == 0 {
		delete(updated, coreConfigSiteKey)
	} else {
		updated[coreConfigSiteKey] = site
	}
	return stored, gitmsg.WriteExtConfig(ws.Dir, "core", updated)
}

// siteOverrideKey returns the git config name of the override of a site key, "" for a key that a remote cannot override.
func siteOverrideKey(key string) string {
	switch key {
	case "url":
		return objstore.SiteOverrideURLKey
	case "publish":
		return objstore.SiteOverridePublishKey
	case "pages":
		return objstore.SiteOverridePagesKey
	}
	return ""
}

// SetRemoteSiteOverride stores the override of a site key for a remote in the git config by the rule of the key and returns the stored value.
func SetRemoteSiteOverride(ws gitmsg.Workspace, remote, key, value string) (string, error) {
	name := siteOverrideKey(key)
	if name == "" {
		return "", fmt.Errorf("%q is not overridable per remote: use url, publish or pages", key)
	}
	if _, err := git.ExecGit(ws.Dir, []string{"remote", "get-url", remote}); err != nil {
		return "", fmt.Errorf("remote %q does not exist", remote)
	}
	stored, err := normalizeSiteValue(key, value)
	if err != nil {
		return "", err
	}
	if _, err := git.ExecGit(ws.Dir, []string{"config", "remote." + remote + "." + name, stored}); err != nil {
		return "", fmt.Errorf("set remote.%s.%s: %w", remote, name, err)
	}
	return stored, nil
}

// normalizeSiteValue gives the value that a site key stores, by the rule that the push applies, or an error that names the key.
func normalizeSiteValue(key, value string) (string, error) {
	switch key {
	case "title":
		return text.CutBytes(strings.TrimSpace(value), siteConfigMaxTitle), nil
	case "accent", "accentDark":
		if !ValidSiteAccent(value) {
			return "", fmt.Errorf("%s must be a #rgb or #rrggbb hex color, got %q", key, value)
		}
		return value, nil
	case "favicon":
		norm, ok := NormalizeSiteImage(value)
		if !ok {
			return "", fmt.Errorf("favicon must be a bucket key like favicon.png or an absolute https:// URL, got %q", value)
		}
		return norm, nil
	case "image":
		norm, ok := NormalizeSiteImage(value)
		if !ok {
			return "", fmt.Errorf("image must be a bucket key like og-card.png or an absolute https:// URL, got %q", value)
		}
		return norm, nil
	case "url":
		norm, ok := NormalizeSiteURL(value)
		if !ok {
			return "", fmt.Errorf("url must be an absolute https:// URL with no query or fragment, got %q", value)
		}
		return norm, nil
	case "description":
		trimmed := strings.TrimSpace(value)
		if len(trimmed) > SiteConfigMaxDescription {
			return "", fmt.Errorf("description is %d chars, over the %d-char cap", len(trimmed), SiteConfigMaxDescription)
		}
		return trimmed, nil
	case "publish", "pages", "forkPullRequests", "objectStore":
		v := strings.ToLower(strings.TrimSpace(value))
		if v != "true" && v != "false" {
			return "", fmt.Errorf("%s must be true or false, got %q", key, value)
		}
		return v, nil
	case "filesInclude", "filesExclude":
		globs := NormalizeSiteGlobs(value)
		if globs == "" {
			return "", fmt.Errorf("%s must be comma-separated repo-relative path globs, got %q", key, value)
		}
		return globs, nil
	}
	return value, nil
}
