// unit_marks.js - the load of verified.json: the first route does not wait for it, a file after the start of a route renders that route one more time with its hash and its entry, a file before the first route starts no second render, an absent, forbidden or unreadable file gives no mark, no notice and no throw, and only a record forge_signed with no email gives the gray check of a commit.
require("./shim.js");
const BASE = "http://bucket.test/repo/";
const ANN = "ann@example.test";
const TODAY = new Date().toISOString().slice(0, 10);
const hex = (s) => (s + "0".repeat(40)).slice(0, 40);
const entry = (id, subject) => ({ sha: hex(id), author: "Ann", email: ANN, ts: 1750000000, header: 'GitMsg: ext="pm" v="0.1.0" type="issue" state="open"', subject, text: subject });
const index = { version: 5, tip: hex("e"), items: [entry("a1", "First issue"), entry("a2", "Second issue")] };
const record = (ids) => JSON.stringify({ v: 1, checks: [{ by: "pusher@example.test", on: TODAY, source: "forge_gpg", host: "github.com", email: ANN }], commits: Object.fromEntries(ids.map((id) => [hex(id), 0])) });
let served = {};
let held = {};
let late = {};
let answeredAt = 0;
const asked = [];
// hold makes a key wait until its release; the release answers with the body of served at that time.
const hold = (key) => { let release; const gate = new Promise((r) => { release = r; }); held[key] = gate; return release; };
const answer = (body, status) => { const buf = Buffer.from(body === undefined ? "" : body); return { status: status || (body === undefined ? 404 : 200), ok: body !== undefined && !status, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) }; };
global.fetch = async (url) => {
  const key = String(url).startsWith(BASE) ? String(url).slice(BASE.length) : "";
  asked.push(key);
  if (held[key]) await held[key];
  if (late[key]) { await new Promise((r) => setTimeout(r, late[key])); answeredAt = Date.now(); }
  const body = served[key];
  return typeof body === "number" ? answer("", body) : answer(body);
};
const bucket = (cfg) => ({
  "HEAD": "ref: refs/heads/main\n", ".gitsocial/refs.json": JSON.stringify({ "refs/heads/gitmsg/pm": hex("e") }),
  ".gitsocial/site/site-config.json": JSON.stringify(cfg),
  ".gitsocial/site/items/pm/manifest.json": JSON.stringify({ version: 5, tip: hex("e"), complete: true, shards: [] }),
  ".gitsocial/site/items/pm/head.json": JSON.stringify(index),
});
const { viewNode, textOf } = global.__shim;
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const tick = (ms) => new Promise((r) => setTimeout(r, ms || 20));
const findClass = (node, cls, out = []) => { for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; };
const marks = () => findClass(viewNode, "mark").map(textOf);
const markLinks = () => findClass(viewNode, "mark").map((m) => [m.tagName, textOf(m), m.getAttribute("href"), m.getAttribute("title"), m.getAttribute("aria-label")]);
const statement = "<" + ANN + ">: pusher@example.test checked the signature on " + TODAY + ", with the key that github.com gave for this address.";
const shown = () => findClass(viewNode, "card").length;
// until waits for a condition of the view, at most two seconds.
const until = async (cond) => { for (let i = 0; i < 100 && !cond(); i++) await tick(20); return cond(); };
const appPath = require.resolve("../assets/gs-app.js");
// boot starts the app as a page does, with the hash and the page entry of the route.
const boot = () => { delete require.cache[appPath]; require("../assets/icons.js"); return require(appPath); };
global.location.origin = "http://bucket.test";
global.location.pathname = "/repo/";

