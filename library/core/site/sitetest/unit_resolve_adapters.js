// unit_resolve_adapters.js - the adapters of gs-core.js around GSR: the item shape that resolveItems builds, the verdict that reviewSummary reads, the thread, the tallies and the timeline feed, the review adapters, and the release, tag, list, fork and search adapters
const GS = require("../assets/gs-core.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function commit(short, time, gitmsg, content, name, email) {
  return { hash: (short + "0".repeat(40)).slice(0, 40), short, authorName: name, authorEmail: email, authorTime: time, content, rawMessage: content + "\n\nraw " + short, gitmsg, refs: [] };
}
// resolve runs resolveItems on commits given oldest first, as a loader gives them newest first.
const resolve = (commits) => GS.resolveItems(commits.slice().reverse());

const P = "a10000000001", Q = "a20000000001";
const social = (h) => Object.assign({ ext: "social", v: "0.1.0" }, h);
eq(resolve([
  commit(P, 100, social({ type: "post" }), "Gone", "Ada", "ada@example.com"),
  commit(Q, 101, social({ type: "post" }), "Stays", "Ada", "ada@example.com"),
  commit("e10000000001", 110, social({ edits: "#commit:" + P + "@gitmsg/social", retracted: "true" }), "", "Ada", "ada@example.com"),
]).map((it) => it.commit.short), [Q], "resolveItems drops a retracted item");
eq(resolve([
  commit("a30000000001", 100, social({ type: "post" }), "Three", "Ada", "ada@example.com"),
  commit("a10000000001", 100, social({ type: "post" }), "One", "Ada", "ada@example.com"),
  commit("a20000000001", 100, social({ type: "post" }), "Two", "Ada", "ada@example.com"),
]).map((it) => it.commit.short), ["a30000000001", "a20000000001", "a10000000001"], "resolveItems orders the items of one time by the hash descending, as the cache does");

const I = "b10000000001", EDITS = "#commit:" + I + "@gitmsg/pm";
const pm = (h) => Object.assign({ ext: "pm", v: "0.1.0" }, h);
const [issue] = resolve([
  commit(I, 100, pm({ type: "issue", state: "open", labels: "kind/bug" }), "Crash", "Ada", "ada@example.com"),
  commit("e20000000001", 110, pm({ edits: EDITS, state: "closed" }), "Crash, closed", "Bob", "bob@example.com"),
  commit("e20000000002", 120, pm({ edits: EDITS, state: "closed", labels: "kind/crash" }), "Crash, labeled", "Carol", "carol@example.com"),
]);
eq([issue.header.ext, issue.header.type, issue.header.state, issue.header.labels], ["pm", "issue", "closed", "kind/crash"], "the header of an item is the resolved fields, not those of the first version");
eq([issue.editorName, issue.editedTime, issue.rawMessage, issue.content], ["Carol", 120, "Crash, labeled\n\nraw e20000000002", "Crash, labeled"], "the editor, the edited time, the raw message and the content of an item come from the latest edit");
eq([issue.author, issue.effectiveTime], ["Ada", 100], "the author and the time of an item come from the first version");
eq(issue.versions.map((v) => v.editorName), ["", "Bob", "Carol"], "the editor of each version is its own");

const PR = "c10000000001";
const fb = (short, time, state, name, email, extra) => {
  const header = Object.assign({ ext: "review", v: "0.1.0", type: "feedback", "pull-request": "#commit:" + PR + "@gitmsg/review", "review-state": state }, extra || {});
  return { commit: commit(short, time, header, "", name, email), header, effectiveTime: time };
};
const summary = GS.reviewSummary([
  fb("1b0000000001", 20, "approved", "Bob", "bob@example.com"),
  fb("fb0000000001", 10, "changes-requested", "Bob", "bob@example.com"),
  fb("ac0000000001", 30, "approved", "Carol", "carol@example.com"),
  fb("bc0000000001", 30, "changes-requested", "Carol", "carol@example.com"),
  fb("dd0000000001", 40, "approved", "Importer", "import@example.com", { "origin-author-email": "dave@example.com" }),
], "bob@example.com,carol@example.com,dave@example.com");
const chip = (email) => (summary.reviewers.find((r) => r.email === email) || {}).state;
eq(chip("bob@example.com"), "approved", "the later review of a reviewer wins by its time, not its hash");
eq(chip("carol@example.com"), "changes-requested", "on equal times the review with the higher hash wins");
eq([summary.approved, summary.changesRequested, summary.pending], [2, 1, 0], "the verdict reads the state and the display email of each review");

// The thread, the counts and the timeline that the app builds around GSR.threads, GSR.orderThread, GSR.interactionCounts and GSR.timeline.
const T = "d10000000001", C1 = "c10000000001", C2 = "c20000000001", N1 = "c30000000001";
const orig = (h) => "#commit:" + h + "@gitmsg/social";
const comment = (short, time, extra) => commit(short, time, social(Object.assign({ type: "comment", original: orig(T) }, extra)), "Reply " + short, "Ada", "ada@example.com");
const socialCommits = [
  commit(T, 100, social({ type: "post" }), "Root", "Ada", "ada@example.com"),
  comment(C2, 110), comment(C1, 110), comment(N1, 120, { "reply-to": orig(C1) }),
  commit("e30000000001", 130, social({ type: "repost", original: orig(T) }), "# Ada: Root", "Ada", "ada@example.com"),
  commit("e40000000001", 140, social({ type: "quote", original: orig(T) }), "Worth it", "Ada", "ada@example.com"),
  commit("c40000000001", 150, social({ type: "comment", original: "#commit:" + T.slice(0, 7) + "@gitmsg/social" }), "Seven", "Ada", "ada@example.com"),
  commit("c50000000001", 160, social({ type: "comment", original: orig(T) }), "Gone", "Ada", "ada@example.com"),
  commit("e50000000001", 170, social({ edits: orig("c50000000001"), original: orig(T), retracted: "true" }), "", "Ada", "ada@example.com"),
];
const live = resolve(socialCommits);
const flat = GS.flattenThread(GS.groupThread(live.find((i) => i.commit.short === T), live.filter((i) => i.header.original)));
eq(flat.map((r) => r.comment.commit.short + " " + r.depth), [C1 + " 0", N1 + " 1", C2 + " 0"], "groupThread lists the comments of GSR.threads in the order of GSR.orderThread, a tie by hash, and no repost, quote or 7-character reference");

