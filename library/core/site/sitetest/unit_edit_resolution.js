// unit_edit_resolution.js - edit resolution of the site app (GITMSG.md 1.5): a field
// that the latest edit omits has no value, the fixed fields come from the first
// version, the content is the edit's, and each version shows its own fields.
const GS = require("../assets/gs-core.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
const H = (s) => s.repeat(12).slice(0, 12);
// commit builds one non-hollow commit record with its parsed header.
function commit(short, time, gitmsg, content) {
  return { hash: (short + "0".repeat(40)).slice(0, 40), short, authorName: "Ada", authorEmail: "ada@example.com", authorTime: time, content, subject: content.split("\n")[0], rawMessage: content, gitmsg, refs: [] };
}
// strip drops the keys every header carries and sorts the rest, so a test names only the fields it pins.
const strip = (h) => Object.fromEntries(Object.entries(h).filter(([k]) => !["ext", "v", "edits"].includes(k)).sort(([a], [b]) => (a < b ? -1 : 1)));

console.log("=== an absent field has no value ===");
{
  const P = H("a"), edits = "#commit:" + P + "@gitmsg/review";
  const canon = commit(P, 100, { ext: "review", v: "0.1.0", type: "pull-request", state: "open", draft: "true", reviewers: "bob@example.com", labels: "kind/bug" }, "Rework the walk\n\nbody v0");
  const mid = commit(H("b"), 110, { ext: "review", v: "0.1.0", type: "pull-request", edits, state: "open", draft: "true", labels: "kind/bug,area/core" }, "Rework the walk\n\nbody v1");
  const ready = commit(H("c"), 120, { ext: "review", v: "0.1.0", edits, state: "open", labels: "kind/bug" }, "Rework the walk, ready\n\nbody v2");
  const item = GS.resolveItems([ready, mid, canon])[0];
  eq(strip(item.header), strip({ type: "pull-request", state: "open", labels: "kind/bug" }), "the header is the latest edit's: no draft, no reviewers, the type of the first version");
  eq(item.content, "Rework the walk, ready\n\nbody v2", "the content is the latest edit's");
  eq(item.versions.map((v) => strip(v.header)), [
    { type: "pull-request", state: "open", draft: "true", reviewers: "bob@example.com", labels: "kind/bug" },
    { type: "pull-request", state: "open", draft: "true", labels: "kind/bug,area/core" },
    { type: "pull-request", state: "open", labels: "kind/bug" },
  ].map(strip), "each version shows the fields of that edit alone");
  eq(item.versions.map((v) => v.content), ["Rework the walk\n\nbody v0", "Rework the walk\n\nbody v1", "Rework the walk, ready\n\nbody v2"], "each version shows its own content");
  const R = H("d");
  const rel = commit(R, 100, { ext: "release", v: "0.1.0", type: "release", tag: "v1.0.0", prerelease: "true" }, "Ship it");
  const stable = commit(H("e"), 110, { ext: "release", v: "0.1.0", type: "release", edits: "#commit:" + R + "@gitmsg/release", tag: "v1.0.0" }, "Ship it");
  eq(strip(GS.resolveItems([stable, rel])[0].header), strip({ type: "release", tag: "v1.0.0" }), "a release edited with no prerelease is stable");
}

console.log("=== the fixed fields come from the first version ===");
{
  const C = H("1"), O = "#commit:" + H("9") + "@gitmsg/social";
  const origin = { "origin-author-name": "Alice", "origin-author-email": "alice@example.com", "origin-platform": "github", "origin-time": "2025-01-06T10:30:00Z", "origin-url": "https://forge.example/c/1" };
  const canon = commit(C, 100, Object.assign({ ext: "social", v: "0.1.0", type: "comment", original: O, "reply-to": O }, origin), "First words");
  const edit = commit(H("2"), 110, { ext: "social", v: "0.1.0", type: "post", edits: "#commit:" + C + "@gitmsg/social", original: "#commit:" + H("8") + "@gitmsg/social", "reply-to": "#commit:" + H("7") + "@gitmsg/social", adopts: "https://forge.example/x#commit:" + H("6") + "@gitmsg/social", "origin-author-name": "Mallory", "origin-url": "https://forge.example/c/2" }, "Second words");
  const item = GS.resolveItems([edit, canon])[0];
  eq(strip(item.header), strip(Object.assign({ type: "comment", original: O, "reply-to": O }, origin)), "type, original, reply-to and origin keep the first version's values; an adopts the first version lacks stays absent");
  eq(strip(item.versions[1].header), strip(item.header), "the version list carries the same fixed fields");
  eq(item.content, "Second words", "the content is the edit's");
  eq(item.author, "Alice", "the author comes from the origin of the first version");
  const F = H("3"), pr = "#commit:" + H("5") + "@gitmsg/review";
  const fb = commit(F, 100, { ext: "review", v: "0.1.0", type: "feedback", "pull-request": pr, "review-state": "approved", adopts: "https://forge.example/x#commit:" + H("4") + "@gitmsg/review" }, "Looks good");
  const fbEdit = commit(H("4"), 110, { ext: "review", v: "0.1.0", type: "feedback", edits: "#commit:" + F + "@gitmsg/review", "pull-request": "#commit:" + H("6") + "@gitmsg/review", adopts: "https://forge.example/y#commit:" + H("7") + "@gitmsg/review", "review-state": "changes-requested" }, "Needs work");
  const fbItem = GS.resolveItems([fbEdit, fb])[0];
  eq(strip(fbItem.header), strip({ type: "feedback", "pull-request": pr, "review-state": "changes-requested", adopts: fb.gitmsg.adopts }), "pull-request and adopts keep the first version's values, the verdict is the edit's");
}

console.log("=== the current version is the latest by author time, then hash ===");
{
  const O = H("5"), edits = "#commit:" + O + "@gitmsg/social";
  const canon = commit(O, 100, { ext: "social", v: "0.1.0", type: "post" }, "First");
  const later = commit(H("6"), 120, { ext: "social", v: "0.1.0", type: "post", edits }, "Later time");
  const earlier = commit(H("7"), 110, { ext: "social", v: "0.1.0", type: "post", edits }, "Earlier time");
  const item = GS.resolveItems([earlier, later, canon])[0];
  eq(item.content, "Later time", "an edit with an earlier time that comes later on the branch is not the current version");
  eq(item.versions.map((v) => v.content), ["First", "Earlier time", "Later time"], "the versions run from the original by the order of the rule");
}

console.log("=== an orphan edit is no item ===");
{
  const P = H("8");
  const post = commit(P, 100, { ext: "social", v: "0.1.0", type: "post" }, "Standing post");
  const orphan = commit(H("9"), 110, { ext: "social", v: "0.1.0", type: "post", edits: "#commit:" + H("a") + "@gitmsg/social" }, "Orphan edit");
  eq(GS.resolveItems([orphan, post]).map((it) => it.content), ["Standing post"], "the list has the post and not the orphan edit");
}

console.log("=== the content has no fallback ===");
{
  const I = H("f");
  const canon = commit(I, 100, { ext: "pm", v: "0.1.0", type: "issue", state: "open" }, "Crash on start\n\nbody");
  const empty = commit(H("0"), 110, { ext: "pm", v: "0.1.0", edits: "#commit:" + I + "@gitmsg/pm", state: "closed" }, "");
  const item = GS.resolveItems([empty, canon])[0];
  eq([item.content, item.versions[1].content], ["", ""], "an edit with no content resolves to no content");
  eq(GS.itemSubject(item), "", "the subject is the latest version's, not the first version's");
  GS.hydrateItem({}, item).then(() => {
    eq([item.content, item.versions[0].content, item.versions[1].content], ["", "Crash on start\n\nbody", ""], "hydration keeps each version on its own content");
    console.log(`\n${pass} passed, ${fail} failed`);
    process.exit(fail ? 1 : 0);
  });
}
