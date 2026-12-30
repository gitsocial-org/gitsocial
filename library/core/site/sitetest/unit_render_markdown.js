// unit_render_markdown.js - shim-rendered units for the markdown renderer:
// tables, lists, raw-HTML sanitizing, relative link and image resolution,
// in-page heading anchors, ::: admonitions, and the copy button and the
// fullscreen overlay of a code block.
require("./shim.js");
const GS = require("../assets/gs-render.js");
const { textOf, findTag } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }
function fire(node, ev, props) { for (const fn of (node && node._handlers && node._handlers[ev]) || []) fn(Object.assign({ preventDefault() {}, stopPropagation() {}, key: "", target: { closest() { return null; } } }, props || {})); }
const href = (n) => n.getAttribute("href");

// The bucket is never read here: no mdctx.ctx means images stay at their alt text.
console.log("=== tables ===");
const table = GS.renderMarkdown("| left | right | plain |\n|:--|--:|---|\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |\n");
eq(findTag(table, "table").length, 1, "one table");
eq(findTag(table, "th").map(textOf), ["left", "right", "plain"], "header cells in order");
eq(findTag(table, "th").map((n) => n.getAttribute("align")), ["left", "right", null], "per-column alignment, none for a plain column");
eq(findTag(table, "tr").length, 3, "a header row and two body rows");
eq(findTag(table, "td").map(textOf), ["1", "2", "3", "4", "5", "6"], "body cells in row order");
eq(findTag(table, "td").map((n) => n.getAttribute("align")), ["left", "right", null, "left", "right", null], "body cells inherit the column alignment");

console.log("=== lists and inline spans ===");
const lists = GS.renderMarkdown("- [x] done\n- [ ] todo\n  - nested\n\n1. one\n2. two\n\n`code` **bold** _em_ ~~gone~~\n");
eq(findTag(lists, "ul").length, 2, "an outer and a nested bullet list");
eq(findTag(lists, "ol").length, 1, "one ordered list");
eq(findTag(lists, "input").map((n) => n.getAttribute("checked")), ["", null], "the checked task box carries checked, the open one does not");
ok(findTag(lists, "input").every((n) => n.getAttribute("disabled") === ""), "task boxes are disabled");
eq(findTag(lists, "li").map(textOf).slice(0, 3), ["done", "todonested", "nested"], "list item text, nested item inside its parent");
eq([findTag(lists, "code").map(textOf), findTag(lists, "strong").map(textOf), findTag(lists, "em").map(textOf), findTag(lists, "del").map(textOf)],
  [["code"], ["bold"], ["em"], ["gone"]], "inline code, strong, em and strike");

console.log("=== raw HTML is rebuilt against the whitelist ===");
const raw = GS.renderMarkdown('<div align="center"><script>alert(1)</script><b onclick="x()">safe</b><a href="javascript:evil()">bad</a><a href="https://example.com">good</a></div>\n');
eq(findTag(raw, "script").length, 0, "script is dropped with its subtree");
eq(textOf(raw).indexOf("alert"), -1, "the dropped script leaves no text behind");
eq(findTag(raw, "b").map(textOf), ["safe"], "a whitelisted tag is rebuilt");
eq(findTag(raw, "b")[0].getAttribute("onclick"), null, "an event handler attribute does not survive");
eq(findTag(raw, "div")[0].getAttribute("align"), "center", "a whitelisted attribute survives");
eq(findTag(raw, "a").map(href), [null, "https://example.com"], "a javascript: href is dropped, an https one is kept");
const unwrapped = GS.renderMarkdown("<section><p>kept</p></section>\n");
eq(findTag(unwrapped, "section").length, 0, "an unlisted tag unwraps");
eq(findTag(unwrapped, "p").map(textOf), ["kept"], "its children are kept");
eq(GS.sanitizeInert(new DOMParser().parseFromString("<em>a</em><style>b{}</style>", "text/html").body, null).map((n) => n.tagName), ["EM"], "sanitizeInert rebuilds a parsed body and drops style");

console.log("=== relative links and images resolve against the document ===");
const rel = GS.renderMarkdown("[doc](sub/GUIDE.md#the-rules)\n\n[up](../TOP.md)\n\n[scheme](ftp://host/f)\n\n![logo](img/logo.png)\n\n![remote](https://cdn.example/x.png)\n\n![bad](ftp://host/x.png)\n",
  { branch: "trunk", dir: "documentation/nested", ctx: null });
