// site_asset_values_test.go - The constants of the site app that copy a Go value of the writer or of core/git
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// siteAssetConst gives the text after "const <name> = " up to the ";" that ends its line, in one script of the app.
func siteAssetConst(t *testing.T, asset, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("assets", asset))
	if err != nil {
		t.Fatalf("read %s: %v", asset, err)
	}
	m := regexp.MustCompile(`(?m)^\s*const ` + name + ` = (.+);$`).FindStringSubmatch(string(data))
	if m == nil {
		t.Fatalf("%s has no line const %s = ...;", asset, name)
	}
	return m[1]
}

// siteAssetRegexp gives the pattern of a regexp literal with no flags, a \/ read as /.
func siteAssetRegexp(t *testing.T, asset, name string) string {
	t.Helper()
	lit := siteAssetConst(t, asset, name)
	if len(lit) < 2 || lit[0] != '/' || lit[len(lit)-1] != '/' {
		t.Fatalf("%s in %s is %s, not a regexp literal with no flags", name, asset, lit)
	}
	return strings.ReplaceAll(lit[1:len(lit)-1], `\/`, "/")
}

// TestSiteAssetValues_equalTheGoSource: each constant of the app that copies a Go value has the value of its Go source, and isLFSPointer gives the result of git.IsLFSPointer on the fixture rows that unit_parity.js also reads.
func TestSiteAssetValues_equalTheGoSource(t *testing.T) {
	for _, c := range []struct{ js, jsValue, goName, goValue string }{
		{"HEX_RE in gs-core.js", siteAssetRegexp(t, "gs-core.js", "HEX_RE"), "siteHexRe", siteHexRe.String()},
		{"SITE_FAVICON_KEY_RE in gs-core.js", siteAssetRegexp(t, "gs-core.js", "SITE_FAVICON_KEY_RE"), "siteImageKeyRe", siteImageKeyRe.String()},
		{"COMMITS_PAGE_SIZE in gs-core.js", siteAssetConst(t, "gs-core.js", "COMMITS_PAGE_SIZE"), "sitePagesListSize", strconv.Itoa(sitePagesListSize)},
	} {
		if c.jsValue != c.goValue {
			t.Errorf("%s is %s, and %s is %s", c.js, c.jsValue, c.goName, c.goValue)
		}
	}
	f := loadParityFixtures(t)
	bodyOnly := map[string]bool{}
	for _, m := range regexp.MustCompile(`"?([a-z-]+)"?: 1`).FindAllStringSubmatch(siteAssetConst(t, "gs-core.js", "BODY_ONLY_TYPES"), -1) {
		bodyOnly[m[1]] = true
	}
	types := map[string]bool{}
	for _, c := range f.TypeGlyphs {
		types[c.Type] = true
	}
	for typ := range bodyOnly {
		types[typ] = true
	}
	for typ := range types {
		if bodyOnly[typ] != sitePageBodyOnly(typ) {
			t.Errorf("BODY_ONLY_TYPES in gs-core.js holds %q: %v, and sitePageBodyOnly(%q) is %v", typ, bodyOnly[typ], typ, sitePageBodyOnly(typ))
		}
	}
	prefix, err := strconv.Unquote(siteAssetConst(t, "gs-core.js", "LFS_POINTER_PREFIX"))
	if err != nil {
		t.Fatalf("LFS_POINTER_PREFIX in gs-core.js is no string literal: %v", err)
	}
	if prefix == "" || !git.IsLFSPointer([]byte(prefix)) || git.IsLFSPointer([]byte(prefix[:len(prefix)-1])) {
		t.Errorf("LFS_POINTER_PREFIX in gs-core.js is %q, and it is not the prefix that git.IsLFSPointer reads (lfsPointerPrefix in core/git/lfs.go)", prefix)
	}
	if len(f.LFSPointers) == 0 {
		t.Fatal("no lfsPointers cases in parity fixtures")
	}
	for _, c := range f.LFSPointers {
		if got := git.IsLFSPointer([]byte(c.Text)); got != c.Expect {
			t.Errorf("%s: git.IsLFSPointer(%q) is %v, and the fixture that isLFSPointer in gs-core.js reads wants %v", c.Name, c.Text, got, c.Expect)
		}
	}
}
