// site_pages_tokens_test.go - Drift guards for the two-sheet CSS split: the
// inlined pages-core.css base and the linked pages-full.css must stay
// consistent.

package site

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// sitePagesTestReadCSS reads one embedded stylesheet with comments stripped.
func sitePagesTestReadCSS(t *testing.T, name string) string {
	t.Helper()
	data, err := siteFiles.ReadFile("assets/" + name)
	if err != nil {
		t.Fatalf("read embedded assets/%s: %v", name, err)
	}
	return sitePagesStripCSSComments(string(data))
}

// TestSitePagesCoreHasNoURL pins the core sheet's hard rule: it is inlined
// into pages at arbitrary directory depths, where a relative url() would
// resolve against the page instead of the site root, so it must carry none
// (fonts, the only url() consumers, live in pages-full.css).
func TestSitePagesCoreHasNoURL(t *testing.T) {
	if strings.Contains(strings.ToLower(sitePagesTestReadCSS(t, "pages-core.css")), "url(") {
		t.Error("pages-core.css contains url(): it is inlined at arbitrary page depths where relative URLs break")
	}
	if strings.Contains(strings.ToLower(sitePagesCoreCSS), "url(") {
		t.Error("the inlined core CSS contains url()")
	}
}

// sitePagesTestVarUseRe matches a var(--name…) consumption.
var sitePagesTestVarUseRe = regexp.MustCompile(`var\(\s*(--[a-z][\w-]*)`)

// sitePagesTestVarDeclRe matches a --name: declaration.
var sitePagesTestVarDeclRe = regexp.MustCompile(`(--[a-z][\w-]*)\s*:`)

// TestSitePagesVarsDeclaredInCore asserts every custom property either sheet
// consumes is declared in pages-core.css: full declares no tokens of its own,
// so a var that core stops declaring falls back to nothing, with no error.
func TestSitePagesVarsDeclaredInCore(t *testing.T) {
	core := sitePagesTestReadCSS(t, "pages-core.css")
	full := sitePagesTestReadCSS(t, "pages-full.css")
	declared := map[string]bool{}
	for _, m := range sitePagesTestVarDeclRe.FindAllStringSubmatch(core, -1) {
		declared[m[1]] = true
	}
	if !declared["--bg"] || !declared["--fs-body"] || !declared["--pl-link"] {
		t.Fatal("pages-core.css lost its :root token block")
	}
	for sheet, css := range map[string]string{"pages-core.css": core, "pages-full.css": full} {
		for _, m := range sitePagesTestVarUseRe.FindAllStringSubmatch(css, -1) {
			if !declared[m[1]] {
				t.Errorf("%s consumes %s, which pages-core.css does not declare", sheet, m[1])
			}
		}
	}
}

// sitePagesTestSpacingRe matches a spacing declaration and captures its value.
var sitePagesTestSpacingRe = regexp.MustCompile(`(?:^|[^\w-])((?:scroll-)?(?:padding|margin)(?:-(?:top|left|right|bottom))?|gap|row-gap|column-gap|top|left|right|bottom|inset)\s*:\s*([^;}]+)`)

// sitePagesTestSpacingTermRe matches one term of a spacing value: a var(), a length, a bare number, or a keyword.
var sitePagesTestSpacingTermRe = regexp.MustCompile(`var\(\s*--[\w-]+\s*\)|-?\d*\.?\d+[a-z%]*|[a-z][\w-]*`)

// sitePagesTestLengthRe matches a rem or px length; an em scales with its own text and is off the scale.
var sitePagesTestLengthRe = regexp.MustCompile(`^(-?\d*\.?\d+)(rem|px)$`)

// sitePagesTestSpacingTokens are the tokens a spacing value may resolve through: the steps, the pairs and the layout metrics.
var sitePagesTestSpacingTokens = map[string]bool{
	"--sp-1": true, "--sp-2": true, "--sp-3": true, "--sp-4": true, "--sp-5": true, "--sp-6": true,
	"--pad-panel": true, "--pad-row": true, "--pad-ctl": true,
	"--shell-pad": true, "--nav-gap": true, "--nav-w": true, "--shell-max": true,
}