eq(findTag(rel, "a").map(href),
  ["#file:documentation/nested/sub/GUIDE.md@trunk:the-rules", "#file:documentation/TOP.md@trunk", null],
  "a relative link becomes a file route with the fragment as a slug, .. climbs, an unknown scheme is dropped");
eq(findTag(GS.renderMarkdown("[a](my%20file.md) [b](icon@2x.png) [c](100%.md)\n", { branch: "trunk", dir: "docs", ctx: null }), "a").map(href),
  ["#file:docs/my%20file.md@trunk", "#file:docs/icon%402x.png@trunk", "#file:docs/100%25.md@trunk"], "a relative link is decoded one time and encoded one time");
eq(findTag(rel, "img").map((n) => [n.getAttribute("src"), n.getAttribute("alt")]),
  [[null, "logo"], ["https://cdn.example/x.png", "remote"], [null, "bad"]],
  "a relative image has no src without a bucket, an https one is kept, another scheme is dropped");

console.log("=== relative links to a document with a page ===");
const pageCtx = { base: "https://example.com/", filePages: { branch: "trunk", keys: { "docs/B.md": "f/docs/B.html" } } };
const paged = GS.renderMarkdown("[b](B.md) [sec](B.md#The-Rules) [c](C.md)\n\n<a href=\"B.md\">raw</a>\n", { branch: "trunk", dir: "docs", ctx: pageCtx });
const pagedLinks = findTag(paged, "a");
eq(pagedLinks.slice(0, 2).concat(pagedLinks.slice(3)).map((a) => [href(a), a.getAttribute("data-route")]),
  [["https://example.com/f/docs/B.html", "#file:docs/B.md@trunk"], ["https://example.com/f/docs/B.html#md-the-rules", "#file:docs/B.md@trunk:the-rules"], ["https://example.com/f/docs/B.html", "#file:docs/B.md@trunk"]],
  "relative link carries its page URL");
const otherBranch = GS.renderMarkdown("[b](B.md)\n", { branch: "dev", dir: "docs", ctx: pageCtx });
eq([pagedLinks[2], findTag(otherBranch, "a")[0]].map((a) => [href(a), a.getAttribute("data-route")]),
  [["#file:docs/C.md@trunk", null], ["#file:docs/B.md@dev", null]],
  "relative link without a page keeps the hash route");
global.location.hash = "#/";
const clicks = [{ button: 0 }, { button: 0, metaKey: true }, { button: 0, ctrlKey: true }, { button: 0, shiftKey: true }, { button: 0, altKey: true }, { button: 1 }].map((props) => {
  global.location.hash = "#/";
  let prevented = false;
  fire(paged, "click", Object.assign({ target: pagedLinks[0], preventDefault() { prevented = true; } }, props));
  return [prevented, global.location.hash];
});
eq(clicks, [[true, "#file:docs/B.md@trunk"]].concat(Array(5).fill([false, "#/"])), "page-URL link routes in-app on a plain click");

const atCommit = findTag(GS.renderMarkdown("[b](B.md) [sec](B.md#The-Rules)\n\n<a href=\"../C.md\">raw</a>\n", { branch: "trunk", dir: "docs", ctx: pageCtx, commit: "abcdef123456" }), "a");
eq(atCommit.map((a) => [href(a), a.getAttribute("data-route")]),
  [["#file:docs/B.md@trunk:abcdef123456", null], ["#file:docs/B.md@trunk:abcdef123456:the-rules", null], ["#file:C.md@trunk:abcdef123456", null]],
  "a relative link of a file at a commit keeps the commit and has no page URL");

console.log("=== heading ids and in-page anchors ===");
const heads = GS.renderMarkdown("# The Rules!\n\n## The Rules!\n\n[jump](#the-rules)\n");
eq([findTag(heads, "h1")[0].getAttribute("id"), findTag(heads, "h2")[0].getAttribute("id")], ["md-the-rules", "md-the-rules-1"], "a repeated heading slug is suffixed");
eq(GS.mdSlug("The Rules!"), "the-rules", "mdSlug strips punctuation and hyphenates");
global.location.hash = "#file:documentation/GUIDE.md@trunk";
const pushed = [];
global.history = { pushState: (_s, _t, url) => pushed.push(url) };
global.__lastFocused = null;
fire(findTag(heads, "a")[0], "click");
eq(pushed, ["#file:documentation/GUIDE.md@trunk:the-rules"], "an in-page anchor on a file route pushes the page's own route plus the slug");
global.location.hash = "#/";
fire(findTag(heads, "a")[0], "click");
eq(pushed[1], "#the-rules", "off a file route the plain fragment is pushed");
global.location.hash = "#file:documentation/GUIDE.md@trunk:abcdef123456:other";
fire(findTag(GS.renderMarkdown("# The Rules!\n\n[jump](#the-rules)\n", { branch: "trunk", dir: "documentation", ctx: null, commit: "abcdef123456" }), "a")[0], "click");
eq(pushed[2], "#file:documentation/GUIDE.md@trunk:abcdef123456:the-rules", "an in-page anchor of a file at a commit keeps the commit");