const A = "a10000000002", B = "b10000000002", A1 = "a11000000002", A2 = "a12000000002", A11 = "a11100000002", R = "a12100000002", R1 = "a12110000002", B1 = "b11000000002", X = "a13000000002";
const reply = (short, time, parent) => comment(short, time, { "reply-to": orig(parent) });
const branchCommits = [
  commit(T, 100, social({ type: "post" }), "Root", "Ada", "ada@example.com"),
  comment(A, 110), comment(B, 120), reply(A1, 130, A), reply(A2, 140, A), reply(A11, 150, A1), reply(R, 160, A2), reply(R1, 170, R), reply(B1, 180, B),
  commit(X, 185, social({ type: "comment", original: orig(A) }), "On the comment", "Ada", "ada@example.com"),
  commit("e10000000002", 190, social({ edits: orig(R), original: orig(T), retracted: "true" }), "", "Ada", "ada@example.com"),
];
const branchItems = GS.resolveItems(branchCommits.slice().reverse(), true);
const pageRows = (short, items) => GS.flattenThread(GS.groupThread(branchItems.find((i) => i.commit.short === short), items.filter((i) => i.header.original))).map((r) => r.comment.commit.short + " " + r.depth);
eq(pageRows(A, branchItems), [A1 + " 0", A11 + " 1", A2 + " 0", R1 + " 0", X + " 0"], "the page of a comment lists each reply below it in two branches and each comment that names it, with the depth from it, no retracted reply and no other comment");
eq(pageRows(A2, branchItems), [R1 + " 0"], "a reply under a retracted reply stays on the page of the comment above them");
eq(pageRows(T, branchItems), [A + " 0", A1 + " 1", A11 + " 2", A2 + " 1", B + " 0", B1 + " 1", R1 + " 0"], "the page of a post lists its thread, a reply under a retracted reply at the first level");
eq(pageRows(T, branchItems), pageRows(T, branchItems.filter((i) => !i.retracted)), "the page of a post lists the same thread with and without the retracted comments");

const FAR = "https://other.test/repo#commit:f00000000002@gitmsg/social";
const farItems = GS.resolveItems([comment(A, 110, { original: FAR }), comment(A1, 120, { original: FAR, "reply-to": orig(A) }), comment(A11, 130, { original: FAR, "reply-to": orig(A1) }), comment(B, 140, { original: FAR })].reverse(), true);
eq(GS.flattenThread(GS.groupThread(farItems.find((i) => i.commit.short === A), farItems)).map((r) => r.comment.commit.short + " " + r.depth), [A1 + " 0", A11 + " 1"], "the page of a comment on an item of another repository lists its replies");

// The page of each live comment of a thread of the corpus lists the replies of the rule, the set that the TUI reads (TestCacheEqualsResolve_social), except the known limit.
for (const c of require("./resolve_corpus.js").loadCorpus().filter((k) => k.file === "threads.json")) {
  const commits = c.in.commits.map((x) => GS.indexCommit({ sha: x.sha, author: x.author, email: x.email, ts: x.time, message: x.message }));
  const entries = commits.map((x) => GS.resolveEntry(x, x.gitmsg));
  const set = global.GSR.items(entries, ""), members = global.GSR.threads(entries, set, "");
  const names = set.map((it) => commits[it.versions[0]].short);
  const below = (k, j) => { for (let p = members[j].parent, n = 0; p >= 0 && n < set.length; p = members[p].parent, n++) if (p === k) return true; return false; };
  const all = GS.resolveItems(commits.slice().reverse(), true);
  set.forEach((it, k) => {
    if (members[k].root < 0 || it.retracted) return;
    const want = set.map((_, j) => j).filter((j) => !set[j].retracted && (members[j].root === k || (members[j].root === members[k].root && below(k, j)))).map((j) => names[j]).sort();
    const got = GS.flattenThread(GS.groupThread(all.find((i) => i.commit.short === names[k]), all.filter((i) => i.header.original))).map((r) => r.comment.commit.short).sort();
    eq(got, want, "the page of " + names[k] + " in the corpus case \"" + c.name + "\" lists the replies below it");
  });
}
const tallies = GS.interactionTallies(GS.resolveItems(socialCommits.slice().reverse(), true), []);
eq(tallies.get(T), { comments: 3, reposts: 1, quotes: 1, approved: 0, changesRequested: 0 }, "interactionTallies counts the live comments, reposts and quotes of GSR.interactionCounts");
eq((tallies.get(C1) || {}).comments, 1, "a comment counts for each comment up its reply-to chain");
const elsewhere = GS.interactionTallies(resolve([commit("c60000000001", 10, social({ type: "comment", original: "#commit:" + I + "@gitmsg/pm" }), "On the issue", "Ada", "ada@example.com")]), []);
eq((elsewhere.get(I) || {}).comments, 1, "a comment counts for a target that the social lane does not hold");

const chainCommits = [
  commit(T, 100, social({ type: "post" }), "Root", "Ada", "ada@example.com"),
  comment(C1, 110), comment("c70000000001", 120, { "reply-to": orig(C1) }), comment("c80000000001", 130, { "reply-to": orig("c70000000001") }),
  commit("e90000000001", 140, social({ edits: orig("c70000000001"), original: orig(T), retracted: "true" }), "", "Ada", "ada@example.com"),
];
const lanesDone = GS.countsFromLanes(async (ext, withRetracted) => (ext === "social" ? GS.resolveItems(chainCommits.slice().reverse(), withRetracted) : []))
  .then((chained) => eq((chained.get(C1) || {}).comments, 1, "loadInteractionCounts loads the social lane with its retracted items, so a reply under a retracted reply counts up the chain"));

