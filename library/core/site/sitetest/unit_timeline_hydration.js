// unit_timeline_hydration.js - DOM-free units for corpus-backed body hydration:
// a timeline window fills its card bodies from the bodies corpus, an older shard
// loads on demand, a commit the corpus misses keeps its object read, and a code
// commit fills from bodies/code with no object read.
const zlib = require("zlib");
const GS = require("../assets/gs-core.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }

const BASE = "http://bucket.test/repo/";
const sha = (s) => (s.repeat(40)).slice(0, 40);

// The stubbed bucket: a key to body map, with every request path logged.
let served = {};
let log = [];
// held gives a promise for a key whose answer waits, or fails when the promise is rejected.
const held = {};
global.fetch = async (url) => {
  const key = String(url).slice(BASE.length);
  log.push(key);
  const body = served[key];
  if (body === undefined) return { status: 404, ok: false, headers: { get: () => null }, arrayBuffer: async () => new ArrayBuffer(0) };
  if (held[key]) await held[key];
  const buf = Buffer.isBuffer(body) ? body : Buffer.from(body);
  return { status: 200, ok: true, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) };
};
const countOf = (prefix) => log.filter((k) => k.startsWith(prefix)).length;

// looseObject builds one deflated loose commit object for the fallback path.
function looseObject(message, when) {
  const body = "tree " + sha("1") + "\nauthor Bob <bob@example.com> " + when + " +0000\ncommitter Bob <bob@example.com> " + when + " +0000\n\n" + message;
  const payload = Buffer.concat([Buffer.from("commit " + Buffer.byteLength(body) + "\0"), Buffer.from(body)]);
  return zlib.deflateSync(payload);
}

const HEADER = 'GitMsg: ext="social" v="0.1.0" type="post"';
const msg = (text) => text + "\n\n" + HEADER;
const meta = (s, subject, ts) => ({ sha: s, author: "Bob", email: "bob@example.com", ts, header: HEADER, subject });
const bodyEntry = (s, text, ts) => ({ sha: s, author: "Bob", ts, message: msg(text) });
const doc = (tip, items) => JSON.stringify({ version: 4, tip, items });

