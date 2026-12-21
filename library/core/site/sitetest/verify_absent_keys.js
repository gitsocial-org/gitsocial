// verify_absent_keys.js - a key the page can already tell is not there must not
// be asked for over and over. A miss is not free: a real bucket answers 404 with
// a full HTML error body (~27 KB on R2), so a handful of speculative probes cost
// more than the page they are part of.
//
// Three cases, each with a source of truth the page already holds, and a fourth, the avatar manifest a site config does not name:
//   - an extension branch absent from .gitsocial/refs.json. The manifest is
//     the fast path and NOT proof of absence — it is written best-effort by
//     whichever pusher last succeeded, so treating its silence as authoritative
//     would leave an extension branch reading as empty, with no error anywhere.
//     So an omitted refname is probed live, and the bound is that the probe
//     happens ONCE per context rather than once per route,
//   - a tree or blob read on a packed bucket goes through its pack map shard and
//     probes no pack index; a delta reads the head of its own pack's index,
//   - /favicon.ico at the ORIGIN root, which a generated page provokes by
//     declaring no icon — and under a bucket prefix that key is outside the site
//     altogether, so no push could ever make it resolve.
require("./shim.js");
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
const { setHash } = global.__shim;
const ORIGIN = process.env.GS_SITE_ORIGIN || "http://localhost:8000";
const TD = ORIGIN + "/thread-demo/";
const PACKED = ORIGIN + "/packed-demo/";
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

