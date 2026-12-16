// unit_place.js - the place in a list: which row is at the top, what offset restores it, the session storage, the routes that restore or delete it, and the row key of each card.
require("./shim.js");
const BASE = "http://bucket.test/repo/";
const sha = (c) => c.repeat(40);
const POSTS = [sha("a"), sha("b"), sha("c")];
const ISSUE = sha("d"), CLOSE = sha("e");
const POST = 'GitMsg: ext="social" v="0.1.0" type="post"';
const entry = (s, header, subject, ts) => ({ sha: s, author: "Bob", email: "bob@example.com", ts, header, subject });
const lane = (ext, tip, items) => ({
  [".gitsocial/site/items/" + ext + "/manifest.json"]: JSON.stringify({ version: 5, tip, complete: true, shards: [] }),
  [".gitsocial/site/items/" + ext + "/head.json"]: JSON.stringify({ version: 5, tip, items }),
});
const served = Object.assign({ ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/social": POSTS[2], "refs/heads/gitmsg/pm": CLOSE }) },
  lane("social", POSTS[2], POSTS.map((s, i) => entry(s, POST, "Post " + i, 100 + i))),
  lane("pm", CLOSE, [entry(ISSUE, 'GitMsg: ext="pm" v="0.1.0" type="issue" state="open"', "An issue", 50),
    entry(CLOSE, 'GitMsg: ext="pm" v="0.1.0" state="closed" edits="#commit:' + ISSUE.slice(0, 12) + '@gitmsg/pm"', "An issue", 200)]));
// The stubbed bucket answers each key from served, else 404.
let held = null;
global.fetch = async (url) => {
  if (held && String(url).endsWith(held.key)) await held.until;
  const body = String(url).startsWith(BASE) ? served[String(url).slice(BASE.length)] : undefined;
  const buf = Buffer.from(body === undefined ? "" : body);
  return Promise.resolve({ status: body === undefined ? 404 : 200, ok: body !== undefined, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) });
};
// The session storage of the tab, in memory.
const memory = () => ({ _m: {}, getItem(k) { return k in this._m ? this._m[k] : null; }, setItem(k, v) { this._m[k] = String(v); }, removeItem(k) { delete this._m[k]; } });
global.sessionStorage = memory();
global.history = { scrollRestoration: "auto" };
const scrolls = [];
const windowHandlers = {};
global.window.addEventListener = (type, fn) => { (windowHandlers[type] = windowHandlers[type] || []).push(fn); };
global.window.scrollTo = (x, y) => { scrolls.push(y); };
const { mkEl, viewNode, docHandlers, setHash } = global.__shim;
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
// call runs a function of the app and gives its error as text, so a missing function fails its case and not the suite.
const call = (name, ...args) => { try { return GS[name](...args); } catch (e) { return "error: " + e.message; } };
const KEY = "gs-place:" + BASE;
const stored = () => { const t = sessionStorage.getItem(KEY); return t ? JSON.parse(t) : {}; };
const rowKeys = () => viewNode.querySelectorAll("[data-row]").map((n) => n.getAttribute("data-row"));
// click sends a click on a link of the given class and address to the listener of the app.
const click = (cls, href) => { const a = mkEl("a"); if (cls) a.className = cls; a.setAttribute("href", href); for (const fn of docHandlers.click || []) fn({ target: a }); };
const go = async (hash) => { setHash(hash); await GS.route(ctx); await new Promise((done) => setTimeout(done, 20)); };
const GONE = { row: sha("9"), top: 40, rows: 50, y: 500 };
let ctx = null;