console.log("=== admonitions ===");
const adm = GS.renderMarkdown(":::note\nBe **careful** with [the docs](https://example.com/d) and `x`.\n:::\n");
const admBox = findClass(adm, "admonition")[0];
ok(!!admBox, "a closed ::: block builds an admonition");
eq(admBox.className, "admonition admonition-note", "the block carries the shared class set");
eq(findClass(admBox, "admonition-title").map(textOf), ["note"], "the type labels the title line");
eq([findTag(admBox, "strong").map(textOf), findTag(admBox, "code").map(textOf)], [["careful"], ["x"]], "nested markdown renders inside the body");
eq(findTag(admBox, "a").map(href), ["https://example.com/d"], "a link renders inside the body");
const admTitled = GS.renderMarkdown(":::tip Pro move\nUse the flag.\n:::\n");
eq(findClass(admTitled, "admonition-title").map(textOf), ["Pro move"], "a custom title replaces the label");
eq(findClass(admTitled, "admonition")[0].className, "admonition admonition-tip", "the type still sets the class");
const admOpen = GS.renderMarkdown(":::danger\nstill visible\n");
eq(findClass(admOpen, "admonition").length, 0, "an unclosed opener builds no admonition");
ok(textOf(admOpen).indexOf(":::danger") !== -1 && textOf(admOpen).indexOf("still visible") !== -1, "an unclosed opener degrades to visible text");
const admUnknown = GS.renderMarkdown(":::shrug\nx\n:::\n");
eq(findClass(admUnknown, "admonition").length, 0, "an unknown type builds no admonition");
const admFence = GS.renderMarkdown(":::note\n```\n:::tip x\n:::\n```\ntail prose\n:::\n\nafter\n");
eq(findClass(admFence, "admonition").length, 1, "a bare ::: inside a fenced body does not close the block");
ok(textOf(findClass(admFence, "admonition")[0]).indexOf(":::tip x") !== -1, "the fenced lines stay literal inside the body");
ok(findTag(admFence, "p").map(textOf).includes("after"), "the prose after the closer stays a paragraph");
const admGlued = GS.renderMarkdown("Intro text\n:::warning\nMind the gap.\n:::\n");
eq(findClass(admGlued, "admonition").length, 1, "an opener glued to a paragraph starts its own block");
ok(findTag(admGlued, "p").map(textOf).includes("Intro text"), "the paragraph before the opener stays whole");
const admFlood = GS.renderMarkdown(":::note\n".repeat(100000));
eq(findClass(admFlood, "admonition").length, 0, "a run of degraded openers parses flat");

console.log("=== code blocks and the fullscreen overlay ===");
const code = GS.renderMarkdown("```go\nfunc main() {}\n```\n");
eq(findTag(code, "pre").map((n) => n.className), ["codeblock"], "a fence renders one code block");
eq(findTag(code, "code").map(textOf), ["func main() {}"], "the fence body renders as text without a tokenizer");
const fsBtn = findTag(code, "button").find((b) => b._cls.has("fs-btn"));
ok(!!fsBtn, "a code block carries a fullscreen button");
eq(findTag(code, "button").map((b) => b.className), ["copy-btn", "fs-btn"], "a code block carries a copy button, then the fullscreen one");
global.__copied = null;
fire(findTag(code, "button")[0], "click");
eq(global.__copied, "func main() {}", "the copy button puts the fence body on the clipboard");
fire(fsBtn, "click");
let overlays = () => document.body._children.filter((c) => c.nodeType === 1 && c._cls && c._cls.has("fs-overlay"));
eq(overlays().length, 1, "the button opens one overlay on the body");
eq(document.body.style.overflow, "hidden", "the overlay locks body scrolling");
ok(textOf(overlays()[0]).indexOf("func main() {}") !== -1, "the overlay shows a copy of the code");
global.__copied = null;
fire(findClass(overlays()[0], "fs-copy")[0], "click");
eq(global.__copied, "func main() {}", "the overlay carries a copy button for the same text");
fire(findClass(overlays()[0], "fs-close")[0], "click");
eq(overlays().length, 0, "the close button removes the overlay");
eq(document.body.style.overflow, "", "closing restores body scrolling");