const lane = (ext, type, commits) => ({ spec: { ext, branch: "gitmsg/" + ext, type }, items: resolve(commits) });
const CLOSES = "#commit:" + I + "@gitmsg/pm";
const feed = GS.timelineFeed([
  lane("pm", null, [commit(I, 10, pm({ type: "issue", state: "open" }), "Crash", "Ada", "ada@example.com"),
    commit("e60000000001", 105, pm({ edits: EDITS, state: "closed" }), "Crash", "Ada", "ada@example.com")]),
  lane("review", "pull-request", [commit(PR, 20, { ext: "review", v: "0.1.0", type: "pull-request", state: "open", closes: CLOSES }, "Fix the crash", "Ada", "ada@example.com"),
    commit("e70000000001", 100, { ext: "review", v: "0.1.0", type: "pull-request", edits: "#commit:" + PR + "@gitmsg/review", state: "merged", closes: CLOSES }, "Fix the crash", "Ada", "ada@example.com"),
    commit("fb0000000002", 30, { ext: "review", v: "0.1.0", type: "feedback", "pull-request": "#commit:" + PR + "@gitmsg/review", "review-state": "approved" }, "Good", "Bob", "bob@example.com"),
    commit("fb0000000003", 40, { ext: "review", v: "0.1.0", type: "feedback", "pull-request": "#commit:" + PR + "@gitmsg/review" }, "A note", "Bob", "bob@example.com")]),
  lane("social", null, [commit(T, 50, social({ type: "post" }), "Root", "Ada", "ada@example.com")]),
]);
eq(feed.map((e) => e.commit.short + " " + (e._action || e._ext)).sort(), [I + " pm", PR + " review", T + " social", "e70000000001 merged", "fb0000000002 approved"].sort(),
  "timelineFeed gives the items of each lane, an action entry for each action, no review with no verdict, and no close that the merge hides");
eq(feed.find((e) => e._action === "approved")._target.commit.short, PR, "a review entry targets its pull request");

const titled = (c, subject) => Object.assign(c, { subject });
const actionFeed = GS.timelineFeed([
  lane("pm", null, [commit(I, 10, pm({ type: "issue", state: "open" }), "Crash", "Ada", "ada@example.com"),
    titled(commit("e80000000001", 20, pm({ edits: EDITS, state: "closed" }), "Crash, closing", "Ada", "ada@example.com"), "Crash, closing"),
    titled(commit("e80000000002", 30, pm({ edits: EDITS, state: "closed" }), "Crash, renamed", "Ada", "ada@example.com"), "Crash, renamed")]),
  lane("review", "pull-request", [commit(PR, 40, { ext: "review", v: "0.1.0", type: "pull-request", state: "open" }, "Fix the crash", "Ada", "ada@example.com"),
    commit("fb0000000004", 50, { ext: "review", v: "0.1.0", type: "feedback", "pull-request": "#unknown:" + PR, "review-state": "approved" }, "Good", "Bob", "bob@example.com"),
    commit("fb0000000005", 60, { ext: "review", v: "0.1.0", type: "feedback", edits: "#commit:fb0000000004@gitmsg/review", "review-state": "changes-requested" }, "Not yet", "Bob", "bob@example.com")]),
]);
const byAction = (short) => actionFeed.find((e) => e.commit.short === short && e._action);
eq(actionFeed.filter((e) => e._action).map((e) => e.commit.short + " " + e._action).sort(), ["e80000000001 closed", "fb0000000004 approved", "fb0000000005 changes-requested"],
  "timelineFeed gives an action entry for a first version and for an edit with an action, and none for an edit with no action");
eq([byAction("e80000000001")._subject, byAction("e80000000001")._target.commit.short, byAction("e80000000001")._ext], ["Crash, closing", I, "pm"], "an action entry has the subject of its version and targets its item");
eq([byAction("fb0000000004")._target.commit.short, byAction("fb0000000004")._subject], [PR, "Fix the crash"], "a review finds its pull request through a reference of any type and has its subject");

// The pm adapters around GSR.members, GSR.hierarchy, GSR.links, GSR.boardColumn, GSR.laneOrder and GSR.overdue.
const pmRef = (h) => "#commit:" + h + "@gitmsg/pm";
const EP = "e10000000009", K1 = "c10000000009", K2 = "c20000000009", MS = "f10000000009", BL = "b10000000009";
const pmItems = resolve([
  commit(EP, 100, pm({ type: "issue", state: "open" }), "Epic", "Ada", "ada@example.com"),
  commit(MS, 105, pm({ type: "milestone", state: "open" }), "v1", "Ada", "ada@example.com"),
  commit(K1, 110, pm({ type: "issue", state: "canceled", root: pmRef(EP), milestone: pmRef(MS), labels: "priority/urgent" }), "Root only", "Ada", "ada@example.com"),
  commit(K2, 120, pm({ type: "issue", state: "closed", parent: pmRef(K1), root: pmRef(EP), milestone: pmRef(MS), blocks: pmRef(BL), labels: "status/review,priority/high" }), "Nested", "Bob", "bob@example.com"),
  commit(BL, 130, pm({ type: "issue", state: "open", due: "2000-01-01", related: pmRef(EP) }), "Blocked", "Carol", "carol@example.com"),
]);
const byShortPM = new Map(pmItems.map((it) => [it.commit.short, it]));
const groups = GS.groupPM(pmItems);
eq((groups.byMilestone.get(MS) || []).map((it) => it.commit.short).sort(), [K1, K2], "groupPM buckets the members of GSR.members, a canceled issue included");
const hier = GS.buildIssueHierarchy(groups.issues);
eq([(hier.childrenOf.get(EP) || []).map((it) => it.commit.short), (hier.childrenOf.get(K1) || []).map((it) => it.commit.short)], [[K1], [K2]], "buildIssueHierarchy takes the parents of GSR.hierarchy: a child with root alone is a child of its root");
const linked = GS.pmLinkHeaders(pmItems);
eq(linked.get(byShortPM.get(BL))["blocked-by"], pmRef(K2), "pmLinkHeaders gives an issue blocked only by an inverse link its blocker");
const board = GS.buildBoard(groups.issues, { columns: [{ name: "Open", filter: "state:open" }, { name: "Review", filter: "status:review" }, { name: "Closed", filter: "state:closed" }] });
eq(board.columns.map((c) => c.issues.map((it) => it.commit.short).sort()), [[EP, K1, BL].sort(), [K2], []], "buildBoard places by GSR.boardColumn: a label column over a state column, and an issue that matches none in the first");
eq(GS.swimlaneOrder(groups.issues, "priority"), ["high", "urgent", ""], "swimlaneOrder gives the lanes of GSR.laneOrder, an unknown value after the known ones and none last");
eq(GS.swimlaneOrder(groups.issues, "author"), ["Ada", "Bob", "Carol"], "swimlaneOrder sorts the author lanes");
eq(GS.itemChips(byShortPM.get(BL).header, "pm").some((c) => /overdue/.test(c.class || "")), true, "itemChips marks an open item past its due date overdue through GSR.overdue");
eq(linked.get(byShortPM.get(EP)).related, pmRef(BL), "pmLinkHeaders gives the other side of a related link");
eq(GS.itemChips({ type: "issue", state: "closed", due: "2000-01-01" }, "pm").some((c) => /overdue/.test(c.class || "")), false, "itemChips reads the state: a closed item past its due date is not overdue");
const expiredChips = (header, ext) => GS.itemChips(header, ext).filter((c) => c.label === "expired").map((c) => c.kind + " " + c.class);
eq([expiredChips({ type: "memo", labels: "kind/fact,expires/2020-01-01" }, "memo"), expiredChips({ type: "memo", labels: "expires/2999-12-31" }, "memo"), expiredChips({ type: "memo" }, "memo"), expiredChips({ type: "issue", state: "open", labels: "expires/2020-01-01" }, "pm"), expiredChips({ labels: "expires/2020-01-01" }, "memo")],
  [["date chip-due overdue"], [], [], [], ["date chip-due overdue"]], "itemChips marks a memo expired through GSR.expired: no chip before the date, with no label or on an issue, and a chip on a memo with no type");
