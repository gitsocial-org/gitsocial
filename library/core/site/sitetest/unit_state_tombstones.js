// unit_state_tombstones.js - shim-rendered units for removed state refs: a list member, a list and a fork whose ref tip has an empty message are not shown, and the counts are of live elements.
require("./shim.js");
const GS = require("../assets/gs-render.js");
const { textOf } = global.__shim;
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
function ok(c, msg, extra) { if (c) { pass++; } else { fail++; console.log("FAIL", msg, extra == null ? "" : extra); } }
function findClass(node, cls, out) { out = out || []; for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls && c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; }
function fire(node, ev) { for (const fn of (node && node._handlers && node._handlers[ev]) || []) fn({ preventDefault() {}, stopPropagation() {} }); }
const tick = (ms) => new Promise((r) => setTimeout(r, ms || 20));
const text = (node) => textOf(node).replace(/\s+/g, " ").trim();

// Nothing is served: every bucket read misses, so only the seeded objects answer.
global.fetch = async () => ({ ok: false, status: 404, headers: { get: () => null }, text: async () => "", arrayBuffer: async () => new ArrayBuffer(0) });

const enc = new TextEncoder();
const sha = (s) => (s + "0".repeat(40)).slice(0, 40);
let when = 1750000000;
// newCtx builds a read context over a manifest; reads counts each object read.
function newCtx(manifest) {
  const ctx = GS.newContext("http://seeded/");
  ctx.manifest = Promise.resolve(manifest);
  ctx.reads = 0;
  const objects = ctx.objects;
  ctx.objects = { has: (k) => objects.has(k), get: (k) => { ctx.reads++; return objects.get(k); }, set: (k, v) => objects.set(k, v), delete: (k) => objects.delete(k), seed: objects };
  return ctx;
}
// state seeds a state commit with a message, and a parent when it is a tombstone; it returns the sha.
function state(ctx, id, message, parent) {
  const body = "tree " + sha("ee") + (parent ? "\nparent " + parent : "") + "\nauthor Ada <ada@example.com> " + (when++) + " +0000\n\n" + message;
  ctx.objects.seed.set(sha(id), { type: "commit", body: enc.encode(body) });
  return sha(id);
}
// tombstone seeds an add commit with the message and an empty-message commit on top of it; it returns the tip.
function tombstone(ctx, id, message) {
  return state(ctx, id + "f", "", state(ctx, id + "e", message));
}