async function main() {
  const rows = [{ key: "r1", top: -80, bottom: -2 }, { key: "r2", top: -2, bottom: 120 }, { key: "r3", top: 120, bottom: 300 }];
  ok("the row at the top is the first row whose bottom is below the top of the window", JSON.stringify(call("placeOf", rows, 900, 3)) === JSON.stringify({ row: "r2", top: -2, rows: 3, y: 900 }), JSON.stringify(call("placeOf", rows, 900, 3)));
  ok("a list at the top of the page keeps no row", JSON.stringify(call("placeOf", rows, 0, 3)) === JSON.stringify({ row: "", top: 0, rows: 3, y: 0 }), JSON.stringify(call("placeOf", rows, 0, 3)));
  ok("a drawn row goes back to its distance from the top", call("placeY", { row: "r2", top: -2, rows: 3, y: 900 }, 300, 100) === 402, String(call("placeY", { row: "r2", top: -2, rows: 3, y: 900 }, 300, 100)));
  ok("a place at the top stays at the top", call("placeY", { row: "", top: 0, rows: 3, y: 0 }, null, 700) === 0, String(call("placeY", { row: "", top: 0, rows: 3, y: 0 }, null, 700)));
  ok("an item that is gone gives the stored pixels", call("placeY", GONE, null, 0) === 500, String(call("placeY", GONE, null, 0)));

  const kinds = [[null, true, "navigate"], [null, true, "reload"], [null, true, "back_forward"], [null, false, "traverse"], [null, false, "push"], [null, false, ""], [{ list: true }, false, "push"], [{ list: false }, false, "push"], [{ list: false }, false, "traverse"]];
  const got = kinds.map(([c, first, kind]) => call("restoresPlace", c, first, kind));
  ok("a reload, Back, Forward, also after a click, and the list link restore; a typed address, a first visit and another link do not", JSON.stringify(got) === JSON.stringify([false, true, true, true, false, true, true, false, true]), JSON.stringify(got));

  ctx = GS.newContext(BASE);
  sessionStorage.setItem(KEY, JSON.stringify({ timeline: GONE, issues: GONE }));
  await go("#/timeline");
  ok("a first visit that is no reload and no Back deletes the place of its list", !("timeline" in stored()) && "issues" in stored(), JSON.stringify(stored()));
  ok("each card has the hash of its own commit, an action the hash of its edit", JSON.stringify(rowKeys().slice().sort()) === JSON.stringify([...POSTS, ISSUE, CLOSE].sort()), JSON.stringify(rowKeys()));
  ok("the browser does not restore the pixels of a list", history.scrollRestoration === "manual", history.scrollRestoration);

  sessionStorage.setItem(KEY, JSON.stringify({ timeline: GONE }));
  scrolls.length = 0;
  let thrown = "";
  try { await go("#/timeline"); } catch (e) { thrown = e.message; }
  ok("Back to a list whose item is gone gives the stored pixels, and no error", !thrown && scrolls.includes(500), thrown + " " + JSON.stringify(scrolls));
  ok("Back keeps the place", "timeline" in stored(), JSON.stringify(stored()));

  await go("#/board");
  ok("the board keeps the behavior of the browser", history.scrollRestoration === "auto", history.scrollRestoration);
  click("back", "#/timeline");
  scrolls.length = 0;
  await go("#/timeline");
  ok("the list link restores the place", scrolls.includes(500) && "timeline" in stored(), JSON.stringify(scrolls) + " " + JSON.stringify(stored()));

  await go("#/board");
  click("", "#/timeline");
  scrolls.length = 0;
  await go("#/timeline");
  ok("a click on the sidebar deletes the place and does not restore it", !("timeline" in stored()) && !scrolls.includes(500), JSON.stringify(scrolls) + " " + JSON.stringify(stored()));

  const onWindow = (type) => { for (const fn of windowHandlers[type] || []) fn({}); };
  GS.wirePlace();
  onWindow("popstate");
  onWindow("wheel");
  onWindow("scroll");
  await new Promise((done) => setTimeout(done, 40));
  ok("a click on the link of the shown list, which starts no route, does not stop the keeping of the place", "timeline" in stored(), JSON.stringify(stored()));

  // The first version of the issue is in an older shard, so only the completed window has the action card.
  const pmLane = ".gitsocial/site/items/pm/";
  const pmHead = JSON.parse(served[pmLane + "head.json"]);
  served[pmLane + "manifest.json"] = JSON.stringify({ version: 5, tip: CLOSE, complete: true, shards: [{ key: "shard-old.json" }, { key: "shard-new.json" }] });
  served[pmLane + "shard-old.json"] = JSON.stringify({ version: 5, tip: CLOSE, items: pmHead.items.slice(0, 1) });
  served[pmLane + "shard-new.json"] = JSON.stringify({ version: 5, tip: CLOSE, items: Array.from({ length: 60 }, (_, i) => entry(i.toString(16).padStart(3, "0").padEnd(40, "7"), 'GitMsg: ext="pm" v="0.1.0" type="issue" state="open"', "New issue " + i, 60)) });
  served[pmLane + "head.json"] = JSON.stringify({ version: 5, tip: CLOSE, items: pmHead.items.slice(1) });
  const before = ctx;
  ctx = GS.newContext(BASE);
  setHash("#/timeline");
  await GS.route(ctx);
  const firstRows = rowKeys();
  await new Promise((done) => setTimeout(done, 60));
  ok("the route draws the window again after the full index", !firstRows.includes(CLOSE) && rowKeys().includes(CLOSE), firstRows.includes(CLOSE) + " " + rowKeys().includes(CLOSE));

  // With the edit gone, the older shard adds no row to the window.
  served[pmLane + "head.json"] = JSON.stringify({ version: 5, tip: CLOSE, items: [] });
  ctx = GS.newContext(BASE);
  let release;
  held = { key: "shard-old.json", until: new Promise((done) => { release = done; }) };
  await GS.route(ctx);
  await new Promise((done) => setTimeout(done, 60));
  const card = viewNode.querySelectorAll("[data-row]")[0];
  release();
  await new Promise((done) => setTimeout(done, 60));
  ok("a completed window with the same rows does not draw the cards again", !!card && viewNode.querySelectorAll("[data-row]")[0] === card);
  held = null;
  ctx = before;

  global.sessionStorage = { getItem() { throw new Error("refused"); }, setItem() { throw new Error("refused"); }, removeItem() { throw new Error("refused"); } };
  const read = call("readPlaces", BASE);
  const wrote = call("writePlace", BASE, "timeline", GONE);
  ok("a storage that refuses reads no place and gives no error", JSON.stringify(read) === "{}" && !String(wrote).startsWith("error"), JSON.stringify(read) + " " + wrote);
  thrown = "";
  try { await go("#/timeline"); } catch (e) { thrown = e.message; }
  ok("a storage that refuses draws the list as today", !thrown && rowKeys().length === 5, thrown + " " + rowKeys().length);
  Object.defineProperty(global, "sessionStorage", { configurable: true, get() { throw new Error("denied"); } });
  thrown = "";
  try { await go("#/timeline"); } catch (e) { thrown = e.message; }
  ok("a browser that denies the storage draws the list as today", !thrown && rowKeys().length === 5, thrown + " " + rowKeys().length);

  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.log("FAIL", e && e.stack); console.log(pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