const GONE = "c30000000009", TL = "c40000000009";
const withGone = GS.resolveItems([
  commit(EP, 100, pm({ type: "issue", state: "open" }), "Epic", "Ada", "ada@example.com"),
  commit(MS, 105, pm({ type: "milestone", state: "open" }), "v1", "Ada", "ada@example.com"),
  commit(GONE, 110, pm({ type: "issue", state: "open", root: pmRef(EP), blocks: pmRef(BL) }), "Gone", "Ada", "ada@example.com"),
  commit(BL, 120, pm({ type: "issue", state: "open" }), "Blocked", "Ada", "ada@example.com"),
  commit(TL, 130, pm({ state: "open", milestone: pmRef(MS) }), "Typeless", "Imp", "imp@example.com"),
  // The retraction carries the fields of the issue, so only the retracted flag keeps it out.
  commit("e10000000019", 140, pm({ edits: pmRef(GONE), retracted: "true", root: pmRef(EP), blocks: pmRef(BL) }), "", "Ada", "ada@example.com"),
].reverse(), true);
const byShortGone = new Map(withGone.map((it) => [it.commit.short, it]));
eq((GS.buildIssueHierarchy(withGone).childrenOf.get(EP) || []).length, 0, "buildIssueHierarchy keeps no retracted child");
eq(GS.pmLinkHeaders(withGone).get(byShortGone.get(BL))["blocked-by"], undefined, "pmSet carries the retracted flag: a retracted issue gives no inverse link");
eq((GS.groupPM(withGone).byMilestone.get(MS) || []).map((it) => it.commit.short), [TL], "groupPM reads a member with no type as an issue, the default type of pm");
const imported = resolve([commit("c50000000009", 150, pm({ type: "issue", state: "open", "origin-author-name": "Dave" }), "Imported", "Importer", "import@example.com")]);
eq(GS.swimlaneOrder(imported, "author"), ["Dave"], "swimlaneValue reads the origin author of an issue");
eq([GS.typeGlyph({ header: { type: "issue", state: "cancel" } }, "pm"), GS.typeGlyph({ header: { type: "milestone", state: "cancel" } }, "pm"), GS.typeGlyph({ header: { type: "sprint", state: "cancel" } }, "pm")], ["☒", "◆", "⊘"], "typeGlyph reads each spelling of the canceled state through GSR.isCanceled");
eq([GS.chipStateClass("cancel"), GS.headChips({ type: "issue" }, "pm", "", false)[0].label], ["canceled", "open"], "chipStateClass reads the canceled state through GSR.isCanceled and a head chip with no state is open through GSR.itemState");

// The review adapters around GSR.feedback, GSR.reviewSummary, GSR.anchor, GSR.diffLineKeys, GSR.isDraft and GSR.refTarget.
const rv = (h) => Object.assign({ ext: "review", v: "0.1.0" }, h);
const RP = "d20000000001", CP = "d20000000002", FORK = "https://example.com/fork/app", ORIG = FORK + "#commit:0f0000000001@gitmsg/review";
const reviewItems = resolve([
  commit(RP, 10, rv({ type: "pull-request", state: "open", reviewers: "bob@example.com" }), "Fix", "Ada", "ada@example.com"),
  commit(CP, 20, rv({ type: "pull-request", state: "open", adopts: ORIG }), "Adopted", "Ada", "ada@example.com"),
  commit("fd0000000001", 30, rv({ type: "feedback", "pull-request": "#commit:" + RP + "@gitmsg/review", "review-state": "approved", file: "x", "new-line": "1" }), "Good", "Bob", "Bob@Example.com"),
  commit("fd0000000002", 40, rv({ type: "feedback", original: "#commit:" + RP + "@gitmsg/review", "review-state": "changes-requested" }), "Original only", "Carol", "carol@example.com"),
  commit("fd0000000003", 50, rv({ type: "feedback", "pull-request": "#commit:" + RP.slice(0, 7) + "@gitmsg/review", "review-state": "changes-requested" }), "Short", "Dave", "dave@example.com"),
  commit("fd0000000004", 60, rv({ type: "feedback", "pull-request": ORIG, "review-state": "changes-requested" }), "On the original", "Erin", "erin@example.com"),
  commit("fd0000000005", 70, rv({ type: "feedback", "pull-request": "https://example.com/other/app#commit:0e0000000001@gitmsg/review", "review-state": "approved" }), "Elsewhere", "Fay", "fay@example.com"),
]);
const shortOfRv = (list) => list.map((it) => it.commit.short).sort();
const byShortRv = new Map(reviewItems.map((it) => [it.commit.short, it]));
eq(shortOfRv(GS.prFeedback(reviewItems, byShortRv.get(RP)).all), ["fd0000000001"], "prFeedback takes the feedback of GSR.feedback: no original alone and no hash of 7 characters");
eq(shortOfRv(GS.prFeedback(reviewItems, byShortRv.get(CP)).all), ["fd0000000004"], "prFeedback gives a copy the feedback of the fork original it adopts");
const forkPull = { commit: { hash: "0f0000000001" + "0".repeat(28), short: "0f0000000001" }, header: rv({ type: "pull-request", state: "open" }), fork: { repo: FORK } };
eq(shortOfRv(GS.prFeedback(reviewItems, forkPull).all), ["fd0000000004"], "prFeedback reads a fork pull request in the repository of the fork");
eq(GS.feedbackPullRequest(reviewItems, byShortRv.get("fd0000000004")).commit.short, CP, "feedbackPullRequest finds the copy of an adopted original");
const splitOf = (pr) => { const f = GS.prFeedback(reviewItems, byShortRv.get(pr)); return [shortOfRv(f.file), shortOfRv(f.nonFile)]; };
eq([splitOf(RP), splitOf(CP)], [[["fd0000000001"], []], [[], ["fd0000000004"]]], "prFeedback splits the feedback with a file from the rest");
const rs = GS.reviewSummary(GS.prFeedback(reviewItems, byShortRv.get(RP)).all, "bob@example.com,carol@example.com");
eq([rs.approved, rs.pending, rs.isApproved, rs.reviewers.map((r) => r.name + " " + r.email + " " + r.state)], [1, 1, false, ["Bob bob@example.com approved"]], "reviewSummary passes the declared reviewers of the field to GSR.reviewSummary, keeps its result and names each chip");
const OTHER = "https://example.com/other/app";
const rvTallies = GS.interactionTallies([], reviewItems, ["", OTHER]);
eq([(rvTallies.get(RP) || {}).comments, (rvTallies.get(RP) || {}).changesRequested, (rvTallies.get(CP) || {}).changesRequested, (rvTallies.get("0e0000000001") || {}).approved],
  [1, 0, 1, 1], "interactionTallies counts the feedback of GSR.feedback, the original of a copy for the copy, and a pull request of a trusted repository under its hash");
