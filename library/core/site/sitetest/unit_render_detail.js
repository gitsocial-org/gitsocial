// unit_render_detail.js - shim-rendered units for the detail routes, over an
// object store seeded in the read context: the version picker and its diff, the
// share control, the pm relation sections, release assets, the PR Changes
// section with its notices, the config page, and the releases and memos tabs.
require("./shim.js");
const GS = require("../assets/gs-render.js");
const { textOf, findTag } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }
function fire(node, ev, props) { for (const fn of (node && node._handlers && node._handlers[ev]) || []) fn(Object.assign({ preventDefault() {}, stopPropagation() {}, key: "", target: { closest() { return null; } } }, props || {})); }
const tick = (ms) => new Promise((r) => setTimeout(r, ms || 20));
const text = (node) => textOf(node).replace(/\s+/g, " ").trim();
const elems = (node) => ((node && node._children) || []).filter((c) => c && c.nodeType === 1);
const chipTexts = (node) => findClass(node, "chip").map((c) => text(c));

// Nothing is served: every bucket read misses, so only the seeded objects answer.
global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });

const enc = new TextEncoder();
const sha = (s) => (s + "0".repeat(40)).slice(0, 40);
const short = (s) => sha(s).slice(0, 12);
const ref = (s, branch) => "#commit:" + short(s) + "@gitmsg/" + branch;
const ctx = { base: "http://seeded/", objects: new Map(), refMisses: new Set(), treeExpanded: new Set(), walks: {}, packs: { names: [], packed: null, bases: new Map(), maps: new Map(), idx: new Map(), size: new Map(), windows: new Map(), hits: [] } };
// commit seeds one gitmsg commit: a message, its GitMsg header fields and a parent.
function commit(id, parent, when, message, fields) {
  const header = "GitMsg: v=\"0.1.0\" " + Object.keys(fields).map((k) => k + "=\"" + fields[k] + "\"").join(" ");
  const body = "tree " + sha("a1") + (parent ? "\nparent " + sha(parent) : "") +
    "\nauthor Ada <ada@example.com> " + when + " +0000\n\n" + message + "\n\n" + header + "\n";
  ctx.objects.set(sha(id), { type: "commit", body: enc.encode(body) });
}
commit("d1", null, 1750000000, "Cache the walk\n\nThe first version of the body.", { ext: "pm", type: "issue", state: "open", labels: "kind/bug" });
commit("d2", "d1", 1750000100, "v1.0", { ext: "pm", type: "milestone", state: "open", due: "2026-09-01" });
commit("d3", "d2", 1750000200, "Cache the walk\n\nThe second version of the body.", { ext: "pm", state: "closed", labels: "kind/bug", edits: ref("d1", "pm") });
commit("d4", "d3", 1750000300, "A child task", { ext: "pm", type: "issue", state: "closed", parent: ref("d1", "pm"), milestone: ref("d2", "pm") });
commit("e1", null, 1750000400, "Release notes", { ext: "release", type: "release", tag: "v1.2", version: "1.2.0", artifacts: "gitsocial-linux.tar.gz,gitsocial-mac.tar.gz", "artifact-url": "https://example.com/dl", checksums: "SHA256SUMS", sbom: "sbom.json", "signed-by": "ada@example.com", "origin-platform": "github", "origin-url": "https://example.com/releases/9", "origin-author-name": "Ada Lovelace", "origin-time": "2026-01-02T03:04:05Z" });
commit("e3", "e1", 1750000410, "Typeless notes", { ext: "release", tag: "v1.1" });
commit("e4", "e3", 1750000420, "A note on the release branch", { ext: "release", type: "note", tag: "v1.15" });
commit("f1", null, 1750000500, "A comment on the issue", { ext: "social", type: "comment", original: ref("d1", "pm") });
commit("9a", null, 1750000800, "A typed memo", { ext: "memo", type: "memo" });
commit("9b", "9a", 1750000810, "A typeless memo", { ext: "memo" });
commit("9c", "9b", 1750000820, "A note on the memo branch", { ext: "memo", type: "note" });
// c9 is an adopted copy, its raw message the parity fixture's, so its GitMsg-Ref names the original author and time.
const ADOPTED = require("./parity_fixtures.json").adopted;
const PAGE_BITS = require("./parity_fixtures.json").metaRow.pageBits;
ctx.objects.set(sha("c9"), { type: "commit", body: enc.encode("tree " + sha("a1") + "\nparent " + sha("d4") + "\nauthor " + ADOPTED.committer + " <" + ADOPTED.committerEmail + "> 1750000600 +0000\n\n" + ADOPTED.message + "\n") });
// ca edits the adopted copy, the usual case: every later change edits the copy.
commit("ca", "c9", 1750000700, "Crash on startup", { ext: "pm", state: "closed", edits: ref("c9", "pm") });
ctx.manifest = Promise.resolve({
  "refs/heads/gitmsg/pm": sha("ca"),
  "refs/heads/gitmsg/release": sha("e4"),
  "refs/heads/gitmsg/social": sha("f1"),
  "refs/heads/gitmsg/memo": sha("9c"),
});

