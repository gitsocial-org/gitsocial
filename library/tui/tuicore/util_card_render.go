// util_card_render.go - Card rendering functions
package tuicore

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

var (
	// Matches email autolinks like <user@domain.com> to escape them before glamour
	emailAutolinkRe = regexp.MustCompile(`<([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})>`)
	// Matches fenced code blocks (``` or ~~~)
	codeBlockRe = regexp.MustCompile("(?s)(?:```(\\w*)\\n(.*?)```|~~~(\\w*)\\n(.*?)~~~)")
	// Matches an inline code span
	inlineCodeRe = regexp.MustCompile("`[^`\n]+`")
	// Matches bare URLs (not inside markdown link syntax or HTML attributes)
	urlRe = regexp.MustCompile(`https?://[^\s)>\]"]+`)
	// Matches markdown links [text](http-url) with capture groups
	mdLinkExtractRe = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)]+)\)`)
	// Matches markdown images ![alt](url) with optional {attrs} suffix (GitLab/Kramdown)
	mdImageExtractRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)(?:\{[^}]*\})?`)
	// Matches HTML <img> tags (self-closing or not)
	htmlImgRe    = regexp.MustCompile(`<img\s[^>]*?>`)
	htmlImgSrcRe = regexp.MustCompile(`src=["']([^"']+)["']`)
	htmlImgAltRe = regexp.MustCompile(`alt=["']([^"']+)["']`)
	// Email styling
	emailStyle = lipgloss.NewStyle().Foreground(accentEmail)
	// Matches a numeric character reference in the forms that goldmark decodes
	numericRefRe = regexp.MustCompile(`&#(?:[xX]([0-9a-fA-F]+)|([0-9]{1,7}));`)
)

// cachedGlamourRender calls renderer.Render with caching. variant identifies the renderer ("n" or "m").
func cachedGlamourRender(renderer *glamour.TermRenderer, variant byte, input string) (rendered string, err error) {
	key := string(variant) + input
	cache := currentTheme.glamourCache
	if cached, ok := cache[key]; ok {
		return cached, nil
	}
	defer func() {
		if r := recover(); r != nil {
			rendered, err = "", fmt.Errorf("render markdown: %v", r)
		}
	}()
	rendered, err = renderer.Render(input)
	if err != nil {
		return "", err
	}
	if len(cache) >= 256 {
		clear(cache)
	}
	cache[key] = rendered
	return rendered, nil
}

const codePlaceholderPrefix = "\x00CODE"
const urlPlaceholderPrefix = "\x00URL"
const mdLinkPlaceholderPrefix = "\x00MDLINK"
const mdImagePlaceholderPrefix = "\x00MDIMG"
const mentionPlaceholderPrefix = "\x00MENTION"

type codeBlock struct {
	language string
	code     string
}

type mdLink struct {
	text string
	url  string
}

type mdImage struct {
	alt string
	url string
}

// bodyTokens holds the linkable tokens taken out of a body before glamour, in the order they are restored and marked: images, markdown links, urls and refs, mentions.
type bodyTokens struct {
	images   []mdImage
	links    []mdLink
	urls     []string
	mentions []string
}

// extractBodyTokens replaces the linkable tokens of a body with placeholders; a later pass restores them in the same order.
func extractBodyTokens(text string) (string, bodyTokens) {
	var tokens bodyTokens
	text = convertHTMLImages(strings.TrimSpace(text))
	text, tokens.images = extractMarkdownImages(text)
	text, tokens.links = extractMarkdownLinks(text)
	text, tokens.urls = extractURLs(text)
	text, tokens.mentions = extractMentions(text)
	return text, tokens
}

// restoreBodyTokens puts the tokens back as styled, zone-marked text; the n-th mark is the n-th link of ExtractContentLinks.
func restoreBodyTokens(text string, tokens bodyTokens, anchors *AnchorCollector, dimmed bool) string {
	text = restoreMarkdownImages(text, tokens.images, anchors, dimmed)
	text = restoreMarkdownLinks(text, tokens.links, anchors, dimmed)
	text = restoreURLs(text, tokens.urls, anchors, dimmed)
	return restoreMentions(text, tokens.mentions, anchors, dimmed)
}

// extractCodeBlocks extracts fenced code blocks from content and replaces them with placeholders.
func extractCodeBlocks(content string) (string, []codeBlock) {
	var blocks []codeBlock
	result := codeBlockRe.ReplaceAllStringFunc(content, func(match string) string {
		subs := codeBlockRe.FindStringSubmatch(match)
		var lang, code string
		if subs[1] != "" || subs[2] != "" {
			lang = subs[1]
			code = subs[2]
		} else {
			lang = subs[3]
			code = subs[4]
		}
		idx := len(blocks)
		blocks = append(blocks, codeBlock{language: lang, code: code})
		return fmt.Sprintf("\n%s%d\x00\n", codePlaceholderPrefix, idx)
	})
	return result, blocks
}