// sitePagesTestSpacingMark is the mark ceiling in pixels; a length under it is ink, not a step.
const sitePagesTestSpacingMark = 4.0

// sitePagesTestSpacingTermOK reports whether one spacing term is a token, zero, a keyword, or a mark under 4px.
func sitePagesTestSpacingTermOK(term string) bool {
	if strings.HasPrefix(term, "var(") {
		name := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(term, "var("), ")"), " ")
		return sitePagesTestSpacingTokens[name]
	}
	m := sitePagesTestLengthRe.FindStringSubmatch(term)
	if m == nil {
		return true
	}
	px, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return false
	}
	if m[2] == "rem" {
		px *= 16
	}
	if px < 0 {
		px = -px
	}
	return px == 0 || px < sitePagesTestSpacingMark
}

// TestSitePagesSpacingOnTheScale asserts every spacing value in both sheets is a step, a pair or metric, zero, or a mark under 4px.
func TestSitePagesSpacingOnTheScale(t *testing.T) {
	for _, name := range []string{"pages-core.css", "pages-full.css"} {
		css := sitePagesTestReadCSS(t, name)
		found := 0
		for _, d := range sitePagesTestSpacingRe.FindAllStringSubmatch(css, -1) {
			found++
			for _, term := range sitePagesTestSpacingTermRe.FindAllString(d[2], -1) {
				if !sitePagesTestSpacingTermOK(term) {
					t.Errorf("%s: %s: %s is off the spacing scale", name, strings.TrimSpace(d[1]+": "+d[2]), term)
				}
			}
		}
		if found < 40 {
			t.Errorf("%s: found %d spacing declarations, too few to be reading the sheet", name, found)
		}
	}
}

// sitePagesTestBreakpointRe matches a max-width media query's pixel literal.
var sitePagesTestBreakpointRe = regexp.MustCompile(`@media \(max-width: ?(\d+px)\)`)

// TestSitePagesBreakpointAgrees pins the one value the two sheets must state
// twice (a media query cannot consume a custom property): every max-width
// breakpoint in either sheet is the same literal.
func TestSitePagesBreakpointAgrees(t *testing.T) {
	core := sitePagesTestBreakpointRe.FindAllStringSubmatch(sitePagesTestReadCSS(t, "pages-core.css"), -1)
	full := sitePagesTestBreakpointRe.FindAllStringSubmatch(sitePagesTestReadCSS(t, "pages-full.css"), -1)
	if len(core) == 0 || len(full) == 0 {
		t.Fatalf("expected a max-width media query in both sheets (core %d, full %d)", len(core), len(full))
	}
	want := full[0][1]
	for _, m := range append(core, full...) {
		if m[1] != want {
			t.Errorf("breakpoint %s drifted from %s", m[1], want)
		}
	}
}

// TestSitePagesHeadWiring asserts a rendered page head embeds the core sheet
// (comment-stripped, marked data-gs-core so the boot swap keeps it live) and
// links pages-full.css at the page's own depth.
func TestSitePagesHeadWiring(t *testing.T) {
	page, err := renderSitePage("list", siteListPageData{Chrome: sitePageChrome{Title: "t", Icon: sitePagesDefaultIcon, Base: "../"}})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	html := string(page)
	if !strings.Contains(html, `<style data-gs-core>`+sitePagesCoreCSS+`</style>`) {
		t.Error("head must inline the embedded pages-core.css in a <style data-gs-core>")
	}
	if strings.Contains(sitePagesCoreCSS, "/*") {
		t.Error("the inlined core CSS must carry no comments")
	}
	if !strings.Contains(html, `<link rel="preload" as="style" href="../`+sitePagesShellDir+`pages-full.css" onload="this.onload=null;this.rel='stylesheet'">`) {
		t.Error("head must async-load pages-full.css (preload + onload flip) relative to the page's base")
	}
	if !strings.Contains(html, `<noscript><link rel="stylesheet" href="../`+sitePagesShellDir+`pages-full.css"></noscript>`) {
		t.Error("head must carry the no-JS blocking fallback link for pages-full.css")
	}
}

