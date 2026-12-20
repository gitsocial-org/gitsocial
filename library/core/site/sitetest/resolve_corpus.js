// resolve_corpus.js - the corpus of core/resolve and of the message parser and the trailer rule of core/protocol for the unit suites: its cases, the dispatch from fn to GSR and canonical JSON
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

// setOf parses the commits of a case and runs GSR.items on them; the sha of the first version names each item.
function setOf(GSR, i) {
  const entries = i.commits.map(entryOf);
  const items = GSR.items(entries, i.repo || "");
  return { entries, items, names: items.map((it) => i.commits[it.versions[0]].sha), repo: i.repo || "" };
}

// adapters maps the fn of a case to the call of its GSR function on the input.
function adapters(GSR) {
  return {
    RefTarget: (i) => GSR.refTarget(i.ref, i.repo || ""),
    RefKey: (i) => GSR.refKey(i.ref, i.repo || ""),
    BranchTarget: (i) => GSR.branchTarget(i.ref, i.repo || ""),
    BranchLabel: (i) => GSR.branchLabel(i.ref, i.repo || ""),
    Threads: (i) => {
      const s = setOf(GSR, i);
      const out = {};
      GSR.threads(s.entries, s.items, s.repo).forEach((m, k) => { if (m.root >= 0) out[s.names[k]] = { root: s.names[m.root], parent: m.parent >= 0 ? s.names[m.parent] : "" }; });
      return out;
    },
    InteractionCounts: (i) => {
      const s = setOf(GSR, i);
      const out = {};
      GSR.interactionCounts(s.entries, s.items, s.repo).forEach((c, k) => { if (c.comments || c.reposts || c.quotes) out[s.names[k]] = c; });
      return out;
    },
    Timeline: (i) => {
      const s = setOf(GSR, i);
      return GSR.timeline(s.entries, s.items, s.repo).map((e) => ({ sha: i.commits[s.items[e.item].versions[e.version]].sha, action: e.action }));
    },
    OrderThread: (i) => GSR.orderThread(i.nodes).map((p) => ({ hash: i.nodes[p.node].hash, depth: p.depth })),
    ThreadMaxDepth: () => GSR.threadMaxDepth,
    Items: (i) => GSR.items(i.commits.map(entryOf), i.repo || "").map((it) => ({
      versions: it.versions.map((v) => i.commits[v].sha), fields: it.fields, actions: it.actions, edited: it.edited, retracted: it.retracted,
    })),
    Fields: (i) => GSR.fields(i.first, i.latest),
    DisplayAuthor: (i) => GSR.displayAuthor(entryOf(i.commit)),
    DisplayTime: (i) => GSR.displayTime(entryOf(i.commit)),
    Actor: (i) => GSR.actor(entryOf(i.commit)),
    ParseTime: (i) => GSR.parseTime(i.value),
    Adopted: (i) => {
      const commit = commitOf(i.commit);
      const ref = GSR.adopted(commit.gitmsg, commit.refs);
      return ref && { author: ref.author, email: ref.email, time: ref.time };
    },
    RefSection: (i) => {
      const ref = GSR.refSection(i.value, commitOf(i.commit).refs, i.repo || "");
      return ref && { author: ref.author, ref: ref.ref };
    },
    Editor: (i) => GSR.editor(entryOf(i.first), entryOf(i.latest)),
    Marks: (i) => GSR.marks(entryOf(i.first), entryOf(i.shown || i.first), (h) => (i.attested || {})[h] || ""),
    DefaultType: (i) => GSR.defaultType(i.ext),
    Labels: (i) => GSR.labels(i.value),
    FixedFields: () => GSR.fixedFields,
    LaterVersion: (i) => GSR.laterVersion(i.aTime, i.aHash, i.bTime, i.bHash),
    PersonKey: (i) => GSR.personKey(i.email),
    SamePerson: (i) => GSR.samePerson(i.a, i.b),
    HasPerson: (i) => GSR.hasPerson(i.emails, i.email),
    IsVerdict: (i) => GSR.isVerdict(i.state),
    LatestVerdicts: (i) => Object.fromEntries(GSR.latestVerdicts(i.reviews, (r) => r)),
    Action: (i) => GSR.action(i.prev, i.cur),
    Actions: (i) => GSR.actions(i.versions),
    HistoryLabels: (i) => GSR.historyLabels(i.proposal, i.firstIsOriginal),
    Hierarchy: (i) => {
      const s = setOf(GSR, i);
      const out = {};
      GSR.hierarchy(s.entries, s.items, s.repo).forEach((n, k) => { if (n.parent >= 0 || n.subIssues > 0) out[s.names[k]] = { parent: n.parent >= 0 ? s.names[n.parent] : "", subIssues: n.subIssues }; });
      return out;
    },
    Links: (i) => {
      const s = setOf(GSR, i);
      const byKey = new Map(s.names.map((n) => [n.slice(0, 12), n]));
      const named = (keys) => keys.map((k) => byKey.get(k) || k);
      const out = {};
      GSR.links(s.entries, s.items, s.repo).forEach((l, k) => { if (l.blocks.length + l.blockedBy.length + l.related.length) out[s.names[k]] = { blocks: named(l.blocks), blockedBy: named(l.blockedBy), related: named(l.related) }; });
      return out;
    },
    LinkFields: (i) => GSR.linkFields(i.fields, i.links),
    Members: (i) => {
      const s = setOf(GSR, i);
      const name = (x) => (x >= 0 ? s.names[x] : "");
      const out = {};
      GSR.members(s.entries, s.items, s.repo).forEach((m, k) => { if (m.milestone >= 0 || m.sprint >= 0 || m.total > 0) out[s.names[k]] = { milestone: name(m.milestone), sprint: name(m.sprint), total: m.total, closed: m.closed }; });
      return out;
    },
    IsCanceled: (i) => GSR.isCanceled(i.state),
    ItemState: (i) => GSR.itemState(i.state),
    IsOpen: (i) => GSR.isOpen(i.type, i.state),
    LabelValue: (i) => GSR.labelValue(i.labels, i.scope),
    DueDate: (i) => GSR.dueDate(i.value),
    Overdue: (i) => GSR.overdue(i.state, i.due, i.today),
    Frameworks: () => GSR.frameworks(),
    ResolveBoard: (i) => GSR.resolveBoard(i.framework, i.boards, i.boardId),
    BoardColumn: (i) => GSR.boardColumn(i.fields, i.filters),
    SwimlaneFields: () => GSR.swimlaneFields(),
    LaneValue: (i) => GSR.laneValue(i.fields, i.author, i.field),
    LaneOrder: (i) => GSR.laneOrder(i.values, i.field),
    RefTargets: (i) => GSR.refTargets(i.value, i.repo || ""),
    CanReview: (i) => GSR.canReview(i.feedbackRepo, i.prRepo, i.trusted),
    ReviewSummary: (i) => GSR.reviewSummary(i.feedback, i.reviewers),
    IsDraft: (i) => GSR.isDraft(i.state, i.draft),
    PullRequestRef: (i) => GSR.pullRequestRef(i.ref),
    Feedback: (i) => {
      const s = setOf(GSR, i);
      const out = {};
      GSR.feedback(s.entries, s.items, s.repo).forEach((pr, k) => { if (pr >= 0) out[s.names[k]] = s.names[pr]; });
      return out;
    },
    Anchor: (i) => GSR.anchor(i.fields),
    DiffLineKeys: (i) => GSR.diffLineKeys(i.old, i.new),
    Suggestion: (i) => GSR.suggestion(i.body),
    ItemType: (i) => GSR.itemType(i.ext, i.type),
    VersionOf: (i) => GSR.versionOf(i.tag, i.version),
    VersionLabel: (i) => GSR.versionLabel(i.version),
    LatestRelease: (i) => GSR.latestRelease(i.releases),
    AssetURL: (i) => GSR.assetURL(i.base, i.name),
    TagBase: (i) => GSR.tagBase(i.name),
    CompareTags: (i) => GSR.compareTags(i.a, i.b),
    TagOrder: (i) => GSR.tagOrder(i.tags.map((t) => t.name), i.tags.map((t) => t.time)).map((k) => i.tags[k].name),
    Expired: (i) => GSR.expired(i.labels, i.today),
    StateRef: (i) => GSR.stateRef(i.ref),
    StateLive: (i) => GSR.stateLive(i.message),
    Lists: (i) => GSR.lists(i.tips),
    Forks: (i) => GSR.forks(i.tips),
    ParseSearch: (i) => GSR.parseSearch(i.query),
    SearchWords: (i) => GSR.searchWords(i.text),
    MatchWords: (i) => GSR.matchWords(i.query, i.columns),
    ParseMessage: (i) => GSR.parseMessage(i.message),
    ExtractCleanContent: (i) => GSR.extractCleanContent(i.message),
    UnquoteContent: (i) => GSR.unquoteContent(i.metadata),
    ExtractTrailers: (i) => GSR.extractTrailers(i.message),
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