const untrusted = GS.interactionTallies([], reviewItems, [""]).get("0e0000000001") || {};
eq([untrusted.comments, untrusted.approved], [1, 0], "interactionTallies counts a feedback on a pull request of a repository that GSR.canReview does not trust as a reply with no verdict");
const forkFeedback = GS.prFeedback(reviewItems, forkPull).all;
const forkSummary = (trusted) => { const s = GS.reviewSummary(forkFeedback, "", FORK, trusted); return [s.changesRequested, s.reviewers.map((r) => r.email + " " + r.state)]; };
eq([forkSummary(GS.reviewTrusted([forkPull])), forkSummary(GS.reviewTrusted([]))], [[1, ["erin@example.com changes-requested"]], [0, ["erin@example.com commented"]]],
  "reviewSummary counts the verdict on a fork pull request when reviewTrusted names the fork of the fork area, and reads it as a comment when it does not");
const hunksBySide = [{ lines: [{ op: "eq", oldN: 1, newN: 1, line: "a" }, { op: "add", oldN: null, newN: 2, line: "b" }, { op: "del", oldN: 2, newN: null, line: "c" }] }];
const anchored = GS.anchorFeedback([{ header: { file: "x", "old-line": "2" } }, { header: { file: "x", "new-line": "0", "old-line": "1" } }, { header: { file: "x", "new-line": "2x" } }, { header: { file: "x", "new-line": "2" } }, { header: { file: "x", "new-line": "99" } }], hunksBySide);
eq([[...anchored.byKey.keys()], anchored.offscreen.length], [["o2", "o1", "n2"], 2], "anchorFeedback keys by GSR.anchor and GSR.diffLineKeys: an old line, a new line of 0 and a new line; a line that is no number and a line that no hunk shows offscreen");
eq([GS.feedbackAnchorLabel({ file: "x", "new-line": "7x" }), GS.hunkLineKeys({ oldN: 3, newN: 4 })], ["x", ["n4", "o3"]], "feedbackAnchorLabel and hunkLineKeys read GSR.anchor and GSR.diffLineKeys");
eq([GS.headChips({ type: "pull-request", state: "closed", draft: "true" }, "review", "", false)[0].label, GS.headChips({ type: "pull-request", draft: "true" }, "review", "", false)[0].label], ["closed", "draft"], "headChips reads the draft flag through GSR.isDraft");
const stackedHref = (deps) => (GS.itemChips({ type: "pull-request", "depends-on": deps }, "review").find((c) => c.label === "stacked") || {}).href;
eq([stackedHref("#commit:" + RP + "@gitmsg/review"), stackedHref(FORK + "#commit:" + RP + "@gitmsg/review")], ["#commit:" + RP + "@gitmsg/review", undefined], "itemChips links the stacked target of GSR.refTarget");

// A pull request of the fork area names the fork for a relative head and this repository for its base, through GSR.branchTarget.
const FP = { type: "pull-request", state: "open", base: "https://example.com/team/app#branch:main", head: "#branch:feature", "base-tip": "b".repeat(12), "head-tip": "c".repeat(12) };
const fpChips = GS.itemChips(FP, "review", { fork: FORK });
const [fpBranches, fpTips] = fpChips.filter((c) => c.parts).map((c) => c.parts.map((p) => [p.label, p.href || ""]));
eq(fpBranches, [["example.com/fork/app:feature", FORK + "#branch:feature"], ["main", "#branch:main"]], "itemChips names the head of a fork pull request in the fork by GSR.branchLabel and its base in this repository");
eq(fpTips, [["c".repeat(12), "#commit:" + "c".repeat(12) + "@"], ["b".repeat(12), "#commit:" + "b".repeat(12) + "@main"]], "itemChips links the head tip of a fork pull request with no branch of this repository and the base tip on the base branch");
eq(GS.itemChips(FP, "review").find((c) => c.icon === "⎇").parts.map((p) => p.label), ["feature", "example.com/team/app:main"], "itemChips of a pull request of this repository reads the fields as written");
const branchLabels = (base) => GS.itemChips({ type: "pull-request", head: "#branch:feature", base }, "review").find((c) => c.icon === "⎇").parts.map((p) => [p.label, p.href || ""]);
eq([branchLabels("https://gitlab.com/group/sub/app#branch:main"), branchLabels("https://gitlab.com/group/sub/deep/app#branch:main"), branchLabels("local:/tmp/some/dir#branch:main"), branchLabels("#commit:abc123456789")],
  [[["feature", "#branch:feature"], ["gitlab.com/group/sub/app:main", "https://gitlab.com/group/sub/app#branch:main"]], [["feature", "#branch:feature"], ["gitlab.com/group/sub/deep/app:main", "https://gitlab.com/group/sub/deep/app#branch:main"]], [["feature", "#branch:feature"], ["local:/tmp/some/dir:main", ""]], [["feature", "#branch:feature"], ["#commit:abc123456789", ""]]],
  "itemChips labels a branch of another repository by GSR.branchLabel: the identity with no scheme, a colon and the branch, and links only an https repository");