// TestSitePagesAccentCSS pins the accent override's mapping to the app's
// applyAccent semantics: nothing configured emits nothing (the core's stock
// accent governs), a configured accent tints both themes, and accentDark — when
// set — tints the dark theme separately.
func TestSitePagesAccentCSS(t *testing.T) {
	cases := []struct {
		cfg  SiteCustomization
		want string
	}{
		{SiteCustomization{}, ""},
		{SiteCustomization{Accent: "#0a7"}, ":root{--pl-link:#0a7;--pd-link:#0a7}"},
		{SiteCustomization{Accent: "#0a7", AccentDark: "#00dddd"}, ":root{--pl-link:#0a7;--pd-link:#00dddd}"},
		{SiteCustomization{AccentDark: "#00dddd"}, ":root{--pd-link:#00dddd}"},
	}
	for _, c := range cases {
		if got := string(sitePagesAccentCSS(c.cfg)); got != c.want {
			t.Errorf("accent %q/%q: got %q, want %q", c.cfg.Accent, c.cfg.AccentDark, got, c.want)
		}
	}
	page, err := renderSitePage("list", siteListPageData{Chrome: sitePageChrome{Title: "t", Icon: sitePagesDefaultIcon, Base: "../", AccentCSS: sitePagesAccentCSS(SiteCustomization{Accent: "#0a7"})}})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(string(page), `<style data-gs-core>:root{--pl-link:#0a7;--pd-link:#0a7}</style>`) {
		t.Error("a configured accent must be stamped after the inlined core in a <style data-gs-core>")
	}
	plain, err := renderSitePage("list", siteListPageData{Chrome: sitePageChrome{Title: "t", Icon: sitePagesDefaultIcon, Base: "../"}})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Count(string(plain), "<style data-gs-core>") != 1 {
		t.Error("no configured accent must mean no override style element")
	}
}

// sitePagesNotRe matches a compound selector with a :not(), whose argument can hold one level of parentheses.
var sitePagesNotRe = regexp.MustCompile(`([^\s,{}>+~]*):not\(((?:[^()]|\([^()]*\))*)\)`)

// sitePagesExclusions lists each :not() that names a class, other than the marks of a card, which are parts of it, and .markdown:not(.card *), the text of a document.
func sitePagesExclusions(css string) []string {
	var found []string
	for _, m := range sitePagesNotRe.FindAllStringSubmatch(css, -1) {
		part := m[2] == ".avatar" || m[2] == ".avatar, .type-glyph"
		document := m[1] == ".markdown" && m[2] == ".card *"
		if (strings.Contains(m[2], ".") || strings.Contains(strings.ReplaceAll(m[2], "[class]", ""), "[class")) && !part && !document {
			found = append(found, m[0])
		}
	}
	return found
}

// TestSitePagesNoComponentExclusion: no selector of the two sheets excludes a class with :not(), other than a mark of a card and the text of a document; a variant is a class on the component.
func TestSitePagesNoComponentExclusion(t *testing.T) {
	for _, name := range []string{"pages-core.css", "pages-full.css"} {
		for _, sel := range sitePagesExclusions(sitePagesTestReadCSS(t, name)) {
			t.Errorf("%s: %s excludes a class from a component; give the component a variant class", name, sel)
		}
	}
	full := sitePagesTestReadCSS(t, "pages-full.css")
	back := map[string]string{
		".card { font-family":                   ".card:not(.board-card) { font-family",
		".card :is(.subject, .body, .markdown)": ".card:not(.board-card) :is(.subject, .body, .markdown)",
		".card .subject {":                      ".card:not(.board-card) .subject {",
		".card .subject.mono {":                 ".card:not(.board-card) .embedded-quote { font-size: inherit; }\n.card .subject.mono {",
	}
	for from, to := range back {
		if !strings.Contains(full, from) {
			t.Fatalf("pages-full.css has no %q to put the old form back at", from)
		}
		if len(sitePagesExclusions(strings.Replace(full, from, to, 1))) != 1 {
			t.Errorf("the gate does not find %q", to)
		}
	}
	for _, refused := range []string{".meta:not(.graph-meta) .author {", ".card .subject:not(.tile .subject) {", ".card-head:not(.tile *) {", ".body:not(.reply-quote-body) {", `.card:not([class~="tile"]) {`, ".card:not(:is(.tile)) {"} {
		if len(sitePagesExclusions(refused)) != 1 {
			t.Errorf("the gate does not find %q", refused)
		}
	}
	for _, kept := range []string{".markdown:not(.card *) table {", ".card > :not(.avatar, .type-glyph) {", "button:not(:disabled) {", ".markdown p:not([class]) {"} {
		if found := sitePagesExclusions(kept); len(found) != 0 {
			t.Errorf("the gate refuses %q: %v", kept, found)
		}
	}
}

