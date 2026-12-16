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

// shellNavRowRE matches, in the nav of the shell, a section label, the start or the end of a div, or one nav row with its route key, its glyph and its label.
var shellNavRowRE = regexp.MustCompile(`<div class="nav-section">([^<]*)</div>|<div[^>]*>|</div>|data-nav="([a-z]+)"[^>]*><span class="nav-icon">([^<]*)</span>([^<]+)`)

// shellNavRows reads the nav rows of one shell asset as "group/key glyph label" lines, with an empty group for a row outside a group.
func shellNavRows(t *testing.T, name string) []string {
	t.Helper()
	data, err := siteFiles.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start, end := strings.Index(text, `<nav id="nav"`), strings.Index(text, "</nav>")
	if start < 0 || end < start {
		t.Fatalf("%s has no nav", name)
	}
	var rows []string
	group, depth := "", 0
	for _, m := range shellNavRowRE.FindAllStringSubmatch(text[start:end], -1) {
		switch {
		case strings.HasPrefix(m[0], `<div class="nav-section">`):
			group = m[1]
		case m[2] != "":
			rows = append(rows, group+"/"+m[2]+" "+m[3]+" "+m[4])
		case m[0] == "</div>":
			if depth--; depth == 0 {
				group = ""
			}
		default:
			depth++
		}
	}
	return rows
}

// TestShellNav_copiesAreEqual checks that the nav of index.html, the chrome of gs-upgrade.js and the nav of the generated pages have the same group, glyph and label for each row.
func TestShellNav_copiesAreEqual(t *testing.T) {
	shell := shellNavRows(t, "index.html")
	if len(shell) < 10 {
		t.Fatalf("index.html has %d nav rows, want the full nav", len(shell))
	}
	if chrome := shellNavRows(t, "gs-upgrade.js"); !reflect.DeepEqual(chrome, shell) {
		t.Errorf("gs-upgrade.js nav rows = %q\nindex.html nav rows = %q", chrome, shell)
	}
	shellLabels := make([]string, 0, len(shell))
	for _, row := range shell {
		group, rest, _ := strings.Cut(row, "/")
		_, glyphLabel, _ := strings.Cut(rest, " ")
		shellLabels = append(shellLabels, group+"/"+glyphLabel)
	}
	var page []string
	for _, g := range sitePageSidebar("", "", true) {
		for _, l := range g.Links {
			page = append(page, g.Section+"/"+l.Glyph+" "+l.Label)
		}
	}
	if !reflect.DeepEqual(page, shellLabels) {
		t.Errorf("page nav rows = %q\nindex.html nav rows = %q", page, shellLabels)
	}
	for _, list := range sitePageLists {
		want := "/" + list.Route[1:] + " " + list.Glyph + " " + list.NavLabel
		if !slices.ContainsFunc(shell, func(row string) bool { return strings.HasSuffix(row, want) }) {
			t.Errorf("the page nav row %q is not in the shell nav %q", want, shell)
		}
	}
}

// TestShellNav_glyphsOfTheTypes checks that the nav rows of the issues, the milestones, the sprints and the pull requests have the glyph of protocol.TypeGlyph for an open item.
func TestShellNav_glyphsOfTheTypes(t *testing.T) {
	shell := shellNavRows(t, "index.html")
	for key, itemType := range map[string]string{"issues": "issue", "milestones": "milestone", "sprints": "sprint", "prs": "pull-request"} {
		prefix := "/" + key + " " + protocol.TypeGlyph(itemType, "") + " "
		if !slices.ContainsFunc(shell, func(row string) bool { return strings.Contains(row, prefix) }) {
			t.Errorf("no nav row has %q in %q", prefix, shell)
		}
	}
}