// restoreCodeBlocks replaces code block placeholders with Chroma-highlighted output.
func restoreCodeBlocks(content string, blocks []codeBlock, dimmed bool) string {
	for i, block := range blocks {
		placeholder := fmt.Sprintf("%s%d\x00", codePlaceholderPrefix, i)
		highlighted := highlight(strings.TrimRight(block.code, "\n"), block.language, dimmed, false)
		content = strings.Replace(content, placeholder, highlighted, 1)
	}
	return content
}

// extractMarkdownLinks extracts [text](http-url) patterns and replaces them with placeholders.
// Must run BEFORE extractURLs so bare URL extraction doesn't eat URLs inside markdown links.
func extractMarkdownLinks(content string) (string, []mdLink) {
	var links []mdLink
	result := mdLinkExtractRe.ReplaceAllStringFunc(content, func(match string) string {
		subs := mdLinkExtractRe.FindStringSubmatch(match)
		idx := len(links)
		links = append(links, mdLink{text: subs[1], url: subs[2]})
		return fmt.Sprintf("%s%d\x00", mdLinkPlaceholderPrefix, idx)
	})
	return result, links
}

// dimResume returns the escape code that puts dimmed text back after a link resets the color.
func dimResume(dimmed bool) string {
	if !dimmed {
		return ""
	}
	return "\x1b[38;5;" + pickThemeColor(graySecondaryDark, graySecondaryLight) + "m"
}

// restoreMarkdownLinks replaces markdown link placeholders with styled OSC 8 terminal hyperlinks.
func restoreMarkdownLinks(content string, links []mdLink, anchors *AnchorCollector, dimmed bool) string {
	for i, link := range links {
		placeholder := fmt.Sprintf("%s%d\x00", mdLinkPlaceholderPrefix, i)
		replacement := anchors.MarkLink(link.text, link.url, Location{Path: link.url}) + dimResume(dimmed)
		content = strings.Replace(content, placeholder, replacement, 1)
	}
	return content
}

// convertHTMLImages converts HTML <img> tags to markdown ![alt](src) syntax.
func convertHTMLImages(text string) string {
	return htmlImgRe.ReplaceAllStringFunc(text, func(match string) string {
		srcMatch := htmlImgSrcRe.FindStringSubmatch(match)
		if len(srcMatch) < 2 {
			return match
		}
		alt := ""
		if altMatch := htmlImgAltRe.FindStringSubmatch(match); len(altMatch) >= 2 {
			alt = altMatch[1]
		}
		return fmt.Sprintf("![%s](%s)", alt, srcMatch[1])
	})
}

// extractMarkdownImages extracts ![alt](url) patterns and replaces them with placeholders.
// Must run BEFORE extractMarkdownLinks so link extraction doesn't eat the [alt](url) inside images.
func extractMarkdownImages(content string) (string, []mdImage) {
	var images []mdImage
	result := mdImageExtractRe.ReplaceAllStringFunc(content, func(match string) string {
		subs := mdImageExtractRe.FindStringSubmatch(match)
		idx := len(images)
		images = append(images, mdImage{alt: subs[1], url: subs[2]})
		return fmt.Sprintf("%s%d\x00", mdImagePlaceholderPrefix, idx)
	})
	return result, images
}

// restoreMarkdownImages replaces image placeholders with styled [IMAGE: alt] indicators.
func restoreMarkdownImages(content string, images []mdImage, anchors *AnchorCollector, dimmed bool) string {
	for i, img := range images {
		placeholder := fmt.Sprintf("%s%d\x00", mdImagePlaceholderPrefix, i)
		label := "IMAGE"
		if img.alt != "" {
			label = "IMAGE: " + img.alt
		}
		replacement := "\x1b[38;5;" + pickThemeColor(accentImageDark, accentImageLight) + "m[" + label + "]\x1b[39m"
		replacement = fmt.Sprintf("\x1b]8;;%s\x07%s\x1b]8;;\x07", img.url, replacement)
		if anchors != nil {
			loc := Location{Path: img.url}
			replacement = anchors.Mark(replacement, loc)
		}
		content = strings.Replace(content, placeholder, replacement+dimResume(dimmed), 1)
	}
	return content
}

