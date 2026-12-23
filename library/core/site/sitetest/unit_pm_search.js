// unit_pm_search.js - DOM-free core units: PM board columns + matching,
// sub-issue hierarchy (parent/children, cycle-safe), milestone/sprint membership
// + progress, and in-bucket search matching/grouping/highlighting scope.
const GS = require("../assets/gs-core.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg) { if (c) { pass++; } else { fail++; console.log("FAIL", msg); } }
const H = (s) => (s.repeat(12)).slice(0, 12);
const mk = (short, t, header, content, author) => ({ commit: { hash: (short + "0".repeat(40)).slice(0, 40), short, authorName: author || "" }, header: header || {}, content: content || "", effectiveTime: t, author: author || "" });
const ref = (h) => "#commit:" + h + "@gitmsg/pm";

console.log("=== board columns + matching ===");
const A = H("a"), B = H("b"), C = H("c"), D = H("d"), E = H("e");
const issues = [
  mk(A, 1, { type: "issue", state: "open", labels: "kind/bug" }, "Alpha"),
  mk(B, 2, { type: "issue", state: "open", labels: "status/in-progress" }, "Beta"),
  mk(C, 3, { type: "issue", state: "open", labels: "priority/high,status/review" }, "Gamma"),
  mk(D, 4, { type: "issue", state: "closed" }, "Delta"),
  mk(E, 5, { type: "issue", state: "closed", labels: "status/in-progress" }, "Epsilon"),
];
const kanban = { name: "Board", columns: [
  { name: "Backlog", filter: "state:open" },
  { name: "In Progress", filter: "status:in-progress", wip: 3 },
  { name: "Review", filter: "status:review", wip: 3 },
  { name: "Done", filter: "state:closed" },
] };
const board = GS.buildBoard(issues, kanban);
eq(board.columns.map((c) => c.name), ["Backlog", "In Progress", "Review", "Done"], "board column names mirror the kanban framework");
// GSR.boardColumn prefers a label column over a state column, so a closed issue with a status/in-progress label (Epsilon) lands in In Progress, not Done.
eq(board.columns.map((c) => c.issues.length), [1, 2, 1, 1], "counts: unlabeled-open->Backlog, status labels->their col (label preferred over state)");
ok(board.columns[1].wip === 3 && board.columns[2].wip === 3, "In Progress / Review carry WIP 3");
// itemLabels parsing
eq(GS.itemLabels({ labels: "kind/feature,status/in-progress,plain" }), [{ scope: "kind", value: "feature" }, { scope: "status", value: "in-progress" }, { scope: "", value: "plain" }], "itemLabels parses scoped + unscoped");
eq(GS.itemLabels({}), [], "itemLabels empty header");

console.log("=== sub-issue hierarchy (GITPM 1.7) ===");
const epic = mk(H("1"), 1, { type: "issue", state: "open" }, "Epic");
const directChild = mk(H("2"), 2, { type: "issue", state: "closed", root: ref(H("1")) }, "Direct child (root only)");
const nestedChild = mk(H("3"), 3, { type: "issue", state: "open", parent: ref(H("2")), root: ref(H("1")) }, "Nested child (parent+root)");
const hier = GS.buildIssueHierarchy([epic, directChild, nestedChild]);
eq((hier.childrenOf.get(H("1")) || []).map((c) => c.commit.short), [H("2")], "epic's direct child is the root-only issue (not the nested grandchild)");
eq((hier.childrenOf.get(H("2")) || []).map((c) => c.commit.short), [H("3")], "nested child attaches to its immediate parent, not root");
// children sorted chronologically
const p2 = mk(H("4"), 1, { type: "issue" }, "P");
const cA = mk(H("5"), 30, { type: "issue", parent: ref(H("4")) }, "cA-late");
const cB = mk(H("6"), 10, { type: "issue", parent: ref(H("4")) }, "cB-early");
eq(GS.buildIssueHierarchy([p2, cA, cB]).childrenOf.get(H("4")).map((c) => c.commit.short), [H("6"), H("5")], "children sorted oldest-first");
// cycle-safe: a<->b mutual parents must not loop or throw
const cyA = mk(H("7"), 1, { type: "issue", parent: ref(H("8")) }, "cyA");
const cyB = mk(H("8"), 2, { type: "issue", parent: ref(H("7")) }, "cyB");
const cyc = GS.buildIssueHierarchy([cyA, cyB]);
ok(cyc.childrenOf.get(H("7")).length === 1 && cyc.childrenOf.get(H("8")).length === 1, "mutual-parent cycle indexes both edges without looping");
// self-parent ignored
const self = mk(H("9"), 1, { type: "issue", parent: ref(H("9")) }, "self");
ok(!GS.buildIssueHierarchy([self]).childrenOf.has(H("9")), "self-parent edge dropped");

console.log("=== milestone / sprint membership + progress ===");
const ms = mk(H("a"), 1, { type: "milestone", state: "open", due: "2026-09-01" }, "v1.0");
const sp = mk(H("b"), 1, { type: "sprint", state: "active", start: "2026-07-01", end: "2026-07-14" }, "Sprint 1");
const m1 = mk(H("c"), 2, { type: "issue", state: "closed", milestone: ref(H("a")), sprint: ref(H("b")) }, "m1");
const m2 = mk(H("d"), 3, { type: "issue", state: "open", milestone: ref(H("a")) }, "m2");
const m3 = mk(H("e"), 4, { type: "issue", state: "open", sprint: ref(H("b")) }, "m3");
const g = GS.groupPM([ms, sp, m1, m2, m3]);
eq((g.byMilestone.get(H("a")) || []).map((i) => i.commit.short).sort(), [H("c"), H("d")].sort(), "milestone members via milestone field");
eq((g.bySprint.get(H("b")) || []).map((i) => i.commit.short).sort(), [H("c"), H("e")].sort(), "sprint members via sprint field");
eq(GS.pmProgress(g.byMilestone.get(H("a"))), { closed: 1, total: 2 }, "milestone progress 1 closed of 2");
eq(GS.pmProgress(g.bySprint.get(H("b"))), { closed: 1, total: 2 }, "sprint progress 1 closed of 2");
eq(GS.pmProgress([]), { closed: 0, total: 0 }, "empty progress");

console.log("=== search matching / grouping / scope ===");
const perExt = {
  pm: [
    mk(H("1"), 5, { type: "issue", state: "open", labels: "kind/bug" }, "Fix dark mode toggle", "Ada"),
    mk(H("2"), 4, { type: "milestone", state: "open" }, "v2.0 Roadmap", "Ada"),
  ],
  review: [
    mk(H("3"), 6, { type: "pull-request", state: "open" }, "Add dark mode CSS", "Bob"),
    mk(H("4"), 6, { type: "feedback" }, "dark nit here", "Bob"),
  ],
  social: [mk(H("5"), 7, { type: "post" }, "Thinking about dark themes", "Carol")],
  release: [mk(H("6"), 8, { type: "release", tag: "v1.2" }, "Release notes", "Dev")],
  memo: [],
};
const r = GS.searchItems("dark", perExt);
eq(r.total, 3, "dark matches issue+PR+post subjects (feedback excluded by pull-request type filter)");
eq(r.groups.map((x) => x.label + ":" + x.count), ["Issues:1", "Pull Requests:1", "Posts:1"], "grouped by extension, ordered, per-group counts");
ok(r.groups.every((x) => x.branch), "each group carries its data branch for the detail link");
// flat lane: the default presentation is recent-first across ALL types, so a
// newer post outranks an older PR and issue instead of sinking below its group
const flat = GS.searchItemsFaceted("dark", perExt, null).flat;
eq(flat.map((f) => f.item.commit.short), [H("5"), H("3"), H("1")], "flat lane is recent-first across types");
ok(flat.every((f) => f.group && f.group.ext && f.group.branch), "flat entries carry their group for the glyph and detail link");
// three matches of one time and one relevance are in the order of the cache: the hash descending
const T1 = "a10000000000", T2 = "a20000000000", T3 = "a30000000000";
const tied = { pm: [mk(T1, 9, { type: "issue", state: "open" }, "tied one"), mk(T3, 9, { type: "issue", state: "open" }, "tied three")], review: [mk(T2, 9, { type: "pull-request", state: "open" }, "tied two")], social: [], release: [], memo: [] };
eq(GS.searchItemsFaceted("tied", tied, null).flat.map((f) => f.item.commit.short), [T3, T2, T1], "the flat lane orders matches of one time and one relevance by the hash descending");
eq(GS.searchItems("tied", tied).groups[0].items.map((i) => i.commit.short), [T3, T1], "a group orders matches of one time and one relevance by the hash descending");
// a hash-prefix hit is pinned above newer non-hash matches in the flat lane
const flatHash = GS.searchItemsFaceted(perExt.pm[0].commit.hash.slice(0, 8) + " dark", perExt, null).flat;
eq(flatHash.length && flatHash[0].item.commit.short, H("1"), "hash-prefix hit pinned first in the flat lane");
// author search
eq(GS.searchItems("ada", perExt).total, 2, "author 'Ada' matches her two pm items");
// label search
eq(GS.searchItems("kind/bug", perExt).total, 1, "labels searchable");
// release tag search (header field)
eq(GS.searchItems("v1.2", perExt).total, 1, "release tag header searchable");
// empty query
eq(GS.searchItems("", perExt), { query: "", total: 0, groups: [] }, "empty query -> no groups");
// case-insensitive
eq(GS.searchItems("DARK", perExt).total, GS.searchItems("dark", perExt).total, "case-insensitive");
// feedback excluded from review group (type filter to pull-request)
ok(GS.searchItems("nit", perExt).total === 0, "feedback item not surfaced (type-filtered)");
// searchableText gives the two columns of a match: the content with the header fields, and the author
eq(GS.searchableText(perExt.pm[0]), ["Fix dark mode toggle\nkind/bug\nissue\nopen", "Ada "], "searchableText gives the content with the labels, type and state fields, then the shown author and the shown email");
// author: facet on the ORIGIN email of imported content — the Analytics page
// deep-links `author:<origin-email>`, but imported items carry the importer's
// git email on the commit and the upstream author only in origin-* header
// fields. resolveItems must build items whose author facet matches the origin
// email (else the analytics link lands on 0 results). Build via metaCommit so
// item.author/item.header are the real resolved shapes.
const importedMeta = {
  sha: (H("f") + "0".repeat(40)).slice(0, 40),
  author: "gitsocial-importer", email: "importer@localhost", ts: 9,
  header: 'GitMsg: v="0.1" ext="pm" type="issue" state="open" origin-author-name="Uma Upstream" origin-author-email="uma@example.com"',
  subject: "Imported issue",
};
const importedItem = GS.resolveItems([GS.metaCommit(importedMeta)])[0];
eq(importedItem.author, "Uma Upstream", "resolved author is the origin (upstream) name, not the importer");
const importedExt = { pm: [importedItem], review: [], social: [], release: [], memo: [] };
eq(GS.searchItemsFaceted("author:uma@example.com", importedExt, null).total, 1, "author:<origin-email> matches imported content (analytics deep-link)");
eq(GS.searchItemsFaceted("author:Uma", importedExt, null).total, 1, "author:<origin-name substring> matches too");
eq(GS.searchItemsFaceted("author:importer@localhost", importedExt, null).total, 0, "author:<git-commit-email> of an importer matches nothing: the author text is the shown author, as in the cache");
eq(GS.searchItemsFaceted("author:nobody@example.com", importedExt, null).total, 0, "author: with an unrelated email matches nothing");
// assignee: and reviewer: match a part of an email in the header field, without case, as core/search does.
const assignedExt = {
  pm: [mk(H("1"), 1, { type: "issue", state: "open", assignees: "Ada@example.com, bob@example.com" }, "Assigned"), mk(H("2"), 2, { type: "issue", state: "open" }, "Unassigned")],
  review: [mk(H("3"), 3, { type: "pull-request", state: "open", reviewers: "carol@example.com" }, "Reviewed")], social: [], release: [], memo: [],
};
eq(GS.searchItemsFaceted("assignee:ada@example.com", assignedExt, null).total, 1, "assignee:<email> finds the issue it is assigned to, without case");
eq(GS.searchItemsFaceted("assignee:bob", assignedExt, null).total, 1, "assignee:<part> matches a part of the email");
eq(GS.searchItemsFaceted("assignee:carol", assignedExt, null).total, 0, "a reviewer is not an assignee");
eq(GS.searchItemsFaceted("reviewer:carol", assignedExt, null).total, 1, "reviewer:<part> finds the pull request");
eq(GS.searchItemsFaceted("reviewer:carol type:issue", assignedExt, null).total, 0, "an email facet narrows with the other facets");
// The free words, author: and @ match by GSR.matchWords, the rule of the cache search.
const withEmail = (item, email) => Object.assign(item, { commit: Object.assign(item.commit, { authorName: item.author, authorEmail: email }) });
const wordsExt = {
  pm: [withEmail(mk(H("1"), 1, { type: "issue", state: "open" }, "Fix the login", "Alice"), "alice@example.test"),
    withEmail(mk(H("2"), 2, { type: "issue", state: "open" }, "Crash on start\nfix the login page later", "Bob"), "bob@example.test")],
  review: [], social: [], release: [], memo: [],
};
const found = (q) => GS.searchItemsFaceted(q, wordsExt, null).flat.map((f) => f.item.commit.short).sort();
eq([found("author:lice"), found("@lice")], [[], []], "author:lice and @lice find no item of Alice: a part inside a word is no match");
eq([found("author:ali"), found("@ali")], [[H("1")], [H("1")]], "author:ali and @ali find the item of Alice: the start of a word");
ok(found("login fix").includes(H("1")), "login fix finds fix the login: each word in any order");
eq(found("ogin"), [], "ogin finds nothing: a part inside a word is no match");
eq(found("bob@example.test"), [H("2")], "a free word that is the shown email of the author finds the item");
eq([found("alice login"), found("login-alice")], [[H("1")], []], "two words match in two columns, and one phrase does not go across the content and the author");
const authorChips = (q) => GS.searchItemsFaceted(q, wordsExt, null).facets.author.map((c) => c.value + (c.selected ? " selected" : ""));
eq([authorChips("author:lice"), authorChips("author:ali")], [["Alice", "Bob"], ["Alice selected", "Bob"]], "the author chip of Alice is selected for author:ali and not for author:lice");
eq(GS.searchItemsFaceted("login fix", wordsExt, null).flat.map((f) => f.item.commit.short), [H("1"), H("2")], "the item with the two words in its subject ranks above a newer item with them in its body, for words in another order");
// The author text is the shown name and email, as in the index: an item with no name has no label in it.
const noName = (short, email, label) => Object.assign(mk(short, 3, { type: "issue", state: "open" }, "Some issue", label), { commit: { hash: (short + "0".repeat(40)).slice(0, 40), short, authorName: "", authorEmail: email } });
const noNameExt = { pm: [noName(H("3"), "alice@example.test", "alice@example.test"), noName(H("4"), "", "unknown")], review: [], social: [], release: [], memo: [] };
const foundNoName = (q) => GS.searchItemsFaceted(q, noNameExt, null).flat.map((f) => f.item.commit.short);
eq([foundNoName("author:test-alice"), foundNoName("author:alice")], [[], [H("3")]], "an item with an email and no name: author:test-alice finds nothing, because the email is in the author text one time");
eq(foundNoName("author:unknown"), [], "an item with no name and no email: author:unknown finds nothing, because the label is not in the author text");

console.log("=== route parsing (board / search / tags) ===");
eq(GS.parseRoute("#/board"), { type: "board" }, "#/board route");
eq(GS.parseRoute("#/search"), { type: "search", q: "" }, "#/search route (empty query)");
eq(GS.parseRoute("#/search/author:alice"), { type: "search", q: "author:alice" }, "#/search/<q> carries a deep-link query");
eq(GS.parseRoute("#/search/" + encodeURIComponent("state:open dark")), { type: "search", q: "state:open dark" }, "#/search decodes an encoded query");
eq(GS.parseRoute("#/tags"), { type: "tags" }, "#/tags route");
eq(GS.parseRoute("#tag:v1.0"), { type: "tag", name: "v1.0" }, "#tag:<name> route");
eq(GS.parseRoute("#quick-start"), { type: "home", anchor: "quick-start" }, "plain fragment routes home with anchor");
eq(GS.parseRoute("#file:documentation/REVIEW.md@main:forks"), { type: "file", path: "documentation/REVIEW.md", branch: "main", line: null, lineEnd: null, anchor: "forks" }, "file route carries a heading anchor");
eq(GS.parseRoute("#file:a/b.md@main:L12-20"), { type: "file", path: "a/b.md", branch: "main", line: 12, lineEnd: 20 }, "file line suffix still parses as lines, not anchor");
eq(["docs/My File.png", "icons/icon_16@2x.png", "docs/é 100%.md", "a/[b]+(c)&'d'.md", "a#b?c:d.md"].map((p) => { const r = GS.parseRoute(new URL("http://x/" + GS.fileRef(p, "main", 3)).hash); return [r.path, r.branch, r.line]; }),
  [["docs/My File.png", "main", 3], ["icons/icon_16@2x.png", "main", 3], ["docs/é 100%.md", "main", 3], ["a/[b]+(c)&'d'.md", "main", 3], ["a#b?c:d.md", "main", 3]], "a file ref keeps its path through location.hash");
eq(["#file:My%20File.png@main", "#file:My File.png@main", "#file:100%.md@main"].map((h) => GS.parseRoute(h).path), ["My File.png", "My File.png", "100%.md"], "a file route decodes its path, and a malformed escape stays as it is");
eq(GS.parseRoute("#2-lists"), { type: "home", anchor: "2-lists" }, "digit-leading fragment routes home with anchor");
eq(GS.parseRoute("#bad^frag"), { type: "notfound" }, "non-anchor junk fragment stays notfound");
eq(GS.parseRoute("#/issue/abc123def456"), { type: "notfound" }, "a pre-commit-route detail link is notfound");

console.log("=== B1 board config resolution ===");
const bcfg = GS.buildBoard(issues, { name: "Minimal", columns: [{ name: "Open", filter: "state:open" }, { name: "Closed", filter: "state:closed" }] });
eq(bcfg.columns.map((c) => c.name), ["Open", "Closed"], "buildBoard honors a configured minimal board");
eq(bcfg.columns.map((c) => c.issues.length), [3, 2], "minimal columns: open (A,B,C) / closed (D,E)");
// malformed / empty config falls back to the minimal default
eq(GS.buildBoard(issues, null).columns.map((c) => c.name), ["Open", "Closed"], "null config -> minimal default");
eq(GS.buildBoard(issues, { columns: [] }).columns.map((c) => c.name), ["Open", "Closed"], "empty columns -> minimal default");
eq(GS.buildBoard(issues, { columns: [{ name: "", filter: "" }] }).columns.map((c) => c.name), ["Open", "Closed"], "columns with no name/filter -> minimal default");
// WIP coercion from a configured column
eq(GS.buildBoard(issues, { columns: [{ name: "Doing", filter: "status:in-progress", wip: 2 }] }).columns[0].wip, 2, "configured WIP carried as a number");
eq(GS.boardColumnsFrom({ columns: [{ name: "X", filter: "state:open", wip: -1 }] }).columns[0].wip, 0, "non-positive WIP coerced to 0 (no limit)");

console.log("=== B4 search: hash / date filters + relevance ===");
const H40 = (h) => (h + "0".repeat(40)).slice(0, 40);
const mkH = (short, t, header, content, author, hash) => ({ commit: { hash: hash || H40(short), short, authorName: author || "" }, header: header || {}, content: content || "", effectiveTime: t, author: author || "" });
const DT = (s) => Date.parse(s + "T12:00:00Z") / 1000;
const searchExt = {
  pm: [
    mkH("aaaaaaaaaaaa", DT("2026-03-01"), { type: "issue", state: "open" }, "Dark mode toggle", "Ada", "abc1234def5600000000000000000000000000ff"),
    mkH("bbbbbbbbbbbb", DT("2026-06-15"), { type: "issue", state: "open" }, "Bright theme\nsome dark text only in the body", "Bob"),
  ],
  review: [], social: [], release: [], memo: [],
};
// hash search surfaces the matching item prominently (first)
let hs = GS.searchItemsFaceted("hash:abc1234", searchExt);
eq(hs.total, 1, "hash:abc1234 matches one item");
eq(hs.groups[0].items[0].commit.short, "aaaaaaaaaaaa", "hash match surfaces the right item");
eq(GS.searchItemsFaceted("abc1234def", searchExt).total, 1, "bare hex prefix matches by full-hash prefix");
// date filters (inclusive bounds on effectiveTime)
eq(GS.searchItemsFaceted("after:2026-05-01", searchExt).total, 1, "after: keeps only the later item");
eq(GS.searchItemsFaceted("before:2026-04-01", searchExt).total, 1, "before: keeps only the earlier item");
eq(GS.searchItemsFaceted("after:2026-03-01", searchExt).total, 2, "after: bound is inclusive of the day");
// relevance: a subject match ranks above a body-only match
const rel = GS.searchItemsFaceted("dark", searchExt);
eq(rel.groups[0].items.map((i) => i.commit.short), ["aaaaaaaaaaaa", "bbbbbbbbbbbb"], "subject match ranked above body-only match");
// the rank of each hit is computed one time, and the order is rank first, then the newest first, in the flat lane and in each group
const rankExt = {
  pm: [mk("c10000000000", 1, { type: "issue", state: "open" }, "Dark one"), mk("c20000000000", 5, { type: "issue", state: "open" }, "Bright\nsome dark text"), mk("c30000000000", 3, { type: "issue", state: "open" }, "Dark three")],
  review: [mk("c40000000000", 4, { type: "pull-request", state: "open" }, "Dark pull request"), mk("c50000000000", 2, { type: "pull-request", state: "open" }, "Plain\nwith dark in the body")],
  social: [mk("c60000000000", 6, { type: "post" }, "Dark post")], release: [], memo: [],
};
const matchWords = globalThis.GSR.matchWords;
let rankCalls = 0;
globalThis.GSR.matchWords = (terms, texts) => { if (texts.length === 1) rankCalls++; return matchWords(terms, texts); };
const ranked = GS.searchItemsFaceted("dark", rankExt, null);
globalThis.GSR.matchWords = matchWords;
eq(ranked.flat.map((f) => f.item.commit.short), ["c60000000000", "c40000000000", "c30000000000", "c10000000000", "c20000000000", "c50000000000"], "the flat lane orders subject matches first, then body matches, each newest first");
eq(ranked.groups.map((x) => x.items.map((i) => i.commit.short)), [["c30000000000", "c10000000000", "c20000000000"], ["c40000000000", "c50000000000"], ["c60000000000"]], "each group orders subject matches first, then body matches, each newest first");
eq(rankCalls, 6, "the search ranks each of the six hits one time");
// itemMatchesHash direct
ok(GS.itemMatchesHash(searchExt.pm[0], ["abc1234"]) && !GS.itemMatchesHash(searchExt.pm[1], ["abc1234"]), "itemMatchesHash prefix-matches the full hash");

console.log("=== B11 board swimlanes ===");
const swIssues = [
  mk(H("1"), 1, { type: "issue", state: "open", labels: "priority/high,kind/bug" }, "A", "Ada"),
  mk(H("2"), 1, { type: "issue", state: "open", labels: "priority/low,kind/feature", assignees: "alice@x.com" }, "B", "Bob"),
  mk(H("3"), 1, { type: "issue", state: "closed", labels: "priority/high" }, "C", "Ada"),
  mk(H("4"), 1, { type: "issue", state: "open" }, "D", "Carol"),
];
// grouping buckets by lane
const lanes = GS.swimlaneOrder(swIssues, "priority");
const grouped = GS.groupBySwimlane(swIssues, "priority", lanes);
eq((grouped.get("high") || []).map((i) => i.commit.short), [H("1"), H("3")], "high lane holds both high-priority issues");
eq((grouped.get("") || []).map((i) => i.commit.short), [H("4")], "ungrouped lane holds the no-priority issue");
eq(GS.swimlaneLabel(""), "(none)", "ungrouped lane label");
eq(GS.swimlaneLabel("high"), "high", "value lane label verbatim");
const caseIssues = [
  mk(H("5"), 1, { type: "issue", state: "open", assignees: "Bob@Example.com" }, "E", "Ada"),
  mk(H("6"), 1, { type: "issue", state: "open", assignees: "bob@example.com" }, "F", "Ada"),
];
eq(GS.swimlaneOrder(caseIssues, "assignees"), ["bob@example.com"], "two spellings of one assignee are one lane, the key of the person");
eq(GS.swimlaneLabel("bob@example.com", caseIssues, "assignees"), "Bob@Example.com", "an assignee lane shows the first assignee as it is written");
// buildBoard carries defaultSwimlane from config
eq(GS.buildBoard(swIssues, { columns: [{ name: "O", filter: "state:open" }], defaultSwimlane: "kind" }).defaultSwimlane, "kind", "buildBoard carries defaultSwimlane");
eq(GS.buildBoard(swIssues, null).defaultSwimlane, "", "no config -> no default swimlane");

console.log("=== B3 header enrichment + interaction counts ===");
eq(GS.countsFor(new Map([[H("1"), { comments: 3 }]]), H("1")), { comments: 3 }, "countsFor returns the item's counts");
eq(GS.countsFor(new Map(), H("1")), null, "countsFor null when absent");

console.log("=== a state, a type and a subject through GSR ===");
const spelled = { pm: [mk(H("5"), 1, { type: "issue", state: "canceled" }, "One spelling"), mk(H("6"), 2, { type: "issue", state: "cancelled" }, "Other spelling")] };
eq(GS.searchItems("state:canceled", spelled).total, 2, "state:canceled finds both spellings of the canceled state (GSR.isCanceled)");
const versions = { itemsIndex: { pm: { items: [
  { sha: H("7") + "0".repeat(28), ts: 1, subject: "First title", header: 'GitMsg: ext="pm"; type="issue"; v="0.1.0"' },
  { sha: H("8") + "0".repeat(28), ts: 3, subject: "Latest title", header: 'GitMsg: ext="pm"; edits="#commit:' + H("7") + '@gitmsg/pm"; v="0.1.0"' },
  { sha: H("9") + "0".repeat(28), ts: 2, subject: "Middle title", header: 'GitMsg: ext="pm"; edits="#commit:' + H("7") + '@gitmsg/pm"; v="0.1.0"' },
] } } };
eq([GS.indexSubject(versions, "pm", H("7")), GS.indexType(versions, "pm", H("7"))], ["Latest title", "issue"], "an index subject is that of the latest version of GSR.items, the type that of the first");
const orphan = { itemsIndex: { pm: { items: [
  { sha: H("a") + "0".repeat(28), ts: 3, subject: "Renamed title", header: 'GitMsg: ext="pm"; type="issue"; state="closed"; edits="#commit:' + H("7") + '@gitmsg/pm"; v="0.1.0"' },
] } } };
eq([GS.indexSubject(orphan, "pm", H("7")), GS.indexType(orphan, "pm", H("7"))], ["Renamed title", "issue"], "an edit whose first version is not in the window gives its subject and its type");
orphan.itemsIndex.pm.items.push({ sha: H("b") + "0".repeat(28), ts: 4, subject: "Latest rename", header: 'GitMsg: ext="pm"; edits="#commit:' + H("7") + '@gitmsg/pm"; v="0.1.0"' });
eq([GS.indexSubject(orphan, "pm", H("7")), GS.indexType(orphan, "pm", H("7"))], ["Latest rename", "issue"], "of two edits with no first version, the latest gives the subject and the oldest in the window the type");

console.log("=== the merged heads of the graph through the versions of GSR.items ===");
const PR = H("c"), rv = (short, ts, fields) => ({ sha: short + "0".repeat(28), ts, subject: "PR", header: "GitMsg: " + Object.entries(Object.assign({ ext: "review" }, fields, { v: "0.1.0" })).map(([k, v]) => k + '="' + v + '"').join("; ") });
const prOpen = rv(PR, 1, { type: "pull-request", state: "open", head: "#branch:feature", base: "#branch:main" });
const prMerged = rv(H("d"), 2, { type: "pull-request", state: "merged", head: "#branch:feature", base: "#branch:main", "merge-head": "abcdef012345", edits: "#commit:" + PR + "@gitmsg/review" });
const prGone = rv(H("e"), 3, { type: "pull-request", retracted: "true", edits: "#commit:" + PR + "@gitmsg/review" });
eq(GS.mergedHeads([prOpen, prMerged]).map((m) => m.short + " " + m.name + " " + m.prSha.slice(0, 12)), ["abcdef012345 feature " + PR], "a merged pull request lists its merge head on its head branch");
eq(GS.mergedHeads([prOpen, prMerged, prGone]).length, 0, "a merged pull request that a later edit retracts lists no merged head");
eq(GS.mergedHeads([prMerged]).map((m) => m.short + " " + m.name + " " + m.prSha), ["abcdef012345 feature "], "a merged edit whose original is not in the window lists its head, with no hash of the pull request");
const prReopened = rv(H("f"), 4, { type: "pull-request", state: "open", edits: "#commit:" + PR + "@gitmsg/review" });
eq(GS.mergedHeads([prOpen, prMerged, prReopened]).length, 0, "a pull request whose latest version is not merged lists no merged head");

console.log("\n" + pass + " passed, " + fail + " failed");
process.exit(fail ? 1 : 0);
