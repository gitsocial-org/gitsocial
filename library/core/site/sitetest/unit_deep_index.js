// unit_deep_index.js - an item, its comments and its parents in an older shard of a long index, opened with no list before them.
require("./shim.js");
const GS = require("../assets/gs-render.js");
const { textOf } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }

const BASE = "http://bucket.test/repo/";
const served = {};
let log = [];
global.fetch = async (url) => {
  const key = String(url).slice(BASE.length);
  log.push(key);
  const body = served[key];
  const buf = Buffer.from(body === undefined ? "" : body);
  return { status: body === undefined ? 404 : 200, ok: body !== undefined, headers: { get: () => null }, text: async () => String(buf), arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) };
};
const hex = (n) => n.toString(16).padStart(6, "0").padEnd(40, "f");
const ref = (n, ext) => "#commit:" + hex(n).slice(0, 12) + "@gitmsg/" + ext;
const entry = (n, header, subject, ts) => ({ sha: hex(n), author: "Bob", email: "bob@example.com", ts, header: 'GitMsg: v="0.1.0" ' + header, subject, text: subject });
// lane serves an index of one extension: an older shard, then a shard that alone is over the bound of a deep walk.
function lane(ext, older, type) {
  const tip = hex(0x900000), at = ".gitsocial/site/items/" + ext + "/";
  const newer = Array.from({ length: GS.DETAIL_WALK_CAP + 50 }, (_, i) => entry((ext === "pm" ? 0x100000 : 0x200000) + i, 'ext="' + ext + '" type="' + type + '"', "row " + i, 1000 + i));
  const doc = (items) => JSON.stringify({ version: 5, tip, items });
  served[at + "manifest.json"] = JSON.stringify({ version: 5, tip, complete: true, shards: [{ key: "shard-old.json" }, { key: "shard-new.json" }] });
  served[at + "shard-old.json"] = doc(older);
  served[at + "shard-new.json"] = doc(newer);
  served[at + "head.json"] = doc([]);
}
served[".gitsocial/refs.json"] = JSON.stringify({ "refs/heads/gitmsg/pm": hex(0x900000), "refs/heads/gitmsg/social": hex(0x900000) });
lane("pm", [entry(1, 'ext="pm" type="issue" state="open"', "Old issue", 10)], "issue");
lane("social", [
  entry(2, 'ext="social" type="comment" original="' + ref(1, "pm") + '"', "Old comment", 20),
  entry(3, 'ext="social" type="comment" original="' + ref(1, "pm") + '" reply-to="' + ref(2, "social") + '"', "Old reply", 30),
], "post");

async function main() {
  console.log("=== an item in an older shard opens with its comments and parents, with no list before it ===");
  const open = async (n, branch) => {
    const node = (await GS.itemDetail(GS.newContext(BASE), hex(n).slice(0, 12), branch))[0];
    await new Promise((done) => setTimeout(done, 100));
    return node;
  };
  const heads = (node) => findClass(node, "thread").map((t) => textOf(findClass(t, "thread-head")[0]._children[0]) + ": " + findClass(t, "comment").length);
  const issue = await open(1, "gitmsg/pm");
  eq([textOf(issue).includes("not found"), heads(issue)], [false, ["Comments (2): 2"]], "an old issue opens and shows its comments");
  const reply = await open(3, "gitmsg/social");
  eq([textOf(reply).includes("not found"), heads(reply)], [false, ["In reply to: 2"]], "an old reply shows its two parents, the issue and the comment");
  log = [];
  await GS.findRefItem(GS.newContext(BASE), hex(0x200005), "gitmsg/social");
  eq(log.filter((k) => /shard-old/.test(k)), [], "an item in the newest shards reads no older shard");
  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); process.exit(1); });