// extractURLs extracts bare URLs from content and replaces them with placeholders.
// URLs inside markdown link syntax [text](url) are skipped to avoid breaking glamour rendering.
func extractURLs(content string) (string, []string) {
	mdSpans := mdLinkExtractRe.FindAllStringIndex(content, -1)
	urlMatches := urlRe.FindAllStringIndex(content, -1)
	// Refs ride the same placeholder list, so both paths restore them together; FindRefs skips a URL by the grammar of urlRe, so the spans do not overlap.
	for _, r := range protocol.FindRefs(content) {
		urlMatches = append(urlMatches, []int{r.Start, r.End})
	}
	sort.Slice(urlMatches, func(i, j int) bool { return urlMatches[i][0] < urlMatches[j][0] })
	if len(urlMatches) == 0 {
		return content, nil
	}
	isInMdLink := func(start, end int) bool {
		for _, span := range mdSpans {
			if start >= span[0] && end <= span[1] {
				return true
			}
		}
		return false
	}
	// Replace from end to preserve earlier offsets
	var urls []string
	var toReplace []struct{ start, end, idx int }
	for _, m := range urlMatches {
		if isInMdLink(m[0], m[1]) {
			continue
		}
		idx := len(urls)
		urls = append(urls, content[m[0]:m[1]])
		toReplace = append(toReplace, struct{ start, end, idx int }{m[0], m[1], idx})
	}
	for i := len(toReplace) - 1; i >= 0; i-- {
		r := toReplace[i]
		placeholder := fmt.Sprintf("%s%d\x00", urlPlaceholderPrefix, r.idx)
		content = content[:r.start] + placeholder + content[r.end:]
	}
	return content, urls
}

// restoreURLs replaces URL placeholders with styled, zone-marked URLs (when anchors != nil) or plain styled URLs.
func restoreURLs(content string, urls []string, anchors *AnchorCollector, dimmed bool) string {
	for i, u := range urls {
		placeholder := fmt.Sprintf("%s%d\x00", urlPlaceholderPrefix, i)
		var replacement string
		if strings.HasPrefix(u, "#") {
			replacement = anchors.Mark(LinkStyle(u), LocRef(u))
		} else {
			replacement = anchors.MarkLink(u, u, urlLocation(u))
		}
		content = strings.Replace(content, placeholder, replacement+dimResume(dimmed), 1)
	}
	return content
}

// urlLocation is the target of a bare url: a url that carries a ref of a repository resolves at navigation time, any other opens outside.
func urlLocation(u string) Location {
	if parsed := protocol.ParseRef(u); parsed.Type != protocol.RefTypeUnknown && parsed.Repository != "" && parsed.Value != "" {
		return LocRef(u)
	}
	return Location{Path: u}
}

// extractMentions replaces each @email mention outside code with a placeholder and returns the emails in text order.
func extractMentions(content string) (string, []string) {
	code := append(codeBlockRe.FindAllStringIndex(content, -1), inlineCodeRe.FindAllStringIndex(content, -1)...)
	var spans []protocol.MentionSpan
	for _, s := range protocol.FindMentions(content) {
		if !insideAny(code, s.Start) {
			spans = append(spans, s)
		}
	}
	if len(spans) == 0 {
		return content, nil
	}
	mentions := make([]string, len(spans))
	for i := len(spans) - 1; i >= 0; i-- {
		mentions[i] = spans[i].Email
		content = content[:spans[i].Start] + fmt.Sprintf("%s%d\x00", mentionPlaceholderPrefix, i) + content[spans[i].End:]
	}
	return content, mentions
}

// insideAny reports whether offset falls inside one of the spans.
func insideAny(spans [][]int, offset int) bool {
	for _, s := range spans {
		if offset >= s[0] && offset < s[1] {
			return true
		}
	}
	return false
}

// restoreMentions replaces mention placeholders with zone-marked links to the author search.
func restoreMentions(content string, mentions []string, anchors *AnchorCollector, dimmed bool) string {
	for i, email := range mentions {
		placeholder := fmt.Sprintf("%s%d\x00", mentionPlaceholderPrefix, i)
		replacement := anchors.Mark(LinkStyle("@"+email), LocFacet("author", email))
		content = strings.Replace(content, placeholder, replacement+dimResume(dimmed), 1)
	}
	return content
}

// ExtractContentLinks lists the links of a body in the order its render marks them: images, markdown links, urls and refs, mentions; a relative path resolves against the repository when one is given.
func ExtractContentLinks(body string, repoURL protocol.RepoID, branch string) []CardLink {
	_, tokens := extractBodyTokens(safeBody(body))
	links := make([]CardLink, 0, len(tokens.images)+len(tokens.links)+len(tokens.urls)+len(tokens.mentions))
	for _, img := range tokens.images {
		label := "IMAGE"
		if img.alt != "" {
			label = "IMAGE: " + img.alt
		}
		links = append(links, CardLink{Label: label, Location: Location{Path: resolveContentURL(img.url, repoURL, branch)}})
	}
	for _, link := range tokens.links {
		links = append(links, CardLink{Label: link.text, Location: Location{Path: resolveContentURL(link.url, repoURL, branch)}})
	}
	for _, u := range tokens.urls {
		if strings.HasPrefix(u, "#") {
			links = append(links, CardLink{Label: u, Location: LocRef(u)})
			continue
		}
		links = append(links, CardLink{Label: u, Location: urlLocation(u)})
	}
	for _, email := range tokens.mentions {
		links = append(links, CardLink{Label: "@" + email, Location: LocFacet("author", email)})
	}
	return links
}

