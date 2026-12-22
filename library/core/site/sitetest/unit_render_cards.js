// unit_render_cards.js - shim-rendered units for the card vocabulary:
// the chip row a header produces, the per-extension card dispatch, the avatar,
// the reply quote block, and the paged and auto-scrolling list wrappers.
require("./shim.js");
require("../assets/icons.js");
const GS = require("../assets/gs-render.js");
const { textOf, findTag } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }
function fire(node, ev, props) { for (const fn of (node && node._handlers && node._handlers[ev]) || []) fn(Object.assign({ preventDefault() {}, stopPropagation() {}, key: "", button: 0, target: { closest() { return null; } } }, props || {})); }
const chipText = (node) => findClass(node, "chip").map(textOf);
const elems = (node) => ((node && node._children) || []).filter((c) => c && c.nodeType === 1);
const firstClass = (node) => String(node.className || "").trim().split(/\s+/)[0];
const H = (s) => (s.repeat(12)).slice(0, 12);
const sha40 = (s) => (s.repeat(40)).slice(0, 40);
function item(short, header, content, refs) {
  return {
    commit: { hash: sha40(short), short: H(short), authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000, refs: refs || [] },
    header: header || {}, content: content || "", author: "Ada", effectiveTime: 1750000000,
  };
}

console.log("=== header chips ===");
const rich = GS.prCard(item("a", {
  type: "pull-request", state: "open", head: "feature", base: "trunk",
  assignees: "ada@example.com, bob", labels: "priority/high,kind/bug,status/review", due: "2026-09-01",
}, "Add the reader"));
const richChips = chipText(rich);
ok(richChips.indexOf("☛ ada") !== -1, "an assignee chip shows the email local part", richChips.join(" | "));
ok(richChips.indexOf("☛ bob") !== -1, "an assignee without an @ is shown whole", richChips.join(" | "));
ok(richChips.indexOf("high") !== -1, "a priority label becomes its own chip", richChips.join(" | "));
ok(richChips.indexOf("kind/bug") !== -1, "a scoped label chip keeps its scope", richChips.join(" | "));
ok(richChips.indexOf("status/review") === -1, "a status label stays off the chip row", richChips.join(" | "));
ok(richChips.indexOf("due 2026-09-01") !== -1, "a due date becomes a chip", richChips.join(" | "));
ok(richChips.indexOf("⎇ feature → trunk") !== -1, "a pull request card names its head and base after the branch glyph", richChips.join(" | "));
eq(findClass(rich, "chip-priority")[0].className.indexOf("prio-high") !== -1, true, "the priority chip carries its level class");
const chipHref = (cls) => findClass(rich, cls).map((c) => c.tagName + " " + textOf(c) + " " + c.getAttribute("href"));
eq(chipHref("chip-assignee"), ["A ☛ ada #/search/assignee%3Aada%40example.com", "A ☛ bob #/search/assignee%3Abob"], "an assignee chip opens the assignee search for the full email");
eq(chipHref("chip-label"), ["A kind/bug #/search/label%3Akind%2Fbug"], "a label chip opens the label search for the scoped label");
eq(chipHref("chip-priority"), ["A high #/search/label%3Apriority%2Fhigh"], "a priority chip searches its priority label");
eq(findClass(rich, "chip-due").map((c) => c.tagName), ["SPAN"], "a due chip stays text");

// markerOf reads the word that ends a card's author line, or "" when the line ends on another bit.
const markerOf = (node) => { const last = elems(findClass(node, "meta")[0]).pop(); return last && last._cls.has("marker") ? textOf(last) : ""; };
const marked = GS.memoCard(item("b", { type: "memo", retracted: "true", "origin-platform": "github", "origin-url": "https://example.com/1" }, "Memo"));
eq(markerOf(marked), "retracted", "retracted is worded at the end of the author line");
eq(chipText(findClass(marked, "meta")[0]), [], "the marker is a plain bit, not a chip");
eq(chipText(findClass(marked, "card-head")[0]), [], "the head holds the subject alone");
eq(chipText(findClass(marked, "card-chips")[0]), ["↗ github"], "and the chip row carries the origin badge");
const deadComment = GS.timelineCard(Object.assign(item("z", { type: "comment", retracted: "true" }, "Gone"), { _ext: "social" }));
eq(markerOf(deadComment), "retracted", "a body-only card ends its author line with the marker too");
const closedIssue = GS.timelineCard(Object.assign(item("y", { type: "issue", state: "closed" }, "Closed one"), { _ext: "pm" }));
eq([markerOf(closedIssue), chipText(findClass(closedIssue, "card-head")[0])], ["closed", []], "a state other than open is worded on the author line, off the head");
eq(markerOf(GS.timelineCard(Object.assign(item("y", { type: "issue", state: "open" }, "Open one"), { _ext: "pm" }))), "", "an open item words no state");
eq(markerOf(GS.prCard(item("y", { type: "pull-request", state: "open", draft: "true" }, "Drafted"))), "draft", "a draft pull request words its marker");
eq([markerOf(GS.prCard(item("y", { type: "pull-request", state: "closed", draft: "true" }, "Closed draft"))), markerOf(GS.prCard(item("y", { type: "pull-request", state: "merged", draft: "true" }, "Merged draft")))], ["closed", "merged"], "a closed or merged pull request that kept draft words its state through GSR.isDraft");
const editedClosed = GS.timelineCard(Object.assign(item("y", { type: "issue", state: "closed" }, "Closed one"), { _ext: "pm", edited: true }));
eq([markerOf(editedClosed), findClass(editedClosed, "edited").length], ["closed", 0], "the state word stands in for the edited marker");
eq(findClass(marked, "chip-origin")[0].getAttribute("title"), "https://example.com/1", "the origin chip links its upstream URL in the title");
eq(chipText(GS.memoCard(item("c", { type: "memo", "origin-author-email": "49699333+dependabot[bot]@users.noreply.github.com", "origin-author-name": "dependabot[bot]" }, "Bump"))).indexOf("⚙ bot") !== -1, true, "an automation author gets a bot chip");
eq(chipText(GS.memoCard(item("d", { type: "memo", "origin-author-email": "ada@example.com", "origin-author-name": "Ada" }, "Note"))).indexOf("⚙ bot"), -1, "a human origin author gets no bot chip");

console.log("=== the counts lead the chip row, as chips ===");
const counted = GS.prCard(item("e", { type: "pull-request", state: "open", head: "feature", base: "trunk", labels: "kind/bug" }, "Counted"), { approved: 2, changesRequested: 1, comments: 4, reposts: 3, quotes: 1 });
const countsOf = (node) => findClass(node, "count").map(textOf);
eq(countsOf(counted), ["↩ 4", "↻ 3", "❞ 1", "✓ 2", "✗ 1"], "comments, reposts, quotes and reviews each give an icon and a number");
eq(findClass(counted, "count").map((c) => c.className), ["chip count chip-count", "chip count chip-count", "chip count chip-count", "chip count chip-count review-ok", "chip count chip-count review-no"], "each count is a chip of the count kind, the review ones marked by verdict");
eq(elems(findClass(counted, "card-chips")[0]).map(textOf), ["↩ 4", "↻ 3", "❞ 1", "✓ 2", "✗ 1", "⎇ feature → trunk", "kind/bug"], "the counts lead the chip row, then the branch pair, then the labels");
eq(findClass(counted, "card-counts").length, 0, "the counts have no row of their own");
eq(elems(counted).map(firstClass), ["avatar", "type-glyph", "meta", "card-chips", "card-head"], "the chip row follows the author line, the title after it");
const versioned = GS.releaseCard(item("w", { type: "release", tag: "v1.0", version: "1.0.1", artifacts: "one.tar.gz" }, "Ship it"));
eq([chipText(findClass(versioned, "card-chips")[0]), chipText(findClass(versioned, "card-head")[0])], [["v1.0.1", "⏏ 1 asset"], []], "a release's version chip leads its chip row, off the title line");
const parent = GS.issuesBody([item("a", { type: "issue", state: "open", labels: "kind/bug" }, "Parent"), item("b", { type: "issue", state: "open", parent: "#commit:" + H("a") + "@gitmsg/pm" }, "Child")], new Map([[H("a"), { comments: 1 }]]))[0];
eq(chipText(findClass(findClass(parent, "card").find((c) => textOf(findClass(c, "subject")[0]) === "Parent"), "card-chips")[0]), ["☐ 1 sub", "↩ 1", "kind/bug"], "the sub-issue count leads the chip row, before the counts");
const chipCounts = (body) => findClass(body, "filter-chip").map(textOf);
eq(chipCounts(GS.milestonesBody([item("m", { type: "milestone", state: "canceled" }, "v1"), item("n", { type: "milestone", state: "cancel" }, "v2"), item("o", { type: "milestone", state: "open" }, "v3")])[0]), ["All 3", "Open 1", "Closed 0", "Cancelled 2"], "the milestone filter counts each spelling of the canceled state through GSR.isCanceled");
eq(chipCounts(GS.sprintsBody([item("m", { type: "sprint", state: "planned" }, "S1"), item("n", { type: "sprint", state: "active" }, "S2"), item("o", { type: "sprint" }, "S3"), item("p", { type: "sprint", state: "cancel" }, "S4")])[0]), ["All 4", "Open 3", "Completed 0", "Cancelled 1"], "the sprint filter counts planned, active and no state as open through GSR.isOpen");
const groupMarkers = (body) => findClass(body, "card").map((c) => textOf(findClass(c, "subject")[0]) + " " + markerOf(c));
eq(groupMarkers(GS.milestonesBody([item("m", { type: "milestone" }, "v1"), item("n", { type: "milestone", state: "open" }, "v2")])[0]).sort(), ["v1 ", "v2 "], "a milestone card words no state for no state and open, through GSR.itemState");
eq(groupMarkers(GS.sprintsBody([item("m", { type: "sprint" }, "S1"), item("n", { type: "sprint", state: "planned" }, "S2"), item("o", { type: "sprint", state: "active" }, "S3")])[0]).sort(), ["S1 ", "S2 ", "S3 active"], "a sprint card words no state for no state and planned");
const canceledGlyph = findClass(GS.timelineCard(Object.assign(item("q", { type: "issue", state: "cancel" }, "Dropped"), { _ext: "pm" })), "type-glyph")[0];
ok(canceledGlyph && canceledGlyph._cls.has("tg-closed"), "the glyph of a canceled item is tinted closed through GSR.isCanceled", canceledGlyph && canceledGlyph.className);
const blockedList = GS.issuesBody([item("a", { type: "issue", state: "open", blocks: "#commit:" + H("b") + "@gitmsg/pm" }, "Blocker"), item("b", { type: "issue", state: "open" }, "Blocked")])[0];
ok(chipText(findClass(blockedList, "card").find((c) => textOf(findClass(c, "subject")[0]) === "Blocked")).some((t) => t.startsWith("blocked by")), "an issue card blocked only by an inverse link shows its blocked-by chip");
eq(countsOf(GS.prCard(item("e", { type: "pull-request", state: "open" }, "Quiet"), { approved: 0, comments: 0 })), [], "a count of zero gives no chip");
eq(findClass(GS.timelineCard(Object.assign(item("e", { type: "issue", state: "open" }, "Uncounted"), { _ext: "pm" })), "card-chips").length, 0, "a card with no count and no chip has no row");
eq(countsOf(GS.timelineCard(Object.assign(item("e", { type: "post" }, "Counted post"), { _ext: "social" }), { comments: 2 })), ["↩ 2"], "a post carries its comment count");

