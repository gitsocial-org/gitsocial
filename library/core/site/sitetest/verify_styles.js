// verify_styles.js - computed-style and structure assertions against a real
// browser, the one thing the DOM shim cannot check. Skips without Chrome.
const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");
const chrome = require("./chrome.js");
const cdp = require("./cdp.js");
const GS = require("../assets/gs-core.js");

const ORIGIN = process.env.GS_SITE_ORIGIN || "http://localhost:8000";
const BASE = ORIGIN + "/thread-demo/";
const DIR = path.join(__dirname, "styles");
const FIX = JSON.parse(fs.readFileSync(path.join(__dirname, "parity_fixtures.json"), "utf8"));
const WIDTH = 1280, HEIGHT = 900, BUDGET = 9000;
const PHONE_WIDTH = 390, PHONE_HEIGHT = 844;
const THEMES = { dark: [], light: ["--blink-settings=preferredColorScheme=1"] };

let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };

// UPSTREAM_QUOTE is the subject of the quote of another repository, which has a reply.
const UPSTREAM_QUOTE = "Great point from upstream, quoting for the thread.";

// ROUTES are the surfaces whose styling a change can break. A detail route resolves by subject text on its branch,
// never by position or hash: the fixture rebuilds with new shas and its list order depends on timestamps.
// page opens the generated page of the item, nojs removes its scripts, width sets the viewport, and expect names the selectors that the route is for.
const ROUTES = [
  { name: "home", hash: "#/" },
  { name: "issues", hash: "#/issues" },
  { name: "prs", hash: "#/prs" },
  { name: "timeline", hash: "#/timeline", expect: [".reply-quote", ".reply-quote-head", ".reply-quote-body"] },
  { name: "releases", hash: "#/releases" },
  { name: "memos", hash: "#/memos" },
  { name: "commits", hash: "#/commits" },
  { name: "lists", hash: "#/lists" },
  { name: "board", hash: "#/board", expect: [".board-more", ".tile"] },
  { name: "pr-detail", subject: "Expand notes with more lines", branch: "gitmsg/review" },
  { name: "branch-missing", hash: "#branch:no-such-branch" },
  { name: "quote-detail", subject: UPSTREAM_QUOTE, branch: "gitmsg/social", expect: [".reply-quote", ".reply-quote-source", ".reply-quote-body"] },
  { name: "reply-detail", subject: "Thanks, appreciate it!", branch: "gitmsg/social", expect: [".reply-context"] },
  { name: "parent-missing", subject: "A reply to a code commit.", branch: "gitmsg/social", expect: [".reply-context", ".reply-quote", ".reply-quote-source", ".reply-quote-body"] },
  { name: "issue-versions", subject: "Improve onboarding and setup docs", branch: "gitmsg/pm", expect: [".version-row-meta"] },
  { name: "commit-detail", subject: "Extend notes", branch: "main", expect: [".detail > .detail-meta > .meta"] },
  { name: "tags", hash: "#/tags", expect: [".card"] },
  { name: "tag-detail", hash: "#tag:v1.0", expect: [".detail > .detail-meta > .meta"] },
  { name: "graph", hash: "#/graph", expect: [".graph-meta", ".graph-meta .author"] },
  { name: "search", hash: "#/search/onboarding", expect: [".card"] },
  { name: "file-tree", hash: "#file:notes.txt@main", expect: [".nav-tree-list"] },
  { name: "quote-page-nojs", subject: UPSTREAM_QUOTE, branch: "gitmsg/social", page: true, nojs: true, expect: [".reply-quote", ".reply-quote-body", ".thread"] },
  { name: "pr-page-phone", subject: "Expand notes with more lines", branch: "gitmsg/review", page: true, width: PHONE_WIDTH, expect: [".detail > .card-head"] },
];

// VERDICT_BORDER pins the C.2 state colours a feedback card's left border
// carries; both are theme-independent, so one value holds in light and dark.
const VERDICT_BORDER = { approved: "rgb(31, 157, 85)", changesRequested: "rgb(207, 34, 46)" };

