// unit_render_code.js - shim-rendered units for the code surfaces, over an
// object store seeded in the read context: the file tree and its search, the
// blob view, and the diff a commit detail renders in both view modes.
require("./shim.js");
const GS = require("../assets/gs-render.js");
const { textOf, findTag } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }
function fire(node, ev, props) { for (const fn of (node && node._handlers && node._handlers[ev]) || []) fn(Object.assign({ preventDefault() {}, stopPropagation() {}, key: "", shiftKey: false, target: { closest() { return null; } } }, props || {})); }
const tick = (ms) => new Promise((r) => setTimeout(r, ms || 5));

// Nothing is served: every bucket read misses, so only the seeded objects answer.
global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });

const enc = new TextEncoder();
const sha = (s) => (s + "0".repeat(40)).slice(0, 40);
// treeBody encodes tree entries the way git stores them, so parseTree reads them back.
function treeBody(entries) {
  const parts = [];
  for (const e of entries) {
    parts.push(enc.encode(e.mode + " " + e.name + "\0"));
    const b = new Uint8Array(20);
    for (let i = 0; i < 20; i++) b[i] = parseInt(e.sha.slice(i * 2, i * 2 + 2), 16);
    parts.push(b);
  }
  let n = 0;
  for (const p of parts) n += p.length;
  const out = new Uint8Array(n);
  let o = 0;
  for (const p of parts) { out.set(p, o); o += p.length; }
  return out;
}
const ctx = { base: "http://seeded/", objects: new Map(), refMisses: new Set(), treeExpanded: new Set(), walks: {}, packs: { names: [], packed: null, maps: new Map(), idx: new Map(), size: new Map(), windows: new Map(), hits: [] } };
const put = (s, type, body) => ctx.objects.set(sha(s), { type, body: typeof body === "string" ? enc.encode(body) : body });

