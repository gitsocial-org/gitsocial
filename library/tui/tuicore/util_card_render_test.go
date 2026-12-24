// util_card_render_test.go - Card render behavior: the verified badge and width truncation
package tuicore

import (
	"regexp"
	"strings"
	"testing"
)

// lastSGR returns the last color or attribute sequence in s, and whether one is present.
func lastSGR(s string) (string, bool) {
	last, found := "", false
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			i++
			continue
		}
		end := escapeEnd(s, i)
		if seq := s[i:end]; strings.HasSuffix(seq, "m") {
			last, found = seq, true
		}
		i = end
	}
	return last, found
}

// hasBrokenEscape reports whether s ends inside an escape sequence.
func hasBrokenEscape(s string) bool {
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			i++
			continue
		}
		end := escapeEnd(s, i)
		last := s[end-1]
		terminated := last == '\x07' || (last >= 0x40 && last <= 0x5a) || (last >= 0x61 && last <= 0x7a)
		if !terminated {
			return true
		}
		i = end
	}
	return false
}

// linkLeftOpen reports whether s opens an OSC 8 hyperlink it never closes.
func linkLeftOpen(s string) bool {
	open := false
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			i++
			continue
		}
		end := escapeEnd(s, i)
		if link, opens := osc8(s[i:end]); link {
			open = opens
		}
		i = end
	}
	return open
}

// A truncated string fits the width, keeps its escapes whole, and closes an open style or link.
func TestTruncateToWidth(t *testing.T) {
	inputs := []string{
		"abcdefgh\x1b[38;5;196mij",
		"abc\x1b[38;5;196mdefghij",
		"\x1b[38;5;196mred text here\x1b[0m and more",
		"plain text here",
		"héllo wörld ünicode 日本語",
		"\x1b]8;;http://x\x07link\x1b]8;;\x07 tail",
		Hyperlink("http://x", "a linked label") + " tail",
	}
	for _, in := range inputs {
		full := AnsiWidth(in)
		for w := 1; w <= full; w++ {
			got := TruncateToWidth(in, w)
			if AnsiWidth(got) > w {
				t.Fatalf("width %d of %q: %q is %d cells wide", w, in, got, AnsiWidth(got))
			}
			if hasBrokenEscape(got) {
				t.Fatalf("width %d of %q: %q ends inside an escape", w, in, got)
			}
			if got == in {
				continue
			}
			if seq, ok := lastSGR(got); ok && seq != "\x1b[0m" {
				t.Fatalf("width %d of %q: %q leaves %q open", w, in, got, seq)
			}
			if linkLeftOpen(got) {
				t.Fatalf("width %d of %q: %q leaves a hyperlink open", w, in, got)
			}
		}
	}
}

// A card rendered with Bold draws every body line bold and closes the style; without it, none.
func TestBoldCardBodyLines(t *testing.T) {
	card := Card{
		Header:  CardHeader{Title: "Alice"},
		Content: CardContent{Text: "first body line\n\nsecond body line"},
	}
	for _, markdown := range []bool{true, false} {
		opts := CardOptions{Width: 80, WrapWidth: 79, MaxLines: -1, Markdown: markdown}
		boldOpts := opts
		boldOpts.Bold = true
		lines := bodyLines(RenderCard(card, boldOpts))
		if len(lines) != 2 {
			t.Fatalf("markdown %v: found %d body lines, want 2", markdown, len(lines))
		}
		for _, line := range lines {
			if !strings.Contains(line, "\x1b[1m") {
				t.Fatalf("markdown %v: body line %q is not bold", markdown, line)
			}
			if !strings.HasSuffix(line, "\x1b[22m") {
				t.Fatalf("markdown %v: body line %q leaves bold open", markdown, line)
			}
		}
		for _, line := range bodyLines(RenderCard(card, opts)) {
			if strings.Contains(line, "\x1b[1m") {
				t.Fatalf("markdown %v: unbolded body line %q is bold", markdown, line)
			}
		}
	}
}

// bodyLines returns the rendered lines carrying the test card's body text.
func bodyLines(rendered string) []string {
	var out []string
	for _, line := range strings.Split(rendered, "\n") {
		if strings.Contains(line, "body") {
			out = append(out, line)
		}
	}
	return out
}