const realFetch = global.fetch;
let log = [];
global.fetch = async (url, opts) => {
  const res = await realFetch(url, opts);
  log.push({ url: String(url).replace(ORIGIN, ""), status: res.status, method: (opts && opts.method) || "GET", range: (opts && opts.headers && opts.headers.Range) || "" });
  return res;
};
const mark = () => log.length;
const since = (at) => log.slice(at);
const hits = (rows, re) => rows.filter((r) => re.test(r.url));
// probesFor counts the requests that ended at this refname's key.
const probesFor = (rows, ref) => hits(rows, new RegExp(ref.replace(/\//g, "\\/") + "$")).length;

// drain waits for the route in flight to stop fetching, rather than sleeping a
// fixed span. Every count below is read off the log, so a late fetch that lands
// after a fixed sleep lands inside the NEXT measurement instead — on a loaded
// machine that turns "refs.json read once" into a coin flip.
async function drain(quietMs, maxMs) {
  const quiet = quietMs || 400, deadline = Date.now() + (maxMs || 15000);
  let seen = -1, still = Date.now();
  while (Date.now() < deadline) {
    if (log.length !== seen) { seen = log.length; still = Date.now(); }
    else if (Date.now() - still >= quiet) return;
    await wait(50);
  }
}

async function main() {
  await drain(); // the auto-run init home route

  // ---- 1. an ext branch the manifest omits costs one probe per context ----
  const listed = JSON.parse(await GS.fetchText(TD, ".gitsocial/refs.json"));
  const absent = Object.values(GS.EXT_BRANCHES).filter((r) => !listed[r]);
  const present = Object.values(GS.EXT_BRANCHES).filter((r) => listed[r]);
  ok("the fixture has an extension branch its manifest omits", absent.length > 0, "all " + present.length + " listed");

  const ctx = GS.newContext(TD);
  setHash("#/timeline");
  let at = mark();
  await GS.route(ctx);
  await drain();
  const first = since(at);
  // The well-known extension branches are asked for on every route, so the cost
  // that matters is per refname, not per ask: one live probe establishes the
  // miss and the context remembers it.
  const overProbed = absent.filter((ref) => probesFor(first, ref) > 1);
  ok("a manifest-omitted branch is probed at most once on the route that first asks for it",
    overProbed.length === 0, overProbed.map((ref) => ref + " x" + probesFor(first, ref)).join(", "));
  ok("the route reads the refs manifest once",
    hits(first, /refs\.json/).length === 1, hits(first, /refs\.json/).length + " reads");
  // And the probe asks for one bit, so it must not pay for a body. An object
  // store answers a missing key with a full error document (R2 serves ~27 KB),
  // which on a repo missing two well-known branches was ~54 KB per session
  // against a page whose own transfer is ~18 KB. HEAD answers the same question
  // for nothing.
  const probeReqs = absent.flatMap((ref) => first.filter((r) => r.url.endsWith(ref)));
  ok("the absence probe is issued, and every one of them is a HEAD",
    probeReqs.length > 0 && probeReqs.every((r) => r.method === "HEAD"),
    JSON.stringify(probeReqs.map((r) => r.method + " " + r.url + " -> " + r.status)));
  ok("no absent branch is ever fetched for its body",
    !first.some((r) => r.status === 404 && r.method === "GET" && absent.some((ref) => r.url.endsWith(ref))),
    JSON.stringify(first.filter((r) => r.status === 404).map((r) => r.method + " " + r.url)));
  // The half that used to be paid per route: a second route on the same context
  // re-asks for the same branches and must issue nothing at all for them.
  setHash("#/releases");
  at = mark();
  await GS.route(ctx);
  await drain();
  const second = since(at);
  const reprobed = absent.filter((ref) => probesFor(second, ref) > 0);
  ok("a second route on the same context re-probes none of them",
    reprobed.length === 0, reprobed.map((ref) => ref + " x" + probesFor(second, ref)).join(", "));
  ok("the route leaves the manifest body on the context for the freshness watch",
    typeof ctx.manifestText === "string", typeof ctx.manifestText);
  at = mark();
  await GS.manifestFor(ctx);
  ok("re-reading the manifest off a warm context fetches nothing",
    hits(since(at), /refs\.json/).length === 0, since(at).map((r) => r.url).join(" | "));

  // A listed branch still resolves, so remembering misses never turned into a
  // shortcut that broke discovery.
  const tip = present.length ? await GS.refTip(GS.newContext(TD), present[0]) : null;
  ok("a listed extension branch still resolves to its tip", /^[0-9a-f]{40}$/.test(tip || ""), String(tip));

  // A bucket with no manifest at all must keep probing: nothing else lists refs.
  const bare = GS.newContext(ORIGIN + "/refdelta-demo/");
  at = mark();
  await GS.refTip(bare, "refs/heads/main");
  ok("a bucket with no manifest still probes the live ref key",
    hits(since(at), /refs\/heads\/main$/).length === 1, since(at).map((r) => r.url).join(" | "));

  // ---- 2. a tree or blob read goes through the pack map and probes no index ----
  const packedCtx = GS.newContext(PACKED);
  const head = await GS.resolveRef(PACKED, "refs/heads/main");
  await GS.getObject(packedCtx, head);
  at = mark();
  const node = await GS.resolvePath(packedCtx, head, "notes.txt");
  const blob = node && await GS.getContentObject(packedCtx, node.sha);
  const content = since(at);
  ok("the blob read really happened", !!(blob && blob.type === "blob" && blob.body.length > 0), node ? node.type : "no node");
  ok("walking a tree to a blob reads its pack map shards",
    hits(content, /\/packmap\//).length > 0, content.map((r) => r.status + " " + r.url).join(" | "));
  const idxReads = hits(content, /\/objects\/pack\/.*\.idx/);
  ok("walking a tree to a blob probes no pack index: a delta reads only the head of its own pack's index",
    new Set(idxReads.map((r) => r.url)).size <= 1 && idxReads.every((r) => /^bytes=0-\d+$/.test(r.range)),
    idxReads.map((r) => r.status + " " + r.range + " " + r.url).join(" | "));
  ok("nothing in a content read 404s", content.every((r) => r.status < 400),
    content.filter((r) => r.status >= 400).map((r) => r.status + " " + r.url).join(" | "));

  // ---- 3. every generated page declares an icon, so the browser never falls
  // back to the origin-root /favicon.ico ----
  const pages = ["index.html", "issues/index.html"];
  const itemPage = (await GS.fetchText(TD, "sitemap.xml") || "").match(/<loc>[^<]*\/(i\/[^<]+\.html)<\/loc>/);
  if (itemPage) pages.push(itemPage[1]);
  ok("found a front page, a list page and an item page to check", pages.length === 3, pages.join(", "));
  for (const key of pages) {
    const html = await GS.fetchText(TD, key);
    const icon = (html || "").match(/<link rel="icon" href="([^"]*)"/);
    ok(key + " declares an icon", !!icon, (html || "").slice(0, 60));
    ok(key + " references no favicon.ico", !/favicon\.ico/.test(html || ""));
  }

  // ---- 4. a site config with no avatarManifest costs the app no manifest request ----
  const cfgCtx = GS.newContext(TD);
  const cfg = await GS.loadSiteCustomization(cfgCtx);
  ok("the fixture's site config names no avatar manifest", !!cfg && cfg.avatarManifest === undefined, JSON.stringify(cfg));
  await GS.applySiteCustomization(cfgCtx, "fallback");
  ok("applying the customization asks for no avatar manifest, nor did the boot",
    hits(log, /avatars\.json$/).length === 0, hits(log, /avatars\.json$/).map((r) => r.url).join(" | "));
  ok("the fixture's site config names no verified.json", !!cfg && cfg.verified === undefined, JSON.stringify(cfg));
  ok("applying the customization asks for no verified.json, nor did the boot",
    hits(log, /verified\.json$/).length === 0, hits(log, /verified\.json$/).map((r) => r.url).join(" | "));

  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); process.exit(1); });