console.log("=== a pull request card links its branches and its stack ===");
const anchorsOf = (node) => findTag(node, "a").map((a) => textOf(a) + "@" + a.getAttribute("href"));
const stacked = GS.prCard(item("f", { type: "pull-request", state: "open", head: "#branch:feature", base: "#branch:trunk", "depends-on": "#commit:" + H("e") + "@gitmsg/review" }, "Stacked"));
const flow = findClass(stacked, "chip").find((c) => textOf(c).indexOf("→") !== -1);
eq(textOf(flow), "⎇ feature → trunk", "the branch chip names the head and the base after the branch glyph");
eq(anchorsOf(flow), ["feature@#branch:feature", "trunk@#branch:trunk"], "each side links to its branch log");
eq(findClass(stacked, "chip").filter((c) => textOf(c) === "△ stacked").map((c) => c.tagName + "@" + c.getAttribute("href")), ["A@#commit:" + H("e") + "@gitmsg/review"], "the stacked chip opens the pull request it depends on");
const forked = GS.prCard(item("g", { type: "pull-request", state: "open", head: "https://example.com/fork#branch:feature", base: "#branch:trunk" }, "From a fork"));
const forkFlow = findClass(forked, "chip").find((c) => textOf(c).indexOf("→") !== -1);
eq(anchorsOf(forkFlow), ["example.com/fork:feature@https://example.com/fork#branch:feature", "trunk@#branch:trunk"], "a fork head reads owner/repo:branch and links to its URL as written");
eq(findTag(forkFlow, "a")[0].getAttribute("title"), "https://example.com/fork#branch:feature", "the fork head carries the full field as its title");
eq(elems(findClass(stacked, "card-chips")[0]).map(textOf).slice(0, 2), ["⎇ feature → trunk", "△ stacked"], "the branch pair leads the chip row, the stacked chip after it");

console.log("=== a card caps each relation at three chips, and names a target from a loaded index ===");
const many = "#commit:" + ["a", "b", "c", "d", "e"].map(H).join("@gitmsg/pm, #commit:") + "@gitmsg/pm";
const capped = GS.prCard(item("h", { type: "pull-request", state: "open", closes: many }, "Closes five"));
eq(chipText(findClass(capped, "card-chips")[0]), ["closes ☐ " + H("a"), "closes ☐ " + H("b"), "closes ☐ " + H("c"), "+2"], "a card shows three closed issues by short hash, then a +n chip");
eq(findClass(capped, "chip").filter((c) => textOf(c) === "+2").map((c) => c.getAttribute("href")), ["#commit:" + sha40("h") + "@gitmsg/review"], "the +n chip opens the page");
eq(GS.itemChips({ type: "pull-request", closes: many }, "review").length, 5, "a page shows every relation chip");
GS.setRefContext({ itemsIndex: { pm: { items: [
  { sha: sha40("k"), header: 'GitMsg: ext="pm"; edits="#commit:' + H("a") + '@gitmsg/pm"; v="0.1.0"', subject: "Fix the **walk**, edited" },
  { sha: sha40("a"), header: 'GitMsg: ext="pm"; type="issue"; v="0.1.0"', subject: "Fix the walk" },
  { sha: sha40("e"), header: 'GitMsg: ext="pm"; edits="#commit:' + H("d") + '@gitmsg/pm"; v="0.1.0"', subject: "Sprint 1, edited" },
  { sha: sha40("d"), header: 'GitMsg: ext="pm"; type="sprint"; v="0.1.0"', subject: "Sprint 1" },
] } } });
eq(chipText(findClass(GS.timelineCard(Object.assign(item("c", { type: "comment", original: "#commit:" + H("d") + "@gitmsg/pm" }, "On the sprint"), { _ext: "social" })), "card-chips")[0]), ["◷ Sprint 1, edited"], "a reference to a sprint takes the glyph of its type from the index, through an edit that names no type");
eq(chipText(findClass(GS.prCard(item("h", { type: "pull-request", state: "open", closes: "#commit:" + H("a") + "@gitmsg/pm, #commit:" + H("b") + "@gitmsg/pm" }, "Closes two")), "card-chips")[0]), ["closes ☐ Fix the walk, edited", "closes ☐ " + H("b")], "a loaded index names its target by the subject of its newest version, and a missing entry shows the short hash");
eq(findClass(GS.renderCommitBody("Plan the work\n\nRefs: #commit:" + H("d") + "@gitmsg/pm"), "chip-trailer").map(textOf), ["refs ◷ Sprint 1, edited"], "a trailer to a sprint takes the glyph of its type and its subject, as a header relation does");
GS.setRefContext(null);

const trailers = findClass(GS.renderCommitBody("Fix the walk\n\nCloses: #commit:" + H("a") + "@gitmsg/pm\nRefs: https://example.com/9"), "chip-trailer");
eq(trailers.map((c) => c.className + "|" + textOf(c) + "@" + c.getAttribute("href")), ["chip chip-ref chip-trailer|closes ☐ " + H("a") + "@#commit:" + H("a") + "@gitmsg/pm", "chip chip-ref chip-trailer|refs ☐ https://example.com/9@https://example.com/9"], "a git trailer is a reference chip with the issue glyph");
const GSR = require("../assets/gs-resolve.js"), TA = "#commit:" + H("a") + "@gitmsg/pm", TB = "#commit:" + H("b") + "@gitmsg/pm";
eq(GSR.splitTrailers("Fix the walk\n\nBody\n\nSigned-off-by: Ada <ada@example.com>\nCloses: " + TA), { text: "Fix the walk\n\nBody\n\nSigned-off-by: Ada <ada@example.com>", trailers: [{ key: "Closes", value: TA }] }, "the text of GSR.splitTrailers keeps a footer line that is no trailer and loses the trailer line");
eq(GSR.splitTrailers("Fix the walk\n\nBody\n\nCloses:\nRefs: " + TB).text, "Fix the walk\n\nBody\n\nCloses:", "a key with no value stays in the text");
eq(GSR.splitTrailers("Fix the walk\n\nBody\n\nSee the plan"), { text: "Fix the walk\n\nBody\n\nSee the plan", trailers: [] }, "a message with no trailer is its own text");
const signed = GS.renderCommitBody("Fix the walk\n\nBody\n\nSigned-off-by: Ada <ada@example.com>\nCloses: " + TA);
eq([findClass(signed, "chip-trailer").length, textOf(signed).includes("Signed-off-by: Ada"), textOf(signed).includes("Closes:")], [1, true, false], "the body shows a chip for the trailer, and its text keeps the other footer line");
eq(findClass(GS.renderCommitBody("Fix the walk\r\n\r\nCloses: " + TA + "\r\nRefs: " + TB + "\r\n"), "chip-trailer").length, 2, "a CRLF message shows a chip for each trailer of GSR.splitTrailers");
const tile = findClass(GS.boardBody([item("a", { type: "issue", state: "open", labels: "priority/high,kind/bug", assignees: "ada@example.com" }, "Tile")], { columns: [{ name: "Open", filter: "state:open" }] }), "tile-labels")[0];
eq(findClass(tile, "chip").map((c) => c.className + "|" + textOf(c) + "@" + c.getAttribute("href")), ["chip chip-facet chip-priority prio-high|high@#/search/label%3Apriority%2Fhigh", "chip chip-facet chip-assignee|☛ ada@#/search/assignee%3Aada%40example.com", "chip chip-facet chip-label|kind/bug@#/search/label%3Akind%2Fbug"], "a board tile labels itself with the facet chips, each linked to its search");

