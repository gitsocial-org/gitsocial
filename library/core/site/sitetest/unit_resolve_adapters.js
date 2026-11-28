// unit_resolve_adapters.js - the adapters of gs-core.js around GSR: the item shape that resolveItems builds, the verdict that reviewSummary reads, the thread, the tallies and the timeline feed, and the review adapters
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
const flat = GS.flattenThread(GS.groupThread(T, live.filter((i) => i.header.original)));
eq(flat.map((r) => r.comment.commit.short + " " + r.depth), [C1 + " 0", N1 + " 1", C2 + " 0"], "groupThread lists the comments of GSR.threads in the order of GSR.orderThread, a tie by hash, and no repost, quote or 7-character reference");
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
const rvTallies = GS.interactionTallies([], reviewItems);
eq([(rvTallies.get(RP) || {}).comments, (rvTallies.get(RP) || {}).changesRequested, (rvTallies.get(CP) || {}).changesRequested, (rvTallies.get("0e0000000001") || {}).approved],
  [1, 0, 1, 1], "interactionTallies counts the feedback of GSR.feedback, the original of a copy for the copy, and a pull request of another repository under its hash");
const hunksBySide = [{ lines: [{ op: "eq", oldN: 1, newN: 1, line: "a" }, { op: "add", oldN: null, newN: 2, line: "b" }, { op: "del", oldN: 2, newN: null, line: "c" }] }];
const anchored = GS.anchorFeedback([{ header: { file: "x", "old-line": "2" } }, { header: { file: "x", "new-line": "0", "old-line": "1" } }, { header: { file: "x", "new-line": "2x" } }, { header: { file: "x", "new-line": "2" } }, { header: { file: "x", "new-line": "99" } }], hunksBySide);
eq([[...anchored.byKey.keys()], anchored.offscreen.length], [["o2", "o1", "n2"], 2], "anchorFeedback keys by GSR.anchor and GSR.diffLineKeys: an old line, a new line of 0 and a new line; a line that is no number and a line that no hunk shows offscreen");
eq([GS.feedbackAnchorLabel({ file: "x", "new-line": "7x" }), GS.hunkLineKeys({ oldN: 3, newN: 4 })], ["x", ["n4", "o3"]], "feedbackAnchorLabel and hunkLineKeys read GSR.anchor and GSR.diffLineKeys");
eq([GS.headChips({ type: "pull-request", state: "closed", draft: "true" }, "review", "", false)[0].label, GS.headChips({ type: "pull-request", draft: "true" }, "review", "", false)[0].label], ["closed", "draft"], "headChips reads the draft flag through GSR.isDraft");
const stackedHref = (deps) => (GS.itemChips({ type: "pull-request", "depends-on": deps }, "review").find((c) => c.label === "stacked") || {}).href;
eq([stackedHref("#commit:" + RP + "@gitmsg/review"), stackedHref(FORK + "#commit:" + RP + "@gitmsg/review")], ["#commit:" + RP + "@gitmsg/review", undefined], "itemChips links the stacked target of GSR.refTarget");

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
eq([GS.laneType(typeless[0], "review"), GS.laneType({ header: {} }, "release")], ["pull-request", ""], "laneType reads a review item with no type as a pull request, and a release with no type as none");
eq(GS.timelineFeed([lane("review", "pull-request", [commit(NT, 10, rv({ state: "open" }), "Typeless change", "Ada", "ada@example.com")])]).map((e) => e.commit.short), [NT], "the timeline lists a review message with no type as a pull request");
eq(GS.extensionStats({ review: typeless }).prs, { open: 1, merged: 0, closed: 0, total: 1 }, "the analytics count a review message with no type as an open pull request");
eq(GS.searchItemsFaceted("typeless", { review: typeless }).groups.map((g) => g.ext + " " + g.count), ["review 1"], "the search finds a review message with no type in the pull request group");

lanesDone.then(() => {
  console.log(`\n${pass} passed, ${fail} failed`);
  process.exit(fail ? 1 : 0);
});