// checkFeedbackCard asserts the feedback variant takes a plain card's padding,
// with a wider left side to clear the border that marks its verdict. cards is a
// list route's .card record, feedback the pull request route's .card.feedback record.
function checkFeedbackCard(theme, cards, feedback) {
  if (!cards || !feedback) {
    ok("feedback card " + theme + ": both records captured", false, "cards=" + !!cards + " feedback=" + !!feedback);
    return;
  }
  const pads = new Set(cards.map((r) => r.padding));
  const fbPads = new Set(feedback.map((r) => r.padding));
  // sides splits a padding into [top, right, bottom, left] lengths in pixels.
  const sides = (p) => { const v = p.split(" ").map(parseFloat); return [v[0], v[1] ?? v[0], v[2] ?? v[0], v[3] ?? v[1] ?? v[0]]; };
  const card = pads.size === 1 ? sides([...pads][0]) : null, fb = fbPads.size === 1 ? sides([...fbPads][0]) : null;
  ok("feedback card " + theme + ": padding is the card's own, wider on the left for the border", !!card && !!fb && card.slice(0, 3).join() === fb.slice(0, 3).join() && fb[3] > card[3],
    "cards=" + [...pads].join("|") + " feedback=" + [...fbPads].join("|"));
  const borders = new Set(feedback.map((r) => r.borderLeftColor));
  ok("feedback card " + theme + ": the verdict rides the left border", borders.has(VERDICT_BORDER.approved) && borders.has(VERDICT_BORDER.changesRequested),
    [...borders].join("|"));
}

// DETAIL_HEAD_SIZE is --fs-h1 at the 16px root, the size the page layer's own h1 carries.
const DETAIL_HEAD_SIZE = "38px";

// DETAIL_HEAD_SHAPE is the head: the h1 subject alone.
const DETAIL_HEAD_SHAPE = /^h1\.subject$/;

// DETAIL_META_SHAPE is the detail meta line the parity fixture names (pageBits): the avatar, the author, the type
// glyph, the time and the hash, then the page's further bits, and no chip.
const DETAIL_META_SHAPE = new RegExp("^" + FIX.metaRow.pageBits.map((c) => (c === "author" ? "(?:a|span)." : c === "hash" ? "a." : "span.") + c.replace("-", "\\-")).join(" > ") + "( > [a-z]+\\.[a-z0-9.-]+)*$");

// checkDetailHead asserts a detail head holds an h1 subject at the page's heading size with the state chip
// after it, and the meta line ends on the hash or a marker bit. head, subject and meta are the detail route's ".detail > .card-head", its h1's and
// ".detail > .detail-meta > .meta" records.
function checkDetailHead(theme, head, subject, meta) {
  if (!head || !subject || !meta) {
    ok("detail head " + theme + ": the records captured", false, "head=" + !!head + " subject=" + !!subject + " meta=" + !!meta);
    return;
  }
  const shapes = head.map((r) => r.shape);
  ok("detail head " + theme + ": the h1 subject alone", shapes.every((s) => DETAIL_HEAD_SHAPE.test(s)), shapes.join(" | "));
  const metas = meta.map((r) => r.shape);
  ok("detail head " + theme + ": the meta line leads with the avatar, the author and the glyph", metas.every((s) => DETAIL_META_SHAPE.test(s)), metas.join(" | "));
  const sizes = new Set(subject.map((r) => r.fontSize));
  ok("detail head " + theme + ": the subject takes the page's h1 size", sizes.size === 1 && sizes.has(DETAIL_HEAD_SIZE), [...sizes].join("|"));
}

// TOPBAR_SHAPE is the detail top bar: the back link, then the one controls row.
const TOPBAR_SHAPE = "a.back > div.page-actions";

// ACTIONS_SHAPE is that row: the raw toggle, then the copy-link control.
const ACTIONS_SHAPE = "div.body-modes.view-modes > button.share-link";

// checkDetailActions asserts the raw toggle and the copy-link control share one
// row. topbar is the detail route's ".detail > .detail-topbar" record, actions
// its ".page-actions" child's.
function checkDetailActions(theme, topbar, actions) {
  if (!topbar || !actions) {
    ok("detail actions " + theme + ": both records captured", false, "topbar=" + !!topbar + " actions=" + !!actions);
    return;
  }
  ok("detail actions " + theme + ": the back link, then one controls row", topbar.every((r) => r.shape === TOPBAR_SHAPE),
    topbar.map((r) => r.shape).join(" | "));
  ok("detail actions " + theme + ": the raw toggle and the copy link share it", actions.every((r) => r.shape === ACTIONS_SHAPE),
    actions.map((r) => r.shape).join(" | "));
}

// META_SHAPE is the meta row skeleton the parity fixture names: the author, a
// link when its email is known, the time, then the hash link, with the edited
// marker as the one trailing bit.
const META_SHAPE = new RegExp("^" + FIX.metaRow.bits.map((c, i) => (i === 0 ? "(?:a|span)." : i === 2 ? "a." : "span.") + c).join(" > ") + "( > span\\.edited)?$");