// The verified badge is drawn from VerifiedEmail and EditorVerifiedEmail, never from card text.
func TestVerifiedBadgeComesFromFlags(t *testing.T) {
	const spoof = "Mallory ⚿"
	cases := []struct {
		name string
		card Card
	}{
		{"title", Card{Header: CardHeader{Title: spoof}}},
		{"edited_by", Card{Header: CardHeader{Title: "Alice", IsEdited: true, EditedBy: spoof}}},
		{"subtitle", Card{Header: CardHeader{Title: "Alice", Subtitle: []HeaderPart{{Text: spoof}}}}},
		{"badge", Card{Header: CardHeader{Title: "Alice", Badge: spoof}}},
		{"nested_title", Card{
			Header: CardHeader{Title: "Alice"},
			Nested: []NestedCard{{Position: "after", Card: Card{Header: CardHeader{Title: spoof}}}},
		}},
	}
	opts := CardOptions{Width: 80, WrapWidth: 79}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.Count(RenderCard(tc.card, opts), "⚿"); got != 0 {
				t.Fatalf("unflagged card rendered %d badges, want 0", got)
			}
			verified := tc.card
			verified.Header.VerifiedEmail = "alice@example.test"
			if got := strings.Count(RenderCard(verified, opts), "⚿"); got != 1 {
				t.Fatalf("verified card rendered %d badges, want 1", got)
			}
			both := verified
			both.Header.IsEdited = true
			both.Header.EditedBy = spoof
			both.Header.EditorVerifiedEmail = "mallory@example.test"
			if got := strings.Count(RenderCard(both, opts), "⚿"); got != 2 {
				t.Fatalf("verified and editor-verified card rendered %d badges, want 2", got)
			}
		})
	}
}

// TestExtractURLs_refsRideTheList: a commit ref extracts beside bare URLs and restores as an internal anchor.
func TestExtractURLs_refsRideTheList(t *testing.T) {
	content := "fixed in #commit:abc123def456@gitmsg/pm, see https://example.com and #commit:1234567, on #branch:feature/x, in #file:src/auth.go@main:L42-50."
	stripped, urls := extractURLs(content)
	if len(urls) != 5 {
		t.Fatalf("extracted = %v, want the four refs and the url", urls)
	}
	if urls[0] != "#commit:abc123def456@gitmsg/pm" || urls[2] != "#commit:1234567" || urls[3] != "#branch:feature/x" || urls[4] != "#file:src/auth.go@main:L42-50" {
		t.Errorf("refs = %q, want the trailing period and comma trimmed", urls)
	}
	anchors := NewAnchorCollector("t", -1)
	restored := restoreURLs(stripped, urls, anchors, false)
	if !strings.Contains(restored, "#commit:abc123def456@gitmsg/pm") {
		t.Errorf("restored text lost the ref: %q", restored)
	}
	zones := anchors.Zones()
	if len(zones) != 5 {
		t.Fatalf("zones = %d, want 5", len(zones))
	}
	if zones[0].Location.Path != "/ref" || zones[0].Location.Param("ref") != "#commit:abc123def456@gitmsg/pm" {
		t.Errorf("ref zone location = %+v, want /ref carrying the ref", zones[0].Location)
	}
	if zones[1].Location.Path != "https://example.com" {
		t.Errorf("url zone location = %+v, want the external url", zones[1].Location)
	}
}

// TestExtractURLs_crossRepoRefStaysInItsURL: a ref fragment inside a URL is that URL's own, and the offsets stay whole.
func TestExtractURLs_crossRepoRefStaysInItsURL(t *testing.T) {
	content := "see https://forge.example/x#commit:abc1234 now"
	stripped, urls := extractURLs(content)
	if len(urls) != 1 || urls[0] != "https://forge.example/x#commit:abc1234" {
		t.Fatalf("extracted = %v, want the one full url", urls)
	}
	restored := restoreURLs(stripped, urls, nil, false)
	if !strings.Contains(restored, "now") || !strings.Contains(restored, "see ") {
		t.Errorf("surrounding text corrupted: %q", restored)
	}
	bare := "word#commit:abc1234 and ok"
	if _, refs := extractURLs(bare); len(refs) != 0 {
		t.Errorf("a ref without a boundary extracted: %v", refs)
	}
}

// TestExtractContentLinks_refUsesLocRef: the links panel's ref entry resolves at navigation time.
func TestExtractContentLinks_refUsesLocRef(t *testing.T) {
	links := ExtractContentLinks("fix in #commit:abc123def456", "", "")
	if len(links) != 1 {
		t.Fatalf("links = %+v, want the one ref", links)
	}
	if links[0].Location.Path != "/ref" || links[0].Location.Param("ref") != "#commit:abc123def456" {
		t.Errorf("ref link location = %+v, want /ref carrying the ref", links[0].Location)
	}
}

