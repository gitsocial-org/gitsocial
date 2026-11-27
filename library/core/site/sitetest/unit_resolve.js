// unit_resolve.js - each case of the corpus of core/resolve through gs-resolve.js gives the result that the Go function stored
const GSR = require("../assets/gs-resolve.js");
const { runCorpus } = require("./resolve_corpus.js");
let pass = 0, fail = 0;
const { cases, failures } = runCorpus(GSR);
for (const f of failures) { fail++; console.log("FAIL", f); }
pass = cases - failures.length;
if (cases === 0) { fail++; console.log("FAIL no corpus cases"); }
console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail ? 1 : 0);