async function main() {
  console.log("=== lists ===");
  const L = "refs/gitmsg/social/lists/";
  const lists = newCtx({});
  const man = await lists.manifest;
  man[L + "team/_meta"] = state(lists, "a1", "{\"name\":\"Team\",\"version\":\"0.1.0\"}");
  man[L + "team/items/1"] = state(lists, "a2", "https://example.com/one#branch:main");
  man[L + "team/items/2"] = state(lists, "a3", "https://example.com/two#branch:main");
  man[L + "team/items/3"] = tombstone(lists, "a4", "https://example.com/removed#branch:main");
  man[L + "gone/_meta"] = tombstone(lists, "b1", "{\"name\":\"Gone\",\"version\":\"0.1.0\"}");
  man[L + "gone/items/1"] = state(lists, "b2", "https://example.com/orphan#branch:main");
  man[L + "bare/items/1"] = state(lists, "c1", "https://example.com/bare#branch:main");
  const summary = await GS.loadListsSummary(lists);
  eq(summary.map((l) => l.id + ":" + l.count), ["social/team:2"], "a deleted list and a list with no _meta ref are in no result, and each count is of live members");
  eq(await GS.loadListDetail(lists, "social/bare"), null, "a list with no _meta ref is no list (GSR.lists)");
  const page = text((await GS.listsView(lists))[0]);
  ok(page.indexOf("Gone") === -1 && page.indexOf("gone") === -1, "the lists page does not show a deleted list", page);
  ok(page.indexOf("Team") !== -1 && page.indexOf("2 members") !== -1, "the lists page counts the live members", page);
  const team = await GS.loadListDetail(lists, "social/team");
  eq(team.members, ["https://example.com/one#branch:main", "https://example.com/two#branch:main"], "a removed member is not a member");
  ok(text((await GS.listDetailView(lists, "social/team"))[0]).indexOf("removed") === -1, "the list page does not show a removed member");
  eq(await GS.loadListDetail(lists, "social/gone"), null, "a deleted list has no detail");
  eq(text((await GS.listDetailView(lists, "social/gone"))[0]), text((await GS.listDetailView(lists, "social/unknown"))[0]), "a deleted list reads as an unknown list");

  console.log("=== forks ===");
  const F = "refs/gitmsg/core/forks/";
  // forksCtx seeds dead tombstoned forks first in ref order, then live forks.
  const forksCtx = (dead, live) => {
    const ctx = newCtx({});
    ctx.manifest.then((m) => {
      for (let i = 0; i < dead; i++) m[F + "0" + String(i).padStart(3, "0")] = tombstone(ctx, "d" + String(i).padStart(3, "0"), "https://example.com/removed-" + i);
      for (let i = 0; i < live; i++) m[F + "1" + String(i).padStart(3, "0")] = state(ctx, "c" + String(i).padStart(3, "0"), "https://example.com/fork-" + i);
    });
    return ctx;
  };
  const forksOf = async (ctx) => (findClass((await GS.configView(ctx))[0], "config-section").find((s) => text(s).indexOf("Forks (") === 0) || null);
  const rows = (s) => findClass(s, "tree-row").map(text);

  const allDead = forksCtx(4, 0);
  await tick();
  eq(await forksOf(allDead), null, "no live fork gives no fork section");

  const behind = forksCtx(10, 3);
  await tick();
  const behindSec = await forksOf(behind);
  ok(!!behindSec, "ten removed forks before live forks do not hide the section");
  eq(text(findClass(behindSec, "config-head")[0]), "Forks (3)", "the total is exact when every fork ref is read");
  eq(rows(behindSec).length, 3, "each live fork has a row");
  ok(rows(behindSec).every((r) => r.indexOf("removed") === -1), "no removed fork has a row", rows(behindSec));
  eq(findClass(behindSec, "load-more").length, 0, "all live forks fit, so there is no Load all control");

  const exact = forksCtx(5, 10);
  await tick();
  const exactForks = await GS.loadForks(exact, 10);
  eq([exactForks.length, exactForks.complete, exact.reads], [10, true, 15], "the capped read goes on past the removed forks and reads each ref once");
  eq(text(findClass(await forksOf(exact), "config-head")[0]), "Forks (10)", "the cap of live forks with every ref read is an exact total");

  const many = forksCtx(10, 12);
  await tick();
  const capped = await GS.loadForks(many, 10);
  eq([capped.length, capped.complete, many.reads], [10, false, 20], "the capped read stops at the cap of live forks");
  const manySec = await forksOf(many);
  eq(text(findClass(manySec, "config-head")[0]), "Forks (10+)", "with refs left unread the count is a lower bound");
  eq(rows(manySec).length, 10, "the section shows the cap");
  const toggle = findClass(manySec, "load-more")[0];
  eq(toggle && text(toggle), "Load all forks", "the Load all control carries no total before the read");
  fire(toggle, "click");
  await tick(50);
  eq(text(findClass(manySec, "config-head")[0]), "Forks (12)", "Load all gives the exact live total");
  eq(rows(manySec).length, 12, "Load all shows each live fork");
  ok(rows(manySec).every((r) => r.indexOf("removed") === -1), "and no removed fork", rows(manySec));
  const all = await GS.loadForks(many);
  eq([all.length, all.complete, all.failed], [12, true, 0], "the unlimited read is the exact live list");

  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.error(e); console.log("\n" + pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