console.log("=== a release row counts its assets in its chip row ===");
const metaBits = (node) => textOf(findClass(node, "meta")[0]).split(" · ");
const shipped = GS.releaseCard(item("r", { type: "release", tag: "v1.0", version: "1.0", artifacts: "linux.tar.gz, mac.tar.gz" }, "Ship it"));
eq(metaBits(shipped).length, 3, "the release row's author line ends on its hash");
eq(chipText(findClass(shipped, "card-chips")[0]), ["⏏ 2 assets"], "the count is a chip of the chip row, after the release glyph");
eq(chipText(findClass(GS.releaseCard(item("s", { type: "release", tag: "v1.1", artifacts: "one.tar.gz" }, "Ship one")), "card-chips")[0]), ["⏏ 1 asset"], "one artifact reads singular");
eq(findClass(GS.releaseCard(item("t", { type: "release", tag: "v1.2" }, "Ship none")), "card-chips").length, 0, "a release naming no artifact has no chip row");
eq(findClass(GS.memoCard(item("u", { type: "memo" }, "A memo")), "hash").length, 1, "every other row keeps its hash");

console.log("=== a release head names its version with one v ===");
eq([GS.headSubject({ type: "release", version: "v1.0.0" }, "release", "x"), GS.headSubject({ type: "release", version: "1.0.0" }, "release", "x"), GS.headSubject({ type: "release", version: "banana" }, "release", "x")],
  ["v1.0.0", "v1.0.0", "banana"], "headSubject labels the version of a release with no tag through GSR.versionLabel, and adds no second v");
eq([GS.releaseVersionChip("v1.0.0", "release-1"), GS.releaseVersionChip("1.0.0", "release-1"), GS.releaseVersionChip("1.0.0", "v1.0.0"), GS.releaseVersionChip("v1.0.0", "v1.0.0"), GS.releaseVersionChip("", "v1.0.0")],
  ["v1.0.0", "v1.0.0", "", "", ""], "releaseVersionChip labels the version with one v, and none when the head names it");

console.log("=== a row's type glyph takes its class from the item type ===");
const FIX = JSON.parse(require("fs").readFileSync(require("path").join(__dirname, "parity_fixtures.json"), "utf8"));
for (const c of FIX.rowGlyphs) {
  const it = Object.assign(item("g", c.header || {}, "A row"), { _ext: c.ext, _branch: "gitmsg/" + c.ext });
  it.commit.gitmsg = c.header && Object.assign({ ext: c.ext, v: "1" }, c.header);
  const row = (c.ext === "memo" ? GS.memoCard : GS.timelineCard)(it);
  const g = findClass(row, "type-glyph")[0];
  if (!c.expectClass) { eq(!!g, false, c.name); continue; }
  eq(Array.from(g._cls).filter((x) => x !== "type-glyph"), [c.expectClass], c.name + ": glyph class");
  eq(g.getAttribute("title"), c.expectTitle, c.name + ": glyph title");
}

console.log("=== a sidebar count is exact under a thousand and compact above ===");
for (const [n, want] of [[999, "999"], [1000, "1K"], [1234, "1.2K"], [12322, "12.3K"], [999999, "1M"], [1200000, "1.2M"]]) {
  eq(GS.compactCount(n), want, n + " reads " + want);
}

console.log("=== card dispatch and navigation ===");
const branchOf = (node) => (findClass(node, "subject")[0].getAttribute("href") || "").split("@")[1];
eq(branchOf(GS.timelineCard(Object.assign(item("1", { type: "issue", state: "open" }, "An issue"), { _ext: "pm" }))), "gitmsg/pm", "a pm item routes to the pm branch");
eq(branchOf(GS.timelineCard(Object.assign(item("2", { type: "pull-request", state: "open" }, "A PR"), { _ext: "review" }))), "gitmsg/review", "a review item routes to the review branch");
eq(branchOf(GS.timelineCard(Object.assign(item("3", { type: "release", tag: "v1.2" }, "v1.2"), { _ext: "release" }))), "gitmsg/release", "a release item routes to the release branch");
eq(branchOf(GS.timelineCard(Object.assign(item("4", { type: "post" }, "A post"), { _ext: "social" }))), "gitmsg/social", "a social item routes to the social branch");
const codeCard = GS.timelineCard({ _ext: "code", _branch: "trunk", commit: { hash: sha40("9"), short: H("9"), content: "Fix the walk", authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 } });
eq(branchOf(codeCard), "trunk", "a code commit routes to its branch");
ok(chipText(codeCard).indexOf("⎇ trunk") !== -1, "a timeline code card carries its branch chip", chipText(codeCard).join(" | "));
eq(findClass(codeCard, "chip").map((c) => c.tagName + "@" + c.getAttribute("href")), ["A@#branch:trunk"], "the branch chip opens the branch log");
global.location.hash = "#/";
fire(codeCard, "click");
eq(global.location.hash, "#commit:" + sha40("9") + "@trunk", "clicking a card navigates to its detail route");
global.location.hash = "#/";
fire(codeCard, "click", { target: { closest: (s) => (s === "a" ? {} : null) } });
eq(global.location.hash, "#/", "a click that landed on an inner link does not navigate");
global.__selection = { isCollapsed: false };
fire(codeCard, "click");
eq(global.location.hash, "#/", "a click that ends a text selection does not navigate");
global.__selection = { isCollapsed: true };

console.log("=== every card leads with its avatar and its glyph, then its author line; a commit has no glyph ===");
const parts = (node) => elems(node).map(firstClass);
const shapes = [
  ["an issue", GS.timelineCard(Object.assign(item("1", { type: "issue", state: "open" }, "An issue"), { _ext: "pm" })), "card-head"],
  ["a pull request", GS.timelineCard(Object.assign(item("2", { type: "pull-request", state: "open" }, "A PR"), { _ext: "review" })), "card-head"],
  ["a release", GS.releaseCard(item("3", { type: "release", tag: "v1.2" }, "v1.2")), "card-head"],
  ["a memo", GS.memoCard(item("4", { type: "memo" }, "A memo")), "card-head"],
  ["a titled post", GS.timelineCard(Object.assign(item("5", { type: "post" }, "A post\n\nIts body"), { _ext: "social" })), "card-head"],
  ["a commit", GS.timelineCard({ _ext: "code", _branch: "trunk", commit: { hash: sha40("6"), short: H("6"), content: "Fix the walk", authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 } }), "card-chips", false],
  ["a comment", GS.timelineCard(Object.assign(item("7", { type: "comment" }, "A reply"), { _ext: "social" })), "body-clamp-wrap"],
  ["a milestone", findClass(GS.milestonesBody([item("m", { type: "milestone", state: "open", due: "2026-09-01" }, "v1.0 Launch")])[0], "card")[0], "card-chips"],
  ["a sprint", findClass(GS.sprintsBody([item("n", { type: "sprint", state: "active", start: "2026-07-01", end: "2026-07-14" }, "Sprint 1")])[0], "card")[0], "card-chips"],
  ["a search result", GS.searchResultCard(item("o", { type: "issue", state: "open" }, "Found it"), { ext: "pm", branch: "gitmsg/pm" }, "found"), "card-head"],
  ["a commit of the commits page", GS.commitCard({ hash: sha40("p"), short: H("p"), content: "Fix the walk", authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 }, "trunk", { id: "c-" + H("p"), time: "2025-06-15", refSha: H("p") }), "card-head", false],
];
for (const [name, node, third, glyph] of shapes) {
  const want = glyph === false ? ["avatar", "meta", third] : ["avatar", "type-glyph", "meta", third];
  eq(parts(node).slice(0, want.length), want, name + ": the avatar, " + (glyph === false ? "no glyph" : "the glyph") + ", the author line, then the " + ({ "card-head": "head", "card-chips": "chip row" }[third] || "body"));
}
const bodied = GS.commitCard({ hash: sha40("r"), short: H("r"), content: "Fix the walk\n\nStop at the first tip.", authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 }, "trunk", {});
eq([parts(bodied).slice(-2), textOf(findClass(bodied, "excerpt")[0]).trim()], [["card-head", "excerpt"], "Stop at the first tip."], "a commit card on any list shows its body after the subject as the excerpt");
const indexed = GS.commitCard({ hash: sha40("s"), short: H("s"), content: "Fix the walk", excerpt: "From the code index", hollow: true, authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000 }, "trunk", {});
eq(textOf(findClass(indexed, "excerpt")[0]).trim(), "From the code index", "a commit whose body has not loaded shows the excerpt of its index entry");
const typeless = GS.timelineCard(Object.assign(item("8", { type: "proposal" }, "An unknown type"), { _ext: "pm" }));
eq([firstClass(elems(typeless)[1]), textOf(elems(typeless)[1])], ["type-glyph", ""], "a type with no glyph keeps the mark column, empty");
eq(GS.metaRow(item("9", { type: "post" }, "x"), "gitmsg/social")._children.filter((c) => c && c.nodeType === 1).map(firstClass)[0], "author", "the author line opens on the author");
const milestoneCard = shapes.find((s) => s[0] === "a milestone")[1];
eq(textOf(elems(milestoneCard)[2]).split(" · ").filter((b, i) => i !== 1), ["Ada", H("m")], "a milestone's author line ends on its hash");
eq(chipText(findClass(milestoneCard, "card-chips")[0]), ["due 2026-09-01"], "an empty milestone shows no issue count, its due date alone");
eq(chipText(findClass(shapes.find((s) => s[0] === "a sprint")[1], "card-chips")[0]), ["2026-07-01 → 2026-07-14"], "an empty sprint shows its dates and no issue count");

const crowd = [item("e", { type: "sprint", state: "active" }, "Busy sprint")].concat(Array.from({ length: 150 }, (_, i) => item("abc" + i.toString(16).padStart(9, "0"), { type: "issue", state: "open", sprint: "#commit:" + H("e") + "@gitmsg/pm" }, "Task " + i)));
const crowdCard = findClass(GS.sprintsBody(crowd)[0], "card")[0];
eq([findClass(crowdCard, "pm-member").length, textOf(findClass(crowdCard, "load-more")[0])], [100, "Load more (50)"], "a sprint card lists its members a window at a time");
global.location.hash = "#/sprints";
fire(findClass(crowdCard, "load-more")[0], "click");
eq([findClass(crowdCard, "pm-member").length, global.location.hash], [150, "#/sprints"], "the window control draws the rest and does not open the card");