async function main() {
  served = Object.assign(bucket({ verified: "aaaaaaaaaaaa" }), { ".gitsocial/site/verified.json": record(["a1"]) });
  late = { ".gitsocial/site/verified.json": 400 };
  global.location.hash = "#/issues";
  global.window.__gsPageEntry = { ownPage: true };
  global.document.title = "The served page";
  let GS = boot();
  let paintedAt = 0, firstMarks = null;
  for (let i = 0; i < 400 && !paintedAt; i++) { if (shown() === 2) { paintedAt = Date.now(); firstMarks = marks().length; } else await tick(5); }
  global.location.hash = "";
  await until(() => answeredAt > 0);
  ok("the first route paints before the answer of verified.json, which comes 400 ms after its request", paintedAt > 0 && answeredAt > 0 && paintedAt < answeredAt, "painted " + paintedAt + " answered " + answeredAt);
  ok("the first route shows no mark before the file arrives", firstMarks === 0 && asked.includes(".gitsocial/site/verified.json"), String(firstMarks));
  late = {};
  ok("a file that arrives after the route started renders that route one more time with the marks", await until(() => marks().length === 1), marks().join(","));
  ok("the second render uses the hash of the route and not the address", shown() === 2 && marks().length === 1, shown() + " " + marks().join(","));
  ok("the mark of a list is the glyph alone, a link to the item page with the statement of its record as the title and the label", JSON.stringify(markLinks()) === JSON.stringify([["A", "⚿", "#commit:" + hex("a1") + "@gitmsg/pm", statement, statement]]), JSON.stringify(markLinks()));
  ok("the second render keeps the entry of the page, which keeps its served title", global.document.title === "The served page", global.document.title);
  ok("the route shows no notice for the marks", findClass(viewNode, "notice").length === 0 && findClass(viewNode, "err").length === 0);

  GS.setSiteChecks(new Map());
  served = Object.assign(bucket({ verified: "aaaaaaaaaaaa", avatarManifest: "bbbbbbbbbbbb" }), { ".gitsocial/site/verified.json": record(["a1", "a2"]), ".gitsocial/site/avatars.json": JSON.stringify({ v: 1, keys: [] }) });
  held = {};
  const avatars = hold(".gitsocial/site/avatars.json");
  asked.length = 0;
  global.location.hash = "#/issues";
  viewNode.replaceChildren();
  GS = boot();
  await until(() => asked.includes(".gitsocial/site/verified.json"));
  await tick(40);
  avatars();
  ok("a file that arrives before the first route gives the marks to the first render", await until(() => marks().length === 2), marks().join(","));
  const painted = viewNode._children[0];
  await tick(200);
  ok("a file that arrives before the first route starts no second render", viewNode._children[0] === painted);

  held = {};
  asked.length = 0;
  served = bucket({ title: "No marks" });
  await GS.applySiteCustomization(GS.newContext(BASE), "repo");
  await tick(40);
  ok("a config that names no file gives no request of verified.json", !asked.includes(".gitsocial/site/verified.json"), asked.join(","));
  for (const [name, body] of [["a 404", undefined], ["a 403", 403], ["a file that does not parse", "{"], ["another version", JSON.stringify({ v: 2, checks: [], commits: {} })]]) {
    served = Object.assign(bucket({ verified: "aaaaaaaaaaaa" }), { ".gitsocial/site/verified.json": body });
    let thrown = null, checks = null;
    try { checks = await GS.loadMarkChecks(GS.newContext(BASE)); } catch (e) { thrown = e; }
    ok(name + " gives no mark and no throw", !thrown && checks instanceof Map && checks.size === 0, String(thrown));
    try { await GS.applySiteCustomization(GS.newContext(BASE), "repo"); await tick(40); } catch (e) { thrown = e; }
    ok(name + " gives no notice and no throw at the load", !thrown && findClass(viewNode, "notice").length === 0 && findClass(viewNode, "err").length === 0, String(thrown));
  }

  const forgeRecord = { by: "pusher@example.test", on: TODAY, source: "forge_signed", host: "github.com", email: "" };
  const forgeDoc = (on) => ({ v: 1, checks: [Object.assign({}, forgeRecord, { on }), Object.assign({}, forgeRecord, { source: "forge_gpg" }), Object.assign({}, forgeRecord, { email: ANN })],
    commits: { [hex("f1")]: 0, [hex("f2")]: 1, [hex("f3")]: 2 } });
  const commitOf = (id) => ({ hash: hex(id), authorName: "Ann", authorEmail: ANN, authorTime: 1750000000 });
  GS.setSiteChecks(GS.markChecks(forgeDoc(TODAY), TODAY));
  ok("a record forge_signed with an empty email gives the gray check of its commit", JSON.stringify(GS.forgeCheck(commitOf("f1"))) === JSON.stringify(forgeRecord), JSON.stringify(GS.forgeCheck(commitOf("f1"))));
  ok("a record of another source with an empty email gives no gray check and no green one", GS.forgeCheck(commitOf("f2")) === null && GS.commitCheck(commitOf("f2")) === null);
  ok("a record forge_signed with an email gives no gray check and no green one", GS.forgeCheck(commitOf("f3")) === null && GS.commitCheck(commitOf("f3")) === null);
  ok("a commit with a gray check has no green check", GS.commitCheck(commitOf("f1")) === null);
  GS.setSiteChecks(GS.markChecks({ v: 1, checks: [Object.assign({}, forgeRecord, { host: "" })], commits: { [hex("f4")]: 0 } }, TODAY));
  ok("a record forge_signed with an empty host gives no gray check", GS.forgeCheck(commitOf("f4")) === null);
  GS.setSiteChecks(GS.markChecks(forgeDoc(TODAY), TODAY));
  const forgeItem = GS.resolveItems([Object.assign(commitOf("f1"), { content: "Crash", gitmsg: { ext: "pm", v: "0.1.0", type: "issue", state: "open" } })])[0];
  ok("GSR.marks gives no mark for an item with a record forge_signed", !!forgeItem && Object.values(forgeItem.marks).every((m) => m === null), JSON.stringify(forgeItem && forgeItem.marks));
  const old = new Date(Date.now() - 100 * 86400000).toISOString().slice(0, 10);
  GS.setSiteChecks(GS.markChecks(forgeDoc(old), TODAY));
  ok("a record forge_signed of an old day gives the gray check", GS.forgeCheck(commitOf("f1")) !== null);
  const later = new Date(Date.now() + 2 * 86400000).toISOString().slice(0, 10);
  GS.setSiteChecks(GS.markChecks(forgeDoc(later), TODAY));
  ok("a record forge_signed more than one day after the day gives no gray check", GS.forgeCheck(commitOf("f1")) === null);
  GS.setSiteChecks(new Map());
  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.log("FAIL", e && e.stack); console.log(pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
