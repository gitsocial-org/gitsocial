// unit_parity.js - reader-side half of the writer/reader parity invariant: the JS
// reader's subject/header extraction (gs-core.js cleanContent + parseGitmsg,
// the same code metaCommit feeds) must agree with the Go writer's subjectOf /
// extractHeaderLine on the shared pinned fixtures (parity_fixtures.json). The Go
// half (site_parity_test.go) asserts the identical expected values, so the two
// implementations are pinned against one ground truth on the hard cases: a
// gpgsig-bearing commit, a CRLF-line-ending commit, and the empty-subject
// "body starts with GitMsg: " case.
const fs = require("fs");
const path = require("path");
require("./shim.js");
require("../assets/icons.js");
const GS = require("../assets/gs-core.js");
require("../assets/gs-render.js");
const FIX = JSON.parse(fs.readFileSync(path.join(__dirname, "parity_fixtures.json"), "utf8"));
let pass = 0, fail = 0;
// findCls collects the element nodes under node that carry the class.
function findCls(node, cls, out) { out = out || []; if (node && node._cls && node._cls.has(cls)) out.push(node); for (const c of (node && node._children) || []) if (c && c.nodeType === 1) findCls(c, cls, out); return out; }
function eq(a, b, msg) { if (a === b) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }

// readerSubject mirrors the reader's subject derivation: cleanContent strips the
// trailer, the first line goes through subjectText, as itemSubject does.
function readerSubject(message) {
  const content = GS.cleanContent(message).trim();
  if (!content) return "";
  const nl = content.indexOf("\n");
  return GS.subjectText(nl < 0 ? content : content.slice(0, nl));
}

// splitCommitMessage mirrors the loose-object header/message split both the Go
// writer (parseBucketCommit) and the JS reader (parseCommit) perform: the body
// is everything after the first blank line.
function splitCommitMessage(commitText) {
  const i = commitText.indexOf("\n\n");
  return i < 0 ? "" : commitText.slice(i + 2);
}

console.log("=== parity invariant: message-level subject/header parity ===");
for (const c of FIX.messageCases) {
  eq(readerSubject(c.message), c.expectSubject, c.name + ": subject");
  // The reader parses relations from the GitMsg header line; parity means
  // parsing the Go-extracted line yields the same header map as parsing the
  // full message (extractHeaderLine picks that line, verbatim).
  const fromWhole = GS.parseGitmsg(c.message);
  const fromLine = c.expectHeader ? GS.parseGitmsg(c.expectHeader) : null;
  eq(JSON.stringify(fromWhole), JSON.stringify(fromLine), c.name + ": header line parses identically");
}

console.log("=== parity invariant: raw-object split parity (gpgsig / CRLF) ===");
for (const c of FIX.rawObjectCases) {
  const message = splitCommitMessage(c.commitText);
  eq(readerSubject(message), c.expectSubject, c.name + ": subject after header split");
  const fromWhole = GS.parseGitmsg(message);
  const fromLine = c.expectHeader ? GS.parseGitmsg(c.expectHeader) : null;
  eq(JSON.stringify(fromWhole), JSON.stringify(fromLine), c.name + ": header line parses identically");
  // The full parseCommit path (what the reader actually runs) must land the
  // same subject from the raw object body.
  const parsed = GS.parseCommit("0".repeat(40), Buffer.from(c.commitText, "utf8"));
  const nl = parsed.content.indexOf("\n");
  const subj = (nl < 0 ? parsed.content : parsed.content.slice(0, nl)).trim();
  eq(subj, c.expectSubject, c.name + ": parseCommit subject");
}

console.log("=== parity invariant: feedback card verdict + anchor chip ===");
for (const c of FIX.feedbackCards) {
  eq(GS.feedbackVerdict(c.header), c.expectVerdict, c.name + ": verdict");
  eq(GS.feedbackAnchorLabel(c.header), c.expectAnchor, c.name + ": anchor label");
  const fb = GS.feedbackCard({ commit: { hash: "a".repeat(40), short: "a".repeat(12), authorTime: 1750000000 }, header: c.header, content: "A note", author: "Ada" }, false, null);
  const want = [c.expectVerdict.replace("-", " "), c.expectSuggestion ? "suggestion" : "", c.expectAnchor].filter(Boolean);
  eq(findCls(findCls(fb, "card-chips")[0], "chip").map((n) => n.textContent).join("|"), want.join("|"), c.name + ": the chip row holds the verdict, then the anchor");
  eq(findCls(findCls(fb, "meta")[0], "chip").length, 0, c.name + ": the author line carries no chip");
}

console.log("=== parity invariant: the file route a feedback chip opens ===");
for (const c of FIX.feedbackFileRefs) {
  eq(GS.feedbackFileRef(c.header, c.pr), c.expectRef, c.name + ": file ref");
}

console.log("=== parity invariant: release head subject + version chip ===");
for (const c of FIX.releaseHeads) {
  const subject = GS.headSubject(c.header, "release", c.firstLine);
  eq(subject, c.expectSubject, c.name + ": subject");
  eq(GS.releaseVersionChip(c.header.version || "", subject), c.expectVersionChip, c.name + ": version chip");
}