// checkMetaRow asserts every author-led meta row carries that skeleton. metas is
// a list route's ".meta" record; rows built from other parts are left alone.
function checkMetaRow(theme, metas) {
  if (!metas) {
    ok("meta row " + theme + ": records captured", false, "no .meta record");
    return;
  }
  const led = metas.map((r) => r.shape).filter((s) => /^(?:a|span)\.author/.test(s));
  ok("meta row " + theme + ": the author, the time and the hash in that order", led.length > 0 && led.every((s) => META_SHAPE.test(s)), led.join(" | "));
}

// checkBodyOnlyCard asserts every timeline card leads with its avatar, its glyph
// and its author line, a commit with no glyph, and a body-only card has no head.
// cards is the timeline route's ".card" record.
function checkBodyOnlyCard(theme, cards) {
  if (!cards) {
    ok("body-only card " + theme + ": records captured", false, "no .card record");
    return;
  }
  const shapes = cards.map((r) => r.shape);
  ok("body-only card " + theme + ": the timeline renders one with no head", shapes.some((s) => !s.includes("div.card-head")), shapes.join(" | "));
  ok("body-only card " + theme + ": every card leads with its avatar and its glyph, or a commit with no glyph, then its author line", shapes.every((s) => /^span\.avatar > (?:span\.type-glyph > )?span\.meta/.test(s)) && shapes.some((s) => s.startsWith("span.avatar > span.type-glyph > span.meta")) && shapes.some((s) => s.startsWith("span.avatar > span.meta")), shapes.join(" | "));
}

// checkEditedBit asserts the edited marker and the worded state are plain meta
// bits, never chips. edited is a list route's ".edited" record, markers its
// ".marker" record, chips its ".chip" record.
function checkEditedBit(theme, edited, markers, chips) {
  const bits = (edited || []).concat(markers || []);
  if (!bits.length || !chips) {
    ok("edited marker " + theme + ": both records captured", false, "edited or marker=" + !!bits.length + " chips=" + !!chips);
    return;
  }
  const radii = new Set(chips.map((r) => r.borderRadius));
  ok("edited marker " + theme + ": no pill radius, no chip fill", bits.every((r) => !radii.has(r.borderRadius) && r.backgroundColor === "rgba(0, 0, 0, 0)"),
    bits.map((r) => r.borderRadius + " " + r.backgroundColor).join("|"));
}

// ERR_STYLE pins the C.2 tokens the error notice carries: --danger text on a
// --danger-t1 fill, --pad-panel padding at the 16px root, --r-panel corners.
const ERR_STYLE = { color: "rgb(207, 34, 46)", padding: "9.6px 14.4px", borderRadius: "10px" };

// checkErr asserts the error notice renders from those tokens. err is the
// missing-branch route's ".err" record.
function checkErr(theme, err) {
  if (!err) {
    ok("err notice " + theme + ": record captured", false, "no .err record");
    return;
  }
  const off = Object.keys(ERR_STYLE).filter((k) => err.some((r) => r[k] !== ERR_STYLE[k]));
  ok("err notice " + theme + ": danger text, panel padding and radius from the tokens", off.length === 0,
    off.map((k) => k + "=" + err.map((r) => r[k]).join("|")).join(" "));
  ok("err notice " + theme + ": the danger tint fills it", err.every((r) => r.backgroundColor !== "rgba(0, 0, 0, 0)"),
    err.map((r) => r.backgroundColor).join("|"));
}

// WIDTH_EXPR reports the document against the viewport and names the first box
// crossing the right edge. A fixed element is chrome, not content.
const WIDTH_EXPR = `(function () {
  var vw = document.documentElement.clientWidth;
  var wide = "";
  var all = document.querySelectorAll("body *");
  for (var i = 0; i < all.length && !wide; i++) {
    var el = all[i], box = el.getBoundingClientRect();
    if (!box.width && !box.height) continue;
    if (getComputedStyle(el).position === "fixed") continue;
    if (box.right > vw + 1) wide = el.tagName.toLowerCase() + "." + String(el.className || "").trim().replace(/\\s+/g, ".") + " right=" + Math.round(box.right);
  }
  return { vw: vw, scrollWidth: document.documentElement.scrollWidth, wide: wide };
})()`;