console.log("=== the sprint list is in the order of the CLI ===");
{
  const sprint = (short, start, subject, time) => Object.assign(item(short, Object.assign({ type: "sprint", state: "active" }, start ? { start } : {}), subject), { effectiveTime: time });
  const sprints = [sprint("a", "2026-07-01", "Sprint A", 1), sprint("b", "2026-08-01", "Sprint B", 2), sprint("c", "", "Sprint C", 9), sprint("d", "2026-07-01", "Sprint D", 3), sprint("e", "2026-07-01", "Sprint E", 1)];
  const order = (items) => findClass(GS.sprintsBody(items)[0], "subject").map(textOf);
  const want = ["Sprint B", "Sprint E", "Sprint D", "Sprint A", "Sprint C"];
  eq(order(sprints), want, "the sprints are by the start date descending, then the hash descending, and a sprint with no start date is last");
  eq(order(sprints.slice().reverse()), want, "the order does not change with the order of the input");
}

console.log("=== a milestone, a sprint and a search hit show their excerpt ===");
const groupBody = findClass(GS.milestonesBody([item("m", { type: "milestone", state: "open" }, "v1.0 Launch\n\nShip the reader")])[0], "card")[0];
eq([parts(groupBody).slice(-2), textOf(findClass(groupBody, "excerpt")[0]).trim()], [["card-head", "excerpt"], "Ship the reader"], "a milestone card shows its body as the excerpt after its title");
eq(findClass(GS.sprintsBody([item("n", { type: "sprint", state: "active" }, "Sprint 1")])[0], "cards-toggle").length, 1, "the sprints list carries the text button");
const hollowGroup = item("h", { type: "milestone", state: "open" }, "");
Object.assign(hollowGroup.commit, { subject: "v2.0", excerpt: "From the index" });
eq(textOf(findClass(findClass(GS.milestonesBody([hollowGroup])[0], "card")[0], "excerpt")[0]).trim(), "From the index", "a card whose body has not loaded shows the excerpt of its index entry");
const hit = GS.searchResultCard(item("o", { type: "issue", state: "open", labels: "kind/bug" }, "Found it\n\nThe body of the hit"), { ext: "pm", branch: "gitmsg/pm" }, "found");
eq([parts(hit), chipText(findClass(hit, "card-chips")[0]), findClass(hit, "search-mark").map(textOf)], [["avatar", "type-glyph", "meta", "card-chips", "card-head", "excerpt"], ["kind/bug"], ["Found"]], "a search hit is the card of its type, its subject highlighted");
const sprintHit = GS.searchResultCard(item("s", { type: "sprint", state: "active", start: "2026-07-01", end: "2026-07-14" }, "Sprint 2\n\nThe goal"), { ext: "pm", branch: "gitmsg/pm" }, "goal");
eq([chipText(findClass(sprintHit, "card-chips")[0]), findClass(sprintHit, "search-snippet").length], [["2026-07-01 → 2026-07-14"], 1], "a sprint hit is the sprint card, then the snippet of its match");

console.log("=== a timeline action is the actor line, the head and the excerpt ===");
const target = item("t", { type: "issue", state: "closed" }, "Fix the parser");
const action = (header, content) => Object.assign(item("u", header, content), { _ext: "pm", _branch: "gitmsg/pm", _action: "closed", _target: target, _subject: "Fix the parser" });
const closed = GS.timelineCard(action({ edits: "#commit:" + H("t") + "@gitmsg/pm", state: "closed" }, "Fix the parser\n\nThe parser drops a line"));
eq(parts(closed), ["avatar", "type-glyph", "meta", "card-head", "excerpt"], "an action card is the avatar, the glyph, the actor line, the head and the excerpt");
ok(/^Ada closed · /.test(textOf(elems(closed)[2])), "the actor line names the actor and the verb", textOf(elems(closed)[2]));
const byBob = action({ edits: "#commit:" + H("t") + "@gitmsg/pm", state: "closed" }, "Fix the parser");
byBob.author = "Bob Stone";
byBob.commit.authorEmail = "bob@example.com";
eq(textOf(elems(GS.timelineCard(byBob))[0]), "BS", "an action card's avatar is its actor's, not the item author's");
ok(textOf(findClass(closed, "excerpt")[0]).indexOf("The parser drops a line") !== -1, "the excerpt is the body of the edit", textOf(closed));
eq([findClass(closed, "body-clamp-wrap").length, findClass(closed, "folded").length], [1, 0], "the excerpt sits under the clamp, open as on every card");
eq(findClass(GS.timelineCard(action({ state: "closed" }, "Fix the parser")), "excerpt").length, 0, "an edit with no body carries no excerpt");
const review = Object.assign(item("v", { type: "feedback", "review-state": "changes-requested" }, "Split this function"), { _ext: "review", _branch: "gitmsg/review", _action: "changes-requested", _target: target, _subject: "A PR" });
ok(textOf(findClass(GS.timelineCard(review), "excerpt")[0]).indexOf("Split this function") !== -1, "a review's excerpt is its whole text");
ok(/^Ada requested changes · /.test(textOf(findClass(GS.timelineCard(review), "meta")[0])), "a changes-requested review reads requested changes", textOf(findClass(GS.timelineCard(review), "meta")[0]));
const actorLine = (name, ext, header) => textOf(findClass(GS.timelineCard(Object.assign(item("y", header, "Add the fix"), { _ext: ext, _branch: "gitmsg/" + ext, _action: name, _target: target, _subject: "Add the fix" })), "meta")[0]);
const requestLine = actorLine("review-requested", "review", { type: "pull-request", reviewers: "bob@example.com" });
const assignLine = actorLine("assigned", "pm", { type: "issue", assignees: "bob@example.com" });
ok(/^Ada requested a review · /.test(requestLine), "a review request reads requested a review", requestLine);
ok(/^Ada assigned · /.test(assignLine), "an assign reads assigned", assignLine);

const merged = Object.assign(item("w", { type: "pull-request", edits: "#commit:" + H("t") + "@gitmsg/review", state: "merged", closes: "#commit:" + H("a") + "@gitmsg/pm" }, "Add the fix"), { _ext: "review", _branch: "gitmsg/review", _action: "merged", _target: target, _subject: "Add the fix" });
const mergedCard = GS.timelineCard(merged);
eq([parts(mergedCard), textOf(elems(mergedCard)[2]).indexOf("closes")], [["avatar", "type-glyph", "meta", "card-chips", "card-head"], -1], "a merge names the issues it closes in its chip row, off its actor line");
eq(findClass(mergedCard, "chip-ref").map((c) => textOf(c) + "@" + c.getAttribute("href")), ["closes ☐ " + H("a") + "@#commit:" + H("a") + "@gitmsg/pm"], "each closed issue is a reference chip to the issue");

const fullRow = { edits: "#commit:" + H("t") + "@gitmsg/pm", type: "issue", state: "closed", labels: "priority/high,kind/bug", assignees: "bob@example.com", milestone: "#commit:" + H("b") + "@gitmsg/pm" };
const rowCounts = { comments: 2, reposts: 1, quotes: 0 };
const actionRow = chipText(findClass(GS.timelineCard(action(fullRow, "Fix the parser"), rowCounts), "card-chips")[0]);
eq(actionRow, chipText(findClass(GS.timelineCard(Object.assign(item("t", fullRow, "Fix the parser"), { _ext: "pm" }), rowCounts), "card-chips")[0]), "an action card has the chip row of the card of its item");
eq(["↩ 2", "↻ 1", "high", "☛ bob", "kind/bug"].filter((c) => actionRow.indexOf(c) === -1), [], "the row holds the counts, the priority, the assignee and the label");
const manyRefs = Object.assign({}, fullRow, { related: ["a", "b", "c", "d"].map((c) => "#commit:" + H(c) + "@gitmsg/pm").join(",") });
eq(findClass(GS.timelineCard(action(manyRefs, "Fix the parser")), "chip-ref").filter((c) => textOf(c) === "+1").map((c) => c.getAttribute("href")), ["#commit:" + sha40("t") + "@gitmsg/pm"], "the +n chip of an action card opens the item, not the edit");
const reviewed = item("t", { type: "pull-request", state: "open", head: "feature", base: "trunk", labels: "kind/bug", reviewers: "bob@example.com" }, "A PR");
const reviewRow = chipText(findClass(GS.timelineCard(Object.assign({}, review, { _target: reviewed }), rowCounts), "card-chips")[0]);
eq(reviewRow, chipText(findClass(GS.prCard(reviewed, rowCounts), "card-chips")[0]), "a review entry has the chip row of the card of its pull request");
eq(["↩ 2", "⎇ feature → trunk", "✎ bob", "kind/bug"].filter((c) => reviewRow.indexOf(c) === -1), [], "the row holds the counts, the branches, the reviewer and the label");

console.log("=== a timeline entry shows its body as an excerpt ===");
const withBody = () => Object.assign(item("x", { type: "issue", state: "open" }, "Fix it\n\nThe parser drops a line"), { _ext: "pm" });
const excerpts = findClass(GS.timelineCard(withBody()), "excerpt");
eq(excerpts.length, 1, "an issue with a body carries one excerpt");
ok(textOf(excerpts[0]).indexOf("The parser drops a line") !== -1, "the excerpt holds the body", textOf(excerpts[0]));
eq(findClass(GS.timelineCard(Object.assign(item("x", { type: "issue", state: "open" }, "Fix it"), { _ext: "pm" })), "excerpt").length, 0, "an issue with no body carries no excerpt");
const issueList = GS.issuesBody([withBody()], null)[0];
eq([findClass(issueList, "card").length, findClass(issueList, "excerpt").length], [1, 1], "the issue list row carries its excerpt too");
eq(parts(findClass(issueList, "card")[0]).slice(-2), ["card-head", "excerpt"], "the excerpt follows the title");