// resolveContentURL resolves a relative path to a full URL using the repo's raw file URL.
func resolveContentURL(rawURL string, repoURL protocol.RepoID, branch string) string {
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return rawURL
	}
	if repoURL == "" {
		return rawURL
	}
	// Platform upload paths (e.g. /uploads/hash/file on GitLab) resolve using stored project ID.
	if strings.HasPrefix(rawURL, "/uploads/") {
		if protocol.DetectHost(string(repoURL)) == protocol.HostGitLab {
			if pid, err := cache.GetRepositoryMeta(repoURL, "platform_project_id"); err == nil && pid != "" {
				parsed, _ := url.Parse(string(repoURL))
				return parsed.Scheme + "://" + parsed.Host + "/-/project/" + pid + rawURL
			}
		}
		return string(repoURL) + rawURL
	}
	return protocol.FileURL(string(repoURL), branch, rawURL)
}

// ResolveContentURLs rewrites relative URLs in markdown images and links to absolute raw file URLs.
func ResolveContentURLs(text string, repoURL protocol.RepoID, branch string) string {
	if repoURL == "" {
		return text
	}
	text = convertHTMLImages(text)
	// Resolve images: ![alt](relative) → ![alt](https://...)
	text = mdImageExtractRe.ReplaceAllStringFunc(text, func(match string) string {
		subs := mdImageExtractRe.FindStringSubmatch(match)
		resolved := resolveContentURL(subs[2], repoURL, branch)
		if resolved == subs[2] {
			return match
		}
		// Preserve the full match but with resolved URL (drop {attrs} suffix since it's consumed by regex)
		return fmt.Sprintf("![%s](%s)", subs[1], resolved)
	})
	// Resolve links: [text](relative) → [text](https://...)
	text = mdLinkExtractRe.ReplaceAllStringFunc(text, func(match string) string {
		subs := mdLinkExtractRe.FindStringSubmatch(match)
		resolved := resolveContentURL(subs[2], repoURL, branch)
		if resolved == subs[2] {
			return match
		}
		return fmt.Sprintf("[%s](%s)", subs[1], resolved)
	})
	return text
}

// RenderCard renders a Card with the given options using a unified compositional approach.
// The card's Nested slice determines what embedded content is shown (parents, originals, etc.)
// MaxLines: -1 = unlimited, 0 = default (5), >0 = specific limit
func RenderCard(card Card, opts CardOptions) string {
	if opts.MaxLines == 0 {
		opts.MaxLines = 5
	} else if opts.MaxLines < 0 {
		opts.MaxLines = 10000 // effectively unlimited
	}
	if card.Header.IsRetracted {
		opts.Retracted = true
	}
	if card.Header.IsStale {
		opts.Dimmed = true
	}

	selectionBar := " "
	if opts.Selected {
		selectionBar = Title.Render("▏")
	}

	// Compute icon padding for content alignment
	iconPad := ""
	if card.Header.Icon != "" {
		iconWidth := AnsiWidth(card.Header.Icon) + 2 // icon + 2 spaces
		iconPad = strings.Repeat(" ", iconWidth)
		if opts.WrapWidth > iconWidth {
			opts.WrapWidth -= iconWidth
		}
	}

	var str strings.Builder

	// 1. Header
	str.WriteString(opts.Indent)
	str.WriteString(renderHeader(card.Header, selectionBar, opts))

	// 2. Nested cards with Position="before" (e.g., parent context for comments)
	for _, nested := range card.Nested {
		if nested.Position == "before" {
			str.WriteString("\n")
			str.WriteString(renderNestedCard(nested, selectionBar, opts.Width))
		}
	}

	// 3. Content
	if opts.CommitMessage != "" {
		str.WriteString(renderContent(CardContent{Text: opts.CommitMessage}, selectionBar, iconPad, CardOptions{Raw: true, WrapWidth: opts.WrapWidth, MaxLines: opts.MaxLines}))
	} else if card.Content.Text != "" {
		str.WriteString(renderContent(card.Content, selectionBar, iconPad, opts))
	}

	// 4. Stats (before nested to avoid confusion with nested card stats)
	if opts.ShowStats && len(card.Stats) > 0 {
		str.WriteString("\n")
		str.WriteString(opts.Indent)
		str.WriteString(selectionBar)
		str.WriteString(iconPad)
		str.WriteString(renderStats(card, opts))
	}

	// 5. Nested cards with Position="after" (e.g., quoted/reposted original)
	for _, nested := range card.Nested {
		if nested.Position == "after" {
			str.WriteString("\n")
			str.WriteString(selectionBar)
			str.WriteString("\n")
			str.WriteString(renderNestedCard(nested, selectionBar, opts.Width))
		}
	}

	// 6. Separator
	if opts.Separator && opts.Width > 2 {
		str.WriteString("\n\n ")
		str.WriteString(Dim.Render(strings.Repeat("─", opts.Width-1)))
		str.WriteString("\n")
	}

	return str.String()
}