// A feedback that names a third repository by URL with the hash of an own pull request is no feedback of it, on the card, in the detail and in the timeline.
const THIRD = "https://example.com/third/app#commit:" + RP + "@gitmsg/review";
const thirdCommits = [
  commit(RP, 10, rv({ type: "pull-request", state: "open" }), "Fix", "Ada", "ada@example.com"),
  commit("fd0000000006", 30, rv({ type: "feedback", "pull-request": THIRD, "review-state": "approved" }), "Elsewhere", "Gus", "gus@example.com"),
];
const thirdItems = resolve(thirdCommits);
const thirdTally = GS.interactionTallies([], thirdItems).get(RP) || { comments: 0, approved: 0 };
const thirdEntry = GS.timelineFeed([lane("review", "pull-request", thirdCommits)]).find((e) => e._action === "approved");
eq([thirdTally.comments, thirdTally.approved, GS.prFeedback(thirdItems, thirdItems.find((it) => it.commit.short === RP)).all.length, thirdEntry._target.commit.short], [0, 0, 0, "fd0000000006"],
  "the card tallies, the detail and the timeline target agree: a feedback that names a third repository by URL with the hash of an own pull request is no feedback of it");

// A review message with no type is a pull request on each lane filter of the app (GSR.defaultType); a release message with no type is no release.
const NT = "d30000000001";
const typeless = resolve([commit(NT, 10, rv({ state: "open" }), "Typeless change", "Ada", "ada@example.com")]);
eq([GS.laneType(typeless[0], "review"), GS.laneType({ header: {} }, "release"), GS.laneType({ header: { type: "note" } }, "release")], ["pull-request", "release", "note"], "laneType reads a review item with no type as a pull request, a release with no type as a release (GSR.itemType), and a release message of another type as that type");
eq(GS.timelineFeed([lane("review", "pull-request", [commit(NT, 10, rv({ state: "open" }), "Typeless change", "Ada", "ada@example.com")])]).map((e) => e.commit.short), [NT], "the timeline lists a review message with no type as a pull request");
eq(GS.extensionStats({ review: typeless }).prs, { open: 1, merged: 0, closed: 0, total: 1 }, "the analytics count a review message with no type as an open pull request");
eq(GS.searchItemsFaceted("typeless", { review: typeless }).groups.map((g) => g.ext + " " + g.count), ["review 1"], "the search finds a review message with no type in the pull request group");

// The release, tag, state and search adapters of gs-core.js around GSR.latestRelease, GSR.assetURL, GSR.tagOrder, GSR.stateRef, GSR.lists, GSR.forks and GSR.parseSearch.
const relItem = (short, time, header) => ({ commit: { hash: (short + "0".repeat(40)).slice(0, 40), short }, header, effectiveTime: time });
eq([
  GS.latestReleaseLabel([relItem("a1", 1, { type: "release", version: "1.0.0" }), relItem("a2", 2, { version: "1.1.0" }), relItem("a3", 3, { type: "note", version: "9.0.0" })]),
  GS.latestReleaseLabel([relItem("b1", 1, { type: "release", version: "1.0.0" }), relItem("b2", 2, { type: "release", version: "2.0.0-" })]),
  GS.latestReleaseLabel([relItem("c1", 5, { type: "release", version: "3.0.0", tag: "first" }), relItem("c2", 5, { type: "release", version: "3.0.0+b", tag: "second" })]),
  GS.latestReleaseLabel([relItem("d1", 1, { type: "release", version: "1.0.0-rc.1" })]),
  GS.latestReleaseLabel([relItem("f1", 1, { type: "release", version: "1.3.0" }), relItem("f2", 2, { type: "release", version: "1.4.0", prerelease: "true" })]),
  GS.latestReleaseLabel([relItem("g1", 5, { type: "release", tag: "nightly" })]),
], ["v1.1.0", "v1.0.0", "v3.0.0+b", "", "v1.3.0", "nightly"], "latestReleaseLabel names the release of GSR.latestRelease: a release with no type counts and one of another type does not, an empty prerelease suffix is no stable version, the higher hash wins on one version and one time, only prereleases give none, the prerelease field is the mark, and a release with no version is named by its tag");
eq([
  GS.latestReleaseLabel([relItem("h1", 1, { type: "release", tag: "v1.0.0", version: "1.0.0" }), relItem("h2", 2, { type: "release", version: "v3.1.0" })]),
  GS.latestReleaseLabel([relItem("i1", 1, { type: "release", tag: "v1.0.0", version: "1.0.0" }), relItem("i2", 2, { type: "release", version: " 3.0.0 " })]),
  GS.latestReleaseLabel([relItem("j1", 1, { type: "release", tag: "v1.0.0", version: "1.0.0" }), relItem("j2", 2, { type: "release", tag: "v2.0.0" })]),
  GS.latestReleaseLabel([relItem("k1", 1, { type: "release", tag: "v1.0.0", version: "1.0.0" }), relItem("k2", 2, { type: "release", tag: "2.5.0" })]),
  GS.latestReleaseLabel([relItem("l1", 1, { type: "release", tag: "v1.0.0", version: "1.0.0" }), relItem("l2", 2, { type: "release", tag: "vault" })]),
], ["v3.1.0", "v3.0.0", "v2.0.0", "v2.5.0", "v1.0.0"], "latestReleaseLabel reads each release through GSR.versionOf, as LatestStableVersion of the Go records does: a version with a v or outer spaces, a tag with no version, a tag with no v, and a tag that gives no version");
eq(GS.extensionStats({ release: [relItem("e1", 1, { version: "1.0.0" }), relItem("e2", 2, { type: "note" })] }).releases, 1, "the analytics count a release with no type and no release message of another type");
eq([GS.laneType({ header: {} }, "memo"), GS.laneType({ header: { type: "note" } }, "memo"), GS.laneType({ header: {} }, "pm"), GS.laneType({ header: { type: "sprint" } }, "pm"), GS.laneType({ header: {} }, "social"), GS.laneType({ header: { type: "comment" } }, "social")],
  ["memo", "note", "issue", "sprint", "post", "comment"], "laneType reads the type of each lane through GSR.itemType: a memo, an issue and a post with no type, and the type field when it is set");