const middle = Array.from({ length: 18 }, (_, i) => "line " + (i + 2)).join("\n");
const OLD_GO = "package old\n" + middle + "\nfunc last() {}\n";
const NEW_GO = "package new\n" + middle + "\nfunc last() { return }\n";
put("b1", "blob", OLD_GO);
put("b2", "blob", NEW_GO);
put("b3", "blob", "# Title\n\nA paragraph.\n");
put("b4", "blob", "deep text\n");
put("b5", "blob", "leaf text\n");
put("bb", "blob", new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 1, 2, 3]));
put("b6", "blob", "package lib\n");
put("b7", "blob", "../README.md");
put("b8", "blob", (() => { const b = new Uint8Array(2048); b[7] = 0; b[8] = 0x41; return b; })());
put("b9", "blob", "version https://git-lfs.github.com/spec/v1\noid sha256:4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393\nsize 12345678\n");
put("a7", "tree", treeBody([{ mode: "100644", name: "leaf.md", sha: sha("b5") }]));
put("a9", "tree", treeBody([{ mode: "40000", name: "nested", sha: sha("a7") }, { mode: "100644", name: "deep.txt", sha: sha("b4") }]));
put("a6", "tree", treeBody([
  { mode: "100644", name: "util.go", sha: sha("b6") },
  { mode: "100644", name: "data.bin", sha: sha("b8") },
  { mode: "100644", name: "model.bin", sha: sha("b9") },
  { mode: "120000", name: "LINK.md", sha: sha("b7") },
  { mode: "160000", name: "vendor", sha: sha("ab") },
]));
const rootEntries = (goSha) => treeBody([
  { mode: "40000", name: "docs", sha: sha("a9") },
  { mode: "40000", name: "lib", sha: sha("a6") },
  { mode: "100644", name: "README.md", sha: sha("b3") },
  { mode: "100644", name: "logo.png", sha: sha("bb") },
  { mode: "100644", name: "main.go", sha: goSha },
]);
put("a1", "tree", rootEntries(sha("b2")));
put("a0", "tree", rootEntries(sha("b1")));
put("c0", "commit", "tree " + sha("a0") + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\nRoot commit\n");
put("c1", "commit", "tree " + sha("a1") + "\nparent " + sha("c0") + "\nauthor Ada <ada@example.com> 1750000100 +0000\n\nRewrite the last line\n\nThe body of the commit.\n");
// d7 is an annotated tag object on c1, so the tag ref sha is not a commit until peeled.
put("d7", "tag", "object " + sha("c1") + "\ntype commit\ntag v0.2\ntagger Ada <ada@example.com> 1750000200 +0000\n\nSecond cut\nAfter #commit:" + sha("c0").slice(0, 12) + " by @ada@example.com, see https://example.com/notes\n");
ctx.head = Promise.resolve({ branch: "refs/heads/trunk", sha: sha("c1") });
ctx.manifest = Promise.resolve({
  "refs/heads/trunk": sha("c1"),
  "refs/tags/v0.2": sha("d7"),
  "refs/tags/v0.1": sha("c0"),
  "refs/tags/v0.0.1": sha("c0"),
  "refs/tags/v0.0.2": sha("c0"),
  "refs/tags/v0.0.3": sha("c0"),
});

async function main() {
  console.log("=== the code route renders the default branch root ===");
  const code = (await GS.codeView(ctx))[0];
  eq(findClass(code, "breadcrumb").map(textOf), ["trunk"], "the breadcrumb names the branch at the root");
  eq(findClass(code, "tree-row").map((r) => textOf(r).replace(/[^\w./ -]/g, "").trim()), ["docs", "lib", "logo.png", "main.go", "README.md"], "directories sort before files, each alphabetical");
  eq(findClass(code, "tree-row").filter((r) => r.tagName === "A").map((r) => r.getAttribute("href")),
    ["#file:logo.png@trunk", "#file:main.go@trunk", "#file:README.md@trunk"], "a file row links to its file route");
  eq(GS.focusTreeSearch(), true, "the mounted tree search input takes focus");
  ok(global.__lastFocused === findClass(code, "tree-search")[0], "the focused node is the search box");

  console.log("=== a directory expands, collapses and navigates ===");
  const dirRow = findClass(code, "tree-dir")[0];
  eq(dirRow.getAttribute("aria-expanded"), "false", "a directory starts collapsed");
  fire(dirRow, "click");
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "true", "clicking the row expands it");
  eq(findClass(code, "tree-row").map((r) => textOf(r).replace(/[^\w./ -]/g, "").trim()).slice(0, 3), ["docs", "nested", "deep.txt"], "the expanded level lists its own entries, directories first");
  fire(dirRow, "keydown", { key: "ArrowLeft" });
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "false", "ArrowLeft collapses the directory");
  fire(dirRow, "keydown", { key: "ArrowRight" });
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "true", "ArrowRight expands it again");
  fire(dirRow, "keydown", { key: " " });
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "false", "Space toggles it shut");
  global.location.hash = "#/";
  fire(dirRow, "keydown", { key: "Enter" });
  eq(global.location.hash, "#file:docs@trunk", "Enter opens the directory's own route");
  global.location.hash = "#/";
  fire(findClass(dirRow, "tree-name")[0], "click");
  eq(global.location.hash, "#file:docs@trunk", "the directory name navigates instead of toggling");
  global.location.hash = "#/";
  fire(findClass(dirRow, "tree-name")[0], "click", { metaKey: true });
  eq(global.location.hash, "#/", "a modified click is left to the browser");
  const chevron = findClass(dirRow, "tree-chevron-btn")[0];
  eq(chevron.getAttribute("aria-label"), "Expand docs", "the chevron names what it does");
  fire(chevron, "click");
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "true", "the chevron alone expands the directory");
  eq(findClass(dirRow, "tree-chevron-btn")[0].getAttribute("aria-label"), "Collapse docs", "and its label follows the state");
  fire(findClass(dirRow, "tree-chevron-btn")[0], "click");
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "false", "a second chevron click collapses it");
  fire(dirRow, "click", { target: { closest: (s) => (s === "a, .tree-chevron-btn" ? {} : null) } });
  await tick(20);
  eq(dirRow.getAttribute("aria-expanded"), "false", "a row click that landed on the name or chevron does not toggle twice");

  console.log("=== the tree search filters in place ===");
  const searchBox = findClass(code, "tree-search")[0];
  searchBox.value = "leaf";
  fire(searchBox, "input");
  await tick(220);
  eq(findTag(code, "mark").map(textOf), ["leaf"], "typing filters the tree after the debounce");
  fire(searchBox, "keydown", { key: "Escape" });
  await tick(30);
  eq(searchBox.value, "", "Escape clears the query");
  eq(findTag(code, "mark").length, 0, "and restores the unfiltered tree");
  await code.__tree.setFilter("leaf");
  const marks = findTag(code, "mark");
  eq(marks.map(textOf), ["leaf"], "the matching part of the name is marked");
  eq(findClass(code, "tree-row").map((r) => textOf(r).replace(/[^\w./ -]/g, "").trim()), ["docs", "nested", "leaf.md"], "a match shows with its ancestor chain expanded");
  await code.__tree.setFilter("zzz");
  eq(findClass(code, "empty").map(textOf), ["No matches for “zzz”."], "a query with no match says so");
  await code.__tree.setFilter("");
  eq(findClass(code, "tree-row").length, 5, "an empty query restores the root level");
  await code.__tree.setFilter("MAIN");
  eq(findClass(code, "tree-row").map((r) => textOf(r).replace(/[^\w./ -]/g, "").trim()), ["main.go"], "the search is case-insensitive");
  await code.__tree.setFilter("");

  console.log("=== blob views ===");
  const goBlob = (await GS.treeOrBlob(ctx, "main.go", "trunk", 3, 5))[0];
  const rows = findClass(goBlob, "blob-row");
  eq(rows.length, 21, "every source line gets a row");
  eq(rows.filter((r) => r._cls.has("hl")).map((r) => textOf(findClass(r, "ln")[0])), ["3", "4", "5"], "the requested line range is highlighted");
  ok(textOf(goBlob).indexOf("package new") !== -1, "the blob shows the file contents", textOf(goBlob).slice(0, 40));
  global.location.hash = "#/";
  fire(findClass(rows[6], "ln")[0], "click");
  eq(global.location.hash, "#file:main.go@trunk:L7", "clicking a line number addresses that line");
  fire(findClass(rows[9], "ln")[0], "click", { shiftKey: true });
  eq(global.location.hash, "#file:main.go@trunk:L7-10", "a shift-click extends the anchor into a range");

  const imgBlob = (await GS.treeOrBlob(ctx, "logo.png", "trunk"))[0];
  const img = findTag(imgBlob, "img");
  eq(img.length, 1, "an image path renders an image, not a binary notice");
  ok(/^blob:/.test(img[0].getAttribute("src")), "the image reads from an object URL", img[0].getAttribute("src"));
  eq(img[0].getAttribute("alt"), "logo.png", "the image falls back to its path");
  GS.revokeObjectUrls();
  ok(true, "revoking the tracked object URLs does not throw");

  const mdBlob = (await GS.treeOrBlob(ctx, "README.md", "trunk"))[0];
  eq(findTag(mdBlob, "h1").map(textOf), ["Title"], "a markdown blob renders as prose");
  const rawBtn = findClass(mdBlob, "view-toggle")[0];
  ok(!!rawBtn, "a markdown blob offers the Raw toggle");
  fire(rawBtn, "click");
  eq(findTag(mdBlob, "h1").length, 0, "Raw drops the rendered prose");
  eq(findClass(mdBlob, "blob-row").length, 4, "Raw shows the numbered source");
  eq(rawBtn.getAttribute("aria-pressed"), "true", "the toggle reports its state");
  fire(rawBtn, "click");
  eq(findTag(mdBlob, "h1").map(textOf), ["Title"], "toggling back restores the prose");

  console.log("=== a blob view labels the object it cannot render ===");
  const labelOf = (node) => findClass(node, "empty").map(textOf);
  const binBlob = (await GS.treeOrBlob(ctx, "lib/data.bin", "trunk"))[0];
  eq(labelOf(binBlob), ["Binary file, 2.0 KB"], "a binary blob is labeled with its size");
  eq(findClass(binBlob, "blob-row").length, 0, "a labeled object renders no source lines");
  const lfsBlob = (await GS.treeOrBlob(ctx, "lib/model.bin", "trunk"))[0];
  eq(labelOf(lfsBlob), ["Git LFS pointer"], "an LFS pointer is labeled, not printed as its three lines");
  eq(findClass(lfsBlob, "blob-row").length, 0, "the pointer body stays off the page");
  const subBlob = (await GS.treeOrBlob(ctx, "lib/vendor", "trunk"))[0];
  eq(labelOf(subBlob), ["Submodule at ab0000000000"], "a submodule is labeled with the commit it pins");
  eq(findClass(subBlob, "empty")[0].getAttribute("title"), sha("ab"), "the full sha rides the label title");
  const linkBlob = (await GS.treeOrBlob(ctx, "lib/LINK.md", "trunk"))[0];
  eq(labelOf(linkBlob), ["Symlink to ../README.md"], "a symlink is labeled with its target, not rendered as prose");
  eq(findClass(linkBlob, "view-toggle").length, 0, "a symlink to markdown offers no Raw toggle");

  const dirView = (await GS.treeOrBlob(ctx, "docs", "trunk"))[0];
  eq(findClass(dirView, "breadcrumb").map(textOf), ["trunk / docs"], "a directory path renders the tree with its breadcrumb");
  eq(textOf((await GS.treeOrBlob(ctx, "nope.txt", "trunk"))[0]), "Path not found: nope.txt", "a missing path says so");
  eq(textOf((await GS.treeOrBlob(ctx, "main.go", "nobranch"))[0]), "Branch not found: nobranch", "a missing branch says so");

  console.log("=== a commit detail renders its changes ===");
  const detail = (await GS.commitDetail(ctx, sha("c1"), "trunk"))[0];
  await tick(30);
  eq(textOf(findClass(detail, "subject")[0]), "Rewrite the last line", "the commit subject heads the page");
  ok(textOf(detail).indexOf("The body of the commit.") !== -1, "the commit body renders");
  eq(findClass(findClass(detail, "detail-meta")[0], "hash").map((a) => a.tagName + " " + textOf(a) + "@" + a.getAttribute("href")),
    ["A " + sha("c1").slice(0, 12) + "@#commit:" + sha("c1") + "@trunk", "A " + sha("c0").slice(0, 12) + "@#commit:" + sha("c0") + "@trunk"],
    "the short hash links its own route on the branch and each parent links its commit");
  eq(findClass(findClass(detail, "detail-meta")[0], "hash")[0].getAttribute("title"), sha("c1"), "the full hash is the title of the short one");
  eq(findClass(detail, "diff-path").map(textOf), ["main.go"], "the one changed file is listed");
  eq(findClass(detail, "diff-status").map(textOf), ["M"], "a modified file is marked M");
  ok(textOf(findClass(detail, "diff-head")[0]).indexOf("Changes (1)") !== -1, "the section counts the changed files");
  eq(textOf(findClass(detail, "expand-toggle")[0]), "⊞ Expand all", "every file starts collapsed");
  eq(findClass(detail, "diff-line").length, 0, "a collapsed file carries no rows yet");
  fire(findClass(detail, "diff-file-head")[0], "click");
  await tick(30);
  eq(findClass(detail, "cnt-add").map(textOf), ["+2"], "the added line count shows once the file opens");
  eq(findClass(detail, "cnt-del").map(textOf), ["-2"], "the deleted line count shows");
  const signs = findClass(detail, "diff-line").map((r) => textOf(findClass(r, "dl-sign")[0]) + textOf(findClass(r, "dl-text")[0]));
  ok(signs.indexOf("-package old") !== -1 && signs.indexOf("+package new") !== -1, "the changed first line shows on both sides", signs.slice(0, 6).join(" | "));
  const sep = findClass(detail, "diff-expand")[0];
  ok(!!sep, "the unchanged middle collapses into a divider");
  eq(textOf(sep).replace(/[^\w ]/g, "").trim(), "12 unchanged lines", "the divider counts the rows it hides");
  const before = findClass(detail, "diff-line").length;
  fire(sep, "keydown", { key: "Enter" });
  eq(findClass(detail, "diff-line").length, before + 12, "Enter on the divider reveals the skipped rows");
  const rawToggle = findClass(detail, "view-toggle")[0];
  fire(rawToggle, "click");
  eq(findClass(detail, "raw-body").map(textOf), ["Rewrite the last line\n\nThe body of the commit.\n"], "Raw shows the verbatim commit message");
  fire(rawToggle, "click");
  eq(findClass(detail, "raw-body").length, 0, "toggling back drops the raw pane");
  const fileHead = findClass(detail, "diff-file-head")[0];
  fire(fileHead, "click");
  await tick(10);
  eq(findClass(detail, "diff-file-body")[0].style.display, "none", "clicking a file head collapses that file");
  fire(fileHead, "click");
  await tick(20);
  eq(findClass(detail, "diff-file-body")[0].style.display, "", "clicking it again expands the file");
  fire(findClass(detail, "diff-controls")[0]._children[2], "click");
  eq(document.body._children.filter((c) => c.nodeType === 1 && c._cls && c._cls.has("fs-overlay")).length, 1, "the section's fullscreen control opens an overlay");
  fire(findClass(document.body, "fs-close")[0], "click");
  fire(fileHead, "click");
  await tick(10);
  fire(findClass(fileHead, "fs-btn")[0], "click");
  await tick(20);
  const fileOverlay = document.body._children.filter((c) => c.nodeType === 1 && c._cls && c._cls.has("fs-overlay"))[0];
  ok(!!fileOverlay && findClass(detail, "diff-file-body")[0].style.display === "" && textOf(fileOverlay).indexOf("package new") !== -1,
    "the fullscreen control of a collapsed file opens the file and shows its rows");
  if (fileOverlay) fire(findClass(fileOverlay, "fs-close")[0], "click");

  console.log("=== the diff view mode toggle ===");
  const modeBtn = findClass(detail, "mode-toggle")[0];
  eq(textOf(modeBtn), "⇄ Split", "the toggle names the mode a click switches to");
  fire(modeBtn, "click");
  await tick(10);
  ok(findClass(detail, "ds-code").length > 0, "split mode lays the diff out in side-by-side cells");
  eq(localStorage.getItem("diffview"), "split", "the chosen mode is persisted");
  eq(textOf(modeBtn), "⇄ Unified", "the toggle now names unified");
  const splitSep = findClass(detail, "diff-expand")[0];
  fire(splitSep, "click");
  ok(findClass(detail, "ds-code").length > 0, "revealing rows in split mode keeps the grid");
  fire(modeBtn, "click");
  await tick(10);
  eq(localStorage.getItem("diffview"), "unified", "switching back persists unified");

  console.log("=== expand and collapse all ===");
  const expandBtn = findClass(detail, "expand-toggle")[0];
  eq(textOf(expandBtn), "⊟ Collapse all", "an opened file offers Collapse all");
  fire(expandBtn, "click");
  await tick(10);
  eq(textOf(expandBtn), "⊞ Expand all", "collapsing every file flips the control");
  eq(findClass(detail, "diff-file-body")[0].style.display, "none", "a collapsed file hides its body");
  fire(expandBtn, "click");
  await tick(20);
  eq(textOf(expandBtn), "⊟ Collapse all", "expanding every file flips it back");
  eq(findClass(detail, "diff-file-body")[0].style.display, "", "the body shows again");
  ok(findClass(detail, "diff-line").length > 0, "the expanded file carries its rows");

  eq(textOf((await GS.commitDetail(ctx, sha("ee"), "trunk"))[0]), "Commit not found: " + sha("ee"), "an unknown sha says so");

  console.log("=== tags decorate the graph, the branch log and the branch list ===");
  const tagChips = (node) => findClass(node, "tag-tip").map((c) => textOf(c) + (c.getAttribute("href") ? "@" + c.getAttribute("href") : ""));
  const graph = (await GS.graphView(ctx))[0];
  const graphRows = findClass(graph, "graph-row-text");
  eq(graphRows.length, 2, "the graph window shows both commits");
  eq(tagChips(graphRows[0]), ["v0.2@#tag:v0.2"], "an annotated tag decorates the commit it peels to");
  eq(tagChips(graphRows[1]), ["v0.1@#tag:v0.1", "v0.0.3@#tag:v0.0.3", "v0.0.2@#tag:v0.0.2"], "a lightweight tag decorates its commit, capped in version order");
  ok(findClass(graphRows[1], "chip").some((c) => textOf(c) === "+1"), "the chips past the cap fold into one +N chip");
  eq(findClass(graphRows[0], "branch-tip").map((c) => c.tagName + " " + textOf(c) + "@" + c.getAttribute("href")), ["A trunk@#branch:trunk"], "a branch tip chip opens the branch log");

  const tagPage = (await GS.tagDetail(ctx, "v0.2"))[0];
  const annotation = findClass(tagPage, "tag-annotation")[0];
  eq(annotation ? findTag(annotation, "a").map((a) => textOf(a) + "@" + a.getAttribute("href")) : null,
    ["#commit:" + sha("c0").slice(0, 12) + "@#commit:" + sha("c0").slice(0, 12), "@ada@example.com@#/search/author%3Aada%40example.com", "https://example.com/notes@https://example.com/notes"],
    "a tag annotation links its refs, mentions and URLs");
  eq(annotation ? findTag(annotation, "br").length : null, 1, "the annotation keeps its line breaks");
  eq(findClass(findClass(tagPage, "detail-meta")[0], "chip").map((c) => c.className + "|" + textOf(c)), ["chip chip-ref|• " + sha("c1").slice(0, 12)], "the tagged commit is a reference chip with the commit glyph");
  eq(annotation ? findTag(annotation, "p").length : null, 0, "and renders no markdown block");
  const adaCheck = { by: "pusher@example.test", on: new Date().toISOString().slice(0, 10), source: "forge_gpg", host: "forge.example", email: "ada@example.com" };
  GS.setSiteChecks(new Map([[sha("c0"), adaCheck], [sha("c1"), adaCheck]]));
  const glyphs = (node) => textOf(node).split("⚿").length - 1;
  eq([glyphs((await GS.tagDetail(ctx, "v0.1"))[0]), glyphs((await GS.tagDetail(ctx, "v0.2"))[0])], [0, 0], "the page of a lightweight tag and of an annotated tag shows no signature mark");
  const signedGraph = (await GS.graphView(ctx))[0];
  eq(findClass(signedGraph, "mark").map((m) => [m.tagName, m.getAttribute("href")]), [["A", "#commit:" + sha("c1") + "@"], ["A", "#commit:" + sha("c0") + "@"]], "a row of the graph shows the signature mark of its commit, a link to the commit page");
  eq(findClass(signedGraph, "graph-row-text").map(textOf).filter((t) => t.includes("ada@example.com")), [], "a row of the graph holds no email of the mark");
  const forgeCheck = { by: "pusher@example.test", on: adaCheck.on, source: "forge_signed", host: "github.com", email: "" };
  const forgeStatement = "Signed by github.com. Checked by pusher@example.test on " + adaCheck.on + ".";
  GS.setSiteChecks(new Map([[sha("c0"), adaCheck], [sha("c1"), forgeCheck]]));
  const forgeGraph = (await GS.graphView(ctx))[0];
  const metaParts = (row) => ((findClass(row, "graph-meta")[0] || {})._children || []).filter((n) => n && n.nodeType === 1).map((n) => String(n.className));
  eq(findClass(forgeGraph, "graph-row-text").map(metaParts), [["author", "mark mark-forge", "reltime"], ["author", "mark", "reltime"]], "a row of the graph shows the gray mark of a commit that a forge signed after the author, at the place of the mark of the author");
  eq(findClass(findClass(forgeGraph, "graph-row-text")[0], "mark").map((m) => [m.tagName, m.getAttribute("href"), m.getAttribute("title"), m.getAttribute("aria-label")]), [["A", "#commit:" + sha("c1") + "@", forgeStatement, forgeStatement]], "the gray mark of the graph is a link to the commit page with the statement of the forge as the title and the label");
  GS.setSiteChecks(new Map());

  const log = (await GS.branchLogView(ctx, "trunk"))[0];
  const logCards = findClass(log, "card");
  eq(logCards.map(tagChips), [["⌗ v0.2@#tag:v0.2"], ["⌗ v0.1@#tag:v0.1", "⌗ v0.0.3@#tag:v0.0.3", "⌗ v0.0.2@#tag:v0.0.2", "+1@#/tags"]],
    "each log row carries its own tag chips after the tag glyph, linked and capped with a +N fold that opens the tags list");

  const bwrap = document.createElement("div");
  bwrap.append(...(await GS.branchesView(ctx)));
  eq(findClass(bwrap, "action-link").map((a) => textOf(a) + "@" + a.getAttribute("href")).slice(-1), ["5 tags →@#/tags"],
    "the branch list links the tags beside the compare action");

  console.log("=== the sidebar tree hides on a Code click and comes back ===");
  const slot = document.getElementById("nav-tree-slot"), codeLink = document.getElementById("nav-code");
  await GS.updateCodeSidebar(ctx, { type: "code" });
  eq(findClass(slot, "tree-row").length > 0, true, "the code route fills the sidebar slot");
  eq([slot.classList.contains("nav-tree-hidden"), codeLink.classList.contains("tree-open")], [false, true], "the tree shows and the Code item is marked open");
  GS.toggleCodeTree(ctx);
  eq([slot.classList.contains("nav-tree-hidden"), codeLink.classList.contains("tree-open")], [true, false], "a toggle hides the tree and clears the mark");
  await GS.updateCodeSidebar(ctx, { type: "file", path: "docs/deep.txt", branch: "trunk" });
  eq([findClass(slot, "tree-row").length > 0, slot.classList.contains("nav-tree-hidden")], [true, true], "a file route refills the tree and keeps it hidden");
  GS.toggleCodeTree(ctx);
  eq([slot.classList.contains("nav-tree-hidden"), codeLink.classList.contains("tree-open")], [false, true], "a second toggle shows it again");
  await GS.updateCodeSidebar(ctx, { type: "commits" });
  eq([slot.childNodes.length, codeLink.classList.contains("tree-open")], [0, false], "another route empties the slot and clears the mark");

  console.log("=== file links carry the page URL of a file with a page ===");
  const filePages = { branch: "trunk", keys: { "README.md": "f/README.html", "docs/deep.txt": "f/docs/deep.html" } };
  const pctx = Object.assign({}, ctx, { filePages, filePagesLoad: Promise.resolve(filePages) });
  const linkOf = (a) => [a.getAttribute("href"), a.getAttribute("data-route")];
  const pcode = (await GS.codeView(pctx))[0];
  await tick(30);
  const pfiles = findClass(pcode, "tree-row").filter((r) => r.tagName === "A");
  const plist = findClass(pcode, "tree-list")[0];
  const routed = [{ button: 0 }, { button: 0, metaKey: true }, { button: 1 }].map((props) => {
    global.location.hash = "#/";
    let prevented = false;
    fire(plist, "click", Object.assign({ target: pfiles.find((r) => textOf(r).includes("README")), preventDefault() { prevented = true; } }, props));
    return [prevented, global.location.hash];
  });
  eq([pfiles.map(linkOf), routed],
    [[["http://seeded/f/docs/deep.html", "#file:docs/deep.txt@trunk"], ["#file:logo.png@trunk", null], ["#file:main.go@trunk", null], ["http://seeded/f/README.html", "#file:README.md@trunk"]], [[true, "#file:README.md@trunk"], [false, "#/"], [false, "#/"]]],
    "tree row carries its page URL");
  await pcode.__tree.setFilter("deep");
  eq(findClass(pcode, "tree-row").filter((r) => r.tagName === "A").map(linkOf), [["http://seeded/f/docs/deep.html", "#file:docs/deep.txt@trunk"]], "search file row carries its page URL");
  const phome = (await GS.homeView(pctx))[0];
  const homeRows = findClass(phome, "home-row");
  global.location.hash = "#/";
  fire(findClass(phome, "home-files")[0], "click", { button: 0, target: homeRows.find((r) => r.getAttribute("data-route")) });
  eq([homeRows.map(linkOf).filter(([, r]) => r), global.location.hash], [[["http://seeded/f/README.html", "#file:README.md@trunk"]], "#file:README.md@trunk"], "home row carries its page URL");
  const fbChip = findClass(GS.feedbackCard({ commit: { hash: sha("e1"), short: sha("e1").slice(0, 12), authorTime: 1750000000 }, header: { file: "README.md", "new-line": "2" }, content: "A note", author: "Ada" }, false, { head: "#branch:trunk", base: "#branch:trunk" }), "chip").find((c) => c.tagName === "A");
  eq(fbChip ? linkOf(fbChip) : null, ["#file:README.md@trunk:L2", null], "file chip carries its page URL");

  console.log("=== a file route names a commit after its branch ===");
  const full = sha("c3"), at = full.slice(0, 12);
  eq([GS.fileRef("a/b.md", "dev", null, null, full), GS.fileRef("a/b.md", "dev", 3, null, full), GS.fileRef("a/b.md", "dev", 3, 9, full), GS.fileRef("a/b.md", "dev", 3), GS.fileRef("a/b.md", "dev")],
    ["#file:a/b.md@dev:" + full, "#file:a/b.md@dev:" + full + ":L3", "#file:a/b.md@dev:" + full + ":L3-9", "#file:a/b.md@dev:L3", "#file:a/b.md@dev"], "fileRef writes the commit as given, before the lines");
  const place = (rest) => Object.assign({ type: "file", path: "a/b.md", branch: "dev", line: null, lineEnd: null }, rest);
  const routeForms = [["", {}], [":" + at, { commit: at }], [":" + at + ":L3", { line: 3, commit: at }], [":" + at + ":L3-9", { line: 3, lineEnd: 9, commit: at }], [":" + at + ":the-rules", { commit: at, anchor: "the-rules" }],
    [":" + full, { commit: full }], [":abcdef1", { commit: "abcdef1" }], [":L3-9", { line: 3, lineEnd: 9 }], [":the-rules", { anchor: "the-rules" }], [":abcdef", { anchor: "abcdef" }], [":ABCDEF1", { anchor: "ABCDEF1" }]];
  eq(routeForms.map(([suffix]) => GS.parseRoute("#file:a/b.md@dev" + suffix)), routeForms.map(([, rest]) => place(rest)), "parseRoute reads a commit, a commit and lines, a commit and a heading, lines, a heading, and none");
  eq([[null, null, full], [3, null, full], [3, 9, full], [3, 9, at], [3, 9]].map(([line, end, commit]) => { const r = GS.parseRoute(GS.fileRef("a/b.md", "dev", line, end, commit)); return [r.path, r.branch, r.line, r.lineEnd, r.commit]; }),
    [["a/b.md", "dev", null, null, full], ["a/b.md", "dev", 3, null, full], ["a/b.md", "dev", 3, 9, full], ["a/b.md", "dev", 3, 9, at], ["a/b.md", "dev", 3, 9, undefined]], "each form that fileRef writes reads back");
  eq([GS.filePageHref(pctx, "README.md", "trunk"), GS.filePageHref(pctx, "README.md", "trunk", at)], ["http://seeded/f/README.html", null], "a file at a commit has no page URL");

  console.log("=== the file view at a commit ===");
  put("ba", "blob", "# deadbeef\n\n[code](main.go) [part](docs/deep.txt#One) [jump](#deadbeef)\n");
  put("a3", "tree", treeBody([{ mode: "40000", name: "docs", sha: sha("a9") }, { mode: "100644", name: "GUIDE.md", sha: sha("ba") }, { mode: "100644", name: "gone.txt", sha: sha("b5") }, { mode: "120000", name: "link", sha: sha("b7") }, { mode: "100644", name: "main.go", sha: sha("b1") }]));
  put("a4", "tree", treeBody([{ mode: "40000", name: "docs", sha: sha("a9") }, { mode: "100644", name: "GUIDE.md", sha: sha("ba") }, { mode: "100644", name: "main.go", sha: sha("b2") }, { mode: "100644", name: "new.txt", sha: sha("b4") }]));
  put("c3", "commit", "tree " + sha("a3") + "\nauthor Ada <ada@example.com> 1750000300 +0000\n\nOld files\n");
  put("c4", "commit", "tree " + sha("a4") + "\nparent " + sha("c3") + "\nauthor Ada <ada@example.com> 1750000400 +0000\n\nNew files\n");
  const workRefs = { "refs/heads/work": sha("c4"), "refs/tags/v2": sha("c4"), "refs/tags/v1": sha("c3") };
  const workPages = { branch: "work", keys: { "main.go": "f/main.html", "GUIDE.md": "f/GUIDE.html" } };
  const wctx = { base: "http://seeded/", refMode: "etag", objects: ctx.objects, refMisses: new Set(), treeExpanded: new Set(), walks: {}, packs: ctx.packs, filePages: workPages, filePagesLoad: Promise.resolve(workPages),
    head: Promise.resolve({ branch: "refs/heads/work", sha: sha("c4") }), manifest: Promise.resolve(workRefs) };
  require("../assets/gs-app.js");
  const scrolled = [];
  const byId = document.getElementById;
  document.getElementById = (id) => { if (/^md-/.test(id)) scrolled.push(id); return byId(id); };
  // open routes a hash through the app and returns the view.
  const open = async (hash) => { scrolled.length = 0; global.location.hash = hash; await GS.route(wctx, hash); await tick(20); return global.__shim.viewNode; };
  const hrefs = (nodes) => nodes.map((n) => n.getAttribute("href"));
  const old = await open("#file:main.go@work:" + at + ":L3");
  ok(textOf(old).includes("package old") && !textOf(old).includes("package new"), "a file shows its content at the commit, not at the branch tip", textOf(old).slice(0, 60));
  eq(findClass(old, "breadcrumb").map((b) => [textOf(b), hrefs(findTag(b, "a")), findClass(b, "hash").map((a) => a.tagName)]), [["work @ " + at + " / main.go", ["#file:@work:" + at, "#commit:" + at + "@work", "#file:main.go@work:" + at], ["A"]]], "the breadcrumb names the commit after the branch, links its page, and keeps it in each segment");
  const lineNumbers = findClass(old, "ln");
  eq([lineNumbers.length ? lineNumbers[6].getAttribute("href") : "", findClass(old, "hl").length], ["#file:main.go@work:" + at + ":L7", 1], "a line number keeps the commit, and the line of the route is marked");
  if (lineNumbers.length) { fire(lineNumbers[6], "click"); fire(lineNumbers[9], "click", { shiftKey: true }); }
  eq(global.location.hash, "#file:main.go@work:" + at + ":L7-10", "a shift-click range keeps the commit");
  eq(findClass(await open("#file:main.go@work:" + full), "breadcrumb").map((b) => [textOf(b), hrefs(findTag(b, "a"))]), [["work @ " + at + " / main.go", ["#file:@work:" + full, "#commit:" + full + "@work", "#file:main.go@work:" + full]]], "a route with a full hash shows 12 characters and keeps the full hash in its links");
  await open("#file:main.go@work:" + at);
  const workSlot = document.getElementById("nav-tree-slot");
  const rowText = (r) => textOf(r).replace(/[^\w./ -]/g, "").trim();
  eq([findClass(workSlot, "tree-row").map(rowText), hrefs(findClass(workSlot, "tree-row").filter((r) => r.tagName === "A")), hrefs(findClass(workSlot, "tree-name"))],
    [["docs", "gone.txt", "GUIDE.md", "link", "main.go"], ["gone.txt", "GUIDE.md", "link", "main.go"].map((p) => "#file:" + p + "@work:" + at), ["#file:docs@work:" + at]], "the sidebar tree is the tree of the commit, and each row keeps the commit");
  ok(textOf(await open("#file:gone.txt@work:" + at)).includes("leaf text"), "a path that the branch tip lost opens at the commit");
  eq(textOf(await open("#file:gone.txt@work")), "Path not found: gone.txt", "the same path with no commit is not at the branch tip");
  const dir = await open("#file:docs@work:" + at);
  eq([hrefs(findClass(dir, "tree-row").filter((r) => r.tagName === "A")), hrefs(findClass(dir, "tree-name"))], [["#file:docs/deep.txt@work:" + at], ["#file:docs/nested@work:" + at]], "the rows of a directory view keep the commit");
  fire(findClass(dir, "tree-dir")[0], "keydown", { key: "Enter" });
  eq(global.location.hash, "#file:docs/nested@work:" + at, "a directory row opens its directory at the commit");
  if (dir._children[0].__tree) await dir._children[0].__tree.setFilter("leaf");
  eq(hrefs(findClass(dir, "tree-row").filter((r) => r.tagName === "A")), ["#file:docs/nested/leaf.md@work:" + at], "a match of the tree search keeps the commit");
  eq(findClass(await open("#file:link@work:" + at), "breadcrumb").map(textOf), ["work @ " + at + " / link"], "a labeled object names the commit in its breadcrumb");
  const guide = await open("#file:GUIDE.md@work:" + at);
  eq(hrefs(findTag(findClass(guide, "markdown")[0], "a")), ["#file:main.go@work:" + at, "#file:docs/deep.txt@work:" + at + ":one", "#deadbeef"], "a relative link of a markdown file at a commit keeps the commit");
  eq(scrolled, [], "a commit is not a heading to scroll to");
  await open("#file:GUIDE.md@work:" + at + ":deadbeef");
  eq(scrolled[0], "md-deadbeef", "a heading after the commit is scrolled to");
  eq([textOf(await open("#file:main.go@work:abcdef123456:L3")), workSlot.childNodes.length], ["Commit not found: abcdef123456", 0], "a commit with a line that names no object says so, with no sidebar tree");

  console.log("=== a hex suffix that names no commit is a heading ===");
  const pushedURLs = [];
  global.history = { pushState: (_s, _t, url) => pushedURLs.push(url) };
  const heading = await open("#file:GUIDE.md@work:deadbeef");
  eq([findClass(heading, "breadcrumb").map(textOf), scrolled[0], hrefs(findClass(workSlot, "tree-row")).filter(Boolean)], [["work / GUIDE.md"], "md-deadbeef", ["#file:docs/deep.txt@work", "http://seeded/f/GUIDE.html", "http://seeded/f/main.html", "#file:new.txt@work"]], "the file and the sidebar tree are at the branch tip, and the app scrolls to the heading");
  fire(findTag(findClass(heading, "markdown")[0], "a").find((a) => a.getAttribute("href") === "#deadbeef"), "click");
  eq(pushedURLs, ["#file:GUIDE.md@work:deadbeef"], "an anchor of that view does not take the heading as a commit");
  for (const [hash, what] of [[sha("ee"), "no object"], [sha("b1"), "an object that is no commit"]])
    eq([textOf(await open("#file:GUIDE.md@work:" + hash)), scrolled.length], ["Commit not found: " + hash, 0], "a full hash that names " + what + " says so and does not show the branch tip");
  document.getElementById = byId;

  console.log("=== a diff row links its file and its lines at the commit of its side ===");
  put("c5", "commit", "tree " + sha("a3") + "\nparent " + sha("c3") + "\nauthor Ada <ada@example.com> 1750000500 +0000\n\nBase moves on\n");
  const short = (s) => sha(s).slice(0, 12);
  const review = (id, parent, time, text, fields) => put(id, "commit", "tree " + sha("a3") + (parent ? "\nparent " + sha(parent) : "") + "\nauthor Ada <ada@example.com> " + time + " +0000\n\n" + text + "\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; " + fields + "; v=\"0.1.0\"\n");
  const tips = "base-tip=\"" + short("c5") + "\"; head-tip=\"" + short("c4") + "\"";
  review("e1", "", 1750000600, "Open work", "state=\"open\"; base=\"#branch:base\"; head=\"#branch:topic\"; " + tips);
  review("e2", "e1", 1750000700, "Merged work", "state=\"open\"; base=\"#branch:base\"; head=\"https://forge.example/team/app#branch:topic\"; " + tips);
  review("e3", "e2", 1750000800, "Merged work now", "edits=\"#commit:" + short("e2") + "@gitmsg/review\"; state=\"merged\"; base=\"#branch:base\"; head=\"https://forge.example/team/app#branch:topic\"; " + tips + "; merge-base=\"" + short("c3") + "\"; merge-head=\"" + short("c4") + "\"");
  const rctx = Object.assign({}, wctx, { refMisses: new Set(), walks: {}, manifest: Promise.resolve(Object.assign({}, workRefs, { "refs/heads/base": sha("c5"), "refs/heads/topic": sha("c4"), "refs/heads/gitmsg/review": sha("e3"), ["refs/gitmsg/review/merged/" + short("e2")]: sha("c4") })) });
  // sectionOf opens each file of a diff section of a view and returns the section.
  const sectionOf = async (view) => { await tick(60); const holder = GS.el("div", {}, view); for (const h of findClass(holder, "diff-file-head")) fire(h, "click"); await tick(40); return holder; };
  const fileOf = (section, path) => findClass(section, "diff-file").find((f) => textOf(findClass(f, "diff-path")[0]) === path);
  const numbersOf = (file, cls) => findClass(file, cls).filter((n) => textOf(n)).map((n) => [n.tagName, textOf(n), n.getAttribute("href")]);
  // linksOf gives the link of each file row, then the links of the first deleted and the first added line of main.go.
  const linksOf = (section) => {
    const paths = findClass(section, "diff-path").map((p) => p.getAttribute("href"));
    const line = (op) => numbersOf(findClass(fileOf(section, "main.go"), "diff-line").find((l) => l._cls.has(op)), "dl-num").map((n) => n[2]);
    return [paths, line("del"), line("add")];
  };
  // sidesOf gives the links that linksOf finds for a head and a base side, each as the end of a route.
  const sidesOf = (head, base) => [["#file:gone.txt@" + base, "#file:link@" + base, "#file:main.go@" + head, "#file:new.txt@" + head], ["#file:main.go@" + base + ":L1"], ["#file:main.go@" + head + ":L1"]];
  const commitPage = await sectionOf(await GS.commitDetail(rctx, sha("c4"), "topic"));
  eq(linksOf(commitPage), sidesOf("topic:" + sha("c4"), "topic:" + sha("c3")), "a commit page links the new side to the commit and the old side to its parent, on the branch of the route");
  eq(findClass(commitPage, "diff-path").map((p) => p.tagName + " " + p.className), Array(4).fill("A mono diff-path"), "a linked path keeps the classes of the row");
  eq(linksOf(await sectionOf(await GS.commitDetail(rctx, sha("c4"), "")))[0][2], "#file:main.go@work:" + sha("c4"), "a commit route with no branch links on the default branch");
  const rootPage = await sectionOf(await GS.commitDetail(rctx, sha("c3"), "topic"));
  eq(findClass(rootPage, "diff-path").map((p) => p.getAttribute("href")).slice(-1), ["#file:main.go@topic:" + sha("c3")], "a root commit links its files at the commit");
  const context = findClass(fileOf(commitPage, "main.go"), "diff-line").find((l) => l._cls.has("ctx"));
  const oldLine = (n) => "#file:main.go@topic:" + sha("c3") + ":L" + n, newLine = (n) => "#file:main.go@topic:" + sha("c4") + ":L" + n;
  eq(numbersOf(context, "dl-num"), [["A", "2", oldLine(2)], ["A", "2", newLine(2)]], "an unchanged line links its old number and its new number");
  fire(findClass(commitPage, "diff-expand")[0], "click");
  eq(numbersOf(fileOf(commitPage, "main.go"), "dl-num").filter((n) => n[1] === "10"), [["A", "10", oldLine(10)], ["A", "10", newLine(10)]], "a line that the unchanged lines control shows has the same links");
  const head = findClass(fileOf(commitPage, "main.go"), "diff-file-head")[0], body = findClass(fileOf(commitPage, "main.go"), "diff-file-body")[0];
  let stopped = false, prevented = false;
  fire(findClass(head, "diff-path")[0], "click", { stopPropagation() { stopped = true; }, preventDefault() { prevented = true; } });
  if (!stopped) fire(head, "click");
  eq([body.style.display, prevented], ["", false], "a click on the path follows its link and does not close the diff of its row");
  fire(findClass(commitPage, "mode-toggle")[0], "click");
  fire(findClass(commitPage, "diff-expand")[0], "click");
  const splitFile = fileOf(commitPage, "main.go");
  eq([findClass(splitFile, "ds-num").filter((n) => !n._cls.has("ds-empty")).slice(0, 2).map((n) => [n.className, n.tagName, n.getAttribute("href")]), numbersOf(splitFile, "ds-num").filter((n) => n[1] === "10")],
    [[["ds-num mono ds-left del", "A", oldLine(1)], ["ds-num mono ds-right add", "A", newLine(1)]], [["A", "10", oldLine(10)], ["A", "10", newLine(10)]]], "the split view links the numbers of each side, also of the lines that the control shows");
  fire(findClass(commitPage, "mode-toggle")[0], "click");
  eq(linksOf(await sectionOf(await GS.compareView(rctx, "base", "topic"))), sidesOf("topic:" + sha("c4"), "base:" + sha("c3")), "a compare links the head and the merge base on the two branches");
  eq(linksOf(await sectionOf(await GS.compareView(rctx, "v1", "v2"))), sidesOf("work:" + sha("c4"), "work:" + sha("c3")), "a compare of two tags links on the default branch");
  eq(linksOf(await sectionOf(await GS.tagDetail(rctx, "v2"))), sidesOf("work:" + sha("c4"), "work:" + sha("c3")), "a tag page links the tagged commit and the merge base on the default branch");
  const rangeEntry = { name: "v2", sha: sha("c4"), commit: sha("c4"), prev: "v1", prevCommit: sha("c3"), count: 1, range: 1, time: 1750000400, author: "Ada", email: "ada@example.com" };
  const rangeDoc = { mergeBase: sha("c3"), commits: [], files: [{ path: "gone.txt", status: "deleted", shaA: sha("b5") }, { path: "link", status: "deleted", shaA: sha("b7") }, { path: "main.go", status: "modified", shaA: sha("b1"), shaB: sha("b2") }, { path: "new.txt", status: "added", shaB: sha("b4") }] };
  const noFetch = global.fetch;
  global.fetch = async (url) => (/\/ranges\/v1\//.test(url) ? { ok: true, status: 200, headers: { get: () => null }, text: async () => JSON.stringify(rangeDoc) } : noFetch(url));
  const docCtx = Object.assign({}, rctx, { walks: {}, siteTags: { tags: [rangeEntry, { name: "v1", sha: sha("c3"), commit: sha("c3"), prev: "" }] } });
  const docSection = await sectionOf(await GS.tagDetail(docCtx, "v2"));
  global.fetch = noFetch;
  eq([Object.keys(docCtx.walks).some((k) => k.includes("/ranges/v1/")), linksOf(docSection)], [true, sidesOf("work:" + sha("c4"), "work:" + sha("c3"))], "a tag page from its range document links the same sides");
  eq(linksOf(await sectionOf(await GS.itemDetail(rctx, short("e1"), "gitmsg/review"))), sidesOf("topic:" + sha("c4"), "base:" + sha("c3")), "a pull request links its head commit on the head branch and the merge base on the base branch");
  const mergedPage = await sectionOf(await GS.itemDetail(rctx, short("e2"), "gitmsg/review"));
  eq(linksOf(mergedPage), sidesOf("base:" + sha("c4"), "base:" + sha("c3")), "a merged pull request links its merge range, a head of another repository on the base branch");
  fire(findClass(mergedPage, "version-diff-btn")[0], "click");
  const versionNumbers = findClass(findClass(mergedPage, "version-diff")[0], "dl-num").map((n) => n.tagName);
  eq([versionNumbers.length > 0, versionNumbers.filter((t) => t !== "SPAN")], [true, []], "a version diff has no link");
  const listeners = [];
  window.addEventListener = (ev, fn) => { if (ev === "hashchange") listeners.push(fn); };
  window.removeEventListener = (ev, fn) => { if (ev === "hashchange" && listeners.includes(fn)) listeners.splice(listeners.indexOf(fn), 1); };
  const overlays = () => findClass(document.body, "fs-overlay").length;
  const liveSection = findClass(commitPage, "diff-section")[0], home = liveSection.parentNode;
  const openLive = () => fire(findClass(liveSection, "diff-controls")[0]._children[2], "click");
  openLive();
  const opened = [overlays(), liveSection.parentNode === home, listeners.length];
  for (const fn of listeners.slice()) fn();
  eq([opened, [overlays(), liveSection.parentNode === home, listeners.length, document.body.style.overflow]], [[1, false, 1], [0, true, 0, ""]], "a navigation closes the fullscreen view of a diff and puts the section back in its place");
  if (overlays()) fire(findClass(document.body, "fs-close")[0], "click");
  openLive();
  fire(findClass(document.body, "fs-close")[0], "click");
  eq([overlays(), listeners.length], [0, 0], "the close button leaves no listener of the navigation");
  const forkSection = await sectionOf([await GS.forkDiffSection(rctx, { repo: "https://forge.example/team/fork", head: sha("c4") }, { base: "#branch:base", head: "#branch:topic" }, true, [])]);
  const plainSection = await sectionOf([GS.diffSection(rctx, [{ path: "main.go", status: "modified", shaA: sha("b1"), shaB: sha("b2") }], "Files changed", [])]);
  eq([forkSection, plainSection].map((s) => [findClass(s, "dl-num").length > 0, findClass(s, "diff-path").concat(findClass(s, "dl-num")).filter((n) => n.tagName !== "SPAN").length]), [[true, 0], [true, 0]], "a fork pull request and a section with no sides have no link");

  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); console.log("\n" + pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
