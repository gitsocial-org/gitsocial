// site_asset_gates_test.go - Source gates on the scripts of the site app: one builder for each shared piece of markup
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// siteAssetScripts gives the text of each script at the top of assets, by name.
func siteAssetScripts(t *testing.T) map[string]string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join("assets", "*.js"))
	if err != nil || len(names) == 0 {
		t.Fatalf("list the scripts of assets: %v", err)
	}
	out := map[string]string{}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		out[filepath.Base(name)] = string(data)
	}
	return out
}

// siteAssetFuncSpan gives the start and end offsets of the declaration of a function in a script, from "function" or "async function" to its closing brace at the same indent; -1 when it has none.
func siteAssetFuncSpan(src, name string) (int, int) {
	m := regexp.MustCompile(`(?m)^([ \t]*)(?:async )?function ` + name + `\(`).FindStringSubmatchIndex(src)
	if m == nil {
		return -1, -1
	}
	end := strings.Index(src[m[1]:], "\n"+src[m[2]:m[3]]+"}\n")
	if end < 0 {
		return -1, -1
	}
	return m[0], m[1] + end + len(src[m[2]:m[3]]) + 2
}

// siteAssetLine gives the line number of an offset in a script.
func siteAssetLine(src string, at int) int {
	return strings.Count(src[:at], "\n") + 1
}

// TestSiteAssets_oneAuthorLine: only authorLine calls authorEl and authorSpan, other than the call of authorSpan in authorEl, and no other code writes the class author, so each author line of the app has one builder.
func TestSiteAssets_oneAuthorLine(t *testing.T) {
	scripts := siteAssetScripts(t)
	render := scripts["gs-render.js"]
	if s, _ := siteAssetFuncSpan(render, "authorLine"); s < 0 {
		t.Fatal("gs-render.js has no function authorLine")
	}
	call := regexp.MustCompile(`\bauthor(El|Span)\(`)
	byHand := regexp.MustCompile("\\bauthorAttrs\\(|class: [\"'`](?:[^\"'`\n]*\\s)?author[\\s\"'`]")
	inFunc := func(src, name string, at int) bool {
		start, end := siteAssetFuncSpan(src, name)
		return at >= start && at < end
	}
	for name, src := range scripts {
		lineStart, lineEnd := siteAssetFuncSpan(src, "authorLine")
		elStart, elEnd := siteAssetFuncSpan(src, "authorEl")
		for _, m := range byHand.FindAllStringIndex(src, -1) {
			if !inFunc(src, "authorAttrs", m[0]) && !inFunc(src, "authorSpan", m[0]) && !inFunc(src, "authorEl", m[0]) {
				t.Errorf("%s:%d builds an author by hand; build the line with authorLine", name, siteAssetLine(src, m[0]))
			}
		}
		for _, m := range call.FindAllStringSubmatchIndex(src, -1) {
			at := m[0]
			if strings.HasSuffix(src[:at], "function ") || (at > lineStart && at < lineEnd) {
				continue
			}
			if src[m[2]:m[3]] == "Span" && at > elStart && at < elEnd {
				continue
			}
			t.Errorf("%s:%d calls author%s outside authorLine; build the line with authorLine", name, siteAssetLine(src, at), src[m[2]:m[3]])
		}
	}
}

// TestSiteAssets_oneQuoteBox: no class of the assets starts with "embedded", and only quoteBox writes the class reply-quote, so each quote box of the app has one builder and one look.
func TestSiteAssets_oneQuoteBox(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("assets", "*.*"))
	if err != nil {
		t.Fatalf("list the assets: %v", err)
	}
	quotedClass := regexp.MustCompile("[\"'`](?:[\\w -]*\\s)?embedded[\\w-]*(?:\\s[\\w -]*)?[\"'`]")
	selector := regexp.MustCompile(`\.embedded[\w-]*`)
	for _, name := range names {
		if ext := filepath.Ext(name); ext != ".js" && ext != ".css" && ext != ".html" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		src := string(data)
		found := quotedClass.FindAllStringIndex(src, -1)
		if filepath.Ext(name) == ".css" {
			found = append(found, selector.FindAllStringIndex(src, -1)...)
		}
		for _, m := range found {
			t.Errorf("%s:%d names the class %s; a quote box is .reply-quote", filepath.Base(name), siteAssetLine(src, m[0]), src[m[0]:m[1]])
		}
	}
	scripts := siteAssetScripts(t)
	if s, _ := siteAssetFuncSpan(scripts["gs-render.js"], "quoteBox"); s < 0 {
		t.Fatal("gs-render.js has no function quoteBox")
	}
	writes := regexp.MustCompile("[\"'`](?:[^\"'`\n]*\\s)?reply-quote[\\s\"'`]")
	for name, src := range scripts {
		start, end := siteAssetFuncSpan(src, "quoteBox")
		for _, m := range writes.FindAllStringIndex(src, -1) {
			if m[0] < start || m[0] > end {
				t.Errorf("%s:%d writes the class reply-quote outside quoteBox; build the box with quoteBox", name, siteAssetLine(src, m[0]))
			}
		}
	}
}

