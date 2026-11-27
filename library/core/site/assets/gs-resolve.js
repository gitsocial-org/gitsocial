// gs-resolve.js - the read rules as pure functions on the GSR namespace, with the names of the functions of core/resolve

(function () {
  const root = (typeof globalThis !== "undefined") ? globalThis : this;

  // fixedFields are the header fields of a message that take the value of its first version.
  const fixedFields = Object.freeze(["type", "adopts", "original", "reply-to", "pull-request", "origin-author-email", "origin-author-name", "origin-platform", "origin-time", "origin-url"]);

  // laterVersion tells if version a is later than version b: the later time, then the higher hash.
  function laterVersion(aTime, aHash, bTime, bHash) {
    const ta = aTime || 0, tb = bTime || 0;
    return ta !== tb ? ta > tb : (aHash || "") > (bHash || "");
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

  // editTarget returns the 12-character hash of the original that an edits reference names when the edit counts: a relative commit reference, or one whose repository part normalizes to the identity of repoURL and not to ""; the branch after @ is an address and is not read.
  function editTarget(ref, repoURL) {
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
        const target = editTarget(f.edits, repoURL);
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

  const GSR = { fixedFields, laterVersion, reviewerKey, latestVerdicts, action, actions, editTarget, fields, items, displayAuthor, displayTime, parseTime, adopted, editor, defaultType, labels };
  root.GSR = GSR;
  if (typeof module !== "undefined" && module.exports) module.exports = GSR;
})();