console.log("=== parity invariant: detail head subject + chips ===");
const chipList = (chips) => chips.map((c) => (c.class || "") + "|" + c.label).join(",");
for (const c of FIX.detailHeads) {
  const subject = GS.headSubject(c.header, c.ext, c.firstLine);
  eq(subject, c.expectSubject, c.name + ": subject");
  eq(chipList(GS.headChips(c.header, c.ext, subject, c.retracted === true)), chipList(c.expectChips), c.name + ": head chips");
  const link = GS.headTagLink(c.header, subject, c.retracted === true);
  eq(link ? link.getAttribute("href") : "", c.expectHref || "", c.name + ": head link");
}

console.log("=== parity invariant: list and activity row head subject + chips ===");
for (const c of FIX.rowHeads) {
  const subject = GS.headSubject(c.header, c.ext, c.firstLine);
  eq(subject, c.expectSubject, c.name + ": subject");
  eq(chipList(GS.rowChips(c.header, c.ext, subject, c.retracted === true)), chipList(c.expectChips), c.name + ": row chips");
}

console.log("=== parity invariant: the chips of the meta line and of the chip row of a head ===");
if (!(FIX.pageHeadSlots || []).length || !(FIX.rowHeadSlots || []).length) { fail++; console.log("FAIL no head slot cases in parity fixtures"); }
for (const c of FIX.pageHeadSlots || []) {
  const s = GS.pageHeadChips(c.header, c.ext, c.head, c.retracted === true);
  eq(chipList(s.pills), chipList(c.expectMeta), "page " + c.name + ": meta line chips");
  eq(chipList(s.identity), chipList(c.expectRow), "page " + c.name + ": chip row chips");
}
for (const c of FIX.rowHeadSlots || []) {
  const s = GS.rowHeadChips(c.header, c.ext, c.head, c.retracted === true);
  eq(chipList(s.lead ? [s.lead] : []), chipList(c.expectMeta), "row " + c.name + ": meta line chips");
  eq(chipList(s.tail), chipList(c.expectRow), "row " + c.name + ": chip row chips");
}

console.log("=== parity invariant: the asset count a release row carries ===");
for (const c of FIX.treeIcons) {
  const key = GS.iconName(c.name, c.kind);
  eq(key, c.key, "tree icon key of " + c.name);
  eq(GS.iconColorClass(key), c.color, "tree icon color of " + c.name);
}
for (const c of FIX.releaseRows) {
  eq(GS.releaseAssetLabel(c.artifacts), c.expectLabel, c.name + ": asset label");
  const row = GS.releaseCard({ commit: { hash: "e".repeat(40), short: "e".repeat(12), authorTime: 1700000000 }, header: { type: "release", tag: "v1.0", artifacts: c.artifacts }, content: "v1.0", author: "unknown" });
  const chips = findCls(findCls(row, "card-chips")[0], "chip").map((n) => n.textContent);
  eq(chips.length ? chips[chips.length - 1] : "", c.expectLabel ? "⏏ " + c.expectLabel : "", c.name + ": the last chip of the row, the count after the release glyph");
  eq(findCls(row, "meta")[0].textContent.indexOf("asset"), -1, c.name + ": the author line carries no count");
}

console.log("=== parity invariant: the blocks a release body splits into ===");
// blockShape names a block the way site_parity_test.go compares it: its rows, else its lines.
const blockShape = (b) => (b.notes ? "notes:" + b.notes.map((n) => n.hash + " " + n.text).join("|") : "lines:" + b.lines.join("\n"));
for (const c of FIX.releaseNotes) {
  const got = GS.itemBodyBlocks(c.body, true).map(blockShape).join(" ~ ");
  const want = c.expect.map((b) => (b.notes ? blockShape(b) : "lines:" + b.lines.join("\n"))).join(" ~ ");
  eq(got, want, c.name + ": blocks");
}

console.log("=== parity invariant: the asset rows a release carries ===");
// rowShape names an asset row the way site_parity_test.go compares it.
const rowShape = (r) => r.name + "|" + (r.href || "") + "|" + (r.chip || "");
for (const c of FIX.releaseAssets) {
  const a = GS.releaseAssets(c.header);
  const extra = [];
  if (a.checksums) extra.push({ name: a.checksums.name, href: a.checksums.href, chip: "checksums" });
  if (a.sbom) extra.push({ name: a.sbom.name, href: a.sbom.href, chip: "SBOM" });
  eq(a.artifacts.map(rowShape).join(","), c.expectArtifacts.map(rowShape).join(","), c.name + ": artifact rows");
  eq(extra.map(rowShape).join(","), c.expectExtra.map(rowShape).join(","), c.name + ": checksum and SBOM rows");
  eq(a.signedBy, c.expectSignedBy, c.name + ": signing key");
}

console.log("=== parity invariant: the one card shape ===");
// slots names a rendered node's child classes in order, the form site_parity_test.go compares.
const slots = (node) => ((node && node._children) || []).filter((c) => c && c.nodeType === 1)
  .map((c) => String(c.className || "").trim().split(/\s+/)[0]).join(",");
