// gs-resolve.js - the read rules and the message parser as pure functions on the GSR namespace, with the names of the functions of core/resolve and core/protocol

(function () {
  const root = (typeof globalThis !== "undefined") ? globalThis : this;

  // fixedFields are the header fields of a message that take the value of its first version.
  const fixedFields = Object.freeze(["type", "adopts", "original", "reply-to", "pull-request", "origin-author-email", "origin-author-name", "origin-platform", "origin-time", "origin-url"]);

  // compareStrings orders two strings by their code points, as Go orders the bytes of UTF-8: -1, 0 or 1.
  function compareStrings(a, b) {
    const x = String(a == null ? "" : a), y = String(b == null ? "" : b);
    let i = 0, j = 0;
    while (i < x.length && j < y.length) {
      const cx = x.codePointAt(i), cy = y.codePointAt(j);
      if (cx !== cy) return cx < cy ? -1 : 1;
      i += cx > 0xffff ? 2 : 1;
      j += cy > 0xffff ? 2 : 1;
    }
    return i < x.length ? 1 : j < y.length ? -1 : 0;
  }

  // laterVersion tells if version a is later than version b: the later time, then the higher hash.
  function laterVersion(aTime, aHash, bTime, bHash) {
    const ta = aTime || 0, tb = bTime || 0;
    return ta !== tb ? ta > tb : compareStrings(aHash, bHash) > 0;
  }

  // personKey returns the key of the person of an email: no outer space, tab, carriage return or newline, and the letters A to Z in lower case; each other character stays.
  function personKey(email) { return String(email || "").replace(/^[ \t\r\n]+|[ \t\r\n]+$/g, "").replace(/[A-Z]/g, (c) => String.fromCharCode(c.charCodeAt(0) + 32)); }

  // samePerson tells if two emails name one person: their keys are equal and not empty.
  function samePerson(a, b) { const key = personKey(a); return key !== "" && key === personKey(b); }

  // hasPerson tells if one entry of a list of emails names the same person as email.
  function hasPerson(emails, email) { return (emails || []).some((e) => samePerson(e, email)); }

  // isVerdict tells if a review-state is a verdict (GITREVIEW.md 1.8): approved or changes-requested, in this case; any other state is a comment.
  function isVerdict(state) { return state === "approved" || state === "changes-requested"; }

  // canReview tells if a feedback of feedbackRepo can give a verdict on a pull request of prRepo (GITREVIEW.md 1.8): the two are one repository, or both are in the trusted set; the strings are repository identities, compared as they are.
  function canReview(feedbackRepo, prRepo, trusted) { const t = trusted || []; return feedbackRepo === prRepo || (t.includes(feedbackRepo) && t.includes(prRepo)); }

  // latestVerdicts maps each reviewer key to the item of the latest review; verdict reads the email, state, time and hash of an item, and the caller passes no retracted review.
  function latestVerdicts(items, verdict) {
    const latest = new Map();
    const times = new Map();
    for (const item of items || []) {
      const v = verdict(item);
      if (!isVerdict(v.state)) continue;
      const key = personKey(v.email);
      const prev = times.get(key);
      if (!prev || laterVersion(v.time, v.hash, prev.time, prev.hash)) { latest.set(key, item); times.set(key, v); }
    }
    return latest;
  }

  // splitCSV splits a comma-separated list into its entries with no outer spaces, and drops an empty entry.
  function splitCSV(list) { return (list || "").split(",").map((e) => e.trim()).filter(Boolean); }

  // gainsEmail tells if a comma-separated email list has an entry whose person (hasPerson) the list before it does not have.
  function gainsEmail(prev, cur) {
    const before = splitCSV(prev);
    return splitCSV(cur).some((e) => !hasPerson(before, e));
  }

  // stateAction names the change to a state: an item that opens again is reopened, a sprint that goes active is started, and a return to planned is no action.
  function stateAction(state) {
    return state === "open" ? "reopened" : state === "active" ? "started" : state === "planned" ? "" : state;
  }

  // action returns the action of a version from its header fields and those of the version before it; a null prev is a first version.
  function action(prev, cur) {
    cur = cur || {};
    if (cur.retracted === "true") return "";
    const review = cur["review-state"] || "";
    if (review && (!prev || review !== (prev["review-state"] || ""))) return review;
    if (!prev) return "";
    const state = cur.state || "";
    if (state && state !== (prev.state || "")) return stateAction(state);
    if (prev.draft === "true" && cur.draft !== "true" && state === "open") return "ready";
    if (gainsEmail(prev.assignees, cur.assignees)) return "assigned";
    if (gainsEmail(prev.reviewers, cur.reviewers)) return "review-requested";
    return "";
  }

  // actions returns the action of each version from the header fields of each, the first version first.
  function actions(versions) {
    const out = [];
    let prev = null;
    (versions || []).forEach((fields, i) => {
      out.push(action(prev, fields));
      // A retraction is not the version before the next edit; the first version always is.
      if (i > 0 && fields && fields.retracted === "true") return;
      const cur = Object.assign({}, fields || {});
      // A version that omits a field keeps the value of the version before it.
      for (const k of ["state", "review-state"]) if (!cur[k] && prev && prev[k]) cur[k] = prev[k];
      prev = cur;
    });
    return out;
  }

  // historyLabels returns the number and the label of each row of a history, from the latest row to the first.
  function historyLabels(proposal, firstIsOriginal) {
    const list = proposal || [];
    let number = list.filter((p) => !p).length, current = true;
    return list.map((p, i) => {
      if (p) return { number: 0, label: "proposal" };
      const label = current ? "current" : i === list.length - 1 && firstIsOriginal ? "original" : "v" + number;
      current = false;
      return { number: number--, label };
    });
  }

  // trimRepoSuffixes drops trailing whitespace, slashes and .git suffixes until none is left.
  function trimRepoSuffixes(path) {
    for (;;) {
      let trimmed = path.replace(/\s+$/u, "").replace(/\/+$/, "");
      if (trimmed.endsWith(".git")) trimmed = trimmed.slice(0, -4);
      if (trimmed === path) return path;
      path = trimmed;
    }
  }

  // withoutUserInformation returns a URL with the user information of a scheme:// URL other than an ssh one removed, as protocol.WithoutUserInformation does; the last @ before the first /, ? or # ends it.
  function withoutUserInformation(url) {
    const idx = url.indexOf("://");
    if (idx === -1 || ["ssh", "git+ssh", "ssh+git"].includes(url.slice(0, idx).trim().toLowerCase())) return url;
    const rest = url.slice(idx + 3);
    const end = rest.search(/[/?#]/);
    const at = (end < 0 ? rest : rest.slice(0, end)).lastIndexOf("@");
    return at < 0 ? url : url.slice(0, idx + 3) + rest.slice(at + 1);
  }

  // normalizeURL returns the identity of a repository URL as protocol.NormalizeURL does; a local: identity stays as it is.
  function normalizeURL(raw) {
    if (!raw) return "";
    let url = raw.trim();
    if (url.startsWith("local:")) return url;
    if (url.toLowerCase().startsWith("s3://")) {
      const m = /^s3:\/\/([^/?#]*)([^?#]*)/i.exec(url);
      const authority = (m && m[1]) || "";
      const host = authority.slice(authority.lastIndexOf("@") + 1).toLowerCase();
      if (!/[.:]/.test(host) || host.split(":")[0].split(".").some((label) => !label)) return "";
      const trail = m[2].replace(/^[\s/]+|[\s/]+$/gu, "");
      return "s3://" + host + (trail ? "/" + trail : "");
    }
    if (url.startsWith("git@")) url = url.replace(/^git@([^:]+):([^/]+)\/(.+)/, "https://$1/$2/$3");
    const stripped = withoutUserInformation(url);
    if (stripped !== url && stripped.endsWith("://")) return "";
    url = stripped;
    const idx = url.indexOf("://");
    if (idx === -1) return trimRepoSuffixes(url);
    const scheme = url.slice(0, idx).toLowerCase();
    if (["javascript", "data", "vbscript", "ftp"].includes(scheme)) return "";
    const rest = url.slice(idx + 3);
    const slash = rest.indexOf("/");
    if (slash === -1) return scheme + "://" + trimRepoSuffixes(rest.toLowerCase());
    return scheme + "://" + rest.slice(0, slash).toLowerCase() + trimRepoSuffixes(rest.slice(slash));
  }

  // refTarget returns the 12-character hash of the commit of repoURL that a commit reference names: a relative reference, or one whose repository part normalizes to the identity of repoURL and not to ""; the hash has 12 or more lower-case hex characters, and the branch after @ is an address and is not read.
  function refTarget(ref, repoURL) {
    const key = refKey(ref, repoURL);
    if (!key) return "";
    if (!String(ref).startsWith("#")) {
      const own = normalizeURL(repoURL);
      if (!own || key.repo !== own) return "";
    }
    return key.hash;
  }

  // refKey returns the commit key that a commit reference of a message of messageRepo names, with the text after @ as its hint: a relative reference names messageRepo, a full reference the identity of its repository part, and the hash rule is that of refTarget; null for a repository part that normalizes to nothing and for each reference that refTarget reads in no repository.
  function refKey(ref, messageRepo) {
    const s = ref || "";
    const cut = s.indexOf("#");
    if (cut < 0 || !s.startsWith("commit:", cut + 1)) return null;
    const value = s.slice(cut + 8);
    const at = value.indexOf("@");
    const hash = at < 0 ? value : value.slice(0, at);
    if (!/^[0-9a-f]{12,}$/.test(hash)) return null;
    const part = s.slice(0, cut);
    const repo = part ? normalizeURL(part) : (messageRepo || "");
    if (part && !repo) return null;
    return { repo, hash: hash.slice(0, 12), hint: at < 0 ? "" : value.slice(at + 1) };
  }

  // branchTarget returns the repository identity and the name of the branch that a base or head field of a message of messageRepo names (GITMSG.md 1.3, GITREVIEW.md 1.2): a relative #branch: reference and a bare name with no # name a branch of messageRepo, a full reference names the identity of its repository part; a repository part that normalizes to nothing, another reference type, and a name that is empty or holds a space or a # name none.
  function branchTarget(ref, messageRepo) {
    const s = ref || "";
    const cut = s.indexOf("#");
    if (cut >= 0 && !s.startsWith("branch:", cut + 1)) return { repo: "", branch: "" };
    const part = cut >= 0 ? s.slice(0, cut) : "";
    const branch = cut >= 0 ? s.slice(cut + 8) : s;
    if (!branch || /[#\t\n\v\f\r ]/.test(branch)) return { repo: "", branch: "" };
    if (!part) return { repo: messageRepo || "", branch };
    const repo = normalizeURL(part);
    return repo ? { repo, branch } : { repo: "", branch: "" };
  }

  // identityWithoutScheme returns an identity for a label: the part after its scheme://, and a local: identity or a path as it is.
  function identityWithoutScheme(identity) {
    const s = identity || "";
    const cut = s.indexOf("://");
    return cut >= 0 ? s.slice(cut + 3) : s;
  }

  // branchLabel returns the label of a base or head field of a message of messageRepo: the branch name for a branch of messageRepo, the identity of another repository with no scheme, a colon and the branch, and the field as it is when branchTarget reads no branch.
  function branchLabel(ref, messageRepo) {
    const t = branchTarget(ref, messageRepo);
    if (!t.branch) return ref || "";
    if (t.repo === (messageRepo || "")) return t.branch;
    return identityWithoutScheme(t.repo) + ":" + t.branch;
  }

  // fields returns the resolved fields of a version: its own, with the fixed fields of the first version in place of its own.
  function fields(first, latest) {
    const out = Object.assign({}, latest || {});
    const f = first || {};
    for (const k of fixedFields) { if (Object.prototype.hasOwnProperty.call(f, k)) out[k] = f[k]; else delete out[k]; }
    return out;
  }

  // entryKey is the 12-character hash that a reference names an entry by.
  function entryKey(e) { return String(e.hash || "").slice(0, 12).toLowerCase(); }

  // items returns the items of the entries of one repository, in the order of their first versions; an edit is never an item, and an edit whose original is absent is in no item.
  function items(entries, repoURL) {
    const list = entries || [];
    const editsOf = new Map(), seen = new Set(), firsts = [];
    list.forEach((e, i) => {
      const f = e.fields || {};
      if (f.edits) {
        const target = refTarget(f.edits, repoURL);
        if (target) { if (!editsOf.has(target)) editsOf.set(target, []); editsOf.get(target).push(i); }
        return;
      }
      const key = entryKey(e);
      if (!seen.has(key)) { seen.add(key); firsts.push(i); }
    });
    const later = (a, b) => laterVersion(list[a].time, list[a].hash, list[b].time, list[b].hash);
    return firsts.map((first) => {
      const keys = new Set();
      const edits = (editsOf.get(entryKey(list[first])) || []).filter((i) => !keys.has(entryKey(list[i])) && keys.add(entryKey(list[i])));
      edits.sort((a, b) => (later(a, b) ? 1 : later(b, a) ? -1 : 0));
      const versions = [first].concat(edits);
      const latest = list[versions[versions.length - 1]].fields || {};
      const edited = versions.length > 1;
      return { versions, fields: fields(list[first].fields, latest), actions: actions(versions.map((v) => list[v].fields || {})), edited, retracted: edited && latest.retracted === "true" };
    });
  }

  // originHandle derives the @handle of an origin author email, as protocol.OriginDisplayAuthor does, GitHub's id+login noreply form included.
  function originHandle(email) {
    if (!email) return "";
    const noreply = "@users.noreply.github.com";
    if (email.endsWith(noreply)) {
      const login = email.slice(0, -noreply.length);
      const plus = login.indexOf("+");
      return "@" + (plus >= 0 ? login.slice(plus + 1) : login);
    }
    const at = email.indexOf("@");
    return "@" + (at > 0 ? email.slice(0, at) : email);
  }

  // displayAuthor returns the author a version shows: the origin author (GITMSG.md 1.9), then the original of an adopted copy, then the git author.
  function displayAuthor(e) {
    let name = e.author || "", email = e.email || "";
    if (e.adoptedAuthor || e.adoptedEmail) { name = e.adoptedAuthor || ""; email = e.adoptedEmail || ""; }
    const f = e.fields || {};
    const shown = f["origin-author-name"] || originHandle(f["origin-author-email"]);
    if (shown) name = shown;
    if (f["origin-author-email"]) email = f["origin-author-email"];
    return { name, email };
  }

  // daysFromCivil counts the days from 1970-01-01 to a proleptic Gregorian date.
  function daysFromCivil(y, m, d) {
    y -= m <= 2 ? 1 : 0;
    const era = Math.floor(y / 400), yoe = y - era * 400;
    const doy = Math.floor((153 * (m + (m > 2 ? -3 : 9)) + 2) / 5) + d - 1;
    return era * 146097 + yoe * 365 + Math.floor(yoe / 4) - Math.floor(yoe / 100) + doy - 719468;
  }

  // parseTime returns the Unix seconds of a time in RFC 3339 as Go's time.Parse reads it, an hour of one digit included; null for any other text.
  function parseTime(text) {
    const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{1,2}):(\d{2}):(\d{2})(?:[.,]\d+)?(?:Z|([+-])(\d{2}):(\d{2}))$/.exec(text || "");
    if (!m) return null;
    const [y, mo, d, h, mi, s] = m.slice(1, 7).map(Number);
    const leap = (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;
    const dim = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][mo - 1];
    if (!dim || d < 1 || d > dim || h > 23 || mi > 59 || s > 59) return null;
    const oh = Number(m[8] || 0), om = Number(m[9] || 0);
    if (oh > 24 || om > 60) return null;
    const offset = (m[7] === "-" ? -1 : 1) * (oh * 3600 + om * 60);
    return daysFromCivil(y, mo, d) * 86400 + h * 3600 + mi * 60 + s - offset;
  }

  // displayTime returns the Unix time a version shows: origin-time, then the time of the original of an adopted copy, then the git author time; a time that parseTime does not read is skipped.
  function displayTime(e) {
    for (const t of [(e.fields || {})["origin-time"], e.adoptedTime]) {
      const unix = parseTime(t);
      if (unix !== null) return unix;
    }
    return e.time || 0;
  }

  // actor returns who did the act of a version and when: the git author and time of a version with an adopts field, else the author and the time that it shows.
  function actor(e) {
    if ((e.fields || {}).adopts) return { name: e.author || "", email: e.email || "", time: e.time || 0 };
    const shown = displayAuthor(e);
    return { name: shown.name, email: shown.email, time: displayTime(e) };
  }

  // adopted returns the GitMsg-Ref that the adopts field of a message names by refSection, the original of an adopted copy; null when none is named.
  function adopted(fields, refs) { return refSection((fields || {}).adopts, refs, ""); }

  // refSection returns the first GitMsg-Ref of a message of messageRepo that a field value names: the same commit key of refKey, else the same text for a value that refKey reads as no commit; null for an empty value and when none is named. A section with no ext, v, author, email or time is no section of parseMessage (GITMSG.md 1.3).
  function refSection(value, refs, messageRepo) {
    const key = refKey(value, messageRepo);
    const names = (r) => { const other = refKey(r.ref, messageRepo); return key ? !!other && other.repo === key.repo && other.hash === key.hash : !!value && r.ref === value; };
    return (refs || []).find(names) || null;
  }

  // editor returns the display author of the latest version when the key of its email (personKey) differs from that of the first version; null when they are the same.
  function editor(first, latest) {
    const shown = displayAuthor(latest);
    return personKey(shown.email) === personKey(displayAuthor(first).email) ? null : shown;
  }

  // marks returns the verified marks of an item for its first version and the version that shows, as resolve.Marks does; attested gives the email that the signer key of a commit is bound to, "" for none.
  function marks(first, shown, attested) {
    const signed = (e) => samePerson(attested(e.hash), e.email);
    const covers = (e) => signed(e) && showsGitAuthor(e);
    const edited = shown.hash !== first.hash;
    if ((first.fields || {}).adopts) return { author: false, editor: edited && !samePerson(first.email, shown.email) && covers(shown), adopter: signed(first) && (!edited || signed(shown)) };
    if (!edited) return { author: covers(first), editor: false, adopter: false };
    return { author: covers(first) && covers(shown), editor: editor(first, shown) !== null && covers(shown), adopter: false };
  }

  // showsGitAuthor tells if the author that a version shows is its git author: the same person by email, and no origin name with no origin email.
  function showsGitAuthor(e) {
    const f = e.fields || {};
    if (f["origin-author-name"] && !f["origin-author-email"]) return false;
    return samePerson(displayAuthor(e).email, e.email);
  }

  // DEFAULT_TYPES are the item types of the extensions when a header names none.
  const DEFAULT_TYPES = Object.freeze({ social: "post", pm: "issue", review: "pull-request", release: "release", memo: "memo" });

  // defaultType returns the item type of an extension when a header names none, "" for an unknown extension.
  function defaultType(ext) { return Object.prototype.hasOwnProperty.call(DEFAULT_TYPES, ext) ? DEFAULT_TYPES[ext] : ""; }

  // labels returns the entries of a labels field with no outer spaces, an empty entry dropped.
  function labels(value) { return splitCSV(value); }

  // threadMaxDepth caps the depth at which the site shows a reply.
  const threadMaxDepth = 4;

  // itemTargets returns, for each item, the index of the item that its field names through refTarget, -1 for none.
  function itemTargets(entries, list, field, repoURL) {
    const byKey = new Map(list.map((it, i) => [entryKey(entries[it.versions[0]]), i]));
    return list.map((it, i) => {
      const key = refTarget((it.fields || {})[field], repoURL);
      const target = key ? byKey.get(key) : undefined;
      return target !== undefined && target !== i ? target : -1;
    });
  }

  // isSocial tells if the first version of an item is a social message of the type.
  function isSocial(entries, it, type) { return entries[it.versions[0]].ext === "social" && (it.fields || {}).type === type; }

  // threads returns the place of each item (GITSOCIAL.md 1.3): a social comment is in the thread of the item its original names; its parent is the member of that thread that its reply-to names, a retracted one included, and a reply-to chain that comes back to the item ends at the root.
  function threads(entries, list, repoURL) {
    list = list || [];
    const originals = itemTargets(entries, list, "original", repoURL), replyTos = itemTargets(entries, list, "reply-to", repoURL);
    const roots = list.map((it, i) => (isSocial(entries, it, "comment") ? originals[i] : -1));
    const parents = list.map((_, i) => (roots[i] >= 0 && replyTos[i] >= 0 && roots[replyTos[i]] === roots[i] ? replyTos[i] : -1));
    return list.map((_, i) => {
      let p = parents[i];
      for (let steps = 0; p >= 0 && p !== i && steps < list.length; steps++) p = parents[p];
      return { root: roots[i], parent: p !== i ? parents[i] : -1 };
    });
  }

  // countedFor returns the items a comment counts for: the item its original names and each item up its reply-to chain, which ends at an item seen before; the comment itself is not one.
  function countedFor(i, original, replyTos) {
    const out = new Set();
    if (original >= 0) out.add(original);
    const walked = new Set([i]);
    for (let up = replyTos[i]; up >= 0 && !walked.has(up); up = replyTos[up]) { walked.add(up); out.add(up); }
    return out;
  }

  // interactionCounts returns the counts of each item: a live social comment counts for the item its original names and for each item up its reply-to chain, which passes through a retracted item; a live repost or quote counts for the item its original names.
  function interactionCounts(entries, list, repoURL) {
    list = list || [];
    const originals = itemTargets(entries, list, "original", repoURL), replyTos = itemTargets(entries, list, "reply-to", repoURL);
    const counts = list.map(() => ({ comments: 0, reposts: 0, quotes: 0 }));
    list.forEach((it, i) => {
      if (it.retracted || entries[it.versions[0]].ext !== "social") return;
      const type = (it.fields || {}).type, target = originals[i];
      if (type === "repost" && target >= 0) counts[target].reposts++;
      else if (type === "quote" && target >= 0) counts[target].quotes++;
      else if (type === "comment") for (const up of countedFor(i, target, replyTos)) counts[up].comments++;
    });
    return counts;
  }

  // orderThread returns the nodes of one thread in the order the site shows them: a reply follows the reply it answers, siblings run oldest first and then by hash, and the depth is capped at threadMaxDepth; a node in a cycle of parents starts at the first level.
  function orderThread(nodes) {
    nodes = nodes || [];
    const children = nodes.map(() => []), tops = [];
    nodes.forEach((n, i) => { if (n.parent >= 0 && n.parent < nodes.length && n.parent !== i) children[n.parent].push(i); else tops.push(i); });
    const byTime = (a, b) => (nodes[a].time - nodes[b].time) || compareStrings(nodes[a].hash, nodes[b].hash);
    const out = [], placed = nodes.map(() => false);
    const walk = (list, depth) => {
      for (const i of list.slice().sort(byTime)) {
        if (placed[i]) continue;
        placed[i] = true;
        out.push({ node: i, depth: Math.min(depth, threadMaxDepth) });
        walk(children[i], depth + 1);
      }
    };
    walk(tops, 0);
    walk(nodes.map((_, i) => i).filter((i) => !placed[i]), 0);
    return out;
  }

  // mergeHidesClose tells if a merge hides the close of the item of hash: the same key of the email of the actor (actor, personKey), the close at most 60 seconds after the merge by the time of the actor and not before it, and a closes reference of the merge that names the item.
  function mergeHidesClose(closed, merged, hash, repoURL) {
    const closer = actor(closed), merger = actor(merged);
    if (personKey(closer.email) !== personKey(merger.email)) return false;
    const gap = closer.time - merger.time;
    if (gap < 0 || gap > 60) return false;
    return String((merged.fields || {}).closes || "").split(",").some((ref) => refTarget(ref.trim(), repoURL) === hash);
  }

  // timeline returns the entries of the timeline in the order of the items: each item that is not retracted at its first version, and each later version of it that has an action; a closed entry is hidden when a merge hides it.
  function timeline(entries, list, repoURL) {
    list = list || [];
    const merges = [];
    for (const it of list) it.versions.forEach((v, k) => { if (it.actions[k] === "merged") merges.push(entries[v]); });
    const { times, groups } = mergeIndex(merges);
    const out = [];
    list.forEach((it, i) => {
      if (it.retracted) return;
      const hash = entryKey(entries[it.versions[0]]);
      it.versions.forEach((v, k) => {
        const act = it.actions[k] || "";
        if (k > 0 && !act) return;
        if (act === "closed" && mergeCandidates(entries[v], times, groups).some((m) => mergeHidesClose(entries[v], merges[m], hash, repoURL))) return;
        out.push({ item: i, version: k, action: act });
      });
    });
    return out;
  }

  // mergeIndex returns the actor time of each merge and the indexes of the merges of each key of a person (actor, personKey), each group in the order of the actor time.
  function mergeIndex(merges) {
    const times = [], groups = new Map();
    merges.forEach((m, i) => {
      const merger = actor(m), key = personKey(merger.email);
      times.push(merger.time);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(i);
    });
    for (const group of groups.values()) group.sort((a, b) => times[a] - times[b]);
    return { times, groups };
  }

  // mergeCandidates returns the merges that can hide a close (mergeHidesClose): those of the key of the person of its actor with an actor time 0 to 60 seconds before the close.
  function mergeCandidates(closed, times, groups) {
    const closer = actor(closed), group = groups.get(personKey(closer.email)) || [];
    const search = (pred) => { let lo = 0, hi = group.length; while (lo < hi) { const mid = (lo + hi) >> 1; if (pred(times[group[mid]])) hi = mid; else lo = mid + 1; } return lo; };
    return group.slice(search((t) => t >= closer.time - 60), search((t) => t > closer.time));
  }

  // isCanceled tells if a state is the canceled state; the prefix cancel matches both spellings.
  function isCanceled(state) { return String(state || "").startsWith("cancel"); }

  // itemState returns the state of a pm item: its state field, open when it has none.
  function itemState(state) { return state || "open"; }

  // isOpen tells if a pm item of a type is open: a sprint that is planned, active or open, an item of another type that is open; an absent state is open.
  function isOpen(type, state) {
    const s = itemState(state);
    return type === "sprint" ? s === "planned" || s === "active" || s === "open" : s === "open";
  }

  // pmType returns the type of a pm item, the default of pm when its header names none, and "" for an item of another extension.
  function pmType(entries, it) { return entries[it.versions[0]].ext === "pm" ? ((it.fields || {}).type || defaultType("pm")) : ""; }

  // REF_VALUE_RES are the value patterns of protocol.ParseRef for each reference type, in the order it tries them.
  const REF_VALUE_RES = Object.freeze([["#commit:", /#commit:([a-f0-9]{12,})(?:@([a-zA-Z0-9/_.-]+))?$/], ["#branch:", /#branch:([^#\s]+)$/], ["#tag:", /#tag:([^#\s]+)$/],
    ["#file:", /#file:([^@\s]+)@([a-zA-Z0-9/_.-]+)(?::(?:L(\d+)(?:-(\d+))?|([a-zA-Z0-9/_.-]+)))?$/], ["#list:", /#list:([^#\s]+)$/]]);

  // commitValue returns the value of a reference as protocol.ParseRef reads it: the part its type pattern matches, "" when it does not match, and the text as written for text of no reference type.
  function commitValue(ref) {
    const s = String(ref || "");
    for (const [marker, re] of REF_VALUE_RES) {
      if (!s.includes(marker)) continue;
      const m = re.exec(s);
      if (m || marker !== "#file:") return m ? m[1] : "";
    }
    return s;
  }

  // hierarchy returns the place of each item (GITPM.md 1.7): the parent of an issue is the item its parent field names, else the item its root field names when commitValue reads no value from the parent field (an empty field, or a reference whose value does not parse); a parent value that is no reference names an absent parent, an absent item or the issue itself is no parent, and a cycle of parents stays.
  function hierarchy(entries, list, repoURL) {
    list = list || [];
    const parents = itemTargets(entries, list, "parent", repoURL), roots = itemTargets(entries, list, "root", repoURL);
    const out = list.map(() => ({ parent: -1, subIssues: 0 }));
    list.forEach((it, i) => {
      if (pmType(entries, it) !== "issue") return;
      const p = commitValue((it.fields || {}).parent) ? parents[i] : roots[i];
      out[i].parent = p;
      if (p >= 0 && !it.retracted) out[p].subIssues++;
    });
    return out;
  }

  // refTargets returns the target of each reference of a field of references that names a value: its refTarget hash, else the reference as written; a commit reference names a value when refTarget reads it in its own repository, so the text after @ is not read.
  function refTargets(value, repoURL) {
    const named = (ref) => { const cut = ref.indexOf("#"); return refTarget(ref, cut > 0 ? ref.slice(0, cut) : "") || commitValue(ref); };
    return splitCSV(value).filter(named).map((ref) => refTarget(ref, repoURL) || ref);
  }

  // links returns the links of each pm item (GITPM.md 1.6): the targets its own fields name, then the inverse of the links of each other pm item that is not retracted: a blocks link gives blocked-by, a blocked-by link gives blocks, and related goes both ways; each target once.
  function links(entries, list, repoURL) {
    list = list || [];
    const byKey = new Map(list.map((it, i) => [entryKey(entries[it.versions[0]]), i]));
    const out = list.map((it) => {
      const f = it.fields || {};
      return pmType(entries, it) ? { blocks: refTargets(f.blocks, repoURL), blockedBy: refTargets(f["blocked-by"], repoURL), related: refTargets(f.related, repoURL) } : { blocks: [], blockedBy: [], related: [] };
    });
    list.forEach((it, i) => {
      if (!pmType(entries, it) || it.retracted) return;
      const self = entryKey(entries[it.versions[0]]);
      const inverse = (keys, key) => {
        for (const k of keys) {
          const t = byKey.get(k);
          if (t !== undefined && t !== i && pmType(entries, list[t])) out[t][key].push(self);
        }
      };
      inverse(out[i].blocks.slice(), "blockedBy");
      inverse(out[i].blockedBy.slice(), "blocks");
      inverse(out[i].related.slice(), "related");
    });
    const once = (values) => values.filter((v, k) => values.indexOf(v) === k);
    return out.map((l) => ({ blocks: once(l.blocks), blockedBy: once(l.blockedBy), related: once(l.related) }));
  }

  // linkFields returns the fields of a pm item in a new object, with each target of its links that its blocks, blocked-by or related field does not name appended to that field, as a reference of gitmsg/pm.
  function linkFields(fields, links) {
    const out = Object.assign({}, fields || {}), l = links || {};
    const targets = { blocks: l.blocks, "blocked-by": l.blockedBy, related: l.related };
    for (const key of ["blocks", "blocked-by", "related"]) {
      const refs = labels(out[key]), own = refs.length;
      for (const t of targets[key] || []) if (!refs.some((r) => (refTarget(r, "") || r) === t)) refs.push("#commit:" + t + "@gitmsg/pm");
      if (refs.length > own) out[key] = refs.join(",");
    }
    return out;
  }

  // members returns the place of each item among the milestones and sprints (GITPM.md 1.3): an issue is a member of the items its milestone and sprint fields name, in any state; the total and the closed count of a milestone or a sprint count its members that are not retracted, closed by the state closed alone.
  function members(entries, list, repoURL) {
    list = list || [];
    const milestones = itemTargets(entries, list, "milestone", repoURL), sprints = itemTargets(entries, list, "sprint", repoURL);
    const out = list.map(() => ({ milestone: -1, sprint: -1, total: 0, closed: 0 }));
    list.forEach((it, i) => {
      if (pmType(entries, it) !== "issue") return;
      out[i].milestone = milestones[i];
      out[i].sprint = sprints[i];
      if (it.retracted) return;
      for (const t of [milestones[i], sprints[i]]) {
        if (t < 0) continue;
        out[t].total++;
        if (itemState((it.fields || {}).state) === "closed") out[t].closed++;
      }
    });
    return out;
  }

  // labelValue returns the value of the first label of a scope in a labels field (GITPM.md 1.2): the text after the first slash, when the slash is not the first character; null when no label has the scope.
  function labelValue(value, scope) {
    for (const label of splitCSV(value)) {
      const idx = label.indexOf("/");
      if (idx > 0 && label.slice(0, idx) === scope) return label.slice(idx + 1);
    }
    return null;
  }

  // dueDate tells if a due field is a date of the calendar in the form YYYY-MM-DD.
  function dueDate(value) {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(value || ""));
    if (!m) return false;
    const [y, mo, d] = m.slice(1).map(Number);
    const leap = (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;
    const dim = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][mo - 1];
    return !!dim && d >= 1 && d <= dim;
  }

  // overdue tells if an open item with a due date is overdue on the date today, in the form YYYY-MM-DD: its due date is a date and is before today.
  function overdue(state, due, today) { return itemState(state) === "open" && dueDate(due) && due < today; }

  // frameworks returns the framework presets: minimal, kanban and scrum.
  function frameworks() {
    const priority = { values: ["critical", "high", "medium", "low"], single: true };
    return [
      { name: "minimal", description: "Quick capture, no process overhead", labels: {}, board: { scope: "status", columns: [{ name: "Open", filter: "state:open" }, { name: "Closed", filter: "state:closed" }] }, hasMilestones: false, hasSprints: false },
      { name: "kanban", description: "Flow-based with status columns", hasMilestones: true, hasSprints: false,
        labels: { status: { values: ["in-progress", "review", "done"], single: true }, priority, kind: { values: ["bug", "feature", "task", "chore"], single: true } },
        board: { scope: "status", columns: [{ name: "Backlog", filter: "state:open" }, { name: "In Progress", filter: "status:in-progress", wip: 3 }, { name: "Review", filter: "status:review", wip: 3 }, { name: "Done", filter: "state:closed" }] } },
      { name: "scrum", description: "Sprint-based with story points", hasMilestones: true, hasSprints: true,
        labels: { status: { values: ["sprint-backlog", "in-progress", "review"], single: true }, priority, kind: { values: ["story", "bug", "task", "spike"], single: true }, points: { values: ["1", "2", "3", "5", "8", "13"], single: true } },
        board: { scope: "status", columns: [{ name: "Backlog", filter: "state:open" }, { name: "Sprint", filter: "status:sprint-backlog" }, { name: "In Progress", filter: "status:in-progress" }, { name: "Review", filter: "status:review" }, { name: "Done", filter: "state:closed" }] } },
    ];
  }

  // resolveBoard returns the board of a pm config: the custom board of boardID, else the first custom board, else the board of the framework named <framework> Board, else the default board, named Board with the columns of minimal.
  function resolveBoard(framework, boards, boardID) {
    const list = boards || [];
    const byID = boardID ? list.find((b) => b.id === boardID) : null;
    if (byID) return byID;
    if (list.length) return list[0];
    const all = frameworks();
    const fw = all.find((f) => f.name === framework);
    return fw ? { id: fw.name, name: fw.name + " Board", columns: fw.board.columns } : { id: "default", name: "Board", columns: all[0].board.columns };
  }

  // matchesFilter tells if an issue matches a column filter: any of its comma-separated scope:value parts; state:value matches the state, an absent state reading as open, and any other part a label of that scope and value.
  function matchesFilter(f, filter) {
    for (const part of String(filter).split(",")) {
      const p = part.trim(), idx = p.indexOf(":");
      if (idx < 0) continue;
      const key = p.slice(0, idx), value = p.slice(idx + 1);
      if (key === "state") { if (itemState(f.state) === value) return true; continue; }
      for (const label of splitCSV(f.labels)) {
        const s = label.indexOf("/");
        const scope = s > 0 ? label.slice(0, s) : "", rest = s > 0 ? label.slice(s + 1) : label;
        if (scope === key && rest === value) return true;
      }
    }
    return false;
  }

  // boardColumn returns the column of an issue on a board of filters: the first column whose filter matches and does not start with state:, else the first column whose filter matches, else the first column; -1 for a board with no columns.
  function boardColumn(f, filters) {
    const list = filters || [];
    let stateMatch = -1;
    for (let i = 0; i < list.length; i++) {
      if (!matchesFilter(f || {}, list[i])) continue;
      if (!String(list[i]).startsWith("state:")) return i;
      if (stateMatch < 0) stateMatch = i;
    }
    return stateMatch < 0 && list.length ? 0 : stateMatch;
  }

  // swimlaneFields returns the fields a board groups its lanes by, "" for no lanes first.
  function swimlaneFields() { return ["", "priority", "kind", "assignees", "author"]; }

  // laneValue returns the lane of an issue for a lane field: the key of its first assignee (personKey), the name of its display author else the email, or the value of its first label of the scope priority or kind; "" for none.
  function laneValue(f, author, field) {
    if (field === "assignees") return personKey(splitCSV((f || {}).assignees)[0]);
    if (field === "author") return (author && (author.name || author.email)) || "";
    if (field === "priority" || field === "kind") return labelValue((f || {}).labels, field) || "";
    return "";
  }

  // LANE_ORDERS are the known values of the lane fields priority and kind, in their order.
  const LANE_ORDERS = Object.freeze({ priority: ["critical", "high", "medium", "low"], kind: ["bug", "feature", "task", "story", "spike", "chore"] });

  // laneOrder returns the lanes of a lane field for a set of lane values: for priority and kind the known values that are present in their order, else none; then each other present value in sort order, and the lane "" last when present.
  function laneOrder(values, field) {
    if (!field) return [];
    const present = values || [];
    const known = Object.prototype.hasOwnProperty.call(LANE_ORDERS, field) ? LANE_ORDERS[field] : [];
    const extra = present.filter((v, k) => v && !known.includes(v) && present.indexOf(v) === k).sort(compareStrings);
    return known.filter((v) => present.includes(v)).concat(extra, present.includes("") ? [""] : []);
  }

  // reviewSummary returns the review state of a pull request from its live feedback, each as a verdict, and its declared reviewers (GITREVIEW.md 1.8): blocked when a latest verdict requests changes, approved when it has a latest verdict, is not blocked and each declared reviewer has a latest review; a reviewer declared more than one time is one reviewer by its key; the reviewers run by time, then by key.
  function reviewSummary(feedbackList, reviewers) {
    const list = feedbackList || [];
    const latest = latestVerdicts(list, (v) => v);
    let approved = 0, changesRequested = 0, pending = 0;
    for (const v of latest.values()) { if (v.state === "approved") approved++; else changesRequested++; }
    const declared = new Set();
    for (const email of reviewers || []) {
      const key = personKey(email);
      if (!key || declared.has(key)) continue;
      declared.add(key);
      if (!latest.has(key)) pending++;
    }
    const acted = new Map();
    for (const v of list) {
      const key = personKey(v.email), t = v.time || 0;
      if (!acted.has(key) || t >= acted.get(key)) acted.set(key, t);
    }
    const out = Array.from(acted, ([email, time]) => {
      const v = latest.get(email);
      return v ? { email, state: v.state, time: v.time || 0 } : { email, state: "commented", time };
    });
    out.sort((a, b) => (a.time - b.time) || compareStrings(a.email, b.email));
    const isBlocked = changesRequested > 0;
    return { approved, changesRequested, pending, isBlocked, isApproved: approved > 0 && !isBlocked && pending === 0, reviewers: out };
  }

  // isDraft tells if a pull request shows as a draft: its draft field is true and its state is open; a closed or merged pull request that kept the field is no draft.
  function isDraft(state, draft) { return draft === "true" && itemState(state) === "open"; }

  // reviewType returns the type of a review item, the default of review when its header names none, and "" for an item of another extension.
  function reviewType(entries, it) { return entries[it.versions[0]].ext === "review" ? ((it.fields || {}).type || defaultType("review")) : ""; }

  // pullRequestRef returns the commit reference that a pull-request field names: the field, with a reference #unknown:<hash>, which a writer gives for a bare hash, read as #commit:<hash>.
  function pullRequestRef(ref) { const s = String(ref == null ? "" : ref); return s.startsWith("#unknown:") ? "#commit:" + s.slice(9) : s; }

  // feedback returns, for each item, the index of the pull request it is a feedback of, -1 for none (GITREVIEW.md 1.3): the pull-request field of a review feedback, read through pullRequestRef, names a pull request of the set by a reference that refTarget reads in repoURL, or the fork original that a pull request of the set adopts, read in the repository of that original (GITMSG.md 1.5); the original field is not read.
  function feedback(entries, list, repoURL) {
    list = list || [];
    const byKey = new Map(), adopters = [];
    list.forEach((it, i) => {
      if (reviewType(entries, it) !== "pull-request") return;
      const key = entryKey(entries[it.versions[0]]);
      if (!byKey.has(key)) byKey.set(key, i);
      const adopts = (it.fields || {}).adopts || "";
      if (!adopts) return;
      const cut = adopts.indexOf("#");
      const repo = (cut < 0 ? adopts : adopts.slice(0, cut)) || repoURL;
      const hash = refTarget(adopts, repo);
      if (hash) adopters.push({ item: i, repo, hash });
    });
    return list.map((it, i) => {
      if (reviewType(entries, it) !== "feedback") return -1;
      const ref = pullRequestRef((it.fields || {})["pull-request"]);
      const own = byKey.get(refTarget(ref, repoURL));
      if (own !== undefined && own !== i) return own;
      const a = adopters.find((x) => x.item !== i && refTarget(ref, x.repo) === x.hash);
      return a ? a.item : -1;
    });
  }

  // lineNumber returns a line field as Go's strconv.Atoi reads it when it is a positive integer, 0 for any other text.
  function lineNumber(value) {
    const s = String(value == null ? "" : value);
    if (!/^[+-]?[0-9]+$/.test(s)) return 0;
    const n = Number(s);
    return n > 0 && Number.isSafeInteger(n) ? n : 0;
  }

  // anchor returns the anchor of a feedback from its fields: the new line, else the old line, each with the end of its own side; a line that is not a positive integer is no line; the key is n or o and the line, the label file:line, file:line-end for a range, the file alone with no line and "" with no file.
  function anchor(fields) {
    const f = fields || {};
    const a = { file: f.file || "", commit: f.commit || "", side: "", line: 0, end: 0, key: "", label: "" };
    const nl = lineNumber(f["new-line"]), ol = lineNumber(f["old-line"]);
    if (nl > 0) Object.assign(a, { side: "new", line: nl, end: lineNumber(f["new-line-end"]), key: "n" + nl });
    else if (ol > 0) Object.assign(a, { side: "old", line: ol, end: lineNumber(f["old-line-end"]), key: "o" + ol });
    if (a.file) a.label = !a.line ? a.file : a.end > 0 && a.end !== a.line ? a.file + ":" + a.line + "-" + a.end : a.file + ":" + a.line;
    return a;
  }

  // diffLineKeys returns the anchor keys a diff line answers to: its new line, then its old line, so a context line answers to both; 0 is no line.
  function diffLineKeys(oldLine, newLine) {
    const keys = [];
    if (newLine > 0) keys.push("n" + newLine);
    if (oldLine > 0) keys.push("o" + oldLine);
    return keys;
  }

  // suggestion returns the replacement of a suggestion body: the text of the first suggestion fence, a fence suggestion with only spaces after it on its line, up to the next line that starts with three backticks; null when the body has no such fence.
  function suggestion(body) {
    const m = /```suggestion[ \t]*\n([\s\S]*?)\n```/.exec(String(body == null ? "" : body));
    return m ? m[1] : null;
  }

  // GO_SPACE is the class of the space characters of Go's unicode.IsSpace; JavaScript's \s differs at U+0085 and U+FEFF.
  const GO_SPACE = "[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]";
  const GO_SPLIT_RE = new RegExp(GO_SPACE + "+");

  // GO_SPACES are the code points of GO_SPACE.
  const GO_SPACES = new Set([9, 10, 11, 12, 13, 32, 0x85, 0xa0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000]);

  // goTrim drops the outer space characters of a text as Go's strings.TrimSpace does, in a time linear in the length.
  function goTrim(s) {
    const t = String(s == null ? "" : s);
    let start = 0, end = t.length;
    while (start < end && GO_SPACES.has(t.charCodeAt(start))) start++;
    while (end > start && GO_SPACES.has(t.charCodeAt(end - 1))) end--;
    return t.slice(start, end);
  }

  // itemType returns the type of an item of an extension: its type field, else the default type of the extension.
  function itemType(ext, type) { return type || defaultType(ext); }

  // versionOf returns the version of a release: its version field, else its tag when that gives a text that starts with a digit, each with its outer spaces and one lower-case v before a digit removed; "" for none.
  function versionOf(tag, version) {
    const v = withoutV(goTrim(version));
    if (v) return v;
    const t = withoutV(goTrim(tag));
    return /^[0-9]/.test(t) ? t : "";
  }

  // versionLabel returns a version as a display shows it: v and the version when it starts with a digit, else the text as it is.
  function versionLabel(version) {
    const v = String(version == null ? "" : version);
    return /^[0-9]/.test(v) ? "v" + v : v;
  }

  // withoutV removes one lower-case v before a digit from the start of a text.
  function withoutV(s) { return /^v[0-9]/.test(s) ? s.slice(1) : s; }

  // stableVersion returns the numbers of a version major.minor.patch with no prerelease suffix, the build metadata after + cut; null for any other text, a leading v and a leading zero included.
  function stableVersion(version) {
    const fields = String(version == null ? "" : version).split("+")[0].split(".");
    if (fields.length !== 3) return null;
    const parts = [];
    for (const f of fields) {
      if (!/^[0-9]+$/.test(f) || (f.length > 1 && f[0] === "0")) return null;
      const n = Number(f);
      if (!Number.isSafeInteger(n)) return null;
      parts.push(n);
    }
    return parts;
  }

  // latestRelease returns the index of the latest release, -1 for none: the release with the highest stable version that is not retracted and has no prerelease mark, the later version (laterVersion) between equal versions; with no stable version, the latest release with no version that is neither retracted nor a prerelease.
  function latestRelease(releases) {
    const list = releases || [];
    let best = -1, bestParts = null;
    list.forEach((r, i) => {
      const parts = stableVersion(r.version);
      if (r.retracted || r.prerelease || !parts) return;
      const d = bestParts ? (parts[0] - bestParts[0] || parts[1] - bestParts[1] || parts[2] - bestParts[2]) : 1;
      if (d > 0 || (d === 0 && laterVersion(r.time, r.hash, list[best].time, list[best].hash))) { best = i; bestParts = parts; }
    });
    if (best >= 0) return best;
    list.forEach((r, i) => {
      if (r.retracted || r.prerelease || r.version) return;
      if (best < 0 || laterVersion(r.time, r.hash, list[best].time, list[best].hash)) best = i;
    });
    return best;
  }

  // assetURL returns the download link of a release asset (GITRELEASE.md 3.2): the artifact-url with no trailing slash, a slash and the file name; "" when the artifact-url is empty or the link does not start with http:// or https://, in any case, or with a slash that no second slash or backslash follows.
  function assetURL(base, name) {
    const b = String(base == null ? "" : base).replace(/\/+$/, "");
    if (!b) return "";
    const href = b + "/" + name;
    return /^(https?:\/\/|\/(?![\/\\]))/i.test(href) ? href : "";
  }

  // tagBase returns a tag name without its hash suffix: a dot, a plus or a minus and 7 to 40 lower-case hex characters at its end.
  function tagBase(name) { return String(name == null ? "" : name).replace(/[.+-][0-9a-f]{7,40}$/, ""); }

  // tagVersion returns the dotted version that a tag name without its hash suffix starts with, after an optional v, as numbers, and the text after it; null when the name starts with no digit.
  function tagVersion(name) {
    const base = tagBase(name);
    const s = withoutV(base);
    const m = /^\d+(?:\.\d+)*/.exec(s);
    return m ? { key: m[0].split(".").map(Number), suffix: s.slice(m[0].length) } : null;
  }

  // compareTags orders two tag names for the tag list: -1 when a comes first; the higher dotted version first, a missing part read as 0, a plain version before one with a suffix, two suffixes by name; a name with a version before a name with none, and those by name from the highest; names compare by code points.
  function compareTags(a, b) {
    const va = tagVersion(a), vb = tagVersion(b);
    if (va && vb) {
      for (let i = 0; i < Math.max(va.key.length, vb.key.length); i++) {
        const d = (vb.key[i] || 0) - (va.key[i] || 0);
        if (d !== 0) return d < 0 ? -1 : 1;
      }
      if (!va.suffix !== !vb.suffix) return va.suffix ? 1 : -1;
      return compareStrings(a, b);
    }
    if (va) return -1;
    if (vb) return 1;
    return compareStrings(b, a);
  }

  // tagOrder returns the indexes of the tags in the order of the tag list: by compareTags, and the tags of one tagBase newest first by time in the places of their group, equal times in the order of compareTags.
  function tagOrder(names, times) {
    const order = (names || []).map((_, i) => i).sort((a, b) => compareTags(names[a], names[b]));
    const groups = new Map();
    order.forEach((i, slot) => { const key = tagBase(names[i]); groups.set(key, (groups.get(key) || []).concat(slot)); });
    const out = order.slice();
    for (const slots of groups.values()) {
      if (slots.length < 2) continue;
      const members = slots.map((slot) => order[slot]).sort((a, b) => (times[b] || 0) - (times[a] || 0));
      slots.forEach((slot, j) => { out[slot] = members[j]; });
    }
    return out;
  }

  // expired tells if a memo is expired on the date today, in the form YYYY-MM-DD: a label expires/<value> whose first ten characters are a date (dueDate) before today; a memo is live through the day of its date, and a value that is no date never expires.
  function expired(labelList, today) {
    return (labelList || []).some((label) => {
      const l = goTrim(label);
      if (!l.startsWith("expires/")) return false;
      const date = l.slice(8, 18);
      return date.length === 10 && dueDate(date) && date < today;
    });
  }

  // stateRef returns what a state ref name names: refs/gitmsg/<ext>/lists/<list>/_meta, refs/gitmsg/<ext>/lists/<list>/items/<key>, refs/gitmsg/core/forks/<key> and refs/gitmsg/memo/inherits/<key>, each part one segment.
  function stateRef(ref) {
    const none = { kind: "", ext: "", list: "", key: "" };
    const s = String(ref == null ? "" : ref);
    if (!s.startsWith("refs/gitmsg/")) return none;
    const p = s.slice(12).split("/");
    if (p.includes("")) return none;
    if (p.length === 4 && p[1] === "lists" && p[3] === "_meta") return { kind: "list", ext: p[0], list: p[2], key: "" };
    if (p.length === 5 && p[1] === "lists" && p[3] === "items") return { kind: "member", ext: p[0], list: p[2], key: p[4] };
    if (p.length === 3 && p[0] === "core" && p[1] === "forks") return { kind: "fork", ext: "core", list: "", key: p[2] };
    if (p.length === 3 && p[0] === "memo" && p[1] === "inherits") return { kind: "inherit", ext: "memo", list: "", key: p[2] };
    return none;
  }

  // stateLive tells if the tip of a state ref holds a live element: its message has text other than spaces; a tombstone has none (GITMSG.md 2).
  function stateLive(message) { return goTrim(message) !== ""; }

  // lists returns the live lists of a set of state tips, by extension and then ID in the order of the code points: a list is live when the tip of its _meta ref is a JSON object; a list with no _meta ref, with a tombstone or with any other text there is no list, and its members are not listed; a member is the message of a live member tip with no outer spaces.
  function lists(tips) {
    const byKey = new Map(), members = new Map();
    for (const tip of tips || []) {
      const name = stateRef(tip.ref), key = name.ext + "\x00" + name.list;
      if (name.kind === "list") {
        let meta = null;
        try { meta = JSON.parse(goTrim(tip.message)); } catch { meta = null; }
        if (meta && typeof meta === "object" && !Array.isArray(meta)) byKey.set(key, { ext: name.ext, id: name.list, meta, members: [] });
      } else if (name.kind === "member" && stateLive(tip.message)) {
        members.set(key, (members.get(key) || []).concat(goTrim(tip.message)));
      }
    }
    const out = Array.from(byKey, ([key, l]) => Object.assign(l, { members: (members.get(key) || []).slice().sort(compareStrings) }));
    return out.sort((a, b) => compareStrings(a.ext, b.ext) || compareStrings(a.id, b.id));
  }

  // forks returns the address of each live fork of a set of state tips, in the order of the tips: the first line of the message of a fork tip with no outer spaces; a tombstone is no fork, an address whose identity (normalizeURL) is empty is skipped, and of two addresses with one identity the first stays.
  function forks(tips) {
    const out = [], seen = new Set();
    for (const tip of tips || []) {
      if (stateRef(tip.ref).kind !== "fork") continue;
      const address = goTrim(goTrim(tip.message).split("\n")[0]);
      const identity = normalizeURL(address);
      if (identity && !seen.has(identity)) { seen.add(identity); out.push(address); }
    }
    return out;
  }

  // SEARCH_KEYS maps each prefix of a search filter to its key; a prefix is compared in its case.
  const SEARCH_KEYS = Object.freeze({ author: "author", repo: "repo", repository: "repo", type: "type", hash: "hash", commit: "hash", list: "list", after: "after", before: "before", assignee: "assignee", reviewer: "reviewer", label: "label", labels: "label", state: "state" });

  // parseSearch returns the tokens of a search query, split at each space character of Go's unicode.IsSpace: a token <prefix>:<value> with a value is a filter of the key of its prefix, a token @<name> is a filter of the key @, and each other token is a term; an after: or before: filter whose value is no date gives no bound. A quote and a minus are text.
  function parseSearch(query) {
    const q = { tokens: [], after: "", before: "" };
    for (const text of String(query == null ? "" : query).split(GO_SPLIT_RE)) {
      if (!text) continue;
      const token = { text, key: "", value: "" };
      const cut = text.indexOf(":");
      const prefix = cut < 0 ? "" : text.slice(0, cut), value = cut < 0 ? "" : text.slice(cut + 1);
      if (cut >= 0 && value && Object.prototype.hasOwnProperty.call(SEARCH_KEYS, prefix)) { token.key = SEARCH_KEYS[prefix]; token.value = value; }
      else if (text.length > 1 && text[0] === "@") { token.key = "@"; token.value = text.slice(1); }
      if (token.key === "after" && dueDate(token.value)) q.after = token.value;
      if (token.key === "before" && dueDate(token.value)) q.before = token.value;
      q.tokens.push(token);
    }
    return q;
  }

  // WORD_RE matches a letter or a number, MARK_RE a mark of U+0300 to U+036F, MARKS_RE each such mark.
  const WORD_RE = /[\p{L}\p{N}]/u, MARK_RE = /^[\u0300-\u036f]$/, MARKS_RE = /[\u0300-\u036f]/g;

  // searchWords returns the words of a text by the rule of the search index: a run of letters and numbers, each code point in lower case and the final sigma as the sigma; a mark of U+0300 to U+036F is dropped and does not end a word, and each other character ends a word.
  function searchWords(text) {
    const s = String(text == null ? "" : text), words = [];
    let word = "";
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      // An ASCII character takes a short path: a letter or a digit is a word character, and A to Z go to lower case.
      if (c < 128) {
        if ((c >= 97 && c <= 122) || (c >= 48 && c <= 57)) word += s[i];
        else if (c >= 65 && c <= 90) word += String.fromCharCode(c + 32);
        else if (word) { words.push(word); word = ""; }
        continue;
      }
      const cp = String.fromCodePoint(s.codePointAt(i));
      i += cp.length - 1;
      if (MARK_RE.test(cp)) continue;
      if (WORD_RE.test(cp)) word += cp.toLowerCase().replace(MARKS_RE, "").replace("\u03c2", "\u03c3");
      else if (word) { words.push(word); word = ""; }
    }
    if (word) words.push(word);
    return words;
  }

  // hasPhrase tells if the words of a column hold the words of a phrase as adjacent words in order, the last one as the start of a word.
  function hasPhrase(column, phrase) {
    const last = phrase.length - 1;
    for (let i = 0; i + last < column.length; i++) {
      let k = 0;
      while (k < last && column[i + k] === phrase[k]) k++;
      if (k === last && column[i + last].startsWith(phrase[last])) return true;
    }
    return false;
  }

  // matchWords tells if each word of a query, split at each space character of Go's unicode.IsSpace, matches in one column: the column has the words of the query word (searchWords) as adjacent words in order, the last one as the start of a word; a query word with no word is ignored, and a query with no word matches nothing.
  function matchWords(query, columns) {
    const words = (columns || []).map(searchWords);
    let matched = false;
    for (const part of String(query == null ? "" : query).split(GO_SPLIT_RE)) {
      const phrase = searchWords(part);
      if (!phrase.length) continue;
      if (!words.some((column) => hasPhrase(column, phrase))) return false;
      matched = true;
    }
    return matched;
  }

  // isKeyStart tells if a code unit is in [a-zA-Z_], the first character of a key of the field pattern of protocol.ParseHeader.
  function isKeyStart(c) { return (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || c === 95; }

  // isKeyChar tells if a code unit is in [a-zA-Z0-9_:-], a later character of a key.
  function isKeyChar(c) { return isKeyStart(c) || (c >= 48 && c <= 58) || c === 45; }

  // fieldPairs returns each key="value" of a trailer line as the Go pattern ([a-zA-Z_][a-zA-Z0-9_:-]*)="([^"]*)" finds them, in a time linear in the length.
  function fieldPairs(line) {
    const out = [];
    let i = 0;
    while (i < line.length) {
      if (!isKeyStart(line.charCodeAt(i))) { i++; continue; }
      let j = i + 1;
      while (j < line.length && isKeyChar(line.charCodeAt(j))) j++;
      if (!line.startsWith("=\"", j)) { i = j; continue; }
      const close = line.indexOf("\"", j + 2);
      if (close < 0) break;
      out.push([line.slice(i, j), line.slice(j + 2, close)]);
      i = close + 1;
    }
    return out;
  }

  // trailerFields splits the fields of a trailer line into the required keys and the other fields as a map; of two equal keys the last wins, and a key named __proto__ is a field.
  function trailerFields(line, required) {
    const named = {}, rest = [];
    for (const [key, value] of fieldPairs(line)) {
      if (required.includes(key)) named[key] = value;
      else rest.push([key, value]);
    }
    return { named, fields: Object.fromEntries(rest) };
  }

  // parseHeader reads a GitMsg header line as protocol.ParseHeader does; null with no ext or no v.
  function parseHeader(line) {
    if (!line.startsWith("GitMsg: ")) return null;
    const { named, fields } = trailerFields(line.slice(8), ["ext", "v"]);
    return named.ext && named.v ? { Ext: named.ext, V: named.v, Fields: fields } : null;
  }

  // parseRefSection reads a GitMsg-Ref line and its continuation lines as protocol.ParseRefSection does; null when ext, ref, v, author, email or time is empty.
  function parseRefSection(lines) {
    const { named: n, fields } = trailerFields(lines[0].slice(12), ["ext", "ref", "v", "author", "email", "time"]);
    if (!n.ext || !n.ref || !n.v || !n.author || !n.email || !n.time) return null;
    const metadata = lines.length > 1 ? goTrim(lines.slice(1).map((l) => (l.startsWith(" ") ? l.slice(1) : l)).join("\n")) : "";
    return { Ext: n.ext, Ref: n.ref, V: n.v, Author: n.author, Email: n.email, Time: n.time, Fields: fields, Metadata: metadata };
  }

  // headerStart returns the index of the header line of a message: 0 when the message starts with "GitMsg: ", else after the first newline that "GitMsg: " follows; -1 for none.
  function headerStart(message) {
    if (message.startsWith("GitMsg: ")) return 0;
    const i = message.indexOf("\nGitMsg: ");
    return i < 0 ? -1 : i + 1;
  }

  // messageHeader returns the header of a message as parseMessage reads it, and reads no section; null when the first header line is no header.
  function messageHeader(message) {
    const s = String(message == null ? "" : message);
    const at = headerStart(s);
    if (at < 0) return null;
    const end = s.indexOf("\n", at);
    return parseHeader(end < 0 ? s.slice(at) : s.slice(at, end));
  }

  // parseMessage reads a message as protocol.ParseMessage does: the content before the header with no outer space, the header, and each complete GitMsg-Ref section after it with its continuation lines; null when the first header line is no header.
  function parseMessage(message) {
    const s = String(message == null ? "" : message);
    const header = messageHeader(s);
    if (!header) return null;
    const at = headerStart(s);
    const lines = s.slice(at).split("\n");
    const sections = [];
    for (const line of lines.slice(1)) {
      if (line.startsWith("GitMsg-Ref: ")) sections.push([line]);
      else if (line.startsWith(" ") && sections.length) sections[sections.length - 1].push(line);
    }
    return { Content: at > 0 ? goTrim(s.slice(0, at)) : "", Header: header, References: sections.map(parseRefSection).filter(Boolean) };
  }

  // extractCleanContent returns the text of a message before its first header line, with no carriage return and no outer space, as protocol.ExtractCleanContent does.
  function extractCleanContent(message) {
    const s = String(message == null ? "" : message);
    const at = headerStart(s);
    return goTrim((at < 0 ? s : s.slice(0, at)).replace(/\r/g, ""));
  }

  // unquoteContent returns the quoted text of the metadata of a section as protocol.UnquoteContent does: each line that starts with >, without the > and one space after it; each other line is left out.
  function unquoteContent(metadata) {
    if (!metadata) return "";
    return metadata.split("\n").filter((l) => l.startsWith(">")).map((l) => (l.startsWith("> ") ? l.slice(2) : l.slice(1))).join("\n");
  }

  // TRAILER_RE matches one git trailer line of protocol.ExtractTrailers: a key, a colon, one or more of tab, newline, form feed, carriage return or space, and a value.
  const TRAILER_RE = /^(Fixes|Closes|Resolves|Implements|Refs):[\t\n\f\r ]+([^\n]+)$/;

  // splitTrailers returns the git trailers of the footer of a message, the lines after its last blank line, as protocol.ExtractTrailers reads them, and the text with each trailer line taken out.
  function splitTrailers(message) {
    const s = String(message == null ? "" : message);
    let end = s.length;
    while (end > 0 && " \t\r\n".includes(s[end - 1])) end--;
    const lines = s.slice(0, end).split("\n");
    let blank = -1;
    for (let i = lines.length - 1; i >= 0; i--) if (goTrim(lines[i]) === "") { blank = i; break; }
    if (blank < 0 || blank >= lines.length - 1) return { text: s, trailers: [] };
    const trailers = [], rest = [];
    for (const line of lines.slice(blank + 1)) {
      const m = TRAILER_RE.exec(line);
      if (m) trailers.push({ key: m[1], value: goTrim(m[2]) }); else rest.push(line);
    }
    if (!trailers.length) return { text: s, trailers: [] };
    return { text: lines.slice(0, blank).concat(rest.length ? [""].concat(rest) : []).join("\n"), trailers };
  }

  // extractTrailers returns the git trailers of the footer of a message as protocol.ExtractTrailers does, each as key and value.
  function extractTrailers(message) { return splitTrailers(message).trailers; }

  const GSR = { withoutUserInformation, fixedFields, laterVersion, personKey, samePerson, hasPerson, isVerdict, latestVerdicts, action, actions, historyLabels, refTarget, refKey, branchTarget, branchLabel, fields, items, displayAuthor, displayTime, actor, parseTime, adopted, refSection, editor, marks, defaultType, labels,
    threadMaxDepth, threads, interactionCounts, orderThread, timeline, mergeIndex, mergeCandidates,
    isCanceled, itemState, isOpen, hierarchy, links, linkFields, members, labelValue, dueDate, overdue, frameworks, resolveBoard, boardColumn, swimlaneFields, laneValue, laneOrder,
    refTargets, canReview, reviewSummary, isDraft, pullRequestRef, feedback, anchor, diffLineKeys, suggestion,
    compareStrings, itemType, versionOf, versionLabel, latestRelease, assetURL, tagBase, compareTags, tagOrder, expired, stateRef, stateLive, lists, forks, parseSearch, searchWords, matchWords,
    parseMessage, messageHeader, extractCleanContent, unquoteContent, splitTrailers, extractTrailers };
  root.GSR = GSR;
  if (typeof module !== "undefined" && module.exports) module.exports = GSR;
})();
