// unit_issues_view.js - the List and Board buttons of the issues: the Issues link of the sidebar and of an issue open the chosen view, a sent link opens as sent, and a storage that refuses opens the list.
require("./shim.js");
const BASE = "http://bucket.test/repo/";
const TIP = "a".repeat(40);
const served = { "HEAD": "ref: refs/heads/main\n", "refs/heads/main": TIP + "\n", ".gitsocial/refs.json": JSON.stringify({ "refs/heads/main": TIP }) };
// The stubbed bucket answers each key from served, else 404.
global.fetch = (url) => {
  const body = String(url).startsWith(BASE) ? served[String(url).slice(BASE.length)] : undefined;
  const buf = Buffer.from(body === undefined ? "" : body);
  return Promise.resolve({ status: body === undefined ? 404 : 200, ok: body !== undefined, headers: { get: () => null }, arrayBuffer: async () => buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) });
};
const { mkEl, viewNode, textOf, setHash } = global.__shim;
// The sidebar: the shim's document queries read its head, so the nav rows answer the query of the app.
const navLink = (key) => { const a = mkEl("a"); a.setAttribute("href", "#/" + key); a.setAttribute("data-nav", key); return a; };
const nav = [navLink("timeline"), navLink("issues"), navLink("prs"), navLink("milestones")];
const docQuery = document.querySelectorAll;
document.querySelectorAll = (sel) => (sel === "#nav a[data-nav]" ? nav.slice() : docQuery(sel));
const issuesHref = () => nav[1].getAttribute("href");
// The app starts after a reload with the choice of Board in the storage.
localStorage.setItem("issues-view", "board");
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const findClass = (node, cls, out = []) => { for (const c of (node && node._children) || []) { if (c && c.nodeType === 1) { if (c._cls.has(cls)) out.push(c); findClass(c, cls, out); } } return out; };
const fire = (node, ev) => { for (const fn of (node && node._handlers[ev]) || []) fn({ preventDefault() {}, stopPropagation() {}, target: node }); };
// call runs a function of the app and gives its error as text, so a missing function fails its case and not the suite.
const call = (name, ...args) => { try { return GS[name](...args); } catch (e) { return "error: " + e.message; } };
const backHref = () => { const a = call("listLink", "issues"); return a && a.getAttribute ? textOf(a) + "@" + a.getAttribute("href") : String(a); };
const switchState = () => findClass(viewNode, "view-toggle").map((b) => textOf(b) + "=" + b.getAttribute("aria-pressed")).join(",");
const h1 = () => { const row = findClass(viewNode, "heading-row")[0]; const head = row && row._children.find((c) => c && c.tagName === "H1"); return head ? textOf(head) : "none"; };

async function main() {
  ok("after a reload with a choice of Board, the Issues link of the sidebar opens the board", issuesHref() === "#/board", issuesHref());
  ok("after a reload with a choice of Board, the link of an issue opens the board", backHref() === "← Issues@#/board", backHref());

  localStorage.removeItem("issues-view");
  call("applyIssuesView");
  ok("with no choice, the Issues link of the sidebar opens the list", issuesHref() === "#/issues", issuesHref());
  ok("with no choice, the link of an issue opens the list", backHref() === "← Issues@#/issues", backHref());

  const ctx = GS.newContext(BASE);
  setHash("#/issues");
  await GS.route(ctx);
  ok("the list has the heading Issues and the List button pressed", h1() === "Issues" && switchState() === "List=true,Board=false", h1() + " " + switchState());
  ok("the list keeps its state filters", findClass(viewNode, "filter-chip").map(textOf).join(",") === "All 0,☐Open 0,☑Closed 0", findClass(viewNode, "filter-chip").map(textOf).join(","));
  const board = findClass(viewNode, "view-toggle").find((b) => textOf(b) === "Board");
  fire(board, "click");
  await GS.route(ctx);
  await new Promise((done) => setTimeout(done, 5));
  const focused = global.__lastFocused;
  ok("a click on Board keeps the focus on the Board button of the new view", !!focused && textOf(focused) === "Board" && findClass(viewNode, "view-toggle").includes(focused), focused ? textOf(focused) : "none");
  ok("a click on Board keeps the choice and opens the board", localStorage.getItem("issues-view") === "board" && location.hash === "#/board", localStorage.getItem("issues-view") + " " + location.hash);
  ok("after a click on Board, the Issues link of the sidebar and of an issue open the board", issuesHref() === "#/board" && backHref() === "← Issues@#/board", issuesHref() + " " + backHref());

  setHash("#/issues");
  await GS.route(ctx);
  ok("a sent link to the list opens the list with a choice of Board", findClass(viewNode, "board-view").length === 0 && switchState() === "List=true,Board=false", switchState());
  ok("a sent link changes no choice", localStorage.getItem("issues-view") === "board", localStorage.getItem("issues-view"));
  ok("the list marks Issues in the sidebar", nav[1]._cls.has("active"));

  localStorage.setItem("issues-view", "list");
  setHash("#/board");
  await GS.route(ctx);
  ok("a sent link to the board opens the board with a choice of List", findClass(viewNode, "board-view").length === 1 && switchState() === "List=false,Board=true", switchState());
  ok("a sent link to the board changes no choice", localStorage.getItem("issues-view") === "list", localStorage.getItem("issues-view"));
  ok("the board has the tab title of the list", call("routeTitle", GS.parseRoute("#/board"), "Demo") === "Issues · Demo", call("routeTitle", GS.parseRoute("#/board"), "Demo"));
  ok("the board has the heading Issues", h1() === "Issues", h1());
  ok("the board keeps its group-by chips", findClass(viewNode, "filter-chip").map(textOf).join(",") === global.GSR.swimlaneFields().map((f) => GS.SWIMLANE_LABELS[f]).join(","), findClass(viewNode, "filter-chip").map(textOf).join(","));
  ok("the board marks Issues in the sidebar", nav[1]._cls.has("active") && nav.filter((a) => a._cls.has("active")).length === 1, nav.filter((a) => a._cls.has("active")).map((a) => a.getAttribute("data-nav")).join(","));
  const list = findClass(viewNode, "view-toggle").find((b) => textOf(b) === "List");
  fire(list, "click");
  ok("a click on List keeps the choice and opens the list", localStorage.getItem("issues-view") === "list" && location.hash === "#/issues" && issuesHref() === "#/issues", localStorage.getItem("issues-view") + " " + location.hash + " " + issuesHref());

  const store = global.localStorage;
  global.localStorage = { getItem() { throw new Error("refused"); }, setItem() { throw new Error("refused"); }, removeItem() { throw new Error("refused"); } };
  const applied = call("applyIssuesView");
  ok("a storage that refuses gives no error and the Issues link opens the list", !String(applied).startsWith("error") && issuesHref() === "#/issues" && backHref() === "← Issues@#/issues", String(applied) + " " + issuesHref() + " " + backHref());
  setHash("#/issues");
  await GS.route(ctx);
  let thrown = "";
  try { fire(findClass(viewNode, "view-toggle").find((b) => textOf(b) === "Board"), "click"); } catch (e) { thrown = e.message; }
  ok("a click on Board with a storage that refuses gives no error and opens the board", !thrown && location.hash === "#/board" && switchState() === "List=true,Board=false", thrown + " " + location.hash);
  global.localStorage = store;

  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.log("FAIL", e && e.stack); console.log(pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
