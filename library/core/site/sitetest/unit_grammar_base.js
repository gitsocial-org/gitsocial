// unit_grammar_base.js - prism.js and each grammar load from the shell directory of the page; a ?base= override changes only where the data comes from.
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
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }
const own = location.origin + location.pathname + window.GS_SHELL;

async function main() {
  eq(GS.deriveBase(location), OTHER, "the data base is the override");
  await GS.ensurePrism();
  eq(requested.filter((u) => /prism\.js$/.test(u)), [own + "prism.js"], "init loads prism.js from the shell directory of the page");
  await GS.route(GS.newContext(GS.deriveBase(location)));
  await GS.ensureGrammar("python");
  eq(requested.filter((u) => /prism-python\.js$/.test(u)), [own + "grammars/prism-python.js"], "a route loads a grammar from the shell directory of the page");
  eq(requested.some((u) => u.startsWith(OTHER + ".gitsocial/")), true, "the data reads go to the override");
  const plain = { origin: "https://site.example.test", pathname: "/repo/index.html", search: "" };
  eq([GS.ownBase(plain), GS.deriveBase(plain)], ["https://site.example.test/repo/", "https://site.example.test/repo/"], "with no override the plain shell has one base");
  const page = { origin: "https://site.example.test", pathname: "/repo/i/abc.html", search: "" };
  global.__gsBase = "https://site.example.test/repo/";
  eq([GS.ownBase(page), GS.deriveBase(page)], ["https://site.example.test/repo/", "https://site.example.test/repo/"], "with no override a generated page has one base, the one gs-upgrade.js sets");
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
