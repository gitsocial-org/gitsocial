// unit_resolve_pure.js - gs-resolve.js names no global with effects in its source, and loads and gives each corpus result in a context with no fetch, no DOM, no timer, no require and no clock
const fs = require("fs");
const path = require("path");
const vm = require("vm");
const { runCorpus } = require("./resolve_corpus.js");
let pass = 0, fail = 0;
function ok(c, msg) { if (c) { pass++; } else { fail++; console.log("FAIL", msg); } }

const source = fs.readFileSync(path.join(__dirname, "../assets/gs-resolve.js"), "utf8");
const code = source.replace(/^\s*\/\/.*$/gm, "");
for (const name of ["fetch", "document", "window", "localStorage", "setTimeout"]) {
  ok(!new RegExp("\\b" + name + "\\b").test(code), "the source names " + name);
}
for (const [label, re] of [["Math.random", /\bMath\s*\.\s*random\b/], ["Date.now", /\bDate\s*\.\s*now\b/], ["new Date()", /\bnew\s+Date\s*\(\s*\)/]]) {
  ok(!re.test(code), "the source calls " + label);
}

const context = vm.createContext({});
vm.runInContext("Date.now = function () { throw new Error('the clock was read'); };", context);
for (const name of ["fetch", "document", "window", "setTimeout", "require", "module", "process"]) {
  ok(vm.runInContext("typeof " + name, context) === "undefined", "the context has no " + name);
}
let loaded = true;
try {
  vm.runInContext(source, context, { filename: "gs-resolve.js" });
} catch (e) { loaded = false; console.log("FAIL load:", e.message); }
ok(loaded, "gs-resolve.js loads with no global");
const GSR = vm.runInContext("globalThis.GSR", context);
ok(GSR && typeof GSR.action === "function", "gs-resolve.js sets GSR on the global object");
if (GSR) {
  const { cases, failures } = runCorpus(GSR);
  for (const f of failures) { fail++; console.log("FAIL", f); }
  pass += cases - failures.length;
  ok(cases > 0, "the corpus has cases");
}
console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail ? 1 : 0);
