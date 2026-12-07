// unit_parse_linear.js - the message parser of the app reads a long run of spaces or key characters in a time that grows with the length, trims as Go's strings.TrimSpace does, and reads the header alone as the full parse does
const GSR = require("../assets/gs-resolve.js");
const GS = require("../assets/gs-core.js");
let pass = 0, fail = 0;
function ok(c, msg) { if (c) { pass++; } else { fail++; console.log("FAIL", msg); } }

const H = "GitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"";
const R = "GitMsg-Ref: ext=\"social\"; author=\"Ada\"; email=\"ada@example.com\"; time=\"2025-01-06T10:00:00Z\"; ref=\"#commit:aaaaaaaaaaaa\"; v=\"0.1.0\"";
const inputs = {
  "20,000 spaces in the text": "a" + " ".repeat(20000) + "b\n\n" + H,
  "80,000 spaces in the text": "a" + " ".repeat(80000) + "b\n\n" + H,
  "40,000 spaces in a quote line": "Body\n\n" + H + "\n" + R + "\n > a" + " ".repeat(40000) + "b",
  "20,000 key characters in the header line": "Body\n\n" + H + " " + "a".repeat(20000),
  "20,000 key characters in a section line": "Body\n\n" + H + "\n" + R + " " + "a".repeat(20000),
};
for (const [name, message] of Object.entries(inputs)) {
  const start = process.hrtime.bigint();
  GSR.parseMessage(message);
  GSR.extractCleanContent(message);
  GS.parseGitmsg(message);
  GS.parseRefs(message);
  GS.cleanContent(message);
  const ms = Number(process.hrtime.bigint() - start) / 1e6;
  ok(ms < 50, name + ": the parse takes " + ms.toFixed(1) + " ms, over 50 ms");
}

// referenceTrim is the trim of Go's unicode.IsSpace as one regular expression, slow on a long inner run of spaces.
const SPACE = "[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]";
const referenceTrim = (s) => s.replace(new RegExp("^" + SPACE + "+|" + SPACE + "+$", "g"), "");
const alphabet = ["a", "\n", " ", "\t", "\v", "\f", "\u0085", " ", " ", " ", " ", " ", "​", " ", " ", " ", " ", "　", "﻿", "᠎", "\u001c"];
let seed = 7;
const next = () => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed; };
for (let i = 0; i < 3000; i++) {
  let s = "";
  for (let n = next() % 9; n > 0; n--) s += alphabet[next() % alphabet.length];
  ok(GSR.extractCleanContent(s) === referenceTrim(s), "the trim of " + JSON.stringify(s) + " is " + JSON.stringify(GSR.extractCleanContent(s)) + ", Go gives " + JSON.stringify(referenceTrim(s)));
  ok(GSR.stateLive(s) === (referenceTrim(s) !== ""), "stateLive of " + JSON.stringify(s));
}

const { loadCorpus, canonical } = require("./resolve_corpus.js");
for (const c of loadCorpus().filter((k) => k.fn === "ParseMessage")) {
  const msg = GSR.parseMessage(c.in.message);
  ok(canonical(GSR.messageHeader(c.in.message)) === canonical(msg && msg.Header), c.name + ": messageHeader is the header of parseMessage");
}

console.log(`\n${pass} passed, ${fail} failed`);
process.exit(fail ? 1 : 0);