// checkPhoneWidth asserts no route runs past a phone viewport, in the served
// document and in the app it boots into.
async function checkPhoneWidth(bin, item) {
  const routes = [
    { name: "front page", url: "" },
    { name: "front page served", url: "?nojs=1" },
    { name: "list page", url: "issues/index.html" },
    { name: "list page served", url: "issues/index.html?nojs=1" },
    { name: "item page", url: item },
    { name: "item page served", url: item + "?nojs=1" },
    { name: "code route", url: "#/code" },
  ];
  const browser = cdp.launch(bin);
  try {
    for (const route of routes) {
      const page = await cdp.open(browser, PHONE_WIDTH, PHONE_HEIGHT, "light");
      await cdp.load(browser, page, BASE + route.url, BUDGET);
      const got = await cdp.evaluate(browser, page, WIDTH_EXPR);
      await cdp.close(browser, page);
      ok("phone width " + route.name + ": the content stays inside " + PHONE_WIDTH + "px",
        got.vw === PHONE_WIDTH && got.scrollWidth <= PHONE_WIDTH && !got.wide,
        "viewport=" + got.vw + " document=" + got.scrollWidth + " " + got.wide);
    }
  } finally {
    await cdp.quit(browser);
  }
}

// NAV_FOOTER_EXPR reports the sidebar tree's own bound and any nav row painted
// under the pinned brand credit. elementsFromPoint sees what is on screen, so a
// row the tree's scroll box clips is not a hit.
const NAV_FOOTER_EXPR = `(function () {
  var foot = document.querySelector(".nav-footer"), slot = document.getElementById("nav-tree-slot");
  if (!foot || !slot) return { found: false };
  var cs = getComputedStyle(slot), b = foot.getBoundingClientRect(), hits = {};
  for (var y = Math.ceil(b.top) + 1; y < b.bottom - 1; y += 4) {
    for (var x = Math.ceil(b.left) + 1; x < b.right - 1; x += 8) {
      var stack = document.elementsFromPoint(x, y);
      for (var i = 0; i < stack.length; i++) {
        var el = stack[i];
        if (el.closest(".nav-footer")) continue;
        if (el.matches("#nav a, #nav .nav-section, .tree-row")) hits[(el.textContent || "").trim().slice(0, 40)] = 1;
      }
    }
  }
  return { found: true, maxHeight: cs.maxHeight, overflowY: cs.overflowY, rows: slot.querySelectorAll(".tree-row").length,
    clientHeight: slot.clientHeight, hits: Object.keys(hits) };
})()`;

// CODE_TOGGLE_EXPR clicks the Code item twice on the code route and reports the slot's display after each click.
const CODE_TOGGLE_EXPR = `(function () {
  var link = document.getElementById("nav-code"), slot = document.getElementById("nav-tree-slot");
  if (!link || !slot) return { hidden: false, shown: false, hash: location.hash };
  link.click();
  var hidden = getComputedStyle(slot).display === "none" && !link.classList.contains("tree-open");
  link.click();
  var shown = getComputedStyle(slot).display !== "none" && link.classList.contains("tree-open");
  return { hidden: hidden, shown: shown, hash: location.hash };
})()`;

// NAV_COLLAPSE_EXPR collapses the sidebar and reports where the handle ends and the content begins.
const NAV_COLLAPSE_EXPR = `(function () {
  document.getElementById("nav-collapse").click();
  var handle = document.getElementById("nav-handle").getBoundingClientRect(), view = document.getElementById("view");
  var first = view.firstElementChild ? view.firstElementChild.getBoundingClientRect() : view.getBoundingClientRect();
  document.getElementById("nav-handle").click();
  return { handleBottom: Math.round(handle.bottom), contentTop: Math.round(first.top) };
})()`;

// checkNavFooter asserts the sidebar tree is bounded and no nav row runs under
// the credit pinned at the sidebar's bottom.
async function checkNavFooter(bin) {
  const browser = cdp.launch(bin);
  try {
    const page = await cdp.open(browser, WIDTH, HEIGHT, "light");
    await cdp.load(browser, page, BASE + "#/code", BUDGET);
    const got = await cdp.evaluate(browser, page, NAV_FOOTER_EXPR);
    const toggled = await cdp.evaluate(browser, page, CODE_TOGGLE_EXPR);
    const collapsed = await cdp.evaluate(browser, page, NAV_COLLAPSE_EXPR);
    await cdp.close(browser, page);
    if (!got.found) {
      ok("sidebar tree: the code route fills the slot", false, "no .nav-footer or #nav-tree-slot");
      return;
    }
    const bound = got.maxHeight !== "none" && parseFloat(got.maxHeight) > 0 && got.overflowY === "auto";
    ok("sidebar tree: it scrolls inside its own box", bound, "max-height=" + got.maxHeight + " overflow-y=" + got.overflowY);
    ok("sidebar tree: the box holds the cap", got.clientHeight <= parseFloat(got.maxHeight), "height=" + got.clientHeight + " cap=" + got.maxHeight);
    ok("sidebar tree: no nav row runs under the credit at " + WIDTH + "x" + HEIGHT, got.hits.length === 0, got.hits.join(" | "));
    ok("sidebar tree: a click on Code hides it, and a second click shows it", toggled.hidden && toggled.shown && toggled.hash === "#/code", JSON.stringify(toggled));
    ok("collapsed sidebar: the content starts under the handle", collapsed.contentTop >= collapsed.handleBottom, JSON.stringify(collapsed));
  } finally {
    await cdp.quit(browser);
  }
}