const fbCard = GS.feedbackCard(item("v", { type: "feedback", "review-state": "approved" }, "Looks right to me"), false, null);
eq([parts(fbCard).slice(-1), findClass(fbCard, "body-clamp").length], [["body-clamp-wrap"], 1], "a feedback card's text sits under the clamp");

console.log("=== a comment renders whole, under the quote it answers ===");
const reply = item("f", { type: "comment", original: "#commit:" + H("1") + "@gitmsg/social" }, "First line of the reply\nand the rest",
  [{ ref: "#commit:" + H("1") + "@gitmsg/social", quoted: "> the original post", author: "Bob", email: "bob@example.com", time: "2026-01-02T03:04:05Z", type: "post" }]);
const replyCard = GS.timelineCard(Object.assign(reply, { _ext: "social" }));
eq(findClass(replyCard, "subject").length, 0, "a comment card has no subject link, so its first line stays a sentence");
const quote = findClass(replyCard, "reply-quote")[0];
ok(!!quote, "the comment carries the excerpt it answers");
ok(textOf(quote).indexOf("the original post") !== -1, "the excerpt shows the quoted text", textOf(quote));
ok(textOf(quote).indexOf("Bob") !== -1, "the excerpt names its author", textOf(quote));
ok(quote._cls.has("dimmed"), "a comment dims the excerpt it answers");
global.location.hash = "#/";
fire(quote, "click");
eq(global.location.hash, "#commit:" + H("1") + "@gitmsg/social", "clicking the excerpt opens what the comment answers");
const quoteHead = elems(quote)[0];
eq([firstClass(quoteHead), elems(quoteHead).map(firstClass).slice(0, 3)], ["reply-quote-head", ["avatar", "type-glyph", "author"]], "the quote box leads with the avatar and the glyph of the quoted item, then its author line");
eq(textOf(elems(quoteHead)[0]), "B", "the quote box's avatar is the quoted author's");
const repost = GS.timelineCard(Object.assign(item("g", { type: "repost", original: "#commit:" + H("1") + "@gitmsg/social" }, "# Bob: the original post", [{ ref: "#commit:" + H("1") + "@gitmsg/social", quoted: "> the original post", author: "Bob", type: "post" }]), { _ext: "social" }));
ok(!findClass(repost, "reply-quote")[0]._cls.has("dimmed"), "a repost shows the original undimmed");
ok(/^Ada reposted · /.test(textOf(findClass(repost, "meta")[0])), "a repost's author line reads Name reposted", textOf(findClass(repost, "meta")[0]));
eq(parts(repost), ["avatar", "type-glyph", "meta", "card-chips", "reply-quote"], "a repost names its original in a chip and shows it in the quote box in place of its own text");

console.log("=== a reference names its target by GSR.refKey, its section by GSR.refSection and its time by GSR.parseTime ===");
eq(GS.itemChips({ type: "issue", refs: "#commit:abc1234@gitmsg/pm" }, "pm", { subject: () => "Short" }).map((c) => c.label + " " + c.href), ["#commit:abc1234@gitmsg/pm #commit:abc1234@gitmsg/pm"], "a hash of 7 characters names no target and shows the reference as written");
const ownRef = "#commit:" + H("1") + "@gitmsg/social", otherRef = "https://forge.example/other/repo#commit:" + H("1") + "@gitmsg/social";
const sectionOf = (ref, time) => [{ ref, quoted: "the quoted text", author: "Bob", email: "bob@example.com", time, type: "post" }];
eq(GS.parentQuote(item("h", { type: "comment", original: ownRef }, "", sectionOf(otherRef, "2026-01-02T03:04:05Z"))), null, "a section of another repository with the same hash quotes nothing");
const spaceTime = GS.timelineCard(Object.assign(item("i", { type: "comment", original: ownRef }, "Reply", sectionOf(ownRef, "2025-01-20 10:00:00")), { _ext: "social" }));
eq(findClass(findClass(spaceTime, "reply-quote")[0], "reltime").length, 0, "a quote time that GSR.parseTime refuses shows no time");

console.log("=== an avatar is the author's initials in one of twelve hues ===");
const avatar = (name, email) => GS.authorAvatar(name, email);
const hueOf = (name, email) => Array.from(avatar(name, email)._cls).filter((c) => c !== "avatar");
eq([textOf(avatar("Ada Lovelace", "ada@example.com")), avatar("Ada Lovelace", "ada@example.com").getAttribute("title")], ["AL", "Ada Lovelace"], "a two-word name gives two initials, the name in the title");
eq(textOf(avatar("ada augusta king", "")), "AA", "the first two words count, uppercased");
eq(textOf(avatar("Linus", "linus@example.com")), "L", "a one-word name gives one letter");
eq(textOf(avatar("Иван Петров", "")), "ИП", "a Cyrillic name gives its own letters");
eq(textOf(avatar("𝓐da 𝓑yron", "")), "𝓐𝓑", "an astral letter stays one whole code point");
eq(textOf(avatar("李小龍", "")), "李", "a name with no space gives its first character");
eq([textOf(avatar("", "grace@example.com")), avatar("", "grace@example.com").getAttribute("title")], ["G", "grace@example.com"], "an email alone gives the first letter of its local part");
eq(textOf(avatar("", "")), "?", "no name and no email give a question mark");
eq(hueOf("Ada Lovelace", "ada@example.com"), hueOf("Someone Else", "ADA@example.com"), "the hue depends on the email only, its case aside");
const hues = new Set(Array.from({ length: 200 }, (_, i) => hueOf("Ada", "author" + i + "@example.com")[0]));
ok(Array.from(hues).every((c) => /^av-(\d|1[01])$/.test(c)) && hues.size === GS.AVATAR_HUES, "every hue class is one of twelve, and two hundred authors use them all", Array.from(hues).join(" "));
const gitAuthored = GS.commitCard({ hash: sha40("q"), short: H("q"), content: "Import the tree", authorName: "Ada", authorEmail: "ada@example.com", authorTime: 1750000000, gitmsg: { "origin-author-name": "Grace Hopper", "origin-author-email": "grace@example.com" } }, "trunk", {});
eq([textOf(elems(gitAuthored)[0]), hueOf("", "grace@example.com")[0]], ["GH", Array.from(elems(gitAuthored)[0]._cls)[1]], "a commit card's avatar is the author its author line names");

console.log("=== a picture the bucket holds fills the circle ===");
GS.setAvatarKeys(new Set([GS.avatarKey("ada@example.com")]), "https://example.com/");
const pictured = avatar("Ada Lovelace", "Ada@Example.com ");
const img = elems(pictured)[0];
eq([pictured.className, pictured.getAttribute("title"), elems(pictured).length, img.tagName, img.getAttribute("alt"), img.getAttribute("loading"), textOf(pictured)], ["avatar " + hueOf("Ada Lovelace", "ada@example.com")[0], "Ada Lovelace", 1, "IMG", "AL", "lazy", ""], "a key in the manifest gives the picture inside the circle, class and title unchanged, the initials as its alt");
eq(img.getAttribute("src"), "https://example.com/.gitsocial/site/avatars/" + GS.avatarKey("ada@example.com"), "the src joins the base and the avatar directory");
eq([elems(avatar("Eve", "eve@example.com")).length, textOf(avatar("Eve", "eve@example.com"))], [0, "E"], "a key not in the manifest keeps the initials");
GS.setAvatarKeys(new Set(), "");
eq(elems(avatar("Ada Lovelace", "ada@example.com")).length, 0, "an empty manifest shows the initials");

console.log("=== a list member ===");
const memberOf = (ref) => findTag(GS.listMemberRow(ref), "a").map((a) => a.getAttribute("href")).concat(findClass(GS.listMemberRow(ref), "selectable").map(textOf));
eq(memberOf("#branch:main"), ["#branch:main"], "a local member links to its route");
eq(memberOf("https://example.com/repo#commit:abc123def456@gitmsg/pm"), ["https://example.com/repo#commit:abc123def456@gitmsg/pm"], "a browsable repository member links to its URL with the fragment");
eq(memberOf("s3://bucket/repo#branch:main"), ["s3://bucket/repo#branch:main"], "a member that is not browsable stays selectable text");

console.log("=== list wrappers ===");
eq(GS.renderList([], () => null, "No issues in this repository.").map(textOf), ["No issues in this repository."], "an empty list renders its sentence");
eq(textOf(GS.countHead(1, "branch", "branches")) + "|" + textOf(GS.countHead(3, "branch", "branches")), "1 branch|3 branches", "the count head picks the singular or plural noun");
eq(textOf(GS.listHeading("prs")), "Pull Requests", "a list heading is the nav label verbatim");

let served = 0;
const loadMore = async () => { served++; return { items: ["a", "b", "c"].slice(0, served + 1), truncated: served < 2 }; };
const drawn = [];
const paged = GS.pagedListView({ items: ["a"], truncated: true }, (items, box) => { drawn.push(items.slice()); box.replaceChildren(GS.el("div", {}, [items.join(",")])); }, loadMore)[0];
const moreBtn = () => findClass(paged, "load-more")[0];
ok(!!moreBtn(), "a truncated walk offers Load more");
fire(moreBtn(), "click");
setTimeout(() => {
  eq(drawn.map((d) => d.join(",")), ["a", "a,b"], "Load more redraws the body with the next window");
  ok(!!moreBtn(), "a still-truncated walk keeps the control");
  fire(moreBtn(), "click");
  setTimeout(() => {
    eq(drawn.length, 3, "the second Load more redraws again");
    eq(moreBtn(), undefined, "the control goes once the walk is complete");
    autoScroll();
  }, 5);
}, 5);