// TestExtractContentLinks_mentionsFollowTheRefs: a mention is the last token kind, linked to the author search, and a mention inside a url stays in the url.
func TestExtractContentLinks_mentionsFollowTheRefs(t *testing.T) {
	text := "ping @bob@example.com about #commit:abc123def456 at https://forge.example/@x@y.org/repo"
	links := ExtractContentLinks(text, "", "")
	if len(links) != 3 {
		t.Fatalf("links = %+v, want the ref, the url and the mention", links)
	}
	if links[2].Label != "@bob@example.com" || links[2].Location.Param("q") != "author:bob@example.com" {
		t.Errorf("mention link = %+v, want the author search", links[2])
	}
	anchors := NewAnchorCollector("t", -1)
	rendered := RenderMarkdownWithAnchors(text, 0, anchors)
	zones := anchors.Zones()
	if len(zones) != len(links) {
		t.Fatalf("zones = %d, links = %d", len(zones), len(links))
	}
	for i := range zones {
		if zones[i].Location.Path != links[i].Location.Path || zones[i].Location.Param("q") != links[i].Location.Param("q") {
			t.Errorf("zone %d = %+v, link %d = %+v", i, zones[i].Location, i, links[i].Location)
		}
	}
	if !strings.Contains(rendered, "@bob@example.com") {
		t.Errorf("rendered text lost the mention: %q", rendered)
	}
}

// TestExtractContentLinks_repoRefResolvesInApp: a url that carries a ref of a repository resolves at navigation time, and a plain url opens outside.
func TestExtractContentLinks_repoRefResolvesInApp(t *testing.T) {
	links := ExtractContentLinks("see https://forge.example/x#commit:abc123def456 and https://forge.example/x#readme", "", "")
	if len(links) != 2 {
		t.Fatalf("links = %+v, want the two urls", links)
	}
	if links[0].Location.Path != "/ref" || links[0].Location.Param("ref") != "https://forge.example/x#commit:abc123def456" {
		t.Errorf("repo ref link = %+v, want /ref carrying the url", links[0].Location)
	}
	if links[1].Location.Path != "https://forge.example/x#readme" {
		t.Errorf("plain url link = %+v, want the external url", links[1].Location)
	}
}

// TestExtractContentLinks_mentionInCodeStaysText: a mention inside a code block or an inline code span is not a link.
func TestExtractContentLinks_mentionInCodeStaysText(t *testing.T) {
	text := "run `git log --author=@a@example.com` or\n```\ngit shortlog @b@example.com\n```\nthen ask @c@example.com"
	links := ExtractContentLinks(text, "", "")
	if len(links) != 1 || links[0].Label != "@c@example.com" {
		t.Errorf("links = %+v, want the one mention outside code", links)
	}
}

// TestMarkMentions_urlStaysWhole: a subject mention inside a url is not a link, and the highlight does not split a mention zone.
func TestMarkMentions_urlStaysWhole(t *testing.T) {
	subject := "Ask @bob@example.com, see https://forge.example/@x@y.org/repo"
	links := MentionLinks(subject)
	if len(links) != 1 || links[0].Label != "@bob@example.com" {
		t.Fatalf("links = %+v, want the one mention outside the url", links)
	}
	anchors := NewAnchorCollector("t", -1)
	marked := MarkMentions(subject, Bold, "bob", anchors)
	if len(anchors.Zones()) != 1 || !strings.Contains(marked, "https://forge.example/@x@y.org/repo") {
		t.Errorf("marked = %q with %d zones, want one zone and the url whole", marked, len(anchors.Zones()))
	}
}

// tuiHyperlinkRe matches the open and the close of a hyperlink that the TUI itself writes for a url of a body.
var tuiHyperlinkRe = regexp.MustCompile(`\x1b\[38;5;\d+;4m\x1b\]8;;[^\x07]*\x07|\x1b\]8;;\x07\x1b\[39;24m`)