// PROSE_EXPR puts the block shapes of a document and the class lines of a page in the served page, and reports their boxes.
const PROSE_EXPR = `(function () {
  var words = "word ".repeat(120), img = '<img width="10" height="10" src="data:,">';
  var page = document.getElementById("gs-page"), box = document.createElement("div");
  box.className = "markdown";
  box.innerHTML = '<p id="t-p">' + words + '</p><details id="t-d" open><summary>s</summary><p id="t-dp">' + words + '</p></details><ul id="t-u"><li>' + words + img + '</li></ul>'
    + '<div align="center"><p id="t-c">' + words + '</p></div><center id="t-l">' + img + '</center><p id="t-n">next</p>'
    + '<pre id="t-r"><code>raw</code></pre><pre class="codeblock" id="t-k"><code>fence</code></pre>';
  page.append(box);
  ["meta", "notice", "empty"].forEach(function (name) {
    var p = document.createElement("p");
    p.className = name; p.id = "t-" + name; p.textContent = words;
    page.append(p);
  });
  var card = document.createElement("div");
  card.className = "card";
  card.innerHTML = '<div class="markdown"><div class="fs-wrap"><div class="fs-btns" id="t-b"><button class="copy-btn">c</button></div><pre class="codeblock"><code>x</code></pre></div></div>';
  page.append(card);
  var get = function (id) { return document.getElementById("t-" + id); };
  var width = function (id) { return Math.round(get(id).getBoundingClientRect().width); };
  var gap = function (a, b) { return Math.round(get(b).getBoundingClientRect().top - get(a).getBoundingClientRect().bottom); };
  var code = function (id) { return getComputedStyle(get(id).firstChild).fontSize; };
  return { column: width("k"), p: width("p"), detailsP: width("dp"), listWithImage: width("u"), centered: width("c"), meta: width("meta"), notice: width("notice"), empty: width("empty"),
    afterDetails: gap("d", "u"), afterCenter: gap("l", "n"), raw: code("r"), fence: code("k"), fencePad: [getComputedStyle(get("k")).paddingTop, getComputedStyle(get("k")).paddingBottom], touch: matchMedia("(hover: none)").matches, buttons: getComputedStyle(get("b")).display };
})()`;

// checkProse asserts the measure, the gaps and the code size of the block shapes that a document can hold.
async function checkProse(bin) {
  const browser = cdp.launch(bin);
  try {
    const page = await cdp.open(browser, WIDTH, HEIGHT, "light");
    await cdp.load(browser, page, BASE + "?nojs=1", BUDGET);
    const got = await cdp.evaluate(browser, page, PROSE_EXPR);
    await cdp.close(browser, page);
    const seen = JSON.stringify(got);
    ok("prose: a paragraph stops at the measure", got.p < got.column, seen);
    ok("prose: a paragraph in details and a list with an image stop at the measure", got.detailsP <= got.p && got.listWithImage <= got.p, seen);
    ok("prose: centered text takes the column", got.centered === got.column, seen);
    ok("prose: the meta, notice and empty lines of a page take the column", [got.meta, got.notice, got.empty].every((w) => w === got.column), seen);
    ok("prose: a raw HTML block has a gap below it", got.afterDetails >= 12 && got.afterCenter >= 12, seen);
    ok("prose: raw pre code has the size of a fenced block", got.raw === got.fence, seen);
    ok("prose: the text of a code block is in its vertical center", got.fencePad[0] === got.fencePad[1], seen);
    const phone = await cdp.open(browser, PHONE_WIDTH, PHONE_HEIGHT, "light");
    await cdp.send(browser, "Emulation.setTouchEmulationEnabled", { enabled: true }, phone.sessionId);
    await cdp.load(browser, phone, BASE + "?nojs=1", BUDGET);
    const touch = await cdp.evaluate(browser, phone, PROSE_EXPR);
    await cdp.close(browser, phone);
    ok("prose: a card shows no code buttons on a touch screen", touch.touch && touch.buttons === "none", JSON.stringify(touch));
  } finally {
    await cdp.quit(browser);
  }
}