// renderHeader renders the card header line
func renderHeader(header CardHeader, selectionBar string, opts CardOptions) string {
	var str strings.Builder
	str.WriteString(selectionBar)
	if header.Icon != "" {
		str.WriteString(Dim.Render(header.Icon))
		str.WriteString("  ")
	}
	if header.IsRetracted {
		str.WriteString(retractedBadge.Render("[RETRACTED]"))
		str.WriteString(" ")
	}
	title := text.WithoutBadge(header.Title)
	titleText := header.TitleStyle(opts.Dimmed).Render(title)
	if header.TitleLink != nil {
		titleText = opts.Anchors.Mark(titleText, *header.TitleLink)
	}
	str.WriteString(titleText)
	if header.VerifiedEmail != "" {
		str.WriteString(" ")
		str.WriteString(header.BadgeStyle(opts.Dimmed).Render(SafeIcon(text.Badge)))
		// A title that is its author holds the email only with display.show_email on.
		if header.TitleIsSubject {
			str.WriteString(Dim.Render(verifiedEmailText(header.VerifiedEmail)))
		}
	} else if header.ForgeSignedHost != "" {
		str.WriteString(" ")
		str.WriteString(Dim.Render(SafeIcon(text.Badge)))
	}

	rest := ""
	if header.Badge != "" {
		rest += " " + text.WithoutBadge(header.Badge)
	}
	if header.IsEdited {
		if header.EditedBy != "" {
			rest += " · ✎ " + text.SafeLine(text.WithoutBadge(header.EditedBy), 0)
			if header.EditorVerifiedEmail != "" {
				rest += " " + SafeIcon(text.Badge)
			}
		} else {
			rest += " ✎"
		}
	}
	if header.AdopterName != "" {
		rest += " · adopted by " + text.SafeLine(text.WithoutBadge(header.AdopterName), 0)
		if header.AdopterVerifiedEmail != "" {
			rest += " " + SafeIcon(text.Badge)
		}
	}
	if rest != "" {
		str.WriteString(Dim.Render(rest))
	}
	// Proposed (cross-repo) edits awaiting review: an orange pencil, distinct
	// from the dim applied-edit pencil above.
	if header.HasProposedEdits {
		str.WriteString(" ")
		str.WriteString(Warning.Render("✎"))
	}

	// Render structured subtitle parts, truncating to fit within width
	usedWidth := AnsiWidth(str.String())
	for _, part := range header.Subtitle {
		partWidth := 3 + AnsiWidth(part.Text) // " · " + text
		if opts.Width > 0 && usedWidth+partWidth > opts.Width {
			break
		}
		str.WriteString(Dim.Render(" · "))
		partText := Dim.Render(text.WithoutBadge(part.Text))
		if part.Link != nil {
			partText = opts.Anchors.Mark(partText, *part.Link)
		}
		str.WriteString(partText)
		usedWidth += partWidth
	}

	return str.String()
}

// renderStats renders the stats line with optional zone marking for linked stats.
func renderStats(card Card, opts CardOptions) string {
	parts := make([]string, 0, len(card.Stats))
	for _, stat := range card.Stats {
		statText := Dim.Render(text.WithoutBadge(stat.Text))
		if stat.Link != nil {
			statText = opts.Anchors.Mark(statText, *stat.Link)
		}
		parts = append(parts, statText)
	}
	return strings.Join(parts, Dim.Render(" · "))
}

// renderGlamour runs the markdown pipeline: escape, extract code and math, render, restore the tokens, wrap.
func renderGlamour(renderer *glamour.TermRenderer, variant byte, text string, wrapWidth int, dimmedCode bool, tokens bodyTokens, anchors *AnchorCollector) string {
	text = strings.TrimSpace(text)
	text = escapeEmailAutolinks(text)
	textWithCodePlaceholders, codeBlocks := extractCodeBlocks(text)
	contentWithPlaceholders, extractedMath := renderMathWithPlaceholders(textWithCodePlaceholders)
	rendered, err := cachedGlamourRender(renderer, variant, contentWithPlaceholders)
	if err != nil {
		text = renderMath(text)
	} else {
		text = strings.TrimSpace(restoreMath(rendered, extractedMath))
	}
	text = restoreCodeBlocks(text, codeBlocks, dimmedCode)
	text = colorizeEmails(text)
	text = restoreBodyTokens(text, tokens, anchors, dimmedCode)
	if wrapWidth > 0 {
		text = lipgloss.NewStyle().Width(wrapWidth).Render(text)
	}
	return text
}

// RenderMarkdown renders text with markdown formatting, math, email colorization, and word wrapping.
func RenderMarkdown(body string, wrapWidth int) string {
	return renderGlamour(currentTheme.markdown, 'n', safeBody(body), wrapWidth, false, bodyTokens{}, nil)
}

// RenderMarkdownWithAnchors renders markdown text with its links, refs and mentions zone-marked, in the order of ExtractContentLinks.
func RenderMarkdownWithAnchors(body string, wrapWidth int, anchors *AnchorCollector) string {
	body, tokens := extractBodyTokens(safeBody(body))
	return renderGlamour(currentTheme.markdown, 'n', body, wrapWidth, false, tokens, anchors)
}

