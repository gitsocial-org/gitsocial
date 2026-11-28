// gs-resolve.js - the read rules as pure functions on the GSR namespace, with the names of the functions of core/resolve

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

  // reviewerKey is the key of a reviewer: the email in lower case with no outer spaces.
  function reviewerKey(email) { return (email || "").trim().toLowerCase(); }

  // latestVerdicts maps each reviewer key to the item of the latest review; verdict reads the email, state, time and hash of an item, and the caller passes no retracted review.
  function latestVerdicts(items, verdict) {
    const latest = new Map();
    const times = new Map();
    for (const item of items || []) {
      const v = verdict(item);
      if (v.state !== "approved" && v.state !== "changes-requested") continue;
      const key = reviewerKey(v.email);
      const prev = times.get(key);
      if (!prev || laterVersion(v.time, v.hash, prev.time, prev.hash)) { latest.set(key, item); times.set(key, v); }
    }
    return latest;
  }

  // splitCSV splits a comma-separated list into its entries with no outer spaces, and drops an empty entry.
  function splitCSV(list) { return (list || "").split(",").map((e) => e.trim()).filter(Boolean); }

  // gainsEmail tells if a comma-separated email list has an entry, compared with no case, that the list before it does not have.
  function gainsEmail(prev, cur) {
    const before = splitCSV(prev).map((e) => e.toLowerCase());
    return splitCSV(cur).some((e) => !before.includes(e.toLowerCase()));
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

  // trimRepoSuffixes drops trailing whitespace, slashes and .git suffixes until none is left.
  function trimRepoSuffixes(path) {
    for (;;) {
      let trimmed = path.replace(/\s+$/u, "").replace(/\/+$/, "");
      if (trimmed.endsWith(".git")) trimmed = trimmed.slice(0, -4);
      if (trimmed === path) return path;
      path = trimmed;
    }
  }

  // normalizeURL returns the identity of a repository URL as protocol.NormalizeURL does.
  function normalizeURL(raw) {
    if (!raw) return "";
    let url = raw.trim();
    if (url.toLowerCase().startsWith("s3://")) {
      const m = /^s3:\/\/([^/?#]*)([^?#]*)/i.exec(url);
      const host = (m && m[1].toLowerCase()) || "";
      if (!/[.:]/.test(host) || host.split(":")[0].split(".").some((label) => !label)) return "";
      const trail = m[2].replace(/^[\s/]+|[\s/]+$/gu, "");
      return "s3://" + host + (trail ? "/" + trail : "");
    }
    if (url.startsWith("git@")) url = url.replace(/^git@([^:]+):([^/]+)\/(.+)/, "https://$1/$2/$3");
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
    const s = ref || "";
    const cut = s.indexOf("#");
    if (cut < 0 || !s.startsWith("commit:", cut + 1)) return "";
    const hash = s.slice(cut + 8).split("@")[0];
    if (!/^[0-9a-f]{12,}$/.test(hash)) return "";
    const repo = s.slice(0, cut);
    if (repo) {
      const own = normalizeURL(repoURL);
      if (!own || normalizeURL(repo) !== own) return "";
    }
    return hash.slice(0, 12);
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

  // adopted returns the GitMsg-Ref that the adopts field of a message names, the original of an adopted copy; a reference with no ext, v, author, email or time is no reference (GITMSG.md 1.3), and null when none is named.
  function adopted(fields, refs) {
    const adopts = (fields || {}).adopts;
    if (!adopts) return null;
    return (refs || []).find((r) => r.ref === adopts && r.ext && r.v && r.author && r.email && r.time) || null;
  }

  // editor returns the display author of the latest version when its email differs from that of the first version, compared with no case and no outer spaces; null when they are the same.
  function editor(first, latest) {
    const shown = displayAuthor(latest);
    return shown.email.trim().toLowerCase() === displayAuthor(first).email.trim().toLowerCase() ? null : shown;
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

  // mergeHidesClose tells if a merge hides the close of the item of hash: the same display email, the close at most 60 seconds after the merge and not before it, and a closes reference of the merge that names the item.
  function mergeHidesClose(closed, merged, hash, repoURL) {
    if (displayAuthor(closed).email !== displayAuthor(merged).email) return false;
    const gap = displayTime(closed) - displayTime(merged);
    if (gap < 0 || gap > 60) return false;
    return String((merged.fields || {}).closes || "").split(",").some((ref) => refTarget(ref.trim(), repoURL) === hash);
  }

  // timeline returns the entries of the timeline in the order of the items: each item that is not retracted at its first version, and each later version of it that has an action; a closed entry is hidden when a merge hides it.
  function timeline(entries, list, repoURL) {
    list = list || [];
    const merges = [];
    for (const it of list) it.versions.forEach((v, k) => { if (it.actions[k] === "merged") merges.push(entries[v]); });
    const out = [];
    list.forEach((it, i) => {
      if (it.retracted) return;
      const hash = entryKey(entries[it.versions[0]]);
      it.versions.forEach((v, k) => {
        const act = it.actions[k] || "";
        if (k > 0 && !act) return;
        if (act === "closed" && merges.some((m) => mergeHidesClose(entries[v], m, hash, repoURL))) return;
        out.push({ item: i, version: k, action: act });
      });
    });
    return out;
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

  // linkKeys returns the target of each reference of a link field that names a commit: its refTarget hash, else the reference as written.
  function linkKeys(value, repoURL) { return splitCSV(value).filter((ref) => commitValue(ref)).map((ref) => refTarget(ref, repoURL) || ref); }

  // links returns the links of each pm item (GITPM.md 1.6): the targets its own fields name, then the inverse of the links of each other pm item that is not retracted: a blocks link gives blocked-by, a blocked-by link gives blocks, and related goes both ways; each target once.
  function links(entries, list, repoURL) {
    list = list || [];
    const byKey = new Map(list.map((it, i) => [entryKey(entries[it.versions[0]]), i]));
    const out = list.map((it) => {
      const f = it.fields || {};
      return pmType(entries, it) ? { blocks: linkKeys(f.blocks, repoURL), blockedBy: linkKeys(f["blocked-by"], repoURL), related: linkKeys(f.related, repoURL) } : { blocks: [], blockedBy: [], related: [] };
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

  // laneValue returns the lane of an issue for a lane field: its first assignee, the name of its display author else the email, or the value of its first label of the scope priority or kind; "" for none.
  function laneValue(f, author, field) {
    if (field === "assignees") return splitCSV((f || {}).assignees)[0] || "";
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

  const GSR = { fixedFields, laterVersion, reviewerKey, latestVerdicts, action, actions, refTarget, fields, items, displayAuthor, displayTime, parseTime, adopted, editor, defaultType, labels,
    threadMaxDepth, threads, interactionCounts, orderThread, timeline,
    isCanceled, itemState, isOpen, hierarchy, links, members, labelValue, dueDate, overdue, frameworks, resolveBoard, boardColumn, swimlaneFields, laneValue, laneOrder };
  root.GSR = GSR;
  if (typeof module !== "undefined" && module.exports) module.exports = GSR;
})();
