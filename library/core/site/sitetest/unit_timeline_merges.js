// unit_timeline_merges.js - a close tries only the merges of the person of its actor in the 60 seconds before it (mergeIndex, mergeCandidates in gs-resolve.js)
const GSR = require("../assets/gs-resolve.js");
let pass = 0, fail = 0;
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }

const base = 1750000000;
const closed = { email: "ada@example.com", time: base + 7000, fields: {} };
const inWindow = (m) => GSR.personKey(m.email) === GSR.personKey(closed.email) && m.time <= closed.time && m.time >= closed.time - 60;

// check counts the candidates of the close against the merges of the person in the window.
function check(name, merges) {
  const { times, groups } = GSR.mergeIndex(merges);
  const got = GSR.mergeCandidates(closed, times, groups);
  const want = merges.filter(inWindow).length;
  ok(want > 0 && got.length === want, name + ": the candidates are the merges of the person in the window", got.length + " candidates, want " + want);
  ok(got.every((m) => inWindow(merges[m])), name + ": each candidate is in the window");
}

check("2 000 merges of one person", Array.from({ length: 2000 }, (_, i) => ({ email: "ada@example.com", time: base + i * 7, fields: {} })));
const many = Array.from({ length: 2000 }, (_, i) => ({ email: "p" + (i % 50) + "@example.com", time: base + 7000 - (i % 40) * 2, fields: {} }));
many.push({ email: "ada@example.com", time: base + 6990, fields: {} }, { email: "Ada@Example.com", time: base + 6950, fields: {} });
check("merges of 50 persons", many);

console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail ? 1 : 0);