// LEVEL_EXPR gives the vertical center of the repository name and of the first line of the view.
const LEVEL_EXPR = `(() => {
  const center = (e) => { const r = e.getBoundingClientRect(); return (r.top + r.bottom) / 2; };
  return [".nav-header .repo-title", "#view h1, #view .home-head, #view .breadcrumb, #gs-page .heading-row h1"].map((s) => center(document.querySelector(s)));
})()`;

// checkLevel asserts that the first line of a view has its center at the center of the repository name, in the app and on a page.
async function checkLevel(bin) {
  const browser = cdp.launch(bin);
  try {
    for (const at of ["#/", "#/timeline", "#/code", "issues/index.html?nojs=1"]) {
      const page = await cdp.open(browser, WIDTH, HEIGHT, "light");
      await cdp.load(browser, page, BASE + at, BUDGET);
      const [name, line] = await cdp.evaluate(browser, page, LEVEL_EXPR);
      await cdp.close(browser, page);
      ok("level: the first line of " + at + " is level with the repository name", Math.abs(name - line) <= 0.5, name + " " + line);
    }
  } finally {
    await cdp.quit(browser);
  }
}

// MARKS_EXPR gives, by glyph, how far the center of its ink is from the center of its title, the middle of a capital and a small letter.
const MARKS_EXPR = `(() => {
  const canvas = document.createElement("canvas").getContext("2d");
  const center = (e, text) => {
    const style = getComputedStyle(e);
    canvas.font = style.fontWeight + " " + style.fontSize + " " + style.fontFamily;
    const ink = canvas.measureText(text), mark = document.createElement("span");
    mark.style.cssText = "display:inline-block;width:0;height:0";
    e.prepend(mark);
    const base = mark.getBoundingClientRect().bottom;
    mark.remove();
    return base + (ink.actualBoundingBoxDescent - ink.actualBoundingBoxAscent) / 2;
  };
  const found = {};
  for (const card of document.querySelectorAll(".card")) {
    const glyph = card.querySelector(":scope > .type-glyph"), title = card.querySelector(".subject, .body");
    if (!glyph || !glyph.textContent || !title) continue;
    const off = center(glyph, glyph.textContent) - (center(title, "H") + center(title, "x")) / 2;
    if (!(Math.abs(off) <= Math.abs(found[glyph.textContent]))) found[glyph.textContent] = +off.toFixed(1);
  }
  return found;
})()`;

// checkMarks asserts that each type glyph of a card is level with the title, in the app and on a page, at both widths.
async function checkMarks(bin) {
  const browser = cdp.launch(bin);
  try {
    for (const width of [WIDTH, PHONE_WIDTH]) {
      const seen = {};
      for (const at of ["#/timeline", "#/issues", "#/memos", "#/branches", "#/tags", "#/lists", "posts/index.html?nojs=1"]) {
        const page = await cdp.open(browser, width, HEIGHT, "light");
        await cdp.load(browser, page, BASE + at, BUDGET);
        for (const [glyph, off] of Object.entries(await cdp.evaluate(browser, page, MARKS_EXPR))) if (!(Math.abs(off) <= Math.abs(seen[glyph]))) seen[glyph] = off;
        await cdp.close(browser, page);
      }
      ok("marks: the glyphs at " + width + " px are found", Object.keys(seen).length >= 9, JSON.stringify(seen));
      ok("marks: each glyph at " + width + " px is level with its title", Object.values(seen).every((off) => Math.abs(off) <= 1), JSON.stringify(seen));
    }
  } finally {
    await cdp.quit(browser);
  }
}

// checkOneLine asserts that the one-line level of the text button makes no comment higher than its excerpt.
async function checkOneLine(bin, hash) {
  const browser = cdp.launch(bin);
  try {
    const page = await cdp.open(browser, WIDTH, HEIGHT, "light");
    await cdp.load(browser, page, BASE + hash, BUDGET);
    const heights = () => cdp.evaluate(browser, page, '[...document.querySelectorAll("#view .card.comment")].map((c) => c.getBoundingClientRect().height)');
    const excerpts = await heights();
    const level = await cdp.evaluate(browser, page, 'const b = document.querySelector("#view .cards-toggle"); b.click(); b.click(); b.closest(".thread").className');
    const lines = await heights();
    await cdp.close(browser, page);
    ok("text button: one line is not higher than the excerpt", /cards-compact/.test(level) && lines.length > 0 && lines.every((h, i) => h <= excerpts[i] + 0.5), JSON.stringify([level, excerpts, lines]));
  } finally {
    await cdp.quit(browser);
  }
}