// sitePagesSheetBlocks are the blocks of pages-full.css in their fixed order.
var sitePagesSheetBlocks = []string{"Fonts and base", "Controls", "Shell and sidebar", "Prose", "Card", "Quote box", "Item head", "Lists and search", "Board", "Code and diff", "Other views"}

// sitePagesSheetMarkerRe matches the marker comment that starts a block.
var sitePagesSheetMarkerRe = regexp.MustCompile(`/\* == (.+?) == \*/`)

// sitePagesSheetOrderErrors lists each way a sheet breaks the fixed order of its blocks.
func sitePagesSheetOrderErrors(css string) []string {
	marks := sitePagesSheetMarkerRe.FindAllStringSubmatchIndex(css, -1)
	if len(marks) == 0 {
		return []string{"no block marker"}
	}
	var errs []string
	if strings.TrimSpace(sitePagesStripCSSComments(css[:marks[0][0]])) != "" {
		errs = append(errs, "a rule is before the first marker")
	}
	names := make([]string, len(marks))
	for i, m := range marks {
		names[i] = css[m[2]:m[3]]
	}
	if got, want := strings.Join(names, ", "), strings.Join(sitePagesSheetBlocks, ", "); got != want {
		errs = append(errs, "the blocks are "+got+"; want "+want)
	}
	return errs
}

// TestSitePagesSheetOrder: the blocks of pages-full.css are in the fixed order of the guide, each one time, and no rule is before the first.
func TestSitePagesSheetOrder(t *testing.T) {
	data, err := siteFiles.ReadFile("assets/pages-full.css")
	if err != nil {
		t.Fatalf("read embedded assets/pages-full.css: %v", err)
	}
	css := string(data)
	for _, e := range sitePagesSheetOrderErrors(css) {
		t.Errorf("pages-full.css: %s", e)
	}
	card, quote, head := strings.Index(css, "/* == Card == */"), strings.Index(css, "/* == Quote box == */"), strings.Index(css, "/* == Item head == */")
	if card < 0 || quote < card || head < quote {
		t.Fatal("pages-full.css has no Card, Quote box and Item head blocks in that order")
	}
	broken := map[string]string{
		"two exchanged blocks":      css[:card] + css[quote:head] + css[card:quote] + css[head:],
		"a missing marker":          strings.Replace(css, "/* == Board == */", "", 1),
		"a marker two times":        css + "\n  /* == Card == */\n",
		"a rule before the markers": ".x { color: red; }\n" + css,
	}
	for name, mutated := range broken {
		if len(sitePagesSheetOrderErrors(mutated)) == 0 {
			t.Errorf("the gate passes %s", name)
		}
	}
}

// siteLineHeightValue finds the value of each line-height declaration, siteFontShorthand the value of each font shorthand, and siteLineHeightToken each definition of a line height token.
var (
	siteLineHeightValue = regexp.MustCompile(`(?i)line-height\s*:\s*([^;}]+)`)
	siteFontShorthand   = regexp.MustCompile(`(?i)[\s;{]font\s*:\s*([^;}]+)`)
	siteLineHeightToken = regexp.MustCompile(`--(?:lh-[a-z]+|title-line)\s*:\s*([^;}]+)`)
)