// renderContent renders the card content with optional truncation
func renderContent(content CardContent, selectionBar string, iconPad string, opts CardOptions) string {
	var str strings.Builder

	body := content.Text
	if !opts.Raw {
		body = safeBody(body)
	}
	text := strings.TrimSpace(body)

	// The tokens come out before glamour, which would mangle them, and go back in as marked links
	var tokens bodyTokens
	if !opts.Raw {
		text, tokens = extractBodyTokens(text)
	}

	if !opts.Raw {
		if opts.Markdown {
			renderer, variant := currentTheme.markdown, byte('n')
			if opts.Dimmed {
				renderer, variant = currentTheme.mutedMarkdown, 'm'
			}
			text = renderGlamour(renderer, variant, text, opts.WrapWidth, opts.Dimmed, tokens, opts.Anchors)
		} else {
			text = renderMath(text)
			text = restoreBodyTokens(text, tokens, opts.Anchors, opts.Dimmed)
			if opts.WrapWidth > 0 {
				text = lipgloss.NewStyle().Width(opts.WrapWidth).Render(text)
			}
		}
	} else if opts.WrapWidth > 0 {
		text = lipgloss.NewStyle().Width(opts.WrapWidth).Render(text)
	}

	// Highlight search text
	if opts.HighlightText != "" {
		text = HighlightInText(text, opts.HighlightText)
	}

	var contentLines []string
	showMore := false

	if opts.MaxLines == 1 {
		// Single line: flatten content
		text = strings.ReplaceAll(text, "\n", " ")
		if opts.Width > 10 {
			text = TruncateToWidth(text, opts.Width-10)
		}
		contentLines = []string{text}
	} else {
		contentLines = strings.Split(text, "\n")
		if len(contentLines) > opts.MaxLines {
			contentLines = contentLines[:opts.MaxLines]
			showMore = true
		}
	}

	for _, line := range contentLines {
		str.WriteString("\n")
		str.WriteString(opts.Indent)
		str.WriteString(selectionBar)
		str.WriteString(iconPad)
		if opts.Retracted {
			str.WriteString(retracted.Render(line))
		} else if opts.Dimmed && !opts.Markdown {
			// Only apply dim styling if not using markdown renderer (which handles its own styling)
			str.WriteString(Dim.Render(line))
		} else if opts.Bold {
			str.WriteString(boldLine(line))
		} else {
			str.WriteString(line)
		}
	}

	if showMore {
		str.WriteString("\n")
		str.WriteString(opts.Indent)
		str.WriteString(selectionBar)
		str.WriteString(iconPad)
		if opts.Retracted {
			str.WriteString(retracted.Render("···"))
		} else {
			str.WriteString("···")
		}
	}

	return str.String()
}

// safeBody returns a body with no control character and no numeric reference to one, other than a line feed and a tab: the text that each body render and ExtractContentLinks read.
func safeBody(body string) string {
	return withoutControlReferences(text.WithoutControls(body))
}

// withoutControlReferences removes each numeric reference that goldmark decodes to a control character other than a line feed and a tab, again until none is left.
func withoutControlReferences(s string) string {
	for {
		out := numericRefRe.ReplaceAllStringFunc(s, func(ref string) string {
			if isControl(numericRefRune(ref)) {
				return ""
			}
			return ref
		})
		if out == s {
			return out
		}
		s = out
	}
}

// numericRefRune returns the rune that goldmark gives a numeric reference: a decimal reference is read with base 0, so a leading zero reads as octal.
func numericRefRune(ref string) rune {
	m := numericRefRe.FindStringSubmatch(ref)
	var v uint64
	if m[1] != "" {
		v, _ = strconv.ParseUint(m[1], 16, 32)
	} else {
		v, _ = strconv.ParseUint(m[2], 0, 32)
	}
	r := rune(v)
	if r == 0 || !utf8.ValidRune(r) {
		return utf8.RuneError
	}
	return r
}

// isControl reports whether r is a C0 control, DEL or a C1 control other than a line feed and a tab.
func isControl(r rune) bool {
	return r != '\n' && r != '\t' && unicode.Is(unicode.Cc, r)
}

// escapeEmailAutolinks escapes <email@domain> patterns to prevent CommonMark autolink parsing.
// Replaces <email> with \<email\> so glamour renders it as literal angle brackets + email.
func escapeEmailAutolinks(text string) string {
	return emailAutolinkRe.ReplaceAllString(text, `\<$1\>`)
}

// colorizeEmails adds color to <email@domain> patterns in rendered text.
func colorizeEmails(text string) string {
	return emailAutolinkRe.ReplaceAllStringFunc(text, func(match string) string {
		email := emailAutolinkRe.FindStringSubmatch(match)[1]
		return "<" + emailStyle.Render(email) + ">"
	})
}