const observers = [];
global.IntersectionObserver = function (cb, opts) {
  observers.push(this);
  this.cb = cb; this.opts = opts; this.disconnected = false;
  this.observe = () => {}; this.unobserve = () => {}; this.disconnect = () => { this.disconnected = true; };
};

// autoScroll runs after the paged assertions so the two list wrappers do not interleave.
function autoScroll() {
  console.log("=== auto-scrolling list ===");
  let windows = 0;
  const seen = [];
  const auto = GS.autoScrollListView({ items: ["one"], truncated: true },
    (items, box) => { seen.push(items.join(",")); box.replaceChildren(GS.el("div", {}, [items.join(",")])); },
    async () => { windows++; return { items: ["one", "two"], truncated: windows < 2 }; })[0];
  eq(seen, ["one"], "the first window draws at once");
  eq(observers.length, 1, "a truncated walk observes its sentinel");
  eq(observers[0].opts.rootMargin, "600px", "the sentinel fires before it reaches the viewport");
  observers[0].cb([{ isIntersecting: false }, { isIntersecting: true }]);
  setTimeout(() => {
    eq(seen, ["one", "one,two"], "an intersecting sentinel loads the next window");
    auto.__loadNext();
    setTimeout(() => {
      eq(seen.length, 3, "__loadNext advances one window directly");
      ok(observers[0].disconnected, "the observer disconnects once the walk is complete");
      auto.__loadNext();
      setTimeout(() => {
        eq(seen.length, 3, "an exhausted walk advances no further");
        rest();
      }, 5);
    }, 5);
  }, 5);
}