// siteLineHeightValues are the values that a line-height declaration of the sheets can have: a token, the line of a glyph beside card text, and 0 or 1 to take the line space away.
var siteLineHeightValues = map[string]bool{
	"var(--lh-text)": true, "var(--lh-title)": true, "var(--lh-rows)": true, "var(--title-line)": true,
	"calc(var(--fs-md) * var(--lh-text))": true, "0": true, "1": true,
}

// siteLineHeights returns each line height of a sheet outside the three tokens: a declaration with another value, a font shorthand that does not end its size with /var(--lh-text), and a token definition other than the one set of the root.
func siteLineHeights(css string) []string {
	var found []string
	for _, m := range siteLineHeightValue.FindAllStringSubmatch(css, -1) {
		if value := strings.TrimSpace(m[1]); !siteLineHeightValues[value] {
			found = append(found, "line-height: "+value)
		}
	}
	for _, m := range siteFontShorthand.FindAllStringSubmatch(css, -1) {
		if !strings.Contains(m[1], "/var(--lh-text) ") {
			found = append(found, "font: "+strings.TrimSpace(m[1]))
		}
	}
	definitions := map[string]bool{"1.25": true, "1.1": true, "1.5": true, "calc(var(--fs-h4) * var(--lh-text))": true}
	for _, m := range siteLineHeightToken.FindAllStringSubmatch(css, -1) {
		value := strings.TrimSpace(m[1])
		if !definitions[value] {
			found = append(found, "a token of "+value)
		}
		delete(definitions, value)
	}
	return found
}

// TestSitePagesLineHeights: the two sheets have three line heights, --lh-text, --lh-title and --lh-rows, each defined one time; a rule has a number of its own only to take the line space away (0, 1).
func TestSitePagesLineHeights(t *testing.T) {
	sheets := sitePagesTestReadCSS(t, "pages-core.css") + sitePagesTestReadCSS(t, "pages-full.css")
	for _, value := range siteLineHeights(sheets) {
		t.Errorf("%s is no line height of the sheets; use var(--lh-text), var(--lh-title) or var(--lh-rows)", value)
	}
	if !strings.Contains(sheets, "--lh-text: 1.25; --lh-title: 1.1; --lh-rows: 1.5;") || !strings.Contains(sheets, "--title-line: calc(var(--fs-h4) * var(--lh-text));") {
		t.Error("the sheets do not set --lh-text: 1.25, --lh-title: 1.1, --lh-rows: 1.5 and the title line from --lh-text")
	}
	places := siteLineHeightValue.FindAllStringSubmatchIndex(sheets, -1)
	if len(places) < 30 {
		t.Fatalf("the sheets have %d line-height declarations, want 30 or more", len(places))
	}
	for _, place := range places {
		if old := sheets[:place[2]] + "1.45" + sheets[place[3]:]; len(siteLineHeights(old)) != 1 {
			t.Errorf("the gate does not find a number at %q", sheets[place[0]:place[1]])
		}
	}
	refused := []string{
		".x { line-height : 1.4; }", ".x { LINE-HEIGHT: 1.4; }", ".x { line-height:1.4 }", ".x { line-height: 140%; }", ".x { line-height: 22px; }",
		".x { line-height: calc(var(--lh-text) * 1.3); }", ".x { line-height: var(--lh-text, 1.4); }", ".x { line-height: 1.1; }", ".x { line-height: 1.15; }",
		".x { font: 1rem/1.2 x; }", ".x { font: 1rem/normal x; }", ".x { font: 1rem/var(--lh-other) x; }", ".x { font: 1rem x; }",
		".x { --lh-text: 1.45; }", ".x { --lh-card: 1.25; }", ":root { --title-line: calc(var(--fs-h4) * 1.2); }",
	}
	for _, form := range refused {
		if len(siteLineHeights(sheets+form)) != 1 {
			t.Errorf("the gate does not find %q", form)
		}
	}
	for _, kept := range []string{"@media (max-width: 720px) { .x { line-height: var(--lh-rows); } }", ".x { line-height: 1; font-family: var(--mono); }", ".x { font-size: 1rem; font-weight: 700; }"} {
		if found := siteLineHeights(sheets + kept); len(found) != 0 {
			t.Errorf("the gate refuses %q: %v", kept, found)
		}
	}
}