for (const c of FIX.cardSkeleton.cases) {
  const it = {
    commit: { hash: "a".repeat(40), short: "a".repeat(12), authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000, refs: [] },
    header: c.header, content: c.firstLine, author: "Ada", effectiveTime: 1750000000,
    _ext: c.ext, _branch: "gitmsg/" + c.ext,
  };
  const row = GS.timelineCard(it);
  const head = (row._children || []).find((n) => n && n._cls && n._cls.has("card-head"));
  const meta = (row._children || []).find((n) => n && n._cls && n._cls.has("meta"));
  const metaSlots = slots(meta).split(",");
  const marker = metaSlots[metaSlots.length - 1] === "marker" ? meta._children.filter((n) => n && n.nodeType === 1).pop().textContent : "";
  eq(marker, c.expectMarker, c.name + ": the word that ends the author line");
  if (!c.expectHead.length) {
    eq(!!head, false, c.name + ": a body-only row carries no head");
    // The app clamps the body it shows whole, so only the avatar, the glyph and the author line are shared with the page's row.
    eq(slots(row).split(",").slice(0, 3).join(","), FIX.cardSkeleton.bodyOnlyParts.slice(0, 3).join(","), c.name + ": the avatar, the glyph, then the author line");
    continue;
  }
  eq(slots(head), c.expectHead.join(","), c.name + ": head slots");
  const got = slots(row).split(",");
  eq(got.join(","), FIX.cardSkeleton.parts.filter((p) => got.includes(p)).join(","), c.name + ": the parts it fills, in the fixture's order");
  // The app clamps all of the body, so its excerpt opens on the paragraph the static entry carries.
  if (c.expectExcerpt) eq(row._children.filter((n) => n && n._cls && n._cls.has("excerpt")).map((n) => n.textContent).join().trim().startsWith(c.expectExcerpt.replace(/\*\*/g, "")), true, c.name + ": the app's excerpt opens on the first paragraph");
}
// A card with a chip row and a body fills every part, so the full order shows.
const chipped = GS.prCard({
  commit: { hash: "b".repeat(40), short: "b".repeat(12), authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000, refs: [] },
  header: { type: "pull-request", state: "open", head: "feature", base: "trunk", labels: "kind/bug" },
  content: "Rework the walk\n\nThe walk stops at the first tip.", author: "Ada", effectiveTime: 1750000000,
});
eq(slots(chipped), FIX.cardSkeleton.parts.join(","), "a card that fills every part keeps the fixture's order");

console.log("=== parity invariant: the avatar of an author ===");
for (const c of FIX.avatars) {
  const node = GS.authorAvatar(c.author, c.email);
  eq(node.className + "|" + node.textContent, "avatar " + c.expectClass + "|" + c.expectInitials, c.name);
}

console.log("=== parity invariant: the avatar key of an email ===");
if (!FIX.avatarKeys || !FIX.avatarKeys.length) { fail++; console.log("FAIL no avatarKeys cases in parity fixtures"); }
for (const c of FIX.avatarKeys || []) eq(GS.avatarKey(c.email), c.expect, c.name);

console.log("=== parity invariant: an adopted copy's row ===");
{
  const adoptedText = (adopts) => (GS.metaRow({ commit: GS.indexCommit({ sha: "b".repeat(40), author: "Ada", email: "ada@example.com", ts: 1, message: "Copy" }), header: { type: "issue", adopts }, content: "Copy", author: "Ada", effectiveTime: 1 }, "gitmsg/pm")._children || []).filter((n) => n && n.nodeType === 1 && /adopted/.test(n.className)).map((n) => n.textContent).join("|");
  eq(adoptedText("https://forge.example/team/repo.git#commit:aaaaaaaaaaaa@gitmsg/pm"), "adopted from https://forge.example/team/repo", "the adopted bit names the repository of GSR.refKey");
  eq(adoptedText("https://forge.example/team/repo#commit:aaaaaaa@gitmsg/pm"), "", "an adopts field of a hash of 7 to 11 characters gives no adopted bit");
}
{
  const A = FIX.adopted;
  const sha = "a".repeat(40);
  const header = A.message.split("\n").find((l) => l.startsWith("GitMsg: "));
  const fromIndex = GS.metaCommit({ sha, author: A.committer, email: A.committerEmail, ts: 1750000000, header, subject: "Crash on startup", ...A.expectEntry });
  const fromBody = GS.indexCommit({ sha, author: A.committer, email: A.committerEmail, ts: 1750000000, message: A.message });
  for (const [name, c] of [["an index entry", fromIndex], ["a full message", fromBody]]) {
    eq(GS.effectiveTime(c, c.gitmsg), A.expectTime, name + ": the row shows the original time");
    const item = { commit: c, header: c.gitmsg, content: "Crash on startup", author: GS.effectiveAuthor(c, c.gitmsg), effectiveTime: GS.effectiveTime(c, c.gitmsg) };
    const row = GS.metaRow(item, "gitmsg/pm");
    const bits = (row._children || []).filter((n) => n && n.nodeType === 1);
    eq(bits.map((n) => String(n.className || "").split(/\s+/)[0]).join(","), A.expectBits.join(","), name + ": the row's bits");
    const text = (n) => n.textContent;
    eq(text(bits[0]), A.expectAuthor, name + ": the row names the original author");
    eq(text(bits[bits.length - 1]), A.expectAdopted, name + ": the adopted bit names the fork");
    const adopted = bits[bits.length - 1];
    eq(adopted.getAttribute("href"), A.expectHref, name + ": the adopted bit links the fork");
  }
  const plain = GS.indexCommit({ sha: "c".repeat(40), author: A.committer, email: A.committerEmail, ts: A.plainIssueTime, message: "A plain issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; v=\"0.1.0\"" });
  eq(GS.resolveItems([fromBody, plain]).map((it) => it.commit.hash[0]).join(","), "c,a", "a list sorts the copy by its original time, below a plain issue created after it");
}