// searchFilterKeys lists the inline prefixes of core/search, which ExtractSearchTerms drops from a query.
var searchFilterKeys = map[string]bool{"repository": true, "repo": true, "list": true, "author": true, "type": true, "hash": true, "commit": true, "after": true, "before": true, "assignee": true, "reviewer": true, "labels": true, "label": true}

// ExtractSearchTerms returns the free text of a query, without the filter tokens: "repository:url hello world" gives "hello world".
func ExtractSearchTerms(query string) string {
	var terms []string
	for _, token := range strings.FieldsFunc(query, unicode.IsSpace) {
		if key, _, found := strings.Cut(token, ":"); found && searchFilterKeys[strings.ToLower(key)] {
			continue
		}
		terms = append(terms, token)
	}
	return strings.Join(terms, " ")
}

// CompileSearchPattern compiles a case-insensitive search pattern, caching the last one.
func CompileSearchPattern(query string) *regexp.Regexp {
	if query == "" {
		return nil
	}
	if currentTheme.searchQuery == query {
		return currentTheme.searchPattern
	}
	currentTheme.searchQuery = query
	currentTheme.searchPattern = regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	return currentTheme.searchPattern
}

// HighlightInText highlights all occurrences of query in text (case-insensitive).
func HighlightInText(text, query string) string {
	pattern := CompileSearchPattern(query)
	if pattern == nil {
		return text
	}
	return pattern.ReplaceAllStringFunc(text, func(match string) string {
		return Highlight.Render(match)
	})
}

// renderNestedCard renders an embedded card (parent, original, etc.)
func renderNestedCard(nested NestedCard, selectionBar string, width int) string {
	maxLines := nested.MaxLines
	if maxLines == 0 {
		maxLines = 5
	}

	padding := "   "
	nestedIconPadWidth := 0
	nestedIconPad := ""
	if nested.Card.Header.Icon != "" {
		nestedIconPadWidth = AnsiWidth(nested.Card.Header.Icon) + 2
		nestedIconPad = strings.Repeat(" ", nestedIconPadWidth)
	}
	var str strings.Builder

	// Header
	str.WriteString(selectionBar)
	str.WriteString(padding)
	if nested.Card.Header.Icon != "" {
		str.WriteString(Dim.Render(nested.Card.Header.Icon))
		str.WriteString("  ")
	}
	str.WriteString(nested.Card.Header.TitleStyle(false).Render(text.WithoutBadge(nested.Card.Header.Title)))
	rest := ""
	if nested.Card.Header.Badge != "" {
		rest += " " + text.WithoutBadge(nested.Card.Header.Badge)
	}
	str.WriteString(Dim.Render(rest))
	for _, part := range nested.Card.Header.Subtitle {
		str.WriteString(Dim.Render(" · "))
		str.WriteString(Dim.Render(text.WithoutBadge(part.Text)))
	}

	// Content (trimmed)
	content := strings.TrimSpace(nested.Card.Content.Text)
	content = renderMath(content)
	// Word wrap to fit within panel: subtract selectionBar(1) + padding(3) + iconPad
	wrapWidth := width - 4 - nestedIconPadWidth
	if wrapWidth > 0 {
		content = lipgloss.NewStyle().Width(wrapWidth).Render(content)
	}
	contentLines := strings.Split(content, "\n")
	truncated := false
	if len(contentLines) > maxLines {
		contentLines = contentLines[:maxLines]
		truncated = true
	}

	for _, line := range contentLines {
		str.WriteString("\n")
		str.WriteString(selectionBar)
		str.WriteString(padding)
		str.WriteString(nestedIconPad)
		str.WriteString(line)
	}

	if truncated {
		str.WriteString("\n")
		str.WriteString(selectionBar)
		str.WriteString(padding)
		str.WriteString(nestedIconPad)
		str.WriteString("···")
	}

	// Stats
	if len(nested.Card.Stats) > 0 {
		str.WriteString("\n")
		str.WriteString(selectionBar)
		str.WriteString(padding)
		str.WriteString(nestedIconPad)
		statTexts := make([]string, len(nested.Card.Stats))
		for i, s := range nested.Card.Stats {
			statTexts[i] = text.WithoutBadge(s.Text)
		}
		str.WriteString(Dim.Render(strings.Join(statTexts, " · ")))
	}

	return str.String()
}

// isLocalPath returns true if the URL is a local filesystem path (not a remote URL)
func isLocalPath(url string) bool {
	return strings.HasPrefix(url, "/") ||
		(!strings.HasPrefix(url, "http://") &&
			!strings.HasPrefix(url, "https://") &&
			!strings.HasPrefix(url, "git@"))
}

// buildRef formats a short reference: "#hash" for the workspace, "repo#commit:hash@branch" elsewhere.
func buildRef(repoURL protocol.RepoID, hash, branch string, isWorkspace bool) string {
	if repoURL == "" || hash == "" {
		return ""
	}
	if len(hash) > 12 {
		hash = hash[:12]
	}
	ref := string(repoURL) + "#commit:" + hash
	if isWorkspace || isLocalPath(string(repoURL)) {
		ref = "#" + hash
	}
	if branch != "" {
		ref += "@" + branch
	}
	return ref
}