const memoItems = [relItem("m1", 1, { type: "memo" }), relItem("m2", 2, {}), relItem("m3", 3, { type: "note" })];
eq(GS.extensionStats({ memo: memoItems }).memos, 2, "the analytics count a memo with no type and no memo message of another type");
const assets = GS.releaseAssets({ artifacts: "a.tar.gz", checksums: "SUMS", "artifact-url": "https://dl.example.com/v1//" });
eq([assets.artifacts[0].href, assets.checksums.href, GS.releaseAssets({ artifacts: "a.tar.gz", "artifact-url": "javascript:alert(1)" }).artifacts[0].href],
  ["https://dl.example.com/v1/a.tar.gz", "https://dl.example.com/v1/SUMS", null], "releaseAssets links each asset through GSR.assetURL: no trailing slash, and no link that is not fetchable");

const tagsDone = (async () => {
  const named = (names, times) => names.map((name, i) => ({ name, sha: "", time: times[i] }));
  const dates = (tags) => new Map(tags.map((t) => [t.name, { time: t.time }]));
  const order = async (names, times) => { const tags = named(names, times); return (await GS.orderTags(null, tags, dates(tags))).map((t) => t.name); };
  eq(await order(["v3.1.0.41f0e9d", "v3.1.0.7a1b2c3", "v3.0.9.aa11bb2", "\ue000", "\u{1F600}", "zeta"], [100, 200, 50, 0, 0, 0]),
    ["v3.1.0.7a1b2c3", "v3.1.0.41f0e9d", "v3.0.9.aa11bb2", "\u{1F600}", "\ue000", "zeta"], "orderTags gives the order of GSR.tagOrder: hash suffixes by date, not by name, and names by code point");
  const tagCtx = Object.assign(GS.newContext("http://bucket.test/tags/"), { manifest: Promise.resolve({ "refs/tags/v1.9.0": "1".repeat(40), "refs/tags/v1.10.0": "2".repeat(40), "refs/tags/\ue000": "3".repeat(40), "refs/tags/\u{1F600}": "4".repeat(40) }) });
  eq((await GS.listTags(tagCtx)).map((t) => t.name), ["v1.10.0", "v1.9.0", "\u{1F600}", "\ue000"], "listTags sorts by GSR.compareTags");

  const enc = new TextEncoder();
  const sha = (s) => (s + "0".repeat(40)).slice(0, 40);
  const stateCtx = (refs) => {
    const ctx = GS.newContext("http://seeded/");
    const manifest = {};
    Object.entries(refs).forEach(([ref, message], i) => {
      const id = sha("f" + i.toString(16).padStart(3, "0"));
      manifest[ref] = id;
      ctx.objects.set(id, { type: "commit", body: enc.encode("tree " + sha("ee") + "\nauthor Ada <ada@example.com> " + (1750000000 + i) + " +0000\n\n" + message) });
    });
    ctx.manifest = Promise.resolve(manifest);
    return ctx;
  };
  const realFetch = global.fetch;
  global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });
  const L = "refs/gitmsg/social/lists/";
  const listCtx = stateCtx({ [L + "team/_meta"]: "{\"name\":\"Team\"}", [L + "team/items/1"]: "https://example.com/b#branch:main", [L + "team/items/2"]: "\u0085", [L + "B/_meta"]: "{}", [L + "a/_meta"]: "{}", [L + "bare/items/1"]: "https://example.com/bare", [L + "text/_meta"]: "Team", [L + "legacy"]: "{\"name\":\"Legacy\"}", [L + "team/items/a/b"]: "https://example.com/deep" });
  eq((await GS.loadListsSummary(listCtx)).map((l) => l.id + ":" + l.count), ["social/B:0", "social/a:0", "social/team:1"], "loadListsSummary lists the lists of GSR.lists by code point: no list with no _meta, a meta that is not JSON or a legacy ref, and a member of spaces is a tombstone");
  eq((await GS.loadListDetail(listCtx, "social/team")).members, ["https://example.com/b#branch:main"], "loadListDetail gives the live members of GSR.lists");
  const F = "refs/gitmsg/core/forks/";
  const forkCtx = stateCtx({ [F + "111111111111"]: "https://Example.com/one/repo.git", [F + "222222222222"]: "https://example.com/one/repo", [F + "333333333333"]: "https://example.com/two/repo\nfrom the import", [F + "a/b"]: "https://example.com/deep/repo", [F + "444444444444"]: "" });
  const forks = await GS.loadForks(forkCtx);
  eq([forks.map((f) => f.url).sort(), forks.complete], [["https://Example.com/one/repo.git", "https://example.com/two/repo"], true], "loadForks gives the forks of GSR.forks: one address for each identity, the first line of the message, no tombstone and no ref of another shape");
  global.fetch = realFetch;
})();

const sf = GS.searchFilters("dark Type:issue state:open repo:https://x.test/r @Ada after:2026-13-01 before:2026-11-28 hash:xyz");
eq([sf.terms, sf.typed.state, sf.typed.author, sf.hashes, sf.dateFrom, sf.dateTo], ["dark type:issue repo:https://x.test/r", ["open"], ["ada"], ["xyz"], null, Date.UTC(2026, 10, 28) / 1000],
  "searchFilters reads GSR.parseSearch: a filter in upper case and repo: are text, state: and @ are facets, a date that does not parse is no bound and no text, before: is the start of its day, and a hash: value is a hash");
