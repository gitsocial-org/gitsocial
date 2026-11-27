// unit_resolve_adapters.js - the adapters of gs-core.js around GSR: the item shape that resolveItems builds and the verdict that reviewSummary reads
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

console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail ? 1 : 0);