console.log("=== parity invariant: the home section's row count ===");
eq(GS.HOME_ROWS, FIX.homeRows.limit, "the home section shows the fixture's row count");

console.log("=== parity invariant: the sidebar counts are the rows the app's lists open on ===");
{
  const live = FIX.itemCounts.items.filter((c) => !c.retracted).map((c, i) => {
    const header = {};
    if (c.type) header.type = c.type;
    if (c.state) header.state = c.state;
    if (c.origin) header["origin-url"] = c.origin;
    const hash = String(i).padStart(40, "0");
    return { ext: c.ext, commit: { hash, short: hash.slice(0, 12), authorName: "Ada", authorTime: c.ts, refs: [] }, header, content: c.subject, author: "Ada", effectiveTime: c.ts };
  });
  const of = (ext) => live.filter((it) => it.ext === ext);
  const cards = (nodes) => nodes.reduce((n, node) => n + findCls(node, "card").length, 0);
  const got = {
    issues: cards(GS.issuesBody(of("pm"), null)),
    milestones: cards(GS.milestonesBody(of("pm"))),
    sprints: cards(GS.sprintsBody(of("pm"))),
    prs: cards(GS.filteredListView(of("review").filter((it) => GS.laneType(it, "review") === "pull-request"), (it) => GS.prCard(it), "prs", GS.PR_STATES, "")),
    releases: of("release").filter((it) => GS.laneType(it, "release") === "release").length,
    memos: of("memo").length,
  };
  eq(JSON.stringify(got), JSON.stringify(FIX.itemCounts.expect), "the counts of counts.json are the rows each list opens on");
}

console.log("=== parity invariant: which files render as prose, and the MDX strip ===");
for (const c of FIX.markdownPaths) {
  eq(GS.isMarkdownPath(c.path), c.expectProse, c.name + ": renders as prose");
}
for (const c of FIX.mdxStrip) {
  eq(GS.stripMDX(c.source), c.expect, c.name);
}
for (const c of FIX.frontMatter) {
  eq(GS.stripFrontMatter(c.source), c.expect, c.name);
}

console.log("=== parity invariant: the lines of a list item ===");
// plainHTML writes a tree as its element names and its text, the code buttons left out.
const plainHTML = (n) => {
  if (n.nodeType === 3) return (n.nodeValue || "").replace(/\s+/g, " ");
  const tag = n.tagName.toLowerCase(), inner = Array.from(n.childNodes).map(plainHTML).join("");
  if (tag === "button") return "";
  if (tag === "div" || tag === "span") return inner;
  return "<" + tag + ">" + (tag === "input" || tag === "hr" ? "" : inner + "</" + tag + ">");
};
for (const c of FIX.lists) eq(plainHTML(GS.renderMarkdown(c.source)), c.expect, c.name);

console.log("=== parity invariant: the ::: admonition component ===");
for (const c of FIX.admonitions) {
  const root = GS.renderMarkdown(c.source);
  const boxes = findCls(root, "admonition");
  if (!c.expectClass) {
    eq(boxes.length, 0, c.name + ": a degraded opener builds no admonition");
  } else {
    eq(boxes.length, 1, c.name + ": one admonition");
    eq(boxes[0] && boxes[0].className, c.expectClass, c.name + ": the block's classes");
    const title = boxes[0] && boxes[0].children[0];
    eq(title && title.tagName.toLowerCase() + "." + title.className, "p.admonition-title", c.name + ": the title line leads");
    eq(title && title.textContent, c.expectTitle, c.name + ": the title text");
  }
  eq(root.textContent.includes(c.expectBodyHas), true, c.name + ": the body text stays visible");
}

console.log("=== parity invariant: the Files changed section of a pull request ===");
{
  const P = FIX.prDiff;
  eq(GS.DIFF_FILE_CAP, P.fileCap, "the file cap is the fixture's");
  for (const [status, letter] of Object.entries(P.statusLetters)) eq(GS.diffStatusLabel(status), letter, status + ": status letter");
  for (const c of P.hunkHeads) eq(GS.hunkHeadText(c), c.expect, c.name + ": hunk head");
  eq(JSON.stringify(GS.PR_DIFF_NOTICE), JSON.stringify(P.notices), "the notice wording is the fixture's");
  const notice = GS.prDiffNotice(P.notices.noTips);
  eq(notice.className, "diff-section", "the notice variant is a diff section");
  eq(notice._children.map((c) => c.className).join(","), P.noticeParts.join(","), "the notice variant's parts");
  eq(findCls(notice, "subject").map((n) => n.textContent).join(","), P.head, "the notice variant keeps the head");
  // Six entries keep the section from expanding its files, which would fetch.
  const entries = Array.from({ length: 6 }, (_, i) => ({ path: "f" + i + ".txt", status: i ? "modified" : "added" }));
  const section = GS.diffSection(null, entries, P.head, []);
  eq(findCls(section, "subject").map((n) => n.textContent).join(","), P.head + " (6)", "the head counts the files");
  const row = findCls(section, "diff-file-head")[0];
  const shared = (row._children || []).map((c) => String(c.className || "").split(/\s+/).find((t) => P.rowSlots.includes(t))).filter(Boolean);
  eq(shared.join(","), P.rowSlots.join(","), "a file row carries the shared slots in order");
  const linked = findCls(GS.diffSection(null, entries, P.head, [], null, null, "", { head: { commit: "a".repeat(40), branch: "trunk" }, base: { commit: "b".repeat(40), branch: "trunk" } }), "diff-file-head")[0];
  eq((linked._children || []).map((c) => String(c.className || "").split(/\s+/).find((t) => P.rowSlots.includes(t))).filter(Boolean).join(","), P.rowSlots.join(","), "a file row with a link carries the shared slots in order");
  eq([row, linked].map((r) => findCls(r, "diff-path").map((n) => n.tagName + "|" + n.className).join()).join(","), "SPAN|mono diff-path,A|mono diff-path", "a linked path differs from the path of the page in its tag alone");
  eq(findCls(row, "diff-status")[0].className + "|" + findCls(row, "diff-status")[0].textContent, "diff-status s-added|A", "the status slot carries its class and letter");
  for (const c of P.generated) eq(GS.isGeneratedFile(c.path, c.firstLine || ""), c.expect, c.name + ": generated");
  const gen = GS.diffSection(null, [{ path: "go.sum", status: "modified" }, { path: "main.go", status: "modified" }], P.head, []);
  const labels = findCls(gen, "diff-file-head").map((h) => findCls(h, "chip").map((n) => n.textContent).join(","));
  eq(labels.join("|"), P.generatedLabel + "|", "a generated file carries the label and a plain file none");
}