// CHROME_TIMEOUT stops a Chrome that hangs, in milliseconds; a capture takes a few seconds.
const CHROME_TIMEOUT = 60000;

// capture runs one route in one theme and returns the probe's record.
function capture(bin, url, flags) {
  const args = ["--headless", "--disable-gpu", "--hide-scrollbars", cdp.KEYCHAIN,
    "--window-size=" + WIDTH + "," + HEIGHT, "--virtual-time-budget=" + BUDGET,
    ...flags, "--dump-dom", url];
  const dom = execFileSync(bin, args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024, stdio: ["ignore", "pipe", "ignore"], timeout: CHROME_TIMEOUT });
  const m = /data-gs-styles="([^"]*)"/.exec(dom);
  if (!m) return null;
  const unescaped = m[1].replace(/&quot;/g, '"').replace(/&gt;/g, ">").replace(/&lt;/g, "<").replace(/&amp;/g, "&");
  return JSON.parse(unescaped);
}

// captureAt runs one route in one theme at a viewport width under the window floor of Chrome, through CDP.
async function captureAt(bin, url, theme, width) {
  const browser = cdp.launch(bin);
  try {
    const page = await cdp.open(browser, width, PHONE_HEIGHT, theme);
    await cdp.load(browser, page, url, BUDGET);
    const styles = await cdp.evaluate(browser, page, 'document.documentElement.getAttribute("data-gs-styles")');
    await cdp.close(browser, page);
    return styles ? JSON.parse(styles) : null;
  } finally {
    await cdp.quit(browser);
  }
}

// resolveShort finds the short hash of the item or commit whose subject is the route's on its branch, through the reader of the app.
async function resolveShort(route) {
  const ctx = GS.newContext(BASE);
  const ext = (GS.COMMIT_VIEW[route.branch] || {}).ext;
  const items = ext ? await GS.loadExtItems(ctx, ext) : (await GS.loadBranchLogWindow(ctx, route.branch)).items;
  const found = items.find((it) => (it.content || "").split("\n")[0] === route.subject);
  return found ? (found.commit || found).short : "";
}

// routeUrl gives the probed address of a route: the generated page of its item or the app, then its hash.
function routeUrl(route, short) {
  const hash = route.hash || (route.page ? "" : "#commit:" + short + "@" + route.branch);
  return BASE + (route.page ? "i/" + short + ".html" : "") + "?probe=1" + (route.nojs ? "&nojs=1" : "") + hash;
}