// TestSiteAssets_oneMark: only markEl writes the glyph of a mark, the class mark and the class mark-forge, withoutBadge alone matches the glyph to remove it, only the author line, the edited bit, the adopter bit and the rows of the marks call markEl, only the commit card, the graph row and the commit page call forgeAuthor, only forgeAuthor writes the field forge of an author, in gs-render.js only forgeAuthor and the commit page call forgeCheck, and only markStatement writes the statement of a record, which only markEl and markRows call, so the title of each mark is the text of its row.
func TestSiteAssets_oneMark(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("assets", "*.*"))
	if err != nil {
		t.Fatalf("list the assets: %v", err)
	}
	glyph := regexp.MustCompile(`(?i)⚿|\\u26bf|\\u\{26bf\}|&#x26bf;|&#9919;|\\26bf`)
	writes := regexp.MustCompile("class: [\"'`](?:[^\"'`\n]*\\s)?mark[\\s\"'`]")
	forgeClass := regexp.MustCompile(`mark-forge`)
	call := regexp.MustCompile(`\bmarkEl\(`)
	statement := regexp.MustCompile(`checked the signature|with its own key`)
	statementCall := regexp.MustCompile(`\bmarkStatement\(`)
	authorCall := regexp.MustCompile(`\bforgeAuthor\(`)
	forgeField := regexp.MustCompile("(?:\\bforge|[\"'`]forge[\"'`])\\s*:|\\.forge\\s*=[^=]|\\[[\"'`]forge[\"'`]\\]\\s*=[^=]")
	checkCall := regexp.MustCompile(`\bforgeCheck\(`)
	render, _ := os.ReadFile(filepath.Join("assets", "gs-render.js"))
	for _, f := range []string{"markEl", "markStatement", "forgeAuthor"} {
		if s, _ := siteAssetFuncSpan(string(render), f); s < 0 {
			t.Fatalf("gs-render.js has no function %s", f)
		}
	}
	inFunc := func(src, name string, at int) bool {
		start, end := siteAssetFuncSpan(src, name)
		return start >= 0 && at >= start && at < end
	}
	for _, name := range names {
		if ext := filepath.Ext(name); ext != ".js" && ext != ".css" && ext != ".html" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		src, base := string(data), filepath.Base(name)
		in := func(file string, at int, funcs ...string) bool {
			for _, f := range funcs {
				if base == file && inFunc(src, f, at) {
					return true
				}
			}
			return false
		}
		for _, m := range glyph.FindAllStringIndex(src, -1) {
			if !in("gs-render.js", m[0], "markEl") && !in("gs-core.js", m[0], "withoutBadge") {
				t.Errorf("%s:%d writes the glyph of a mark outside markEl; build the mark with markEl", base, siteAssetLine(src, m[0]))
			}
		}
		for _, m := range writes.FindAllStringIndex(src, -1) {
			if !in("gs-render.js", m[0], "markEl") {
				t.Errorf("%s:%d writes the class mark outside markEl; build the mark with markEl", base, siteAssetLine(src, m[0]))
			}
		}
		if filepath.Ext(name) != ".css" {
			for _, m := range forgeClass.FindAllStringIndex(src, -1) {
				if !in("gs-render.js", m[0], "markEl") {
					t.Errorf("%s:%d writes the class mark-forge outside markEl; build the mark with markEl", base, siteAssetLine(src, m[0]))
				}
			}
		}
		for _, m := range call.FindAllStringIndex(src, -1) {
			if strings.HasSuffix(src[:m[0]], "function ") {
				continue
			}
			if !in("gs-render.js", m[0], "authorLine", "editedBit", "adopterBit", "markRows") {
				t.Errorf("%s:%d calls markEl outside the author line, the edited bit, the adopter bit and the rows of the marks", base, siteAssetLine(src, m[0]))
			}
		}
		for _, m := range statement.FindAllStringIndex(src, -1) {
			if !in("gs-render.js", m[0], "markStatement") {
				t.Errorf("%s:%d writes the statement of a record outside markStatement; give the text with markStatement", base, siteAssetLine(src, m[0]))
			}
		}
		for _, m := range authorCall.FindAllStringIndex(src, -1) {
			if !strings.HasSuffix(src[:m[0]], "function ") && !in("gs-render.js", m[0], "commitCard", "graphRowText", "commitDetail") {
				t.Errorf("%s:%d calls forgeAuthor outside the commit card, the graph row and the commit page", base, siteAssetLine(src, m[0]))
			}
		}
		if filepath.Ext(name) != ".css" {
			for _, m := range forgeField.FindAllStringIndex(src, -1) {
				if !in("gs-render.js", m[0], "forgeAuthor") {
					t.Errorf("%s:%d writes the field forge outside forgeAuthor; give the gray check with forgeAuthor", base, siteAssetLine(src, m[0]))
				}
			}
		}
		for _, m := range checkCall.FindAllStringIndex(src, -1) {
			if base == "gs-render.js" && !in("gs-render.js", m[0], "forgeAuthor", "commitDetail") {
				t.Errorf("%s:%d calls forgeCheck outside forgeAuthor and commitDetail", base, siteAssetLine(src, m[0]))
			}
		}
		for _, m := range statementCall.FindAllStringIndex(src, -1) {
			if strings.HasSuffix(src[:m[0]], "function ") {
				continue
			}
			if !in("gs-render.js", m[0], "markEl", "markRows") {
				t.Errorf("%s:%d calls markStatement outside markEl and markRows", base, siteAssetLine(src, m[0]))
			}
		}
	}
}
