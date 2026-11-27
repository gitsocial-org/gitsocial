// resolve_corpus.js - the corpus of core/resolve for the unit suites: its cases, the dispatch from fn to GSR and canonical JSON
const fs = require("fs");
const path = require("path");

const CORPUS_DIR = path.join(__dirname, "../../resolve/testdata/corpus");

// loadCorpus returns each case of each corpus file, with the name of its file.
function loadCorpus() {
  return fs.readdirSync(CORPUS_DIR).filter((f) => f.endsWith(".json")).sort().flatMap((file) =>
    JSON.parse(fs.readFileSync(path.join(CORPUS_DIR, file), "utf8")).map((c) => Object.assign({ file }, c)));
}

// lowerCamel turns the Go name of a function into the name of its GSR function.
function lowerCamel(fn) { return fn.charAt(0).toLowerCase() + fn.slice(1); }

// commitOf parses a commit of the corpus with the parser of the app.
function commitOf(c) {
  return require("../assets/gs-core.js").indexCommit({ sha: c.sha, author: c.author, email: c.email, ts: c.time, message: c.message });
}

// entryOf builds the entry of a commit of the corpus as the app does.
function entryOf(c) {
  const commit = commitOf(c);
  return require("../assets/gs-core.js").resolveEntry(commit, commit.gitmsg);
}

// adapters maps the fn of a case to the call of its GSR function on the input.
function adapters(GSR) {
  return {
    Items: (i) => GSR.items(i.commits.map(entryOf), i.repo || "").map((it) => ({
      versions: it.versions.map((v) => i.commits[v].sha), fields: it.fields, actions: it.actions, edited: it.edited, retracted: it.retracted,
    })),
    EditTarget: (i) => GSR.editTarget(i.ref, i.repo || ""),
    Fields: (i) => GSR.fields(i.first, i.latest),
    DisplayAuthor: (i) => GSR.displayAuthor(entryOf(i.commit)),
    DisplayTime: (i) => GSR.displayTime(entryOf(i.commit)),
    ParseTime: (i) => GSR.parseTime(i.value),
    Adopted: (i) => {
      const commit = commitOf(i.commit);
      const ref = GSR.adopted(commit.gitmsg, commit.refs);
      return ref && { author: ref.author, email: ref.email, time: ref.time };
    },
    Editor: (i) => GSR.editor(entryOf(i.first), entryOf(i.latest)),
    DefaultType: (i) => GSR.defaultType(i.ext),
    Labels: (i) => GSR.labels(i.value),
    FixedFields: () => GSR.fixedFields,
    LaterVersion: (i) => GSR.laterVersion(i.aTime, i.aHash, i.bTime, i.bHash),
    ReviewerKey: (i) => GSR.reviewerKey(i.email),
    LatestVerdicts: (i) => Object.fromEntries(GSR.latestVerdicts(i.reviews, (r) => r)),
    Action: (i) => GSR.action(i.prev, i.cur),
    Actions: (i) => GSR.actions(i.versions),
  };
}

// canonical returns a value as JSON with the keys of each object sorted.
function canonical(v) {
  const sorted = (x) => Array.isArray(x) ? x.map(sorted) : (x && typeof x === "object")
    ? Object.fromEntries(Object.keys(x).sort().map((k) => [k, sorted(x[k])])) : x;
  return JSON.stringify(sorted(v));
}

// runCorpus runs each case through GSR and returns the message of each failure.
function runCorpus(GSR) {
  const table = adapters(GSR);
  const failures = [];
  const cases = loadCorpus();
  for (const c of cases) {
    const label = c.file + ": " + c.name;
    if (!(lowerCamel(c.fn) in GSR) || !table[c.fn]) { failures.push(label + ": no JavaScript function for " + c.fn); continue; }
    let got;
    try { got = canonical(table[c.fn](c.in)); } catch (e) { failures.push(label + ": " + e.message); continue; }
    if (got !== canonical(c.want)) failures.push(label + ": got " + got + " want " + canonical(c.want));
  }
  return { cases: cases.length, failures };
}

module.exports = { loadCorpus, lowerCamel, adapters, canonical, runCorpus };