// rest holds the assertions that need no scheduling and the branch and tag views, and closes the run.
async function rest() {
  console.log("=== the avatar manifest loads once per context ===");
  const realFetch = global.fetch;
  const manifestBodies = { "v1": JSON.stringify({ v: 1, keys: ["aaaaaaaaaaaaaaaa", 7] }), "v2": JSON.stringify({ v: 2, keys: ["aaaaaaaaaaaaaaaa"] }) };
  let manifestReads = 0, manifestVersion = "v1";
  global.fetch = async (url) => { manifestReads++; const buf = Buffer.from(String(url).endsWith(".gitsocial/site/avatars.json") ? manifestBodies[manifestVersion] : ""); return { ok: true, status: 200, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) }; };
  const manifestCtx = GS.newContext("http://bucket.test/repo/");
  eq(Array.from(await GS.loadAvatarManifest(manifestCtx)), ["aaaaaaaaaaaaaaaa"], "the manifest gives its string keys");
  await GS.loadAvatarManifest(manifestCtx);
  eq(manifestReads, 1, "a second read in the context makes no request");
  manifestVersion = "v2";
  eq((await GS.loadAvatarManifest(GS.newContext("http://bucket.test/repo/"))).size, 0, "a manifest at another version is empty");
  global.fetch = realFetch;
  console.log("=== a branch card and a tag card lead with their glyph ===");
  // refsCtx reads its branches and tags from the manifest and the tags artifact alone, and knows the release branch is absent, so nothing is fetched.
  const refsCtx = {
    base: "http://bucket.test/repo/", walks: {}, refMisses: new Set(["refs/heads/gitmsg/release"]),
    head: Promise.resolve({ branch: "refs/heads/main", sha: sha40("1") }),
    manifest: Promise.resolve({ "refs/heads/main": sha40("1"), "refs/heads/feature": sha40("2"), "refs/tags/v1.0": sha40("3") }),
    siteTags: { version: 1, tags: [{ name: "v1.0", sha: sha40("3"), commit: sha40("3"), time: 1750000000, author: "Ada", email: "ada@example.com", prev: "", count: 2 }] },
  };
  const branchCards = (await GS.branchesView(refsCtx)).flatMap((n) => (n._cls && n._cls.has("card") ? [n] : []));
  eq(branchCards.map((c) => parts(c)), [["type-glyph", "card-head"], ["type-glyph", "card-head"]], "a branch card is the glyph, then its head, since a branch has no author line");
  eq(branchCards.map((c) => textOf(elems(c)[0])), ["⎇", "⎇"], "the branch glyph is the sidebar's");
  const tagCards = (await GS.tagsView(refsCtx)).flatMap((n) => findClass(n, "card"));
  eq(tagCards.map((c) => parts(c)), [["avatar", "type-glyph", "meta", "card-head"]], "a tag card is the tagger's avatar, the glyph, the author line, then its head");
  eq(tagCards.map((c) => textOf(elems(c)[1])), ["⌗"], "the tag glyph is the sidebar's");
  const listsCtx = Object.assign(GS.newContext("http://bucket.test/repo/"), { manifest: Promise.resolve({ "refs/gitmsg/social/lists/friends/_meta": sha40("6"), "refs/gitmsg/social/lists/friends/items/aaaaaaaaaaaa": sha40("4") }) });
  listsCtx.objects.set(sha40("6"), { type: "commit", body: new TextEncoder().encode("tree " + sha40("5") + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\n{\"name\":\"Friends\"}") });
  listsCtx.objects.set(sha40("4"), { type: "commit", body: new TextEncoder().encode("tree " + sha40("5") + "\nauthor Ada <ada@example.com> 1750000000 +0000\n\nhttps://example.com/friend#branch:main") });
  global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });
  const listCards = (await GS.listsView(listsCtx)).flatMap((n) => findClass(n, "card"));
  global.fetch = realFetch;
  eq(listCards.map((c) => parts(c)), [["type-glyph", "card-head", "meta"]], "a list card is the glyph alone in its mark column, with no avatar");

  console.log("=== an item card is an article, and a card that leads to something else is a div ===");
  global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });
  const configCards = findClass((await GS.configView(GS.newContext("http://bucket.test/repo/")))[0], "config-ext");
  global.fetch = realFetch;
  const boardTiles = findClass(GS.boardBody([item("a", { type: "issue", state: "open" }, "Tile")], { columns: [{ name: "Open", filter: "state:open" }] }), "tile");
  const itemCards = shapes.map((s) => [s[0], s[1]]).concat([["a repost", repost], ["a timeline action", closed], ["a review entry", GS.timelineCard(review)], ["a feedback", fbCard]]);
  eq(itemCards.filter(([, node]) => node.tagName !== "ARTICLE").map(([name]) => name), [], "a post, a comment, an issue, a pull request, a release, a memo, a commit, a milestone, a sprint, an action and a feedback are an article");
  const linkCards = [["a branch", branchCards], ["a tag", tagCards], ["a list", listCards], ["a configuration block", configCards], ["a board tile", boardTiles]];
  eq(linkCards.filter(([, nodes]) => !nodes.length || nodes.some((n) => n.tagName !== "DIV")).map(([name]) => name), [], "a branch, a tag, a list, a configuration block and a board tile are a div");

  console.log("=== the state filter bar ===");
  const many = Array.from({ length: 150 }, (_, i) => item("h", { type: "pull-request", state: i < 40 ? "merged" : "open" }, "PR " + i));
  const filtered = GS.filteredListView(many, (it) => GS.prCard(it), "prs", GS.PR_STATES, "No pull requests in this repository.")[0];
  eq(findClass(filtered, "filter-chip").map(textOf), ["All 150", "Open 110", "Merged 40", "Closed 0"], "each state chip carries its exact count");
  ok(findClass(filtered, "filter-chip")[1]._cls.has("active"), "the list opens on the Open filter");
  eq(textOf(findClass(filtered, "load-more")[0]), "Load more (10)", "the open rows page like any other");
  fire(findClass(filtered, "filter-chip")[0], "click");
  eq(findClass(filtered, "card").length, 100, "the first page holds 100 rows");
  eq(textOf(findClass(filtered, "load-more")[0]), "Load more (50)", "the control names how many are left");
  fire(findClass(filtered, "load-more")[0], "click");
  eq(findClass(filtered, "card").length, 150, "Load more draws the rest");
  eq(findClass(filtered, "load-more").length, 0, "and the control goes");
  fire(findClass(filtered, "filter-chip")[2], "click");
  eq(findClass(filtered, "card").length, 40, "selecting a state filters the list");
  ok(findClass(filtered, "filter-chip")[2]._cls.has("active"), "the selected chip is marked active");
  fire(findClass(filtered, "filter-chip")[3], "click");
  eq(findClass(filtered, "empty").map(textOf), ["Nothing matches this filter."], "a state with no rows says the filter matched nothing");
  const none = GS.filteredListView([], (it) => GS.prCard(it), "prs", GS.PR_STATES, "No pull requests in this repository.")[0];
  eq(findClass(none, "empty").map(textOf), ["No pull requests in this repository."], "an empty list keeps the empty sentence");
  fire(findClass(filtered, "filter-chip")[0], "click");
  eq(findClass(filtered, "cards-toggle").length, 1, "every filtered list carries the text button");

  console.log("=== a list of excerpts fills its bodies and carries the text button ===");
  const hollow = [item("q", { type: "pull-request", state: "open" }, "")];
  hollow[0].commit.subject = "Hollow";
  const hydrated = [];
  const excerptList = GS.filteredListView(hollow, (it) => GS.prCard(it), "prs", GS.PR_STATES, "", async (its) => { hydrated.push(its.length); its[0].content = "Hollow\n\nIts body"; })[0];
  eq(findClass(excerptList, "excerpt").length, 0, "the first draw has no body to show");
  await excerptList.__hydrated;
  eq([hydrated, findClass(excerptList, "excerpt").length], [[1], 1], "the drawn rows are filled once and redrawn with their excerpt");
  const compactBtn = findClass(excerptList, "cards-toggle")[0];
  ok(!!compactBtn && textOf(compactBtn) === "↕", "the heading carries the text button", compactBtn && textOf(compactBtn));
  fire(compactBtn, "click");
  ok(excerptList._cls.has("cards-full") && global.localStorage.getItem("cards") === "full", "the first click shows the full text of the list");
  fire(compactBtn, "click");
  ok(excerptList._cls.has("cards-compact") && !excerptList._cls.has("cards-full") && global.localStorage.getItem("cards") === "compact", "the second click compacts the list under the one cards preference");
  fire(compactBtn, "click");
  global.localStorage.removeItem("cards");

  console.log("=== board swimlanes ===");
  const boardIssues = [
    item("i", { type: "issue", state: "open", labels: "priority/high" }, "High one"),
    item("j", { type: "issue", state: "open", labels: "priority/low" }, "Low one"),
    item("k", { type: "issue", state: "closed", labels: "priority/high" }, "High two"),
  ];
  const board = GS.boardBody(boardIssues, { columns: [{ name: "Open", filter: "state:open" }, { name: "Closed", filter: "state:closed" }], defaultSwimlane: "priority" });
  eq(findClass(board, "board-lane").length, 2, "grouping by priority splits the board into lanes");
  eq(findClass(board, "board-lane-jump").map(textOf), ["high (2)", "low (1)"], "the lane index counts each lane");
  let scrolled = null;
  findClass(board, "board-lane")[1].scrollIntoView = () => { scrolled = "low"; };
  fire(findClass(board, "board-lane-jump")[1], "click");
  eq(scrolled, "low", "a lane jump scrolls to its lane");
  fire(findClass(board, "board-lane-head")[0], "click");
  ok(findClass(board, "board-lane")[0]._cls.has("board-lane-collapsed"), "clicking a lane head collapses it");

  console.log("=== board empty-column default ===");
  const flat = GS.boardBody(boardIssues, { columns: [{ name: "Open", filter: "state:open" }, { name: "Closed", filter: "state:closed" }, { name: "Blocked", filter: "state:blocked" }] });
  const flatCols = findClass(flat, "board-col");
  ok(flatCols[2]._cls.has("board-col-collapsed"), "a column with no issues starts collapsed");
  ok(!flatCols[0]._cls.has("board-col-collapsed"), "a column with issues starts expanded");
  fire(findClass(flat, "board-col-toggle")[2], "click");
  ok(!findClass(flat, "board-col")[2]._cls.has("board-col-collapsed"), "the caret expands a default-collapsed column");
  fire(findClass(flat, "board-col-toggle")[2], "click");
  ok(findClass(flat, "board-col")[2]._cls.has("board-col-collapsed"), "the reader's own toggle outlives the empty default");

  console.log("=== icons and focus targets ===");
  const goIcon = GS.icon("main.go");
  ok(!!goIcon && goIcon._cls.has("gs-icon"), "a filename resolves to an icon span");
  ok(findTag(goIcon, "svg").length === 1, "the icon span holds one cloned glyph");
  eq(findTag(goIcon, "svg")[0].getAttribute("aria-hidden"), "true", "the glyph is hidden from assistive tech");
  ok(GS.icon("main.go", null, "tree-icon")._cls.has("tree-icon"), "an extra class rides the icon span");
  eq(GS.focusSearchInput(), false, "focusSearchInput reports false with no search box mounted");
  eq(GS.focusTreeSearch(), false, "focusTreeSearch reports false with no tree mounted");

  console.log("=== fork pull request row ===");
  // The row paints from the manifest alone: no fetch is stubbed here, so an object read would throw.
  const forkHeader = 'GitMsg: v="0.1.0" ext="review" type="pull-request" state="open" base="https://example.com/upstream#branch:main" head="#branch:feature" head-tip="' + H("7") + '"';
  const forkDoc = { version: 1, bytes: 10, items: [
    { sha: sha40("5"), author: "Eve", email: "eve@example.com", ts: 1750000000, header: forkHeader, subject: "From the fork", repo: "https://example.com/fork", head: sha40("7"), pack: "pack-abc", packBytes: 10 },
    { sha: sha40("6"), author: "Eve", email: "eve@example.com", ts: 1750000100, header: 'GitMsg: v="0.1.0" ext="review" edits="#commit:' + H("5") + '@gitmsg/review" state="open"', subject: "From the fork", repo: "https://example.com/fork" },
  ] };
  const forkItems = GS.forkPullItems(forkDoc);
  eq(forkItems.length, 1, "a manifest gives one item per canonical, its edits folded in");
  eq(forkItems[0].versions.length, 2, "the canonical and its edit build the versions");
  eq(forkItems[0].fork, { repo: "https://example.com/fork", head: sha40("7"), pack: "pack-abc", packBytes: 10, pending: false, tooLarge: false }, "the canonical entry's fork fields ride the item");
  const forkRow = GS.prCard(forkItems[0]);
  const forkChip = findClass(findClass(forkRow, "card-chips")[0], "chip-prov").find((c) => textOf(c) === "⑂ fork");
  ok(!!forkChip, "a fork pull request row carries the fork mark as a provenance chip", chipText(forkRow).join(" | "));
  eq(forkChip ? [forkChip.getAttribute("href"), forkChip.getAttribute("title")] : null, ["https://example.com/fork", "https://example.com/fork"], "the fork chip links the fork and names it in its title");
  eq(textOf(findClass(forkRow, "meta")[0]).indexOf("fork"), -1, "the author line carries no fork mark");
  eq(textOf(findClass(forkRow, "subject")[0]), "From the fork", "the subject comes from the manifest");
  eq(textOf(findClass(GS.prCard(GS.forkPullItems({ version: 1, items: [Object.assign({}, forkDoc.items[0], { excerpt: "Why the fork changes it" })] })[0]), "excerpt")[0]).trim(), "Why the fork changes it", "a fork pull request row shows the excerpt its manifest entry carries");
  eq(chipText(GS.prCard(item("p", { type: "pull-request", state: "open" }, "Local"))).indexOf("⑂ fork"), -1, "a local pull request row carries no fork chip");
  eq(GS.forkPullItems({ version: 2, items: forkDoc.items }).length, 0, "a manifest at another version reads as no fork pull requests");
  eq(GS.forkPullItems(null).length, 0, "no manifest reads as no fork pull requests");

  console.log("=== the mark of a checked signature ===");
  const ANN = "ann@example.test", BOB = "bob@example.test", MAINT = "maint@example.test";
  const check = (email) => ({ by: "pusher@example.test", on: "2026-06-30", source: "forge_gpg", host: "forge.example", email });
  const mc = (s, time, gitmsg, content, name, email) => ({ hash: sha40(s), short: H(s), authorName: name, authorEmail: email, authorTime: time, content, rawMessage: content, gitmsg, refs: [] });
  const resolved = (commits, checks) => GS.resolveItems(commits.slice().reverse(), false, (hash) => checks[hash] || null);
  const pmH = (h) => Object.assign({ ext: "pm", v: "0.1.0" }, h);
  const marks = (node) => findClass(node, "mark");
  const statement = (email) => "<" + email + ">: pusher@example.test checked the signature on 2026-06-30, with the key that forge.example gave for this address.";
  const titles = (node) => marks(node).map((m) => m.getAttribute("title"));
  const markOf = (m) => m ? [m.tagName, textOf(m), m.getAttribute("href"), m.getAttribute("title"), m.getAttribute("aria-label")] : null;
  const pmCard = (it) => GS.timelineCard(Object.assign({}, it, { _ext: "pm" }));
  const metaOf = (node) => findClass(node, "meta")[0];
  const issueOf = (s, name, email, extra) => mc(s, 1750000000, pmH(Object.assign({ type: "issue", state: "open" }, extra || {})), "Crash", name, email);
  const editOf = (s, of, name, email, state) => mc(s, 1750000100, pmH({ edits: "#commit:" + H(of) + "@gitmsg/pm", state }), "Crash, edited", name, email);
  const [signedIssue] = resolved([issueOf("1", "Ann", ANN)], { [sha40("1")]: check(ANN) });
  const signedCard = pmCard(signedIssue);
  const signedMeta = elems(metaOf(signedCard));
  const mark = marks(signedCard)[0];
  eq([signedMeta.map(firstClass).slice(0, 2), markOf(mark)], [["author", "mark"], ["A", "⚿", "#commit:" + sha40("1") + "@gitmsg/pm", statement(ANN), statement(ANN)]], "the card of a signed item shows the mark after the author as a link to the item page, with the statement of its record as the title and the label and no email after it");
  eq(textOf(metaOf(signedCard)).indexOf(ANN), -1, "the author line of a signed card holds no email of the mark");
  global.location.hash = "#/timeline";
  fire(signedCard, "click", { target: mark });
  eq(global.location.hash, "#/timeline", "a click on the mark of a card opens the page of its link and does not run the click of the card");
  const [unsignedIssue] = resolved([issueOf("2", "Ann", ANN)], {});
  eq(marks(pmCard(unsignedIssue)).length, 0, "an item with no record shows no mark");
  eq(marks(GS.metaRow(Object.assign({}, signedIssue, { marks: { author: check(BOB) } }), "gitmsg/pm")).length, 0, "a record of another address than that of the author on the same line shows no mark");
  const [nameless] = resolved([issueOf("3", "", ANN)], { [sha40("3")]: check(ANN) });
  eq([marks(pmCard(nameless)).map(textOf), textOf(metaOf(pmCard(nameless))).split(ANN).length - 1], [["⚿"], 1], "an author line that shows the email of the record as the author shows it one time");
  const [editedOpen] = resolved([issueOf("4", "Ann", ANN), editOf("5", "4", "Bob", BOB, "open")], { [sha40("4")]: check(ANN), [sha40("5")]: check(BOB) });
  const editedMeta = metaOf(pmCard(editedOpen));
  eq([marks(editedMeta).map(markOf), textOf(findClass(editedMeta, "edited")[0])], [[["A", "⚿", "#commit:" + sha40("4") + "@gitmsg/pm", statement(ANN), statement(ANN)], ["A", "⚿", "#commit:" + sha40("4") + "@gitmsg/pm", statement(BOB), statement(BOB)]], "edited by Bob ⚿"], "an item that another person edited with a record shows the author mark and the editor mark after the editor, each a link to the item page");
  const [editedClosed] = resolved([issueOf("6", "Ann", ANN), editOf("7", "6", "Bob", BOB, "closed")], { [sha40("6")]: check(ANN), [sha40("7")]: check(BOB) });
  eq(marks(pmCard(editedClosed)).length, 0, "a closed card of an item that another person edited shows no mark, because the state word replaces the editor");
  const [editedUnsigned] = resolved([issueOf("8", "Ann", ANN), editOf("9", "8", "Bob", BOB, "open")], { [sha40("8")]: check(ANN) });
  eq(marks(pmCard(editedUnsigned)).length, 0, "an item that another person edited with no record of the edit shows no mark");
  const adopts = "https://example.com/fork#commit:0a0000000001@gitmsg/pm";
  const [signedCopy] = resolved([issueOf("a", "Maint", MAINT, { adopts })], { [sha40("a")]: check(MAINT) });
  eq(textOf(findClass(metaOf(pmCard(signedCopy)), "adopted").pop()), "by Maint ⚿", "a signed copy shows its adopter with the mark after the repository it came from");
  eq(marks(pmCard(signedCopy)).map(markOf), [["A", "⚿", "#commit:" + sha40("a") + "@gitmsg/pm", statement(MAINT), statement(MAINT)]], "a copy shows no author mark, and the adopter mark links the item page");
  const [unsignedCopy] = resolved([issueOf("b", "Maint", MAINT, { adopts })], {});
  eq(textOf(metaOf(pmCard(unsignedCopy))).indexOf(" by "), -1, "a copy with no adopter mark shows no adopter");
  GS.setSiteChecks(new Map([[sha40("c"), check(ANN)]]));
  const signedCommit = GS.commitCard(mc("c", 1750000000, null, "Fix the walk", "Ann", ANN), "trunk", {});
  eq(marks(signedCommit).map(markOf), [["A", "⚿", "#commit:" + sha40("c") + "@trunk", statement(ANN), statement(ANN)]], "a commit card shows the mark of its record after its git author, a link to the commit page");
  eq(textOf(signedCommit).indexOf(ANN), -1, "a signed commit card holds no email of the mark");
  eq(marks(GS.commitCard(mc("c", 1750000000, null, "Fix the walk", "Mallory", "mallory@example.test"), "trunk", {})).length, 0, "a commit card of another author than the person of the record shows no mark");
  const forgeCheck = { by: "pusher@example.test", on: "2026-06-30", source: "forge_signed", host: "github.com", email: "" };
  const forgeStatement = "Signed by github.com with its own key, not by a key of the author. pusher@example.test checked the signature on 2026-06-30.";
  GS.setSiteChecks(new Map([[sha40("g"), forgeCheck], [sha40("h"), Object.assign({}, forgeCheck, { by: "" })]]));
  const forgeCommit = GS.commitCard(mc("g", 1750000000, null, "Merge the branch", "Ann", ANN), "trunk", {});
  const forgeMeta = elems(metaOf(forgeCommit));
  eq([forgeMeta.map(firstClass), marks(forgeCommit).map((m) => m.className), marks(forgeCommit).map(markOf)], [["author", "mark", "reltime", "hash"], ["mark mark-forge"], [["A", "⚿", "#commit:" + sha40("g") + "@trunk", forgeStatement, forgeStatement]]],
    "a commit card of a commit that a forge signed shows the gray mark after the author, before the time and the hash, one link to the commit page with the statement of the forge as the title and the label");
  eq(textOf(metaOf(forgeCommit)).indexOf(ANN), -1, "the author line of a commit that a forge signed holds no email");
  eq(marks(GS.commitCard(mc("h", 1750000000, null, "Merge the branch", "Ann", ANN), "trunk", {})).map((m) => m.getAttribute("title")), ["Signed by github.com with its own key, not by a key of the author. the pusher checked the signature on 2026-06-30."], "a record of the forge with no checker names the pusher");
  const [forgeIssue] = resolved([issueOf("g", "Ann", ANN)], { [sha40("g")]: forgeCheck });
  eq(marks(pmCard(forgeIssue)).length, 0, "an item with a record of the forge shows no mark");
  GS.setSiteChecks(new Map());
  const feed = GS.timelineFeed([{ spec: { ext: "pm", branch: "gitmsg/pm", type: null }, items: [editedClosed] }]);
  const action = feed.find((e) => e._action);
  const actionMeta = action ? metaOf(GS.timelineCard(action)) : null;
  eq(actionMeta ? [textOf(elems(actionMeta)[0]), marks(actionMeta).map(markOf)] : null, ["Bob", [["SPAN", "⚿", null, statement(BOB), statement(BOB)]]], "an action of the timeline shows the plain mark of its own commit after the person who made it, because the page of an edit commit shows no row of the mark");
  const [signedFeedback] = resolved([mc("d", 1750000000, { ext: "review", v: "0.1.0", type: "feedback", "review-state": "approved" }, "Looks right", "Ann", ANN)], { [sha40("d")]: check(ANN) });
  eq(marks(GS.feedbackCard(signedFeedback, false, null)).map(markOf), [["SPAN", "⚿", null, statement(ANN), statement(ANN)]], "a feedback card, which is on the page of its pull request, shows the author mark with its statement and no link");
  const [signedComment] = resolved([mc("e", 1750000000, { ext: "social", v: "0.1.0", type: "comment", "original": "#commit:" + H("1") + "@gitmsg/pm" }, "Same here", "Ann", ANN)], { [sha40("e")]: check(ANN) });
  eq(marks(GS.timelineCard(Object.assign({}, signedComment, { _ext: "social" }))).map(markOf), [["A", "⚿", "#commit:" + sha40("e") + "@gitmsg/social", statement(ANN), statement(ANN)]], "a comment of the timeline shows the author mark, a link to the page of the comment");
  const copyEdit = (s, state) => mc(s, 1750000700, pmH({ edits: "#commit:" + H("f") + "@gitmsg/pm", state }), "Copy, edited", "Bob", BOB);
  const copyChecks = { [sha40("f")]: check(MAINT), [sha40("10")]: check(BOB), [sha40("11")]: check(BOB) };
  const [copyOpen] = resolved([issueOf("f", "Maint", MAINT, { adopts }), copyEdit("10", "open")], copyChecks);
  eq(titles(pmCard(copyOpen)), [statement(BOB), statement(MAINT)], "an open copy that another person edited shows the editor mark and the adopter mark");
  const [copyClosed] = resolved([issueOf("f", "Maint", MAINT, { adopts }), copyEdit("11", "closed")], copyChecks);
  eq([marks(pmCard(copyClosed)).length, textOf(metaOf(pmCard(copyClosed))).indexOf(" by ")], [0, -1], "a closed copy that another person edited shows no mark and no adopter bit, because the state word replaces the editor");
  const feedbackOf = (s, name, email) => mc(s, 1750000000, { ext: "review", v: "0.1.0", type: "feedback", "review-state": "approved" }, "Looks right", name, email);
  const feedbackEdit = mc("13", 1750000100, { ext: "review", v: "0.1.0", edits: "#commit:" + H("12") + "@gitmsg/review", "review-state": "approved" }, "Looks right, edited", "Bob", BOB);
  const [editedFeedback] = resolved([feedbackOf("12", "Ann", ANN), feedbackEdit], { [sha40("12")]: check(ANN), [sha40("13")]: check(BOB) });
  eq([editedFeedback.marks.author ? editedFeedback.marks.author.email : null, marks(GS.feedbackCard(editedFeedback, false, null)).length], [ANN, 0], "a feedback card of a feedback that another person edited shows no author mark, because it shows no editor");
  const [spaced] = resolved([issueOf("14", "Ann", ANN)], { [sha40("14")]: check(" " + ANN + " ") });
  eq(titles(pmCard(spaced)), [statement(ANN)], "the statement of a mark has the email of its record with no outer spaces");
  const forkSigned = GS.forkPullItems({ version: 1, items: [Object.assign({}, forkDoc.items[0], { author: "Ann", email: ANN, check: check(ANN) })] }, "2026-06-30")[0];
  const forkCard = GS.prCard(forkSigned);
  eq([marks(forkCard).map(markOf), findClass(forkCard, "hash")[0].getAttribute("href")], [[["A", "⚿", "#commit:" + sha40("5") + "@gitmsg/review", statement(ANN), statement(ANN)]], "#commit:" + sha40("5") + "@gitmsg/review"], "a fork pull request shows the check of its own entry, a link to the page of the pull request, as its hash");
  const forkForge = GS.forkPullItems({ version: 1, items: [Object.assign({}, forkDoc.items[0], { author: "Ann", email: ANN, check: Object.assign(check(ANN), { source: "forge_signed" }) })] }, "2026-06-30")[0];
  eq(marks(GS.prCard(forkForge)).length, 0, "a fork entry whose check is a record of the forge with an email shows no mark");
  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