const host = GS.el("div", {}, []);
const live = GS.el("p", {}, ["live node"]);
const after = GS.el("p", {}, ["sibling"]);
host.append(live, after);
GS.openFullscreen(live, { live: true });
eq(host._children.map(textOf), ["sibling"], "a live node moves out of its parent into the overlay");
for (const fn of global.__shim.docHandlers.keydown || []) fn({ key: "Escape" });
eq(host._children.map(textOf), ["live node", "sibling"], "Escape closes the overlay and puts the live node back before its sibling");
eq(overlays().length, 0, "Escape removed the overlay");
GS.openFullscreen(null);
eq(overlays().length, 0, "a missing node opens nothing");

// Refs in plain text link to their routes; code spans stay plain; a trailing period stays outside.
const refs = GS.renderMarkdown("Fixed by #commit:abc123def456@gitmsg/pm.\n\nUse `#commit:abc123def456` and see #tag:v1.2.0 plus #file:docs/A.md@main:L3-9 in #list:reading.\n");
const refAnchors = findClass(refs, "hash").filter((a) => a.tagName === "A");
eq(refAnchors.length, 4, "four refs outside code link");
eq(refAnchors[3].getAttribute("href"), "#list:reading", "the list ref links");
eq(refAnchors[0].getAttribute("href"), "#commit:abc123def456@gitmsg/pm", "the commit ref links to its route without the period");
eq(refAnchors[1].getAttribute("href"), "#tag:v1.2.0", "the tag ref links");
eq(refAnchors[2].getAttribute("href"), "#file:docs/A.md@main:L3-9", "the file ref links with its line range");
ok(textOf(refs).indexOf("#commit:abc123def456@gitmsg/pm.") !== -1, "the period renders after the linked ref");

// A cross-repository URL's fragment and a ref inside link text stay plain.
const crossRefs = GS.renderMarkdown("See https://other.example/repo#commit:abc123def456 here.\n\n[fix #commit:abc123def456](https://example.com)\n");
eq(findClass(crossRefs, "hash").filter((a) => a.tagName === "A").length, 0, "no hash anchor for a URL fragment or inside a link");
const outerLinks = [];
(function walk(n) { for (const c of (n && n._children) || []) { if (c.nodeType === 1 && c.tagName === "A") outerLinks.push(c); walk(c); } })(crossRefs);
ok(outerLinks.every((a) => findClass(a, "hash").length === 0), "no anchor nests inside an anchor");

// A mention links to the author search; an escaped mention, a bare email and a mention inside a link stay text.
const mentions = GS.renderMarkdown("Ping @alice@example.com and @@x@y.io, not bob@example.com.\n\nSee #commit:abc123def456 @carol@example.org [@dan@example.org](https://example.com)\n");
const mentionAnchors = findTag(mentions, "a").filter((a) => !a._cls.has("hash") && !a.getAttribute("href").startsWith("https:"));
eq(mentionAnchors.map((a) => [textOf(a), href(a)]),
  [["@alice@example.com", "#/search/author%3Aalice%40example.com"], ["@carol@example.org", "#/search/author%3Acarol%40example.org"]],
  "each mention links to the author search for its email");
ok(textOf(mentions).indexOf("@@x@y.io") !== -1 && textOf(mentions).indexOf("not bob@example.com.") !== -1, "an escaped mention and a bare email stay text");
eq(findClass(mentions, "hash").filter((a) => a.tagName === "A").map(href), ["#commit:abc123def456"], "a ref beside a mention still links");

console.log("=== a tag line that no block rule takes ===");
eq(["</html>Summary", "<div class=\"x\"", "a\n</b>x\nb"].map((src) => findTag(GS.renderCommitBody(src), "p").map(textOf)), [["Summary"], ["<div class=\"x\""], ["a", "x", "b"]], "a line that starts with a tag no block rule takes is a paragraph of its own, as on a page, and the parse ends");

console.log("\n" + pass + " passed, " + fail + " failed");
process.exit(fail ? 1 : 0);