// TestRenderMarkdown_bodyWithAnEscapeSequence: a control character or a numeric reference to one in a body does not stop the render and does not reach the frame.
func TestRenderMarkdown_bodyWithAnEscapeSequence(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"osc8", "Intro\n\n\x1b]8;;mailto:mallory@example.test\x07text\x1b]8;;\x07\n\nmore", "text"},
		{"hexReference", "a &#x1b;]8;;https://evil.test&#x7;click here", "here"},
		{"decimalReference", "Intro\n\n&#27;]8;;http://x.test&#7;text&#27;]8;;&#7;\n\nmore", "text"},
		{"referenceInInlineCode", "Intro\n\n`&#27;]8;;http://x.test&#7;text&#27;]8;;&#7;`\n\nmore", "text"},
		{"carriageReturnAndBackspace", "plain &#13;over &#8;&#8;", "over"},
		{"sgrReference", "&#27;[31mred", "red"},
		{"upperHexAndZeros", "Intro\n\n&#X0001B;]8;;http://x.test&#x07;text\n\nmore", "text"},
		{"octalOfGoldmark", "Intro\n\n&#033;]8;;http://x.test&#007;text\n\nmore", "text"},
		{"c1Reference", "a &#155;31mred", "red"},
		{"joinAfterTheCharacterFilter", "Intro\n\n&#2\x1b7;]8;;http://x.test&#\x077;text\n\nmore", "text"},
		{"joinAfterAReference", "Intro\n\n&#&#27;27;]8;;http://x.test&#&#7;7;text\n\nmore", "text"},
	}
	for _, c := range cases {
		renders := map[string]func() string{
			"RenderMarkdownWithAnchors": func() string { return RenderMarkdownWithAnchors(c.body, 80, NewAnchorCollector("t", -1)) },
			"RenderMarkdown":            func() string { return RenderMarkdown(c.body, 80) },
			"RenderCard": func() string {
				card := Card{Header: CardHeader{Title: "Mallory"}, Content: CardContent{Text: c.body}}
				return RenderCard(card, CardOptions{Width: 80, WrapWidth: 79, MaxLines: -1, Markdown: true, Bold: true})
			},
		}
		for name, render := range renders {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				var out string
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("render panicked: %v", r)
						}
					}()
					out = render()
				}()
				ownLinks := tuiHyperlinkRe.ReplaceAllString(out, "")
				for _, bad := range []string{"\x1b]", "\x07", "\r", "\b", "\x1b[31mred", "\u009b"} {
					if strings.Contains(ownLinks, bad) {
						t.Errorf("render = %q, want no %q of the body", out, bad)
					}
				}
				if !strings.Contains(out, c.want) {
					t.Errorf("render = %q, want %q of the body", out, c.want)
				}
			})
		}
	}
}

// TestWithoutControlReferences_keepsLineFeedAndTab: a reference to a control goes in each form that goldmark reads, and a reference to a line feed or a tab stays.
func TestWithoutControlReferences_keepsLineFeedAndTab(t *testing.T) {
	cases := map[string]string{
		"a&#27;b":             "ab",
		"a&#x1b;b&#X1B;c":     "abc",
		"a&#0000027;b":        "ab",
		"a&#00000027;b":       "a&#00000027;b",
		"a&#033;b":            "ab",
		"a&#x0000001b;b":      "ab",
		"a&#127;b&#x9f;c":     "abc",
		"a&#&#27;27;b":        "ab",
		"a&#10;b&#9;c&#x0a;":  "a&#10;b&#9;c&#x0a;",
		"a&#27b &#160; &amp;": "a&#27b &#160; &amp;",
	}
	for in, want := range cases {
		if got := withoutControlReferences(in); got != want {
			t.Errorf("withoutControlReferences(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCachedGlamourRender_panicIsAnError: a panic of the renderer gives an error and no cached row.
func TestCachedGlamourRender_panicIsAnError(t *testing.T) {
	out, err := cachedGlamourRender(nil, 'p', "body of the panic test")
	if err == nil {
		t.Fatalf("cachedGlamourRender with a nil renderer = %q, want an error", out)
	}
	if _, cached := currentTheme.glamourCache["pbody of the panic test"]; cached {
		t.Error("the failed render is in the cache")
	}
}

// TestExtractContentLinks_controlInsideAToken: a body with a control inside a mention, a ref or a url lists each link that its render marks, with and without Markdown.
func TestExtractContentLinks_controlInsideAToken(t *testing.T) {
	bodies := []string{
		"ask @alice@exa\x07mple.test about #commit:abc\x1bdef123456",
		"see https://exa\x1bmple.test/a\x07b",
		"ask @alice@exa&#27;mple.test",
	}
	for _, body := range bodies {
		links := ExtractContentLinks(body, "", "")
		renders := map[string]func(*AnchorCollector){
			"RenderMarkdownWithAnchors": func(a *AnchorCollector) { RenderMarkdownWithAnchors(body, 80, a) },
			"RenderCardMarkdown": func(a *AnchorCollector) {
				RenderCard(Card{Content: CardContent{Text: body}}, CardOptions{Width: 80, WrapWidth: 79, MaxLines: -1, Markdown: true, Anchors: a})
			},
			"RenderCardPlain": func(a *AnchorCollector) {
				RenderCard(Card{Content: CardContent{Text: body}}, CardOptions{Width: 80, WrapWidth: 79, MaxLines: -1, Anchors: a})
			},
		}
		for name, render := range renders {
			anchors := NewAnchorCollector("t", -1)
			render(anchors)
			zones := anchors.Zones()
			if len(zones) == 0 || len(zones) != len(links) {
				t.Errorf("%s(%q) marks %d links and ExtractContentLinks lists %d, want equal and not 0", name, body, len(zones), len(links))
				continue
			}
			for i, zone := range zones {
				if zone.Location.Key() != links[i].Location.Key() {
					t.Errorf("%s(%q): mark %d = %+v, link %d = %+v, want the same location", name, body, i, zone.Location, i, links[i].Location)
				}
			}
		}
	}
}
