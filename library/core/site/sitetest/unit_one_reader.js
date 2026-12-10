// unit_one_reader.js - the source gate that holds each script asset of the app to the one reader of a message value, GSR of gs-resolve.js
const fs = require("fs");
const path = require("path");
let pass = 0, fail = 0;

// RULES are the hand readers that the app source must not hold, each with the GSR function that reads the value.
const RULES = [
  { name: "a regexp that captures the hash of a reference or the name of a branch", use: "GSR.refKey, GSR.refTarget or GSR.branchTarget", test: (line) => ["commit:(", "]([0-9a-f]", "branch:("].some((s) => line.includes(s)) },
  { name: "Date.parse of a time", use: "GSR.parseTime", test: (line) => line.includes("Date.parse(") },
  { name: "a section matched by its text", use: "GSR.refSection", test: (line) => /\.ref [!=]==|[!=]==\s*[\w.]+\.ref\b/.test(line) },
  { name: "a header type read by hand", use: "GSR.itemType", test: (line) => /\bh\.type\b|header\?\.type\b|header\[["']type["']\]|\{\s*type\s*\}\s*=\s*[\w.?]+\.header\b/.test(line) || [...line.matchAll(/header\.type/g)].some((m) => !line.slice(0, m.index).includes("GSR.itemType(")) },
  { name: "a reference type cut by hand", use: "GSR.refKey, GSR.refTarget or GSR.branchTarget", test: (line) => /\.(indexOf|lastIndexOf|split|startsWith|endsWith|includes)\(\s*["']#(commit|branch):["']|["']#(commit|branch):["']\.length/.test(line) },
  { name: "the second spelling or the prefix of the canceled state", use: "GSR.isCanceled", test: (line) => /["']cancelled["']|startsWith\(\s*["']cancel["']\s*\)/.test(line) },
];

// handReaders lists each line of a source that a rule refuses, a line that is only a comment skipped.
function handReaders(source) {
  const out = [];
  source.split("\n").forEach((line, i) => {
    if (line.trim().startsWith("//")) return;
    for (const rule of RULES) if (rule.test(line)) out.push((i + 1) + ": " + rule.name + ", read it with " + rule.use);
  });
  return out;
}

// SKIPPED are the script assets that the gate does not read, each with the reason; a skip of a file with no hand reader fails.
const SKIPPED = { "gs-resolve.js": "the owner of each read rule" };

// ALLOWED are the hand readers that stay, each a file and a text of its line with the reason.
const ALLOWED = [
  { file: "gs-upgrade.js", text: "var m = /^commit:([0-9a-f]{7,40})@gitmsg", why: "the page entry maps an item route to its page before gs-resolve.js loads" },
];

const assets = path.join(__dirname, "..", "assets");
// walk returns the path of each file below a directory, relative to the assets.
const walk = (dir) => fs.readdirSync(path.join(assets, dir), { withFileTypes: true }).flatMap((e) => e.isDirectory() ? walk(path.join(dir, e.name)) : [path.join(dir, e.name)]);
const scripts = walk("").filter((file) => /\.(js|mjs|html)$/.test(file));
const files = scripts.filter((file) => !SKIPPED[file]);
const used = new Set();
for (const file of files) {
  const lines = fs.readFileSync(path.join(assets, file), "utf8").split("\n");
  const found = handReaders(lines.join("\n")).filter((hit) => {
    const allow = ALLOWED.find((a) => a.file === file && lines[parseInt(hit, 10) - 1].includes(a.text));
    if (allow) used.add(allow);
    return !allow;
  });
  if (found.length) { fail++; console.log("FAIL", file, "holds a hand reader:\n  " + found.join("\n  ")); } else pass++;
}
const unused = ALLOWED.filter((a) => !used.has(a)).concat(Object.keys(SKIPPED).filter((file) => !scripts.includes(file) || handReaders(fs.readFileSync(path.join(assets, file), "utf8")).length === 0));
if (unused.length) { fail++; console.log("FAIL an entry of ALLOWED or SKIPPED is not needed, remove it:", JSON.stringify(unused)); } else pass++;
if (!["gs-core.js", "gs-render.js", "gs-app.js", "gs-upgrade.js", "index.html"].every((file) => files.includes(file))) { fail++; console.log("FAIL the gate does not read each script asset:", files.join(" ")); } else pass++;
const proof = ["const m = /commit:([0-9a-f]{7,40})/.exec(ref);", "const at = Date.parse(q.time);", "refs.find((r) => r.ref === val);", "refs.find((r) => val !== r.ref);", "const t = (it.header && it.header.type) || ext;", "if (h.type === \"feedback\") return;", "const t = item.header?.type;", "const t = item.header[\"type\"];", "const { type } = item.header;", "const at = ref.indexOf(\"#commit:\");", "const name = field.split(\"#branch:\")[1];", "const rest = s.slice(cut + \"#commit:\".length);", "if (state === \"cancelled\") return;", "if (String(h.state).startsWith(\"cancel\")) return;"];
const owned = ["    return GSR.itemType(ext, item.header && item.header.type);", "const section = GSR.refSection(val, refs, \"\");", "const key = GSR.refKey(ref, \"\");", "if (GSR.isCanceled(h.state)) return;", "const href = \"#commit:\" + hash;"];
const caught = proof.filter((line) => handReaders(line).length === 1);
if (caught.length === proof.length && owned.every((line) => handReaders(line).length === 0)) pass++;
else { fail++; console.log("FAIL the rules refuse", caught.length, "of", proof.length, "hand readers, or refuse a read through GSR"); }

console.log(pass + " passed, " + fail + " failed");
process.exit(fail ? 1 : 0);