async function main() {
  console.log("=== a window's bodies come from the corpus, with the object read as the fallback ===");
  const C = sha("c"), A = sha("a"), B = sha("b");
  served = {
    ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/social": B }),
    ".gitsocial/site/items/social/manifest.json": JSON.stringify({ version: 4, tip: B, complete: true, shards: [{ key: "shard-old.json" }, { key: "shard-new.json" }] }),
    ".gitsocial/site/items/social/shard-old.json": doc(B, [meta(C, "C subject", 100)]),
    ".gitsocial/site/items/social/shard-new.json": doc(B, [meta(A, "A subject", 200)]),
    ".gitsocial/site/items/social/head.json": doc(B, [meta(B, "B subject", 300)]),
    ".gitsocial/site/bodies/social/manifest.json": JSON.stringify({ version: 4, tip: B, shards: [{ key: "shard-old.json" }, { key: "shard-new.json" }] }),
    ".gitsocial/site/bodies/social/shard-old.json": doc(B, [bodyEntry(C, "C body from an older shard", 100)]),
    ".gitsocial/site/bodies/social/shard-new.json": doc(B, [bodyEntry(A, "A body from the corpus", 200)]),
    ".gitsocial/site/bodies/social/head.json": doc(B, []),
    ["objects/" + B.slice(0, 2) + "/" + B.slice(2)]: looseObject(msg("B body from its object"), 300),
  };
  log = [];
  const ctx = GS.newContext(BASE);
  const first = await GS.loadTimelineWindow(ctx, false);
  await first.hydrated;
  const byHash = new Map(first.items.map((it) => [it.commit.hash, it]));
  eq(first.items.length, 3, "the window holds the three indexed items");
  eq(byHash.get(A).content, "A body from the corpus", "an eager-set body fills its card from the corpus");
  eq(byHash.get(C).content, "C body from an older shard", "an older-shard body loads on demand");
  eq(byHash.get(B).content, "B body from its object", "a commit the corpus misses hydrates through its object");
  eq(byHash.get(A).commit.refs, [], "a corpus fill leaves the parsed refs in place");
  eq(byHash.get(A).header.type, "post", "the corpus fill keeps the parsed header");
  eq(countOf("objects/" + A.slice(0, 2)), 0, "the corpus-served commit pays no object read");
  eq(countOf("objects/" + B.slice(0, 2)), 1, "the fallback pays its one object read");
  eq(countOf(".gitsocial/packmap/"), 0, "no packmap shard is read for the window");
  eq(countOf(".gitsocial/site/bodies/social/"), 4, "the corpus costs its manifest, eager set and one older shard");

  console.log("=== the second window re-reads no corpus document ===");
  const before = countOf(".gitsocial/site/bodies/social/");
  const second = await GS.loadTimelineWindow(ctx, true);
  await second.hydrated;
  eq(countOf(".gitsocial/site/bodies/social/"), before, "the corpus state is shared across windows");

  console.log("=== search shares the documents hydration already read ===");
  const idx = await GS.loadBodyIndex(ctx, "social");
  eq(idx.items.length, 2, "the search index assembles from the shared documents");
  eq(countOf(".gitsocial/site/bodies/social/"), before, "search re-reads no bodies document hydration fetched");

  console.log("=== a bucket without a bodies corpus keeps the object path whole ===");
  const Z = sha("d");
  served = {
    ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/social": Z }),
    ".gitsocial/site/items/social/manifest.json": JSON.stringify({ version: 4, tip: Z, complete: true, shards: [] }),
    ".gitsocial/site/items/social/head.json": doc(Z, [meta(A, "A subject", 200), meta(Z, "Z subject", 400)]),
    ["objects/" + A.slice(0, 2) + "/" + A.slice(2)]: looseObject(msg("A body from its object"), 200),
  };
  log = [];
  const ctx2 = GS.newContext(BASE);
  const r2 = await GS.loadTimelineWindow(ctx2, false);
  await r2.hydrated;
  const by2 = new Map(r2.items.map((it) => [it.commit.hash, it]));
  eq(by2.get(A).content, "A body from its object", "without a corpus every body hydrates through its object");
  eq(countOf(".gitsocial/site/bodies/social/manifest.json"), 1, "the absent corpus costs one manifest probe");
  eq(by2.get(Z).content, "", "a body with no source stays empty");
  eq(GS.itemSubject(by2.get(Z)), "Z subject", "and its card falls back to the index subject");

  console.log("=== a manifest with null in place of an empty shard list still seeds the index ===");
  served[".gitsocial/site/items/social/manifest.json"] = JSON.stringify({ version: 5, tip: Z, complete: true, shards: null });
  log = [];
  const ctx3 = GS.newContext(BASE);
  const idx3 = await GS.loadItemsIndex(ctx3, "social");
  ok(!!idx3 && idx3.items.length === 2 && idx3.allResident, "the head alone is the index");
  const r3 = await GS.loadTimelineWindow(ctx3, false);
  eq(r3.items.length, 2, "the window comes from the index");
  eq(countOf("objects/" + Z.slice(0, 2) + "/"), 0, "no walk from the tip reads the tip's object");

  console.log("=== a code commit fills from bodies/code and never reads its object ===");
  const K = sha("e"), L = sha("f");
  const codeMeta = (s, subject, ts) => ({ sha: s, author: "Bob", email: "bob@example.com", ts, header: "", subject, branch: "main", parents: [] });
  const codeIndex = {
    ".gitsocial/site/items/code/manifest.json": JSON.stringify({ version: 5, tip: K, complete: true, shards: [] }),
    ".gitsocial/site/items/code/head.json": JSON.stringify({ version: 5, tip: K, items: [codeMeta(L, "L subject", 500), codeMeta(K, "K subject", 600)] }),
    ["objects/" + K.slice(0, 2) + "/" + K.slice(2)]: looseObject("K subject\n\nK body from its object", 600),
    ["objects/" + L.slice(0, 2) + "/" + L.slice(2)]: looseObject("L subject\n\nL body from its object", 500),
  };
  served = Object.assign({
    ".gitsocial/site/bodies/code/manifest.json": JSON.stringify({ version: 4, tip: K, shards: [] }),
    ".gitsocial/site/bodies/code/head.json": doc(K, [{ sha: K, author: "Bob", ts: 600, message: "K subject\n\nK body from the corpus" }]),
  }, codeIndex);
  log = [];
  const r4 = await GS.loadTimelineWindow(GS.newContext(BASE), false);
  await r4.hydrated;
  const by4 = new Map(r4.items.map((it) => [it.commit.hash, it]));
  ok(by4.get(K).content.indexOf("K body from the corpus") !== -1, "a code commit fills its body from bodies/code", by4.get(K).content);
  eq(by4.get(L).content, "L subject", "a code commit the corpus misses stays on its subject");
  const codeObjects = () => countOf("objects/" + K.slice(0, 2) + "/") + countOf("objects/" + L.slice(0, 2) + "/");
  eq(codeObjects(), 0, "no code commit reads its object");
  eq(countOf(".gitsocial/site/bodies/code/"), 2, "the code corpus costs its manifest and head");

  console.log("=== a bucket with no code corpus leaves each commit on its subject ===");
  served = Object.assign({}, codeIndex);
  log = [];
  const r5 = await GS.loadTimelineWindow(GS.newContext(BASE), false);
  await r5.hydrated;
  const by5 = new Map(r5.items.map((it) => [it.commit.hash, it]));
  eq([by5.get(K).content, by5.get(L).content], ["K subject", "L subject"], "each code commit keeps its subject");
  eq(codeObjects(), 0, "no object is read for a code commit");
  eq(countOf(".gitsocial/site/bodies/code/manifest.json"), 1, "the absent corpus costs one manifest probe");

  console.log("=== the entries of one time are in the order of the cache: the hash of the row descending ===");
  const S1 = sha("1"), S3 = sha("3"), I4 = sha("4"), E2 = sha("2");
  const PM_ISSUE = 'GitMsg: ext="pm" v="0.1.0" type="issue" state="open"';
  const PM_CLOSE = 'GitMsg: ext="pm" v="0.1.0" state="closed" edits="#commit:' + I4.slice(0, 12) + '@gitmsg/pm"';
  const lane = (ext, tip, items) => ({
    [".gitsocial/site/items/" + ext + "/manifest.json"]: JSON.stringify({ version: 5, tip, complete: true, shards: [] }),
    [".gitsocial/site/items/" + ext + "/head.json"]: doc(tip, items),
  });
  served = Object.assign({ ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/social": S3, "refs/heads/gitmsg/pm": E2 }) },
    lane("social", S3, [meta(S1, "S1 post", 700), meta(S3, "S3 post", 700)]),
    lane("pm", E2, [{ sha: I4, author: "Bob", email: "bob@example.com", ts: 600, header: PM_ISSUE, subject: "I4 issue" }, { sha: E2, author: "Bob", email: "bob@example.com", ts: 700, header: PM_CLOSE, subject: "I4 issue" }]));
  const tiedWindow = await GS.loadTimelineWindow(GS.newContext(BASE), false);
  const rows = (items) => items.map((it) => it.commit.hash.slice(0, 1) + (it._action ? ":" + it._action : ""));
  eq(rows(tiedWindow.items), ["3", "2:closed", "1", "4"], "the timeline window orders the entries of one time by the hash of the row, an action entry by the hash of its edit");
  eq(rows(await GS.loadTimelineItems(GS.newContext(BASE))), ["3", "2:closed", "1", "4"], "the full timeline gives the same order");

  console.log("=== after the full index, the timeline window equals that of a timeline with the full index from the start ===");
  // Each lane has 60 items in its eager shards and the first version of one edited item in an older shard.
  const hex = (n) => n.toString(16).padStart(6, "0").padEnd(40, "f");
  const ISSUE = 'GitMsg: ext="pm" v="0.1.0" type="issue" state="open"';
  const PULL = 'GitMsg: ext="review" v="0.1.0" type="pull-request" state="open"';
  const entry = (s, header, subject, ts) => ({ sha: s, author: "Bob", email: "bob@example.com", ts, header, subject });
  const sharded = (ext, tip, older, newer, head) => ({
    [".gitsocial/site/items/" + ext + "/manifest.json"]: JSON.stringify({ version: 5, tip, complete: true, shards: [{ key: "shard-old.json" }, { key: "shard-new.json" }] }),
    [".gitsocial/site/items/" + ext + "/shard-old.json"]: doc(tip, older),
    [".gitsocial/site/items/" + ext + "/shard-new.json"]: doc(tip, newer),
    [".gitsocial/site/items/" + ext + "/head.json"]: doc(tip, head),
  });
  const OLD_ISSUE = hex(0x1001), CLOSE = hex(0x1002), OLD_PULL = hex(0x2001), REQUEST = hex(0x2002);
  const filler = (base, header, ts) => Array.from({ length: 60 }, (_, i) => entry(hex(base + i), header, "row " + i, ts + i));
  served = Object.assign({ ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/pm": CLOSE, "refs/heads/gitmsg/review": REQUEST }) },
    sharded("pm", CLOSE, [entry(OLD_ISSUE, ISSUE, "Old issue", 10)], filler(0x3000, ISSUE, 1000),
      [entry(CLOSE, 'GitMsg: ext="pm" v="0.1.0" state="closed" edits="#commit:' + OLD_ISSUE.slice(0, 12) + '@gitmsg/pm"', "Old issue", 5000)]),
    sharded("review", REQUEST, [entry(OLD_PULL, PULL, "Old pull request", 20)], filler(0x4000, PULL, 2000),
      [entry(REQUEST, 'GitMsg: ext="review" v="0.1.0" reviewers="carol@example.com" edits="#commit:' + OLD_PULL.slice(0, 12) + '@gitmsg/review"', "Old pull request", 6000)]));
  const tagged = (items) => items.map((it) => it.commit.hash.slice(2, 6) + (it._action ? ":" + it._action : ""));
  const full = GS.newContext(BASE);
  for (const ext of ["social", "pm", "review", "release"]) await GS.loadExtItemsAll(full, ext);
  const want = tagged((await GS.loadTimelineWindow(full, false)).items);
  ok(want.includes("1002:closed") && want.includes("2002:review-requested"), "the reference window has the two actions", want.slice(0, 3).join(","));
  log = [];
  const partial = GS.newContext(BASE);
  const firstPaint = tagged((await GS.loadTimelineWindow(partial, false)).items);
  ok(JSON.stringify(firstPaint) !== JSON.stringify(want), "the first window, from the newest shards, differs from the reference", firstPaint.slice(0, 3).join(","));
  let completed = null;
  try { completed = await GS.completeTimeline(partial); } catch (e) { completed = { error: e.message }; }
  eq(completed && completed.items ? tagged(completed.items) : completed, want, "the window after the full index equals the reference, with the action of an issue and of a pull request");
  try { await GS.completeTimeline(partial); } catch (e) { /* counted below */ }
  eq(countOf(".gitsocial/site/items/pm/shard-old.json"), 1, "the rest of the pm index loads one time for a context");

  eq(await GS.completeTimeline(partial), null, "a window with each index in full is not computed again");

  console.log("=== an item opens while the completion loads the older shards ===");
  const shardKey = (n) => ".gitsocial/site/items/pm/" + n + ".json";
  const manifest = JSON.parse(served[shardKey("manifest")]);
  served[shardKey("manifest")] = JSON.stringify(Object.assign(manifest, { shards: [{ key: "shard-oldest.json" }].concat(manifest.shards) }));
  served[shardKey("shard-oldest")] = doc(CLOSE, [entry(hex(0x1000), ISSUE, "Oldest issue", 5)]);
  const busy = GS.newContext(BASE);
  await GS.loadTimelineWindow(busy, false);
  await GS.loadInteractionCounts(busy);
  let release;
  held[shardKey("shard-oldest")] = new Promise((done) => { release = done; });
  let open;
  held[shardKey("shard-old")] = new Promise((done) => { open = done; });
  const completing = GS.completeTimeline(busy);
  await new Promise((done) => setTimeout(done, 20));
  const opened = GS.findItemDeep(busy, "pm", hex(0x3000)).then((r) => (r.item ? "opened" : "missing"));
  open();
  eq(await Promise.race([opened, new Promise((done) => setTimeout(done, 200, "waits"))]), "opened", "a loaded item opens before the last shard arrives");
  release();
  await completing;

  console.log("=== a completion that fails runs again on the next visit ===");
  const broken = GS.newContext(BASE);
  await GS.loadTimelineWindow(broken, false);
  held[shardKey("shard-old")] = Promise.reject(new Error("offline"));
  held[shardKey("shard-old")].catch(() => {});
  const failure = await GS.completeTimeline(broken).then(() => "none", (e) => e.message);
  delete held[shardKey("shard-old")];
  const again = await GS.completeTimeline(broken).then((r) => tagged(r.items), (e) => e.message);
  eq([failure !== "none", again], [true, want], "the next visit gives the complete window");

  console.log("=== a window of a given number of rows loads that many rows, rounded up to a whole window ===");
  const sized = await GS.loadTimelineWindow(GS.newContext(BASE), false, 73);
  eq(sized.items.length, 100, "73 rows load two windows");

  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); process.exit(1); });