async function main() {
  console.log("=== an edited item offers its version history ===");
  const issue = (await GS.itemDetail(ctx, sha("d1"), "gitmsg/pm"))[0];
  await tick(60);
  const pageBits = elems(findClass(findClass(issue, "detail-meta")[0], "meta")[0]).map((n) => String(n.className || "").split(/\s+/)[0]);
  eq(pageBits.slice(0, PAGE_BITS.length), PAGE_BITS, "the detail meta line leads with the avatar, the author and the glyph, then the time and the hash");
  const headHash = () => { const a = findClass(findClass(issue, "detail-meta")[0], "hash")[0]; return [textOf(a), a.getAttribute("href")]; };
  eq(headHash(), [sha("d1").slice(0, 12), GS.commitRef(sha("d1"), "gitmsg/pm")], "the meta line of an edited item shows the hash of the item and links the item, not the commit of its edit");
  const history = findClass(issue, "version-history")[0];
  ok(!!history, "an edited item carries a version picker");
  eq(text(findClass(history, "version-history-head")[0]), "History (2 versions)", "the picker counts the versions");
  eq(findClass(history, "version-label").map(textOf), ["current", "original"], "rows run newest first and name each version");
  ok(text(issue).indexOf("The second version of the body.") !== -1, "the detail opens on the newest version", text(issue).slice(0, 120));

  const rows = findClass(history, "version-row");
  eq(rows.length, 2, "one row per version");
  fire(rows[1], "click");
  ok(text(issue).indexOf("The first version of the body.") !== -1, "selecting the original repaints the body", text(issue).slice(0, 120));
  eq(headHash(), [sha("d1").slice(0, 12), GS.commitRef(sha("d1"), "gitmsg/pm")], "the meta line keeps the hash of the item for each selected version");
  ok(rows[1]._cls.has("active"), "the selected row is marked active");
  ok(!rows[0]._cls.has("active"), "the other row loses the mark");
  fire(rows[0], "keydown", { key: "Enter" });
  ok(text(issue).indexOf("The second version of the body.") !== -1, "Enter on a row selects it too");
  fire(rows[1], "click", { target: { closest: (s) => (s === "button" ? {} : null) } });
  ok(!rows[1]._cls.has("active"), "a click that landed on a row button does not select");

  console.log("=== the per-version diff ===");
  const diffBtn = findClass(history, "version-diff-btn")[0];
  eq([textOf(diffBtn), diffBtn.getAttribute("title")], ["diff", "diff to previous"], "the newest row offers a diff against the one before it");
  fire(diffBtn, "click");
  const pane = findClass(history, "version-diff-pane").find((p) => p._children.length);
  ok(!!pane, "clicking opens the diff pane");
  const delta = findClass(pane, "version-delta-row").map(text);
  ok(delta.some((d) => d.indexOf("state") === 0 && d.indexOf("open") !== -1 && d.indexOf("closed") !== -1), "a changed header field reads from the old value to the new", delta.join(" | "));
  ok(delta.every((d) => d.indexOf("edits") !== 0 && d.indexOf("v ") !== 0), "the version and edits fields stay out of the delta", delta.join(" | "));
  const diffText = findClass(pane, "diff-line").map((l) => textOf(findClass(l, "dl-sign")[0]) + textOf(findClass(l, "dl-text")[0]));
  ok(diffText.indexOf("-The first version of the body.") !== -1, "the body diff shows the old line", diffText.join(" | "));
  ok(diffText.indexOf("+The second version of the body.") !== -1, "the body diff shows the new line", diffText.join(" | "));
  eq(textOf(diffBtn), "hide", "the control names what a second click does");
  fire(diffBtn, "click");
  eq(findClass(history, "version-diff-pane").filter((p) => p._children.length).length, 0, "the second click closes the pane");
  eq(textOf(diffBtn), "diff", "and restores the label");

  console.log("=== the share control ===");
  const share = findClass(issue, "share-link")[0];
  ok(!!share, "a detail offers a copy-link control");
  ctx.siteCustomization = null;
  global.__copied = null;
  fire(share, "click");
  await tick();
  eq(global.__copied, ctx.base + "#commit:" + short("d1") + "@gitmsg/pm", "with no published pages the in-app route is copied");
  eq(textOf(share), "Copied", "the control reports the copy");
  ctx.siteCustomization = { pages: "true", url: "https://example.com" };
  fire(share, "click");
  await tick();
  eq(global.__copied, "https://example.com/i/" + short("d1") + ".html", "with pages published the item page URL is copied");
  ctx.siteCustomization = { pages: "false", url: "https://example.com/" };
  fire(share, "click");
  await tick();
  eq(global.__copied, ctx.base + "#commit:" + short("d1") + "@gitmsg/pm", "pages off falls back to the in-app route");
  ctx.siteCustomization = null;

  console.log("=== the issue's relations, sub-issues and thread ===");
  const issueText = text(issue);
  ok(issueText.indexOf("Sub-issues (0 open, 1 closed)") !== -1, "the sub-issue section counts open and closed children", issueText);
  eq(findClass(issue, "pm-progress-label").map(textOf), ["1 closed of 1"], "the progress line reads closed of total");
  ok(findClass(issue, "pm-bar-fill")[0].getAttribute("style") === "width:100%", "the bar fills to the closed share");
  eq(findClass(issue, "pm-member").map((m) => textOf(findTag(m, "a")[0])), ["A child task"], "the child issue is listed by subject");
  ok(issueText.indexOf("Comments (1)") !== -1, "the thread section counts the comments", issueText);
  ok(issueText.indexOf("A comment on the issue") !== -1, "the comment body renders", issueText);
  eq(findClass(issue, "comment").map((n) => n.tagName), ["ARTICLE"], "the card of a thread comment is an article");

  console.log("=== the app tells the page entry which item has a generated page ===");
  const onIssue = (await GS.itemDetail(ctx, sha("f1"), "gitmsg/social"))[0];
  eq([issue.__hasPage, onIssue.__hasPage], [true, false], "an issue has a page, and a comment that names its original has none");

  console.log("=== a milestone lists its members ===");
  const milestone = (await GS.itemDetail(ctx, sha("d2"), "gitmsg/pm"))[0];
  await tick(60);
  const msText = text(milestone);
  ok(msText.indexOf("Linked Issues (1)") !== -1, "a milestone heads its member list with a count", msText);
  eq(findClass(milestone, "pm-member").map((m) => textOf(findTag(m, "a")[0])), ["A child task"], "the member issue is listed");
  eq(findClass(milestone, "pm-progress-label").map(textOf), ["1 closed of 1"], "the milestone carries the same progress line");

  console.log("=== a release lists its assets ===");
  const release = (await GS.itemDetail(ctx, sha("e1"), "gitmsg/release"))[0];
  await tick(60);
  const releaseHead = findTag(findClass(release, "card-head")[0], "h1")[0];
  eq(findTag(releaseHead, "a").map((a) => textOf(a) + "@" + a.getAttribute("href")), ["v1.2@#tag:v1.2"], "a release head links its tag page");
  eq(findTag(findClass(issue, "card-head")[0], "a").length, 0, "every other head stays text");
  const assets = findClass(release, "assets")[0];
  ok(!!assets, "a release detail carries an assets section");
  eq(findClass(assets, "asset-row").map((r) => textOf(r)),
    ["gitsocial-linux.tar.gz", "gitsocial-mac.tar.gz", "SHA256SUMS⏏ checksums", "sbom.json⏏ SBOM"],
    "each artifact, the checksum file and the SBOM get a row, the last two with a reference chip of the release glyph");
  eq(findClass(assets, "chip").map((c) => c.className), ["chip chip-ref", "chip chip-ref", "chip chip-prov chip-signed"], "the checksum and SBOM chips are references, the signature a provenance chip");
  eq(findClass(assets, "asset-row").map((r) => r.getAttribute("href")),
    ["https://example.com/dl/gitsocial-linux.tar.gz", "https://example.com/dl/gitsocial-mac.tar.gz", "https://example.com/dl/SHA256SUMS", "https://example.com/dl/sbom.json"],
    "a row with a resolvable URL is a link under the artifact base");
  ok(text(assets).indexOf("✓ signed ada@example.com") !== -1, "the signing identity is shown after its signed chip", text(assets));
  const analytics = (await GS.analyticsView(Object.assign({}, ctx, { walks: {} })))[0];
  ok(findClass(analytics, "chip").some((c) => textOf(c) === "latest v1.2.0"), "the analytics page names the latest release of latestReleaseLabel", text(analytics));
  const bare = GS.releaseCard({ commit: { hash: sha("e2"), short: short("e2"), authorTime: 1, refs: [] }, header: { type: "release", tag: "v9" }, content: "v9", effectiveTime: 1, author: "Ada" });
  ok(!!bare, "a release with no assets still renders its card");

  console.log("=== the tags page reads the tags artifact ===");
  // tagsCtx is a read context over the seeded objects with two tags and the given tags artifact.
  const tagsCtx = (doc) => Object.assign({}, ctx, { walks: {}, siteTags: doc, manifest: Promise.resolve({ "refs/heads/gitmsg/release": sha("e4"), "refs/tags/v1.2": sha("b2"), "refs/tags/v1.1": sha("b1") }) });
  const tagEntry = (name, id, count, prev) => ({ name, sha: sha(id), commit: sha(id), time: 1750000400, author: "Ada", email: "ada@example.com", prev, count });
  const tagRows = (nodes) => nodes.flatMap((n) => findClass(n, "card"));
  const tagsPage = await GS.tagsView(tagsCtx({ version: 1, tags: [tagEntry("v1.2", "b2", 3, "v1.1"), tagEntry("v1.1", "b1", 1)] }));
  eq(tagRows(tagsPage).map((r) => textOf(findClass(r, "subject")[0])), ["v1.2", "v1.1"], "the rows follow the artifact order");
  eq(tagRows(tagsPage).flatMap((r) => findClass(r, "chip")).length, 0, "the page paints before the release chips");
  ok(/Ada.*3 commits/.test(text(tagRows(tagsPage)[0])), "a covered tag shows its author, date and commit count", text(tagRows(tagsPage)[0]));
  await tick(60);
  const chip = findClass(tagRows(tagsPage)[0], "chip")[0];
  ok(chip && textOf(chip) === "release" && chip.getAttribute("href") === "#commit:" + sha("e1") + "@gitmsg/release", "a tag a release names links to the release", chip && chip.getAttribute("href"));
  eq(findClass(tagRows(tagsPage)[1], "chip").map((c) => c.getAttribute("href")), ["#commit:" + sha("e3") + "@gitmsg/release"], "a tag that a release with no type names links to that release (GSR.itemType)");
  const versionCtx = Object.assign(tagsCtx({ version: 1, tags: [tagEntry("1.2.0", "b2", 3, "v1.1"), tagEntry("v1.1", "b1", 1)] }), { manifest: Promise.resolve({ "refs/heads/gitmsg/release": sha("e4"), "refs/tags/1.2.0": sha("b2"), "refs/tags/v1.1": sha("b1") }) });
  const versionPage = await GS.tagsView(versionCtx);
  await tick(60);
  eq(tagRows(versionPage).map((r) => [textOf(findClass(r, "subject")[0])].concat(findClass(r, "chip").map((c) => c.getAttribute("href")))), [["1.2.0", "#commit:" + sha("e1") + "@gitmsg/release"], ["v1.1", "#commit:" + sha("e3") + "@gitmsg/release"]], "a tag that no release names links to the release of its version (GSR.versionOf)");
  const brokenPage = await GS.tagsView(tagsCtx({ version: 1, tags: [tagEntry("v1.2", "b2", 3, "v1.15"), tagEntry("v1.15", "b3", 2, "v1.1"), tagEntry("v1.1", "b1", 1)] }));
  await tick(60);
  eq(findClass(tagRows(brokenPage).find((r) => textOf(findClass(r, "subject")[0]) === "v1.15"), "chip").length, 0, "a tag that only a message of another type names gets no chip");
  ok(/Ada/.test(text(tagRows(brokenPage)[0])) && !/commits/.test(text(tagRows(brokenPage)[0])), "a count whose previous tag is not the next row is not shown", text(tagRows(brokenPage)[0]));
  const stalePage = await GS.tagsView(tagsCtx({ version: 1, tags: [tagEntry("v1.2", "b2", 3, "v1.1"), tagEntry("v1.1", "c1", 1)] }));
  ok(/Ada/.test(text(tagRows(stalePage)[0])) && !/commits/.test(text(tagRows(stalePage)[0])), "a partial artifact keeps the fresh author and date but no count", text(tagRows(stalePage)[0]));
  ok(!/Ada/.test(text(tagRows(stalePage)[1])), "a stale tags entry falls back to the bare row", text(tagRows(stalePage)[1]));

  console.log("=== the trailer list ===");
  const keys = (node) => findTag(node, "dt").map(textOf);
  const fresh = (await GS.itemDetail(ctx, sha("d1"), "gitmsg/pm"))[0];
  await tick(60);
  eq(keys(fresh).filter((k) => ["ext", "type", "state"].indexOf(k) !== -1), [], "the route's ext and type and the head's state stay out");
  eq(keys(fresh).indexOf("labels"), -1, "the labels ride the chip row under the meta line, so no field row repeats them");
  eq(keys(fresh), [], "the edited marker carries edits, so no row repeats it");
  eq(keys(release), [], "a release lists no row: its head, chips and assets section carry every field");
  eq(findClass(findClass(release, "detail-meta")[0], "chip-origin").map((a) => a.tagName + " " + textOf(a) + "@" + a.getAttribute("href")), ["A ↗ github@https://example.com/releases/9"],
    "the origin chip links to the imported item");

  console.log("=== the embedded context of a cross-repository reply ===");
  // f2 answers a post of another repository; its GitMsg-Ref carries the context the detail embeds.
  ctx.objects.set(sha("f2"), { type: "commit", body: enc.encode("tree " + sha("a1") + "\nparent " + sha("f1") + "\nauthor Ada <ada@example.com> 1750000550 +0000\n\nA reply across repositories\n\nGitMsg: v=\"0.1.0\" ext=\"social\" type=\"comment\" original=\"https://example.com/upstream#commit:" + short("d9") + "@gitmsg/social\"\nGitMsg-Ref: ext=\"social\"; type=\"post\"; author=\"Uma\"; email=\"uma@example.com\"; time=\"2026-01-02T03:04:05Z\"; ref=\"https://example.com/upstream#commit:" + short("d9") + "@gitmsg/social\"; v=\"0.1.0\"\n > the upstream post\n") });
  const embCtx = Object.assign({}, ctx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({ "refs/heads/gitmsg/social": sha("f2"), "refs/heads/gitmsg/pm": sha("ca") }) });
  const across = (await GS.itemDetail(embCtx, sha("f2"), "gitmsg/social"))[0];
  await tick(60);
  const from = findClass(across, "reply-quote-source")[0];
  eq(from ? findTag(from, "a").map((a) => textOf(a) + "@" + a.getAttribute("href")) : null, ["https://example.com/upstream@https://example.com/upstream"], "the embedded block links the repository it quotes from");

  const pagesOn = { base: "http://bucket.test/repo/", siteCustomization: { pages: "true", url: "https://example.com" } };
  eq([GS.shareURL(pagesOn, short("d1"), "gitmsg/pm", issue.__hasPage), GS.shareURL(pagesOn, short("f1"), "gitmsg/social", onIssue.__hasPage)],
    ["https://example.com/i/" + short("d1") + ".html", "http://bucket.test/repo/#commit:" + short("f1") + "@gitmsg/social"], "the copied link of an item with a page is its page, and that of an item with no page is its route");

  console.log("=== the page of a comment shows its parents, the comment with a mark, and its replies ===");
  const thread = [
    ["b1", { type: "post" }, "A post with a thread"], ["b2", { type: "comment", original: ref("b1", "social") }, "Comment A"],
    ["b3", { type: "comment", original: ref("b1", "social") }, "Comment B"], ["b4", { "reply-to": ref("b2", "social") }, "Reply A1"],
    ["b5", { "reply-to": ref("b2", "social") }, "Reply A2"], ["b6", { "reply-to": ref("b4", "social") }, "Reply A11"],
    ["b7", { "reply-to": ref("b5", "social") }, "Retracted reply"], ["b8", { "reply-to": ref("b7", "social") }, "Reply under the retracted one"],
    ["b9", { "reply-to": ref("b3", "social") }, "Reply B1"], ["ba", { type: "comment", original: ref("b2", "social") }, "A comment on comment A"],
    ["bb", { edits: ref("b7", "social"), original: ref("b1", "social"), retracted: "true" }, ""],
    ["bc", { type: "comment", original: ref("d1", "pm"), "reply-to": ref("f1", "social") }, "A reply on the thread of the issue"],
    ["bf", { type: "post" }, "A post with a long chain"],
  ];
  for (let i = 1; i <= 50; i++) thread.push(["7" + String(i).padStart(3, "0"), { type: "comment", original: ref("bf", "social"), "reply-to": i > 1 ? ref("7" + String(i - 1).padStart(3, "0"), "social") : "" }, "Chain reply " + i]);
  let tip = "f1";
  thread.forEach(([id, fields, message], i) => {
    const own = Object.assign({ ext: "social" }, fields);
    if (own["reply-to"] !== undefined && !own.type && !own.edits) Object.assign(own, { type: "comment", original: ref("b1", "social") });
    if (own["reply-to"] === "") delete own["reply-to"];
    commit(id, tip, 1750001000 + i * 10, message, own);
    tip = id;
  });
  ctx.objects.set(sha("bd"), { type: "commit", body: enc.encode("tree " + sha("a1") + "\nparent " + sha(tip) + "\nauthor Ada <ada@example.com> 1750001500 +0000\n\nA reply to a vanished reply\n\nGitMsg: v=\"0.1.0\" ext=\"social\" type=\"comment\" original=\"" + ref("bf", "social") + "\" reply-to=\"" + ref("0dead", "social") + "\"\nGitMsg-Ref: ext=\"social\"; type=\"comment\"; author=\"Uma\"; email=\"uma@example.com\"; time=\"2026-01-02T03:04:05Z\"; ref=\"" + ref("0dead", "social") + "\"; v=\"0.1.0\"\n > the vanished reply\n") });
  const threadCtx = Object.assign({}, ctx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({ "refs/heads/gitmsg/social": sha("bd"), "refs/heads/gitmsg/pm": sha("ca") }) });
  const pageOf = async (id) => { const node = (await GS.itemDetail(threadCtx, sha(id), "gitmsg/social"))[0]; await tick(80); return node; };
  // replyRows reads each row of the thread section: its text and its depth, the count of its rail guides.
  const replyRows = (node) => { const sec = findClass(node, "thread").find((t) => !t._cls.has("reply-context")); return sec ? elems(sec).slice(1).map((r) => findClass(r, "rail-guide").length + " " + text(findClass(r, "markdown")[0])) : []; };
  const headOf = (node) => { const sec = findClass(node, "thread").find((t) => !t._cls.has("reply-context")); return sec ? text(elems(findClass(sec, "thread-head")[0])[0]) : ""; };
  const commentA = await pageOf("b2");
  eq([headOf(commentA), replyRows(commentA)], ["Replies (5)", ["0 Reply A1", "1 Reply A11", "0 Reply A2", "0 Reply under the retracted one", "0 A comment on comment A"]],
    "the page of a comment lists each reply below it in two branches with the depth from it, no retracted reply, no other comment, under Replies");
  const focus = findClass(commentA, "detail-focus");
  eq([focus.length, focus.length && text(focus[0]).indexOf("Comment A") !== -1, focus.length && findClass(focus[0], "thread").length], [1, true, 0], "the comment of the page has the mark, and its parents and replies do not");
  eq(findClass(findClass(commentA, "reply-context")[0], "markdown").map(text), ["A post with a thread"], "its parent is above it");
  eq(replyRows(await pageOf("b5")), ["0 Reply under the retracted one"], "a reply under a retracted reply stays on the page of the comment above them");
  const post = await pageOf("b1");
  eq([headOf(post), findClass(post, "detail-focus").length], ["Comments (7)", 0], "the page of a post keeps its heading and has no mark");
  const onIssue2 = await pageOf("f1");
  eq([headOf(onIssue2), replyRows(onIssue2), findClass(findClass(onIssue2, "reply-context")[0], "markdown").map(text)], ["Replies (1)", ["0 A reply on the thread of the issue"], ["Cache the walkThe second version of the body."]],
    "the page of a comment on an issue lists its replies under the issue");
  eq(findClass(findClass(await pageOf("7050"), "reply-context")[0], "card").length, 50, "the page of a deep reply shows each of its 50 parents up to the post");
  const vanished = elems(findClass(await pageOf("bd"), "reply-context")[0]).slice(1).map((n) => (n._cls.has("reply-quote") ? "quote" : text(findClass(n, "markdown")[0])));
  eq(vanished, ["A post with a long chain", "quote"], "a parent that cannot be found shows its quote under the root of the thread");

  console.log("=== the text button of the headings of a page ===");
  const comments = await pageOf("b2");
  GS.setView([comments]);
  const buttons = () => findClass(comments, "cards-toggle");
  const sections = () => findClass(comments, "thread").map((t) => ["cards-compact", "cards-full"].filter((c) => t._cls.has(c)).join());
  const bodies = findClass(comments, "body-clamp");
  // The shim has no layout, so each body gets the size of a text of more than five lines, but the last one, which the page measures later.
  for (const b of bodies.slice(0, -1)) Object.assign(b, { scrollHeight: 800, clientHeight: 100 });
  await tick(60);
  const cut = () => bodies.map((b) => (b._cls.has("body-clamp") ? "cut" : "open"));
  const all = (state) => bodies.map(() => state);
  const read = () => buttons().map((b) => textOf(b) + " " + b.getAttribute("title"));
  global.getComputedStyle = () => ({ lineHeight: "20px" });
  eq([read(), cut()], [["↕ Show full text"], all("cut")], "the replies of a comment have the button, its parents have none, and each text starts cut");
  fire(findClass(comments, "body-clamp-toggle")[1], "click");
  eq(cut(), ["cut", "open"].concat(all("cut").slice(2)), "the chevron of a card opens its card only");
  fire(buttons()[0], "click");
  eq([read(), sections(), cut().slice(0, -1), localStorage.getItem("comments")], [["↕ Show one line"], ["", "cards-full"], ["cut"].concat(all("open").slice(2)), "full"], "one click opens each cut text of the replies, an open one included, the parents keep the excerpt, and the browser keeps the choice");
  Object.assign(bodies[bodies.length - 1], { scrollHeight: 800, clientHeight: 100 });
  await tick(60);
  eq([cut(), findClass(comments, "body-clamp-toggle").map((b) => b.getAttribute("title"))], [["cut"].concat(all("open").slice(1)), ["Show more"].concat(all("Show less").slice(1))], "a text that the page measures after the click opens too");
  fire(buttons()[0], "click");
  eq([read(), sections(), cut(), localStorage.getItem("comments")], [["↕ Show excerpts"], ["", "cards-compact"], all("cut"), "compact"], "the next click shows one line of each text");
  fire(buttons()[0], "click");
  eq([read(), sections(), cut(), localStorage.getItem("comments")], [["↕ Show full text"], ["", ""], all("cut"), "excerpts"], "the third click goes back to the excerpts");
  const list = GS.cardsHeading("timeline", GS.el("div", {}, []));
  fire(findClass(list, "cards-toggle")[0] || list, "click");
  eq([localStorage.getItem("cards"), localStorage.getItem("comments"), sections()], ["full", "excerpts", ["", ""]], "the button of a list changes the choice of the lists and not that of the comments");
  localStorage.removeItem("cards");
  eq(localStorage.getItem("cards"), null, "no click on a section changed the choice of the lists");
  localStorage.setItem("comments", "full");
  eq(findClass(await pageOf("b1"), "thread").map((t) => t._cls.has("cards-full")), [true], "the next page opens with the kept choice");
  eq(findClass(await pageOf("b2"), "thread").map((t) => t._cls.has("cards-full")), [false, true], "the parents of a comment keep the excerpt with the kept choice, so the comment stays near the top");
  localStorage.setItem("comments", "other");
  eq(findClass(await pageOf("b1"), "cards-toggle").map((b) => b.getAttribute("title")), ["Show full text"], "a value that the app does not know gives the excerpts");
  const kept = global.localStorage;
  global.localStorage = { getItem() { throw new Error("refused"); }, setItem() { throw new Error("refused"); }, removeItem() { throw new Error("refused"); } };
  fire(buttons()[0], "click");
  eq(sections(), ["", "cards-full"], "the button works in a browser that keeps nothing");
  eq(findClass(await pageOf("b1"), "cards-full").length, 1, "a section that comes later takes the level of the last click in such a browser");
  global.localStorage = kept;
  localStorage.removeItem("comments");
  GS.setView([]);

  console.log("=== an adopted copy's detail ===");
  const adopted = (await GS.itemDetail(ctx, sha("c9"), "gitmsg/pm"))[0];
  await tick(60);
  const meta = findClass(adopted, "detail-meta")[0];
  eq(findClass(meta, "author").map((n) => textOf(n) + " " + n.getAttribute("title")), [ADOPTED.expectAuthor + " alice@example.com"], "the edited copy names the original author and their email, not the editor's");
  eq(findClass(meta, "adopted").map(textOf), [ADOPTED.expectAdopted], "the detail names the repository it came from, as a row does");
  fire(findClass(adopted, "version-row")[1], "click");
  // A version click paints a new meta block, so the test reads it again.
  const when = findClass(findClass(adopted, "detail-meta")[0], "reltime").map((n) => n.getAttribute("title")).join();
  ok(when.startsWith("2025-01-"), "the detail shows the original time, not the copy's June commit", when);
  eq(keys(adopted).indexOf("adopts"), -1, "the meta row carries adopts, so no field row repeats it");

  console.log("=== a pull request's Changes section ===");
  // A two-commit code history: base ab holds notes.txt, head ac adds a line to it.
  const hexBytes = (h) => { const b = new Uint8Array(20); for (let i = 0; i < 20; i++) b[i] = parseInt(h.slice(i * 2, i * 2 + 2), 16); return b; };
  const blob = (id, s) => ctx.objects.set(sha(id), { type: "blob", body: enc.encode(s) });
  // tree seeds one git tree object from [mode, name, target id] entries.
  function tree(id, entries) {
    const parts = entries.flatMap(([mode, name, target]) => [enc.encode(mode + " " + name + "\0"), hexBytes(sha(target))]);
    const body = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let off = 0;
    for (const p of parts) { body.set(p, off); off += p.length; }
    ctx.objects.set(sha(id), { type: "tree", body });
  }
  blob("fa", "hello\n");
  blob("fb", "hello\nworld\n");
  tree("ta", [["100644", "notes.txt", "fa"]]);
  tree("tb", [["100644", "notes.txt", "fb"]]);
  const codeCommit = (id, parent, treeId, when, msg) => ctx.objects.set(sha(id), { type: "commit", body: enc.encode("tree " + sha(treeId) + (parent ? "\nparent " + sha(parent) : "") + "\nauthor Ada <ada@example.com> " + when + " +0000\n\n" + msg + "\n") });
  codeCommit("ab", null, "ta", 1750000000, "base");
  codeCommit("ac", "ab", "tb", 1750000100, "head");
  commit("aa", null, 1750001000, "Add world", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "#branch:feature", "head-tip": short("ac") });
  commit("ae", "aa", 1750001100, "From a fork", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "https://example.com/fork#branch:feature", "head-tip": short("ac") });
  commit("af", "ae", 1750001200, "A draft with no tips", { ext: "review", type: "pull-request", state: "open", draft: "true", base: "#branch:main", head: "#branch:feature" });
  const prCtx = Object.assign({}, ctx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("af"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac"),
  }) });
  const pr = (await GS.itemDetail(prCtx, sha("aa"), "gitmsg/review"))[0];
  await tick(80);
  const prDiff = findClass(pr, "diff-section")[0];
  ok(!!prDiff, "a PR whose tips resolve in the bucket gains a Changes section");
  eq(findClass(prDiff, "subject").map(textOf), ["Files changed (1)"], "the section counts the changed files");
  eq(findClass(prDiff, "diff-path").map(textOf), ["notes.txt"], "the changed file is listed by path");
  eq(findClass(prDiff, "diff-line").length, 0, "every file row starts collapsed");
  eq(textOf(findClass(prDiff, "expand-toggle")[0]), "⊞ Expand all", "the control offers to expand all");
  fire(findClass(prDiff, "diff-file-head")[0], "click");
  await tick(40);
  const prLines = findClass(prDiff, "diff-line").map((l) => textOf(findClass(l, "dl-sign")[0]) + textOf(findClass(l, "dl-text")[0]));
  ok(prLines.indexOf("+world") !== -1, "an opened row shows the added line", prLines.join(" | "));
  eq(findClass(prDiff, "caveat").map(textOf), [], "exact tips with a merge base carry no caveat chips");
  eq(findClass(prDiff, "notice").length, 0, "a resolved diff shows no notice");

  const fpr = (await GS.itemDetail(prCtx, sha("ae"), "gitmsg/review"))[0];
  await tick(80);
  const fSec = findClass(fpr, "diff-section")[0];
  ok(!!fSec && findClass(fSec, "notice").length === 1, "a foreign head keeps the section with one notice");
  ok(text(fSec).indexOf("not present in this bucket") !== -1, "the notice names the unresolved tips", text(fSec));
  eq(findClass(fSec, "diff-file").length, 0, "no file rows render under the notice");

  const dpr = (await GS.itemDetail(prCtx, sha("af"), "gitmsg/review"))[0];
  await tick(80);
  const dSec = findClass(dpr, "diff-section")[0];
  ok(!!dSec, "a PR with no recorded tips shows the section in place of a blank");
  ok(text(dSec).indexOf("records no base or head tip") !== -1, "the notice says the tips are not recorded", text(dSec));

  console.log("=== the reviewers of a pull request ===");
  commit("ba", "af", 1750001250, "Looks good", { ext: "review", type: "feedback", "pull-request": ref("aa", "review"), "review-state": "approved", file: "notes.txt", "new-line": "2" });
  commit("bb", "ba", 1750001260, "Past the hunk", { ext: "review", type: "feedback", "pull-request": ref("aa", "review"), file: "notes.txt", "new-line": "9" });
  commit("bc", "bb", 1750001270, "Use a constant here", { ext: "review", type: "feedback", "pull-request": ref("aa", "review"), file: "notes.txt", "new-line": "9", suggestion: "true" });
  commit("bd", "bc", 1750001280, "Needs work", { ext: "review", type: "feedback", original: ref("aa", "review"), "review-state": "changes-requested" });
  commit("be", "bd", 1750001290, "Rename it\n\n```suggestion\nconst x = 1\n```", { ext: "review", type: "feedback", "pull-request": ref("aa", "review"), file: "notes.txt", "new-line": "9", suggestion: "true" });
  const fbCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("be"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac"),
  }) });
  const reviewed = (await GS.itemDetail(fbCtx, sha("aa"), "gitmsg/review"))[0];
  await tick(80);
  eq(findClass(reviewed, "reviewer-chip").map((c) => c.tagName + " " + textOf(c) + " " + c.getAttribute("href")), ["A ✓ Ada · approved #/search/reviewer%3Aada%40example.com"],
    "a reviewer chip opens the reviewer search for the email");
  fire(findClass(findClass(reviewed, "diff-section")[0], "diff-file-head")[0], "click");
  await tick(40);
  const offscreen = findClass(reviewed, "diff-offscreen")[0];
  eq(offscreen ? findClass(offscreen, "chip").map((c) => c.tagName + " " + textOf(c) + "@" + c.getAttribute("href")) : null, ["SPAN suggestion@null", "A notes.txt:9@#file:notes.txt@feature:L9", "SPAN suggestion@null", "A notes.txt:9@#file:notes.txt@feature:L9", "A notes.txt:9@#file:notes.txt@feature:L9"],
    "the file chip of a feedback off the visible lines opens its line on the head branch");
  eq(offscreen ? findClass(offscreen, "suggestion-code").map(textOf) : null, ["const x = 1"], "a suggestion shows the code of its fence (GSR.suggestion)");
  ok(offscreen && text(offscreen).indexOf("Use a constant here") !== -1, "a suggestion with no suggestion fence shows its body, not code (GSR.suggestion)", offscreen && text(offscreen));
  eq(findClass(reviewed, "reviewer-chip").length, 1, "a feedback that names the pull request in original alone is no review of it (GSR.feedback)");
  commit("b7", "be", 1750001291, "Fold the range\n\n```suggestion\nconst y = 2\n```", { ext: "review", type: "feedback", "pull-request": ref("aa", "review"), file: "notes.txt", "new-line": "9", "new-line-end": "11", suggestion: "true" });
  commit("bf", "b7", 1750001292, "No type", { ext: "review", state: "open", reviewers: "carol@example.com", base: "#branch:main", head: "#branch:feature" });
  commit("b6", "bf", 1750001293, "Fine", { ext: "review", type: "feedback", "pull-request": ref("bf", "review"), "review-state": "approved" });
  const rangeCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("b6"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac"),
  }) });
  const ranged = (await GS.itemDetail(rangeCtx, sha("aa"), "gitmsg/review"))[0];
  await tick(80);
  fire(findClass(findClass(ranged, "diff-section")[0], "diff-file-head")[0], "click");
  await tick(40);
  ok(findClass(ranged, "suggestion-head").map(textOf).indexOf("applies to L9-11") !== -1, "the label of a suggestion block names the end of its range", findClass(ranged, "suggestion-head").map(textOf).join(" | "));
  const typelessPR = (await GS.itemDetail(rangeCtx, sha("bf"), "gitmsg/review"))[0];
  await tick(80);
  eq(findClass(typelessPR, "review-summary-line").map(text), ["1 approved · 0 changes requested · 1 pending"], "a pull request with no type has its Reviews section, with a declared reviewer with no review pending");
  const reviews = findClass(typelessPR, "review-summary")[0];
  eq([findClass(reviews, "feedback").length, findClass(reviews, "cards-toggle").length], [1, 1], "the Reviews section has the text button");
  commit("5d", "b6", 1750001296, "Nobody answered", { ext: "review", type: "pull-request", state: "open", reviewers: "carol@example.com", base: "#branch:main", head: "#branch:feature" });
  const askedCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({ "refs/heads/gitmsg/review": sha("5d"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac") }) });
  const asked = (await GS.itemDetail(askedCtx, sha("5d"), "gitmsg/review"))[0];
  await tick(80);
  eq(findClass(asked, "review-summary").map((r) => [findClass(r, "feedback").length, findClass(r, "cards-toggle").length]), [[0, 0]], "a Reviews section with no text has no text button");
  ok(text(typelessPR).indexOf("records no base or head tip") !== -1, "a pull request with no type has its Changes section", text(typelessPR));
  const FORK_REPO = "https://example.com/fork";
  commit("b5", "b6", 1750001294, "Fine from here", { ext: "review", type: "feedback", "pull-request": FORK_REPO + "#commit:" + short("5f") + "@gitmsg/review", "review-state": "approved" });
  const forkPulls = GS.forkPullItems({ version: 1, items: [{ sha: sha("5f"), author: "Eve", email: "eve@example.com", ts: 1750001400, header: 'GitMsg: v="0.1.0" ext="review" type="pull-request" state="open" base="#branch:main" head="#branch:feature"', subject: "From the fork", repo: FORK_REPO }] });
  const trustCtx = Object.assign({}, prCtx, { walks: { forkPulls: Promise.resolve(forkPulls) }, refMisses: new Set(), interactionCounts: undefined, manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("b5"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac"),
  }) });
  eq(((await GS.loadInteractionCounts(trustCtx)).get(short("5f")) || {}).approved, 1, "loadInteractionCounts counts the approval of a pull request of the fork area with the trusted repositories of reviewTrusted");
  const trustedDetail = (await GS.itemDetail(trustCtx, sha("5f"), "gitmsg/review"))[0];
  await tick(80);
  eq(findClass(trustedDetail, "review-summary-line").map(text), ["1 approved · 0 changes requested · 0 pendingready to merge"], "the detail of a pull request of the fork area counts its approval with the trusted repositories of reviewTrusted");

  console.log("=== the trailer rows link their refs ===");
  const ddLinks = (node) => findTag(findTag(node, "dl")[0], "dd").map((dd) => findTag(dd, "a").map((a) => a.getAttribute("href")).join(",") || textOf(dd));
  const flowLinks = (node) => findTag(findClass(findClass(node, "detail-meta")[0], "card-chips")[0], "a").map((a) => a.getAttribute("href"));
  eq(findTag(pr, "dt").map(textOf), [], "a pull request with its branches and tips has no field rows");
  eq(flowLinks(pr), ["#branch:feature", "#branch:main", "#commit:" + short("ac") + "@feature", "#commit:" + short("ab") + "@main"], "its branch pair links each branch log, then its tip pair, head first, each tip on its branch");
  eq(flowLinks(fpr), ["https://example.com/fork#branch:feature", "#branch:main", "#commit:" + short("ac") + "@", "#commit:" + short("ab") + "@main"], "a cross-repository head links to its URL, and its tip takes a branchless route");
  commit("7a", null, 1750000800, "The blocker", { ext: "pm", type: "issue", state: "open", blocks: ref("7b", "pm") });
  commit("7b", "7a", 1750000900, "The blocked", { ext: "pm", type: "issue", state: "open" });
  const linkCtx = Object.assign({}, ctx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({ "refs/heads/gitmsg/pm": sha("7b") }) });
  const blockedDetail = (await GS.itemDetail(linkCtx, sha("7b"), "gitmsg/pm"))[0];
  ok(chipTexts(blockedDetail).some((t) => t.startsWith("blocked by")), "an issue blocked only by an inverse link shows its blocked-by chip on the detail", chipTexts(blockedDetail).join(" | "));
  const dueDetail = (await GS.itemDetail(ctx, sha("d2"), "gitmsg/pm"))[0];
  eq(findClass(dueDetail, "chip-due").map((c) => c.tagName + " " + textOf(c)), ["SPAN due 2026-09-01"], "a due date is a chip of the detail's chip row, as text");
  eq(findTag(dueDetail, "dt").map(textOf).indexOf("due"), -1, "and not a field row");
  const fbd = (await GS.itemDetail(fbCtx, sha("ba"), "gitmsg/review"))[0];
  await tick(60);
  eq(keys(fbd), [], "a feedback lists no row: its verdict, anchor and pull request are chips");
  eq(findClass(findClass(findClass(fbd, "detail-meta")[0], "card-chips")[0], "chip").map((c) => textOf(c) + "@" + (c.getAttribute("href") || "")),
    ["approved@", "notes.txt:2@#file:notes.txt@feature:L2", "△ " + short("aa") + "@" + ref("aa", "review")], "its chip row holds the verdict, the anchor that opens its lines on the head branch, then the pull request");
  const labelRow = findClass(fresh, "card-chips")[0];
  eq(labelRow ? findClass(labelRow, "chip-label").map((a) => a.tagName + " " + textOf(a) + "@" + a.getAttribute("href")) : null, ["A kind/bug@#/search/label%3Akind%2Fbug"], "the label chip row links each label to the label search");

  commit("ad", "af", 1750001300, "Merged long ago", { ext: "review", type: "pull-request", state: "merged", base: "#branch:main", "merge-base": "0000abc", "merge-head": "0000def" });
  const mCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("ad"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("ac"),
  }) });
  const mpr = (await GS.itemDetail(mCtx, sha("ad"), "gitmsg/review"))[0];
  await tick(80);
  const mSec = findClass(mpr, "diff-section")[0];
  ok(!!mSec && text(mSec).indexOf("recorded merge range does not resolve") !== -1,
    "a merged PR with an unresolvable range says so, not that nothing was recorded", text(mSec));

  console.log("=== merged range resolves from the packs ===");
  // packIdx builds a v2 pack index over full shas, each at a fake offset.
  function packIdx(shas) {
    const sorted = shas.slice().sort(), n = sorted.length;
    const buf = new Uint8Array(8 + 1024 + n * 28 + 40);
    const dv = new DataView(buf.buffer);
    dv.setUint32(0, 0xff744f63); dv.setUint32(4, 2);
    for (let b = 0, i = 0; b < 256; b++) { while (i < n && parseInt(sorted[i].slice(0, 2), 16) <= b) i++; dv.setUint32(8 + b * 4, i); }
    sorted.forEach((s, i) => { buf.set(hexBytes(s), 1032 + i * 20); dv.setUint32(1032 + n * 24 + i * 4, 12 + i * 100); });
    return buf;
  }
  // idxFetch serves one pack index by Range and hands every other key to miss.
  const idxFetch = (name, buf, miss) => async (url, opts) => {
    if (!String(url).endsWith("objects/pack/" + name + ".idx")) return miss(url, opts);
    const m = /bytes=(\d+)-(\d*)/.exec((opts && opts.headers && opts.headers.Range) || "");
    const start = m ? Number(m[1]) : 0, end = m && m[2] ? Math.min(Number(m[2]) + 1, buf.length) : buf.length;
    const body = buf.slice(start, end);
    return { ok: true, status: 206, headers: { get: (h) => (h === "Content-Range" ? "bytes " + start + "-" + (end - 1) + "/" + buf.length : null) }, arrayBuffer: async () => body.buffer };
  };
  // A squash merge: 1a is the squash commit on main, 1b the head commit that survives in a pack and on no branch.
  codeCommit("1a", "ab", "tb", 1750000200, "Add world (squash)");
  codeCommit("1b", "ab", "tb", 1750000150, "head of the squashed branch");
  commit("1c", "ad", 1750001400, "Squash merged", { ext: "review", type: "pull-request", state: "merged", base: "#branch:main", "merge-base": short("ab"), "merge-head": short("1b") });
  const freshPacks = (names) => ({ names, packed: null, bases: new Map(), maps: new Map(), idx: new Map(), size: new Map(), windows: new Map(), hits: [] });
  const packCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), packs: freshPacks(["pack-1"]), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("1c"), "refs/heads/main": sha("1a"),
  }) });
  commit("3a", "f1", 1750001450, "A comment on the squash", { ext: "social", type: "comment", original: ref("1c", "review") });
  packCtx.manifest = Promise.resolve({ "refs/heads/gitmsg/review": sha("1c"), "refs/heads/main": sha("1a"), "refs/heads/gitmsg/social": sha("3a") });
  const miss = global.fetch;
  // The pack reads are slow, so the thread resolves before the changes.
  const idx = idxFetch("pack-1", packIdx([sha("1b")]), miss);
  global.fetch = async (...args) => { await tick(60); return idx(...args); };
  const ppr = (await GS.itemDetail(packCtx, sha("1c"), "gitmsg/review"))[0];
  for (let i = 0; i < 50 && !findClass(ppr, "thread").length; i++) await tick(20);
  ok(findClass(ppr, "thread").length === 1 && findClass(ppr, "diff-section").length === 0, "the thread lands before the changes resolve");
  ok(findClass(ppr, "changes-pending").length === 1 && findClass(findClass(ppr, "changes-pending")[0], "spinner").length === 1, "a spinner holds the Files changed slot while it loads");
  await tick(300);
  global.fetch = miss;
  const pSec = findClass(ppr, "diff-section")[0];
  ok(!!pSec && findClass(pSec, "notice").length === 0, "a merge head in a pack and on no branch resolves", pSec && text(pSec));
  ok(findClass(ppr, "changes-pending").length === 0, "the spinner goes when the section paints");
  eq(findClass(pSec, "diff-path").map(textOf), ["notes.txt"], "the squashed range lists its changed file");
  const order = ppr._children.map((c) => (c._cls && c._cls.has("diff-section")) ? "changes" : (c._cls && c._cls.has("thread")) ? "comments" : "").filter(Boolean);
  eq(order, ["changes", "comments"], "Files changed stays above Comments when the thread resolves first");
  console.log("=== changes follow the version picker ===");
  // The head branch grows by one commit between the versions: ab, ac (+world), then 1d (+again).
  blob("fc", "hello\nworld\nagain\n");
  tree("tc", [["100644", "notes.txt", "fc"]]);
  codeCommit("1d", "ac", "tc", 1750000250, "again");
  commit("1e", "1c", 1750001500, "Add world and again", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "#branch:feature", "head-tip": short("ac") });
  commit("1f", "1e", 1750001600, "Add world and again", { ext: "review", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "#branch:feature", "head-tip": short("1d"), edits: ref("1e", "review") });
  commit("2a", "1f", 1750001700, "Rebased since", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "#branch:feature", "head-tip": "0000abc" });
  commit("2b", "2a", 1750001800, "Rebased since", { ext: "review", state: "open", base: "#branch:main", "base-tip": short("ab"), head: "#branch:feature", "head-tip": short("1d"), edits: ref("2a", "review") });
  const vCtx = Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve({
    "refs/heads/gitmsg/review": sha("2b"), "refs/heads/main": sha("ab"), "refs/heads/feature": sha("1d"),
  }) });
  // openRows opens every collapsed file row of a section and returns its diff lines.
  const openRows = async (sec) => {
    for (const h of findClass(sec, "diff-file-head")) if (!h._cls.has("open")) fire(h, "click");
    await tick(40);
    return findClass(sec, "diff-line").map((l) => textOf(findClass(l, "dl-sign")[0]) + textOf(findClass(l, "dl-text")[0]));
  };
  const vpr = (await GS.itemDetail(vCtx, sha("1e"), "gitmsg/review"))[0];
  await tick(80);
  const vSections = () => findClass(vpr, "diff-section");
  ok(vSections().length === 1 && (await openRows(vSections()[0])).indexOf("+again") !== -1, "the first paint shows the latest version's range", (await openRows(vSections()[0] || GS.el("div"))).join(" | "));
  const vRows = findClass(vpr, "version-row");
  fire(vRows[1], "click");
  ok(findClass(vpr, "changes-pending").length === 1 && vSections().length === 0, "a selected version shows the spinner while its range loads");
  await tick(80);
  ok(vSections().length === 1, "selecting a version replaces the section, it does not add one", vSections().length);
  ok((await openRows(vSections()[0])).indexOf("+world") !== -1 && (await openRows(vSections()[0])).indexOf("+again") === -1, "the original shows its own range", (await openRows(vSections()[0])).join(" | "));
  fire(vRows[0], "click");
  await tick(80);
  ok((await openRows(vSections()[0])).indexOf("+again") !== -1, "selecting the current version brings its range back", (await openRows(vSections()[0])).join(" | "));

  console.log("=== absent version tips keep the notice ===");
  const apr = (await GS.itemDetail(vCtx, sha("2a"), "gitmsg/review"))[0];
  await tick(80);
  const aSections = () => findClass(apr, "diff-section");
  ok(aSections().length === 1 && findClass(aSections()[0], "notice").length === 0, "the latest version resolves", text(aSections()[0] || GS.el("div")));
  const aRows = findClass(apr, "version-row");
  fire(aRows[1], "click");
  await tick(80);
  ok(aSections().length === 1 && text(aSections()[0]).indexOf("not present in this bucket") !== -1, "a version whose head tip is in no branch, index or pack shows the notice", text(aSections()[0]));
  eq(findClass(aSections()[0], "diff-file").length, 0, "no file rows render under the notice");
  fire(aRows[0], "click");
  await tick(80);
  ok(findClass(aSections()[0], "notice").length === 0 && (await openRows(aSections()[0])).indexOf("+again") !== -1, "the other version still resolves", text(aSections()[0]));

  console.log("=== merged range resolves through the merged head ref ===");
  // A squash merge of a fork head: 2c is the squash commit on main, 2d the head commit that only the merged head ref reaches.
  codeCommit("2c", "ab", "tb", 1750000300, "Add world (squash)");
  codeCommit("2d", "ab", "tb", 1750000260, "head of the fork branch");
  commit("2e", "2b", 1750001900, "Squash merged from a fork", { ext: "review", type: "pull-request", state: "merged", base: "#branch:main", "merge-base": short("ab"), "merge-head": short("2d") });
  const refCtx = (extra) => Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), manifest: Promise.resolve(Object.assign({
    "refs/heads/gitmsg/review": sha("2e"), "refs/heads/main": sha("2c"),
  }, extra)) });
  const rpr = (await GS.itemDetail(refCtx({ ["refs/gitmsg/review/merged/" + short("2e")]: sha("2d") }), sha("2e"), "gitmsg/review"))[0];
  await tick(80);
  const rSec = findClass(rpr, "diff-section")[0];
  ok(!!rSec && findClass(rSec, "notice").length === 0, "a merge head that only the merged head ref reaches resolves", rSec && text(rSec));
  eq(findClass(rSec, "diff-path").map(textOf), ["notes.txt"], "the squashed fork range lists its changed file");
  const spr = (await GS.itemDetail(refCtx({ ["refs/gitmsg/review/merged/" + short("2e")]: sha("2c") }), sha("2e"), "gitmsg/review"))[0];
  await tick(80);
  ok(text(findClass(spr, "diff-section")[0]).indexOf("recorded merge range does not resolve") !== -1, "a ref whose sha is not the recorded merge head does not stand in for it", text(findClass(spr, "diff-section")[0]));

  console.log("=== merged range without the ref ===");
  // A merge commit keeps the head as its second parent, so the walk of main finds it without the ref.
  ctx.objects.set(sha("2f"), { type: "commit", body: enc.encode("tree " + sha("tb") + "\nparent " + sha("ab") + "\nparent " + sha("2d") + "\nauthor Ada <ada@example.com> 1750000300 +0000\n\nMerge the fork branch\n") });
  const wpr = (await GS.itemDetail(refCtx({ "refs/heads/main": sha("2f") }), sha("2e"), "gitmsg/review"))[0];
  await tick(80);
  const wSec = findClass(wpr, "diff-section")[0];
  ok(!!wSec && findClass(wSec, "notice").length === 0 && findClass(wSec, "diff-path").map(textOf).join() === "notes.txt", "a merged PR with no ref resolves through the walk as before", wSec && text(wSec));
  const npr = (await GS.itemDetail(refCtx({}), sha("2e"), "gitmsg/review"))[0];
  await tick(80);
  ok(text(findClass(npr, "diff-section")[0]).indexOf("recorded merge range does not resolve") !== -1, "a squash merge with no ref keeps the notice", text(findClass(npr, "diff-section")[0]));

  console.log("=== fork area absent ===");
  const noForks = Object.assign({}, prCtx, { walks: {}, refMisses: new Set() });
  eq((await GS.loadForkPulls(noForks)).length, 0, "no manifest reads as no fork pull requests");
  ok(text((await GS.itemDetail(noForks, sha("aa"), "gitmsg/review"))[0]).indexOf("Add world") !== -1, "the repository's own pull request still renders");
  ok(text((await GS.itemDetail(noForks, sha("99"), "gitmsg/review"))[0]).indexOf("Pull request not found.") !== -1, "an unknown hash says not found, with no error");

  console.log("=== fork head not in the area ===");
  // forkFetch serves one fork manifest and hands every other key to miss.
  const forkFetch = (doc, miss) => async (url, opts) => {
    if (!String(url).endsWith(".gitsocial/forks/manifest.json")) return miss(url, opts);
    const body = enc.encode(JSON.stringify(doc));
    return { ok: true, status: 200, headers: { get: () => null }, text: async () => JSON.stringify(doc), arrayBuffer: async () => body.buffer };
  };
  const forkHeader = 'GitMsg: v="0.1.0" ext="review" type="pull-request" state="open" base="https://example.com/upstream#branch:main" base-tip="' + short("ab") + '" head="#branch:feature" head-tip="' + short("ac") + '"';
  const forkEntry = (id, subject, extra) => Object.assign({ sha: sha(id), author: "Eve", email: "eve@example.com", ts: 1750002000, header: forkHeader, subject, repo: "https://example.com/fork" }, extra);
  const forkDoc = { version: 1, bytes: 0, items: [
    forkEntry("f5", "Pending head", { pending: true }),
    forkEntry("f6", "Too large head", { tooLarge: true }),
    forkEntry("f7", "Unreadable pack", { head: sha("f8"), pack: "pack-nope", packBytes: 1 }),
  ] };
  const forkCtx = () => Object.assign({}, prCtx, { walks: {}, refMisses: new Set(), packs: freshPacks([]) });
  // forkDetail renders one fork pull request's detail with the manifest served, and returns its text and Changes section.
  const forkDetail = async (id) => {
    const held = global.fetch;
    global.fetch = forkFetch(forkDoc, held);
    const node = (await GS.itemDetail(forkCtx(), sha(id), "gitmsg/review"))[0];
    await tick(80);
    global.fetch = held;
    return { node, text: text(node), section: findClass(node, "diff-section")[0] };
  };
  const pending = await forkDetail("f5");
  ok(pending.text.indexOf("Pending head") !== -1, "a pending entry shows the pull request from the manifest", pending.text.slice(0, 120));
  const forkChip = findClass(findClass(pending.node, "detail-meta")[0] || GS.el("div"), "chip").find((c) => textOf(c) === "⑂ fork");
  ok(!!forkChip, "the chip row under the meta line carries the fork chip");
  eq(forkChip ? forkChip.getAttribute("href") : null, "https://example.com/fork", "and links the fork URL");
  ok(!!pending.section && text(pending.section).indexOf(GS.FORK_DIFF_NOTICE.pending) !== -1, "a pending head gets its notice in place of the diff", pending.section && text(pending.section));
  const large = await forkDetail("f6");
  ok(!!large.section && text(large.section).indexOf(GS.FORK_DIFF_NOTICE.tooLarge) !== -1, "a too large head gets its notice in place of the diff", large.section && text(large.section));
  eq(findClass(large.section || GS.el("div"), "diff-file").length, 0, "no file rows render under the notice");

  console.log("=== fork pack unreadable ===");
  const unreadable = await forkDetail("f7");
  ok(unreadable.text.indexOf("Unreadable pack") !== -1, "the detail paints its subject", unreadable.text.slice(0, 120));
  ok(findClass(unreadable.node, "detail-meta").length === 1 && findClass(unreadable.node, "share-link").length === 1, "the meta row and the actions paint with it");
  ok(!!unreadable.section && text(unreadable.section).indexOf(GS.FORK_DIFF_NOTICE.unreadable) !== -1, "a pack that is not served gets the notice", unreadable.section && text(unreadable.section));

  console.log("=== the loading spinner ===");
  const sp = GS.spinner();
  ok(sp._cls.has("spinner") && sp.getAttribute("role") === "status" && sp.getAttribute("aria-label") === "Loading", "the spinner names itself to screen readers");
  const cd = (await GS.commitDetail(ctx, sha("d3"), ""))[0];
  await tick(60);
  ok(findClass(cd, "changes-pending").length === 0, "the pending spinner goes when the changes section paints", text(cd));
  ok(findClass(cd, "diff-section").length === 1, "the changes section stands in its place");
  // boomCtx refuses the tree read, so the changes producer fails after the base detail painted.
  const boomCtx = Object.assign({}, ctx, { objects: {
    has: (k) => { if (k === sha("a1")) throw new Error("no tree reads"); return ctx.objects.has(k); },
    get: (k) => ctx.objects.get(k), set: () => {}, delete: () => {},
  } });
  const cdBoom = (await GS.commitDetail(boomCtx, sha("d3"), ""))[0];
  ok(findClass(cdBoom, "changes-pending").length === 1 && findClass(cdBoom, "spinner").length === 1, "the spinner holds the changes section's place at first paint");
  await tick(60);
  ok(findClass(cdBoom, "changes-pending").length === 0 && findClass(cdBoom, "diff-section").length === 0, "a failed changes producer removes the spinner");
  const holdRoot = GS.el("div", {}, []);
  const hold = GS.el("div", { class: "changes-pending" }, [GS.spinner()]);
  holdRoot.append(hold);
  GS.enrichDetail(holdRoot, async () => null, (n) => { if (n) hold.replaceWith(n); else hold.remove(); });
  await tick(20);
  ok(findClass(holdRoot, "changes-pending").length === 0, "a null producer removes the spinner through its place");
  const paged = GS.pagedListView({ items: [], truncated: true }, () => {}, () => new Promise(() => {}))[0];
  const more = findClass(paged, "load-more")[0];
  fire(more, "click");
  const btnSp = findClass(more, "spinner")[0];
  ok(more.disabled === true && !!btnSp && btnSp.getAttribute("role") === "status" && btnSp.getAttribute("aria-label") === "Loading", "a busy button disables behind an announced spinner");

  console.log("=== the configuration page ===");
  document.body._cls = new Set();
  const config = (await GS.configView(ctx))[0];
  const prefRows = findClass(config, "pref-row").map(text);
  eq(prefRows, ["◐Themelight", "↔Layout widthfixed", "«Sidebar (desktop)expanded", "⇄Diff viewunified"], "each reader preference shows its current value");
  const prefBtns = findClass(config, "pref-btn");
  const clicked = [];
  for (const id of ["theme-toggle", "width-toggle", "nav-collapse", "nav-handle"]) document.getElementById(id).click = () => clicked.push(id);
  fire(prefBtns[0], "click");
  fire(prefBtns[1], "click");
  fire(prefBtns[2], "click");
  eq(clicked, ["theme-toggle", "width-toggle", "nav-collapse"], "a preference button drives the header control it mirrors");
  fire(prefBtns[3], "click");
  eq(localStorage.getItem("diffview"), "split", "the diff preference writes the same key the diff toggle does");
  eq(textOf(prefBtns[3]), "split", "and the button reports the new value");
  document.body._cls = new Set(["nav-collapsed"]);
  fire(prefBtns[2], "click");
  eq(clicked[3], "nav-handle", "a collapsed sidebar toggles through the handle instead");
  ok(text(config).indexOf("Repository configuration") !== -1, "the repository configuration section renders", text(config));
  eq(findClass(config, "config-ext-head").map(textOf), ["•social", "☐pm", "△review", "⏏release", "☞memo"], "every extension gets a config card");
  eq(findClass(config, "meta").map(textOf).filter((t) => t === "defaults").length, 5, "an extension with no pushed config reads as defaults");
  const accentCtx = Object.assign(GS.newContext("http://seeded/"), { siteCustomization: { accent: "red;background:url(https://example.test/x)", accentDark: "#0a7" } });
  const siteSection = findClass((await GS.configView(accentCtx))[0], "config-section").find((s) => text(s).indexOf("Site") === 0);
  const styled = (node, out) => { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c.hasAttribute("style")) out.push(c.getAttribute("style")); styled(c, out); } } return out; };
  eq([styled(siteSection), text(siteSection).indexOf("red;background:url(https://example.test/x)") !== -1], [["background:#0a7"], true], "an accent that is no hex color shows as text with no style, and a hex color gets its swatch");
  const tokenForkCtx = Object.assign(GS.newContext("http://seeded/"), { manifest: Promise.resolve({ "refs/gitmsg/core/forks/111111111111": sha("fa") }) });
  tokenForkCtx.objects.set(sha("fa"), { type: "commit", body: enc.encode("tree " + sha("a1") + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\nhttps://user:tok@example.com/team/fork.git\n") });
  const forkPage = (await GS.configView(tokenForkCtx))[0];
  const forkLinks = findTag(forkPage, "a").filter((a) => String(a.getAttribute("href")).indexOf("example.com/team/fork") !== -1);
  eq([forkLinks.map((a) => a.getAttribute("href")), text(forkPage).indexOf("tok") === -1], [["https://example.com/team/fork.git"], true], "a stored fork address shows with no user information, in its text and its link");
  eq([GSR.withoutUserInformation("https://user:tok@example.com/o/r"), GSR.withoutUserInformation("ssh://git@example.com/o/r"), GSR.withoutUserInformation("https://example.com?x=a@b/o/r"), GSR.withoutUserInformation("s3://key:tok@s3.example.com/b/r")], ["https://example.com/o/r", "ssh://git@example.com/o/r", "https://example.com?x=a@b/o/r", "s3://s3.example.com/b/r"], "withoutUserInformation removes the user information of a scheme:// URL other than an ssh one, as the Go function does");

  console.log("=== the tip rows of a pull request of the fork area ===");
  const forkRows = GS.trailerRows({ type: "pull-request", base: "https://example.com/team/app#branch:main", head: "#branch:feature", "merge-base": "b".repeat(12), "merge-head": "c".repeat(12) }, [], null, "https://example.com/fork/app");
  const tipHref = (key) => { const r = forkRows.find((x) => x.key === key); return r && r.value && r.value.getAttribute ? r.value.getAttribute("href") : ""; };
  eq([tipHref("merge-base"), tipHref("merge-head")], ["#commit:" + "b".repeat(12) + "@main", "#commit:" + "c".repeat(12) + "@main"], "the merge tips of a fork pull request link the base branch of this repository that its base names by URL");
  const forkPR = { base: "https://example.com/team/app#branch:main", head: "#branch:feature" };
  const oldLineRef = GS.feedbackFileRef({ file: "a.go", "old-line": "3" }, { base: "#branch:main", head: "#branch:feature" });
  const fbRows = GS.trailerRows({ type: "feedback", commit: "d".repeat(12), file: "a.go", "new-line": "3" }, [], forkPR, "https://example.com/fork/app");
  const fbHref = (key) => { const r = fbRows.find((x) => x.key === key); return r && r.value && r.value.getAttribute ? r.value.getAttribute("href") : ""; };
  eq([GS.feedbackFileRef({ file: "a.go", "new-line": "3" }, forkPR, "https://example.com/fork/app"), GS.feedbackFileRef({ file: "a.go", "old-line": "3" }, forkPR, "https://example.com/fork/app"), fbHref("commit"), !!oldLineRef],
    ["", oldLineRef, "#commit:" + "d".repeat(12) + "@", true], "a feedback of a fork pull request links no file or commit on a branch of this repository for a head in the fork, and its old lines on the base branch");

  console.log("=== the releases and memos tabs of the app read the type through the rule ===");
  const APP = require("../assets/gs-app.js");
  const { viewNode, setHash } = global.__shim;
  const tabCtx = Object.assign({}, ctx, { walks: {} });
  const subjects = () => findClass(viewNode, "subject").map(textOf);
  setHash("#/releases");
  await APP.route(tabCtx);
  await tick(60);
  eq(subjects().sort(), ["v1.1", "v1.2"], "the releases tab lists a release with no type and no message of another type");
  setHash("#/memos");
  await APP.route(tabCtx);
  await tick(60);
  eq(subjects(), ["A typeless memo", "A typed memo"], "the memos tab lists a memo with no type and no message of another type");

  console.log("=== the pull requests of one time, with a fork pull request, are in the order of the cache ===");
  commit("71", null, 1750000900, "Pull request 71", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", head: "#branch:a" });
  commit("73", "71", 1750000900, "Pull request 73", { ext: "review", type: "pull-request", state: "open", base: "#branch:main", head: "#branch:b" });
  const forkPull = { sha: sha("72"), author: "Bob", email: "bob@example.com", ts: 1750000900, subject: "Pull request 72", repo: "https://example.com/fork/app", head: "c",
    header: 'GitMsg: ext="review" v="0.1.0" type="pull-request" state="open" base="https://example.com/team/app#branch:main" head="#branch:c"' };
  const pullsCtx = Object.assign({}, ctx, { walks: { forkPulls: Promise.resolve(GS.forkPullItems({ version: 1, items: [forkPull] })) }, manifest: Promise.resolve({ "refs/heads/gitmsg/review": sha("73") }) });
  setHash("#/prs");
  await APP.route(pullsCtx);
  await tick(60);
  eq(subjects(), ["Pull request 73", "Pull request 72", "Pull request 71"], "the pull requests tab orders the pull requests of one time by the hash descending, a fork pull request among them");

  console.log("=== the mark of a checked signature on the item page and the commit page ===");
  const markCtx = Object.assign({}, ctx, { objects: new Map(), walks: {}, refMisses: new Set(), itemsIndex: {}, manifest: Promise.resolve({ "refs/heads/gitmsg/pm": sha("b3") }) });
  const signedCommit = (id, parent, when, who, message, fields) => {
    const header = "GitMsg: v=\"0.1.0\" " + Object.keys(fields).map((k) => k + "=\"" + fields[k] + "\"").join(" ");
    markCtx.objects.set(sha(id), { type: "commit", body: enc.encode("tree " + sha("a1") + (parent ? "\nparent " + sha(parent) : "") + "\nauthor " + who + " " + when + " +0000\n\n" + message + "\n\n" + header + "\n") });
  };
  signedCommit("b1", null, 1750001000, "Ann <ann@example.test>", "Marked issue\n\nThe first body.", { ext: "pm", type: "issue", state: "open" });
  signedCommit("b2", "b1", 1750001100, "Bob <bob@example.test>", "Marked issue\n\nThe second body.", { ext: "pm", state: "open", edits: ref("b1", "pm") });
  signedCommit("b3", "b2", 1750001200, "Carol <carol@example.test>", "Domain issue", { ext: "pm", type: "issue", state: "open" });
  const markCheck = (email, extra) => Object.assign({ by: "pusher@example.test", on: "2026-06-30", source: "forge_gpg", host: "forge.example", email }, extra || {});
  GS.setSiteChecks(new Map([[sha("b1"), markCheck("ann@example.test")], [sha("b2"), markCheck("bob@example.test")], [sha("b3"), markCheck("carol@example.test", { by: "", source: "dns", host: "" })]]));
  const firstClass = (n) => String(n.className || "").trim().split(/\s+/)[0];
  const markTexts = (node) => findClass(node, "mark").map((m) => [m.tagName, text(m), m.getAttribute("href"), m.getAttribute("title") === m.getAttribute("aria-label") ? m.getAttribute("title") : "another label"]);
  const plain = (email, by, host) => ["SPAN", "⚿", null, "Signed by " + email + " with a key from " + (host || "forge.example") + ". Checked by " + (by || "pusher@example.test") + " on 2026-06-30."];
  const markRows = (node) => findClass(node, "meta").map(text).filter((t) => t.startsWith("⚿"));
  const signedPage = (await GS.itemDetail(markCtx, sha("b1"), "gitmsg/pm"))[0];
  await tick(60);
  const pageMeta = findClass(findClass(signedPage, "detail-meta")[0], "meta")[0];
  eq([markTexts(pageMeta), text(findClass(pageMeta, "edited")[0])], [[plain("ann@example.test"), plain("bob@example.test")], "edited by Bob ⚿"], "the item page shows the author mark and the editor mark of the version that shows, each the glyph with its statement and no link");
  eq(markTexts(pageMeta).map((m) => "⚿ " + m[3]), markRows(signedPage), "the title of each mark of the item page is the text of its row");
  eq(markRows(signedPage), ["⚿ Signed by ann@example.test with a key from forge.example. Checked by pusher@example.test on 2026-06-30.", "⚿ Signed by bob@example.test with a key from forge.example. Checked by pusher@example.test on 2026-06-30."],
    "the item page has one row for each mark that shows, with the checker, the day and the host");
  const markHistory = findClass(signedPage, "version-history")[0];
  const historyRows = findClass(markHistory, "version-row");
  const rowMeta = (row) => elems(row)[0];
  eq(historyRows.map((row) => [elems(rowMeta(row)).map((n) => firstClass(n)).filter((c) => c === "author" || c === "mark" || c === "edited"), markTexts(rowMeta(row))]),
    [[["author", "edited"], [plain("bob@example.test")]], [["author", "mark"], [plain("ann@example.test")]]],
    "a history row of an edit of another person has the mark after the editor and not after the item author, and the first row after the author");
  fire(historyRows[1], "click");
  const firstMeta = findClass(findClass(signedPage, "detail-meta")[0], "meta")[0];
  eq([markTexts(firstMeta), markRows(signedPage)], [[plain("ann@example.test")], ["⚿ Signed by ann@example.test with a key from forge.example. Checked by pusher@example.test on 2026-06-30."]], "the item page with the original selected shows the marks of that version");
  const domainPage = (await GS.itemDetail(markCtx, sha("b3"), "gitmsg/pm"))[0];
  await tick(60);
  eq(markRows(domainPage), ["⚿ Signed by carol@example.test with a key from example.test. Checked by the pusher on 2026-06-30."], "a row of the domain source names the host of the email, and a record with no checker names the pusher");
  const commitPage = (await GS.commitDetail(markCtx, sha("b1"), "gitmsg/pm"))[0];
  eq([markTexts(findClass(commitPage, "detail-meta")[0]), markRows(commitPage)], [[plain("ann@example.test")], ["⚿ Signed by ann@example.test with a key from forge.example. Checked by pusher@example.test on 2026-06-30."]], "the commit page shows the mark of its commit, the glyph with its statement and no link, and its row");
  eq(markTexts(findClass(domainPage, "detail-meta")[0]), [plain("carol@example.test", "the pusher", "example.test")], "the statement of a mark of the domain source is the text of its row");
  const words = [signedPage, domainPage, commitPage].map((page) => findClass(page, "mark").map((m) => text(m) + " " + m.getAttribute("title") + " " + m.getAttribute("aria-label")).concat(markRows(page)).join(" ")).join(" ");
  ok(words.length > 0 && !/verified/i.test(words), "no text, title or label of a mark or of a row has the word verified", words);
  markCtx.objects.set(sha("b4"), { type: "commit", body: enc.encode("tree " + sha("a1") + "\nparent " + sha("b3") + "\nauthor Ann <ann@example.test> 1750001300 +0000\ncommitter GitHub <noreply@github.com> 1750001300 +0000\n\nMerge the branch\n") });
  const forgeStatement = "Signed by github.com. Checked by pusher@example.test on 2026-06-30.";
  GS.setSiteChecks(new Map([[sha("b4"), markCheck("", { source: "forge_signed", host: "github.com" })]]));
  const forgePage = (await GS.commitDetail(markCtx, sha("b4"), "gitmsg/pm"))[0];
  const forgeMeta = findClass(findClass(forgePage, "detail-meta")[0], "meta")[0];
  eq([elems(forgeMeta).map((n) => String(n.className)), markTexts(forgeMeta), findClass(forgeMeta, "mark").map((m) => m.getAttribute("role"))], [["author", "mark mark-forge", "reltime", "hash", "hash"], [["SPAN", "⚿", null, forgeStatement]], ["img"]],
    "the commit page of a commit that a forge signed shows the plain gray mark after the author, before the time, the hash and the parent, with the statement of the forge as the title and the label");
  eq([markRows(forgePage), text(forgeMeta).indexOf("ann@example.test")], [["⚿ " + forgeStatement], -1], "the commit page has the row of the gray mark, the text of its title, and its author line holds no email");
  signedCommit("b5", "b3", 1750001400, "Ann <ann@example.test>", "Issue edited on the forge", { ext: "pm", type: "issue", state: "open" });
  GS.setSiteChecks(new Map([[sha("b5"), markCheck("", { source: "forge_signed", host: "github.com" })]]));
  const itemCommitPage = (await GS.commitDetail(markCtx, sha("b5"), "gitmsg/pm"))[0];
  const forgeItem = GS.resolveItems([GS.parseCommit(sha("b5"), markCtx.objects.get(sha("b5")).body)])[0];
  eq([findClass(findClass(itemCommitPage, "detail-meta")[0], "mark").map((m) => String(m.className)), findClass(GS.timelineCard(Object.assign({}, forgeItem, { _ext: "pm" })), "mark").length],
    [["mark mark-forge"], 0], "the commit page of the commit of an item shows the gray mark of the forge as a commit, and the card of the item shows none");
  GS.setSiteChecks(new Map());

  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); console.log("\n" + pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
