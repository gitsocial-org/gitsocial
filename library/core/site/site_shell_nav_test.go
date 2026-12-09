// site_shell_nav_test.go - Tests that the copies of the shell nav agree
package site

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// shellNavRowRE matches one nav row of the shell: its route key, its glyph and its label.
var shellNavRowRE = regexp.MustCompile(`data-nav="([a-z]+)"[^>]*><span class="nav-icon">([^<]*)</span>([^<]+)`)

// shellNavRows reads the nav rows of one shell asset as "key glyph label" lines.
func shellNavRows(t *testing.T, name string) []string {
	t.Helper()
	data, err := siteFiles.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	matches := shellNavRowRE.FindAllStringSubmatch(string(data), -1)
	rows := make([]string, 0, len(matches))
	for _, m := range matches {
		rows = append(rows, m[1]+" "+m[2]+" "+m[3])
	}
	return rows
}

// TestShellNav_copiesAreEqual checks that the nav of index.html, the chrome of gs-upgrade.js and the nav of the generated pages have the same glyph and label for each row.
func TestShellNav_copiesAreEqual(t *testing.T) {
	shell := shellNavRows(t, "index.html")
	if len(shell) < 10 {
		t.Fatalf("index.html has %d nav rows, want the full nav", len(shell))
	}
	if chrome := shellNavRows(t, "gs-upgrade.js"); !reflect.DeepEqual(chrome, shell) {
		t.Errorf("gs-upgrade.js nav rows = %q\nindex.html nav rows = %q", chrome, shell)
	}
	for _, list := range sitePageLists {
		want := list.Route[1:] + " " + list.Glyph + " " + list.NavLabel
		found := false
		for _, row := range shell {
			found = found || row == want
		}
		if !found {
			t.Errorf("the page nav row %q is not in the shell nav %q", want, shell)
		}
	}
}

// TestShellNav_glyphsOfTheTypes checks that the nav rows of the issues, the milestones, the sprints and the pull requests have the glyph of protocol.TypeGlyph for an open item.
func TestShellNav_glyphsOfTheTypes(t *testing.T) {
	shell := shellNavRows(t, "index.html")
	for key, itemType := range map[string]string{"issues": "issue", "milestones": "milestone", "sprints": "sprint", "prs": "pull-request"} {
		prefix := key + " " + protocol.TypeGlyph(itemType, "") + " "
		if !slices.ContainsFunc(shell, func(row string) bool { return strings.HasPrefix(row, prefix) }) {
			t.Errorf("no nav row starts with %q in %q", prefix, shell)
		}
	}
}