eq([GS.searchFilters("abc1234 abc").hashes, GS.searchFilters("abc1234 abc").terms, GS.searchFilters("after:2026-01-02").dateFrom], [["abc1234"], "abc", Date.UTC(2026, 0, 2) / 1000],
  "searchFilters reads a bare token of 7 to 40 hex characters as a hash prefix and a shorter one as text, and after: is the start of its day");

const ANN = "ann@example.test", BOB = "bob@example.test", MAINT = "maint@example.test";
const check = (email, on, extra) => Object.assign({ by: "pusher@example.test", on: on || "2026-06-30", source: "forge_gpg", host: "forge.example", email }, extra || {});
const withChecks = (commits, checks) => GS.resolveItems(commits.slice().reverse(), false, (hash) => checks[hash] || null);
const full = (short) => (short + "0".repeat(40)).slice(0, 40);
const MI = "d10000000001", ME = "d20000000001", MEDITS = "#commit:" + MI + "@gitmsg/pm";
const markedIssue = [
  commit(MI, 100, pm({ type: "issue", state: "open" }), "Crash", "Ann", ANN),
  commit(ME, 110, pm({ edits: MEDITS, state: "closed" }), "Crash, closed", "Bob", BOB),
];
const [marked] = withChecks(markedIssue, { [full(MI)]: check(ANN), [full(ME)]: check(BOB) });
eq([marked.editorEmail, marked.marks.author && marked.marks.author.email, marked.marks.editor && marked.marks.editor.email, marked.marks.adopter],
  [BOB, ANN, BOB, null], "resolveItems gives an item the email of its editor and the checks of the author and the editor of the version that shows");
eq(marked.versions.map((v) => [v.editorEmail, v.marks.author && v.marks.author.email, v.marks.editor && v.marks.editor.email, v.marks.own && v.marks.own.email]),
  [["", ANN, null, ANN], [BOB, ANN, BOB, BOB]], "resolveItems gives each version its editor email, its marks by GSR.marks and the check of its own commit");
const [unsignedEdit] = withChecks(markedIssue, { [full(MI)]: check(ANN) });
eq([unsignedEdit.marks.author, unsignedEdit.marks.editor, unsignedEdit.versions[0].marks.author.email], [null, null, ANN], "an edit of another person with no record gives no mark to the author and the editor of the version that shows");
const [prefixOnly] = withChecks(markedIssue, { [(MI + "1".repeat(40)).slice(0, 40)]: check(ANN), [(ME + "1".repeat(40)).slice(0, 40)]: check(BOB) });
eq([prefixOnly.marks.author, prefixOnly.marks.editor, prefixOnly.versions[0].marks.own], [null, null, null], "a record of another hash with the same 12 characters gives no mark");
const [otherPerson] = withChecks(markedIssue.slice(0, 1), { [full(MI)]: check(BOB) });
eq(otherPerson.marks.author, null, "a record of another person than the git author gives no mark");
const copyHeader = pm({ type: "issue", adopts: "https://example.com/fork#commit:0a0000000001@gitmsg/pm" });
const [copy] = withChecks([commit("c10000000001", 100, copyHeader, "Copy", "Maint", MAINT)], { [full("c10000000001")]: check(MAINT) });
eq([copy.marks.author, copy.marks.adopter && copy.marks.adopter.email], [null, MAINT], "a copy gives no author mark and the adopter mark of its git author");

const DOC = { v: 1, checks: [check(ANN, "2026-06-30"), check(BOB, "2026-04-01"), check(ANN, "2026-03-31"), check(ANN, "2026-07-01"), check(ANN, "2026-07-02")],
  commits: { [full("a1")]: 0, [full("a2")]: 1, [full("a3")]: 2, [full("a4")]: 3, [full("a5")]: 4, [full("a6").toUpperCase()]: 0, ["a7".repeat(6)]: 0, [full("a8")]: 9 } };
const read = GS.markChecks(DOC, "2026-06-30");
eq([...read.keys()].sort(), [full("a1"), full("a2"), full("a4")], "markChecks keeps a record of up to 90 days before and one day after the day, and drops an older one, a later one, a key that is no full lower case hash and an index with no check");
eq(read.get(full("a2")), check(BOB, "2026-04-01"), "markChecks gives the check of the record");
eq([GS.markChecks(Object.assign({}, DOC, { v: 2 }), "2026-06-30").size, GS.markChecks(null, "2026-06-30").size, GS.markChecks({ v: 1 }, "2026-06-30").size], [0, 0, 0], "markChecks reads another version, no document and a document with no records as none");

GS.setSiteChecks(GS.markChecks({ v: 1, checks: [check(ANN)], commits: { [full(MI)]: 0 } }, "2026-06-30"));
const [fromModule] = GS.resolveItems(markedIssue.slice(0, 1).reverse());
eq(fromModule.marks.author && fromModule.marks.author.email, ANN, "a caller with no checks gets the checks of the artifact of the module");
eq([GS.commitCheck(commit(MI, 100, null, "Crash", "Ann", ANN)) && GS.commitCheck(commit(MI, 100, null, "Crash", "Ann", ANN)).email, GS.commitCheck(commit(MI, 100, null, "Crash", "Mallory", "mallory@example.test"))],
  [ANN, null], "commitCheck gives the check of a commit whose git author is the person of its record, and none for another author");
const forkEntry = (sha, extra) => Object.assign({ sha, author: "Ann", email: ANN, ts: 100, subject: "From the fork", repo: "https://example.com/fork", head: "c", header: 'GitMsg: ext="review" v="0.1.0" type="pull-request" state="open"' }, extra || {});
const forkItems = GS.forkPullItems({ version: 1, items: [forkEntry(full("f1"), { check: check(ANN) }), forkEntry(full(MI)), forkEntry(full("f3"), { check: check(ANN, "2026-01-01") })] }, "2026-06-30");
const forkMark = (sha) => { const it = forkItems.find((i) => i.commit.hash === sha); return it.marks.author && it.marks.author.email; };
eq([forkMark(full("f1")), forkMark(full(MI)), forkMark(full("f3"))], [ANN, null, null], "a fork entry gives its check to its own entry only, not the artifact of the module, and an old check gives none");
GS.setSiteChecks(new Map());

Promise.all([lanesDone, tagsDone]).then(() => {
  console.log(`\n${pass} passed, ${fail} failed`);
  process.exit(fail ? 1 : 0);
});
