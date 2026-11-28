// unit_resolve_adapters.js - the adapters of gs-core.js around GSR: the item shape that resolveItems builds, the verdict that reviewSummary reads, and the thread, the tallies and the timeline feed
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

lanesDone.then(() => {
  console.log(`\n${pass} passed, ${fail} failed`);
  process.exit(fail ? 1 : 0);
});