async function main() {
  // The one loading icon: no shell asset says the loading words, and reduced
  // motion swaps the spin for a pulse. File greps, so they run without Chrome.
  {
    const assets = path.join(__dirname, "..", "assets");
    const hits = [];
    for (const name of fs.readdirSync(assets).filter((n) => /\.(js|css|html)$/.test(n))) {
      const text = fs.readFileSync(path.join(assets, name), "utf8");
      for (const phrase of ["Loading…", "Loading diff…", "Diffing…"]) if (text.includes(phrase)) hits.push(name + ": " + phrase);
    }
    ok("no shell asset carries loading text", hits.length === 0, hits.join(" | "));
    const full = fs.readFileSync(path.join(assets, "pages-full.css"), "utf8");
    ok("reduced motion stops the spinner's turn", /@media \(prefers-reduced-motion: reduce\)\s*\{[\s\S]*?\.spinner::before/.test(full), "no reduced-motion rule for .spinner");
    const core = fs.readFileSync(path.join(assets, "pages-core.css"), "utf8");
    ok("reduced motion pulses the boot ring too", /@media \(prefers-reduced-motion: reduce\)\s*\{[\s\S]*?html\.gs-boot body::before/.test(core), "no reduced-motion rule for the boot ring");
  }
  const bin = chrome.find();
  if (!bin) {
    console.log("SKIP: no Chrome found (set CHROME to override)");
    console.log("\n" + pass + " passed, " + fail + " failed");
    process.exit(fail ? 1 : 0);
  }
  const update = process.env.GS_STYLES_UPDATE === "1";
  if (update) fs.mkdirSync(DIR, { recursive: true });
  const listCards = {}, listMetas = {}, listChips = {}, listEdited = {}, listMarkers = {}, feedbackCards = {}, detailHeads = {}, detailSubjects = {}, detailMetas = {}, errNotices = {}, timelineCards = {};
  const detailTopbars = {}, detailActions = {};
  // Each subject resolves before the first capture: a capture blocks the process, and the server closes the idle connection of the reader.
  const shorts = {};
  for (const route of ROUTES) shorts[route.name] = route.subject ? await resolveShort(route) : "";
  const detailShort = shorts["pr-detail"];
  for (const route of ROUTES) {
    const short = shorts[route.name];
    if (route.subject && !short) { ok(route.name + ": resolved by subject", false, "no row matching " + JSON.stringify(route.subject)); continue; }
    const url = routeUrl(route, short);
    for (const [theme, flags] of Object.entries(THEMES)) {
      const got = route.width ? await captureAt(bin, url, theme, route.width) : capture(bin, url, flags);
      if (!got) { ok(route.name + " " + theme + ": probe returned data", false, "no data-gs-styles on " + url); continue; }
      for (const sel of route.expect || []) ok(route.name + " " + theme + ": draws " + sel, !!got[sel], "no " + sel + " on " + url);
      if (route.name === "issues") { listCards[theme] = got[".card"]; listMetas[theme] = got[".meta"]; }
      // The timeline shows items in every state, so the edited marker and the worded state are captured there, not on a list that opens on Open.
      if (route.name === "timeline") { timelineCards[theme] = got[".card"]; listChips[theme] = got[".chip"]; listEdited[theme] = got[".edited"]; listMarkers[theme] = got[".marker"]; }
      if (route.name === "branch-missing") errNotices[theme] = got[".err"];
      if (route.name === "pr-detail") {
        feedbackCards[theme] = got[".card.feedback"];
        detailHeads[theme] = got[".detail > .card-head"];
        detailSubjects[theme] = got[".detail > .card-head > h1.subject"];
        detailMetas[theme] = got[".detail > .detail-meta > .meta"];
        detailTopbars[theme] = got[".detail > .detail-topbar"];
        detailActions[theme] = got[".detail > .detail-topbar > .page-actions"];
      }
      const file = path.join(DIR, route.name + "." + theme + ".json");
      if (update) { fs.writeFileSync(file, JSON.stringify(got, null, 2) + "\n"); continue; }
      if (!fs.existsSync(file)) { ok(route.name + " " + theme + ": baseline exists", false, "missing " + path.basename(file) + "; capture with GS_STYLES_UPDATE=1"); continue; }
      const want = JSON.parse(fs.readFileSync(file, "utf8"));
      const diffs = [];
      for (const sel of new Set([...Object.keys(want), ...Object.keys(got)])) {
        const a = want[sel], b = got[sel];
        if (!a) { diffs.push(sel + ": appeared"); continue; }
        if (!b) { diffs.push(sel + ": vanished"); continue; }
        const av = a.map((r) => JSON.stringify(r)), bv = b.map((r) => JSON.stringify(r));
        for (const v of av) if (!bv.includes(v)) diffs.push(sel + ": variant gone " + v.slice(0, 120));
        for (const v of bv) if (!av.includes(v)) diffs.push(sel + ": variant new " + v.slice(0, 120));
      }
      ok(route.name + " " + theme + ": styles and structure match the baseline", diffs.length === 0, diffs.slice(0, 6).join("; "));
    }
  }
  if (!update) for (const theme of Object.keys(THEMES)) {
    checkFeedbackCard(theme, listCards[theme], feedbackCards[theme]);
    checkMetaRow(theme, listMetas[theme]);
    checkEditedBit(theme, listEdited[theme], listMarkers[theme], listChips[theme]);
    checkBodyOnlyCard(theme, timelineCards[theme]);
    checkErr(theme, errNotices[theme]);
    checkDetailHead(theme, detailHeads[theme], detailSubjects[theme], detailMetas[theme]);
    checkDetailActions(theme, detailTopbars[theme], detailActions[theme]);
  }
  if (!update) {
    ok("phone width: the item page resolved", detailShort !== "", "no pull request row to open");
    if (detailShort) await checkPhoneWidth(bin, "i/" + detailShort + ".html");
    await checkNavFooter(bin);
    await checkProse(bin);
    await checkOneLine(bin, "#commit:" + shorts["reply-detail"] + "@gitmsg/social");
    await checkLevel(bin);
    await checkMarks(bin);
  }
  if (update) console.log("baselines written to " + DIR);
  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((err) => { console.error(err); process.exit(1); });
