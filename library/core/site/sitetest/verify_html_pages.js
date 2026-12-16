const SHELL = require("./shellrev.js");
// verify_html_pages.js - the push-generated static HTML page layer on the live
// fixture (M3-M5): guard-gated generation, item pages with threads inlined,
// type list pages + chain, the timeline front page (code commits + README),
// sitemap/robots coverage, and the guards-off bucket carrying zero page keys.
// Pure HTTP over the served fixture, except one home view booted under the shim.
require("./shim.js");
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const ORIGIN = process.env.GS_SITE_ORIGIN || "http://localhost:8000";
const TD = ORIGIN + "/" + (process.env.GS_SITE_BUCKET || "thread-demo") + "/";
const OTHER = ORIGIN + "/" + (process.env.GS_SITE_BUCKET_EMPTY || "other-demo") + "/";

// get fetches one served key, returning { status, text }.
async function get(url) {
  const res = await fetch(url);
  return { status: res.status, text: res.status === 200 ? await res.text() : "" };
}

// pageLocs extracts <loc> values from a sitemap urlset.
function pageLocs(xml) {
  return [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
}

// REPLY_TEXT is one fixture reply's body, which the parent post's thread page inlines.
const REPLY_TEXT = "Congrats, this is huge!";

(async () => {
  // The canonical base is whatever the fixture's site.url was at build time
  // (an ephemeral locals3 port); suites map it onto the served origin.
  const cfg = JSON.parse((await get(TD + ".gitsocial/site/site-config.json")).text);
  ok("site-config carries the guards + url", cfg.publish === "true" && cfg.pages === "true" && /^http:\/\/127\.0\.0\.1:\d+\/thread-demo\/$/.test(cfg.url), JSON.stringify(cfg));
  const toServed = (loc) => TD + loc.slice(cfg.url.length);

  console.log("\n--- Front page (index.html: the entry flip) ---");
  const front = await get(TD + "index.html");
  ok("index.html served", front.status === 200);
  ok("index.html is the GENERATED front page", /id="gs-page"/.test(front.text) && /name="gs-route" content="\/"/.test(front.text));
  ok("front carries the site title", /Thread Demo/.test(front.text));
  // The front page IS the app's home landing (the upgrade re-renders the same
  // thing): one section, its head line, the root entries, then the README.
  ok("the head line is the branch chip, then the tip commit, each a link",
    /<div class="home-head"><a class="chip" href="[^"]*index\.html#branch:main">⎇ main<\/a> <a class="home-commit" href="[^"]*index\.html#commit:[0-9a-f]{12}@main"><span class="home-row-subject">Add python and rust sources<\/span> <span class="meta"><span class="author"[^>]*>[^<]+<\/span> · <span class="reltime" title="[^"]+">\d{4}-\d{2}-\d{2}<\/span> · <span class="hash">[0-9a-f]{12}<\/span><\/span><\/a><\/div>/.test(front.text));
  // The sidebar counts are the app's alone: a count baked into a sealed page would go stale.
  ok("a served page's sidebar carries no counts", !/nav-count/.test(front.text.replace(/<style data-gs-core>[\s\S]*?<\/style>/, "")));
  ok("front lists the root files as one-line links, a file with a page linking its page", /<a class="home-row" href="[^"]*\/f\/notes\.html"><span class="gs-icon tree-icon"><svg [^]*?<\/svg><\/span><span class="home-row-subject">notes\.txt<\/span><\/a>/.test(front.text));
  ok("the section shows two rows and folds the rest behind its chevron, under a fade",
    /<div class="home-files">(<a class="home-row"[^\n]*?<\/a>\n){2}<details class="home-more"><summary class="home-toggle" aria-label="Show all"><span class="gs-icon chevron"><svg [^]*?<\/details><div class="home-fade"><\/div><\/div>/.test(front.text));
  ok("the section carries no label and no activity rows", !/>Show all|>See more|Recent activity/.test(front.text));
  ok("the README follows the section", front.text.indexOf("Showcase fixture.") > front.text.indexOf('class="home-section"'));
  // The pages' styling is the shell's own two sheets: the inlined core (tokens,
  // theme gates, page-structural rules) plus the linked pages-full.css, which
  // carries the class vocabulary — so a page rule that exists anywhere else is
  // a rule the app would not agree with.
  const css = await get(TD + SHELL + "pages-full.css");
  ok("pages-full.css is served", css.status === 200);
  ok("pages-full.css carries the class vocabulary the front page's markup needs", /\.card\s*\{/.test(css.text) && /\.card-head\s*\{/.test(css.text) && /\.type-glyph\s*\{/.test(css.text), "len=" + css.text.length);
  // The chip vocabulary is the app's own (.chip.state fills, verdict tints,
  // chip-retracted).
  ok("pages-full.css styles the app's chip classes", /\.chip\.state\s*\{/.test(css.text) && /\.chip\.verdict-approved\s*\{/.test(css.text) && /\.chip\.chip-retracted\s*\{/.test(css.text));
  // The inlined core carries the page-structural rules (scoped to #gs-page) and
  // gates dark on the boot-stamped theme class with a media fallback.
  ok("front inlines the core sheet with the page-structural rules", /<style data-gs-core>/.test(front.text) && /:where\(#gs-page\) h2/.test(front.text));
  // The sidebar and the home section are shared vocabulary, so the core
  // sheet — inlined, hence live before pages-full.css lands — carries them.
  ok("the inlined core carries the shared sidebar and home vocabulary", /\.nav-list a/.test(front.text) && /\.nav-icon\s*\{/.test(front.text) && /\.home-row\s*\{/.test(front.text) && /\.home-toggle\s*\{/.test(front.text) && /\.nav-hamburger\s*\{/.test(front.text));
  ok("the front page's sidebar carries the narrow-screen toggle and its hamburger", front.text.includes('class="page-nav-toggle"') && front.text.includes('for="page-nav-toggle"'));
  ok("the inlined core gates dark on the stored-theme class with a media fallback", /html\.dark-mode/.test(front.text) && /@media \(prefers-color-scheme: ?dark\)/.test(front.text) && /html\.light-mode/.test(front.text));
  ok("front links pages-full.css", front.text.includes('<link rel="stylesheet" href="./' + SHELL + 'pages-full.css">'));
  ok("front references gs-upgrade.js (defer)", front.text.includes('<script defer src="./' + SHELL + 'gs-upgrade.js">'));
  ok("front carries the CSP meta", /Content-Security-Policy/.test(front.text));
  ok("front CSP script-src permits eval (lazy grammar loader)", /script-src[^"]*'unsafe-eval'/.test(front.text));
  ok("front CSP media-src permits blob (inline video)", /media-src[^"]*blob:/.test(front.text));
  ok("front canonical points at the site root", front.text.includes('<link rel="canonical" href="' + cfg.url + '">'));
  ok("front carries no 'open in app' link", !/open in app/.test(front.text));
  ok("gs-upgrade.js is served", (await get(TD + SHELL + "gs-upgrade.js")).status === 200);
  ok("pages-core.css is served", (await get(TD + SHELL + "pages-core.css")).status === 200);

  console.log("\n--- robots.txt + sitemap.xml ---");
  const robots = await get(TD + "robots.txt");
  ok("robots.txt served", robots.status === 200);
  ok("robots allows all and names the sitemap", robots.text.includes("User-agent: *") && robots.text.includes("Allow: /") && robots.text.includes("Sitemap: " + cfg.url + "sitemap.xml"), robots.text);
  ok("robots has no .gitsocial Disallow", !/Disallow/.test(robots.text));
  const sitemap = await get(TD + "sitemap.xml");
  ok("sitemap.xml served as a urlset", sitemap.status === 200 && /<urlset/.test(sitemap.text));
  const locs = pageLocs(sitemap.text);
  ok("sitemap covers the site root", locs[0] === cfg.url, locs[0]);
  const itemLocs = locs.filter((l) => l.includes("/i/"));
  ok("sitemap covers a real item-page set", itemLocs.length >= 15, "items=" + itemLocs.length);
  ok("every sitemap loc is under site.url", locs.every((l) => l.startsWith(cfg.url)));
  const pages = [];
  for (const loc of itemLocs) {
    const p = await get(toServed(loc));
    if (p.status === 200 && /id="gs-page"/.test(p.text)) pages.push(p.text);
  }
  ok("every sitemapped item page serves with the mount div", pages.length === itemLocs.length, pages.length + "/" + itemLocs.length);
  ok("sitemap lastmod is W3C dates", /<lastmod>\d{4}-\d{2}-\d{2}<\/lastmod>/.test(sitemap.text));

  ok("every item page references gs-upgrade.js (defer)", pages.every((p) => p.includes('<script defer src="../' + SHELL + 'gs-upgrade.js">')), "some item page missing the upgrade script");
  ok("no item page carries an 'open in app' link", pages.every((p) => !/open in app/.test(p)), "an item page still links 'open in app'");
  ok("every item page carries the CSP meta", pages.every((p) => /Content-Security-Policy/.test(p)));
  ok("every item page CSP permits eval (lazy grammar loader)", pages.every((p) => /script-src[^"]*'unsafe-eval'/.test(p)));
  ok("every item page CSP permits blob media (inline video)", pages.every((p) => /media-src[^"]*blob:/.test(p)));

  console.log("\n--- Item pages: threads, edits, feedback ---");
  const thread = pages.find((p) => p.includes("Shipping the S3 static site reader this week."));
  ok("thread root has a page", !!thread);
  ok("thread inlines direct replies", !!thread && thread.includes(REPLY_TEXT) && thread.includes("What about generation-mode buckets?"));
  ok("thread inlines nested replies in order", !!thread && thread.indexOf("Thanks, appreciate it!") > thread.indexOf(REPLY_TEXT) && thread.includes("Seconded, well earned."));
  ok("a nested reply sits on its parent's rail, with no reply-to bit", !!thread && /<div class="comment-row"><div class="thread-rail"><span class="rail-guide"><\/span><\/div><article class="card comment">/.test(thread) && !/reply to /.test(thread));
  const replies = thread ? thread.split('<article class="card comment">').slice(1) : [];
  // AV is the avatar every card with an author line leads with: one of twelve hue classes, the author in its title.
  const AV = /<span class="avatar av-(?:\d|1[01])" title="[^"]+">[^<]+<\/span>/.source;
  const replyRe = new RegExp("^\n" + AV + /<span class="type-glyph tg-comment" title="comment">↩<\/span><span class="meta"><(?:a|span) class="author"[^\n]*<\/span>\n<div class="body body-clamp">/.source);
  ok("a reply card leads with its avatar and its glyph, then its author line, then its body under the clamp", replies.length > 0 && replies.every((r) => replyRe.test(r)), replies[0] && replies[0].slice(0, 300));
  const threadPage = thread ? (/<link rel="canonical" href="[^"]*\/i\/([0-9a-f]{12})\.html">/.exec(thread) || [])[1] : "";
  ok("a reply's author line reads author, date, hash, the hash opening the page of its root", !!threadPage && replies.length > 0 && replies.every((r) => new RegExp(/<span class="meta"><(?:a|span) class="author"[^>]*>[^<]*<\/(?:a|span)> · <span class="reltime" title="[^"]+">\d{4}-\d{2}-\d{2}<\/span> · <a class="hash" href="\.\.\/i\//.source + threadPage + /\.html">[0-9a-f]{12}<\/a>/.source).test(r)), replies[0] && replies[0].slice(0, 400));
  // A post is the root of its own page, feed entry and OG card, and its first
  // line names it on every other surface, so it keeps that line as its heading.
  // The body-only rule is for replies and for a repost's absent content.
  ok("post page keeps its first line as the heading", !!thread && /<h1 class="subject">Shipping the S3 static site reader this week\.<\/h1>/.test(thread), thread && thread.slice(thread.indexOf("<nav>"), thread.indexOf("<nav>") + 300));
  const edited = pages.find((p) => p.includes("Improve onboarding and setup docs"));
  ok("edited issue renders the resolved version", !!edited);
  ok("edited issue carries closed chip + edited marker", !!edited && /class="chip state closed">closed/.test(edited) && /<span class="edited" title="[^"]+">edited<\/span>/.test(edited));
  // Both renderers head a detail with one card head holding the h1 subject alone;
  // the meta line leads with the avatar and the author and ends with the hash and the state pill.
  // A body-only root (a quote) promotes no first line, so it heads with none.
  ok("an item page carries at most one h1, always the card head's", pages.every((p) => (p.match(/<h1/g) || []).length <= 1 && (!/<h1/.test(p) || /<div class="card-head"><h1 class="subject">/.test(p))), "a page heads with something other than one card-head h1");
  ok("a state pill ends the detail meta line, not the head", !!edited && /<div class="card-head"><h1 class="subject">[^<]*<\/h1><\/div>/.test(edited) && /<span class="chip state closed">closed<\/span><\/span>/.test(edited), edited && edited.slice(edited.indexOf('<div class="card-head">'), edited.indexOf('<div class="card-head">') + 200));
  ok("the detail meta line leads with the avatar, the author and the glyph, then the time and hash", !!edited && new RegExp('<div class="detail-meta">' + AV + '<span class="meta">' + /<a class="author" href="\.\.\/index\.html#\/search\/author%3A[^"]+"[^>]*>[^<]*<\/a> <span class="type-glyph tg-closed" title="issue · closed">☑<\/span> · <span class="reltime" title="[^"]+">\d{4}-\d{2}-\d{2}<\/span> · <a class="hash" href="[0-9a-f]{12}\.html">[0-9a-f]{12}<\/a>/.source).test(edited), edited && edited.slice(edited.indexOf('<div class="detail-meta">'), edited.indexOf('<div class="detail-meta">') + 400));
  ok("the hash or the edited marker, then the state pill, ends the meta line, with no type word", !!edited && /<a class="hash"[^>]*>[0-9a-f]{12}<\/a>(?: · <span class="edited"[^>]*>[^<]*<\/span>)? <span class="chip state closed">closed<\/span><\/span>/.test(edited));
  const pr = pages.find((p) => p.includes("Expand notes with more lines"));
  ok("PR page exists", !!pr);
  ok("PR page inlines line-anchored feedback", !!pr && pr.includes("This wording is clearer, nice.") && pr.includes("notes.txt:2"));
  ok("PR page shows range anchors and the suggestion as a state chip", !!pr && pr.includes("notes.txt:4-5") && /<span class="chip state chip-suggestion">suggestion<\/span>/.test(pr) && !/<span class="meta">[^\n]*suggestion/.test(pr));
  ok("PR page renders feedback as the app's card variant", !!pr && /<article class="card feedback verdict-approved">/.test(pr) && /<article class="card feedback verdict-changes-requested">/.test(pr));
  ok("PR page carries the verdict and the anchor as chips of a chip row before the text", !!pr && /<div class="card-chips"><span class="chip state verdict-approved">approved/.test(pr) && /class="chip state verdict-changes-requested">changes requested/.test(pr) && /<a class="chip chip-ref" href="\.\.\/index\.html#file:notes\.txt@[^"]+:L2">notes\.txt:2<\/a>/.test(pr));
  ok("PR page links head → base to the branch logs", !!pr && /<a href="\.\.\/index\.html#branch:feature\/notes-expand">feature\/notes-expand<\/a> → <a href="\.\.\/index\.html#branch:main">main<\/a>/.test(pr), pr && pr.slice(pr.indexOf('<div class="detail-meta">'), pr.indexOf('<div class="detail-meta">') + 400));
  ok("PR page carries the Files changed section with its file row", !!pr && /<div class="diff-section"><div class="diff-head"><span class="subject">Files changed \(\d+\)<\/span><\/div>/.test(pr) && /<span class="diff-status s-modified">M<\/span><span class="mono diff-path">notes\.txt<\/span><span class="diff-counts mono"><span class="cnt-add">\+\d+<\/span><span class="cnt-del">-\d+<\/span><\/span>/.test(pr) && /<div class="diff-line add">/.test(pr), pr && pr.slice(pr.indexOf('class="diff-section"'), pr.indexOf('class="diff-section"') + 400));
  ok("PR page puts its branches and reviewers in the chip row alone, each reviewer linked to the reviewer search", !!pr && !/<dt>(?:base|head|reviewers)<\/dt>/.test(pr) && /<a class="chip chip-facet" href="\.\.\/index\.html#\/search\/reviewer%3Abob%40example\.com">✎ bob<\/a> <a class="chip chip-facet" href="\.\.\/index\.html#\/search\/reviewer%3Acarol%40example\.com">✎ carol<\/a>/.test(pr), pr && pr.slice(pr.indexOf('<div class="detail-meta">'), pr.indexOf('<div class="detail-meta">') + 1200));
  ok("PR page puts its tips in one chip after the branch pair, head first, each linked to its commit on its branch, and lists no field rows", !!pr && /→ <a href="\.\.\/index\.html#branch:main">main<\/a><\/span> <span class="chip chip-ref">• <a href="\.\.\/index\.html#commit:([0-9a-f]{12})@feature\/notes-expand">\1<\/a> → <a href="\.\.\/index\.html#commit:([0-9a-f]{12})@main">\2<\/a><\/span>/.test(pr) && !/<dl><dt>/.test(pr), pr && pr.slice(pr.indexOf('<div class="card-chips">'), pr.indexOf('<div class="card-chips">') + 700));
  const issue = pages.find((p) => p.includes("Static site: thread view needs live fixture"));
  ok("issue page inlines cross-extension social comments", !!issue && issue.includes("I can build the fixture this week.") && issue.includes("Great, assign it to me."));
  ok("issue page links its label chips under the meta line to the label search, and lists no labels row", !!issue && /<\/span><div class="card-chips"><a class="chip chip-facet chip-label" href="\.\.\/index\.html#\/search\/label%3Akind%2Ftask">kind\/task<\/a> <\/div>/.test(issue) && !/<dt>labels<\/dt>/.test(issue), issue && issue.slice(issue.indexOf('<div class="detail-meta">'), issue.indexOf('<div class="detail-meta">') + 600));
  const quote = pages.find((p) => p.includes("Great point from upstream"));
  ok("cross-repo quote is a top-level page", !!quote);
  ok("the original is a reference chip of the meta block, before the body, and no field row repeats it", !!quote && /<span class="chip chip-ref" title="[^"]*other-demo#commit:[^"]*">• [0-9a-f]{12}<\/span> <\/div><\/div>\n\n<p>/.test(quote) && !/<dt>original<\/dt>/.test(quote), quote && quote.slice(quote.indexOf('<div class="detail-meta">'), quote.indexOf('<div class="detail-meta">') + 700));

  console.log("\n--- Type list pages ---");
  for (const dir of ["issues", "prs", "posts", "releases", "memos"]) {
    const list = await get(TD + dir + "/index.html");
    ok(dir + "/index.html served", list.status === 200);
    if (list.status !== 200) continue;
    // The fixture stays under one list page: the chain has no sealed pages, so
    // walk = assert no dangling older link (sealing is covered by Go tests).
    ok(dir + " has no dangling older link", !/older →/.test(list.text));
  }
  const issues = await get(TD + "issues/index.html");
  ok("issues list folds milestones/sprints in", issues.text.includes("v1.0 Launch") && issues.text.includes("Sprint 1: Foundations"));
  ok("issues list links item pages", /href="\.\.\/i\/[0-9a-f]{12}\.html"/.test(issues.text));
  // Rows lead with the avatar and the app's own glyph, then the author line,
  // which ends on the worded state only for a state other than open, then the chip row when there is one, then the head.
  const issueRows = issues.text.split('<article class="card"').slice(1).filter((r) => r.includes('title="issue · '));
  const openRows = issueRows.filter((r) => r.includes('title="issue · open"')), closedRows = issueRows.filter((r) => r.includes('title="issue · closed"'));
  const openRe = new RegExp("^[^>]*>" + AV + /<span class="type-glyph tg-open" title="issue · open">☐<\/span><span class="meta"><(?:a|span) class="author"(?:(?!class="marker")[^\n])*\n(?:<div class="card-chips">[^\n]*\n)?<div class="card-head"><a class="subject"/.source);
  const closedRe = new RegExp("^[^>]*>" + AV + /<span class="type-glyph tg-closed" title="issue · closed">☑<\/span><span class="meta"><(?:a|span) class="author"[^\n]* · <span class="marker">closed<\/span><\/span>\n(?:<div class="card-chips">[^\n]*\n)?<div class="card-head"><a class="subject"/.source);
  ok("an open issue row leads with its avatar and its glyph, then the author line with no state, the chip row and the subject", openRows.length > 0 && openRows.every((r) => openRe.test(r)), openRows[0] && openRows[0].slice(0, 400));
  ok("a closed issue row ends its author line with the worded state, and then its chip row and its subject", closedRows.length > 0 && closedRows.every((r) => closedRe.test(r)), closedRows[0] && closedRows[0].slice(0, 400));
  // A milestone or sprint row follows the same rule: an open milestone and a planned sprint word no state.
  ok("an open milestone row words no state and heads with its subject alone", /<span class="type-glyph tg-open" title="milestone[^"]*">◇<\/span><span class="meta">(?:(?!class="marker")[^\n])*\n(?:<div class="card-chips">[^\n]*\n)?<div class="card-head"><a class="subject"/.test(issues.text));
  ok("a planned sprint row words no state and heads with its subject alone", /<span class="type-glyph tg-open" title="sprint[^"]*">◷<\/span><span class="meta">(?:(?!class="marker")[^\n])*\n(?:<div class="card-chips">[^\n]*\n)?<div class="card-head"><a class="subject"/.test(issues.text));
  const memos = await get(TD + "memos/index.html");
  ok("memos list carries the fixture memos", memos.text.includes("Cache invalidation policy"));
  const posts = await get(TD + "posts/index.html");
  ok("posts list carries the posts", posts.text.includes("Anyone tried the new thread view yet?"));
  ok("list nav links home (index.html)", /href="\.\.\/index\.html"/.test(posts.text));

  console.log("\n--- Commits list ---");
  // Code commits get no page of their own by design, so the commits list IS their
  // crawl surface: the row's text (subject, author, date, sha) lives on a real
  // page, and the href is just a link back to the app.
  const commits = await get(TD + "commits/index.html");
  ok("commits/index.html served", commits.status === 200);
  ok("commits page reads without JS (heading + card rows)", /<h1>Commits<\/h1>/.test(commits.text) && /<article class="card" id="c-/.test(commits.text));
  ok("commits rows carry a citable anchor, the author's avatar and no glyph, an app link and indexable meta", /<article class="card" id="c-[0-9a-f]{12}"><span class="avatar av-(?:\d|1[01])" title="Ada Lovelace">AL<\/span><span class="meta"><span class="author"[^>]*>Ada Lovelace<\/span> · <span class="reltime" title="[^"]+">\d{4}-\d{2}-\d{2}<\/span> · <a class="hash" href="[^"]*">[0-9a-f]{12}<\/a><\/span>\s*<div class="card-head"><a class="subject" href="\.\.\/index\.html#commit:[0-9a-f]{12}@main">[^<]+<\/a><\/div>\s*<\/article>/.test(commits.text), commits.text.slice(commits.text.indexOf('<article class="card"'), commits.text.indexOf('<article class="card"') + 300));
  ok("commits page lists the default branch's commits", commits.text.includes("Add python and rust sources") && commits.text.includes("Initial commit: README"));
  ok("a commit row with a body shows the excerpt its index entry carries, under the clamp", /<a class="subject" href="[^"]*">Extend notes<\/a><\/div>\n<div class="excerpt"><div class="body body-clamp">A third line, so the notes count to three\.<\/div><\/div>/.test(commits.text), commits.text.slice(commits.text.indexOf("Extend notes") - 200, commits.text.indexOf("Extend notes") + 200));
  // Only the DEFAULT branch: the feature branch's commit is in the code corpus
  // (the timeline interleaves it) but not in this list.
  ok("commits page is default-branch only", !commits.text.includes("Expand and edit notes"), "the feature branch's commit leaked into the list");
  ok("commits page carries the meta line (count · branch · order)", /<div class="heading-row"><h1>Commits<\/h1><span class="view-count">\d+ commits · main · newest first<\/span><\/div>/.test(commits.text), commits.text.slice(commits.text.indexOf("<h1>Commits</h1>"), commits.text.indexOf("<h1>Commits</h1>") + 200));
  ok("the fixture stays under one commits page (no dangling older link)", !/older →/.test(commits.text));
  // The list has no Atom feed of its own (the code corpus carries no bodies), but
  // it still advertises the site feed like every other page.
  ok("commits page advertises the site feed and no type feed", (commits.text.match(/type="application\/atom\+xml"/g) || []).length === 1);
  ok("every list page's nav links the commits list", /href="\.\.\/commits\/index\.html"/.test(posts.text) && /href="\.\/commits\/index\.html"/.test(front.text));
  ok("sitemap covers the commits list", locs.includes(cfg.url + "commits/index.html"), JSON.stringify(locs.filter((l) => l.includes("commits"))));

  console.log("\n--- File pages ---");
  // A repo's own prose gets a crawlable page keyed by its repo path, whose boot
  // hook is the app's file route over that same path: what the crawler reads and
  // what the app opens are the same document.
  const doc = await get(TD + "f/notes.html");
  ok("f/notes.html served", doc.status === 200);
  ok("file page reads without JS (heading + the file's own text)", /<h1>notes\.txt<\/h1>/.test(doc.text) && /<pre>one\ntwo/.test(doc.text));
  ok("file page boots the app's file route on its own path", /name="gs-route" content="file:notes\.txt@main"/.test(doc.text) && /data-base="\.\.\/"/.test(doc.text));
  ok("file page self-canonicalizes at its own key", doc.text.includes('<link rel="canonical" href="' + cfg.url + 'f/notes.html">'));
  // The README is the front page's, so it gets no second page of its own.
  ok("the root README gets no file page", (await get(TD + "f/README.html")).status === 404);
  const fileIndex = await get(TD + "f/index.html");
  ok("f/index.html lists the published documents", fileIndex.status === 200 && /<h1>Code<\/h1>/.test(fileIndex.text) && /href="notes\.html"/.test(fileIndex.text));
  ok("every page's sidebar links the file index", /href="\.\/f\/index\.html"/.test(front.text) && /href="\.\.\/f\/index\.html"/.test(posts.text));
  // notes.txt is under the 100-word floor: its page exists and carries
  // noindex,follow, and only the file index reaches the sitemap.
  ok("sitemap covers the file index but not a page under the word floor", locs.includes(cfg.url + "f/index.html") && !locs.includes(cfg.url + "f/notes.html"), JSON.stringify(locs.filter((l) => l.includes("/f/"))));
  ok("a file page under the word floor carries noindex,follow", /<meta name="robots" content="noindex,follow">/.test(doc.text));
  // The README links notes.txt: the page and the booted home view both link its page, and the app keeps the file route for an in-app click.
  global.__shim.setHash("#/");
  await GS.route(GS.newContext(TD));
  await global.__shim.settle();
  const notesLink = global.__shim.findTag(global.__shim.viewNode, "a").find((a) => global.__shim.textOf(a) === "Notes");
  ok("home README links the page of a document",
    front.text.includes('<a href="' + cfg.url + 'f/notes.html">Notes</a>') && !!notesLink && notesLink.getAttribute("href") === TD + "f/notes.html" && notesLink.getAttribute("data-route") === "#file:notes.txt@main",
    "app=" + (notesLink && notesLink.getAttribute("href") + " " + notesLink.getAttribute("data-route")));

  console.log("\n--- Guards off: zero page keys, shell index.html intact ---");
  for (const key of ["sitemap.xml", "robots.txt", "posts/index.html", "issues/index.html", "commits/index.html", "f/index.html"]) {
    const r = await get(OTHER + key);
    ok("other-demo has no " + key, r.status === 404, "status=" + r.status);
  }
  // Pages off: index.html is the embedded SPA shell (not a generated front page),
  // and it is NOT deleted — dual-mode ownership keeps it as the shell entry.
  const otherIndex = await get(OTHER + "index.html");
  ok("other-demo still carries the SPA shell at index.html", otherIndex.status === 200);
  ok("other-demo index.html is the shell, not a generated front page", !/name="gs-route"/.test(otherIndex.text));
  ok("other-demo still carries its data artifacts", (await get(OTHER + ".gitsocial/refs.json")).status === 200);

  console.log(`\n${pass} passed, ${fail} failed`);
  process.exit(fail ? 1 : 0);
})().catch((e) => { console.error("THREW:", e); process.exit(1); });