// BuildRef builds a reference from an item's ID, repository, and branch.
func BuildRef(id string, repoURL protocol.RepoID, branch string, isWorkspace bool) string {
	return buildRef(repoURL, protocol.ParseRef(id).Value, branch, isWorkspace)
}

// escapeEnd returns the index just past the escape sequence starting at i.
func escapeEnd(s string, i int) int {
	if i >= len(s) || s[i] != '\x1b' {
		return i + 1
	}
	j := i + 1
	if j < len(s) && s[j] == ']' {
		// An OSC ends at BEL or at ST (ESC backslash).
		for j < len(s) {
			if s[j] == '\x07' {
				return j + 1
			}
			if s[j] == '\x1b' && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return j
	}
	for j < len(s) {
		c := s[j]
		j++
		if (c >= 0x40 && c <= 0x5a) || (c >= 0x61 && c <= 0x7a) {
			break
		}
	}
	return j
}

// boldLine renders one body line bold, reopening bold after a reset the line carries and closing it at the end.
func boldLine(line string) string {
	if line == "" {
		return line
	}
	const boldOn, boldOff = "\x1b[1m", "\x1b[22m"
	var b strings.Builder
	b.WriteString(boldOn)
	for i := 0; i < len(line); {
		if line[i] == '\x1b' {
			end := escapeEnd(line, i)
			seq := line[i:end]
			b.WriteString(seq)
			if isSGRReset(seq) {
				b.WriteString(boldOn)
			}
			i = end
			continue
		}
		b.WriteByte(line[i])
		i++
	}
	b.WriteString(boldOff)
	return b.String()
}

// isSGRReset reports whether an escape sequence clears every style attribute.
func isSGRReset(seq string) bool {
	return seq == "\x1b[0m" || seq == "\x1b[m"
}

// osc8 reports whether seq is an OSC 8 hyperlink, and whether it opens one rather than closing it.
func osc8(seq string) (link, opens bool) {
	const prefix = "\x1b]8;;"
	if !strings.HasPrefix(seq, prefix) {
		return false, false
	}
	body := strings.TrimSuffix(seq, "\x07")
	body = strings.TrimSuffix(body, "\x1b\\")
	return true, len(body) > len(prefix)
}

// TruncateToWidth truncates a string to maxWidth printable cells, keeping escape
// sequences whole and closing a style or hyperlink the cut left open.
func TruncateToWidth(s string, maxWidth int) string {
	if AnsiWidth(s) <= maxWidth {
		return s
	}
	const ellipsis = "..."
	if maxWidth <= 0 {
		return ""
	}
	if maxWidth < len(ellipsis) {
		return ellipsis[:maxWidth]
	}
	var b strings.Builder
	budget := maxWidth - len(ellipsis)
	width := 0
	styleOpen, linkOpen := false, false
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			end := escapeEnd(s, i)
			seq := s[i:end]
			b.WriteString(seq)
			if link, opens := osc8(seq); link {
				linkOpen = opens
			} else if strings.HasSuffix(seq, "m") {
				styleOpen = !isSGRReset(seq)
			}
			i = end
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w := runewidth.RuneWidth(r)
		if width+w > budget {
			break
		}
		b.WriteString(s[i : i+size])
		width += w
		i += size
	}
	b.WriteString(ellipsis)
	if linkOpen {
		b.WriteString("\x1b]8;;\x07")
	}
	if styleOpen {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// Hyperlink wraps text in an OSC 8 terminal hyperlink with blue + underline styling.
// Uses raw ANSI codes (like AnchorCollector.Mark) because lipgloss Underline(true)
// enables useSpaceStyler which shatters existing ANSI escape sequences.
func Hyperlink(linkURL, text string) string {
	if linkURL == "" {
		return text
	}
	h := fmt.Sprintf("\x1b]8;;%s\x07%s\x1b]8;;\x07", linkURL, text)
	h = "\x1b[38;5;" + pickThemeColor(accentHyperlinkDark, accentHyperlinkLight) + ";4m" + h + "\x1b[39;24m"
	return h
}

// LinkStyle applies link color and underline without an OSC 8 hyperlink.
func LinkStyle(text string) string {
	return "\x1b[38;5;" + pickThemeColor(accentHyperlinkDark, accentHyperlinkLight) + ";4m" + text + "\x1b[39;24m"
}

// verifiedEmailText returns " <email>" for the email that a verified mark covers, as one safe line.
func verifiedEmailText(email string) string {
	email = text.SafeLine(text.WithoutBadge(email), 0)
	if email == "" {
		return ""
	}
	return " <" + email + ">"
}

// NameWithEmail returns the name with " <email>" after it when show is on and the email is not empty.
func NameWithEmail(name, email string, show bool) string {
	if !show || email == "" {
		return name
	}
	return name + " <" + email + ">"
}