console.log("=== parity invariant: the name an unconfigured site takes ===");
for (const c of FIX.defaultTitles) {
  eq(GS.repoTitle(c.base), c.expectTitle, c.name + ": default title");
}

console.log("=== parity invariant: meta row author label ===");
for (const c of FIX.metaRow.authors) {
  eq(GS.authorLabel(c.author, c.email), c.expectLabel, c.name + ": label");
  const bit = GS.authorEl(c.author, c.email);
  eq(bit.tagName + "|" + bit.className + "|" + bit.textContent + "|" + (bit.getAttribute("title") || "") + "|" + (bit.getAttribute("href") || ""),
    (c.expectHref ? "A" : "SPAN") + "|author|" + c.expectLabel + "|" + c.expectTitle + "|" + c.expectHref, c.name + ": bit");
}
{
  // A comment of a thread takes the same author line, its hash opening the route the page links through the shell.
  const hash = FIX.metaRow.commentHashRoute.replace(/^#commit:|@.*$/g, "");
  const row = GS.metaRow({ commit: { hash, short: hash, authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 }, header: { type: "comment" }, author: "Ada", effectiveTime: 1750000000 }, "gitmsg/social");
  const bits = (row._children || []).filter((n) => n && n.nodeType === 1);
  eq(bits.map((n) => String(n.className || "").split(/\s+/)[0]).join(","), FIX.metaRow.bits.join(","), "a comment's author line: bits");
  eq(bits[2].getAttribute("href"), FIX.metaRow.commentHashRoute, "a comment's author line: the hash route");
}

const empties = Object.entries(GS.LIST_EMPTY).sort().map((e) => e.join("=")).join(",");
const fixtureEmpties = Object.entries(FIX.listEmpty).sort().map((e) => e.join("=")).join(",");
eq(empties, fixtureEmpties, "LIST_EMPTY matches the page layer's empty sentences");
const headings = Object.entries(GS.LIST_HEADINGS).sort().map((e) => e.join("=")).join(",");
const fixtureHeadings = Object.entries(FIX.listHeadings).sort().map((e) => e.join("=")).join(",");
eq(headings, fixtureHeadings, "LIST_HEADINGS matches the page layer's nav labels");

console.log("=== parity invariant: the tab title of a route ===");
for (const c of FIX.routeTitles) {
  const subject = c.ext ? GS.headSubject(c.header, c.ext, c.firstLine) : "";
  eq(GS.routeTitle(GS.parseRoute("#" + c.route), c.site, subject), c.expect, c.name + ": route title");
}

console.log("=== parity invariant: the row text of a body-only item ===");
for (const c of FIX.rowText) {
  eq(GS.subjectBody(GS.cleanContent(c.message))[0], c.expect, c.name + ": row text");
}

console.log("=== parity invariant: the link reference definitions and comments a raw content drops ===");
if (!(FIX.linkRefDefs || []).length) { fail++; console.log("FAIL no linkRefDefs cases in parity fixtures"); }
for (const c of FIX.linkRefDefs || []) eq(GS.stripLinkRefDefs(c.content), c.expect, "link ref defs: " + c.name);

console.log("=== parity invariant: the favicon href of a site config (sitePageIcons) ===");
if (!(FIX.faviconHrefs || []).length) { fail++; console.log("FAIL no faviconHrefs cases in parity fixtures"); }
for (const c of FIX.faviconHrefs || []) eq(GS.siteFaviconHref(c.base, c.favicon), c.expect, "favicon href: " + c.name);
if (!(FIX.itemPages || []).length) { fail++; console.log("FAIL no itemPages cases in parity fixtures"); }
for (const c of FIX.itemPages || []) eq(typeof GS.hasItemPage === "function" && GS.hasItemPage({ header: c.fields }, c.ext), c.expect, "item page: " + c.name);

console.log("=== parity invariant: the refs and mentions free text carries ===");
for (const c of FIX.refTokens) {
  const refs = findCls(GS.renderMarkdown(c.text), "hash").filter((a) => a.tagName === "A").map((a) => a.getAttribute("href"));
  eq(JSON.stringify(refs), JSON.stringify(c.expectRefs), c.name + ": refs");
  const mentions = Array.from(c.text.matchAll(GS.MENTION_RE), (m) => m[2]);
  eq(JSON.stringify(mentions), JSON.stringify(c.expectMentions), c.name + ": mentions");
}

console.log("=== parity invariant: the ref and URL anchors of a page body ===");
// anchors lists the A nodes under node in document order.
function anchors(node, out) { out = out || []; for (const c of (node && node._children) || []) if (c && c.nodeType === 1) { if (c.tagName === "A") out.push(c); anchors(c, out); } return out; }
for (const c of FIX.pageBodyRefs) {
  const all = anchors(GS.renderMarkdown(c.text));
  const refs = all.filter((a) => a._cls && a._cls.has("hash"));
  eq(JSON.stringify(refs.map((a) => a.getAttribute("href"))), JSON.stringify(c.expectRefs), c.name + ": refs");
  eq(refs.every((a) => a.textContent === a.getAttribute("href")), true, c.name + ": a ref anchor reads as its ref");
  const urls = all.filter((a) => !(a._cls && a._cls.has("hash")));
  eq(JSON.stringify(urls.map((a) => a.getAttribute("href"))), JSON.stringify(c.expectURLs), c.name + ": urls");
  eq(urls.every((a) => a.textContent === a.getAttribute("href")), true, c.name + ": a url anchor reads as its url");
}

console.log("=== parity invariant: the definition rows and the chip row of an item page ===");
// rowBits names a trailer value the way site_parity_test.go compares it: each anchor with its href and rel, each text node as text, the separators dropped.
function rowBits(value) {
  const nodes = typeof value === "string" ? [{ nodeType: 3, nodeValue: value }] : value.tagName === "A" ? [value] : value._children;
  return nodes.filter((n) => !(n.nodeType === 3 && n.nodeValue === ", "))
    .map((n) => (n.nodeType === 3 ? { text: n.nodeValue } : { text: n.textContent, href: n.getAttribute("href") || "", rel: n.getAttribute("rel") || "" }));
}
// chipShape names a chip the way site_parity_test.go compares it: kind, value class, word, glyph, label, link and rel, then each side of a branch pair.
const chipShape = (c) => [c.kind, c.class, c.word, c.glyph, c.text].map((v) => v || "").join("|") + "@" + (c.href || "") + (c.rel ? "[" + c.rel + "]" : "") + (c.parts || []).map((p) => "[" + p.text + "@" + (p.href || "") + "]").join("");
const metaRowShape = (rows) => rows.map((r) => r.key + "=" + r.bits.map((b) => b.text + "@" + (b.href || "") + (b.rel ? "[" + b.rel + "]" : "")).join("|")).join(";");
for (const c of FIX.itemPageMeta) {
  const rows = GS.trailerRows(c.header, c.ext === "release" ? GS.RELEASE_DETAIL_SKIP : [], null);
  eq(metaRowShape(rows.map((r) => ({ key: r.key, bits: rowBits(r.value) }))), metaRowShape(c.expectRows), c.name + ": rows");
  // The card and the detail render the chip row of itemChips.
  const chips = GS.itemChips(c.header, c.ext).map((d) => ({ kind: d.kind, class: d.class, word: d.word, glyph: d.icon, text: d.label, href: d.href, rel: d.rel, parts: d.parts && d.parts.map((p) => ({ text: p.label, href: p.href })) }));
  eq(chips.map(chipShape).join(","), (c.expectChips || []).map(chipShape).join(","), c.name + ": chips");
}

console.log("=== parity invariant: the class, glyph and text of each chip kind ===");
for (const c of FIX.chipKinds) {
  const row = c.source === "feedback"
    ? findCls(GS.feedbackCard({ commit: { hash: "a".repeat(40), short: "a".repeat(12), authorTime: 1750000000 }, header: c.header, content: "A note", author: "Ada" }, false, null), "chip")
    : GS.itemChips(c.header, c.ext).filter((d) => d.kind === c.kind).map(GS.chipEl);
  const chip = row.find((n) => n._cls.has(GS.chipClass({ kind: c.kind }).split(" ")[1]));
  eq(chip ? chip.className : "", c.class, c.name + ": class");
  eq(chip ? chip.textContent : "", c.label, c.name + ": text");
  eq(c.glyph ? (chip ? chip.textContent : "").split(" ").includes(c.glyph) : true, true, c.name + ": glyph");
}

console.log("=== parity invariant: the count chips of a card ===");
for (const c of FIX.countChips) {
  const at = (id, header, subject) => ({ commit: { hash: id.repeat(40), short: id.repeat(12), authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000, refs: [] }, header, content: subject, author: "Ada", effectiveTime: 1750000000 });
  const it = at("a", c.header, "Subject");
  const ref = "#commit:" + "a".repeat(12) + "@gitmsg/pm";
  const subs = Array.from({ length: c.sub }, (_, i) => at(String(i + 1), { type: "issue", state: "open", parent: ref }, "Sub " + i));
  const members = Array.from({ length: c.issues }, (_, i) => at(String(i + 5), { type: "issue", state: "open", [c.header.type]: ref }, "Member " + i));
  const counts = new Map([["a".repeat(12), c.counts]]);
  const type = c.header.type;
  const view = type === "issue" ? GS.issuesBody([it].concat(subs), counts) : type === "milestone" ? GS.milestonesBody([it].concat(members), counts) : type === "sprint" ? GS.sprintsBody([it].concat(members), counts) : [GS.releaseCard(it, c.counts)];
  const card = view.flatMap((n) => findCls(n, "card").concat(n._cls && n._cls.has("card") ? [n] : [])).find((n) => findCls(n, "subject").some((s) => s.textContent === (type === "release" ? c.header.tag : "Subject")));
  const row = card && findCls(card, "card-chips")[0];
  eq(row ? row._children.filter((n) => n && n.nodeType === 1).map((n) => n.textContent).join("|") : "", c.expectChips.join("|"), c.name);
}

console.log("=== parity invariant: the href of a markdown link ===");
{
  const L = FIX.markdownLinks;
  const mdctx = () => ({ branch: L.branch, dir: L.doc.slice(0, L.doc.lastIndexOf("/")), ctx: { base: L.base, filePages: { branch: L.branch, keys: L.pages } } });
  for (const c of L.cases) {
    const a = anchors(GS.renderMarkdown("[x](" + c.raw + ")", mdctx()))[0];
    eq(a ? a.getAttribute("href") || "" : null, c.expect, c.name + ": href");
  }
}

console.log("=== parity invariant: the src and the referrer policy of a markdown image ===");
for (const c of FIX.markdownImages) {
  const imgs = global.__shim.findTag(GS.renderMarkdown(c.source), "img").filter((n) => n.getAttribute("src") || n.getAttribute("referrerpolicy"));
  eq(imgs.map((n) => (n.getAttribute("src") || "") + "|" + (n.getAttribute("referrerpolicy") || "")).join(","), c.expect.join(","), c.name);
}

console.log("=== parity invariant: notification text ===");
for (const c of FIX.notificationTexts) {
  const got = GS.notificationText(c.type, c.actor, c.repo, c.subject, c.excerpt, c.phrase, c.glyph);
  eq(got.title, c.title, "notification title: " + c.name);
  eq(got.body, c.body, "notification body: " + c.name);
}
for (const c of FIX.typeGlyphs) eq(GS.typeGlyph({ header: { type: c.type, state: c.state } }, ""), c.glyph, "type glyph: " + c.type + " " + c.state);
for (const c of FIX.safeLines) eq(GS.safeLine(c.in, c.limit), c.out, "safe line: " + JSON.stringify(c.in));
for (const [kind, phrase] of Object.entries(FIX.newItemPhrases)) eq(GS.newItemPhrase(kind), phrase, "new item phrase: " + kind);

console.log("=== parity invariant: a Git LFS pointer (git.IsLFSPointer) ===");
if (!FIX.lfsPointers || !FIX.lfsPointers.length) { fail++; console.log("FAIL no lfsPointers cases in parity fixtures"); }
for (const c of FIX.lfsPointers || []) eq(GS.isLFSPointer(Buffer.from(c.text, "utf8")), c.expect, "lfs pointer: " + c.name);

console.log("=== parity invariant: a reference section only after the header (protocol.ParseMessage) ===");
{
  const up = "https://example.com/up#commit:" + "a".repeat(12) + "@gitmsg/social";
  const section = "GitMsg-Ref: ext=\"social\"; type=\"post\"; author=\"Uma\"; email=\"uma@example.com\"; time=\"2026-01-02T03:04:05Z\"; ref=\"" + up + "\"; v=\"0.1.0\"\n > the quoted post";
  const header = "GitMsg: ext=\"social\"; type=\"comment\"; original=\"" + up + "\"; adopts=\"" + up + "\"; v=\"0.1.0\"";
  const read = (message) => {
    const commit = GS.parseCommit("0".repeat(40), Buffer.from("tree " + "0".repeat(40) + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\n" + message, "utf8"));
    return { commit, quote: GS.parentQuote({ header: commit.gitmsg, commit }), embedded: GS.embeddedRefs(commit, commit.gitmsg), adopted: GS.adoptedOf(commit, commit.gitmsg) };
  };
  const before = read("A reply\n\n" + section + "\n\n" + header);
  eq(before.commit.refs.length, 0, "a section before the header: no reference");
  eq(before.quote, null, "a section before the header: no parent quote");
  eq(before.embedded.map((r) => r.author + "|" + r.quoted).join(","), "|", "a section before the header: no author and no quote of the original");
  eq(before.adopted, null, "a section before the header: no adopted author");
  eq(before.commit.content, "A reply\n\n" + section, "a section before the header: the lines stay in the content");
  const after = read("A reply\n\n" + header + "\n" + section);
  eq(after.commit.refs.length, 1, "a section after the header: one reference");
  eq(after.quote && after.quote.author + "|" + after.quote.quoted, "Uma|the quoted post", "a section after the header: the parent quote");
  eq(after.adopted && after.adopted.name, "Uma", "a section after the header: the adopted author");
  eq(after.commit.content, "A reply", "a section after the header: the content");
  const incomplete = read("A reply\n\n" + header + "\n" + section.replace(" author=\"Uma\";", ""));
  eq([incomplete.commit.refs.length, incomplete.quote, incomplete.adopted].join("|"), "0||", "a section with no author: no reference, no parent quote and no adopted author");
}

console.log("=== parity invariant: the three cases of the quote box (buildSiteQuote) ===");
if (!FIX.quoteBoxes || FIX.quoteBoxes.length !== 3) { fail++; console.log("FAIL no three quoteBoxes cases in parity fixtures"); }
for (const c of FIX.quoteBoxes || []) {
  const commit = GS.parseCommit("0".repeat(40), Buffer.from("tree " + "0".repeat(40) + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\n" + c.message, "utf8"));
  const item = { commit, header: commit.gitmsg, content: commit.content, author: "Ada", effectiveTime: 1750000000, _ext: "social" };
  const box = c.build === "card" ? findCls(GS.timelineCard(item), "reply-quote")[0] : c.build === "embedded" ? GS.embeddedQuotes(item)[0] : GS.missingParentQuote(item, item.header.original);
  if (!box) { fail++; console.log("FAIL " + c.name + ": no quote box"); continue; }
  const kids = box._children.filter((n) => n && n.nodeType === 1);
  const head = kids[0];
  const source = findCls(box, "reply-quote-source")[0];
  const body = findCls(box, "reply-quote-body")[0];
  eq(box.className.replace(/ clickable$/, ""), c.variant, c.name + ": the variant");
  eq(box._cls.has("clickable") && (box._handlers.click || []).length === 1, c.click, c.name + ": a click opens the original");
  eq(head && head.className, c.headClass, c.name + ": the head class");
  eq(head && head._children.filter((n) => n && n.nodeType === 1).map((n) => String(n.className).split(" ")[0]).join(","), c.head.join(","), c.name + ": the head bits");
  eq(source ? source.textContent : "", c.source, c.name + ": the source line");
  const sourceLink = source && source._children.find((n) => n && n.tagName === "A");
  eq(sourceLink ? sourceLink.getAttribute("href") : "", c.sourceHref, c.name + ": the link of the source line");
  eq(body && body.className.replace(/ body-clamp$/, ""), c.bodyClass, c.name + ": the body class");
  eq(body && body.textContent, c.body, c.name + ": the body");
}

console.log("=== parity invariant: the author line of a raw commit reads as git log reads it ===");
if (!FIX.authorIdents || !FIX.authorIdents.length) { fail++; console.log("FAIL no authorIdents cases in parity fixtures"); }
for (const c of FIX.authorIdents || []) {
  const body = "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n" + c.lines.map((l) => "author " + l + "\n").join("") + "committer C <c@c.example> 1700000001 +0000\n\nmsg\n";
  const got = GS.parseCommit("a".repeat(40), new TextEncoder().encode(body));
  eq([got.authorName, got.authorEmail, got.authorTime].join("|"), [c.expectName, c.expectEmail, c.expectTime].join("|"), c.name);
}

console.log("=== parity invariant: an author label and an adopted bit show no verified glyph ===");
if (!FIX.authorLabels || !FIX.authorLabels.labels.length || !FIX.authorLabels.adopted.length) { fail++; console.log("FAIL no authorLabels cases in parity fixtures"); }
for (const c of (FIX.authorLabels && FIX.authorLabels.labels) || []) eq(GS.authorLabel(c.author, c.email), c.expectLabel, c.name);
for (const c of (FIX.authorLabels && FIX.authorLabels.adopted) || []) {
  const row = GS.metaRow({ commit: GS.indexCommit({ sha: "b".repeat(40), author: "Ada", email: "ada@example.com", ts: 1, message: "Copy" }), header: { type: "issue", adopts: c.adopts }, content: "Copy", author: "Ada", effectiveTime: 1 }, "gitmsg/pm");
  eq((row._children || []).filter((n) => n && n.nodeType === 1 && /adopted/.test(n.className)).map((n) => n.textContent).join("|"), c.expectText, c.name);
}

// The marks: the app gives the pinned marks of each item from the pinned artifact on the pinned day (TestParityMarks).
const MARKS = FIX.marks || { commits: [], items: [] };
if (!MARKS.commits.length || !MARKS.items.length) { fail++; console.log("FAIL no marks in parity fixtures"); }
try {
  const markedCommits = MARKS.commits.map((c) => GS.indexCommit({ sha: c.sha, author: c.author, email: c.email, ts: c.time, message: c.message })).reverse();
  const checks = GS.markChecks(MARKS.artifact, MARKS.today);
  const markedItems = GS.resolveItems(markedCommits, false, (hash) => checks.get(hash) || null);
  const emailOf = (check) => (check ? check.email : "");
  for (const c of MARKS.items) {
    const it = markedItems.find((i) => i.commit.hash === c.first);
    eq(it ? [emailOf(it.marks.author), emailOf(it.marks.editor), emailOf(it.marks.adopter)].join("|") : "no item", [c.author, c.editor, c.adopter].join("|"), "marks: " + c.name);
  }
  GS.setSiteChecks(checks);
  for (const c of MARKS.commits) {
    const commit = markedCommits.find((m) => m.hash === c.sha);
    const gray = GS.forgeCheck(commit);
    eq((gray ? gray.host : "") + "|" + (!!GS.commitCheck(commit) && !!gray), (c.forgeSigned || "") + "|false", "the gray check of the commit: " + c.name);
  }
  GS.setSiteChecks(new Map());
} catch (e) { fail++; console.log("FAIL marks:", e.message); }

console.log("\n" + pass + " passed, " + fail + " failed");
process.exit(fail ? 1 : 0);
