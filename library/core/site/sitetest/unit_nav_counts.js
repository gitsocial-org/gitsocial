// unit_nav_counts.js - the sidebar counts come from counts.json alone: a bucket with no pages.json shows its item and commit counts, and one with no counts.json shows only branches and tags.
require("./shim.js");
const BASE = "http://bucket.test/repo/";
const TIP = "a".repeat(40);
let served = {};
// The stubbed bucket answers each key from served, else 404.
global.fetch = (url) => {
  const body = served[String(url).slice(BASE.length)];
  const buf = Buffer.from(body === undefined ? "" : body);
  return Promise.resolve({ status: body === undefined ? 404 : 200, ok: body !== undefined, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) });
};
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const refs = { "HEAD": "ref: refs/heads/main\n", "refs/heads/main": TIP + "\n", ".gitsocial/refs.json": JSON.stringify({ "refs/heads/main": TIP }) };

async function main() {
  served = Object.assign({}, refs, { ".gitsocial/site/counts.json": JSON.stringify({ v: 1, items: { issues: 8, prs: 1 }, commits: 4 }) });
  const counts = await GS.loadNavCounts(GS.newContext(BASE));
  ok("a bucket with counts.json and no pages.json has the item and commit counts", counts.issues === 8 && counts.prs === 1 && counts.commits === 4 && counts.branches === 1, JSON.stringify(counts));
  served = Object.assign({}, refs, { ".gitsocial/site/pages.json": JSON.stringify({ version: 1, commits: { total: 9 }, items: { issues: 5 } }) });
  const none = await GS.loadNavCounts(GS.newContext(BASE));
  ok("a bucket with no counts.json has no item and no commit count", none.issues === undefined && none.commits === undefined && none.branches === 1, JSON.stringify(none));
  served = Object.assign({}, refs, { ".gitsocial/site/counts.json": JSON.stringify({ v: 2, items: { issues: 8 }, commits: 4 }) });
  const other = await GS.loadNavCounts(GS.newContext(BASE));
  ok("a counts.json at another version reads as absent", other.issues === undefined && other.commits === undefined, JSON.stringify(other));
  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.log("FAIL", e && e.stack); console.log(pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
