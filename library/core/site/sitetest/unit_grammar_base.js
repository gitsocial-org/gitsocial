// unit_grammar_base.js - a ?base= override moves the data only when it has the origin of the page; prism.js and each grammar load from the shell directory of the page.
require("./shim.js");
const fs = require("fs");
const path = require("path");
const PRISM = fs.readFileSync(path.join(__dirname, "../assets/prism.js"), "utf8");
const OTHER = "https://other.example.test/b/";
global.location.search = "?base=" + OTHER;
const requested = [];
// The stubbed hosts answer prism.js at any address and 404 for each other key.
global.fetch = (url) => {
  const u = String(url);
  requested.push(u);
  const body = /\/prism\.js$/.test(u) ? PRISM : null;
  return Promise.resolve({ ok: body !== null, status: body !== null ? 200 : 404, headers: { get: () => null }, text: async () => body || "", arrayBuffer: async () => new ArrayBuffer(0) });
};
require("../assets/icons.js");
const GS = require("../assets/gs-app.js");
const UP = require("../assets/gs-upgrade.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
const pageDir = location.origin + location.pathname;
const own = pageDir + window.GS_SHELL;

// bothBases gives deriveBase of gs-core.js and resolveBase of gs-upgrade.js for one query on the shell page.
function bothBases(search) {
  const loc = { origin: location.origin, pathname: location.pathname, href: pageDir + search, search };
  window.location = loc;
  return [GS.deriveBase(loc), UP.resolveBase()];
}

async function main() {
  eq(GS.deriveBase(location), pageDir, "an override of another origin gives the data base of the page");
  await GS.ensurePrism();
  eq(requested.filter((u) => /prism\.js$/.test(u)), [own + "prism.js"], "init loads prism.js from the shell directory of the page");
  await GS.route(GS.newContext(GS.deriveBase(location)));
  await GS.ensureGrammar("python");
  eq(requested.filter((u) => /prism-python\.js$/.test(u)), [own + "grammars/prism-python.js"], "a route loads a grammar from the shell directory of the page");
  eq([requested.some((u) => u.startsWith(pageDir + ".gitsocial/")), requested.some((u) => u.startsWith(OTHER))], [true, false], "the data reads go to the page and none to the other origin");
  location.search = "?base=/repo2/";
  requested.length = 0;
  await GS.route(GS.newContext(GS.deriveBase(location)));
  await GS.ensureGrammar("lua");
  eq(requested.some((u) => u.startsWith("/repo2/.gitsocial/")), true, "an override of the origin of the page moves the data reads");
  eq(requested.filter((u) => /prism-lua\.js$/.test(u)), [own + "grammars/prism-lua.js"], "with an override of the origin of the page a grammar loads from the shell directory of the page");
  location.search = "";
  const accepted = ["/repo2/", "/repo2", "../x/", "repo3/", location.origin + "/abs/"];
  for (const value of accepted) {
    const want = value.endsWith("/") ? value : value + "/";
    eq(bothBases("?base=" + encodeURIComponent(value)), [want, want], "the override " + value + " has the origin of the page");
    eq(bothBases("?repo=" + encodeURIComponent(value)), [want, want], "the repo override " + value + " has the origin of the page");
  }
  const ignored = [OTHER, "//other.example.test/b/", "\\\\other.example.test\\b\\", "/\\other.example.test/b/", "https://localhost:8001/b/", location.origin.replace("http:", "https:") + "/b/", location.origin + "@other.example.test/b/", "data:text/plain,x", "javascript:alert(1)", "http://[::1", "\\", "/\t", "/\n", "https:\\"];
  for (const value of ignored) eq(bothBases("?base=" + encodeURIComponent(value)), [pageDir, pageDir], "the override " + value + " is ignored");
  eq(bothBases(""), [pageDir, pageDir], "with no override both give the directory of the page");
  delete window.location;
  const plain = { origin: "https://site.example.test", pathname: "/repo/index.html", search: "" };
  eq([GS.ownBase(plain), GS.deriveBase(plain)], ["https://site.example.test/repo/", "https://site.example.test/repo/"], "with no override the plain shell has one base");
  const page = { origin: "https://site.example.test", pathname: "/repo/i/abc.html", search: "" };
  global.__gsBase = "https://site.example.test/repo/";
  eq([GS.ownBase(page), GS.deriveBase(page)], ["https://site.example.test/repo/", "https://site.example.test/repo/"], "with no override a generated page has one base, the one gs-upgrade.js sets");
  eq(GS.deriveBase({ ...page, search: "?base=" + OTHER }), "https://site.example.test/repo/", "an override of another origin on a generated page gives its own base");
  global.__gsBase = OTHER;
  eq(GS.ownBase(page), "https://site.example.test/repo/i/", "a page base of another origin is not the own base");
  global.__gsBase = "/repo2/";
  eq(GS.ownBase(page), "/repo2/", "a relative page base has the origin of the page");
  global.__gsBase = "//other.example.test/b/";
  eq(GS.ownBase(page), "https://site.example.test/repo/i/", "a page base with only a host is not the own base");
  delete global.__gsBase;
  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((e) => { console.log("FAIL", e && e.stack); console.log(pass + " passed, " + (fail + 1) + " failed"); process.exit(1); });
