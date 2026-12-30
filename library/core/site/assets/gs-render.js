// gs-render.js - DOM rendering: el and the sanitizer, markdown, cards, views and icon builders on the GS namespace

if (typeof module !== "undefined" && module.exports) require("./gs-core.js");
(function () {
  const root = (typeof globalThis !== "undefined") ? globalThis : (typeof window !== "undefined" ? window : this);
  const NS = root.GS || (root.GS = {});
  const GSR = root.GSR;
  const { COMMIT_VIEW, CONCURRENCY, DETAIL_WALK_CAP, activityBuckets, anchorFeedback, buildBoard, buildHunks, buildIssueHierarchy, commitRef, compareRef, fileRef, decodePart, resolveCompareRef, commitTree, diffLines, diffTrees, authorLabel, effectiveAuthor, effectiveAuthorEmail, commitCheck, forgeCheck, resolveEntry, withoutBadge, embeddedRefs, subjectText, feedbackVerdict, feedbackAnchorLabel, fileDiff, findItemDeep, findForkPull, hydrateForkPull, headFor, flattenThread, getObject, getContentObject, getTree, groupPM, groupThread, hasItemPage, isComment, headBranchName, hunkLineKeys, hydrateItems, iconColorClass, iconName, intraLine, isBinary, isLFSPointer, isBodyOnly, facetType, laneType, isMarkdownPath, isMDXPath, stripMDX, stripFrontMatter, itemSubject, stripLinkRefDefs, listBranches, listTags, orderedTags, parseTagger, peelTag, tagsByCommit, listMemberRef, loadTagRange, tagRangeWindow, tagRangeFiles, loadAnalyticsData, loadSiteStats, loadBranchLogWindow, loadCommitsPage, loadCompareCommitsWindow, loadGraphWindow, assignGraphLanes, loadExtConfig, loadExtItemsAll, loadForks, loadForkPulls, loadListDetail, loadListsSummary, loadSearchWindow, manifestFor, loadSiteConfig, loadSiteCustomization, HEX_RE, siteFaviconHref, AVATARS_DIR, avatarKey, countsFor, fullSearchBytes, resolveMergeBase, prSide, parseCommit, parseInline, parseMarkdown, parentRef, parentQuote, pmLinkHeaders, pmProgress, prFeedback, feedbackPullRequest, quotedRefFor, refBranch, refRepoUrl, refTip, releaseAssets, itemBodyBlocks, HOME_ROWS, compactCount, loadNavCounts, loadFilePages, filePageHref, headSubject, releaseVersionChip, pageHeadChips, rowHeadChips, itemChips, refExt, relationChips, indexSubject, indexType, chipClass, chipLead, chipText, HEADER_REF_RE, searchHref, chipStateClass, resolveAncestors, resolvePath, resolveShortSha, reviewSummary, reviewTrusted, searchItemsFaceted, stateCounts, typeGlyph, topItemAuthors, walkHistory, parseRoute, SWIMLANE_LABELS, swimlaneOrder, groupBySwimlane, swimlaneLabel } = NS;

  // listLink links a detail page to the list its item lives in, named, as the pre-rendered pages do in their footer; the browser's own Back is the return trip.
  function listLink(tab) {
    return el("a", { class: "back", href: tab === "issues" ? issuesRoute() : "#/" + tab }, ["← " + LIST_HEADINGS[tab]]);
  }

  // ISSUES_VIEW_KEY is the localStorage key of the issue view that the List and Board buttons keep: list or board.
  const ISSUES_VIEW_KEY = "issues-view";

  // issuesRoute gives the route of the kept issue view: the board after a choice of Board, else the list, also when the storage refuses.
  function issuesRoute() {
    try { return localStorage.getItem(ISSUES_VIEW_KEY) === "board" ? "#/board" : "#/issues"; } catch (e) { return "#/issues"; }
  }

  // applyIssuesView points the Issues link of the sidebar at the kept issue view.
  function applyIssuesView() {
    if (typeof document === "undefined" || !document.querySelectorAll) return;
    for (const a of document.querySelectorAll("#nav a[data-nav]")) if (a.getAttribute("data-nav") === "issues") a.setAttribute("href", issuesRoute());
  }

  // switchFocus tells the next issuesSwitch to take the focus, because a click replaces the button that had it.
  let switchFocus = false;

  // issuesSwitch renders the List and Board buttons of the issue heading; a click keeps the choice and opens its view.
  function issuesSwitch(current) {
    const views = [["list", "List", "#/issues"], ["board", "Board", "#/board"]];
    const takeFocus = switchFocus;
    switchFocus = false;
    return el("div", { class: "view-modes heading-modes", role: "group", "aria-label": "View" }, views.map(([key, label, route]) => {
      const btn = el("button", { class: "view-toggle" + (key === current ? " active" : ""), type: "button", "aria-pressed": key === current ? "true" : "false" }, [label]);
      btn.addEventListener("click", () => {
        try { localStorage.setItem(ISSUES_VIEW_KEY, key); } catch (e) { /* private mode */ }
        applyIssuesView();
        switchFocus = key !== current;
        location.hash = route;
      });
      if (takeFocus && key === current) setTimeout(() => btn.focus({ preventScroll: true }), 0);
      return btn;
    }));
  }

  // ---- Rendering (browser only; never invoked from Node) ----

  // relTime formats a unix timestamp as a coarse "N ago" string.
  function relTime(unixSeconds) {
    const diff = Date.now() / 1000 - unixSeconds;
    const units = [["y", 31536000], ["mo", 2592000], ["d", 86400], ["h", 3600], ["m", 60]];
    for (const [label, secs] of units) {
      const n = Math.floor(diff / secs);
      if (n >= 1) return n + label + " ago";
    }
    return "just now";
  }

  // tzAbbrev returns the reader's short timezone name, or a UTC offset when Intl is unavailable.
  function tzAbbrev(d) {
    try {
      const parts = new Intl.DateTimeFormat(undefined, { timeZoneName: "short" }).formatToParts(d);
      const tz = parts.find((x) => x.type === "timeZoneName");
      if (tz && tz.value) return tz.value;
    } catch (e) { /* Intl unavailable: fall back to numeric offset */ }
    const off = -d.getTimezoneOffset();
    const sign = off >= 0 ? "+" : "-";
    const abs = Math.abs(off);
    const p = (n) => String(n).padStart(2, "0");
    return "UTC" + sign + p(Math.floor(abs / 60)) + ":" + p(abs % 60);
  }

  // preciseTime formats a unix timestamp as a local "YYYY-MM-DD HH:MM TZ" string.
  function preciseTime(unixSeconds) {
    const d = new Date(unixSeconds * 1000);
    if (isNaN(d.getTime())) return "";
    const p = (n) => String(n).padStart(2, "0");
    const stamp = d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes());
    return stamp + " " + tzAbbrev(d);
  }

  // timeEl returns a relative-time span with the precise local time as its title.
  function timeEl(unixSeconds) {
    return el("span", { class: "reltime", title: preciseTime(unixSeconds) }, [relTime(unixSeconds)]);
  }

  // authorAttrs returns an author bit's attributes: the class, and the email as the title when it differs from the label.
  function authorAttrs(label, email) {
    const attrs = { class: "author" };
    if (email && email !== label) attrs.title = email;
    return attrs;
  }

  // authorSpan returns the plain author span, for a bit inside another link (sitePageAuthorBit).
  function authorSpan(name, email) {
    const label = authorLabel(name, email);
    return el("span", authorAttrs(label, email), [label]);
  }

  // authorEl returns the author linked to the author search when the email is known, else the plain span (sitePageAuthorLink).
  function authorEl(name, email) {
    if (!email) return authorSpan(name, email);
    const label = authorLabel(name, email);
    return el("a", Object.assign(authorAttrs(label, email), { href: searchHref("author", email) }), [label]);
  }

  // authorLine builds the one author line: the author ({name, email, plain, check, forge}) with the mark of its check, else the gray mark of its forge check, or none, then each bit after " · " or after its own sep, as the bits of site_pages_html.go; box is the container, a span.meta by default, and page the route the mark links, none for a plain mark.
  function authorLine(author, bits, box, page) {
    const line = box || el("span", { class: "meta" }, []);
    let first = !author;
    if (author) line.append(author.plain ? authorSpan(author.name, author.email) : authorEl(author.name, author.email));
    const mark = author ? markEl(author.check, author.email, page) || markEl(author.forge, "", page) : null;
    if (mark) line.append(" ", mark);
    for (const b of bits) {
      if (!b) continue;
      const sep = b.sep === undefined ? " · " : b.sep;
      if (!first && sep) line.append(sep);
      line.append(b.node === undefined ? b : b.node);
      first = false;
    }
    return line;
  }

  // markStatement gives the statement of a check with no glyph, the title and the label of its mark and the text of its row; a check with no email is that of the forge, which names no person.
  function markStatement(check) {
    const checked = " Checked by " + (check.by || "the pusher") + " on " + check.on + ".";
    if (!check.email) return "Signed by " + check.host + "." + checked;
    const address = check.email.trim();
    const host = check.source === "dns" ? address.slice(address.lastIndexOf("@") + 1) : check.host;
    return "Signed by " + address + " with a key from " + host + "." + checked;
  }

  // markEl gives the mark of a check after the name of the person with the email, or the gray mark of a check with no email for no email: the glyph with its statement as the title and the label, a link to page, or a plain glyph with no page; null when the email is not the person of the record.
  function markEl(check, email, page) {
    const forge = !!check && !check.email && !email;
    if (!check || (!forge && !GSR.samePerson(email, check.email))) return null;
    const statement = markStatement(check);
    const cls = forge ? "mark mark-forge" : "mark";
    const attrs = page ? { class: cls, href: page } : { class: cls, role: "img" };
    return el(page ? "a" : "span", Object.assign(attrs, { title: statement, "aria-label": statement }), ["\u26bf"]);
  }

  // markRows gives the row of each mark that shows, {check, email} each, as the item page and the commit page show them after their definition rows.
  function markRows(shown) {
    const rows = [];
    for (const m of shown) {
      const mark = markEl(m.check, m.email);
      if (mark) rows.push(el("div", { class: "meta mark-row" }, [mark, " " + markStatement(m.check)]));
    }
    return rows;
  }

  // AVATAR_HUES is the count of avatar hue classes, av-0 to av-11 (siteAvatarHues).
  const AVATAR_HUES = 12;

  // avatarInitials gives the first code point of the first two words of the name, else of the email's local part, else "?" (siteAvatarInitials).
  function avatarInitials(name, email) {
    const letter = (word) => Array.from(word)[0].toUpperCase();
    // A login shown as @login gives its letter, not the @.
    const words = (name || "").trim().replace(/^@/, "").split(/\s+/).filter(Boolean).slice(0, 2);
    if (words.length) return words.map(letter).join("");
    const local = (email || "").trim().split("@")[0];
    return local ? letter(local) : "?";
  }

  // avatarHue returns FNV-1a 32 of the key of the person of the email (GSR.personKey), else of the lowercase name, modulo AVATAR_HUES (siteAvatarHue).
  function avatarHue(name, email) {
    const key = GSR.personKey(email) || (name || "").trim().toLowerCase();
    let hash = 0x811c9dc5;
    for (const byte of new TextEncoder().encode(key)) hash = Math.imul(hash ^ byte, 0x01000193) >>> 0;
    return hash % AVATAR_HUES;
  }

  // avatarKeys is the set of avatar keys the bucket holds a picture for, and avatarBase the base their src joins; set once at boot.
  let avatarKeys = new Set(), avatarBase = "";

  // setAvatarKeys sets the avatar keys of the manifest and the base a picture src joins (sitePageSiteWithAvatars).
  function setAvatarKeys(keys, base) {
    avatarKeys = keys instanceof Set ? keys : new Set();
    avatarBase = base || "";
  }

  // authorAvatar returns an author's initials circle, its hue class from the email, its picture when the manifest holds the avatar key of the email (sitePageAvatar).
  function authorAvatar(name, email) {
    const initials = avatarInitials(name, email);
    const key = avatarKeys.size ? avatarKey(email) : "";
    const src = key && avatarKeys.has(key) ? avatarBase + AVATARS_DIR + key : "";
    return el("span", { class: "avatar av-" + avatarHue(name, email), title: authorLabel(name, email) }, [src ? el("img", { src, alt: initials, loading: "lazy" }) : initials]);
  }

  // itemAvatar returns the avatar of an item's author, the name and email of its author line; the "unknown" of a nameless author gives no initials, as on the page.
  function itemAvatar(item) {
    const name = item.author || item.commit.authorName;
    return authorAvatar(name === "unknown" ? "" : name, effectiveAuthorEmail(item.commit, item.header));
  }

  // editedBit returns the meta row's edited marker, the edit's precise time in its title, with the mark of the check of the editor, a link to page when it is given.
  function editedBit(editorName, when, editorEmail, check, page) {
    const mark = editorName ? markEl(check, editorEmail, page) : null;
    return el("span", { class: "edited", title: preciseTime(when) }, [editorName ? "edited by " + editorName : "edited"].concat(mark ? [" ", mark] : []));
  }

  // adopterBit gives the bit of the person who adopted a copy, the git author of its first commit, with the mark of its check, a link to page when it is given; null with no mark.
  function adopterBit(check, first, page) {
    const name = authorLabel(first && first.authorName, first && first.authorEmail);
    const mark = markEl(check, first && first.authorEmail, page);
    return mark ? { sep: " ", node: el("span", { class: "adopted" }, ["by " + name, " ", mark]) } : null;
  }

  // commitAuthor gives a commit's author for its author line: origin provenance first, then the git author, never the committer, with the check of its commit.
  function commitAuthor(c) {
    const header = (c && c.gitmsg) || null;
    return { name: effectiveAuthor(c, header), email: effectiveAuthorEmail(c, header), check: commitCheck(c) };
  }

  // forgeAuthor gives the author of commitAuthor with the check of the forge that signed the commit, for the author line of the commit card, the graph row and the commit page.
  function forgeAuthor(c) {
    return Object.assign({}, commitAuthor(c), { forge: forgeCheck(c) });
  }

  // el creates an element with attributes and appended children.
  function el(tag, attrs, children) {
    const node = document.createElement(tag);
    if (attrs) for (const k in attrs) {
      if (k === "class") node.className = attrs[k];
      else node.setAttribute(k, attrs[k]);
    }
    for (const c of children || []) node.append(c);
    return node;
  }

  // gsIcons returns the vendored icon set, or null when icons.js is absent.
  function gsIcons() {
    if (typeof window !== "undefined" && window.GSIcons) return window.GSIcons;
    if (typeof GSIcons !== "undefined") return GSIcons;
    return null;
  }

  const iconTemplates = new Map();
  // iconTemplate parses a vendored SVG once through DOMParser and caches the node; null when unknown.
  function iconTemplate(key) {
    if (iconTemplates.has(key)) return iconTemplates.get(key);
    const set = gsIcons();
    const str = set && set[key];
    let node = null;
    if (str) {
      try {
        const body = new DOMParser().parseFromString(str, "text/html").body;
        const svgs = body && body.querySelectorAll ? body.querySelectorAll("svg") : [];
        node = svgs && svgs.length ? svgs[0] : null;
      } catch (e) { node = null; }
    }
    iconTemplates.set(key, node);
    return node;
  }

  // iconEl clones a cached icon template into a themed span, or null so callers fall back to text.
  function iconEl(key, cls) {
    const tpl = iconTemplate(key);
    if (!tpl) return null;
    const svg = tpl.cloneNode(true);
    if (svg.setAttribute) svg.setAttribute("aria-hidden", "true");
    const color = iconColorClass(key);
    return el("span", { class: "gs-icon" + (cls ? " " + cls : "") + (color ? " " + color : "") }, [svg]);
  }

  // icon resolves a filename/kind to its key then builds the element (or null).
  function icon(name, kind, cls) { return iconEl(iconName(name, kind), cls); }

  // spinner returns the site's one loading icon, announced to screen readers.
  function spinner() {
    return el("span", { class: "spinner", role: "status", "aria-label": "Loading" }, []);
  }

  // busyButton disables a button behind a spinner, pinning its width; the returned restore puts the label back.
  function busyButton(btn, label) {
    const prev = btn.textContent;
    if (btn.getBoundingClientRect) {
      const w = btn.getBoundingClientRect().width;
      if (w) btn.style.minWidth = Math.ceil(w) + "px";
    }
    btn.disabled = true;
    btn.replaceChildren(spinner(), ...(label ? [" " + label] : []));
    return () => { btn.disabled = false; btn.style.minWidth = ""; btn.textContent = prev; };
  }

  // ---- Syntax highlighting via Prism (browser only, no innerHTML) ----

  // EXT_LANG maps a file extension to its Prism grammar; non-base grammars lazy-load from grammars/.
  const EXT_LANG = {
    go: "go", js: "javascript", mjs: "javascript", ts: "typescript",
    json: "json", yaml: "yaml", yml: "yaml", sh: "bash", bash: "bash",
    md: "markdown", html: "markup", htm: "markup", xml: "markup", css: "css",
    py: "python", pyi: "python", pyw: "python",
    rs: "rust", c: "c", h: "c",
    cpp: "cpp", cc: "cpp", cxx: "cpp", hpp: "cpp", hh: "cpp",
    java: "java", sql: "sql", rb: "ruby",
    kt: "kotlin", kts: "kotlin", swift: "swift",
    toml: "toml", php: "php", cs: "csharp",
    ini: "ini", proto: "protobuf", lua: "lua",
    jsx: "jsx", tsx: "tsx", scss: "scss", less: "less",
    m: "objectivec", mm: "objectivec",
    groovy: "groovy", gradle: "groovy", scala: "scala", sbt: "scala",
    dart: "dart", graphql: "graphql", gql: "graphql",
    ps1: "powershell", psm1: "powershell", psd1: "powershell",
    tf: "hcl", tfvars: "hcl", hcl: "hcl",
    ex: "elixir", exs: "elixir", mk: "makefile", cmake: "cmake",
    hs: "haskell", clj: "clojure", cljs: "clojure", cljc: "clojure", edn: "clojure",
    erl: "erlang", hrl: "erlang", pl: "perl", pm: "perl",
    r: "r", jl: "julia", ml: "ocaml", mli: "ocaml",
    fs: "fsharp", fsi: "fsharp", fsx: "fsharp",
    zig: "zig", nim: "nim", cr: "crystal", sol: "solidity",
    tex: "latex", sty: "latex", bat: "batch", cmd: "batch",
    vim: "vim", vue: "markup", svelte: "markup",
  };
  // BASENAME_LANG maps exact filenames to a grammar; consulted before EXT_LANG.
  const BASENAME_LANG = {
    Dockerfile: "docker", Makefile: "makefile", GNUmakefile: "makefile",
    makefile: "makefile", "CMakeLists.txt": "cmake", Jenkinsfile: "groovy",
    Gemfile: "ruby", Rakefile: "ruby", "nginx.conf": "nginx",
    ".vimrc": "vim", vimrc: "vim",
  };
  // FENCE_LANG maps a Markdown fence tag or alias to its Prism grammar.
  const FENCE_LANG = {
    go: "go", golang: "go", js: "javascript", javascript: "javascript",
    mjs: "javascript", jsx: "jsx", ts: "typescript", typescript: "typescript",
    tsx: "tsx", json: "json", yaml: "yaml", yml: "yaml", sh: "bash",
    bash: "bash", shell: "bash", zsh: "bash", console: "bash", md: "markdown",
    markdown: "markdown", html: "markup", htm: "markup", xml: "markup", css: "css", diff: "diff",
    py: "python", python: "python", rs: "rust", rust: "rust",
    c: "c", cpp: "cpp", "c++": "cpp", cxx: "cpp",
    java: "java", sql: "sql", rb: "ruby", ruby: "ruby",
    kt: "kotlin", kotlin: "kotlin", swift: "swift",
    toml: "toml", php: "php", cs: "csharp", csharp: "csharp", "c#": "csharp",
    ini: "ini", proto: "protobuf", protobuf: "protobuf", lua: "lua",
    docker: "docker", dockerfile: "docker",
    scss: "scss", less: "less", dart: "dart",
    objc: "objectivec", objectivec: "objectivec",
    groovy: "groovy", gradle: "groovy", scala: "scala",
    graphql: "graphql", gql: "graphql", hcl: "hcl", terraform: "hcl",
    powershell: "powershell", ps1: "powershell", elixir: "elixir",
    make: "makefile", makefile: "makefile", cmake: "cmake",
    haskell: "haskell", hs: "haskell", clojure: "clojure", clj: "clojure",
    erlang: "erlang", erl: "erlang", perl: "perl", pl: "perl",
    r: "r", julia: "julia", jl: "julia", ocaml: "ocaml", fsharp: "fsharp",
    zig: "zig", nim: "nim", crystal: "crystal",
    solidity: "solidity", sol: "solidity", nginx: "nginx",
    latex: "latex", tex: "latex", matlab: "matlab",
    batch: "batch", bat: "batch", cmd: "batch", vim: "vim",
    vue: "markup", svelte: "markup",
  };

  // BASE_GRAMMARS ship inside prism.js and are never fetched as a grammar file.
  const BASE_GRAMMARS = {
    markup: 1, css: 1, clike: 1, javascript: 1, typescript: 1, json: 1,
    yaml: 1, bash: 1, go: 1, markdown: 1, diff: 1,
  };
  // GRAMMAR_DEPS lists the lazy grammars each lazy grammar extends; dependencies load first.
  const GRAMMAR_DEPS = {
    cpp: ["c"], tsx: ["jsx"], objectivec: ["c"], scala: ["java"], crystal: ["ruby"],
  };

  let grammarBase = "";
  // setGrammarBase records the shell directory that prism.js and the grammars load from; "" disables the loader.
  function setGrammarBase(base) { grammarBase = base || ""; }

  // grammarState caches one load Promise per grammar name.
  const grammarState = new Map();

  // fetchAsset GETs a shell asset relative to grammarBase; null on any failure.
  async function fetchAsset(rel) {
    if (!grammarBase || typeof fetch !== "function") return null;
    try {
      const res = await fetch(grammarBase + rel);
      if (!res || !res.ok) return null;
      return await res.text();
    } catch (e) { return null; }
  }

  // fetchGrammarText GETs grammars/prism-<name>.js relative to grammarBase.
  function fetchGrammarText(name) { return fetchAsset("grammars/prism-" + name + ".js"); }

  // prismState caches the one-shot prism.js load.
  let prismState = null;

  // ensurePrism fetches and evaluates prism.js on demand; false when unavailable.
  function ensurePrism() {
    if (getPrism()) return Promise.resolve(true);
    if (prismState) return prismState;
    prismState = (async () => {
      const src = await fetchAsset("prism.js");
      if (src === null) return false;
      try {
        if (typeof window !== "undefined") {
          window.Prism = window.Prism || {};
          // Set before evaluation: prism-core reads Prism.manual as it initializes.
          window.Prism.manual = true;
        }
        // Evaluated rather than appended as a script tag.
        // eslint-disable-next-line no-new-func
        new Function(src)();
        // Bash colors any word on its fixed command lists, arguments too, so `config credentials set` lit `set`.
        const bash = window.Prism.languages && window.Prism.languages.bash;
        if (bash) { delete bash.function; delete bash.builtin; }
      } catch (e) { return false; }
      return !!getPrism();
    })();
    return prismState;
  }

  // prismPending holds upgrades waiting on prism.js itself, never on a lazy grammar; the reveal awaits them.
  const prismPending = new Set();

  // PRISM_DEADLINE_MS bounds every wait on the tokenizer; a stalled fetch degrades to plain text.
  const PRISM_DEADLINE_MS = 2000;

  // withPrismDeadline resolves when p settles or the deadline passes, and never rejects.
  function withPrismDeadline(p) {
    const done = Promise.resolve(p).then(() => undefined, () => undefined);
    if (typeof setTimeout !== "function") return done;
    return new Promise((resolve) => {
      const timer = setTimeout(resolve, PRISM_DEADLINE_MS);
      done.then(() => { clearTimeout(timer); resolve(); });
    });
  }

  // highlightsSettled resolves once every pending prism upgrade re-rendered or the deadline passed.
  function highlightsSettled() {
    if (!prismPending.size) return Promise.resolve();
    return withPrismDeadline(Promise.all(Array.from(prismPending)));
  }

  // prismUpgrade resolves true when highlighting for lang improved on the synchronous render.
  async function prismUpgrade(lang) {
    if (!lang) return false;
    const had = !!getPrism();
    if (!had && !(await ensurePrism())) return false;
    const P = getPrism();
    if (!P) return false;
    const loaded = () => !!(P.languages && P.languages[lang]);
    // Prism just arrived with a base grammar, so the plain render is stale.
    if (loaded()) return !had;
    // A base grammar that is somehow not registered has no file to fetch.
    if (BASE_GRAMMARS[lang]) return false;
    return await ensureGrammar(lang);
  }

  // trackUpgrade runs an upgrade and re-render, registering only the prism.js phase on prismPending.
  function trackUpgrade(lang, rerender) {
    const tracked = !getPrism();
    const done = prismUpgrade(lang).then((ok) => { if (ok) rerender(); }).catch(() => {});
    if (!tracked) return;
    const phase = (!lang || BASE_GRAMMARS[lang]) ? done : ensurePrism().then(() => undefined, () => undefined);
    prismPending.add(phase);
    phase.then(() => prismPending.delete(phase));
  }

  // evalGrammar runs a fetched grammar component with Prism in scope; true when the language registered.
  function evalGrammar(name, src) {
    const P = getPrism();
    if (!P || !src) return false;
    try {
      // eslint-disable-next-line no-new-func
      new Function("Prism", src)(P);
    } catch (e) { return false; }
    return !!(P.languages && P.languages[name]);
  }

  // ensureGrammar loads a grammar and its dependencies into Prism.languages, resolving whether it is available.
  function ensureGrammar(name) {
    const P = getPrism();
    if (!name || !P || (P.languages && P.languages[name])) return Promise.resolve(!!(P && P.languages && P.languages[name]));
    if (BASE_GRAMMARS[name]) return Promise.resolve(false);
    if (grammarState.has(name)) return grammarState.get(name);
    const load = (async () => {
      for (const dep of GRAMMAR_DEPS[name] || []) {
        if (!(await ensureGrammar(dep))) return false;
      }
      const src = await fetchGrammarText(name);
      if (src === null) return false;
      return evalGrammar(name, src);
    })();
    grammarState.set(name, load);
    return load;
  }

  // lazyHighlight renders now, then re-renders in place once the missing tokenizer or grammar loads.
  function lazyHighlight(parent, lang, render) {
    render();
    if (!lang || !parent) return;
    trackUpgrade(lang, () => { parent.replaceChildren(); render(); });
  }

  // langForPath returns the Prism grammar for a path; an exact basename wins over the extension.
  function langForPath(path) {
    const p = path || "";
    const base = p.slice(p.lastIndexOf("/") + 1);
    if (BASENAME_LANG[base]) return BASENAME_LANG[base];
    const dot = p.lastIndexOf(".");
    if (dot < 0) return null;
    return EXT_LANG[p.slice(dot + 1).toLowerCase()] || null;
  }

  // langForFence maps a Markdown fence's info string to a Prism grammar name.
  function langForFence(tag) {
    return FENCE_LANG[(tag || "").toLowerCase().split(/\s+/)[0]] || null;
  }

  // getPrism returns the loaded Prism global, or null.
  function getPrism() {
    if (typeof window !== "undefined" && window.Prism && window.Prism.tokenize) return window.Prism;
    if (typeof Prism !== "undefined" && Prism.tokenize) return Prism;
    return null;
  }

  // tokenLeaves flattens a Prism token stream into { text, cls } leaves.
  function tokenLeaves(tokens, cls, out) {
    out = out || [];
    for (const t of tokens) {
      if (typeof t === "string") { out.push({ text: t, cls }); continue; }
      const alias = t.alias ? " " + (Array.isArray(t.alias) ? t.alias.join(" ") : t.alias) : "";
      const tcls = (cls ? cls + " " : "") + "token " + t.type + alias;
      if (typeof t.content === "string") out.push({ text: t.content, cls: tcls });
      else if (Array.isArray(t.content)) tokenLeaves(t.content, tcls, out);
      else tokenLeaves([t.content], tcls, out);
    }
    return out;
  }

  // highlightNow appends highlighted DOM for code using only loaded grammars, else a text node.
  function highlightNow(parent, code, lang) {
    const P = getPrism();
    const grammar = P && lang && P.languages ? P.languages[lang] : null;
    if (!P || !grammar) { parent.append(document.createTextNode(code)); return parent; }
    let leaves;
    try { leaves = tokenLeaves(P.tokenize(code, grammar), ""); }
    catch { parent.append(document.createTextNode(code)); return parent; }
    for (const leaf of leaves) {
      if (leaf.cls) parent.append(el("span", { class: leaf.cls }, [leaf.text]));
      else parent.append(document.createTextNode(leaf.text));
    }
    return parent;
  }

  // highlightTo appends highlighted DOM for code, upgrading in place when the grammar loads.
  function highlightTo(parent, code, lang) {
    lazyHighlight(parent, lang, () => highlightNow(parent, code, lang));
    return parent;
  }

  // linesFor splits a tokenization into one { text, cls } segment array per source line.
  function linesFor(code, lang) {
    const P = getPrism();
    const grammar = P && lang && P.languages ? P.languages[lang] : null;
    const raw = code.split("\n");
    if (!P || !grammar) return raw.map((t) => [{ text: t, cls: "" }]);
    let leaves;
    try { leaves = tokenLeaves(P.tokenize(code, grammar), ""); }
    catch { return raw.map((t) => [{ text: t, cls: "" }]); }
    const lines = [[]];
    for (const leaf of leaves) {
      const parts = leaf.text.split("\n");
      for (let i = 0; i < parts.length; i++) {
        if (i > 0) lines.push([]);
        if (parts[i] !== "") lines[lines.length - 1].push({ text: parts[i], cls: leaf.cls });
      }
    }
    return lines;
  }

  // highlightLines returns per-line segments for a blob using only loaded grammars.
  function highlightLines(code, lang) {
    return linesFor(code, lang);
  }

  // appendSegments fills a container with { text, cls } segments as spans and text nodes.
  function appendSegments(container, segs) {
    for (const s of segs) {
      if (s.cls) container.append(el("span", { class: s.cls }, [s.text]));
      else container.append(document.createTextNode(s.text));
    }
    return container;
  }

  // metaRow renders an item's author line: the author with its mark and an optional verb, the time and hash link, then its edited marker and the bits of a copy; plain gives each mark with no link.
  function metaRow(item, branch, verb, plain) {
    const c = item.commit;
    const h = item.header || {};
    const when = item.effectiveTime || c.authorTime;
    const author = authorLabel(item.author, c.authorName || c.authorEmail);
    const marks = item.marks || {};
    const adopted = adoptedBit(h.adopts);
    const page = commitRef(c.hash, branch);
    const markPage = plain ? null : page;
    return authorLine({ name: author, email: effectiveAuthorEmail(c, h), check: marks.author }, [
      verb ? { sep: " " + verb + " · ", node: timeEl(when) } : timeEl(when),
      el("a", { class: "hash", href: page }, [c.short]),
      item.edited ? editedBit(item.editorName, item.editedTime || when, item.editorEmail, marks.editor, markPage) : null,
      adopted,
      adopted ? adopterBit(marks.adopter, c, markPage) : null,
    ], null, markPage);
  }

  // markerBit words a lead chip, a state other than open or a marker, as a plain bit of the author line, like the edited marker.
  function markerBit(chip) {
    return el("span", { class: "marker" }, [chip.textContent]);
  }

  // leadMeta renders an item's author line with its lead chip worded at the end; a state word stands in for the edited marker, since a state change is an edit.
  function leadMeta(item, branch, lead, verb) {
    // With no editor on the line, an edit of another person shows no author mark and no adopter bit.
    const marks = lead && item.editorEmail ? {} : item.marks;
    const row = metaRow(lead ? Object.assign({}, item, { edited: false, marks }) : item, branch, verb);
    if (lead) row.append(" · ", markerBit(lead));
    return row;
  }

  // adoptedBit gives the bit that names the repository of the GSR.refKey of the adopts field of an adopted copy, linked when browsable, null when it names no commit (sitePageAdoptedBit).
  function adoptedBit(adopts) {
    const key = GSR.refKey(adopts, "");
    if (!key) return null;
    const repo = key.repo, text = "adopted from " + withoutBadge(repo);
    return /^https:\/\//.test(repo) ? el("a", { class: "adopted", href: repo }, [text]) : el("span", { class: "adopted" }, [text]);
  }

  // stateChip renders a state pill; each state needs a solid background class for its white text.
  function stateChip(state) {
    return el("span", { class: "chip state " + chipStateClass(state) }, [state || "?"]);
  }

  // chipEl renders a chip descriptor: a link when it has an href, the two linked sides of a branch pair after its glyph when it has parts, else a span.
  function chipEl(chip) {
    const attrs = { class: chipClass(chip) };
    if (chip.title) attrs.title = chip.title;
    const lead = chipLead(chip);
    if (chip.parts) return el("span", attrs, (lead ? [lead + " "] : []).concat([chipPartEl(chip.parts[0]), " → ", chipPartEl(chip.parts[1])]));
    if (chip.href) attrs.href = chip.href;
    if (chip.href && chip.rel) attrs.rel = chip.rel;
    return el(chip.href ? "a" : "span", attrs, [chipText(chip)]);
  }

  // refCtx is the read context whose loaded item indexes name the targets of reference chips; route sets it.
  let refCtx = null;

  // setRefContext records the read context the reference chips read their subjects from.
  function setRefContext(ctx) { refCtx = ctx || null; }

  // chipSubject names a reference chip's target from the loaded item indexes, "" when none names it.
  function chipSubject(ext, hash) { return indexSubject(refCtx, ext, hash); }

  // chipType names a reference chip's target type from the loaded item indexes, "" when none holds it.
  function chipType(ext, hash) { return indexType(refCtx, ext, hash); }

  // cardChips lists an item's chip row with the subjects of its references; more is the page a card's "+n" chip opens, absent on a page, which shows every chip.
  function cardChips(header, ext, more, fork) {
    return itemChips(header, ext, { subject: chipSubject, type: chipType, more, fork });
  }

  // chipPartEl renders one side of a branch pair: a link when it has an href, else its text.
  function chipPartEl(part) {
    if (!part.href) return part.label;
    const attrs = { href: part.href };
    if (part.rel) attrs.rel = part.rel;
    if (part.title) attrs.title = part.title;
    return el("a", attrs, [part.label]);
  }

  // countChips lists a card's interaction counts as count chips of glyph and number, none for a zero count; they lead the chip row.
  function countChips(counts) {
    const c = counts || {};
    const pairs = [["↩", c.comments], ["↻", c.reposts], ["❞", c.quotes], ["✓", c.approved, "review-ok"], ["✗", c.changesRequested, "review-no"]].filter((p) => p[1]);
    return pairs.map(([icon, n, cls]) => ({ kind: "count", class: cls || "", icon, label: String(n) }));
  }

  // card builds a .card from an ordered part list, with an optional id, variant classes and click-through; an avatar key, then a glyph key, lead it in the mark column, the glyph empty when it is null. An item card is an article; element "div" makes a card that leads to something else.
  function card(spec) {
    const cls = "card" + (spec.variant ? " " + spec.variant : "");
    const node = el(spec.element || "article", spec.id ? { class: cls, id: spec.id } : { class: cls }, []);
    if (spec.avatar) node.append(spec.avatar);
    if ("glyph" in spec) node.append(spec.glyph || el("span", { class: "type-glyph" }, []));
    for (const part of spec.parts) if (part) node.append(part);
    return spec.nav ? cardNav(node, spec.nav.hash, spec.nav.branch) : node;
  }

  // cardHead builds a .card-head: the subject link, then trailing chips; an item card passes none, since its identity chips lead the chip row.
  function cardHead(href, text, chips) {
    const head = el("div", { class: "card-head" }, []);
    head.append(el("a", { class: "subject", href }, Array.isArray(text) ? text : [text]));
    for (const chip of chips || []) if (chip) head.append(chip);
    return head;
  }

  // chipRow wraps the identity chip descriptors, the counts, then the chip descriptors, in .card-chips, or nothing when all are empty.
  function chipRow(chips, counts, identity) {
    const items = (identity || []).concat(countChips(counts), chips || []).map(chipEl);
    return items.length ? el("div", { class: "card-chips" }, items) : null;
  }

  // cardHeadChips splits a card's head chips by slot: the pill the author line words, then the identity chip descriptors that lead the chip row.
  function cardHeadChips(header, ext, head) {
    const chips = rowHeadChips(header, ext, head);
    return { lead: chips.lead ? chipEl(chips.lead) : null, tail: chips.tail };
  }

  // typeGlyphEl renders the type glyph; a state-bearing glyph is tinted and names its state in the title.
  function typeGlyphEl(item, ext) {
    const g = typeGlyph(item, ext);
    if (!g) return null;
    const h = item.header || {};
    const t = facetType(item, ext);
    const stateful = t === "issue" || t === "pull-request" || t === "milestone" || t === "sprint";
    const mod = stateful ? glyphStateClass(h.state) : t;
    return el("span", { class: "type-glyph tg-" + mod, title: stateful ? t + " · " + GSR.itemState(h.state) : t }, [g]);
  }
  // glyphStateClass maps an item state to its glyph tint class; unknown states are open.
  function glyphStateClass(state) {
    if (state === "merged") return "merged";
    if (state === "closed" || state === "completed" || GSR.isCanceled(state)) return "closed";
    return "open";
  }

  // subjectBody splits content into its first line and the rest after dropping link reference definitions.
  function subjectBody(content) {
    const text = stripLinkRefDefs(content || "");
    const nl = text.indexOf("\n");
    return nl < 0 ? [text, ""] : [text.slice(0, nl), text.slice(nl + 1).trim()];
  }

  // cardNav makes a whole card navigate to its detail route, sparing inner links and active selections.
  function cardNav(node, hash, branch) {
    return cardLinkNav(node, commitRef(hash, branch));
  }

  // cardLinkNav makes a whole card open one route, sparing inner links and active selections; every card list uses it.
  function cardLinkNav(node, href) {
    node.className = node.className + " clickable";
    node.addEventListener("click", (e) => {
      if (e && e.target && e.target.closest && e.target.closest("a")) return;
      const sel = typeof window !== "undefined" && window.getSelection ? window.getSelection() : null;
      if (sel && !sel.isCollapsed) return;
      location.hash = href;
    });
    return node;
  }

  // renderList maps items to cards, each with the hash of its own commit in data-row, or renders an empty notice.
  function renderList(items, mapItem, emptyText) {
    if (!items.length) return [el("div", { class: "empty" }, [emptyText])];
    return items.map((it) => {
      const node = mapItem(it);
      if (node && node.setAttribute && it && it.commit && it.commit.hash) node.setAttribute("data-row", it.commit.hash);
      return node;
    });
  }

  // PLACE_TABS are the lists whose place in the page the app keeps for the tab.
  const PLACE_TABS = ["timeline", "issues", "prs", "milestones", "sprints", "releases", "memos"];

  // placeStore returns the session storage of the tab, or null when the browser refuses it.
  function placeStore() {
    try { return typeof sessionStorage !== "undefined" ? sessionStorage : null; } catch (e) { return null; }
  }

  // readPlaces returns the places of the lists of one site, {} when the storage refuses or holds no object.
  function readPlaces(base) {
    try {
      const all = JSON.parse(placeStore().getItem("gs-place:" + base) || "{}");
      return all && typeof all === "object" && !Array.isArray(all) ? all : {};
    } catch (e) { return {}; }
  }

  // writePlace keeps the place of one list, or deletes it for null; a storage that refuses keeps nothing.
  function writePlace(base, tab, place) {
    try {
      const all = readPlaces(base);
      if (place) all[tab] = place; else delete all[tab];
      placeStore().setItem("gs-place:" + base, JSON.stringify(all));
    } catch (e) { /* the place is not kept */ }
  }

  // placeOf gives the place of a list from its rows in order, each with its key and its top and bottom in the window: the first row in view and its distance from the top, or no row at the top of the page.
  function placeOf(rows, y, loaded) {
    const at = y > 0 ? rows.find((r) => r.bottom > 0) : null;
    return { row: at ? at.key : "", top: at ? Math.round(at.top) : 0, rows: loaded, y: Math.round(y) };
  }

  // placeY gives the scroll offset that restores a place: the top for a place at the top, the row at its distance when it is drawn, else the stored pixels.
  function placeY(place, rowTop, y) {
    if (!place.row) return 0;
    if (rowTop === null) return Number(place.y) || 0;
    return Math.max(0, Math.round(y + rowTop - (Number(place.top) || 0)));
  }

  // placed is the list of the route: its site and tab, the place to put back until the reader scrolls, the rows to draw, drawn after its first drawing, and on while its place is kept.
  let placed = null;

  // placeSaving is set while a write of the place waits for the next frame.
  let placeSaving = false;

  // listRows returns the rows of the shown list, without the rows inside a card.
  function listRows() {
    const view = typeof document !== "undefined" ? document.getElementById("view") : null;
    if (!view || !view.querySelectorAll) return [];
    return Array.from(view.querySelectorAll("[data-row]")).filter((n) => !(n.parentNode && n.parentNode.closest && n.parentNode.closest("[data-row]")));
  }

  // pageY reads the scroll offset of the page, which scrolls in the window on each width.
  function pageY() { return (typeof window !== "undefined" && window.scrollY) || 0; }

  // rowBox reads the box of a row in the window.
  function rowBox(n) { return n.getBoundingClientRect ? n.getBoundingClientRect() : { top: 0, bottom: 0 }; }

  // measurePlace gives the place of the shown list.
  function measurePlace() {
    const rows = listRows();
    return placeOf(rows.map((n) => { const b = rowBox(n); return { key: n.getAttribute("data-row"), top: b.top, bottom: b.bottom }; }), pageY(), rows.length);
  }

  // putPlace scrolls the page so the row of a place is at its distance.
  function putPlace(place) {
    if (typeof window === "undefined" || typeof window.scrollTo !== "function") return;
    const row = place.row ? listRows().find((n) => n.getAttribute("data-row") === place.row) : null;
    window.scrollTo(0, placeY(place, row ? rowBox(row).top : null, pageY()));
  }

  // setRestoration sets whether the browser restores the scroll of the history entry, auto or manual.
  function setRestoration(mode) {
    try { if (typeof history !== "undefined" && "scrollRestoration" in history) history.scrollRestoration = mode; } catch (e) { /* no history */ }
  }

  // beginPlace starts a route before its spinner: it stops keeping the place of the list before, and for a list reads the place to restore or deletes it; first is true for the first route of the page.
  function beginPlace(base, tab, restore, first) {
    stopPlace();
    placed = null;
    if (!PLACE_TABS.includes(tab)) { setRestoration("auto"); return; }
    const kept = restore ? readPlaces(base)[tab] : null;
    if (!restore) writePlace(base, tab, null);
    const target = kept && typeof kept === "object" && typeof kept.row === "string" ? kept : null;
    placed = { base, tab, target, rows: target ? Number(target.rows) || 0 : 0, on: false, drawn: false, toTop: !target && !first };
  }

  // stopPlace stops keeping the place of the shown list, at the start of a navigation.
  function stopPlace() { if (placed) { placed.on = false; placed.target = null; } }

  // placeRows gives the rows a list draws first: the rows of its place, or of the shown list that it replaces.
  function placeRows(tab) {
    if (!placed || placed.tab !== tab) return 0;
    return Math.max(placed.rows, placed.on ? listRows().length : 0);
  }

  // showPlace starts to keep the place of a drawn list, and puts back the place to restore; a list with none goes to the top, because the browser can go back to its old offset.
  function showPlace() {
    if (!placed) return;
    setRestoration("manual");
    placed.on = placed.drawn = true;
    if (placed.target) putPlace(placed.target);
    else if (placed.toTop) putPlace({ row: "" });
  }

  // keepPlace redraws the shown list with the row at the top of the window where it was, or at the top of the page.
  function keepPlace(redraw) {
    const before = placed && placed.on && !placed.target ? measurePlace() : null;
    redraw();
    const after = placed && placed.on ? placed.target || before : null;
    if (after) putPlace(after);
  }

  // savePlace keeps the place of the shown list while the reader scrolls it, at most one write a frame.
  function savePlace() {
    if (!placed || !placed.on || placed.target || placeSaving) return;
    placeSaving = true;
    const write = () => { placeSaving = false; if (placed && placed.on && !placed.target) writePlace(placed.base, placed.tab, measurePlace()); };
    if (typeof requestAnimationFrame === "function") requestAnimationFrame(write); else setTimeout(write, 16);
  }

  // readerScrolls ends a restore when the reader takes the scroll, with a wheel, a touch, a key or a press; a popstate that started no route keeps the place again.
  function readerScrolls() { if (placed) { placed.target = null; placed.on = placed.drawn; } }

  // wirePlace listens for the scroll and the input of the reader, and puts a restored place back after each change of the size of the view.
  function wirePlace() {
    if (typeof window === "undefined" || !window.addEventListener) return;
    window.addEventListener("scroll", savePlace, { passive: true });
    for (const type of ["wheel", "touchstart", "keydown", "pointerdown"]) window.addEventListener(type, readerScrolls, { passive: true, capture: true });
    window.addEventListener("popstate", stopPlace);
    const view = document.getElementById("view");
    if (view && typeof ResizeObserver === "function") new ResizeObserver(() => { if (placed && placed.on && placed.target) putPlace(placed.target); }).observe(view);
  }

  // pagedListView renders a walk-backed list with a "Load more" control while the walk is truncated.
  function pagedListView(initial, drawBody, loadMore) {
    const wrap = el("div", {}, []);
    const body = el("div", {}, []);
    wrap.append(body);
    let moreWrap = null;
    // draw fills the body and refreshes the Load more control.
    function draw(items, truncated) {
      drawBody(items, body);
      if (moreWrap) { moreWrap.remove(); moreWrap = null; }
      if (!truncated) return;
      const btn = el("button", { class: "load-more", type: "button" }, ["Load more"]);
      moreWrap = el("div", { class: "load-more-wrap" }, [btn]);
      btn.addEventListener("click", async () => {
        const restore = busyButton(btn);
        try { const next = await loadMore(); draw(next.items, next.truncated); }
        catch (e) { restore(); }
      });
      wrap.append(moreWrap);
    }
    draw(initial.items, initial.truncated);
    return [wrap];
  }

  // autoScrollListView renders a walk-backed list advancing on a sentinel observer; wrap.__loadNext advances one window.
  function autoScrollListView(initial, drawBody, loadMore) {
    const wrap = el("div", {}, []);
    const body = el("div", {}, []);
    const sentinel = el("div", { class: "scroll-sentinel", "aria-hidden": "true" }, []);
    wrap.append(body, sentinel);
    let truncated = !!initial.truncated;
    let loading = false;
    let observer = null;
    drawBody(initial.items, body);
    // advance loads the next window once, re-observing the sentinel after.
    async function advance() {
      if (loading || !truncated) return;
      loading = true;
      try { const next = await loadMore(); truncated = !!next.truncated; drawBody(next.items, body); }
      catch (e) { /* keep truncated so a later fire retries */ }
      finally {
        loading = false;
        if (observer) {
          if (!truncated) { observer.disconnect(); observer = null; }
          else { observer.unobserve(sentinel); observer.observe(sentinel); }
        }
      }
    }
    wrap.__loadNext = advance;
    const IO = (typeof window !== "undefined" && window.IntersectionObserver) ||
      (typeof IntersectionObserver !== "undefined" ? IntersectionObserver : null);
    if (IO && truncated) {
      observer = new IO((entries) => { for (const e of entries) if (e.isIntersecting) { advance(); break; } }, { rootMargin: "600px" });
      observer.observe(sentinel);
    }
    return [wrap];
  }

  // foldToggle builds the chevron button that opens a clamped text, the front page's fold mark; its label stays Show more for a reader of labels.
  function foldToggle() {
    const mark = chevronEl("down") || el("span", {}, ["▾"]);
    mark.setAttribute("class", "gs-icon chevron");
    return el("button", { class: "body-clamp-toggle", type: "button", "aria-label": "Show more", title: "Show more" }, [mark]);
  }

  // setFoldOpen turns the chevron and renames the button for the state it switches to.
  function setFoldOpen(btn, open) {
    btn.classList.toggle("open", open);
    btn.setAttribute("aria-label", open ? "Show less" : "Show more");
    btn.setAttribute("title", open ? "Show less" : "Show more");
  }

  // clampQueue holds the clamped bodies that wait for a measure, and clampTimer the one timer that measures them together.
  const clampQueue = [];
  let clampTimer = null;

  // armClamp schedules the next measure pass while bodies wait; a timer, not a frame, paces it, since a frame can lag the timers.
  function armClamp() {
    if (clampTimer || !clampQueue.length) return;
    clampTimer = setTimeout(measureClamps, 16);
  }

  // queueClamp puts a body back in the queue once, its clamp class on.
  function queueClamp(entry) {
    if (entry.queued || entry.btn) return;
    entry.node.classList.add("body-clamp");
    entry.queued = true;
    clampQueue.push(entry);
    armClamp();
  }

  // watchClamp measures a body again when its unclamped height changes: one hidden at its deadline, or one that fit before a font or a highlight settled; the clamp's own resize is ignored, so a sub-pixel overflow cannot loop.
  function watchClamp(entry) {
    entry.node.classList.remove("body-clamp");
    if (entry.observer || typeof ResizeObserver !== "function") return;
    entry.observer = new ResizeObserver((records) => {
      const height = records[records.length - 1].contentRect.height;
      if (entry.queued || height === entry.fitHeight) return;
      entry.fitHeight = height;
      queueClamp(entry);
    });
    entry.observer.observe(entry.node);
  }

  // clampToggle gives an overflowing body its Show more toggle and stops watching it; in a list of full text the body opens.
  function clampToggle(entry) {
    if (entry.observer) entry.observer.disconnect();
    const btn = entry.btn = foldToggle();
    btn.__setOpen = (open) => { entry.node.classList.toggle("body-clamp", !open); setFoldOpen(btn, open); };
    btn.addEventListener("click", (ev) => { ev.stopPropagation(); btn.__setOpen(!btn.classList.contains("open")); });
    entry.wrap.append(btn);
    if (entry.wrap.closest(".cards-full")) btn.__setOpen(true);
  }

  // CLAMP_LINES is the line count of .body-clamp in pages-full.css.
  const CLAMP_LINES = 5;

  // clampLimit gives the height over which a body is cut: its own under the clamp, and the height of the lines in a list of full text, where an unmeasured body is open.
  function clampLimit(entry) {
    return entry.wrap.closest(".cards-full") ? CLAMP_LINES * parseFloat(getComputedStyle(entry.node).lineHeight) : entry.node.clientHeight;
  }

  // measureClamps reads the size of every queued body, then writes, so the page lays out once per pass.
  function measureClamps() {
    clampTimer = null;
    const batch = clampQueue.splice(0);
    const sizes = batch.map((e) => {
      const connected = e.node.isConnected !== false;
      return { connected, height: e.node.clientHeight, limit: connected ? clampLimit(e) : 0, scroll: e.node.scrollHeight };
    });
    const now = Date.now();
    batch.forEach((entry, i) => {
      const s = sizes[i];
      entry.queued = false;
      if (!s.connected || !(s.height > 0)) {
        if (now < entry.deadline) queueClamp(entry); else watchClamp(entry);
      } else if (s.scroll > s.limit + 1) clampToggle(entry);
      else watchClamp(entry);
    });
    armClamp();
  }

  // clampNode wraps a node in a CSS clamp, and the next measure pass gives it a Show more toggle when it overflows.
  function clampNode(node) {
    const wrap = el("div", { class: "body-clamp-wrap" }, [node]);
    queueClamp({ node, wrap, deadline: Date.now() + 4000, queued: false, btn: null, observer: null, fitHeight: null });
    return wrap;
  }

  // clampedBody renders a card body as markdown under the clamp, matching the detail page render.
  function clampedBody(text) {
    return clampNode(el("div", { class: "body body-md" }, [renderCommitBody(text)]));
  }

  // cardBody returns the body a card shows under its title: the loaded body after the subject, else the index excerpt of the latest version.
  function cardBody(item) {
    const body = subjectBody(item.content)[1];
    if (body) return body;
    const own = (item.versions || []).map((v) => v.commit).filter(Boolean).pop() || item.commit || {};
    return own.excerpt || "";
  }

  // excerptBlock wraps a card's body as the excerpt that compact cards hide, or nothing for no body.
  function excerptBlock(text) {
    return text ? el("div", { class: "excerpt" }, [clampedBody(text)]) : null;
  }

  // quoteBox renders the one quote box of a quoted item (buildSiteQuote): its head, the source line of an original it cannot open, and its text under the clamp; with no source line, an original of this repository has its hash in the head and opens with a click.
  function quoteBox(q, dimmed, source) {
    const at = GSR.parseTime(q.time);
    const h = source ? "" : GSR.refTarget(q.ref, "");
    const box = el("div", { class: "reply-quote" + (dimmed ? " dimmed" : "") }, [authorLine({ name: q.author || "unknown", email: q.email }, [
      at !== null ? timeEl(at) : null,
      h ? el("a", { class: "hash", href: commitRef(h, refBranch(q.ref)) }, [h.slice(0, 12)]) : null,
    ], el("div", { class: "reply-quote-head meta" }, [authorAvatar(q.author, q.email), typeGlyphEl({ header: { type: q.type } }, "")].filter(Boolean)))]);
    if (source) box.append(el("div", { class: "reply-quote-source meta" }, source));
    if (q.quoted) box.append(clampNode(el("div", { class: "body reply-quote-body" }, [q.quoted])));
    if (!h) return box;
    // Navigates to the parent, so propagation stops before the outer cardNav.
    box.classList.add("clickable");
    box.setAttribute("title", "Open what this replies to");
    box.addEventListener("click", (ev) => {
      if (ev.target && ev.target.closest && ev.target.closest("a, button")) return;
      const sel = typeof window !== "undefined" && window.getSelection ? window.getSelection() : null;
      if (sel && !sel.isCollapsed) return;
      ev.stopPropagation();
      location.hash = commitRef(h, refBranch(q.ref));
    });
    return box;
  }

  // socialCard renders a post, comment, quote or repost card.
  function socialCard(item, counts) {
    const [subject, body] = subjectBody(item.content);
    const type = laneType(item, "social");
    const parent = type === "comment" || type === "quote" || type === "repost" ? parentQuote(item) : null;
    const quote = parent ? quoteBox(parent, type !== "repost") : null;
    // A comment, repost and quote render whole (BODY_ONLY_TYPES): their first line
    // opens a sentence under the thing they answer, and is never a title.
    if (isBodyOnly(item, "social")) {
      const slots = cardHeadChips(item.header, "social", subject);
      const meta = leadMeta(item, "gitmsg/social", slots.lead, type === "repost" ? "reposted" : "");
      // A repost's generated text repeats the original that its quote box shows.
      const text = type === "repost" && quote ? "" : subject + (body ? "\n" + body : "");
      return card({ avatar: itemAvatar(item), glyph: typeGlyphEl(item, "social"), parts: [meta, chipRow(cardChips(item.header, "social", commitRef(item.commit.hash, "gitmsg/social")), counts, slots.tail), text ? clampedBody(text) : null, quote], nav: { hash: item.commit.hash, branch: "gitmsg/social" } });
    }
    return itemCard(item, "social", counts, { after: quote });
  }

  // itemCard renders a titled item card: the author line with its state, the chip row with its counts, the title, the excerpt, then o.after. o.title, o.identity, o.fork and o.excerpt carry what a type adds; buildSiteListEntry in site_pages_html.go builds the static entry of every type the same way.
  function itemCard(item, ext, counts, o) {
    const opts = o || {};
    const h = item.header || {};
    const branch = "gitmsg/" + ext;
    const ref = commitRef(item.commit.hash, branch);
    const title = opts.title || itemSubject(item) || "(untitled)";
    const chips = cardHeadChips(h, ext, title);
    const text = "excerpt" in opts ? opts.excerpt : cardBody(item);
    // A commit with no header looks as on the commits page, with no glyph.
    const mark = item.commit.gitmsg === null ? {} : { glyph: typeGlyphEl(item, ext) };
    return card({
      avatar: itemAvatar(item), ...mark,
      parts: [leadMeta(item, branch, chips.lead), chipRow(cardChips(h, ext, ref, opts.fork), counts, chips.tail.concat(opts.identity || [])), cardHead(ref, title), excerptBlock(text), opts.after],
      nav: { hash: item.commit.hash, branch },
    });
  }

  // issueCard renders an issue card; subCount adds an "n sub" chip.
  function issueCard(item, subCount, counts) {
    return itemCard(item, "pm", counts, { identity: subCount ? [{ kind: "count", class: "pm-sub-chip", icon: "☐", label: subCount + " sub" }] : [] });
  }

  // prCard renders a pull request card, a fork's with its fork mark.
  function prCard(item, counts) {
    return itemCard(item, "review", counts, { fork: item.fork && item.fork.repo });
  }

  // releaseCard renders a release card headed by its tag, the version chip leading its chip row; a subject that is not the title leads the excerpt.
  function releaseCard(item, counts) {
    const subject = itemSubject(item);
    const title = headSubject(item.header || {}, "release", subject);
    const lead = subject !== title ? subject : "";
    const body = cardBody(item);
    return itemCard(item, "release", counts, { title, excerpt: lead && body ? lead + "\n" + body : lead || body });
  }

  // memoCard renders a memo card.
  function memoCard(item, counts) {
    return itemCard(item, "memo", counts);
  }

  // ACTION_VERBS words each action whose name is not its verb.
  const ACTION_VERBS = { "changes-requested": "requested changes", ready: "marked ready", "review-requested": "requested a review" };

  // actionCard renders a timeline action as a card: the glyph of the item, the actor line with the verb and the hash of the edit, the chip row of the card of the item, that of the pull request for a review, then the subject of the item and its text as the excerpt.
  function actionCard(item, counts) {
    const target = item._target;
    const ref = commitRef(target.commit.hash, item._branch);
    const head = cardHead(ref, item._subject || "(untitled)");
    // The mark is plain: the page of the edit commit shows no row of the mark.
    const row = metaRow(item, item._branch, ACTION_VERBS[item._action] || item._action, true);
    const review = isBodyOnly(item, item._ext);
    const chips = chipRow(cardChips(review ? target.header : item.header, item._ext, ref), counts);
    const text = review ? item.content : subjectBody(item.content)[1];
    return card({ avatar: itemAvatar(item), glyph: typeGlyphEl(target, item._ext), parts: [row, chips, head, excerptBlock(text)], variant: "action", nav: { hash: target.commit.hash, branch: item._branch } });
  }

  // timelineCard dispatches a merged-timeline item to the card for its extension.
  function timelineCard(item, counts) {
    if (item._action) return actionCard(item, counts);
    if (item._ext === "release") return releaseCard(item, counts);
    if (item._ext === "code") return commitCard(item.commit, item._branch || "", { chip: true });
    return item._ext === "pm" ? issueCard(item, 0, counts) : item._ext === "review" ? prCard(item, counts) : socialCard(item, counts);
  }

  // cardsHeading renders a card list's heading line: the h1, then right, the text button of the list and last.
  function cardsHeading(tab, list, right, last) {
    const btn = cardsToggle(list);
    return headingRow(tab, right ? el("div", { class: "page-actions" }, [right, btn, last].filter(Boolean)) : btn);
  }

  // sectionHead renders the heading line of a section of cards on an item page: its text, then the text button of the section.
  function sectionHead(cls, text, section) { return el("div", { class: cls }, [el("span", {}, [text]), cardsToggle(section, "comments")]); }

  // CARD_LEVELS holds how much text a card shows, in the order of the clicks; the first is the default, and action names the click that leads to it.
  const CARD_LEVELS = [
    { key: "excerpts", action: "Show excerpts" },
    { key: "full", action: "Show full text" },
    { key: "compact", action: "Show one line" },
  ];
  // lastCardLevel holds the level of the last click of each setting, for a browser that keeps nothing.
  const lastCardLevel = { cards: 0, comments: 0 };

  // savedCardLevel reads the index of the level that the browser keeps for a setting: cards for the lists, comments for the sections of an item.
  function savedCardLevel(setting) {
    try { return Math.max(0, CARD_LEVELS.findIndex((l) => l.key === localStorage.getItem(setting))); } catch (e) { return lastCardLevel[setting]; }
  }

  // cardsToggle renders the glyph button that steps the cards of list through CARD_LEVELS; a click also sets each other button of the view with the same setting, cards when none is given.
  function cardsToggle(list, setting = "cards") {
    const btn = el("button", { class: "cards-toggle", type: "button" }, ["↕"]);
    let level = 0;
    btn.__setting = setting;
    btn.__setLevel = (index) => {
      level = index;
      const key = CARD_LEVELS[level].key, next = CARD_LEVELS[(level + 1) % CARD_LEVELS.length].action;
      list.classList.toggle("cards-compact", key === "compact");
      list.classList.toggle("cards-full", key === "full");
      for (const fold of list.querySelectorAll(".body-clamp-toggle")) fold.__setOpen(key === "full");
      btn.setAttribute("title", next);
      btn.setAttribute("aria-label", next);
    };
    btn.addEventListener("click", () => {
      const next = lastCardLevel[setting] = (level + 1) % CARD_LEVELS.length;
      try { localStorage.setItem(setting, CARD_LEVELS[next].key); } catch (e) { /* private mode */ }
      for (const b of new Set([btn, ...document.getElementById("view").querySelectorAll(".cards-toggle")])) if (b.__setting === setting) b.__setLevel(next);
    });
    btn.__setLevel(savedCardLevel(setting));
    return btn;
  }

  // versionMetaRow renders a version's meta row with its plain marks and the hash of the item, first the commit of its first version, at the top of the page that a mark would link; the state pill rides the detail head, not this row.
  function versionMetaRow(v, branch, glyph, first) {
    const when = v.effectiveTime || (v.commit && v.commit.authorTime);
    const email = v.authorEmail != null ? v.authorEmail : effectiveAuthorEmail(v.commit, v.header);
    const marks = v.marks || {};
    const adopted = adoptedBit(v.header && v.header.adopts);
    // The glyph follows the name after a space, as on the static page; the face is the column of the detailMeta block around the line.
    return authorLine({ name: v.author || "unknown", email, check: marks.author }, [
      glyph ? { sep: " ", node: glyph } : null, timeEl(when),
      el("a", { class: "hash", href: commitRef(first.hash, branch) }, [first.short]),
      v.edited ? editedBit(v.editorName, when, v.editorEmail, marks.editor) : null,
      adopted,
      adopted ? adopterBit(marks.adopter, first) : null,
    ]);
  }

  // tagGlyphEl and listGlyphEl are the glyphs of a tag and a list, which have no header to derive one from.
  function tagGlyphEl() { return el("span", { class: "type-glyph tg-tag", title: "tag" }, ["⌗"]); }
  function listGlyphEl() { return el("span", { class: "type-glyph tg-list", title: "list" }, ["☷"]); }

  // detailMeta builds a detail page's meta block: the avatar as a column at the left, the meta line and the chip row as rows beside it, the shape of a card.
  function detailMeta(avatar, meta, chips) {
    return el("div", { class: "detail-meta" }, [avatar, meta, chips].filter(Boolean));
  }

  // VERSION_DELTA_SKIP are header keys a version delta never reports.
  const VERSION_DELTA_SKIP = { v: 1, edits: 1 };

  // headerDelta lists the header fields that differ between two versions as {key, from, to}.
  function headerDelta(prev, cur) {
    const a = (prev && prev.header) || {}, b = (cur && cur.header) || {};
    const out = [];
    for (const key of Object.keys(Object.assign({}, a, b)).sort()) {
      if (VERSION_DELTA_SKIP[key]) continue;
      const from = a[key] === undefined ? "" : String(a[key]);
      const to = b[key] === undefined ? "" : String(b[key]);
      if (from !== to) out.push({ key, from, to });
    }
    return out;
  }

  // headerDeltaPanel renders header deltas as "key: from → to" rows, with state as pills.
  function headerDeltaPanel(deltas) {
    const side = (key, val) => val === "" ? el("span", { class: "version-delta-none" }, ["—"])
      : key === "state" ? stateChip(val)
        : el("span", { class: "version-delta-val mono" }, [val]);
    const panel = el("div", { class: "version-header-delta" }, []);
    for (const d of deltas) {
      panel.append(el("div", { class: "version-delta-row" }, [
        el("span", { class: "version-delta-key mono" }, [d.key]),
        side(d.key, d.from), el("span", { class: "version-delta-arrow" }, ["→"]), side(d.key, d.to),
      ]));
    }
    return panel;
  }

  // versionDiffPanel renders the header deltas, then a unified body diff, between two versions.
  function versionDiffPanel(prev, cur) {
    const deltas = headerDelta(prev, cur);
    const panel = el("div", { class: "version-diff" }, []);
    if (deltas.length) panel.append(headerDeltaPanel(deltas));
    const ops = diffLines(prev.content || "", cur.content || "");
    if (ops === null) {
      panel.append(el("div", { class: "notice" }, ["Versions too large to diff."]));
      return panel;
    }
    const hunks = buildHunks(ops, 3);
    if (hunks.length) panel.append(renderHunksUnified(hunks, null));
    else panel.append(el("div", { class: "empty" }, [deltas.length ? "The message itself is unchanged." : "No changes."]));
    return panel;
  }

  // versionRowStateChip returns a state pill only on the original and on versions that changed it.
  function versionRowStateChip(versions, i) {
    const state = (versions[i].header || {}).state;
    if (!state) return null;
    if (i > 0 && (versions[i - 1].header || {}).state === state) return null;
    return stateChip(state);
  }

  // versionHistorySection renders the newest-first version picker with per-row diff toggles.
  function versionHistorySection(versions, onSelect) {
    const total = versions.length;
    const labels = GSR.historyLabels(versions.map(() => false), true);
    const wrap = el("div", { class: "version-history" }, []);
    wrap.append(el("div", { class: "version-history-head" }, ["History (" + total + " versions)"]));
    const rows = [];
    for (let i = total - 1; i >= 0; i--) {
      const v = versions[i];
      const when = v.effectiveTime || (v.commit && v.commit.authorTime);
      const sc = versionRowStateChip(versions, i);
      // The mark of the commit of the row follows the name of the person who made it: the editor when the row names one, else the author.
      const own = (v.marks && v.marks.own) || null;
      const meta = authorLine({ name: v.author || "unknown", email: effectiveAuthorEmail(v.commit, v.header), check: v.editorName ? null : own }, [
        timeEl(when), el("span", { class: "hash mono" }, [v.commit.short]),
        sc ? { sep: "", node: sc } : null,
        v.editorName ? editedBit(v.editorName, when, v.editorEmail, own) : null,
      ], el("span", { class: "version-row-meta" }, [el("span", { class: "chip version-label" }, [labels[total - 1 - i].label]), " "]));
      const diffPane = el("div", { class: "version-diff-pane" }, []);
      if (i > 0) {
        const dBtn = el("button", { class: "version-diff-btn", type: "button", title: "diff to previous" }, ["diff"]);
        let open = false;
        dBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          open = !open;
          if (open) { diffPane.replaceChildren(versionDiffPanel(versions[i - 1], v)); dBtn.textContent = "hide"; }
          else { diffPane.replaceChildren(); dBtn.textContent = "diff"; }
        });
        meta.append(el("span", { class: "version-diff-ctl" }, [dBtn]));
      }
      const row = el("div", { class: "version-row", role: "button", tabindex: "0" }, [meta]);
      const select = () => { for (const r of rows) r.classList.remove("active"); row.classList.add("active"); onSelect(i); };
      row.addEventListener("click", (ev) => { if (ev.target && ev.target.closest && ev.target.closest("button")) return; select(); });
      row.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); select(); } });
      rows.push(row);
      wrap.append(el("div", { class: "version-node" }, [row, diffPane]));
    }
    wrap.__rows = rows;
    return wrap;
  }

  // TIP_KEYS are the header fields that carry a bare 12-character commit hash (GITREVIEW.md 1.1 and 1.4).
  const TIP_KEYS = { "base-tip": 1, "head-tip": 1, "merge-base": 1, "merge-head": 1, commit: 1 };
  // FACET_KEYS maps a header field of emails or labels to the search facet that lists the items carrying one.
  const FACET_KEYS = { assignees: "assignee", reviewers: "reviewer", labels: "label" };

  // refLink links one header ref: a ref of this repository to its route, a browsable cross-repository ref to its URL; any other value stays text.
  function refLink(ref) {
    if (!HEADER_REF_RE.test(ref)) return ref;
    const repo = refRepoUrl(ref);
    if (!repo) return el("a", { href: ref }, [ref]);
    return /^https:\/\//.test(repo) ? el("a", { href: ref, rel: "noopener" }, [ref]) : ref;
  }

  // listValue renders a comma-separated header value as one node, each entry through link.
  function listValue(val, link) {
    const nodes = [];
    for (const part of val.split(",").map((s) => s.trim()).filter(Boolean)) {
      if (nodes.length) nodes.push(", ");
      nodes.push(link(part));
    }
    return nodes.length === 1 ? nodes[0] : el("span", {}, nodes);
  }

  // refListValue links each ref of a comma-separated list; a value that is not refs alone stays as written.
  function refListValue(val) {
    const parts = val.split(",").map((s) => s.trim());
    return parts.every((p) => HEADER_REF_RE.test(p)) ? listValue(val, refLink) : val;
  }

  // tipBranch names the branch of this repository a tip field points into, read through prSide with the fork of a pull request of the fork area: the head for head-tip, the base for the other tips, the head of the pull request for a feedback's commit; "" when unknown.
  function tipBranch(key, header, pr, fork) {
    const head = key === "head-tip" || key === "commit";
    const side = key === "commit" ? prSide(pr && pr.head, fork, false) : prSide(head ? header.head : header.base, fork, !head);
    return side.url ? "" : side.name;
  }

  // trailerValue renders one trailer value: a tip to its commit on its branch, an email or label to its search facet, a feedback file to its lines on the branch of the pull request, each ref of a list to its route.
  function trailerValue(key, val, header, pr, fork) {
    val = String(val);
    if (TIP_KEYS[key]) return /^[0-9a-f]{7,40}$/.test(val) ? el("a", { href: commitRef(val, tipBranch(key, header, pr, fork)) }, [val]) : val;
    if (FACET_KEYS[key]) return listValue(val, (v) => el("a", { href: searchHref(FACET_KEYS[key], v) }, [v]));
    if (key === "file") { const href = feedbackFileRef(header, pr, fork); return href ? el("a", { href }, [val]) : val; }
    return refListValue(val);
  }

  // TRAILER_SKIP are the header fields another component on a detail page carries: the route, the head's chips, the meta row and the chip row; the edited marker carries edits and the thread root.
  const TRAILER_SKIP = {
    v: 1, ext: 1, type: 1, state: 1, draft: 1, retracted: 1, tag: 1, version: 1, prerelease: 1, adopts: 1, labels: 1,
    base: 1, head: 1, "base-tip": 1, "head-tip": 1, "depends-on": 1, due: 1, start: 1, end: 1, assignees: 1, reviewers: 1,
    milestone: 1, sprint: 1, parent: 1, closes: 1, refs: 1, blocks: 1, "blocked-by": 1, related: 1,
    original: 1, "reply-to": 1, "pull-request": 1, edits: 1, root: 1,
    "review-state": 1, file: 1, "old-line": 1, "new-line": 1, "old-line-end": 1, "new-line-end": 1,
    "origin-author-name": 1, "origin-author-email": 1, "origin-time": 1, "origin-platform": 1, "origin-url": 1,
  };

  // trailerRows lists a detail's trailer rows in key order; pr is the pull request header a feedback's file row links through, and fork the repository of a pull request of the fork area.
  function trailerRows(header, skip, pr, fork) {
    const h = header || {};
    const rows = {};
    for (const key of Object.keys(h)) {
      if (TRAILER_SKIP[key] || (skip || []).indexOf(key) !== -1) continue;
      rows[key] = trailerValue(key, h[key], h, pr, fork);
    }
    return Object.keys(rows).sort().map((key) => ({ key, value: rows[key] }));
  }

  // trailerList fills a definition list with a detail's trailer rows.
  function trailerList(dl, header, skip, pr, fork) {
    dl.replaceChildren();
    for (const row of trailerRows(header, skip, pr, fork)) {
      dl.append(el("dt", {}, [row.key]));
      dl.append(el("dd", {}, [row.value]));
    }
  }

  // shareURL returns the page URL of an item that has a page when the site config enables pages, else the in-app hash URL.
  function shareURL(ctx, short, branch, hasPage) {
    const cfg = ctx && ctx.siteCustomization;
    if (hasPage && cfg && cfg.pages === "true" && typeof cfg.url === "string" && /^https?:\/\//.test(cfg.url)) {
      const base = cfg.url.endsWith("/") ? cfg.url : cfg.url + "/";
      return base + "i/" + short + ".html";
    }
    const base = (ctx && ctx.base) || "";
    return base + commitRef(short, branch);
  }

  // shareControl renders a Copy link button that resolves shareURL at click time.
  function shareControl(ctx, short, branch, hasPage) {
    const btn = el("button", { class: "share-link", type: "button", title: "Copy a link to this item" }, ["Copy link"]);
    btn.addEventListener("click", async () => {
      let url = shareURL(ctx, short, branch, hasPage);
      if (ctx && ctx.siteCustomization === undefined && typeof loadSiteCustomization === "function") {
        try { await loadSiteCustomization(ctx); url = shareURL(ctx, short, branch, hasPage); } catch (e) { /* keep hash URL */ }
      }
      let done = false;
      try { if (navigator && navigator.clipboard && navigator.clipboard.writeText) { await navigator.clipboard.writeText(url); done = true; } } catch (e) { /* clipboard denied */ }
      btn.textContent = done ? "Copied" : url;
      setTimeout(() => { btn.textContent = "Copy link"; }, done ? 1500 : 4000);
    });
    return btn;
  }

  // headTagLink links a release head to its tag page when the head is its tag and the item stands; null for every other head. Mirrors siteHeadingHref in site_pages_html.go.
  function headTagLink(header, head, retracted) {
    const h = header || {};
    return h.tag && head === h.tag && !retracted && h.retracted !== "true" ? el("a", { href: "#tag:" + h.tag }, [head]) : null;
  }

  // detailView renders an item detail page, with a version picker when the item has edits.
  function detailView(item, kind, skipKeys, ctx) {
    const skip = skipKeys || [];
    const versions = (item.versions && item.versions.length) ? item.versions
      : [{ commit: item.commit, header: item.header, content: item.content, rawMessage: item.rawMessage, author: item.author, editorName: item.editorName, edited: item.edited, effectiveTime: item.effectiveTime }];
    const sel = { idx: versions.length - 1 };
    const ext = (COMMIT_VIEW[kind.branch] || {}).ext;
    const bodyOnly = isBodyOnly(item, ext);
    const wrap = el("div", { class: "detail" }, []);
    const actions = el("div", { class: "page-actions" }, []);
    const share = shareControl(ctx, item.commit.short, kind.branch, hasItemPage(item, ext));
    wrap.append(el("div", { class: "detail-topbar" }, [
      listLink(kind.tab),
      actions,
    ]));
    const subjectEl = bodyOnly ? null : el("h1", { class: "subject" }, []);
    const headEl = subjectEl ? el("div", { class: "card-head" }, [subjectEl]) : null;
    if (headEl) wrap.append(headEl);
    // The meta block is a direct child of the page, where the serif rule of the author reaches it; the comment of a comment page has the mark of its own box.
    const own = kind.focus ? el("div", { class: "detail-focus" }, []) : wrap;
    if (kind.focus) wrap.append(own);
    let metaSlot = el("div", { class: "detail-meta" }, []);
    own.append(metaSlot);
    // The field rows come before the body, so the reader has every fact of the item before its first paragraph.
    const dl = el("dl", {}, []);
    own.append(dl);
    const marksPane = el("div", {}, []);
    own.append(marksPane);
    const bodyPane = el("div", {}, []);
    own.append(bodyPane);
    // paint repaints the subject, meta, header fields and body for the selected version.
    function paint() {
      const v = versions[sel.idx];
      const [subject, body] = subjectBody(v.content);
      if (headEl) {
        const head = headSubject(v.header, ext, subject);
        subjectEl.replaceChildren(headTagLink(v.header, head) || head);
      }
      const cb = commitBody(bodyOnly ? v.content : body, v.rawMessage, ext === "release");
      actions.replaceChildren(cb.modes, share);
      const meta = versionMetaRow(v, kind.branch, typeGlyphEl({ header: v.header }, ext), versions[0].commit);
      // The state pill, open included, and a draft, prerelease or retracted mark end the meta line; the version of a release leads the chip row, as on a card.
      const slots = pageHeadChips(v.header, ext, headEl ? subjectEl.textContent : "");
      meta.append(...slots.pills.map(chipEl));
      // The chip row of the card sits under the meta line; its fields are not rows.
      const email = v.authorEmail != null ? v.authorEmail : effectiveAuthorEmail(v.commit, v.header);
      const own = laneType(v, "review") === "feedback" ? feedbackChips(v.header, false, kind.pr, item.fork && item.fork.repo) : [];
      const next = detailMeta(authorAvatar(v.author === "unknown" ? "" : v.author, email), meta, chipRow(own.concat(cardChips(v.header, ext, "", item.fork && item.fork.repo)), null, slots.identity));
      metaSlot.replaceWith(next);
      metaSlot = next;
      bodyPane.replaceChildren(cb.pane);
      trailerList(dl, v.header, skip, kind.pr, item.fork && item.fork.repo);
      // The rows of the marks follow the definition rows; a version with no mark has none.
      const marks = v.marks || {};
      const rows = markRows([{ check: marks.author, email }, { check: v.edited ? marks.editor : null, email: v.editorEmail }, { check: marks.adopter, email: versions[0].commit.authorEmail }]);
      marksPane.replaceChildren(...rows);
    }
    // A section that follows the selected version hooks wrap.__onVersion.
    if (versions.length > 1) wrap.append(versionHistorySection(versions, (i) => { sel.idx = i; paint(); if (wrap.__onVersion) wrap.__onVersion(i); }));
    paint();
    return [wrap];
  }

  // resolveCommitRouteSha expands a short route sha through the index, the pack indexes, then a bounded walk of the branch; getObject needs full shas.
  async function resolveCommitRouteSha(ctx, hash, branch) {
    if (/^[0-9a-f]{40}$/.test(hash)) return hash;
    const name = branch || headBranchName(await headFor(ctx));
    const live = name ? await refTip(ctx, "refs/heads/" + name) : null;
    if (live && live.startsWith(hash)) return live;
    return resolveShortSha(ctx, hash, live ? () => walkHistory(ctx, live, DETAIL_WALK_CAP) : null);
  }

  // commitDetail paints a raw commit's detail page, its hash and parents linked to their commit routes, then appends its changes in the background.
  async function commitDetail(ctx, hash, branch) {
    const sha = await resolveCommitRouteSha(ctx, hash, branch);
    const obj = sha ? await getObject(ctx, sha) : null;
    if (!obj || obj.type !== "commit") return [el("div", { class: "err" }, ["Commit not found: " + hash])];
    const c = parseCommit(sha, obj.body);
    const wrap = el("div", { class: "detail" }, []);
    // The same shape as an item's page: the top bar with the back link and the controls, the title, the meta line led by the face.
    const cbody = subjectBody(c.content)[1];
    const cb = commitBody(cbody, c.rawMessage);
    wrap.append(el("div", { class: "detail-topbar" }, [
      listLink("commits"),
      el("div", { class: "page-actions" }, [cb.modes, shareControl(ctx, c.short, branch, false)]),
    ]));
    wrap.append(el("h1", { class: "subject subject-commit" }, [subjectBody(c.content)[0]]));
    const header = c.gitmsg || null;
    const who = forgeAuthor(c);
    // The mark is plain: its link would open this page.
    const meta = authorLine(who, [
      timeEl(c.authorTime), el("a", { class: "hash", href: commitRef(c.hash, branch), title: c.hash }, [c.short]),
      ...c.parents.map((p) => ({ sep: " · parent ", node: el("a", { class: "hash", href: commitRef(p, branch) }, [p.slice(0, 12)]) })),
    ]);
    wrap.append(detailMeta(authorAvatar(effectiveAuthor(c, header), effectiveAuthorEmail(c, header)), meta, null));
    wrap.append(cb.pane);
    if (c.gitmsg) {
      const dl = el("dl", {}, []);
      trailerList(dl, c.gitmsg, []);
      wrap.append(dl);
    }
    const rows = markRows([who, { check: forgeCheck(c), email: "" }]);
    if (rows.length) wrap.append(el("div", {}, rows));
    // A spinner holds the changes section's place; its place swaps it for the section and drops it on null or failure.
    const pending = el("div", { class: "changes-pending" }, [spinner()]);
    wrap.append(pending);
    enrichDetail(wrap, () => commitChangesSection(ctx, c, branch), (node) => { if (node) pending.replaceWith(node); else pending.remove(); });
    return [wrap];
  }

  // fileLinkAttrs returns the link attributes of a file: its page URL with the file route in data-route when it has a page, else the file route.
  function fileLinkAttrs(ctx, path, branch, commit) {
    const route = fileRef(path, branch, null, null, commit);
    const page = filePageHref(ctx, path, branch, commit);
    return page ? { href: page, "data-route": route } : { href: route };
  }

  // ---- Object URLs for in-bucket images (revoked on route change) ----

  // IMG_MIME maps displayable image extensions to MIME types; SVG rides through img so scripts stay inert.
  const IMG_MIME = {
    png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif",
    webp: "image/webp", svg: "image/svg+xml",
  };
  // imageExt returns a path's displayable image extension, or null.
  function imageExt(path) {
    const d = (path || "").lastIndexOf(".");
    const ext = d >= 0 ? path.slice(d + 1).toLowerCase() : "";
    return IMG_MIME[ext] ? ext : null;
  }
  // imageMime returns a path's image MIME type, or null.
  function imageMime(path) { const e = imageExt(path); return e ? IMG_MIME[e] : null; }

  // VIDEO_MIME maps inline-playable video extensions to their MIME type.
  const VIDEO_MIME = { mp4: "video/mp4", webm: "video/webm" };
  // videoMime returns a path's video MIME type, or null.
  function videoMime(path) {
    const d = (path || "").lastIndexOf(".");
    const ext = d >= 0 ? path.slice(d + 1).toLowerCase() : "";
    return VIDEO_MIME[ext] || null;
  }

  // liveObjectUrls holds the ephemeral object URLs revoked on the next route.
  let liveObjectUrls = [];
  // trackObjectUrl registers an object URL for revocation on route change.
  function trackObjectUrl(u) { liveObjectUrls.push(u); }
  // revokeObjectUrls revokes every tracked object URL.
  function revokeObjectUrls() {
    for (const u of liveObjectUrls) { try { URL.revokeObjectURL(u); } catch (e) { /* noop */ } }
    liveObjectUrls = [];
  }

  // imageUrlCache maps branch + "\0" + path to { tip, url }, url being the in-flight Promise.
  const imageUrlCache = new Map();

  // joinPath resolves a relative path against the document's directory, honoring ./, ../ and a leading /.
  function joinPath(dir, rel) {
    rel = (rel || "").replace(/^\.\//, "");
    let parts = (dir ? dir.split("/") : []).filter(Boolean);
    if (rel.startsWith("/")) { parts = []; rel = rel.slice(1); }
    for (const seg of rel.split("/")) {
      if (seg === "" || seg === ".") continue;
      if (seg === "..") parts.pop();
      else parts.push(seg);
    }
    return parts.join("/");
  }

  const BLOB_CAP = 1048576;
  const IMG_BLOB_CAP = 8388608;

  // blobObjectUrl returns a cached object URL for an in-bucket image, or null; a passed tip skips refTip.
  async function blobObjectUrl(ctx, path, branch, tip) {
    if (!tip) tip = await refTip(ctx, "refs/heads/" + branch);
    if (!tip) return null;
    const key = branch + "\0" + path;
    const cached = imageUrlCache.get(key);
    if (cached) {
      if (cached.tip === tip) return cached.url;
      cached.url.then((u) => { if (u) { try { URL.revokeObjectURL(u); } catch (e) { /* noop */ } } }, () => { /* noop */ });
    }
    const url = (async () => {
      const node = await resolvePath(ctx, tip, path);
      if (!node || node.type !== "blob") return null;
      const mime = imageMime(path);
      if (!mime) return null;
      const obj = await getContentObject(ctx, node.sha);
      if (!obj || obj.body.length > IMG_BLOB_CAP) return null;
      return URL.createObjectURL(new Blob([obj.body], { type: mime }));
    })();
    imageUrlCache.set(key, { tip, url });
    // A rejection is never kept, so a transient fetch error does not pin the image broken.
    url.catch(() => { const e = imageUrlCache.get(key); if (e && e.url === url) imageUrlCache.delete(key); });
    return url;
  }

  // bytesObjectUrl wraps already-inflated blob bytes in a tracked object URL, or null.
  function bytesObjectUrl(bytes, path) {
    const mime = imageMime(path);
    if (!mime || bytes.length > IMG_BLOB_CAP) return null;
    const u = URL.createObjectURL(new Blob([bytes], { type: mime }));
    trackObjectUrl(u);
    return u;
  }

  // resolveImages turns the sanitizer's relative img data-gs-src markers into in-bucket object URLs.
  async function resolveImages(container, ctx, tip) {
    if (!ctx || !container || !container.querySelectorAll) return;
    for (const img of Array.from(container.querySelectorAll("img[data-gs-src]"))) {
      const src = img.getAttribute("data-gs-src");
      const branch = img.getAttribute("data-gs-branch") || "";
      const dir = img.getAttribute("data-gs-dir") || "";
      img.removeAttribute("data-gs-src");
      try { const u = await blobObjectUrl(ctx, joinPath(dir, decodePart(src)), branch, tip); if (u) img.setAttribute("src", u); }
      catch (e) { /* leave alt text */ }
    }
  }

  // ---- Sanitizer: inert-parse then whitelist-rebuild a clean DOM tree ----

  // SANITIZE_TAGS are rebuilt clean, SANITIZE_DROP vanish with their subtrees, other tags unwrap to their children.
  const SANITIZE_TAGS = new Set(["div", "span", "p", "br", "hr", "a", "img", "b", "strong", "i", "em", "code", "pre", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption", "colgroup", "col", "details", "summary", "center", "sup", "sub", "kbd", "del", "s", "strike", "blockquote", "mark"]);
  const SANITIZE_DROP = new Set(["script", "style", "iframe", "object", "embed", "link", "meta", "noscript", "template", "svg", "math", "form", "input", "button", "textarea", "select", "title", "head", "base", "frame", "frameset", "applet"]);
  const SANITIZE_ATTRS = new Set(["align", "alt", "title", "width", "height", "src", "href", "open"]);

  // hrefOk accepts absolute web, mailto, in-page and root-relative hrefs; a / followed by / or \ names another host.
  function hrefOk(v) { return /^(https?:|mailto:|#|\/(?![\/\\\t\n\r]))/i.test(v || ""); }

  // relativeTarget resolves a bare-relative href to its repo path, its fragment slug and its in-site file route, or null.
  function relativeTarget(raw, mdctx) {
    if (!raw || !mdctx || !mdctx.branch) return null;
    if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(raw) || raw.startsWith("//") || raw.startsWith("#") || raw.startsWith("/")) return null;
    const hashAt = raw.indexOf("#");
    const frag = hashAt >= 0 ? raw.slice(hashAt + 1) : "";
    const path = (hashAt >= 0 ? raw.slice(0, hashAt) : raw).split("?")[0];
    if (!path) return null;
    const slug = frag ? mdSlug(frag) : "";
    const joined = joinPath(mdctx.dir || "", decodePart(path));
    return { path: joined, slug, route: fileRef(joined, mdctx.branch, null, null, mdctx.commit) + (slug ? ":" + slug : "") };
  }

  // targetPageHref returns the page URL of a relative target, a section as #md-<slug>, or null when it has no page.
  function targetPageHref(t, mdctx) {
    const page = filePageHref(mdctx.ctx, t.path, mdctx.branch, mdctx.commit);
    return page ? page + (t.slug ? "#md-" + t.slug : "") : null;
  }

  // setLinkHref sets an anchor's href from a markdown href; a page URL keeps its file route in data-route for an in-app click.
  function setLinkHref(a, raw, mdctx) {
    if (hrefOk(raw)) { a.setAttribute("href", raw); return; }
    const t = relativeTarget(raw, mdctx);
    if (!t) return;
    const page = targetPageHref(t, mdctx);
    a.setAttribute("href", page || t.route);
    if (page) a.setAttribute("data-route", t.route);
  }

  // applyImgSrc keeps an absolute https src with no referrer, defers a relative path to resolveImages, and drops every other scheme.
  function applyImgSrc(img, rawSrc, alt, mdctx) {
    if (alt) img.setAttribute("alt", alt);
    if (!rawSrc) return;
    if (/^https:\/\//i.test(rawSrc)) { img.setAttribute("src", rawSrc); img.setAttribute("referrerpolicy", "no-referrer"); return; }
    if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(rawSrc) || rawSrc.startsWith("//")) return;
    if (mdctx && mdctx.ctx) {
      img.setAttribute("data-gs-src", rawSrc);
      img.setAttribute("data-gs-branch", mdctx.branch || "");
      img.setAttribute("data-gs-dir", mdctx.dir || "");
    }
  }

  // nodeChildren returns a node's child nodes as an array.
  function nodeChildren(n) { return Array.from((n && n.childNodes) || []); }
  // nodeAttrs returns a node's attributes as an array.
  function nodeAttrs(n) { return Array.from((n && n.attributes) || []); }

  // sanitizeChildren appends a whitelisted rebuild of a node's children to out.
  function sanitizeChildren(parent, out, mdctx) {
    for (const child of nodeChildren(parent)) {
      const nt = child.nodeType;
      if (nt === 3) { out.append(document.createTextNode(child.nodeValue || "")); continue; }
      if (nt !== 1) continue;
      const tag = (child.tagName || "").toLowerCase();
      if (SANITIZE_DROP.has(tag) || tag === "source") continue;
      if (tag === "picture" || !SANITIZE_TAGS.has(tag)) { sanitizeChildren(child, out, mdctx); continue; }
      const clean = document.createElement(tag);
      let rawSrc = null, alt = "";
      for (const a of nodeAttrs(child)) {
        const name = (a.name || "").toLowerCase();
        if (!SANITIZE_ATTRS.has(name)) continue;
        const value = a.value == null ? "" : String(a.value);
        if (name === "href") { setLinkHref(clean, value, mdctx); continue; }
        if (name === "src") { rawSrc = value; continue; }
        if (name === "alt") { alt = value; continue; }
        clean.setAttribute(name, value);
      }
      if (tag === "img") applyImgSrc(clean, rawSrc, alt, mdctx);
      else if (alt) clean.setAttribute("alt", alt);
      sanitizeChildren(child, clean, mdctx);
      out.append(clean);
    }
    return out;
  }

  // sanitizeInert rebuilds a clean node array from an already-parsed inert node.
  function sanitizeInert(inertBody, mdctx) {
    const container = document.createElement("div");
    sanitizeChildren(inertBody, container, mdctx);
    return Array.from(container.childNodes || []);
  }

  // sanitizeHtml parses untrusted HTML into an inert document and rebuilds it against the whitelist.
  function sanitizeHtml(html, mdctx) {
    let body;
    try { body = new DOMParser().parseFromString(String(html), "text/html").body; }
    catch (e) { return [document.createTextNode(String(html))]; }
    return sanitizeInert(body, mdctx);
  }

  // makeImage builds an img for a markdown image, gated like a sanitized one.
  function makeImage(src, alt, mdctx) {
    const img = el("img", {}, []);
    applyImgSrc(img, src, alt || "", mdctx);
    return img;
  }

  // ---- Fullscreen overlay (pure presentation, no fetches) ----

  // openFullscreen shows a node in an overlay; opts.live moves the real node and restores it on close, and a navigation closes the overlay.
  function openFullscreen(node, opts) {
    if (!node) return;
    opts = opts || {};
    let inner, restore = null;
    if (opts.live && node.parentNode) {
      const parent = node.parentNode, next = node.nextSibling;
      inner = node;
      restore = () => { if (next && next.parentNode === parent) parent.insertBefore(node, next); else parent.appendChild(node); };
    } else inner = node.cloneNode ? node.cloneNode(true) : node;
    const content = el("div", { class: "fs-content" }, [inner]);
    const close = el("button", { class: "fs-close circle", type: "button", "aria-label": "Close fullscreen", title: "Close (Esc)" }, ["✕"]);
    const circles = el("div", { class: "fs-circles" }, [...(opts.text ? [copyBtn(() => opts.text, "fs-copy circle")] : []), close]);
    const overlay = el("div", { class: "fs-overlay" }, [content, circles]);
    // shut closes the overlay and restores a live node.
    function shut() { overlay.remove(); document.body.style.overflow = ""; document.removeEventListener("keydown", onKey); if (typeof window !== "undefined" && window.removeEventListener) window.removeEventListener("hashchange", shut); if (restore) restore(); }
    // onKey closes on Escape.
    function onKey(ev) { if (ev.key === "Escape") shut(); }
    close.addEventListener("click", shut);
    document.addEventListener("keydown", onKey);
    if (typeof window !== "undefined" && window.addEventListener) window.addEventListener("hashchange", shut);
    document.body.style.overflow = "hidden";
    document.body.append(overlay);
  }

  // fullscreenBtn returns a small expand button that opens the node of getTarget(), which can be a promise, fullscreen; text, when given, is what the overlay's copy button copies.
  function fullscreenBtn(getTarget, text) {
    const b = el("button", { class: "fs-btn", type: "button", "aria-label": "Fullscreen", title: "Fullscreen" }, ["⤢"]);
    b.addEventListener("click", (ev) => {
      ev.preventDefault(); ev.stopPropagation();
      const target = getTarget();
      if (target && typeof target.then === "function") target.then((node) => openFullscreen(node, { text }));
      else openFullscreen(target, { text });
    });
    return b;
  }

  // copyBtn renders a Copy button that puts the text on the clipboard and shows a check mark for a moment; cls adds classes.
  function copyBtn(getText, cls) {
    const b = el("button", { class: "copy-btn" + (cls ? " " + cls : ""), type: "button", "aria-label": "Copy", title: "Copy" }, ["⧉"]);
    b.addEventListener("click", async (ev) => {
      ev.preventDefault(); ev.stopPropagation();
      let done = false;
      try { if (navigator && navigator.clipboard && navigator.clipboard.writeText) { await navigator.clipboard.writeText(getText()); done = true; } } catch (e) { /* clipboard denied */ }
      if (!done) return;
      b.textContent = "✓";
      setTimeout(() => { b.textContent = "⧉"; }, 1500);
    });
    return b;
  }

  // wrapFullscreen wraps a content node with its copy and expand buttons; text is what the copy puts on the clipboard.
  function wrapFullscreen(node, text) {
    const btns = el("div", { class: "fs-btns" }, [copyBtn(() => text), fullscreenBtn(() => node, text)]);
    return el("div", { class: "fs-wrap" }, [btns, node]);
  }

  // ---- Markdown rendering (browser only; raw HTML via the sanitizer) ----

  // REF_LINK_RE is the JS copy of the free-text ref grammar of protocol.FindRefs, pinned by unit_parity.js and TestParityRefTokens.
  const REF_LINK_RE = /(^|[ \t\n\r\f([{"'<])(#(?:commit:[0-9a-f]{7,40}(?:@[\w./-]*[\w/-])?|(?:branch|tag|list):[\w./-]*[\w/-]|file:[\w./-]+@[\w./-]*[\w/-](?::(?:L\d+(?:-\d+)?|[\w./-]*[\w/-]))?))/g;
  // MENTION_RE is the JS copy of the mention grammar of protocol.FindMentions, pinned the same way.
  const MENTION_RE = /(^|[^@])@([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})/g;

  // inlineLinkTokens lists the refs and mentions of a text as { start, end, node } in text order: a ref links to its route, a mention to the author search.
  function inlineLinkTokens(text) {
    const tokens = [];
    for (const m of text.matchAll(REF_LINK_RE)) {
      const start = m.index + m[1].length;
      tokens.push({ start, end: start + m[2].length, node: el("a", { class: "hash", href: m[2] }, [m[2]]) });
    }
    for (const m of text.matchAll(MENTION_RE)) {
      const start = m.index + m[1].length;
      tokens.push({ start, end: start + m[2].length + 1, node: el("a", { href: searchHref("author", m[2]) }, ["@" + m[2]]) });
    }
    return tokens.sort((a, b) => a.start - b.start);
  }

  // refLinkNodes splits plain text into text nodes and anchors for the refs and mentions it carries, or null when it carries none.
  function refLinkNodes(text) {
    const out = [];
    let last = 0;
    for (const t of inlineLinkTokens(text)) {
      if (t.start < last) continue;
      if (t.start > last) out.push(document.createTextNode(text.slice(last, t.start)));
      out.push(t.node);
      last = t.end;
    }
    if (last === 0) return null;
    if (last < text.length) out.push(document.createTextNode(text.slice(last)));
    return out;
  }

  // pushTextWithRefs appends plain text to out, linking any refs it carries.
  function pushTextWithRefs(out, text) {
    const nodes = refLinkNodes(text);
    if (nodes) { for (const n of nodes) out.push(n); } else out.push(document.createTextNode(text));
  }

  // renderInline turns inline spans into DOM nodes; rawhtml spans pass through the sanitizer.
  function renderInline(spans, mdctx, inLink) {
    const out = [];
    for (const s of spans) {
      if (s.type === "code") out.push(el("code", {}, [s.value]));
      else if (s.type === "strong") out.push(el("strong", {}, renderInline(s.spans, mdctx, inLink)));
      else if (s.type === "em") out.push(el("em", {}, renderInline(s.spans, mdctx, inLink)));
      else if (s.type === "strike") out.push(el("del", {}, renderInline(s.spans, mdctx, inLink)));
      else if (s.type === "image") out.push(makeImage(s.src, s.alt, mdctx));
      else if (s.type === "rawhtml") for (const n of sanitizeHtml(s.value, mdctx)) out.push(n);
      else if (s.type === "link") {
        // No ref anchors inside an anchor: nesting would split the author's link.
        const a = el("a", {}, renderInline(s.spans, mdctx, true));
        setLinkHref(a, s.href, mdctx);
        out.push(a);
      } else if (mdctx && mdctx.hardBreaks && s.value.indexOf("\n") >= 0) {
        // A single newline is a hard br, as in a GitHub comment.
        const segs = s.value.split("\n");
        segs.forEach((seg, i) => { if (i) out.push(el("br", {}, [])); if (seg) { if (inLink) out.push(document.createTextNode(seg)); else pushTextWithRefs(out, seg); } });
      } else if (inLink) out.push(document.createTextNode(s.value));
      else pushTextWithRefs(out, s.value);
    }
    return out;
  }

  // renderMdList renders a (possibly nested, task-aware) list block.
  function renderMdList(block, mdctx) {
    const list = el(block.ordered ? "ol" : "ul", {}, []);
    for (const item of block.items) {
      const li = el("li", item.task != null ? { class: "task" } : {}, []);
      if (item.task != null) {
        const box = el("input", { type: "checkbox", disabled: "" }, []);
        if (item.task) box.setAttribute("checked", "");
        li.append(box);
      }
      for (const n of renderInline(item.spans, mdctx)) li.append(n);
      for (const child of item.children || []) li.append(renderMdList(child, mdctx));
      list.append(li);
    }
    return list;
  }

  // renderMdTable renders a GFM table with per-column alignment.
  function renderMdTable(block, mdctx) {
    const table = el("table", {}, []);
    const htr = el("tr", {}, []);
    block.headers.forEach((cell, idx) => htr.append(el("th", block.aligns[idx] ? { align: block.aligns[idx] } : {}, renderInline(cell, mdctx))));
    table.append(el("thead", {}, [htr]));
    const tbody = el("tbody", {}, []);
    for (const row of block.rows) {
      const tr = el("tr", {}, []);
      row.forEach((cell, idx) => tr.append(el("td", block.aligns[idx] ? { align: block.aligns[idx] } : {}, renderInline(cell, mdctx))));
      tbody.append(tr);
    }
    table.append(tbody);
    return table;
  }

  // mdSlug builds a GitHub-style anchor slug from heading text.
  function mdSlug(s) { return (s || "").toLowerCase().trim().replace(/[^\w\s-]/g, "").replace(/\s+/g, "-"); }

  // spanText flattens inline spans to their plain text (for heading slugs).
  function spanText(spans) {
    let t = "";
    for (const s of spans || []) t += s.value != null ? s.value : spanText(s.spans);
    return t;
  }

  // renderMdBlock renders one markdown-native block into a parent element.
  function renderMdBlock(block, parent, mdctx) {
    if (block.type === "heading") {
      const h = el("h" + block.level, {}, renderInline(block.spans, mdctx));
      // The md- prefix keeps heading anchor ids clear of app ids.
      const slug = mdSlug(spanText(block.spans));
      if (slug && mdctx.slugs) {
        let id = slug, n = 1;
        while (mdctx.slugs.has(id)) id = slug + "-" + n++;
        mdctx.slugs.add(id);
        h.setAttribute("id", "md-" + id);
      }
      parent.append(h);
    }
    else if (block.type === "thematic") parent.append(el("hr", {}, []));
    else if (block.type === "code") {
      const codeEl = highlightTo(el("code", {}, []), block.text, langForFence(block.lang));
      parent.append(wrapFullscreen(el("pre", { class: "codeblock" }, [codeEl]), block.text));
    } else if (block.type === "list") parent.append(renderMdList(block, mdctx));
    else if (block.type === "table") parent.append(renderMdTable(block, mdctx));
    else if (block.type === "admonition") {
      const box = el("div", { class: "admonition admonition-" + block.kind }, []);
      box.append(el("p", { class: "admonition-title" }, [block.title || block.kind]));
      renderBlocksInto(box, block.blocks, mdctx);
      parent.append(box);
    } else if (block.type === "blockquote") {
      const bq = el("blockquote", {}, []);
      renderBlocksInto(bq, block.blocks, mdctx);
      parent.append(bq);
    } else parent.append(el("p", {}, renderInline(block.spans, mdctx)));
  }

  // renderBlocksInto renders blocks into a parent, nesting later blocks inside sanitized htmlopen wrappers.
  function renderBlocksInto(parent, blocks, mdctx) {
    const stack = [{ node: parent, tag: null }];
    const cur = () => stack[stack.length - 1].node;
    for (const block of blocks) {
      if (block.type === "htmlopen") {
        const nodes = sanitizeHtml(block.open + "</" + block.tag + ">", mdctx);
        const container = nodes.find((n) => typeof n.append === "function");
        if (container) { cur().append(container); stack.push({ node: container, tag: block.tag }); }
        else for (const n of nodes) cur().append(n);
      } else if (block.type === "htmlclose") {
        // Pop to the nearest matching wrapper; an unmatched close is ignored.
        for (let d = stack.length - 1; d > 0; d--) {
          if (stack[d].tag === block.tag) { stack.length = d; break; }
        }
      } else if (block.type === "html") { for (const n of sanitizeHtml(block.raw, mdctx)) cur().append(n); }
      else renderMdBlock(block, cur(), mdctx);
    }
  }

  // renderMarkdown builds a sanitized DOM subtree from markdown; mdctx carries { ctx, branch, dir, tip, commit }.
  function renderMarkdown(text, mdctx) {
    mdctx = mdctx || {};
    if (!mdctx.slugs) mdctx.slugs = new Set();
    const root = el("div", { class: "markdown" }, []);
    renderBlocksInto(root, parseMarkdown(text), mdctx);
    if (mdctx.ctx) resolveImages(root, mdctx.ctx, mdctx.tip);
    wireInPageAnchors(root, mdctx.commit);
    wireRouteLinks(root);
    return root;
  }

  // wireRouteLinks routes a plain left click on a page-URL link under root in-app through its data-route; any other click is left to the browser.
  function wireRouteLinks(root) {
    if (!root || typeof root.addEventListener !== "function") return;
    root.addEventListener("click", (e) => {
      if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
      const a = e.target && e.target.closest ? e.target.closest("a[data-route]") : null;
      if (!a) return;
      e.preventDefault();
      location.hash = a.getAttribute("data-route");
    });
  }

  // wireInPageAnchors scrolls plain #fragment links to their md- heading and pushes a shareable URL, at the commit of the file when it has one.
  function wireInPageAnchors(root, commit) {
    if (!root.querySelectorAll) return;
    for (const a of Array.from(root.querySelectorAll('a[href^="#"]'))) {
      const frag = (a.getAttribute("href") || "").slice(1);
      if (!/^[A-Za-z0-9][\w.-]*$/.test(frag)) continue;
      if (typeof a.addEventListener !== "function") continue;
      a.addEventListener("click", (e) => {
        e.preventDefault();
        const slug = mdSlug(frag);
        if (typeof history !== "undefined" && history.pushState && typeof location !== "undefined") {
          const cur = parseRoute(location.hash);
          const target = cur.type === "file" ? fileRef(cur.path, cur.branch, null, null, commit) + ":" + slug : "#" + frag;
          history.pushState(null, "", target);
        }
        const t = document.getElementById("md-" + slug);
        if (t && t.scrollIntoView) t.scrollIntoView();
      });
    }
  }

  // inlineText renders plain text as inline nodes with hard breaks: refs, mentions and URLs link, and no block of it becomes markdown.
  function inlineText(text) {
    return renderInline(parseInline(text || "", {}), { hardBreaks: true });
  }

  // renderCommitBody renders a commit body as markdown with hard breaks and no relative image resolution.
  function renderCommitBody(body) {
    const { text, trailers } = GSR.splitTrailers(body || "");
    const node = renderMarkdown(text, { hardBreaks: true });
    if (trailers.length) node.append(el("div", { class: "card-chips" }, trailers.flatMap(trailerChips)));
    return node;
  }

  // trailerChips renders one git trailer as reference chips, the key in lower case first: a ref is the chip of a header relation, and any other value one chip with the issue glyph, a URL linked to itself.
  function trailerChips(t) {
    const word = t.key.toLowerCase();
    const chips = HEADER_REF_RE.test(t.value)
      ? relationChips([t.key, word, ""], t.value, chipSubject, "", chipType)
      : [Object.assign({ kind: "reference", word, icon: "☐", label: t.value }, /^https:\/\//.test(t.value) ? { href: t.value, rel: "noopener" } : {})];
    return chips.map((chip) => chipEl(Object.assign(chip, { class: "chip-trailer" })));
  }

  // rawToggle builds the Raw toggle button switching between a rendered and a verbatim pane.
  function rawToggle(showRendered, showRaw, initialRaw) {
    const btn = el("button", { class: "view-toggle", type: "button", "aria-pressed": "false", title: "Toggle raw view" }, ["Raw"]);
    let raw = !!initialRaw;
    const apply = () => {
      btn.classList.toggle("active", raw);
      btn.setAttribute("aria-pressed", raw ? "true" : "false");
      if (raw) showRaw(); else showRendered();
    };
    btn.addEventListener("click", (ev) => { ev.stopPropagation(); raw = !raw; apply(); });
    apply();
    return btn;
  }

  // releaseNotesBody renders a release body: each block of commit rows as definition rows, every other block as markdown.
  function releaseNotesBody(body) {
    const wrap = el("div", {}, []);
    for (const block of itemBodyBlocks(body, true)) {
      if (!block.notes) { wrap.append(renderCommitBody(block.lines.join("\n"))); continue; }
      const dl = el("dl", { class: "release-notes" }, []);
      for (const n of block.notes) {
        dl.append(el("dt", {}, [el("a", { class: "hash", href: commitRef(n.hash, "") }, [n.hash])]));
        dl.append(el("dd", {}, [n.text]));
      }
      wrap.append(dl);
    }
    return wrap;
  }

  // commitBody builds a detail body with a Raw toggle, returning { modes, pane }; Raw is the full verbatim message, and a release renders its commit rows.
  function commitBody(body, rawMessage, notes) {
    const pane = el("div", {}, []);
    const btn = rawToggle(
      () => pane.replaceChildren(notes ? releaseNotesBody(body) : renderCommitBody(body)),
      () => pane.replaceChildren(el("div", { class: "body raw-body" }, [rawMessage || ""])));
    const modes = el("div", { class: "view-modes body-modes" }, [btn]);
    return { modes, pane };
  }

  // breadcrumb renders a path as the root, the commit when it has one, and one link per segment; a segment with a page links it.
  function breadcrumb(path, branch, ctx, commit) {
    const row = el("div", { class: "breadcrumb mono" }, []);
    const rootA = el("a", { href: fileRef("", branch, null, null, commit) }, [branch || "root"]);
    row.append(rootA);
    if (commit) row.append(" @ ", el("a", { class: "hash", href: commitRef(commit, branch) }, [commit.slice(0, 12)]));
    const parts = (path || "").split("/").filter(Boolean);
    let acc = "";
    for (const part of parts) {
      acc = acc ? acc + "/" + part : part;
      row.append(document.createTextNode(" / "));
      row.append(el("a", fileLinkAttrs(ctx, acc, branch, commit), [part]));
    }
    wireRouteLinks(row);
    return row;
  }

  // treeIcon builds a tree-row icon for an entry, falling back to a text glyph.
  function treeIcon(entry, open) {
    let key, glyph;
    if (!entry) { key = "folder"; glyph = "📁"; }
    else if (entry.type === "tree") { key = open ? "folder-open" : "folder"; glyph = open ? "📂" : "📁"; }
    else if (entry.type === "commit") { key = "git"; glyph = "📁"; }
    else { key = entry.mode === "120000" ? "symlink" : iconName(entry.name); glyph = "📄"; }
    return iconEl(key, "tree-icon") || el("span", { class: "tree-icon" }, [glyph]);
  }

  // TREE_ENTRY_CAP bounds the entries one directory level renders.
  const TREE_ENTRY_CAP = 200;

  // TREE_SEARCH_CAP bounds the one-time full-tree walk behind the in-place search.
  const TREE_SEARCH_CAP = 3000;

  // highlightName wraps each case-insensitive match of q in a mark.
  function highlightName(name, q) {
    if (!q) return [document.createTextNode(name)];
    const lower = name.toLowerCase();
    const out = [];
    let i = 0;
    while (i < name.length) {
      const idx = lower.indexOf(q, i);
      if (idx < 0) { out.push(document.createTextNode(name.slice(i))); break; }
      if (idx > i) out.push(document.createTextNode(name.slice(i, idx)));
      out.push(el("mark", { class: "tree-mark" }, [name.slice(idx, idx + q.length)]));
      i = idx + q.length;
    }
    return out;
  }

  // sortTreeEntries orders entries directories-first, then alphabetical.
  function sortTreeEntries(entries) {
    const dirs = entries.filter((e) => e.type === "tree").sort((a, b) => a.name.localeCompare(b.name));
    const files = entries.filter((e) => e.type !== "tree").sort((a, b) => a.name.localeCompare(b.name));
    return dirs.concat(files);
  }

  // treeChevron builds a directory expand caret, or a text caret without DOMParser.
  function treeChevron(open) {
    const c = chevronEl("down");
    if (c) { c.className = "gs-icon chevron tree-chevron" + (open ? " open" : ""); return c; }
    return el("span", { class: "tree-chevron" + (open ? " open" : "") }, [open ? "▾" : "▸"]);
  }

  // mountTree renders a lazily-expanding directory tree into listNode, each link at the commit when one is given; returns { expanded, rerender, setFilter, buildIndex }.
  function mountTree(ctx, listNode, rootEntries, rootPath, branch, opts, commit) {
    opts = opts || {};
    const expanded = opts.expanded || new Set();
    const activePath = opts.activePath || "";

    // indent builds a depth-sized spacer at a row's left.
    function indent(depth) {
      const box = el("div", { class: "tree-indent" }, []);
      if (depth > 0) box.style.width = (depth * 0.9) + "rem";
      return box;
    }

    // fileRow is a navigating anchor row (Enter activates natively).
    function fileRow(entry, childPath, depth) {
      const cls = "tree-row" + (childPath === activePath ? " tree-active" : "");
      return el("a", { class: cls, ...fileLinkAttrs(ctx, childPath, branch, commit) }, [
        indent(depth), el("span", { class: "tree-chevron-spacer" }, []),
        treeIcon(entry), el("span", { class: "mono", title: entry.name }, [entry.name]),
      ]);
    }

    // dirNode builds a directory row: the chevron and row toggle, the name navigates, keys Enter, Space and arrows.
    function dirNode(entry, childPath, depth) {
      const childrenEl = el("div", { class: "tree-children" }, []);
      const dirCls = "tree-row tree-dir" + (childPath === activePath ? " tree-active" : "");
      const row = el("div", { class: dirCls, role: "button", tabindex: "0", "aria-expanded": "false" }, []);
      const node = el("div", { class: "tree-node" }, [row, childrenEl]);
      let open = false;
      const navigate = () => { if (typeof location !== "undefined") location.hash = fileRef(childPath, branch, null, null, commit); };
      const paint = () => {
        const chevBtn = el("span", {
          class: "tree-chevron-btn", role: "button", tabindex: "-1",
          "aria-label": (open ? "Collapse " : "Expand ") + entry.name,
        }, [treeChevron(open)]);
        chevBtn.addEventListener("click", (ev) => {
          ev.preventDefault(); if (ev.stopPropagation) ev.stopPropagation();
          open ? closeDir() : openDir();
        });
        const nameA = el("a", { class: "mono tree-name", href: fileRef(childPath, branch, null, null, commit), title: entry.name, tabindex: "-1" }, [entry.name]);
        nameA.addEventListener("click", (ev) => {
          if (ev.metaKey || ev.ctrlKey || ev.shiftKey || (ev.button && ev.button !== 0)) return;
          ev.preventDefault(); if (ev.stopPropagation) ev.stopPropagation();
          navigate();
        });
        row.replaceChildren(indent(depth), chevBtn, nameA);
        row.setAttribute("aria-expanded", open ? "true" : "false");
      };
      // openDir expands the directory, fetching its tree.
      async function openDir() {
        if (open) return;
        open = true; expanded.add(childPath); paint();
        const kids = (await getTree(ctx, entry.sha)) || [];
        await renderLevel(childrenEl, kids, childPath, depth + 1);
      }
      // closeDir collapses the directory.
      function closeDir() {
        if (!open) return;
        open = false; expanded.delete(childPath);
        childrenEl.replaceChildren();
        paint();
      }
      row.addEventListener("click", (ev) => {
        if (ev.target && ev.target.closest && ev.target.closest("a, .tree-chevron-btn")) return;
        open ? closeDir() : openDir();
      });
      row.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter") { ev.preventDefault(); navigate(); }
        else if (ev.key === " " || ev.key === "Spacebar") { ev.preventDefault(); open ? closeDir() : openDir(); }
        else if (ev.key === "ArrowRight" && !open) { ev.preventDefault(); openDir(); }
        else if (ev.key === "ArrowLeft" && open) { ev.preventDefault(); closeDir(); }
      });
      paint();
      return { node, openDir };
    }

    // renderLevel fills a container with one capped directory level, reopening directories in the expansion Set.
    async function renderLevel(container, entries, parentPath, depth) {
      const all = sortTreeEntries(entries);
      const shown = all.slice(0, TREE_ENTRY_CAP);
      for (const e of shown) {
        const childPath = parentPath ? parentPath + "/" + e.name : e.name;
        if (e.type === "tree") {
          const d = dirNode(e, childPath, depth);
          container.append(d.node);
          if (expanded.has(childPath)) await d.openDir();
        } else {
          container.append(fileRow(e, childPath, depth));
        }
      }
      const extra = all.length - shown.length;
      if (extra > 0) container.append(el("div", { class: "tree-row tree-more mono" }, [
        indent(depth), el("span", { class: "tree-chevron-spacer" }, []),
        el("span", {}, [extra + " more not shown."]),
      ]));
    }

    // rerender rebuilds the tree from the root entries, honoring the Set.
    function rerender() { listNode.replaceChildren(); return renderLevel(listNode, rootEntries, rootPath, 0); }

    // ---- In-place search (hide non-matches; expand ancestors of matches) ----

    // fullIndex caches the one-time recursive walk under the root.
    let fullIndex = null;

    // buildIndex walks every directory once, collecting { path, name, type } up to TREE_SEARCH_CAP.
    async function buildIndex() {
      if (fullIndex) return fullIndex;
      const all = [];
      const state = { truncated: false };
      // walk recurses one directory level into all.
      async function walk(entries, parentPath) {
        for (const e of sortTreeEntries(entries)) {
          if (all.length >= TREE_SEARCH_CAP) { state.truncated = true; return; }
          const p = parentPath ? parentPath + "/" + e.name : e.name;
          all.push({ path: p, name: e.name, type: e.type });
          if (e.type === "tree") {
            const kids = (await getTree(ctx, e.sha)) || [];
            await walk(kids, p);
            if (state.truncated) return;
          }
        }
      }
      await walk(rootEntries, rootPath);
      fullIndex = { all, truncated: state.truncated };
      return fullIndex;
    }

    // renderFiltered draws only visible paths, with forceOpen directories expanded and matches marked.
    async function renderFiltered(container, entries, parentPath, depth, f) {
      for (const e of sortTreeEntries(entries)) {
        const childPath = parentPath ? parentPath + "/" + e.name : e.name;
        if (!f.visible.has(childPath)) continue;
        const nameSpan = el("span", { class: "mono" }, highlightName(e.name, f.q));
        if (e.type === "tree") {
          const forceOpen = f.forceOpen.has(childPath);
          const row = el("div", { class: "tree-row tree-dir", "aria-expanded": forceOpen ? "true" : "false" }, [
            indent(depth), treeChevron(forceOpen), nameSpan,
          ]);
          const childrenEl = el("div", { class: "tree-children" }, []);
          container.append(el("div", { class: "tree-node" }, [row, childrenEl]));
          if (forceOpen) {
            const kids = (await getTree(ctx, e.sha)) || [];
            await renderFiltered(childrenEl, kids, childPath, depth + 1, f);
          }
        } else {
          container.append(el("a", { class: "tree-row", ...fileLinkAttrs(ctx, childPath, branch, commit) }, [
            indent(depth), el("span", { class: "tree-chevron-spacer" }, []), treeIcon(e), nameSpan,
          ]));
        }
      }
    }

    // setFilter shows matches with their ancestor chain expanded; an empty query restores the tree.
    async function setFilter(query) {
      const q = (query || "").trim().toLowerCase();
      if (!q) return rerender();
      const { all, truncated } = await buildIndex();
      const rootDepth = rootPath ? rootPath.split("/").length : 0;
      const visible = new Set();
      const forceOpen = new Set();
      let matchCount = 0;
      for (const it of all) {
        if (!it.name.toLowerCase().includes(q)) continue;
        matchCount++;
        visible.add(it.path);
        const parts = it.path.split("/");
        for (let n = rootDepth + 1; n < parts.length; n++) {
          const anc = parts.slice(0, n).join("/");
          visible.add(anc);
          forceOpen.add(anc);
        }
      }
      listNode.replaceChildren();
      if (!matchCount) {
        listNode.append(el("div", { class: "empty" }, ["No matches for “" + query.trim() + "”."]));
        return;
      }
      await renderFiltered(listNode, rootEntries, rootPath, 0, { visible, forceOpen, q });
      if (truncated) listNode.append(el("div", { class: "notice tree-truncated" }, [
        "Search truncated at " + TREE_SEARCH_CAP + " entries; refine the query.",
      ]));
    }

    wireRouteLinks(listNode);
    renderLevel(listNode, rootEntries, rootPath, 0);
    return { expanded, rerender, setFilter, buildIndex };
  }

  // lastTreeSearch is the most recently mounted tree search input.
  let lastTreeSearch = null;

  // focusTreeSearch focuses the mounted tree search input, returning whether it did.
  function focusTreeSearch() {
    if (lastTreeSearch && lastTreeSearch.focus) { lastTreeSearch.focus(); return true; }
    return false;
  }

  // treeView renders a breadcrumb and search input above the interactive tree rooted at path.
  function treeView(ctx, entries, path, branch, commit) {
    const wrap = el("div", { class: "detail" }, []);
    wrap.append(breadcrumb(path, branch, ctx, commit));
    const listNode = el("div", { class: "tree-list" }, []);
    if (!entries.length) { listNode.append(el("div", { class: "empty" }, ["Empty directory."])); wrap.append(listNode); return [wrap]; }
    const ctrl = mountTree(ctx, listNode, entries, path, branch, { expanded: ctx.treeExpanded }, commit);
    wrap.__tree = ctrl;
    const input = el("input", { class: "tree-search mono", type: "text", placeholder: "Search files…", "aria-label": "Search files", spellcheck: "false" }, []);
    lastTreeSearch = input;
    let timer = null;
    input.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(() => ctrl.setFilter(input.value), 150); });
    input.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") { ev.preventDefault(); clearTimeout(timer); input.value = ""; ctrl.setFilter(""); }
    });
    wrap.append(el("div", { class: "tree-search-wrap" }, [input]));
    wrap.append(listNode);
    return [wrap];
  }


  // humanSize renders a byte count compactly.
  function humanSize(n) {
    if (n < 1024) return n + " B";
    if (n < 1048576) return (n / 1024).toFixed(1) + " KB";
    return (n / 1048576).toFixed(1) + " MB";
  }

  // blobAnchor is the last clicked blob line, so a shift-click extends a range.
  let blobAnchor = null;

  // rawBlobPane builds the line-numbered blob body with lazy highlighting; returns { code, firstHl }.
  function rawBlobPane(textStr, path, branch, line, lineEnd, commit) {
    const from = line || 0, to = lineEnd || line || 0;
    const lang = langForPath(path);
    blobAnchor = line || null;
    const code = el("div", { class: "blob" }, []);
    let firstHl = null;
    // build is re-run when a grammar loads; firstHl is the first highlighted row.
    const build = () => {
      code.replaceChildren();
      firstHl = null;
      highlightLines(textStr, lang).forEach((segs, idx) => {
        const n = idx + 1;
        const hl = n >= from && n <= to && from > 0;
        const row = el("div", { class: "blob-row" + (hl ? " hl" : "") }, []);
        const num = el("a", { class: "ln mono", href: fileRef(path, branch, n, null, commit) }, [String(n)]);
        num.addEventListener("click", (ev) => {
          ev.preventDefault();
          let lo = n, hi = n;
          if (ev.shiftKey && blobAnchor) { lo = Math.min(blobAnchor, n); hi = Math.max(blobAnchor, n); }
          else blobAnchor = n;
          location.hash = fileRef(path, branch, lo, hi === lo ? null : hi, commit);
        });
        row.append(num);
        row.append(appendSegments(el("span", { class: "lc mono" }, []), segs));
        code.append(row);
        if (hl && !firstHl) firstHl = row;
      });
    };
    build();
    trackUpgrade(lang, build);
    return { code, firstHl };
  }

  // blobLabelView renders an object the blob view labels instead of rendering: the breadcrumb, then one naming line.
  function blobLabelView(path, branch, label, title, commit) {
    const line = el("div", { class: "empty" }, [label]);
    if (title) line.setAttribute("title", title);
    return [el("div", { class: "detail" }, [el("div", { class: "blob-head" }, [breadcrumb(path, branch, null, commit)]), line])];
  }

  // blobView renders a file: images and videos inline before the binary sniff, else text with a Raw toggle for markdown.
  function blobView(bytes, path, branch, line, lineEnd, ctx, tip, commit) {
    if (isLFSPointer(bytes)) return blobLabelView(path, branch, "Git LFS pointer", "", commit);
    const wrap = el("div", { class: "detail" }, []);
    const blobMeta = el("div", { class: "meta blob-meta" }, [humanSize(bytes.length)]);
    const head = el("div", { class: "blob-head" }, [breadcrumb(path, branch, ctx, commit), blobMeta]);
    wrap.append(head);
    if (imageExt(path)) {
      const u = bytesObjectUrl(bytes, path);
      if (u) wrap.append(el("div", { class: "blob-img" }, [el("img", { src: u, alt: path }, [])]));
      else wrap.append(el("div", { class: "notice" }, ["Image too large to display (over " + humanSize(IMG_BLOB_CAP) + ")."]));
      return [wrap];
    }
    const vmime = videoMime(path);
    if (vmime) {
      if (bytes.length <= IMG_BLOB_CAP) {
        const u = URL.createObjectURL(new Blob([bytes], { type: vmime }));
        trackObjectUrl(u);
        wrap.append(el("div", { class: "blob-img" }, [el("video", { src: u, controls: "", style: "max-width:100%" }, [])]));
      } else {
        wrap.append(el("div", { class: "notice" }, ["Video too large to play inline (over " + humanSize(IMG_BLOB_CAP) + ")."]));
      }
      return [wrap];
    }
    if (isBinary(bytes)) {
      wrap.append(el("div", { class: "empty" }, ["Binary file, " + humanSize(bytes.length)]));
      return [wrap];
    }
    let slice = bytes, truncated = false;
    if (bytes.length > BLOB_CAP) { slice = bytes.subarray(0, BLOB_CAP); truncated = true; }
    const textStr = new TextDecoder().decode(slice);
    if (truncated) wrap.append(el("div", { class: "notice" }, ["Large file truncated to the first " + humanSize(BLOB_CAP) + "."]));
    const renderRaw = () => {
      const raw = rawBlobPane(textStr, path, branch, line, lineEnd, commit);
      if (raw.firstHl) setTimeout(() => raw.firstHl.scrollIntoView({ block: "center" }), 0);
      return wrapFullscreen(raw.code, textStr);
    };
    if (isMarkdownPath(path)) {
      const dir = path.indexOf("/") >= 0 ? path.slice(0, path.lastIndexOf("/")) : "";
      const stripped = stripFrontMatter(textStr);
      const prose = isMDXPath(path) ? stripMDX(stripped) : stripped;
      const pane = el("div", {}, []);
      const btn = rawToggle(
        () => pane.replaceChildren(renderMarkdown(prose, { ctx, branch, dir, tip, commit })),
        () => pane.replaceChildren(renderRaw()),
        !!line);
      head.append(el("div", { class: "view-modes" }, [btn]));
      wrap.append(pane);
      return [wrap];
    }
    wrap.append(renderRaw());
    return [wrap];
  }

  // ---- Diff rendering (browser only) ----

  const DIFF_FILE_CAP = 100;

  // getDiffMode reads the unified|split view mode from localStorage; unified is the default.
  function getDiffMode() {
    try { return localStorage.getItem("diffview") === "split" ? "split" : "unified"; } catch { return "unified"; }
  }
  // setDiffMode persists the diff view mode.
  function setDiffMode(m) { try { localStorage.setItem("diffview", m); } catch { /* private mode */ } }

  // diffStatusLabel maps a file status to its A, D or M letter.
  function diffStatusLabel(s) { return s === "added" ? "A" : s === "deleted" ? "D" : "M"; }

  // GENERATED_PATH_RE matches the lockfiles, vendored trees and build outputs a diff collapses. Mirrors siteGeneratedPathRe in site_pages_diff.go.
  const GENERATED_PATH_RE = /(^|\/)(package-lock\.json|yarn\.lock|pnpm-lock\.yaml|go\.sum|Cargo\.lock|Gemfile\.lock|poetry\.lock|composer\.lock)$|(^|\/)(vendor|node_modules)\/|\.(pb\.go|min\.js|min\.css|map)$/;

  // isGeneratedFile reports whether a changed file is generated: its path matches GENERATED_PATH_RE, or its first line, when known, carries the Go marker.
  function isGeneratedFile(path, firstLine) {
    return GENERATED_PATH_RE.test(path || "") || (!!firstLine && firstLine.includes("Code generated") && firstLine.includes("DO NOT EDIT"));
  }

  // diffFirstLine returns the first row of a diff model when it is line 1 of either side, else "".
  function diffFirstLine(model) {
    const row = model && model.hunks && model.hunks[0] && model.hunks[0].lines[0];
    return row && (row.oldN === 1 || row.newN === 1) ? row.line : "";
  }

  // hunkHeadText formats a hunk's @@ header.
  function hunkHeadText(h) {
    return "@@ -" + h.oldStart + "," + h.oldCount + " +" + h.newStart + "," + h.newCount + " @@";
  }

  // pairIntra maps paired del/add lines within a hunk to their intra-line { prefix, mid, suffix } split.
  function pairIntra(lines) {
    const map = new Map();
    let i = 0;
    while (i < lines.length) {
      if (lines[i].op !== "del") { i++; continue; }
      const dels = []; while (i < lines.length && lines[i].op === "del") { dels.push(lines[i]); i++; }
      const adds = []; while (i < lines.length && lines[i].op === "add") { adds.push(lines[i]); i++; }
      const m = Math.min(dels.length, adds.length);
      for (let j = 0; j < m; j++) {
        const r = intraLine(dels[j].line, adds[j].line);
        if (!r) continue;
        if (r.delMid) map.set(dels[j], { prefix: r.prefix, mid: r.delMid, suffix: r.suffix });
        if (r.addMid) map.set(adds[j], { prefix: r.prefix, mid: r.addMid, suffix: r.suffix });
      }
    }
    return map;
  }

  // renderDiffText fills a diff line container, marking an intra-line middle with markCls.
  function renderDiffText(container, lineText, lang, intra, markCls) {
    if (!intra) return highlightTo(container, lineText, lang);
    highlightTo(container, intra.prefix, lang);
    container.append(highlightTo(el("mark", { class: markCls }, []), intra.mid, lang));
    highlightTo(container, intra.suffix, lang);
    return container;
  }

  // hunkSeparator builds the "N unchanged lines" divider that reveals the skipped rows on click.
  function hunkSeparator(skipped, rowsFor) {
    const n = skipped.length;
    const row = el("div", { class: "diff-expand mono", role: "button", tabindex: "0" }, [
      el("span", { class: "diff-expand-icon" }, ["↕"]),
      el("span", {}, [n + (n === 1 ? " unchanged line" : " unchanged lines")]),
    ]);
    const reveal = () => { row.replaceWith.apply(row, rowsFor(skipped)); };
    row.addEventListener("click", reveal);
    row.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); reveal(); } });
    return row;
  }

  // diffNumber builds the number of a diff line, old or new: a link when numHref gives its href, else a span.
  function diffNumber(cls, old, n, numHref) {
    const href = n && numHref ? numHref(old, n) : "";
    return el(href ? "a" : "span", Object.assign({ class: cls }, href ? { href } : {}), [n ? String(n) : ""]);
  }

  // unifiedRow builds one unified-diff line row.
  function unifiedRow(l, lang, intra, numHref) {
    const cls = l.op === "add" ? "add" : l.op === "del" ? "del" : "ctx";
    const text = renderDiffText(el("span", { class: "dl-text mono" }, []), l.line, lang, intra, l.op === "del" ? "dw" : "aw");
    return el("div", { class: "diff-line " + cls }, [
      diffNumber("dl-num mono", true, l.oldN, numHref),
      diffNumber("dl-num mono", false, l.newN, numHref),
      el("span", { class: "dl-sign mono" }, [l.op === "add" ? "+" : l.op === "del" ? "-" : " "]),
      text,
    ]);
  }

  // appendLineFeedback appends the feedback cards anchored to a diff line, deduplicated across its keys.
  function appendLineFeedback(box, l, fbCtx) {
    if (!fbCtx || !fbCtx.byKey) return;
    const seen = new Set();
    for (const k of hunkLineKeys(l)) {
      const list = fbCtx.byKey.get(k);
      if (!list) continue;
      for (const fb of list) { if (seen.has(fb)) continue; seen.add(fb); box.append(feedbackRow(fb)); }
    }
  }

  // renderHunksUnified renders hunks as a unified diff, with inline feedback when fbCtx is passed and linked line numbers when numHref is.
  function renderHunksUnified(hunks, lang, fbCtx, numHref) {
    const box = el("div", { class: "diff-body unified" }, []);
    const ctxRows = (lines) => lines.map((l) => unifiedRow(l, lang, null, numHref));
    for (const h of hunks) {
      if (h.skipped && h.skipped.length) box.append(hunkSeparator(h.skipped, ctxRows));
      box.append(el("div", { class: "diff-hunk-head mono" }, [hunkHeadText(h)]));
      const intra = pairIntra(h.lines);
      for (const l of h.lines) { box.append(unifiedRow(l, lang, intra.get(l), numHref)); appendLineFeedback(box, l, fbCtx); }
    }
    return box;
  }

  // splitRows pairs a hunk's lines into two-column rows, deletes against the following adds.
  function splitRows(lines) {
    const rows = [];
    let i = 0;
    while (i < lines.length) {
      if (lines[i].op === "eq") { rows.push({ left: lines[i], right: lines[i], kind: "eq" }); i++; continue; }
      const dels = [], adds = [];
      while (i < lines.length && lines[i].op === "del") { dels.push(lines[i]); i++; }
      while (i < lines.length && lines[i].op === "add") { adds.push(lines[i]); i++; }
      const m = Math.max(dels.length, adds.length);
      for (let j = 0; j < m; j++) rows.push({ left: dels[j] || null, right: adds[j] || null, kind: "chg" });
    }
    return rows;
  }

  // splitCells appends one split row's four grid cells; one grid per hunk body keeps both sides height-locked.
  function splitCells(into, r, lang, intra, numHref) {
    const cell = (entry, side, markCls) => {
      const sideCls = side === "left" ? "ds-left" : "ds-right";
      if (!entry) {
        into.append(el("span", { class: "ds-num ds-empty mono " + sideCls }, []));
        into.append(el("span", { class: "ds-code ds-empty mono " + sideCls }, []));
        return;
      }
      const cls = entry.op === "add" ? "add" : entry.op === "del" ? "del" : "ctx";
      const old = side === "left";
      into.append(diffNumber("ds-num mono " + sideCls + " " + cls, old, old ? entry.oldN : entry.newN, numHref));
      into.append(renderDiffText(el("span", { class: "ds-code mono " + sideCls + " " + cls }, []), entry.line, lang, intra.get(entry), markCls));
    };
    cell(r.left, "left", "dw");
    cell(r.right, "right", "aw");
  }

  // renderHunksSplit renders hunks as a four-column grid, old left and new right, with inline feedback and linked line numbers when numHref is passed.
  function renderHunksSplit(hunks, lang, fbCtx, numHref) {
    const box = el("div", { class: "diff-body split" }, []);
    const ctxRows = (lines) => {
      const frag = [];
      for (const l of lines) { const g = el("div", { class: "ds-contents" }, []); splitCells(g, { left: l, right: l, kind: "eq" }, lang, new Map(), numHref); frag.push(g); }
      return frag;
    };
    for (const h of hunks) {
      if (h.skipped && h.skipped.length) box.append(hunkSeparator(h.skipped, ctxRows));
      box.append(el("div", { class: "diff-hunk-head ds-full mono" }, [hunkHeadText(h)]));
      const intra = pairIntra(h.lines);
      for (const r of splitRows(h.lines)) {
        const g = el("div", { class: "ds-contents" }, []); splitCells(g, r, lang, intra, numHref); box.append(g);
        if (r.right) appendLineFeedback(box, r.right, fbCtx);
        if (r.left && r.left !== r.right) appendLineFeedback(box, r.left, fbCtx);
      }
    }
    return box;
  }

  // ---- PR review feedback (inline comments on the diff) ----

  // suggestionBlock renders the replacement code of a suggestion as a code panel with an "applies to L<n>" note from GSR.anchor.
  function suggestionBlock(fb, code) {
    const a = GSR.anchor(fb.header);
    const label = a.line ? ("applies to L" + a.line + (a.end > 0 && a.end !== a.line ? "-" + a.end : "")) : "suggestion";
    const box = el("div", { class: "suggestion" }, []);
    box.append(el("div", { class: "suggestion-head mono" }, [label]));
    box.append(el("pre", { class: "codeblock suggestion-code" }, [el("code", {}, [code])]));
    return box;
  }

  // feedbackFileRef builds the file route a feedback anchors: its new lines on the head branch of the pull request, its old lines on the base, each read through prSide with the fork of a pull request of the fork area; "" when the branch is not one of this repository. Mirrors sitePageFeedbackFileRef in site_pages_html.go.
  function feedbackFileRef(h, pr, fork) {
    const a = GSR.anchor(h);
    if (!a.file || !pr) return "";
    const old = a.side === "old";
    const side = prSide(old ? pr.base : pr.head, fork, old);
    if (side.url || !side.name) return "";
    return fileRef(a.file, side.name, a.line ? String(a.line) : "", a.end > 0 && a.end !== a.line ? String(a.end) : null);
  }

  // feedbackChips lists a feedback's verdict, suggestion and anchor chips; atLine drops the anchor where the card already sits on its line, and pr is the pull request header the anchor links the file through, of the fork area when fork is set.
  function feedbackChips(h, atLine, pr, fork) {
    const verdict = feedbackVerdict(h);
    const anchor = atLine ? "" : feedbackAnchorLabel(h);
    const chips = [];
    if (verdict) chips.push({ kind: "state", class: "verdict-" + verdict, label: verdict.replace("-", " ") });
    if (h.suggestion === "true") chips.push({ kind: "state", class: "chip-suggestion", label: "suggestion" });
    if (anchor) chips.push({ kind: "reference", label: anchor, href: feedbackFileRef(h, pr, fork) });
    return chips;
  }

  // feedbackCard renders one PR feedback as a card variant, its verdict and anchor in the chip row before its text under the clamp (feedbackChips).
  function feedbackCard(fb, atLine, pr, fork) {
    const h = fb.header || {};
    const verdict = feedbackVerdict(h);
    // A feedback card shows no editor, so an edit of another person removes its author mark; the card is on the page of its pull request, so the mark is plain.
    const check = fb.marks && !fb.editorEmail ? fb.marks.author : null;
    const meta = authorLine({ name: fb.author || "unknown", email: effectiveAuthorEmail(fb.commit, fb.header), check }, [timeEl(fb.effectiveTime || (fb.commit && fb.commit.authorTime))]);
    const chips = feedbackChips(h, atLine, pr, fork);
    let body;
    const code = h.suggestion === "true" ? GSR.suggestion(fb.content) : null;
    if (code !== null) body = suggestionBlock(fb, code);
    else if (fb.content) body = renderCommitBody(fb.content);
    else body = el("div", { class: "body" }, ["(no content)"]);
    return card({ glyph: typeGlyphEl(fb, "review"), variant: "feedback" + (verdict ? " verdict-" + verdict : ""), parts: [meta, chipRow(chips), clampNode(body)] });
  }

  // feedbackRow wraps a feedback card as a full-width diff row, under the line it anchors to.
  function feedbackRow(fb) { return el("div", { class: "diff-feedback" }, [feedbackCard(fb, true)]); }

  // offscreenBlock renders feedback whose anchored line is not in the rendered hunks.
  function offscreenBlock(fbList, pr, fork) {
    const box = el("div", { class: "diff-offscreen" }, []);
    box.append(el("div", { class: "diff-offscreen-head" }, ["Comments not on visible lines"]));
    for (const fb of fbList) box.append(feedbackCard(fb, false, pr, fork));
    return box;
  }

  // diffSection renders a capped changed-file list with a unified|split toggle; every row starts collapsed, a diff loads on its first expand, and Expand all skips a generated file; pr is the pull request header its feedback links files through, and sides the full commit and the branch of the head and the base that the paths and the line numbers link, none without it.
  function diffSection(ctx, entries, title, caveats, fileFeedback, pr, fork, sides) {
    fileFeedback = fileFeedback || [];
    // sideHref gives the file route of a path, or of its line n, at the commit of the old or the new side, "" when the side has none.
    const sideHref = (path, old, n) => {
      const side = sides && (old ? sides.base : sides.head);
      return side && side.commit ? fileRef(path, side.branch, n, null, side.commit) : "";
    };
    const shown = entries.slice(0, DIFF_FILE_CAP);
    const extra = entries.length - shown.length;
    // A truncated scan has no exact count, so the header reads "N+".
    const scanTruncated = !!entries.truncated;
    const countLabel = scanTruncated ? DIFF_FILE_CAP + "+" : String(entries.length);
    const wrap = el("div", { class: "diff-section" }, []);
    const head = el("div", { class: "diff-head" }, [el("span", { class: "subject" }, [title + " (" + countLabel + ")"])]);
    for (const c of caveats || []) head.append(el("span", { class: "chip caveat" }, [c]));
    let mode = getDiffMode();
    const modeBtn = el("button", { class: "diff-btn mode-toggle", type: "button" }, []);
    const expandBtn = el("button", { class: "diff-btn expand-toggle", type: "button" }, []);
    const fsBtn = el("button", { class: "diff-btn", type: "button", title: "Fullscreen changes", "aria-label": "Fullscreen changes" }, ["⤢"]);
    head.append(el("div", { class: "diff-controls" }, [expandBtn, modeBtn, fsBtn]));
    wrap.append(head);
    const files = [];
    // refreshModeBtn labels the toggle with the mode a click switches to.
    function refreshModeBtn() {
      const target = mode === "unified" ? "split" : "unified";
      modeBtn.textContent = "⇄ " + (target === "split" ? "Split" : "Unified");
      modeBtn.setAttribute("title", "Switch to " + target + " view");
      modeBtn.setAttribute("aria-label", "Switch to " + target + " view");
    }
    // refreshExpandBtn labels the toggle from the per-file state.
    function refreshExpandBtn() {
      const plain = files.filter((f) => !f.generated);
      if (!plain.length) { expandBtn.style.display = "none"; return; }
      expandBtn.style.display = "";
      const anyCollapsed = plain.some((f) => !f.expanded);
      expandBtn.textContent = anyCollapsed ? "⊞ Expand all" : "⊟ Collapse all";
    }
    // apply repaints every expanded file in the current mode.
    function apply() {
      refreshModeBtn();
      for (const f of files) if (f.expanded && f.model) f.renderBody();
    }
    modeBtn.addEventListener("click", () => {
      mode = mode === "unified" ? "split" : "unified";
      setDiffMode(mode);
      apply();
    });
    // expandAll expands the collapsed files with CONCURRENCY workers.
    async function expandAll() {
      const pending = files.filter((f) => !f.expanded && !f.generated);
      let idx = 0;
      const worker = async () => { while (idx < pending.length) { const f = pending[idx++]; await f.expand(); } };
      await Promise.all(Array.from({ length: Math.min(CONCURRENCY, pending.length) || 1 }, worker));
    }
    expandBtn.addEventListener("click", () => {
      if (files.some((f) => !f.expanded && !f.generated)) expandAll();
      else for (const f of files) f.collapse();
    });
    fsBtn.addEventListener("click", (ev) => { ev.preventDefault(); openFullscreen(wrap, { live: true }); });
    for (const entry of shown) {
      const counts = el("span", { class: "diff-counts mono" }, []);
      const body = el("div", { class: "diff-file-body" }, []);
      const fileIcon = iconEl(iconName(entry.path), "diff-file-icon");
      const entryFb = fileFeedback.filter((fb) => fb.header && fb.header.file === entry.path);
      const pathHref = sideHref(entry.path, entry.status === "deleted");
      const pathEl = el(pathHref ? "a" : "span", Object.assign({ class: "mono diff-path" }, pathHref ? { href: pathHref } : {}), [entry.path]);
      if (pathHref) pathEl.addEventListener("click", (ev) => ev.stopPropagation());
      const genChip = el("span", { class: "chip" }, ["generated"]);
      const generated = isGeneratedFile(entry.path);
      const fhead = el("div", { class: "diff-file-head" }, [
        el("span", { class: "diff-status s-" + entry.status }, [diffStatusLabel(entry.status)]),
        ...(fileIcon ? [fileIcon] : []),
        pathEl,
        ...(generated ? [genChip] : []),
        ...(entryFb.length ? [el("span", { class: "chip chip-count" }, [entryFb.length + (entryFb.length === 1 ? " comment" : " comments")])] : []),
        counts,
        fullscreenBtn(async () => { if (!f.expanded) await f.expand(); return body; }),
      ]);
      body.style.display = "none";
      const lang = langForPath(entry.path);
      const f = { expanded: false, model: null, generated };
      f.renderBody = () => {
        if (!f.model) return;
        if (f.model.binary) { body.replaceChildren(el("div", { class: "notice" }, ["Binary file changed."])); return; }
        if (f.model.tooLarge) {
          const anyway = el("button", { class: "load-more", type: "button" }, ["Diff anyway"]);
          anyway.addEventListener("click", async () => {
            const restore = busyButton(anyway);
            try {
              f.model = await fileDiff(ctx, entry, true);
              counts.replaceChildren(el("span", { class: "cnt-add" }, ["+" + f.model.adds]), el("span", { class: "cnt-del" }, ["-" + f.model.dels]));
              f.renderBody();
            } catch (e) { restore(); }
          });
          body.replaceChildren(el("div", { class: "notice" }, ["File too large to diff. ", anyway]));
          return;
        }
        if (!f.model.hunks.length) {
          const kids = [el("div", { class: "empty" }, ["No line changes."])];
          if (entryFb.length) kids.push(offscreenBlock(entryFb, pr, fork));
          body.replaceChildren(...kids);
          return;
        }
        const anchor = entryFb.length ? anchorFeedback(entryFb, f.model.hunks) : { byKey: new Map(), offscreen: [] };
        const renderHunks = mode === "split" ? renderHunksSplit : renderHunksUnified;
        const diffBody = renderHunks(f.model.hunks, lang, { byKey: anchor.byKey }, (old, n) => sideHref(entry.path, old, n));
        const kids = [diffBody];
        if (anchor.offscreen.length) kids.push(offscreenBlock(anchor.offscreen, pr, fork));
        body.replaceChildren(...kids);
      };
      f.expand = async () => {
        f.expanded = true; body.style.display = ""; fhead.classList.add("open");
        refreshExpandBtn();
        if (!f.model) {
          body.replaceChildren(el("div", { class: "loading" }, [spinner()]));
          f.model = await fileDiff(ctx, entry);
          if (f.model.binary) counts.textContent = "binary";
          else if (f.model.tooLarge) counts.textContent = "large";
          else counts.replaceChildren(el("span", { class: "cnt-add" }, ["+" + f.model.adds]), el("span", { class: "cnt-del" }, ["-" + f.model.dels]));
          if (!f.generated && isGeneratedFile(entry.path, diffFirstLine(f.model))) { f.generated = true; fhead.insertBefore(genChip, counts); refreshExpandBtn(); }
        }
        f.renderBody();
      };
      f.collapse = () => { f.expanded = false; body.style.display = "none"; fhead.classList.remove("open"); refreshExpandBtn(); };
      fhead.addEventListener("click", () => { f.expanded ? f.collapse() : f.expand(); });
      files.push(f);
      wrap.append(el("div", { class: "diff-file" }, [fhead, body]));
    }
    apply();
    refreshExpandBtn();
    if (scanTruncated) wrap.append(el("div", { class: "notice" }, ["Over " + DIFF_FILE_CAP + " files changed; list truncated."]));
    else if (extra > 0) wrap.append(el("div", { class: "notice" }, [extra + " more not shown."]));
    return wrap;
  }

  // resolveTipCommit resolves a PR tip to a full sha here, preferring the recorded short tip over the live one.
  async function resolveTipCommit(ctx, field, short) {
    const { url, name } = prSide(field);
    if (url) return { status: "foreign" };
    if (!name) return { status: "unknown" };
    const live = await refTip(ctx, "refs/heads/" + name);
    if (!live) return { status: "absent" };
    if (short && live.startsWith(short)) return { status: "ok", sha: live, exact: true };
    const sha = short ? await resolveShortSha(ctx, short, () => walkHistory(ctx, live, DETAIL_WALK_CAP)) : null;
    return sha ? { status: "ok", sha, exact: true } : { status: "ok", sha: live, exact: false };
  }

  // MERGED_HEAD_PREFIX is the ref namespace pr merge keeps each merge head under, by the pull request's 12-character hash (GITREVIEW.md 1.5).
  const MERGED_HEAD_PREFIX = "refs/gitmsg/review/merged/";

  // resolveMergedRefs resolves a merged PR's merge-base and merge-head shorts to full shas, or null; the merged head ref answers for the head before the resolver.
  async function resolveMergedRefs(ctx, prShort, baseField, baseShort, headShort) {
    const { url, name } = prSide(baseField);
    if (url || !name) return null;
    const live = await refTip(ctx, "refs/heads/" + name);
    if (!live) return null;
    let commits = null;
    const walk = async () => (commits || (commits = await walkHistory(ctx, live, DETAIL_WALK_CAP)));
    const find = (short) => (live.startsWith(short) ? live : resolveShortSha(ctx, short, walk));
    const manifest = await manifestFor(ctx);
    const keptHead = (manifest && manifest[MERGED_HEAD_PREFIX + prShort]) || "";
    const baseSha = await find(baseShort);
    const headSha = /^[0-9a-f]{40}$/.test(keptHead) && keptHead.startsWith(headShort) ? keptHead : await find(headShort);
    return baseSha && headSha ? { baseSha, headSha } : null;
  }

  // PR_DIFF_NOTICE words the Files changed notices; the page layer carries the same sentences (site_pages_diff.go).
  const PR_DIFF_NOTICE = {
    noTips: "This pull request records no base or head tip, so no diff can be shown here.",
    mergeUnresolved: "The recorded merge range does not resolve in this bucket, so no diff can be shown here.",
    tipsUnresolved: "The base or head tips are not present in this bucket (a foreign fork, an unfetched branch or a version rebased away), so no diff can be shown here.",
  };

  // prDiffNotice builds the Files changed section with a one-line notice in place of the diff (design rule 5).
  function prDiffNotice(text) {
    return el("div", { class: "diff-section" }, [
      el("div", { class: "diff-head" }, [el("span", { class: "subject" }, ["Files changed"])]),
      el("div", { class: "notice" }, [text]),
    ]);
  }

  // prDiffSides gives the sides of a pull request diff: a head of another repository links on the base branch, and a base of another repository on the default branch.
  async function prDiffSides(ctx, header, headSha, baseSha) {
    const own = (field) => { const side = prSide(field); return side.url ? "" : side.name; };
    const base = own(header.base) || headBranchName(await headFor(ctx));
    return { head: { commit: headSha, branch: own(header.head) || base }, base: { commit: baseSha, branch: base } };
  }

  // prDiffSection builds the Files changed section of one PR version: the merge range of a merged final version, else its recorded tips; a range that does not resolve gets the notice.
  async function prDiffSection(ctx, prShort, header, final, fileFeedback) {
    if (!header) return null;
    // The merge range comes first: it stays on the base branch after the head is deleted.
    const hasMergeRange = final && (header.state || "") === "merged" && header["merge-base"] && header["merge-head"];
    if (hasMergeRange) {
      const m = await resolveMergedRefs(ctx, prShort, header.base, header["merge-base"], header["merge-head"]);
      if (m) {
        const baseTree = await commitTree(ctx, m.baseSha);
        const headTree = await commitTree(ctx, m.headSha);
        if (baseTree && headTree) {
          const entries = await diffTrees(ctx, baseTree, headTree);
          return diffSection(ctx, entries, "Files changed", [], fileFeedback, header, "", await prDiffSides(ctx, header, m.headSha, m.baseSha));
        }
      }
    }
    if (!header["head-tip"] || !header["base-tip"]) {
      // A merged PR with a recorded range that did not resolve is unresolvable here, not unrecorded.
      if (hasMergeRange) return prDiffNotice(PR_DIFF_NOTICE.mergeUnresolved);
      return prDiffNotice(PR_DIFF_NOTICE.noTips);
    }
    const headR = await resolveTipCommit(ctx, header.head, header["head-tip"]);
    const baseR = await resolveTipCommit(ctx, header.base, header["base-tip"]);
    // Only the final version may stand in a live tip for a recorded one; an older version shows its own tips or the notice.
    const resolved = headR.status === "ok" && baseR.status === "ok" && (final || (headR.exact && baseR.exact));
    if (!resolved) {
      return prDiffNotice(PR_DIFF_NOTICE.tipsUnresolved);
    }
    const headTree = await commitTree(ctx, headR.sha);
    const baseTree = await commitTree(ctx, baseR.sha);
    if (!headTree || !baseTree) return prDiffNotice("Tip commit objects are missing from this bucket.");
    const caveats = [];
    const mb = await resolveMergeBase(ctx, headR.sha, baseR.sha, DETAIL_WALK_CAP);
    let leftTree = baseTree;
    if (mb) { leftTree = await commitTree(ctx, mb) || baseTree; }
    else caveats.push("raw two-tip diff");
    if (!headR.exact) caveats.push("head branch advanced");
    if (!baseR.exact && !mb) caveats.push("base branch advanced");
    const entries = await diffTrees(ctx, leftTree, headTree);
    return diffSection(ctx, entries, "Files changed", caveats, fileFeedback, header, "", await prDiffSides(ctx, header, headR.sha, mb || baseR.sha));
  }

  // FORK_DIFF_NOTICE words the Files changed notices of a fork pull request; the page layer carries no fork rows.
  const FORK_DIFF_NOTICE = {
    pending: "This head is not in the site yet; the next push brings it.",
    tooLarge: "This head is too large for the site; open it in a clone.",
    unreadable: "The fork pack could not be loaded from this bucket.",
  };

  // forkDiffSection builds the Files changed section of a fork pull request version: the manifest head, read from the fork pack, against the base branch of this repository.
  async function forkDiffSection(ctx, fork, header, final, fileFeedback) {
    if (fork.pending) return prDiffNotice(FORK_DIFF_NOTICE.pending);
    if (fork.tooLarge) return prDiffNotice(FORK_DIFF_NOTICE.tooLarge);
    // The manifest head is the final version's head; an older version shows its own recorded head or the notice.
    const tip = final ? "" : (header["head-tip"] || "");
    if (!/^[0-9a-f]{40}$/.test(fork.head) || !fork.head.startsWith(tip)) return prDiffNotice(PR_DIFF_NOTICE.tipsUnresolved);
    const base = prSide(header.base, fork.repo, true).name;
    const baseSha = base ? await refTip(ctx, "refs/heads/" + base) : null;
    if (!baseSha) return prDiffNotice(PR_DIFF_NOTICE.tipsUnresolved);
    const headTree = await commitTree(ctx, fork.head);
    if (!headTree) return prDiffNotice(FORK_DIFF_NOTICE.unreadable);
    const baseTree = await commitTree(ctx, baseSha);
    if (!baseTree) return prDiffNotice("Tip commit objects are missing from this bucket.");
    const mb = await resolveMergeBase(ctx, fork.head, baseSha, DETAIL_WALK_CAP);
    const leftTree = (mb && await commitTree(ctx, mb)) || baseTree;
    const entries = await diffTrees(ctx, leftTree, headTree);
    return diffSection(ctx, entries, "Files changed", mb ? [] : ["raw two-tip diff"], fileFeedback, header, fork.repo);
  }

  // reviewSummarySection renders the review counts, status chip, reviewer chips and verdict feedback, or null; pr is the pull request header the feedback links files through, of the fork area when fork is set.
  function reviewSummarySection(summary, verdictFeedback, pr, fork) {
    const hasAny = summary.reviewers.length || summary.approved || summary.changesRequested || summary.pending;
    if (!hasAny) return null;
    const wrap = el("div", { class: "review-summary" }, []);
    const cards = (verdictFeedback || []).filter((fb) => fb.content || (fb.header && fb.header["review-state"])).map((fb) => feedbackCard(fb, false, pr, fork));
    wrap.append(cards.length ? sectionHead("review-summary-head", "Reviews", wrap) : el("div", { class: "review-summary-head" }, ["Reviews"]));
    const strip = el("div", { class: "review-summary-line" }, [
      el("span", { class: "meta" }, [summary.approved + " approved · " + summary.changesRequested + " changes requested · " + summary.pending + " pending"]),
    ]);
    if (summary.isApproved) strip.append(el("span", { class: "chip state open" }, ["ready to merge"]));
    else if (summary.isBlocked) strip.append(el("span", { class: "chip state closed" }, ["changes requested"]));
    wrap.append(strip);
    if (summary.reviewers.length) {
      const chips = el("div", { class: "review-chips" }, []);
      for (const r of summary.reviewers) {
        const icon = r.state === "approved" ? "✓ " : r.state === "changes-requested" ? "✗ " : "↩ ";
        const attrs = { class: "chip reviewer-chip verdict-" + r.state };
        if (r.email) attrs.href = searchHref("reviewer", r.email);
        chips.append(el(r.email ? "a" : "span", attrs, [icon + r.name + " · " + r.state]));
      }
      wrap.append(chips);
    }
    wrap.append(...cards);
    return wrap;
  }

  // commitChangesSection builds a commit's Changes section against its first parent, its files linked on the branch, else on the default branch.
  async function commitChangesSection(ctx, commit, branch) {
    let parentTree = null;
    if (commit.parents.length) parentTree = await commitTree(ctx, commit.parents[0]);
    const entries = await diffTrees(ctx, parentTree, commit.tree);
    const caveats = commit.parents.length > 1 ? ["vs first parent"] : [];
    const title = commit.parents.length === 0 ? "Changes (root commit)" : "Changes";
    const name = branch || headBranchName(await headFor(ctx));
    return diffSection(ctx, entries, title, caveats, null, null, "", { head: { commit: commit.hash, branch: name }, base: { commit: commit.parents[0] || "", branch: name } });
  }

  // setView replaces the #view contents.
  function setView(nodes) {
    const view = document.getElementById("view");
    view.replaceChildren(...nodes);
  }

  // highlightNav marks the active nav tab.
  function highlightNav(tab) {
    for (const a of document.querySelectorAll("#nav a[data-nav]")) {
      a.classList.toggle("active", a.getAttribute("data-nav") === tab);
    }
  }

  // ---- PM rendering (browser only) ----

  // RELEASE_DETAIL_SKIP are the header keys the assets section carries, so the trailer list leaves them out.
  const RELEASE_DETAIL_SKIP = ["artifacts", "artifact-url", "checksums", "sbom", "signed-by"];
  const ISSUE_STATES = [{ key: "all", label: "All" }, { key: "open", label: "Open" }, { key: "closed", label: "Closed" }];
  const PR_STATES = [{ key: "all", label: "All" }, { key: "open", label: "Open" }, { key: "merged", label: "Merged" }, { key: "closed", label: "Closed" }];
  // A chip with match takes the states it matches, else its key alone; the sidebar counts open milestones and sprints the same way (siteItemCounts).
  const MILESTONE_STATES = [{ key: "all", label: "All" }, { key: "open", label: "Open" }, { key: "closed", label: "Closed" }, { key: "canceled", label: "Cancelled", match: GSR.isCanceled }];
  const SPRINT_STATES = [{ key: "all", label: "All" }, { key: "open", label: "Open", match: (state) => GSR.isOpen("sprint", state) }, { key: "completed", label: "Completed" }, { key: "canceled", label: "Cancelled", match: GSR.isCanceled }];
  // filterState is the per-tab state filter selection, kept out of the route; each list opens on the work left, the number its sidebar count shows.
  const filterState = { issues: "open", prs: "open", milestones: "open", sprints: "open" };

  // assetRow renders one asset entry: a link when it has a gated href, else selectable mono text; a checksum or SBOM entry carries a reference chip with the release glyph.
  function assetRow(name, href, tag) {
    const kids = [el("span", { class: "mono selectable" }, [name])];
    if (tag) kids.push(chipEl({ kind: "reference", icon: "⏏", label: tag }));
    if (href) return el("a", { class: "asset-row", href, rel: "noopener" }, kids);
    return el("div", { class: "asset-row" }, kids);
  }

  // releaseAssetsSection renders a release's artifacts, checksums, SBOM and signing key, or null.
  function releaseAssetsSection(header) {
    const a = releaseAssets(header);
    if (!a.artifacts.length && !a.checksums && !a.sbom && !a.signedBy) return null;
    const wrap = el("div", { class: "assets" }, []);
    wrap.append(el("div", { class: "assets-head" }, ["Assets"]));
    if (a.artifacts.length) {
      const list = el("div", { class: "asset-list" }, []);
      for (const art of a.artifacts) list.append(assetRow(art.name, art.href));
      wrap.append(list);
    }
    const extra = el("div", { class: "asset-list" }, []);
    if (a.checksums) extra.append(assetRow(a.checksums.name, a.checksums.href, "checksums"));
    if (a.sbom) extra.append(assetRow(a.sbom.name, a.sbom.href, "SBOM"));
    if (extra.children.length) wrap.append(extra);
    if (a.signedBy) wrap.append(el("div", { class: "asset-signed" }, [
      chipEl({ kind: "provenance", class: "chip-signed", icon: "✓", label: "signed", title: a.signedBy }), " ", el("span", { class: "mono selectable" }, [a.signedBy]),
    ]));
    return wrap;
  }

  // repoUrlNode renders a repository URL as a link when it is browsable, else as text.
  function repoUrlNode(url) {
    return /^https:\/\//.test(url) ? el("a", { href: url, rel: "noopener" }, [url]) : url;
  }

  // embeddedQuotes renders a quote box for each cross-repo reference an item embeds, its source line naming the repository.
  function embeddedQuotes(item) {
    return embeddedRefs(item.commit, item.header).map((e) => quoteBox(e, true, ["from ", repoUrlNode(e.url)]));
  }

  // missingParentQuote renders the quote box of the excerpt an item carries of a same-repo parent that cannot be found, its source line naming the reference, or null.
  function missingParentQuote(item, ref) {
    const q = quotedRefFor(item.commit, ref);
    if (!q || !q.quoted) return null;
    const h = GSR.refTarget(ref, "");
    return quoteBox(q, true, ["in reply to ", h ? el("a", { href: commitRef(h, refBranch(ref)) }, [ref]) : ref]);
  }

  // commentCard renders one thread comment under the clamp; clamp gives the layout with a Raw toggle on the meta line, nav makes it clickable.
  function commentCard(item, branch, clamp, nav) {
    const target = branch || "gitmsg/social";
    const content = item.content ? renderCommitBody(item.content) : el("div", { class: "body" }, ["(no content)"]);
    const meta = metaRow(item, target);
    let parts;
    if (clamp) {
      const pane = el("div", {}, [content]);
      const modes = el("div", { class: "view-modes" }, [rawToggle(
        () => pane.replaceChildren(content),
        () => pane.replaceChildren(el("div", { class: "body raw-body" }, [item.rawMessage || ""])))]);
      parts = [el("div", { class: "detail-meta" }, [meta, modes]), clampNode(pane)];
    } else {
      parts = [meta, clampNode(content)];
    }
    parts.push(...embeddedQuotes(item));
    return card({ avatar: itemAvatar(item), glyph: typeGlyphEl(item, "social"), variant: "comment", parts, nav: nav ? { hash: item.commit.hash, branch: target } : null });
  }

  // commentRow places depth rail guides to a comment card's left.
  function commentRow(item, depth, branch, clamp, nav) {
    if (depth <= 0) return commentCard(item, branch, clamp, nav);
    const rail = el("div", { class: "thread-rail" }, []);
    for (let i = 0; i < depth; i++) rail.append(el("span", { class: "rail-guide" }, []));
    return el("div", { class: "comment-row" }, [rail, commentCard(item, branch, clamp, nav)]);
  }

  // threadSection renders a comment thread as a flat chronological list with rail guides under its heading, or null.
  function threadSection(thread, heading) {
    const flat = flattenThread(thread);
    if (!flat.length) return null;
    const wrap = el("div", { class: "thread" }, []);
    wrap.append(sectionHead("thread-head", heading + " (" + flat.length + ")", wrap));
    for (const row of flat) wrap.append(commentRow(row.comment, row.depth));
    return wrap;
  }

  // itemThreadSection loads the same-repo comments, the retracted ones included, from the full index or a loose walk up to DETAIL_WALK_CAP, and groups them under the item: the Comments of an item, the Replies of a comment.
  async function itemThreadSection(ctx, item) {
    const social = await loadExtItemsAll(ctx, "social", DETAIL_WALK_CAP, true);
    const comments = social.filter((i) => i.header && i.header.original);
    const thread = groupThread(item, comments);
    await hydrateItems(ctx, flattenThread(thread).map((r) => r.comment));
    return threadSection(thread, isComment(item) ? "Replies" : "Comments");
  }

  // replyContextSection renders a reply's ancestor chain root-first above its permalink, each parent as an excerpt with no text button, a parent that cannot be found as the quote its carrier holds, or null.
  async function replyContextSection(ctx, item, branch) {
    if (!parentRef(item.header)) return null;
    let chain;
    try { chain = (await resolveAncestors(ctx, item, branch)).chain; } catch (e) { chain = [{ missing: parentRef(item.header), carrier: item }]; }
    // Resolved ancestors come from the metadata index (body-less); fetch bodies, which hold the quotes of a carrier.
    await hydrateItems(ctx, chain.map((c) => c.item || c.carrier));
    let depth = 0;
    const rows = chain.map((c) => (c.missing ? missingParentQuote(c.carrier, c.missing) : commentRow(c.item, Math.min(depth++, GSR.threadMaxDepth), c.branch, true, true))).filter(Boolean);
    if (!rows.length) return null;
    const wrap = el("div", { class: "thread reply-context" }, []);
    wrap.append(el("div", { class: "thread-head" }, [el("span", {}, ["In reply to"])]), ...rows);
    return wrap;
  }

  // enrichDetail appends a producer's section after first paint, so no bounded walk gates it; a null or failed producer hands its place null, so a placeholder never stays.
  function enrichDetail(root, producer, place) {
    Promise.resolve().then(producer).then((node) => {
      if (node) { if (place) place(node); else root.append(node); }
      else if (place) place(null);
    }).catch(() => { if (place) place(null); /* enrichment is best-effort; the base detail already painted */ });
  }

  // detailTab names an item's nav tab: a milestone or sprint has its own list, every other item its branch's tab.
  function detailTab(cv, item) {
    const type = laneType(item, cv.ext);
    return cv.ext === "pm" && (type === "milestone" || type === "sprint") ? type + "s" : cv.tab;
  }

  // withLinkHeader returns an item with a header in place of its own and of its latest version, the version the detail opens on.
  function withLinkHeader(item, header) {
    const versions = (item.versions || []).map((v, i, all) => (i === all.length - 1 ? Object.assign({}, v, { header }) : v));
    return Object.assign({}, item, { header, versions });
  }

  // itemDetail paints the base detail as soon as the item resolves, then enriches sections in the background.
  // paint is the caller's generation-guarded setView, so a superseded search never repaints over a newer view; onTab, guarded the same way, takes the item's nav tab.
  async function itemDetail(ctx, hash, branch, paint, onTab) {
    const cv = COMMIT_VIEW[branch];
    const show = paint || setView;
    const onProgress = (visited) => show([el("div", { class: "loading" }, [spinner(), " " + visited + " commits scanned"])]);
    const { item: found, items } = await findItemDeep(ctx, cv.ext, hash, onProgress);
    // A pm item and its latest version show the links of pmLinkHeaders, its inverse links included.
    const own = found && cv.ext === "pm" ? withLinkHeader(found, pmLinkHeaders(items.includes(found) ? items : items.concat([found])).get(found) || found.header) : found;
    // A pull request of a registered fork is in the fork area, not on the review branch.
    const forkPull = !own && cv.ext === "review" ? await findForkPull(ctx, hash) : null;
    const item = own || forkPull;
    if (!item) return [el("div", { class: "err" }, [cv.label + " not found."])];
    if (forkPull) await hydrateForkPull(ctx, forkPull);
    const tab = detailTab(cv, item);
    if (onTab) onTab(tab);
    const skip = cv.ext === "release" ? RELEASE_DETAIL_SKIP : [];
    // A feedback's file row links through the branches of its pull request.
    const pr = laneType(item, cv.ext) === "feedback" ? feedbackPullRequest(items, item) : null;
    const nodes = detailView(item, { tab, branch, pr: pr ? pr.header : null, focus: isComment(item) }, skip, ctx);
    const root = nodes[0];
    root.__subject = headSubject(item.header, cv.ext, itemSubject(item));
    root.__hasPage = hasItemPage(item, cv.ext);
    root.append(...embeddedQuotes(item));
    if (cv.ext === "release") {
      const sec = releaseAssetsSection(item.header);
      if (sec) root.append(sec);
    }
    enrichDetail(root, () => replyContextSection(ctx, item, branch),
      (node) => { if (node) root.insertBefore(node, root.children[1] || null); });
    // Each section fills a slot reserved in the page's order, so the order does not depend on which producer finishes first.
    const slot = () => { const s = el("div", {}, []); root.append(s); return s; };
    const fill = (s) => (node) => { if (node) s.replaceWith(node); else s.remove(); };
    if (cv.ext === "pm") {
      enrichDetail(root, async () => {
        const wrap = el("div", {}, []);
        for (const extra of await pmDetailExtras(ctx, item, items)) wrap.append(extra);
        return wrap.childNodes.length ? wrap : null;
      }, fill(slot()));
    }
    if (branch === "gitmsg/review" && laneType(item, "review") === "pull-request") {
      enrichDetail(root, async () => {
        const fb = prFeedback(items, item);
        const [forks] = await Promise.all([loadForkPulls(ctx), hydrateItems(ctx, fb.all)]);
        const summary = reviewSummary(fb.all, item.header.reviewers || "", item.fork ? item.fork.repo : "", reviewTrusted(forks));
        return reviewSummarySection(summary, fb.nonFile, item.header, item.fork && item.fork.repo);
      }, fill(slot()));
      const versions = item.versions && item.versions.length ? item.versions : [{ header: item.header }];
      const file = prFeedback(items, item).file;
      // changesFor builds one version's Changes section; a throw resolves to the notice, so the section never goes blank.
      const changesFor = async (i) => {
        const final = i === versions.length - 1;
        try {
          await hydrateItems(ctx, file);
          if (item.fork) return await forkDiffSection(ctx, item.fork, versions[i].header, final, file);
          return await prDiffSection(ctx, item.commit.short, versions[i].header, final, file);
        } catch (e) { return prDiffNotice(item.fork ? FORK_DIFF_NOTICE.unreadable : "The changes could not be loaded from this bucket."); }
      };
      // The changes slot holds a spinner while the trees and blobs load, and again while a selected version loads.
      const pendingChanges = () => el("div", { class: "changes-pending" }, [spinner()]);
      let changes = slot(), gen = 0;
      changes.replaceWith(changes = pendingChanges());
      // showChanges replaces the section with the selected version's; a selection that a later one superseded paints nothing.
      const showChanges = (i) => {
        const g = ++gen;
        if (!changes.classList.contains("changes-pending")) changes.replaceWith(changes = pendingChanges());
        enrichDetail(root, () => changesFor(i), (node) => {
          if (!node || g !== gen) return;
          changes.replaceWith(node);
          changes = node;
        });
      };
      showChanges(versions.length - 1);
      root.__onVersion = showChanges;
    }
    // The social walk can be large, so the thread enriches last, into the last slot.
    enrichDetail(root, () => itemThreadSection(ctx, item), fill(slot()));
    return nodes;
  }

  // LIST_WINDOW is the rows one window of a client-paginated list adds.
  const LIST_WINDOW = 100;

  // windowedRows draws the first LIST_WINDOW rows into box, or rows rounded up to whole windows, with a Load more (n) button under them for the next window; hydrate, when given, fills the bodies of the drawn rows and redraws them, and the first fill's promise is returned.
  function windowedRows(box, items, rowFn, emptyText, hydrate, rows) {
    const gen = box.__window = (box.__window || 0) + 1;
    let shown = Math.max(1, Math.ceil((rows || 0) / LIST_WINDOW)) * LIST_WINDOW;
    // draw paints the shown rows and the control for the rest.
    const draw = () => {
      box.replaceChildren(...renderList(items.slice(0, shown), rowFn, emptyText));
      const rest = items.length - shown;
      if (rest <= 0) return;
      const btn = el("button", { class: "load-more", type: "button" }, ["Load more (" + rest + ")"]);
      btn.addEventListener("click", (ev) => { if (ev && ev.stopPropagation) ev.stopPropagation(); shown += LIST_WINDOW; fill(); });
      box.append(el("div", { class: "load-more-wrap" }, [btn]));
    };
    // fill draws, then hydrates the shown rows and draws them again while this window is still the box's.
    const fill = () => {
      draw();
      if (!hydrate) return null;
      const at = shown;
      return hydrate(items.slice(0, shown)).then(() => { if (box.__window === gen && shown === at) draw(); }).catch(() => {});
    };
    return fill();
  }

  // TAB_KIND gives the item type and the extension of each list with state chips.
  const TAB_KIND = { issues: ["issue", "pm"], prs: ["pull-request", "review"], milestones: ["milestone", "pm"], sprints: ["sprint", "pm"] };

  // stateGlyphEl renders the glyph of an item type in a state, tinted as on a card.
  function stateGlyphEl(type, ext, state) { return typeGlyphEl({ header: { type, state } }, ext); }

  // stateMatch returns the test of a state chip: its match, else the state of its key.
  function stateMatch(chip) { return chip.match || ((state) => state === chip.key); }

  // filteredListView renders a state chip bar with exact counts and the text button above a client-paginated list; hydrate, when given, fills the excerpts of the drawn cards.
  function filteredListView(items, cardFn, tab, states, emptyText, hydrate) {
    const counts = stateCounts(items);
    const bar = el("div", { class: "filter-bar" }, []);
    const listBox = el("div", {}, []);
    const outer = el("div", {}, []);
    outer.append(cardsHeading(tab, outer, bar, tab === "issues" ? issuesSwitch("list") : null), listBox);
    const chips = [];
    let rows = placeRows(tab);
    // render applies the selected state filter; the first render draws the rows of the place of the list.
    function render() {
      const sel = filterState[tab] || "all";
      const chosen = states.find((s) => s.key === sel);
      const shown = !chosen || sel === "all" ? items : items.filter((it) => stateMatch(chosen)(GSR.itemState(it.header && it.header.state)));
      const filled = windowedRows(listBox, shown, cardFn, items.length ? "Nothing matches this filter." : emptyText, hydrate, rows);
      rows = 0;
      if (!outer.__hydrated) outer.__hydrated = filled;
      for (const c of chips) c.classList.toggle("active", c._key === sel);
    }
    for (const s of states) {
      const n = s.key === "all" ? counts.total : Object.keys(counts.byState).filter(stateMatch(s)).reduce((sum, k) => sum + counts.byState[k], 0);
      const kind = TAB_KIND[tab];
      const glyph = kind && s.key !== "all" ? stateGlyphEl(kind[0], kind[1], s.key) : null;
      const chip = el("button", { class: "filter-chip", type: "button" }, [...(glyph ? [glyph] : []), s.label + " " + n]);
      chip._key = s.key;
      chip.addEventListener("click", () => { filterState[tab] = s.key; render(); });
      chips.push(chip);
      bar.append(chip);
    }
    render();
    return [outer];
  }

  // pmGroupCard renders a milestone or sprint: its author line with the pill of a state other than open, its chip row with its counts and the issue count, its head and its excerpt, then its member issues, a window at a time (windowedRows).
  function pmGroupCard(item, members, kind, counts) {
    const subject = itemSubject(item);
    const h = item.header || {};
    const head = cardHead(commitRef(item.commit.hash, "gitmsg/pm"), subject || "(untitled)");
    const state = GSR.itemState(h.state);
    const meta = leadMeta(item, "gitmsg/pm", state !== "open" && state !== "planned" ? stateChip(state) : null);
    const header = Object.assign({ type: kind }, h);
    const rows = members.length ? el("div", {}, []) : null;
    if (rows) windowedRows(rows, members, issueMemberRow, "");
    return card({ avatar: itemAvatar(item), glyph: typeGlyphEl({ header }, "pm"), variant: "pm-group", parts: [meta, chipRow(itemChips(header, "pm", { subject: chipSubject, type: chipType, more: commitRef(item.commit.hash, "gitmsg/pm"), issues: members.length }), counts), head, excerptBlock(cardBody(item)), rows], nav: { hash: item.commit.hash, branch: "gitmsg/pm" } });
  }

  // issuesBody renders the state-filtered issue list as a node array, each card with the links of pmLinkHeaders; hydrate fills the excerpts of the drawn cards.
  function issuesBody(pmItems, counts, hydrate) {
    const g = groupPM(pmItems);
    const hier = buildIssueHierarchy(g.issues);
    const linked = pmLinkHeaders(pmItems);
    const row = (it) => issueCard(Object.assign({}, it, { header: linked.get(it) || it.header }), (hier.childrenOf.get(it.commit.short) || []).length, countsFor(counts, it.commit.short));
    return filteredListView(g.issues, row, "issues", ISSUE_STATES, LIST_EMPTY.issues, hydrate);
  }

  // versionKey extracts a milestone's leading dotted version as numbers, or null.
  function versionKey(item) {
    const m = /(\d+(?:\.\d+)+|\d+)/.exec(itemSubject(item) || "");
    return m ? m[1].split(".").map(Number) : null;
  }
  // compareVersionDesc orders milestones by version, highest first; unversioned ones fall to the end.
  function compareVersionDesc(a, b) {
    const va = versionKey(a.item), vb = versionKey(b.item);
    if (!va && !vb) return (b.item.effectiveTime || 0) - (a.item.effectiveTime || 0);
    if (!va) return 1;
    if (!vb) return -1;
    for (let i = 0; i < Math.max(va.length, vb.length); i++) {
      const d = (vb[i] || 0) - (va[i] || 0);
      if (d) return d;
    }
    return 0;
  }

  // compareSprintStart orders two sprint groups as the CLI does (sprintOrder in items.go): the start date descending, a sprint with no start date last, then the 12-character hash descending.
  function compareSprintStart(a, b) {
    const sa = (a.item.header && a.item.header.start) || "", sb = (b.item.header && b.item.header.start) || "";
    if (!sa !== !sb) return sa ? -1 : 1;
    return GSR.compareStrings(sb, sa) || GSR.compareStrings(b.item.commit.hash.slice(0, 12), a.item.commit.hash.slice(0, 12));
  }

  // dedupePmGroups merges duplicate imports of a milestone or sprint into [{ item, members }] sorted by cmp.
  function dedupePmGroups(groupItems, byHash, cmp) {
    const byKey = new Map();
    for (const it of groupItems) {
      const key = (it.header && it.header["origin-url"]) || itemSubject(it) || it.commit.hash;
      let e = byKey.get(key);
      if (!e) { e = { item: it, hashes: [] }; byKey.set(key, e); }
      else if ((it.effectiveTime || 0) > (e.item.effectiveTime || 0)) e.item = it;
      e.hashes.push(it.commit.short);
    }
    const out = [];
    for (const e of byKey.values()) {
      const seen = new Set(), members = [];
      for (const hash of e.hashes) for (const m of (byHash.get(hash) || [])) {
        if (!seen.has(m.commit.hash)) { seen.add(m.commit.hash); members.push(m); }
      }
      out.push({ item: e.item, members });
    }
    out.sort(cmp || ((a, b) => (b.item.effectiveTime || 0) - (a.item.effectiveTime || 0)));
    return out;
  }

  // milestonesBody renders one deduped card per milestone, highest version first, each with its counts; hydrate fills the excerpts of the drawn cards.
  function milestonesBody(pmItems, counts, hydrate) {
    const g = groupPM(pmItems);
    const groups = dedupePmGroups(g.milestones, g.byMilestone, compareVersionDesc);
    if (!groups.length) return [headingRow("milestones"), el("div", { class: "empty" }, [LIST_EMPTY.milestones])];
    const members = new Map(groups.map((x) => [x.item, x.members]));
    return filteredListView(groups.map((x) => x.item), (it) => pmGroupCard(it, members.get(it), "milestone", countsFor(counts, it.commit.short)), "milestones", MILESTONE_STATES, LIST_EMPTY.milestones, hydrate);
  }
  // sprintsBody renders one deduped card per sprint, in the order of compareSprintStart, each with its counts; hydrate fills the excerpts of the drawn cards.
  function sprintsBody(pmItems, counts, hydrate) {
    const g = groupPM(pmItems);
    const groups = dedupePmGroups(g.sprints, g.bySprint, compareSprintStart);
    if (!groups.length) return [headingRow("sprints"), el("div", { class: "empty" }, [LIST_EMPTY.sprints])];
    const members = new Map(groups.map((x) => [x.item, x.members]));
    return filteredListView(groups.map((x) => x.item), (it) => pmGroupCard(it, members.get(it), "sprint", countsFor(counts, it.commit.short)), "sprints", SPRINT_STATES, LIST_EMPTY.sprints, hydrate);
  }

  // ---- PM board / milestone-sprint detail / sub-issues ----

  // progressBar renders an "n closed of m" line with a filled bar.
  function progressBar(closed, total) {
    const pct = total ? Math.round((closed / total) * 100) : 0;
    const wrap = el("div", { class: "pm-progress" }, []);
    wrap.append(el("div", { class: "pm-bar" }, [el("div", { class: "pm-bar-fill", style: "width:" + pct + "%" }, [])]));
    wrap.append(el("span", { class: "pm-progress-label mono" }, [total ? (closed + " closed of " + total) : "no issues"]));
    return wrap;
  }

  // issueMemberRow renders a state chip and linked subject for a member issue.
  function issueMemberRow(item) {
    const subject = itemSubject(item);
    return el("div", { class: "pm-member" }, [
      stateChip(GSR.itemState(item.header && item.header.state)), " ",
      el("a", { href: commitRef(item.commit.hash, "gitmsg/pm") }, [subject || "(untitled)"]),
    ]);
  }

  // pmMembersSection renders a milestone's or sprint's member list with a count and progress bar, a window of rows at a time.
  function pmMembersSection(headLabel, members) {
    const wrap = el("div", { class: "pm-members" }, []);
    wrap.append(el("div", { class: "pm-members-head" }, [headLabel + " (" + members.length + ")"]));
    const p = pmProgress(members);
    wrap.append(progressBar(p.closed, p.total));
    if (members.length) {
      const rows = el("div", {}, []);
      windowedRows(rows, members, issueMemberRow, "");
      wrap.append(rows);
    }
    return wrap;
  }

  // subIssuesSection renders an issue's direct children with a progress bar, or null.
  function subIssuesSection(children) {
    if (!children.length) return null;
    const p = pmProgress(children);
    const open = p.total - p.closed;
    const wrap = el("div", { class: "pm-subissues" }, []);
    wrap.append(el("div", { class: "pm-subissues-head" }, ["Sub-issues (" + open + " open, " + p.closed + " closed)"]));
    wrap.append(progressBar(p.closed, p.total));
    for (const c of children) wrap.append(issueMemberRow(c));
    return wrap;
  }

  // pmDetailExtras builds the member, relationship and sub-issue sections for a pm item detail.
  async function pmDetailExtras(ctx, item, items) {
    const type = laneType(item, "pm");
    const issues = items.filter((i) => laneType(i, "pm") === "issue");
    const out = [];
    if (type === "milestone") {
      const g = groupPM(items);
      const members = g.byMilestone.get(item.commit.short) || [];
      await hydrateItems(ctx, members);
      out.push(pmMembersSection("Linked Issues", members));
    } else if (type === "sprint") {
      const g = groupPM(items);
      const members = g.bySprint.get(item.commit.short) || [];
      await hydrateItems(ctx, members);
      out.push(pmMembersSection("Sprint Backlog", members));
    } else {
      const subs0 = buildIssueHierarchy(issues).childrenOf.get(item.commit.short) || [];
      await hydrateItems(ctx, subs0);
      const sub = subIssuesSection(subs0);
      if (sub) out.push(sub);
    }
    return out.filter(Boolean);
  }

  // boardCard renders the tile of an issue in a board column, its labels the facet chips of its chip row, each linked to its search; a tile is not a card.
  function boardCard(item) {
    const subject = itemSubject(item);
    // No glyph on a tile: everything on the board is an issue, and the lane carries the state.
    const titleLine = el("span", { class: "tile-title" }, [el("a", { class: "subject", href: commitRef(item.commit.hash, "gitmsg/pm") }, [subject || "(untitled)"])]);
    const facets = itemChips(item.header, "pm").filter((c) => c.kind === "facet");
    const labelRow = facets.length ? el("div", { class: "tile-labels" }, facets.map(chipEl)) : null;
    const tile = el("div", { class: "tile" }, [el("div", { class: "card-head" }, [titleLine])]);
    if (labelRow) tile.append(labelRow);
    return cardNav(tile, item.commit.hash, "gitmsg/pm");
  }

  // BOARD_ITEM_CAP bounds the cards a column cell shows before "show N more".
  const BOARD_ITEM_CAP = 7;

  // boardColumnEl renders one board column with its header, count, WIP and capped cards; a column with no issues starts collapsed.
  function boardColumnEl(col, issues, state, cellKey, onChange) {
    const collapsed = state.colCollapsed(col.name, !col.issues.length);
    const column = el("div", { class: "board-col" + (collapsed ? " board-col-collapsed" : "") }, []);
    const head = el("div", { class: "board-col-head" }, []);
    const caret = el("button", { class: "board-col-toggle", type: "button", "aria-label": collapsed ? "Expand column" : "Collapse column" }, [collapsed ? "▸" : "▾"]);
    caret.addEventListener("click", (e) => { e.stopPropagation(); state.toggleCol(col.name, !col.issues.length); onChange(); });
    const glyph = stateGlyphEl("issue", "pm", /(^|\s)state:closed(\s|$)/.test(col.filter || "") ? "closed" : "open");
    head.append(caret, ...(glyph ? [glyph] : []), el("span", { class: "board-col-name" }, [col.name + " " + issues.length + (col.wip ? " / " + col.wip : "")]));
    if (col.wip && issues.length > col.wip) head.append(el("span", { class: "chip board-wip-over" }, ["over WIP"]));
    const hide = el("button", { class: "board-col-hide", type: "button", "aria-label": "Hide column", title: "Hide column" }, ["✕"]);
    hide.addEventListener("click", (e) => { e.stopPropagation(); state.hideCol(col.name); onChange(); });
    head.append(hide);
    column.append(head);
    if (collapsed) return column;
    if (!issues.length) { column.append(el("div", { class: "board-empty mono" }, ["—"])); return column; }
    const expanded = state.expandedCells.has(cellKey);
    const shown = expanded ? issues : issues.slice(0, BOARD_ITEM_CAP);
    for (const it of shown) column.append(boardCard(it));
    if (issues.length > BOARD_ITEM_CAP) {
      const more = el("button", { class: "board-more load-more", type: "button" }, [expanded ? "show less" : "show " + (issues.length - BOARD_ITEM_CAP) + " more"]);
      more.addEventListener("click", (e) => { e.stopPropagation(); state.toggleCell(cellKey); onChange(); });
      column.append(more);
    }
    return column;
  }

  // boardScrollBox wraps the column row in a box whose edge fades mark the columns scrolled out of view.
  function boardScrollBox(grid) {
    const box = el("div", { class: "board-scroll" }, [grid]);
    // sync shows a fade only on an edge that clips columns; the first run waits for layout.
    const sync = () => {
      const max = (grid.scrollWidth || 0) - (grid.clientWidth || 0);
      box.classList.toggle("board-clip-left", grid.scrollLeft > 1);
      box.classList.toggle("board-clip-right", grid.scrollLeft < max - 1);
    };
    grid.addEventListener("scroll", sync);
    if (typeof ResizeObserver !== "undefined") new ResizeObserver(sync).observe(grid);
    if (typeof setTimeout === "function") setTimeout(sync, 0);
    return box;
  }

  // boardGrid renders the visible columns, each from its own issues or the lane subset laneOf gives, in a scroll box.
  function boardGrid(columns, laneOf, state, keyPrefix, onChange) {
    const grid = el("div", { class: "board" }, []);
    for (const col of columns) {
      if (state.hiddenCols.has(col.name)) continue;
      const issues = laneOf ? (laneOf.get(col.name) || []) : col.issues;
      grid.append(boardColumnEl(col, issues, state, keyPrefix + "\x00" + col.name, onChange));
    }
    return boardScrollBox(grid);
  }

  // newBoardState builds the session-only board UI state; a reader's column toggle outlives the empty default.
  function newBoardState() {
    const s = {
      colChoices: new Map(), hiddenCols: new Set(), collapsedLanes: new Set(), expandedCells: new Set(),
      colCollapsed: (n, empty) => s.colChoices.has(n) ? s.colChoices.get(n) : empty,
      toggleCol: (n, empty) => { s.colChoices.set(n, !s.colCollapsed(n, empty)); },
      hideCol: (n) => s.hiddenCols.add(n),
      showCol: (n) => s.hiddenCols.delete(n),
      toggleLane: (l) => { s.collapsedLanes.has(l) ? s.collapsedLanes.delete(l) : s.collapsedLanes.add(l); },
      toggleCell: (k) => { s.expandedCells.has(k) ? s.expandedCells.delete(k) : s.expandedCells.add(k); },
    };
    return s;
  }

  // boardBody renders the board with a group-by swimlane control and session-only column state.
  function boardBody(issues, config) {
    const board = buildBoard(issues, config);
    const state = newBoardState();
    const outer = el("div", { class: "board-view" }, []);
    // The group-by chips ride the heading line, as the filters of every list view do; the chips say what they group by.
    const controls = el("div", { class: "board-controls" }, []);
    outer.append(headingRow("issues", el("div", { class: "page-actions" }, [controls, issuesSwitch("board")])));
    const body = el("div", {}, []);
    outer.append(body);
    let field = GSR.swimlaneFields().indexOf(board.defaultSwimlane) >= 0 ? board.defaultSwimlane : "";
    const rerender = () => draw();
    // draw rebuilds the controls and the flat or laned board.
    function draw() {
      controls.replaceChildren();
      for (const f of GSR.swimlaneFields()) {
        const chip = el("button", { class: "filter-chip" + (f === field ? " active" : ""), type: "button" }, [SWIMLANE_LABELS[f]]);
        chip.addEventListener("click", () => { field = f; draw(); });
        controls.append(chip);
      }
      for (const col of board.columns) {
        if (!state.hiddenCols.has(col.name)) continue;
        const restore = el("button", { class: "filter-chip board-col-restore", type: "button" }, ["+ " + col.name]);
        restore.addEventListener("click", () => { state.showCol(col.name); draw(); });
        controls.append(restore);
      }
      if (!field) { body.replaceChildren(boardGrid(board.columns, null, state, "flat", rerender)); return; }
      const lanes = swimlaneOrder(issues, field);
      const sections = [el("div", { class: "board-groupby-indicator mono" }, ["grouped by " + field])];
      const laneMembers = new Map();
      const laneEls = new Map();
      for (const lane of lanes) {
        const laneOf = new Map();
        let any = 0, visibleAny = 0;
        for (const col of board.columns) {
          const members = groupBySwimlane(col.issues, field, [lane]).get(lane) || [];
          laneOf.set(col.name, members);
          any += members.length;
          if (!state.hiddenCols.has(col.name)) visibleAny += members.length;
        }
        // A lane whose members all sit in hidden columns would render empty.
        if (visibleAny) laneMembers.set(lane, { laneOf, any });
      }
      if (laneMembers.size > 1) {
        const index = el("div", { class: "board-lane-index mono" }, []);
        for (const [lane, m] of laneMembers) {
          const link = el("button", { class: "board-lane-jump", type: "button" }, [swimlaneLabel(lane, issues, field) + " (" + m.any + ")"]);
          link.addEventListener("click", () => { const t = laneEls.get(lane); if (t && t.scrollIntoView) t.scrollIntoView({ behavior: "smooth", block: "start" }); });
          index.append(link);
        }
        sections.push(index);
      }
      for (const [lane, m] of laneMembers) {
        const collapsed = state.collapsedLanes.has(lane);
        const section = el("div", { class: "board-lane" + (collapsed ? " board-lane-collapsed" : "") }, []);
        laneEls.set(lane, section);
        const laneHead = el("div", { class: "board-lane-head", role: "button", tabindex: "0" }, [
          el("span", { class: "board-lane-caret" }, [collapsed ? "▸" : "▾"]),
          el("span", {}, [swimlaneLabel(lane, issues, field) + " (" + m.any + ")"]),
        ]);
        laneHead.addEventListener("click", () => { state.toggleLane(lane); draw(); });
        section.append(laneHead);
        if (!collapsed) section.append(boardGrid(board.columns, m.laneOf, state, "lane:" + lane, rerender));
        sections.push(section);
      }
      body.replaceChildren(...sections);
    }
    draw();
    return outer;
  }

  // boardView loads the full pm set and the board config and renders the board.
  async function boardView(ctx) {
    const issuesOf = (items) => items.filter((i) => laneType(i, "pm") === "issue");
    const [all, config] = await Promise.all([loadExtItemsAll(ctx, "pm"), loadSiteConfig(ctx)]);
    return [boardBody(issuesOf(all), config)];
  }

  // highlightFrag wraps the first case-insensitive match of query in a mark, returning children for el.
  function highlightFrag(str, query) {
    const s = str || "";
    const q = (query || "").trim();
    if (!q) return [s];
    const idx = s.toLowerCase().indexOf(q.toLowerCase());
    if (idx < 0) return [s];
    return [s.slice(0, idx), el("mark", { class: "search-mark" }, [s.slice(idx, idx + q.length)]), s.slice(idx + q.length)];
  }

  // searchSnippet returns a highlighted excerpt when the match is in the body or labels, not the subject.
  function searchSnippet(item, query) {
    const q = (query || "").trim().toLowerCase();
    if (!q) return null;
    const subject = itemSubject(item);
    if (subject.toLowerCase().indexOf(q) !== -1) return null;
    let hay = item.content || "", idx = hay.toLowerCase().indexOf(q);
    if (idx === -1) {
      const lbl = (item.header && item.header.labels) || "";
      if (lbl.toLowerCase().indexOf(q) !== -1) { hay = "labels: " + lbl; idx = hay.toLowerCase().indexOf(q); }
    }
    if (idx === -1) return null;
    const start = Math.max(0, idx - 32), end = Math.min(hay.length, idx + q.length + 32);
    const frag = (start > 0 ? "…" : "") + hay.slice(start, end).replace(/\n+/g, " ") + (end < hay.length ? "…" : "");
    return el("div", { class: "search-snippet meta" }, highlightFrag(frag, query));
  }

  // typeCard renders an item as the card its list draws: a milestone or sprint as a group card, a commit as a commit card, any other item as the card of its extension.
  function typeCard(item, ext) {
    const type = facetType(item, ext);
    if (ext === "pm" && (type === "milestone" || type === "sprint")) return pmGroupCard(item, [], type, null);
    if (ext === "code") return commitCard(item.commit, item._branch || "", { chip: true });
    if (ext === "memo") return memoCard(item, null);
    return timelineCard(Object.assign({}, item, { _ext: ext }), null);
  }

  // searchResultCard renders one search hit as the card of its type, its subject highlighted, then the snippet of a match in its body or labels.
  function searchResultCard(item, group, query) {
    const node = typeCard(item, group.ext);
    const subject = node.querySelector("a.subject");
    if (subject) subject.replaceChildren(...highlightFrag(subject.textContent, query));
    const snippet = searchSnippet(item, query);
    if (snippet) node.append(snippet);
    return node;
  }

  // searchResults renders the flat recency lane, or per-extension sections when grouped.
  function searchResults(res, query, grouped) {
    if (!res.total) {
      const shown = query || res.query;
      return [el("div", { class: "empty" }, [shown ? "No results for “" + shown + "”." : "No items match the selected filters."])];
    }
    const out = [];
    if (grouped) {
      for (const g of res.groups) {
        out.push(el("div", { class: "search-group-head" }, [g.label + " (" + g.count + ")"]));
        for (const it of g.items) out.push(searchResultCard(it, g, query));
      }
    } else {
      for (const f of res.flat) out.push(searchResultCard(f.item, f.group, query));
    }
    return out;
  }

  // searchHelp renders the pre-query help and a scope note for the current tier.
  function searchHelp(corpus) {
    const box = el("div", { class: "search-help empty" }, []);
    box.append(el("div", {}, ["Search loaded issues, pull requests, posts, releases, memos, and code commits by subject, content, author, or labels."]));
    box.append(el("div", { class: "search-help-scope" }, ["Filter with type:issue, state:open, author:alice, assignee:alice, reviewer:bob, label:bug, or @alice — then refine with the facet chips."]));
    box.append(el("div", { class: "search-help-scope" }, ["Find by commit with hash:abc1234 (or a bare 7-40 hex hash), and narrow by date with after:2026-01-01 or before:2026-12-31."]));
    let scope = "All history is loaded; search covers every item in this bucket (code commits match by subject and author).";
    if (corpus.truncated || corpus.light || corpus.hasOlder) scope = "Recent items are searched by subject, author, and labels; use Load full search index to cover all history and match message bodies (code commits stay subject-level).";
    box.append(el("div", { class: "search-help-scope" }, [scope]));
    return box;
  }

  // searchInputEl is the mounted search box the "/" shortcut focuses.
  let searchInputEl = null;
  // focusSearchInput focuses the current search box if one is mounted.
  function focusSearchInput() { if (searchInputEl && searchInputEl.focus) { searchInputEl.focus(); return true; } return false; }

  // humanBytes formats a byte count as a compact KB or MB string.
  function humanBytes(n) {
    if (n >= 1048576) return (n / 1048576).toFixed(1) + " MB";
    if (n >= 1024) return Math.round(n / 1024) + " KB";
    return n + " B";
  }

  // searchView renders the tiered item search synchronously; the corpus loads lane by lane and fills the results.
  function searchView(ctx, initialQuery) {
    const wrap = el("div", { class: "search-view" }, []);
    wrap.append(el("a", { class: "back", href: "#/" }, ["← Home"]));
    const input = el("input", { class: "search-input", type: "text", placeholder: "Search issues, PRs, posts, releases, memos, commits…", "aria-label": "Search items", autocomplete: "off", spellcheck: "false" }, []);
    if (initialQuery) input.value = initialQuery;
    wrap.append(input);
    searchInputEl = input;
    const status = el("div", { class: "search-status meta" }, []);
    wrap.append(status);
    const results = el("div", { class: "search-results" }, []);
    wrap.append(results);
    let corpus = null, deeperWrap = null, debounce = null;
    const filters = { type: new Set(), state: new Set(), author: new Set(), label: new Set() };
    let facetExpanded = {};
    let grouped = false;
    const FACET_UI = [["type", "Type"], ["state", "State"], ["author", "Author"], ["label", "Labels"]];
    const FACET_CAP = 8;
    // facetChip renders one value chip whose click toggles the field's selection.
    function facetChip(field, b) {
      const chip = el("button", { class: "facet-chip" + (b.selected ? " selected" : ""), type: "button" }, [b.value, el("span", { class: "facet-count" }, [String(b.count)])]);
      chip.addEventListener("click", () => {
        const set = filters[field];
        if (set.has(b.value)) set.delete(b.value); else set.add(b.value);
        draw();
      });
      return chip;
    }
    // renderFacets builds the facet chip rows, capping each field at FACET_CAP with a "+N more" expander.
    function renderFacets(res) {
      const rows = [];
      for (const [key, label] of FACET_UI) {
        const buckets = res.facets[key] || [];
        if (buckets.length < 2 && !buckets.some((b) => b.selected)) continue;
        const shown = facetExpanded[key] ? buckets : buckets.slice(0, FACET_CAP);
        const row = el("div", { class: "facet-row" }, [el("span", { class: "facet-label" }, [label])]);
        for (const b of shown) row.append(facetChip(key, b));
        if (buckets.length > shown.length) {
          const more = el("button", { class: "facet-more", type: "button" }, ["+" + (buckets.length - shown.length) + " more"]);
          more.addEventListener("click", () => { facetExpanded[key] = true; draw(); });
          row.append(more);
        }
        rows.push(row);
      }
      return rows.length ? el("div", { class: "search-facets" }, rows) : null;
    }
    // tierButton loads a deeper search window on click and redraws.
    function tierButton(label, extend, full, older) {
      const btn = el("button", { class: "load-more", type: "button" }, [label]);
      btn.addEventListener("click", async () => {
        busyButton(btn);
        try { corpus = await loadSearchWindow(ctx, extend, full, older); } catch (e) { /* keep prior corpus */ }
        draw();
      });
      return btn;
    }
    // renderDeeper shows the full-index affordance while the settled corpus is incomplete.
    function renderDeeper() {
      if (deeperWrap) { deeperWrap.remove(); deeperWrap = null; }
      // Coverage flags are final only once the corpus settled.
      if (!corpus || corpus.loading) return;
      const kids = [];
      const incomplete = corpus.truncated || ((corpus.light || corpus.hasOlder) && !corpus.full);
      if (incomplete) {
        const note = corpus.partial
          ? "Currently searching recent items by subject, author, and labels. Loads every message body across all history to match full text (coverage is limited to the bootstrapped prefix)."
          : "Currently searching recent items by subject, author, and labels. Loads every message body across all history to match full text.";
        kids.push(el("div", { class: "search-tier-note" }, [note]));
        const fullBtn = tierButton("Load full search index", true, true, true);
        kids.push(fullBtn);
        fullSearchBytes(ctx).then((bytes) => { if (bytes > 0 && !fullBtn.disabled) fullBtn.textContent = "Load full search index (" + humanBytes(bytes) + ")"; }).catch(() => {});
      }
      if (!kids.length) return;
      deeperWrap = el("div", { class: "load-more-wrap" }, kids);
      wrap.append(deeperWrap);
    }
    const HYDRATE_MATCHES = 25;
    let hydrateToken = 0;
    // hydrateMatches back-fills the top hollow results' bodies and redraws once; a superseded completion is dropped, and a fork pull request has no body here.
    function hydrateMatches(res) {
      const targets = (res.flat || []).slice(0, HYDRATE_MATCHES).map((f) => f.item).filter((it) => it.commit && it.commit.hollow && !it.fork);
      if (!targets.length) return;
      const token = ++hydrateToken;
      hydrateItems(ctx, targets).then(() => { if (token === hydrateToken) draw(); }).catch(() => {});
    }
    // laneProgress is the "spinner X of Y sections" status suffix while corpus lanes resolve, as nodes.
    function laneProgress(lead) {
      if (!corpus || !corpus.loading) return [];
      return (lead ? [" · "] : []).concat([spinner(), " " + corpus.loading.done + " of " + corpus.loading.total + " sections"]);
    }
    // draw renders the results for the current query, filters and corpus.
    function draw() {
      if (!corpus) { results.replaceChildren(el("div", { class: "loading" }, [spinner()])); return; }
      // A free-text query runs from three characters on; a facet token, such as type:issue or @alice, runs at once. A shorter text would scan a large index for nothing.
      const typed = (input.value || "").trim();
      const res = searchItemsFaceted(typed.length >= 3 || /[:@]/.test(typed) ? typed : "", corpus.perExt, filters);
      // No facets means no query or filter: show the scope help.
      if (!Object.keys(res.facets).length) {
        status.replaceChildren(...laneProgress(false));
        results.replaceChildren(searchHelp(corpus));
        renderDeeper();
        return;
      }
      const partial = corpus.truncated || corpus.light || corpus.hasOlder;
      status.replaceChildren(res.total + (res.total === 1 ? " result" : " results") + (partial && !corpus.full && !corpus.loading ? " in loaded items" : ""), ...laneProgress(true));
      const nodes = [];
      const facetBox = renderFacets(res);
      if (facetBox) nodes.push(facetBox);
      const groupBtn = el("button", { class: "facet-chip" + (grouped ? " selected" : ""), type: "button" }, ["Group by type"]);
      groupBtn.addEventListener("click", () => { grouped = !grouped; draw(); });
      nodes.push(el("div", { class: "facet-row search-sort" }, [groupBtn, cardsToggle(results)]));
      for (const n of searchResults(res, res.terms, grouped)) nodes.push(n);
      results.replaceChildren(...nodes);
      renderDeeper();
      hydrateMatches(res);
    }
    input.addEventListener("input", () => { if (debounce) clearTimeout(debounce); debounce = setTimeout(draw, 150); });
    input.addEventListener("keydown", (ev) => { if (ev.key === "Escape") { input.value = ""; draw(); } });
    draw();
    // Each resolved lane redraws over the growing perExt; the final await settles the coverage flags.
    (async () => {
      try {
        corpus = await loadSearchWindow(ctx, false, false, false, (perExt, done, total) => {
          corpus = { perExt, truncated: false, light: true, hasOlder: false, partial: false, full: false, loading: { done, total } };
          draw();
        });
      } catch (e) { corpus = { perExt: {}, truncated: false, light: false, full: false }; }
      draw();
    })();
    if (input.focus) setTimeout(() => input.focus(), 0);
    return [wrap];
  }

  // KIND_LABELS names each chart series; GRANS is the granularity toggle order.
  const KIND_LABELS = { commits: "commits", tags: "tags", posts: "social", issues: "issues", milestones: "milestones", sprints: "sprints", prs: "PRs", reviews: "reviews", releases: "releases", memos: "memos" };
  const GRANS = ["weekly", "monthly", "yearly"];
  const GRAN_NOUN = { weekly: "week", monthly: "month", yearly: "year" };

  // KIND_TYPE gives the item type whose glyph an activity kind has.
  const KIND_TYPE = { commits: "commit", posts: "post", issues: "issue", milestones: "milestone", sprints: "sprint", prs: "pull-request", reviews: "feedback", releases: "release", memos: "memo" };

  // kindGlyphEl renders the glyph of an activity kind with no tint, or null for a kind with none.
  function kindGlyphEl(kind) {
    const g = kind === "tags" ? "⌗" : KIND_TYPE[kind] ? typeGlyph({ header: { type: KIND_TYPE[kind] } }, "") : "";
    return g ? el("span", { class: "type-glyph", title: KIND_LABELS[kind] || kind }, [g]) : null;
  }

  // analyticsSummary renders the stat grid: total, per-kind totals and the most active period.
  function analyticsSummary(data, mostActive) {
    const wrap = el("div", { class: "analytics-section" }, []);
    wrap.append(el("div", { class: "contrib-head" }, ["Summary"]));
    const grid = el("div", { class: "stat-grid" }, []);
    const cell = (label, value, valueClass, kind) => grid.append(el("div", { class: "stat-cell" }, [
      el("div", { class: valueClass || "stat-value" }, [typeof value === "number" ? value.toLocaleString("en") : String(value)]),
      el("div", { class: "stat-label mono" }, [...(kindGlyphEl(kind) ? [kindGlyphEl(kind)] : []), label]),
    ]));
    cell("total", data.total);
    for (const k of data.kinds) cell(KIND_LABELS[k] || k, data.perKind[k] || 0, "", k);
    if (mostActive) cell("most active", mostActive.label, "stat-value-text");
    wrap.append(grid);
    return wrap;
  }

  // chartFilter renders the series filter chips, doubling as the legend.
  function chartFilter(kinds, selected, onPick) {
    const row = el("div", { class: "chart-filter mono" }, []);
    const chip = (key, label, swatchKind) => {
      const b = el("button", { class: "filter-chip" + (key === selected ? " active" : ""), type: "button" }, []);
      if (swatchKind) b.append(el("span", { class: "legend-swatch akind-" + swatchKind }, []));
      if (swatchKind && kindGlyphEl(swatchKind)) b.append(kindGlyphEl(swatchKind));
      b.append(label);
      b.addEventListener("click", () => onPick(key));
      return b;
    };
    row.append(chip("all", "all", null));
    for (const k of kinds) row.append(chip(k, KIND_LABELS[k] || k, k));
    return row;
  }

  // granularityToggle renders the weekly, monthly and yearly buttons.
  function granularityToggle(current, onPick) {
    const row = el("div", { class: "gran-toggle" }, []);
    for (const g of GRANS) {
      const btn = el("button", { class: "gran-btn" + (g === current ? " active" : ""), type: "button" }, [g]);
      btn.addEventListener("click", () => onPick(g));
      row.append(btn);
    }
    return row;
  }

  // compactNum formats a count-axis tick compactly (1234 -> "1.2k", 16000 -> "16k").
  function compactNum(n) {
    if (n >= 1000) { const k = n / 1000; return (k >= 10 ? Math.round(k) : Math.round(k * 10) / 10) + "k"; }
    return String(n);
  }

  // yAxis renders the fixed count axis with peak, midpoint and zero ticks.
  function yAxis(max) {
    const ticks = max > 1 ? [max, Math.round(max / 2), 0] : [Math.max(max, 1), 0];
    const col = el("div", { class: "activity-yaxis mono" }, []);
    for (const t of ticks) col.append(el("div", { class: "activity-ytick" }, [compactNum(t)]));
    return col;
  }

  // stackedBars renders one stacked column per period, sized to its share of the peak.
  function stackedBars(model, kinds) {
    const chart = el("div", { class: "activity-chart stacked" }, []);
    for (const b of model.buckets) {
      const barH = model.max ? Math.round((b.total / model.max) * 100) : 0;
      const bar = el("div", { class: "activity-stack", style: "height:" + barH + "%" }, []);
      for (const k of kinds) {
        const c = b.counts[k] || 0;
        if (!c) continue;
        const segH = b.total ? (c / b.total) * 100 : 0;
        bar.append(el("div", { class: "activity-seg akind-" + k, style: "height:" + segH + "%", title: (KIND_LABELS[k] || k) + ": " + c }, []));
      }
      chart.append(el("div", { class: "activity-col", title: b.label + ": " + b.total + (b.total === 1 ? " item" : " items") }, [
        el("div", { class: "activity-bar-wrap" }, [bar]),
        el("div", { class: "activity-label mono" }, [b.short || b.label]),
      ]));
    }
    return chart;
  }

  // authorSearchHref builds a #/search link with the author facet prefilled by email, else name.
  function authorSearchHref(a) {
    return searchHref("author", a.email || a.name || "");
  }

  // analyticsAuthors renders the top authors with a live filter and an autoscroll window of PAGE rows.
  function analyticsAuthors(authors, total) {
    const PAGE = 50;
    const wrap = el("div", { class: "contrib" }, []);
    const head = el("div", { class: "contrib-head" }, []);
    const label = el("span", {}, []);
    const filter = el("input", { class: "contrib-filter", type: "text", placeholder: "Filter authors…", "aria-label": "Filter authors", autocomplete: "off", spellcheck: "false" }, []);
    head.append(label, filter);
    wrap.append(head);
    const list = el("div", { class: "contrib-list contrib-scroll" }, []);
    wrap.append(list);
    // The list is its own scroll container, so the observer roots on it.
    const sentinel = el("div", { class: "scroll-sentinel", "aria-hidden": "true" }, []);
    let shown = PAGE;
    let observer = null;
    // matches filters authors by the name or email query.
    function matches() {
      const q = (filter.value || "").trim().toLowerCase();
      if (!q) return authors;
      return authors.filter((a) => (a.name || "").toLowerCase().indexOf(q) !== -1 || (a.email || "").toLowerCase().indexOf(q) !== -1);
    }
    // draw renders the shown window of matching authors.
    function draw() {
      const all = matches();
      const rows = all.slice(0, shown);
      label.textContent = rows.length < authors.length ? "Authors " + rows.length + "/" + authors.length : "Authors " + authors.length;
      list.replaceChildren();
      if (!rows.length) { list.append(el("div", { class: "empty" }, ["No authors match “" + filter.value + "”."])); return; }
      for (const a of rows) {
        const pct = total ? Math.round((a.count / total) * 100) : 0;
        list.append(el("div", { class: "contrib-row" }, [
          el("span", { class: "contrib-name" }, [el("a", { href: authorSearchHref(a), title: a.email || a.name }, [a.name])]),
          el("span", { class: "contrib-meta" }, [el("span", { class: "contrib-pct" }, [pct + "%"]), el("span", { class: "chip" }, [String(a.count)])]),
        ]));
      }
      if (rows.length < all.length) { list.append(sentinel); if (observer) { observer.unobserve(sentinel); observer.observe(sentinel); } }
    }
    // advance reveals PAGE more rows.
    function advance() {
      if (shown >= matches().length) return;
      shown += PAGE;
      draw();
    }
    wrap.__loadNext = advance;
    filter.addEventListener("input", () => { shown = PAGE; draw(); });
    const IO = (typeof window !== "undefined" && window.IntersectionObserver) ||
      (typeof IntersectionObserver !== "undefined" ? IntersectionObserver : null);
    if (IO) observer = new IO((entries) => { for (const e of entries) if (e.isIntersecting) { advance(); break; } }, { root: list, rootMargin: "200px" });
    draw();
    return wrap;
  }

  // analyticsView renders repo facts, the summary grid, the activity chart and the top authors.
  async function analyticsView(ctx) {
    const head = await headFor(ctx);
    const branch = headBranchName(head);
    const { branches } = await listBranches(ctx);
    const wrap = el("div", { class: "detail analytics-view" }, []);
    const data = await loadAnalyticsData(ctx);
    const stats = await loadSiteStats(ctx);
    const facts = el("div", { class: "meta-strip" }, []);
    if (branch) facts.append(el("span", { class: "chip" }, [branch]));
    facts.append(el("a", { class: "chip", href: "#/branches" }, [branches.length + (branches.length === 1 ? " branch" : " branches")]));
    if (stats && typeof stats.commits === "number") {
      const n = String(stats.commits).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
      facts.append(el("span", { class: "chip" }, [n + (stats.commits === 1 ? " commit" : " commits")]));
    }
    if (data.latestRelease) facts.append(el("span", { class: "chip" }, ["latest " + data.latestRelease]));
    // The facts ride the heading line, as the controls of every list view do.
    wrap.append(headingRow("analytics", facts));
    if (data.partial) wrap.append(el("div", { class: "search-tier-note" }, [
      "Showing recent activity only: this bucket's item index is missing or still building, so analytics cover the most recent items rather than all history. Push with a current gitsocial (or run `gitsocial push --site-only`) to index the full history.",
    ]));
    if (!data.total) { wrap.append(el("div", { class: "empty" }, ["No activity to analyze yet."])); return [wrap]; }
    const authors = topItemAuthors(data.entries);
    const summarySlot = el("div", {}, []);
    wrap.append(summarySlot);
    const chartSec = el("div", { class: "analytics-section" }, []);
    const heading = el("div", { class: "contrib-head" }, []);
    const toggleSlot = el("div", {}, []);
    chartSec.append(el("div", { class: "analytics-chart-head" }, [heading, toggleSlot]));
    const filterSlot = el("div", {}, []);
    chartSec.append(filterSlot);
    const chartSlot = el("div", {}, []);
    chartSec.append(chartSlot);
    wrap.append(chartSec);
    wrap.append(analyticsAuthors(authors, data.total));
    // A bucket with no code index charts the commit times of the default branch from the stats, with no author.
    const statsCommits = !data.perKind.commits && stats && Array.isArray(stats.commitTimes) ? stats.commitTimes.map((t) => ({ kind: "commits", time: t })) : [];
    const chartKinds = statsCommits.length ? ["commits"].concat(data.kinds) : data.kinds.slice();
    const chartEntries = data.entries.concat(statsCommits);
    let gran = "monthly";
    let selected = "all";
    // draw re-buckets the loaded data at the current granularity and series and repaints.
    function draw() {
      const itemBuckets = activityBuckets(data.entries, gran, data.kinds).buckets;
      const mostActive = itemBuckets.reduce((best, b) => (b.total > (best ? best.total : -1) ? b : best), null);
      summarySlot.replaceChildren(analyticsSummary(data, mostActive));
      const kinds = selected === "all" ? chartKinds : [selected];
      const entries = selected === "all" ? chartEntries : chartEntries.filter((e) => e.kind === selected);
      const full = activityBuckets(entries, gran, kinds);
      const buckets = full.buckets;
      let max = 0;
      for (const b of buckets) if (b.total > max) max = b.total;
      const noun = GRAN_NOUN[gran];
      heading.textContent = "Activity (" + buckets.length + " " + noun + (buckets.length === 1 ? "" : "s") + ")";
      filterSlot.replaceChildren(chartFilter(chartKinds, selected, (k) => { selected = k; draw(); }));
      toggleSlot.replaceChildren(granularityToggle(gran, (g) => { gran = g; draw(); }));
      const chart = stackedBars({ buckets, max }, kinds);
      chartSlot.replaceChildren(el("div", { class: "activity-plot" }, [yAxis(max), chart]));
      // Deferred until the chart is laid out; scrollWidth is 0 before then.
      setTimeout(() => { chart.scrollLeft = chart.scrollWidth; }, 0);
    }
    draw();
    return [wrap];
  }

  // ---- Lists (#/lists overview + #list:<ext>/<name> detail) ----

  // listMemberRow renders one list member: a link to its route when local, a labeled link to its URL with the fragment when it is browsable, else labeled mono text.
  function listMemberRow(member) {
    const m = listMemberRef(member);
    const row = el("div", { class: "tree-row" }, []);
    if (m.local) {
      const href = m.ref.charAt(0) === "#" ? m.ref : "#" + m.ref;
      row.append(el("a", { class: "mono", href }, [m.ref]));
    } else {
      row.append(el("span", { class: "chip" }, ["repo"]));
      row.append(/^https:\/\//.test(m.ref) ? el("a", { class: "mono", href: m.ref, rel: "noopener" }, [m.ref]) : el("span", { class: "mono selectable" }, [m.ref]));
    }
    return row;
  }

  // listsView renders one card per list linking to its detail.
  async function listsView(ctx) {
    const wrap = el("div", { class: "detail" }, []);
    wrap.append(headingRow("lists"));
    const lists = await loadListsSummary(ctx);
    if (!lists.length) { wrap.append(el("div", { class: "empty" }, ["No lists in this repository."])); return [wrap]; }
    for (const l of lists) {
      const name = (l.meta && l.meta.name) || l.name;
      const meta = [l.count + (l.count === 1 ? " member" : " members")];
      if (l.meta && l.meta.version) meta.push("v" + l.meta.version);
      const node = card({ element: "div", glyph: listGlyphEl(), parts: [
        cardHead("#list:" + l.id, name, [el("span", { class: "chip" }, [l.ext])]),
        el("div", { class: "meta" }, [meta.join(" · ")]),
      ] });
      wrap.append(cardLinkNav(node, "#list:" + l.id));
    }
    return [wrap];
  }

  // listDetailView renders one list's metadata and resolved members.
  async function listDetailView(ctx, id) {
    const wrap = el("div", { class: "detail" }, []);
    wrap.append(el("div", { class: "detail-topbar" }, [listLink("lists")]));
    const detail = await loadListDetail(ctx, id);
    if (!detail) { wrap.append(el("div", { class: "empty" }, ["List not found."])); return [wrap]; }
    const name = (detail.meta && detail.meta.name) || detail.name;
    wrap.append(el("h1", { class: "subject mono" }, [name]));
    const meta = [detail.ext, detail.members.length + (detail.members.length === 1 ? " member" : " members")];
    if (detail.meta && detail.meta.version) meta.push("v" + detail.meta.version);
    wrap.append(detailMeta(null, el("span", { class: "meta" }, [listGlyphEl(), " ", meta.join(" · ")]), null));
    if (!detail.members.length) { wrap.append(el("div", { class: "empty" }, ["No members in this list."])); return [wrap]; }
    const listBox = el("div", { class: "tree-list" }, []);
    for (const m of detail.members) listBox.append(listMemberRow(m));
    wrap.append(listBox);
    return [wrap];
  }

  // ---- Configuration (#/config) ----

  // prefRow renders a labelled preference button showing the current value.
  function prefRow(labelText, getValue, onToggle, getGlyph) {
    const btn = el("button", { class: "pref-btn", type: "button" }, [getValue()]);
    const glyph = el("span", { class: "type-glyph" }, [getGlyph()]);
    btn.addEventListener("click", () => { onToggle(); btn.textContent = getValue(); glyph.replaceChildren(getGlyph()); });
    return el("div", { class: "pref-row" }, [el("span", { class: "pref-label mono" }, [glyph, labelText]), btn]);
  }

  // themeGlyph returns the icon of the theme control of the header, cloned in its present state, else a text glyph.
  function themeGlyph() {
    const control = document.getElementById("theme-toggle");
    const svg = control && control.querySelector ? control.querySelector("svg") : null;
    if (!svg) return "◐";
    const copy = svg.cloneNode(true);
    for (const g of copy.querySelectorAll("[id]")) g.removeAttribute("id");
    return copy;
  }

  // readerPrefsSection renders the reader preferences, driving the same localStorage keys as the header controls.
  function readerPrefsSection() {
    const wrap = el("div", { class: "config-section" }, []);
    wrap.append(el("div", { class: "config-head" }, ["Reader preferences"]));
    const body = document.body;
    const clickEl = (id) => { const e = document.getElementById(id); if (e) e.click(); };
    const diffMode = () => { try { return localStorage.getItem("diffview") === "split" ? "split" : "unified"; } catch (e) { return "unified"; } };
    wrap.append(prefRow("Theme",
      () => body.classList.contains("dark-mode") ? "dark" : "light",
      () => clickEl("theme-toggle"), themeGlyph));
    wrap.append(prefRow("Layout width",
      () => body.classList.contains("wide") ? "full width" : "fixed",
      () => clickEl("width-toggle"), () => "↔"));
    wrap.append(prefRow("Sidebar (desktop)",
      () => body.classList.contains("nav-collapsed") ? "collapsed" : "expanded",
      () => body.classList.contains("nav-collapsed") ? clickEl("nav-handle") : clickEl("nav-collapse"),
      () => body.classList.contains("nav-collapsed") ? "»" : "«"));
    wrap.append(prefRow("Diff view",
      diffMode,
      () => { const next = diffMode() === "split" ? "unified" : "split"; try { localStorage.setItem("diffview", next); } catch (e) { /* private mode */ } },
      () => "⇄"));
    return wrap;
  }

  // siteConfigSection renders the pushed site customization read-only, or null when none was published.
  async function siteConfigSection(ctx) {
    const cfg = await loadSiteCustomization(ctx);
    if (!cfg || typeof cfg !== "object") return null;
    const rows = [];
    if (typeof cfg.title === "string" && cfg.title.trim()) rows.push(["title", el("span", {}, [cfg.title.trim()])]);
    const swatch = (hex) => el("span", { class: "config-swatch mono" }, HEX_RE.test(hex) ? [el("span", { class: "config-swatch-dot", style: "background:" + hex }, []), hex] : [hex]);
    if (typeof cfg.accent === "string" && cfg.accent) rows.push(["accent", swatch(cfg.accent)]);
    if (typeof cfg.accentDark === "string" && cfg.accentDark) rows.push(["accentDark", swatch(cfg.accentDark)]);
    const faviconHref = siteFaviconHref(ctx.base, cfg.favicon);
    if (faviconHref) rows.push(["favicon", el("img", { class: "config-favicon", src: faviconHref, alt: "favicon" }, [])]);
    if (!rows.length) return null;
    const wrap = el("div", { class: "config-section" }, []);
    wrap.append(el("div", { class: "config-head" }, ["Site"]));
    const dl = el("dl", {}, []);
    for (const [k, v] of rows) { dl.append(el("dt", {}, [k])); dl.append(el("dd", {}, [v])); }
    wrap.append(card({ element: "div", variant: "config-ext", parts: [dl] }));
    return wrap;
  }

  // EXT_KIND gives the activity kind whose glyph an extension has.
  const EXT_KIND = { social: "posts", pm: "issues", review: "prs", release: "releases", memo: "memos" };

  // repoConfigSection renders each extension's in-bucket config JSON read-only.
  async function repoConfigSection(ctx) {
    const wrap = el("div", { class: "config-section" }, []);
    wrap.append(el("div", { class: "config-head" }, ["Repository configuration"]));
    for (const ext of ["social", "pm", "review", "release", "memo"]) {
      const cfg = await loadExtConfig(ctx, ext);
      let detail;
      if (!cfg || !Object.keys(cfg).length) {
        detail = el("div", { class: "meta" }, ["defaults"]);
      } else {
        detail = el("dl", {}, []);
        for (const k of Object.keys(cfg).sort()) { detail.append(el("dt", {}, [k])); detail.append(el("dd", {}, [String(cfg[k])])); }
      }
      wrap.append(card({ element: "div", variant: "config-ext", parts: [el("div", { class: "config-ext-head mono" }, [...(kindGlyphEl(EXT_KIND[ext]) ? [kindGlyphEl(EXT_KIND[ext])] : []), ext]), detail] }));
    }
    return wrap;
  }

  // FORKS_CAP is how many forks the config page shows before an expand control.
  const FORKS_CAP = 10;

  // forksSection lists the live registered forks, capped, with a Load all control; the count is exact only after every fork ref is read, else "n+"; null when none.
  async function forksSection(ctx) {
    let forks = await loadForks(ctx, FORKS_CAP);
    if (!forks.length) return null;
    const countLabel = (list) => list.complete && !list.failed ? String(list.length) : list.length + "+";
    const wrap = el("div", { class: "config-section" }, []);
    const head = el("div", { class: "config-head" }, ["Forks (" + countLabel(forks) + ")"]);
    wrap.append(head);
    const forkRow = (f) => {
      const row = el("div", { class: "tree-row" }, []);
      const url = GSR.withoutUserInformation(f.url);
      const shown = url.replace(/^https?:\/\//, "");
      if (/^https?:\/\//.test(url)) row.append(el("a", { class: "mono", href: url }, [shown]));
      else row.append(el("span", { class: "mono selectable" }, [shown]));
      return row;
    };
    if (forks.complete && !forks.failed && forks.length <= FORKS_CAP) {
      const list = el("div", { class: "tree-list" }, []);
      for (const f of forks) list.append(forkRow(f));
      wrap.append(list);
      return wrap;
    }
    // The expanded state is entered only when the bulk load completed in full.
    let expanded = false, loaded = false;
    const list = el("div", { class: "tree-list contrib-scroll" }, []);
    const filter = el("input", { class: "contrib-filter", type: "text", placeholder: "Filter forks…", "aria-label": "Filter forks", autocomplete: "off", spellcheck: "false" }, []);
    filter.style.display = "none";
    const toggle = el("button", { class: "load-more" }, ["Load all forks"]);
    const note = el("div", { class: "meta" }, []);
    note.style.display = "none";
    const draw = () => {
      const q = (filter.value || "").trim().toLowerCase();
      const base = expanded ? forks : forks.slice(0, FORKS_CAP);
      const rows = q ? base.filter((f) => f.url.toLowerCase().indexOf(q) !== -1) : base;
      list.replaceChildren();
      if (!rows.length) { list.append(el("div", { class: "empty" }, ["No forks match “" + filter.value + "”."])); return; }
      for (const f of rows) list.append(forkRow(f));
    };
    toggle.addEventListener("click", async () => {
      note.style.display = "none";
      if (!loaded) {
        const restore = busyButton(toggle, "forks");
        let all = null;
        try { all = await loadForks(ctx); } catch (e) { all = null; }
        restore();
        if (all && all.length > forks.length) forks = all;
        head.textContent = "Forks (" + countLabel(all || forks) + ")";
        if (!all || all.failed) {
          // Failed or partial: stay capped, say so, and keep the retry.
          note.textContent = all
            ? "Could not load " + all.failed + " forks (the host may be rate limiting). Try again to fetch the rest."
            : "Loading the fork list failed (the host may be rate limiting). Try again.";
          note.style.display = "";
          draw();
          return;
        }
        loaded = true;
      }
      expanded = !expanded;
      toggle.textContent = expanded ? "Show top " + FORKS_CAP : "Show all " + forks.length + " forks";
      filter.style.display = expanded ? "" : "none";
      list.classList.toggle("contrib-scroll", expanded);
      if (!expanded) filter.value = "";
      draw();
    });
    filter.addEventListener("input", draw);
    wrap.append(filter, list, note, toggle);
    list.classList.remove("contrib-scroll");
    draw();
    return wrap;
  }

  // configView renders the config page; its sections load concurrently and fail independently, except a 403.
  async function configView(ctx) {
    const wrap = el("div", { class: "detail config-view" }, []);
    wrap.append(headingRow("configuration"));
    wrap.append(readerPrefsSection());
    const guard = (p) => p.catch((e) => {
      if (e && e.forbidden) throw e;
      return el("div", { class: "config-section" }, [el("div", { class: "meta" }, ["This section failed to load."])]);
    });
    const [site, forks, repo] = await Promise.all([
      guard(siteConfigSection(ctx)),
      guard(forksSection(ctx)),
      guard(repoConfigSection(ctx)),
    ]);
    if (site) wrap.append(site);
    if (forks) wrap.append(forks);
    wrap.append(repo);
    return [wrap];
  }

  // LIST_HEADINGS is each list route's heading, the nav label verbatim.
  const LIST_HEADINGS = { issues: "Issues", milestones: "Milestones", sprints: "Sprints", prs: "Pull Requests", timeline: "Timeline", releases: "Releases", memos: "Memos", commits: "Commits", branches: "Branches", tags: "Tags", analytics: "Analytics", lists: "Lists", configuration: "Configuration", compare: "Compare", graph: "Commit graph" };

  // LIST_EMPTY is each list route's empty sentence, the one the page layer renders too.
  const LIST_EMPTY = {
    issues: "No issues in this repository.",
    milestones: "No milestones in this repository.",
    sprints: "No sprints in this repository.",
    prs: "No pull requests in this repository.",
    timeline: "No activity in this repository yet.",
    releases: "No releases in this repository.",
    memos: "No memos in this repository.",
    commits: "No commits in this repository.",
  };

  // PAGE_LIST_TABS are the list routes that have a generated page.
  const PAGE_LIST_TABS = { issues: 1, prs: 1, timeline: 1, releases: 1, memos: 1 };

  // routeTitle titles a route the way its generated page does: "<subject> · <site>" for an item, "<heading> · <site>" for a list with a page, else the site title.
  function routeTitle(r, site, subject) {
    if (r.type === "commit" && subject) return subject + " · " + site;
    if (r.type === "index" && PAGE_LIST_TABS[r.tab]) return LIST_HEADINGS[r.tab] + " · " + site;
    if (r.type === "board") return LIST_HEADINGS.issues + " · " + site;
    if (r.type === "commits") return LIST_HEADINGS.commits + (r.page ? " · page " + r.page : "") + " · " + site;
    return site;
  }

  // listHeading renders a list route's h1.
  function listHeading(tab) {
    return el("h1", {}, [LIST_HEADINGS[tab]]);
  }

  // headingRow puts a list's heading and, at its right, the control of the view, a filter bar, a count or a toggle, on one line.
  function headingRow(tab, right) {
    return el("div", { class: "heading-row" }, [listHeading(tab), right].filter(Boolean));
  }

  // countHead renders a view's total-count line.
  function countHead(n, singular, plural) {
    return el("div", { class: "view-count" }, [n + " " + (n === 1 ? singular : plural || singular + "s")]);
  }

  // branchesView lists the repo's branches with the default marked, and links the tags beside them.
  async function branchesView(ctx) {
    const { branches, defaultBranch } = await listBranches(ctx);
    if (!branches.length) return [headingRow("branches"), el("div", { class: "empty" }, ["No branches in this repository."])];
    // The count and the links share the heading line, as the controls of every list view do.
    const tags = await listTags(ctx);
    const right = el("div", { class: "page-actions" }, [countHead(branches.length, "branch", "branches")]);
    if (defaultBranch) right.append(el("a", { class: "action-link", href: compareRef(defaultBranch, "") }, ["⇄ Compare branches"]));
    if (tags.length) right.append(el("a", { class: "action-link", href: "#/tags" }, [tags.length + (tags.length === 1 ? " tag" : " tags") + " →"]));
    const nodes = [headingRow("branches", right)];
    for (const b of branches) {
      const head = el("div", { class: "card-head" }, [el("a", { class: "subject mono", href: "#branch:" + b.name }, [b.name])]);
      if (b.isDefault) head.append(el("span", { class: "chip" }, ["default"]));
      if (defaultBranch && b.name !== defaultBranch) head.append(el("a", { class: "hash compare-link", href: compareRef(defaultBranch, b.name) }, ["compare"]));
      nodes.push(cardLinkNav(card({ element: "div", glyph: el("span", { class: "type-glyph tg-branch", title: "branch" }, ["⎇"]), parts: [head] }), "#branch:" + b.name));
    }
    return nodes;
  }

  // TAGS_PAGE is the number of tag rows one window of the Tags page adds.
  const TAGS_PAGE = 100;

  // tagsView renders the tags a window at a time, with the date, author and commit count the tags artifact carries, and adds release chips once the release index loads.
  async function tagsView(ctx) {
    const { tags, complete } = await orderedTags(ctx);
    if (!tags.length) return [headingRow("tags"), el("div", { class: "empty" }, ["No tags in this repository."])];
    const heads = new Map();
    let releases = null;
    // addReleaseChip links a drawn tag row to the release that names its tag, else to the release of the version of the tag (GSR.versionOf).
    const addReleaseChip = (name) => {
      const head = heads.get(name), rel = releases && (releases.tags.get(name) || releases.versions.get(GSR.versionOf(name, "")));
      if (head && rel) head.append(el("a", { class: "chip", href: commitRef(rel.commit.hash, "gitmsg/release") }, ["release"]));
    };
    // row renders one tag card.
    const row = (t) => {
      const head = el("div", { class: "card-head" }, [
        el("a", { class: "subject mono", href: "#tag:" + t.name }, [t.name]),
        el("a", { class: "hash", href: "#tag:" + t.name }, [t.sha.slice(0, 12)]),
      ]);
      heads.set(t.name, head);
      addReleaseChip(t.name);
      const parts = [head];
      const e = t.entry;
      if (e) {
        const count = complete && typeof e.count === "number" ? e.count + (e.count === 1 ? " commit" : " commits") : null;
        parts.unshift(authorLine({ name: e.author, email: e.email }, [timeEl(e.time), count]));
      }
      return cardLinkNav(card({ element: "div", avatar: e ? authorAvatar(e.author, e.email) : null, glyph: tagGlyphEl(), parts }), "#tag:" + t.name);
    };
    let shown = TAGS_PAGE;
    const windowOf = () => ({ items: tags.slice(0, shown), truncated: tags.length > shown });
    const list = pagedListView(windowOf(),
      (items, box) => { heads.clear(); box.replaceChildren(...items.map(row)); },
      async () => { shown += TAGS_PAGE; return windowOf(); });
    loadExtItemsAll(ctx, "release").then((items) => {
      releases = { tags: new Map(), versions: new Map() };
      for (const it of items) {
        if (laneType(it, "release") !== "release") continue;
        const tag = it.header.tag || "", version = GSR.versionOf(tag, it.header.version);
        if (tag && !releases.tags.has(tag)) releases.tags.set(tag, it);
        if (version && !releases.versions.has(version)) releases.versions.set(version, it);
      }
      for (const name of heads.keys()) addReleaseChip(name);
    }).catch(() => { /* the chips are best-effort; the list already painted */ });
    return [headingRow("tags", countHead(tags.length, "tag"))].concat(list);
  }

  // tagDetail renders a tag page: header, commits since the previous tag, and the three-dot diff against it, which enriches in the background.
  async function tagDetail(ctx, name) {
    const { tags } = await orderedTags(ctx);
    const t = tags.find((x) => x.name === name);
    if (!t) return [el("div", { class: "err" }, ["Tag not found: " + name])];
    const peeled = await peelTag(ctx, t.sha);
    if (!peeled.commit) return [el("div", { class: "err" }, ["Tag target unreachable: " + name])];
    const cobj = await getObject(ctx, peeled.commit);
    const c = cobj && cobj.type === "commit" ? parseCommit(peeled.commit, cobj.body) : null;

    const wrap = el("div", { class: "detail" }, []);
    wrap.append(el("div", { class: "detail-topbar" }, [listLink("tags")]));
    wrap.append(el("h1", { class: "subject mono" }, [name]));
    const tagger = parseTagger(peeled.tagger);
    // The tag page shows no signature mark, so the author of a lightweight tag has no check.
    const author = c ? commitAuthor(c) : null;
    const who = tagger ? { name: tagger.name, email: tagger.email } : author ? { name: author.name, email: author.email } : null;
    const avatar = who ? authorAvatar(who.name, who.email) : null;
    const meta = authorLine(who, [{ sep: " ", node: tagGlyphEl() }, who ? timeEl(tagger ? tagger.time : c.authorTime) : null]);
    const signed = peeled.signed ? [{ kind: "provenance", class: "chip-signed", icon: "✓", label: "signed" }] : [];
    wrap.append(detailMeta(avatar, meta, chipRow([{ kind: "reference", icon: "•", label: peeled.commit.slice(0, 12), href: commitRef(peeled.commit, ""), title: "tagged commit " + peeled.commit }].concat(signed))));
    if (peeled.message) wrap.append(el("div", { class: "tag-annotation" }, [el("div", { class: "body" }, inlineText(peeled.message))]));

    const idx = tags.findIndex((x) => x.name === name);
    const prev = idx >= 0 ? tags[idx + 1] : undefined;
    const prevCommit = !prev ? null : prev.entry ? prev.entry.commit : (await peelTag(ctx, prev.sha)).commit;
    if (prevCommit) wrap.append(el("div", { class: "page-actions" }, [
      el("a", { class: "action-link", href: compareRef(prev.name, name) }, ["⇄ compare with " + prev.name]),
    ]));
    const range = await loadTagRange(ctx, t.entry, prevCommit);
    wrap.append(await tagCommitsSection(ctx, prev, prevCommit, peeled.commit, tagRangeWindow(range)));

    const defaultBranch = headBranchName(await headFor(ctx));
    const sidesFrom = (base) => ({ head: { commit: peeled.commit, branch: defaultBranch }, base: { commit: base || prevCommit, branch: defaultBranch } });
    if (prevCommit && prevCommit !== peeled.commit && range) {
      wrap.append(diffSection(ctx, tagRangeFiles(range), "Files changed since " + prev.name, range.mergeBase ? [] : ["no common ancestor — raw two-dot diff"], null, null, "", sidesFrom(range.mergeBase)));
    } else if (prevCommit && prevCommit !== peeled.commit) enrichDetail(wrap, async () => {
      const mb = await resolveMergeBase(ctx, peeled.commit, prevCommit, DETAIL_WALK_CAP);
      const headTree = await commitTree(ctx, peeled.commit);
      const baseTree = await commitTree(ctx, mb || prevCommit);
      if (!headTree || !baseTree) return null;
      const entries = await diffTrees(ctx, baseTree, headTree);
      return diffSection(ctx, entries, "Files changed since " + prev.name, mb ? [] : ["no common ancestor — raw two-dot diff"], null, null, "", sidesFrom(mb));
    });
    return [wrap];
  }

  // commitMemberRow renders a short hash and linked subject for a commit on the tag page.
  function commitMemberRow(c) {
    return el("div", { class: "pm-member" }, [
      el("a", { class: "hash mono", href: commitRef(c.hash, "") }, [c.short]),
      el("a", { href: commitRef(c.hash, "") }, [subjectBody(c.content)[0] || "(no message)"]),
    ]);
  }

  // tagCommitsSection lists the commits a tag introduces over the previous tag, paged from the range document when there is one; the oldest tag lists its history.
  async function tagCommitsSection(ctx, prev, prevCommit, commit, fromRange) {
    const load = (extend) => fromRange ? fromRange(extend) : loadCompareCommitsWindow(ctx, prevCommit || "", commit, extend);
    const countEl = el("span", {}, ["0"]);
    const label = prevCommit ? "Commits since " + prev.name : "Commits";
    const head = el("div", { class: "pm-members-head" }, [label + " (", countEl, ")"]);
    const wrap = el("div", { class: "pm-members" }, [head]);
    const first = await load(false);
    if (!first.items.length) wrap.append(el("div", { class: "empty" }, [prevCommit ? "No commits since " + prev.name + "." : "No commits."]));
    else for (const n of pagedListView(first,
      (commits, box) => {
        countEl.textContent = String(commits.length);
        box.replaceChildren(...commits.map(commitMemberRow));
      },
      () => load(true))) wrap.append(n);
    return wrap;
  }

  // ROW_TAG_CHIPS caps a commit row's tag chips; the rest fold into one "+N" chip.
  const ROW_TAG_CHIPS = 3;

  // tagChips returns a commit row's tag chip descriptors linking to their tag pages, capped at ROW_TAG_CHIPS, the "+n" chip linking the tags list.
  function tagChips(names) {
    const all = names || [];
    const chips = all.slice(0, ROW_TAG_CHIPS).map((name) => ({ kind: "reference", class: "tag-tip", icon: "⌗", label: name, href: "#tag:" + name, title: name }));
    const rest = all.slice(ROW_TAG_CHIPS);
    if (rest.length) chips.push({ kind: "reference", class: "tag-tip", label: "+" + rest.length, href: "#/tags", title: rest.join("\n") });
    return chips;
  }

  // commitCard renders the one code-commit card, its body after the subject as the excerpt, else the excerpt of its index entry; id, time and refSha keep parity with the generated commits page.
  function commitCard(c, name, opts) {
    const o = opts || {};
    const ref = commitRef(o.refSha || c.hash, name);
    const head = cardHead(ref, subjectBody(c.content)[0] || "(no message)");
    const meta = authorLine(forgeAuthor(c), [o.time || timeEl(c.authorTime), el("a", { class: "hash", href: ref }, [c.short])], null, ref);
    const chips = (o.chip && name ? [{ kind: "reference", icon: "⎇", label: name, href: "#branch:" + name }] : []).concat(tagChips(o.tags));
    const header = c.gitmsg || null;
    // A commit is the default thing of a repository, so its card carries no type glyph under the face.
    return card({ id: o.id, avatar: authorAvatar(effectiveAuthor(c, header), effectiveAuthorEmail(c, header)), parts: [meta, chipRow(chips), head, excerptBlock(subjectBody(c.content)[1] || c.excerpt || "")], nav: { hash: c.hash, branch: name } });
  }

  // fillCommitBodies fills the bodies of a list's hollow code commits from bodies/code after the paint, then redraws the list; a commit the corpus misses keeps its index excerpt.
  function fillCommitBodies(ctx, commits, redraw) {
    const hollow = commits.filter((c) => c.hollow);
    if (!hollow.length) return Promise.resolve();
    return hydrateItems(ctx, hollow.map((commit) => ({ commit }))).then(redraw).catch(() => {});
  }

  // commitWindow returns a paged list's draw function for commit cards: it draws a window, fills its bodies, and redraws it while it is still the box's window.
  function commitWindow(ctx, cardFn) {
    return (commits, box) => {
      const draw = () => box.replaceChildren(...commits.map(cardFn));
      box.__commits = commits;
      draw();
      fillCommitBodies(ctx, commits, () => { if (box.__commits === commits) draw(); });
    };
  }

  // utcDate formats a unix time as the page layer's UTC YYYY-MM-DD.
  function utcDate(unixSeconds) {
    if (!unixSeconds) return "";
    const d = new Date(unixSeconds * 1000);
    return isNaN(d.getTime()) ? "" : d.toISOString().slice(0, 10);
  }

  // commitsView renders one commits page, row for row the generated page for the same route.
  async function commitsView(ctx, page) {
    const r = await loadCommitsPage(ctx, page);
    const wrap = el("div", { class: "detail" }, []);
    const bits = r.page > 0
      ? [r.rows.length + " commits", r.branch, "older page " + r.page]
      : [r.total + " commits", r.branch, "newest first"];
    const count = el("div", { class: "view-count" }, [bits.filter(Boolean).join(" · ")]);
    if (!r.rows.length) {
      wrap.append(el("div", { class: "empty" }, [r.missing ? "No such commits page." : LIST_EMPTY.commits]));
      return [headingRow("commits", count), wrap];
    }
    const rowCard = (c) => commitCard(c, r.branch, { id: "c-" + c.short, time: utcDate(c.authorTime), refSha: c.short });
    let cards = r.rows.map(rowCard);
    wrap.append(...cards);
    ctx.viewSettled = fillCommitBodies(ctx, r.rows, () => { const next = r.rows.map(rowCard); cards.forEach((n, i) => n.replaceWith(next[i])); cards = next; });
    const links = [];
    if (r.page > 0) links.push(el("a", { class: "action-link", href: r.page === r.sealed ? "#/commits" : "#/commits/" + (r.page + 1) }, ["← newer"]));
    const older = r.page > 0 ? r.page - 1 : r.sealed;
    if (older > 0) links.push(el("a", { class: "action-link", href: "#/commits/" + older }, ["older →"]));
    if (links.length) wrap.append(el("div", { class: "page-actions" }, links));
    return [cardsHeading("commits", wrap, count), wrap];
  }

  // branchLogView renders a branch's paged commit log, a tag chip on each tagged commit.
  async function branchLogView(ctx, name) {
    const first = await loadBranchLogWindow(ctx, name, false);
    if (!first.tip) return [el("div", { class: "err" }, ["Branch not found: " + name])];
    const wrap = el("div", { class: "detail" }, []);
    const actions = el("div", { class: "page-actions" }, [
      el("a", { class: "action-link", href: fileRef("", name) }, ["browse files →"]),
    ]);
    wrap.append(el("div", { class: "detail-topbar" }, [listLink("branches"), actions]));
    wrap.append(el("h1", { class: "subject mono" }, [name]));
    const { defaultBranch } = await listBranches(ctx);
    if (defaultBranch && defaultBranch !== name) actions.append(el("a", { class: "action-link", href: compareRef(defaultBranch, name) }, ["⇄ compare with " + defaultBranch]));
    actions.append(cardsToggle(wrap));
    if (!first.items.length) { wrap.append(el("div", { class: "empty" }, ["No commits on this branch."])); return [wrap]; }
    // The chips are decoration, so a failed tag read leaves the log bare.
    const tagMap = await tagsByCommit(ctx).catch(() => new Map());
    for (const n of pagedListView(first, commitWindow(ctx, (c) => commitCard(c, name, { tags: tagMap.get(c.hash) })),
      () => loadBranchLogWindow(ctx, name, true))) wrap.append(n);
    return [wrap];
  }

  // comparePicker builds a base or head ref select over branches and tags; changing it navigates.
  function comparePicker(label, current, branches, tags, otherSide, isBase) {
    const sel = el("select", { class: "compare-select mono", "aria-label": label }, []);
    const optFor = (name) => el("option", Object.assign({ value: name }, name === current ? { selected: "selected" } : {}), [name]);
    if (branches.length) {
      const g = el("optgroup", { label: "Branches" }, branches.map((b) => optFor(b.name)));
      sel.append(g);
    }
    if (tags.length) {
      const g = el("optgroup", { label: "Tags" }, tags.map((t) => optFor(t.name)));
      sel.append(g);
    }
    if (current && !branches.some((b) => b.name === current) && !tags.some((t) => t.name === current)) {
      sel.append(el("option", { value: current, selected: "selected" }, [current + " (unknown)"]));
    }
    sel.addEventListener("change", () => {
      const val = sel.value;
      location.hash = isBase ? compareRef(val, otherSide) : compareRef(otherSide, val);
    });
    return el("label", { class: "compare-field" }, [el("span", { class: "meta" }, [label]), sel]);
  }

  // compareView renders the compare page: pickers, head-side commits since the merge-base, and the three-dot diff.
  async function compareView(ctx, baseName, headName) {
    const { branches, defaultBranch } = await listBranches(ctx);
    const tags = await listTags(ctx);
    if (!baseName && defaultBranch) baseName = defaultBranch;
    const wrap = el("div", { class: "detail compare" }, []);
    wrap.append(headingRow("compare"));
    const pickers = el("div", { class: "compare-pickers" }, [
      comparePicker("base", baseName, branches, tags, headName, true),
      el("span", { class: "compare-dots meta" }, ["..."]),
      comparePicker("head", headName, branches, tags, baseName, false),
    ]);
    wrap.append(pickers);
    if (!baseName || !headName) {
      wrap.append(el("div", { class: "empty" }, ["Choose a base and a head ref to compare."]));
      return [wrap];
    }
    const baseR = await resolveCompareRef(ctx, baseName);
    const headR = await resolveCompareRef(ctx, headName);
    if (!baseR) { wrap.append(el("div", { class: "err" }, ["Base ref not found in this bucket: " + baseName])); return [wrap]; }
    if (!headR) { wrap.append(el("div", { class: "err" }, ["Head ref not found in this bucket: " + headName])); return [wrap]; }
    if (baseR.sha === headR.sha) {
      wrap.append(el("div", { class: "empty" }, ["These refs point at the same commit; there is nothing to compare."]));
      return [wrap];
    }
    const mb = await resolveMergeBase(ctx, headR.sha, baseR.sha, DETAIL_WALK_CAP);
    const headTree = await commitTree(ctx, headR.sha);
    const baseTree = await commitTree(ctx, baseR.sha);
    if (!headTree || !baseTree) { wrap.append(el("div", { class: "err" }, ["A ref's commit objects are missing from this bucket."])); return [wrap]; }
    const caveats = [];
    let leftTree = baseTree;
    if (mb) leftTree = await commitTree(ctx, mb) || baseTree;
    else caveats.push("no common ancestor — raw two-dot diff");
    const excludeFrom = mb || baseR.sha;
    const first = await loadCompareCommitsWindow(ctx, excludeFrom, headR.sha, false);
    const commitsWrap = el("div", { class: "compare-commits" }, []);
    commitsWrap.append(el("div", { class: "diff-head" }, [el("span", { class: "subject" }, ["Commits"]), cardsToggle(commitsWrap)]));
    if (!first.items.length) commitsWrap.append(el("div", { class: "empty" }, ["No commits on head that base lacks (head is behind or level with base)."]));
    else for (const n of pagedListView(first, commitWindow(ctx, (c) => commitCard(c, headR.kind === "branch" ? headName : "")),
      () => loadCompareCommitsWindow(ctx, excludeFrom, headR.sha, true))) commitsWrap.append(n);
    wrap.append(commitsWrap);
    const entries = await diffTrees(ctx, leftTree, headTree);
    const branchOf = (side, name) => (side.kind === "branch" ? name : defaultBranch);
    const sides = { head: { commit: headR.sha, branch: branchOf(headR, headName) }, base: { commit: mb || baseR.sha, branch: branchOf(baseR, baseName) } };
    wrap.append(diffSection(ctx, entries, "Files changed", caveats, null, null, "", sides));
    return [wrap];
  }

  const SVG_NS = "http://www.w3.org/2000/svg";
  // svgEl builds an SVG-namespaced element; createElement would assign the HTML namespace and never render.
  function svgEl(tag, attrs, children) {
    const node = document.createElementNS(SVG_NS, tag);
    // SVGElement.className is read-only, so class goes through setAttribute and is mirrored onto classList.
    if (attrs) for (const k in attrs) {
      node.setAttribute(k, attrs[k]);
      if (k === "class" && node.classList) for (const c of String(attrs[k]).split(/\s+/).filter(Boolean)) node.classList.add(c);
    }
    for (const c of children || []) node.append(c);
    return node;
  }

  // GRAPH_LANE_W, GRAPH_ROW_H and GRAPH_DOT_R set the gutter geometry.
  const GRAPH_LANE_W = 18, GRAPH_ROW_H = 40, GRAPH_DOT_R = 4;
  // GRAPH_LANE_VARS pairs each lane's theme token with its light-theme fallback.
  // The order alternates warm and cool so neighboring lanes never share a hue
  // band, wrap included (lane 8 sits beside lane 7); validated for CVD
  // separation and contrast in both themes against the theme surfaces.
  const GRAPH_LANE_VARS = [
    ["--warn", "#bf8700"], ["--i-blue", "#1a85d4"], ["--open", "#1f9d55"],
    ["--link", "#2060e0"], ["--danger", "#cf222e"], ["--i-cyan", "#17a5af"],
    ["--i-orange", "#d47628"], ["--closed", "#8957e5"],
  ];
  // graphLaneColors resolves the lane palette from the body's computed custom properties.
  function graphLaneColors() {
    let cs = null;
    try {
      if (typeof getComputedStyle === "function" && typeof document !== "undefined" && document.body) cs = getComputedStyle(document.body);
    } catch (e) { cs = null; }
    return GRAPH_LANE_VARS.map(([name, fallback]) => {
      let v = "";
      if (cs) { try { v = String(cs.getPropertyValue(name) || "").trim(); } catch (e) { v = ""; } }
      return v || fallback;
    });
  }

  // buildGraphGutter draws the lane gutter as one SVG: a dot per commit and a line to each loaded parent.
  function buildGraphGutter(rows, laneCount) {
    const laneColors = graphLaneColors();
    const graphLaneColor = (lane) => laneColors[lane % laneColors.length];
    const width = Math.max(1, laneCount) * GRAPH_LANE_W;
    const height = rows.length * GRAPH_ROW_H;
    const svg = svgEl("svg", { class: "graph-gutter", width: String(width), height: String(height), viewBox: "0 0 " + width + " " + height, "aria-hidden": "true" }, []);
    const cx = (lane) => lane * GRAPH_LANE_W + GRAPH_LANE_W / 2;
    const cy = (row) => row * GRAPH_ROW_H + GRAPH_ROW_H / 2;
    const rowOf = new Map();
    rows.forEach((r, i) => rowOf.set(r.commit.hash, i));
    // Edges first (under the dots).
    rows.forEach((r, i) => {
      for (const p of r.parents) {
        if (!p.present) continue;
        const pj = rowOf.get(p.sha);
        if (pj == null) continue;
        const x1 = cx(r.lane), y1 = cy(i), x2 = cx(p.lane), y2 = cy(pj);
        const color = graphLaneColor(x1 === x2 ? r.lane : p.lane);
        let d;
        if (x1 === x2) d = "M" + x1 + " " + y1 + " L" + x2 + " " + y2;
        else {
          // Elbow: drop, curve across near the parent row, then to the parent.
          const my = y2 - GRAPH_ROW_H / 2;
          d = "M" + x1 + " " + y1 + " L" + x1 + " " + my + " C" + x1 + " " + y2 + " " + x2 + " " + my + " " + x2 + " " + y2;
        }
        svg.append(svgEl("path", { d, fill: "none", stroke: color, "stroke-width": "2" }, []));
      }
    });
    rows.forEach((r, i) => {
      svg.append(svgEl("circle", { cx: String(cx(r.lane)), cy: String(cy(i)), r: String(GRAPH_DOT_R), fill: graphLaneColor(r.lane), stroke: "var(--bg)", "stroke-width": "1.5" }, []));
    });
    return svg;
  }

  // GRAPH_ROW_CHIPS caps a row's decorations; the rest fold into one "+N" chip.
  const GRAPH_ROW_CHIPS = 3;
  // graphRefChips returns a row's branch tip, tag and merged-PR chips, capped at GRAPH_ROW_CHIPS; a tip chip opens its branch log.
  function graphRefChips(hash, decor) {
    if (!decor) return [];
    const chips = [];
    const push = (name, node) => chips.push({ name, node });
    const live = decor.tips[hash] || [];
    for (const name of live) push(name, el("a", { class: "chip branch-tip" + (name === decor.defaultBranch ? " default" : ""), href: "#branch:" + name, title: name }, [name]));
    for (const name of decor.tags[hash] || []) push(name, el("a", { class: "chip tag-tip", href: "#tag:" + name, title: name }, [name]));
    for (const m of decor.merged || []) {
      if (!hash.startsWith(m.short) || live.includes(m.name)) continue;
      push(m.name, m.prSha
        ? el("a", { class: "chip branch-tip merged-branch", href: commitRef(m.prSha, "gitmsg/review"), title: m.name + " (merged pull request)" }, [m.name])
        : el("span", { class: "chip branch-tip merged-branch", title: m.name + " (merged pull request)" }, [m.name]));
    }
    if (chips.length <= GRAPH_ROW_CHIPS) return chips.map((c) => c.node);
    const rest = chips.slice(GRAPH_ROW_CHIPS).map((c) => c.name);
    return chips.slice(0, GRAPH_ROW_CHIPS).map((c) => c.node)
      .concat(el("span", { class: "chip branch-tip", title: rest.join("\n") }, ["+" + rest.length]));
  }

  // graphRowText builds a graph row's text column: chips, hash, subject, author and date.
  function graphRowText(r, decor) {
    const c = r.commit;
    const row = el("div", { class: "graph-row-text" }, []);
    for (const chip of graphRefChips(c.hash, decor)) row.append(chip);
    const page = commitRef(c.hash, "");
    row.append(el("a", { class: "hash mono", href: page }, [c.short]));
    row.append(el("a", { class: "graph-subject", href: page }, [subjectBody(c.content)[0] || "(no message)"]));
    row.append(authorLine(forgeAuthor(c), [timeEl(c.authorTime)], el("span", { class: "meta graph-meta" }, []), page));
    return row;
  }

  // graphBody renders the SVG gutter beside GRAPH_ROW_H-tall text rows.
  function graphBody(rows, laneCount, decor) {
    const gutter = buildGraphGutter(rows, laneCount);
    const textCol = el("div", { class: "graph-text-col" }, []);
    for (const r of rows) {
      const line = el("div", { class: "graph-line" }, [graphRowText(r, decor)]);
      line.style.height = GRAPH_ROW_H + "px";
      textCol.append(line);
    }
    return el("div", { class: "graph-body" }, [el("div", { class: "graph-gutter-wrap" }, [gutter]), textCol]);
  }

  // graphView renders the multi-branch commit graph over the newest window with a Load more.
  async function graphView(ctx) {
    let data = await loadGraphWindow(ctx, false);
    const wrap = el("div", { class: "detail graph" }, []);
    wrap.append(headingRow("graph"));
    if (!data.commits.length) { wrap.append(el("div", { class: "empty" }, ["No commits in this repository."])); return [wrap]; }
    // Lanes shift as off-window parents arrive, so a load-more redraws every row.
    const scroll = el("div", { class: "graph-scroll" }, []);
    let moreWrap = null;
    // render lays out lanes over the loaded commits and refreshes Load more.
    function render() {
      const { rows, laneCount } = assignGraphLanes(data.commits);
      scroll.replaceChildren(graphBody(rows, laneCount, data.decor));
      if (moreWrap) { moreWrap.remove(); moreWrap = null; }
      if (!data.truncated) return;
      const btn = el("button", { class: "load-more", type: "button" }, ["Load more"]);
      moreWrap = el("div", { class: "load-more-wrap" }, [btn]);
      btn.addEventListener("click", async () => {
        const restore = busyButton(btn);
        try { data = await loadGraphWindow(ctx, true); render(); }
        catch (e) { restore(); }
      });
      wrap.append(moreWrap);
    }
    wrap.append(scroll);
    render();
    return [wrap];
  }

  // resolveFileRoute returns a file route with the full sha of its commit; a short commit alone that names no commit object is the heading anchor of the file on the branch.
  async function resolveFileRoute(ctx, r) {
    if (!r.commit) return r;
    const sha = await resolveCommitRouteSha(ctx, r.commit, r.branch);
    const obj = sha ? await getObject(ctx, sha) : null;
    if (obj && obj.type === "commit") return Object.assign({}, r, { sha });
    return r.line || r.anchor || r.commit.length === 40 ? r : Object.assign({}, r, { commit: "", anchor: r.commit });
  }

  // treeOrBlob resolves a path on a branch, or in the commit of the route with its full sha, and renders a directory or file.
  async function treeOrBlob(ctx, path, branch, line, lineEnd, commit, sha) {
    const pagesReady = loadFilePages(ctx);
    const tip = commit ? sha : await refTip(ctx, "refs/heads/" + branch);
    if (!tip) return [el("div", { class: "err" }, [commit ? "Commit not found: " + commit : "Branch not found: " + branch])];
    const node = await resolvePath(ctx, tip, path);
    if (!node) return [el("div", { class: "err" }, ["Path not found: " + path])];
    if (node.type === "tree") {
      const [entries] = await Promise.all([getTree(ctx, node.sha), pagesReady]);
      return treeView(ctx, entries || [], path, branch, commit);
    }
    if (node.type === "commit") return blobLabelView(path, branch, "Submodule at " + node.sha.slice(0, 12), node.sha, commit);
    if (node.mode === "120000") {
      const target = await getContentObject(ctx, node.sha);
      if (!target) return [el("div", { class: "err" }, ["Object not found."])];
      return blobLabelView(path, branch, "Symlink to " + new TextDecoder().decode(target.body).trim(), "", commit);
    }
    // A file view awaits the tokenizer, bounded, so the pane renders highlighted the first time.
    const prismReady = langForPath(path) ? ensurePrism() : null;
    const obj = await getContentObject(ctx, node.sha);
    if (!obj) return [el("div", { class: "err" }, ["Object not found."])];
    if (prismReady) await withPrismDeadline(prismReady);
    await pagesReady;
    return blobView(obj.body, path, branch, line, lineEnd, ctx, tip, commit);
  }

  // codeView renders the root tree of the default branch.
  async function codeView(ctx) {
    const head = await headFor(ctx);
    const branch = headBranchName(head);
    if (!branch || !head.sha) return [el("div", { class: "err" }, ["No default branch to browse."])];
    const [entries] = await Promise.all([getTree(ctx, (await resolvePath(ctx, head.sha, "")).sha), loadFilePages(ctx)]);
    return treeView(ctx, entries || [], "", branch);
  }

  // findReadme locates a README entry in a set of root-tree entries.
  function findReadme(entries) {
    const names = ["readme.md", "readme", "readme.markdown", "readme.txt"];
    for (const want of names) {
      const e = entries.find((x) => x.type !== "tree" && x.name.toLowerCase() === want);
      if (e) return e;
    }
    return null;
  }

  // CHEVRON_SVG holds the trusted inline chevron glyphs, parsed like the icon set.
  const CHEVRON_SVG = {
    down: "<svg fill=\"none\" viewBox=\"0 0 16 16\"><path stroke=\"currentColor\" stroke-width=\"1.6\" stroke-linecap=\"round\" stroke-linejoin=\"round\" d=\"m3.5 6 4.5 4.5L12.5 6\"/></svg>",
  };
  const chevronTemplates = new Map();

  // chevronEl clones one chevron glyph into a themed span, or null without DOMParser.
  function chevronEl(dir) {
    if (!chevronTemplates.has(dir)) {
      let node = null;
      try {
        const body = new DOMParser().parseFromString(CHEVRON_SVG[dir], "text/html").body;
        const svgs = body && body.querySelectorAll ? body.querySelectorAll("svg") : [];
        node = svgs && svgs.length ? svgs[0] : null;
      } catch (e) { node = null; }
      chevronTemplates.set(dir, node);
    }
    const tpl = chevronTemplates.get(dir);
    if (!tpl) return null;
    const svg = tpl.cloneNode(true);
    if (svg.setAttribute) svg.setAttribute("aria-hidden", "true");
    return el("span", { class: "gs-icon chevron" }, [svg]);
  }

  // SEARCH_SVG is the trusted magnifier glyph for the Code nav item.
  const SEARCH_SVG = "<svg fill=\"none\" viewBox=\"0 0 16 16\"><circle cx=\"7\" cy=\"7\" r=\"4.25\" stroke=\"currentColor\" stroke-width=\"1.5\"/><path stroke=\"currentColor\" stroke-width=\"1.5\" stroke-linecap=\"round\" d=\"m10.5 10.5 3 3\"/></svg>";
  let searchTemplate;

  // searchIconEl clones the magnifier into a themed span, or null without DOMParser.
  function searchIconEl() {
    if (searchTemplate === undefined) {
      let node = null;
      try {
        const body = new DOMParser().parseFromString(SEARCH_SVG, "text/html").body;
        const svgs = body && body.querySelectorAll ? body.querySelectorAll("svg") : [];
        node = svgs && svgs.length ? svgs[0] : null;
      } catch (e) { node = null; }
      searchTemplate = node;
    }
    if (!searchTemplate) return null;
    const svg = searchTemplate.cloneNode(true);
    if (svg.setAttribute) svg.setAttribute("aria-hidden", "true");
    return el("span", { class: "gs-icon nav-search-icon" }, [svg]);
  }

  // homeFileRows renders the root entries as one-line links, directories first.
  function homeFileRows(ctx, entries, branch) {
    const dirs = entries.filter((e) => e.type === "tree").sort((a, b) => a.name.localeCompare(b.name));
    const files = entries.filter((e) => e.type !== "tree").sort((a, b) => a.name.localeCompare(b.name));
    return dirs.concat(files).map((e) => el("a", { class: "home-row", ...fileLinkAttrs(ctx, e.name, branch) }, [
      treeIcon(e), el("span", { class: "home-row-subject" }, [e.name]),
    ]));
  }

  // homeHead renders the section's head line: the branch chip, then the tip commit as one link.
  function homeHead(branch, latest) {
    const head = el("div", { class: "home-head" }, [el("a", { class: "chip", href: "#branch:" + branch }, ["⎇ " + branch])]);
    if (latest) {
      const meta = authorLine({ name: authorLabel(latest.authorName, latest.authorEmail), email: latest.authorEmail, plain: true }, [timeEl(latest.authorTime), el("span", { class: "hash" }, [latest.short])]);
      head.append(" ", el("a", { class: "home-commit", href: commitRef(latest.hash, branch) }, [el("span", { class: "home-row-subject" }, [subjectBody(latest.content)[0]]), " ", meta]));
    }
    return head;
  }

  // homeView renders the landing: the head line, the first HOME_ROWS root entries with the rest behind their chevron, then the README.
  async function homeView(ctx) {
    const pagesReady = loadFilePages(ctx);
    const head = await headFor(ctx);
    const branch = headBranchName(head);
    const wrap = el("div", { class: "detail" }, []);
    if (!branch || !head.sha) {
      wrap.append(el("div", { class: "empty" }, ["No default branch found."]));
      return [wrap];
    }
    const root = await resolvePath(ctx, head.sha, "");
    const entries = (root && await getTree(ctx, root.sha)) || [];
    const readme = findReadme(entries);
    const commitObj = await getObject(ctx, head.sha);
    const latest = commitObj && commitObj.type === "commit" ? parseCommit(head.sha, commitObj.body) : null;
    await pagesReady;
    const rows = homeFileRows(ctx, entries, branch);
    const section = el("div", { class: "home-section" }, [homeHead(branch, latest)]);
    if (rows.length) {
      const files = el("div", { class: "home-files" }, rows.slice(0, HOME_ROWS));
      if (rows.length > HOME_ROWS) {
        const toggle = el("summary", { class: "home-toggle", "aria-label": "Show all" }, [chevronEl("down") || "⌄"]);
        files.append(el("details", { class: "home-more" }, [toggle].concat(rows.slice(HOME_ROWS))), el("div", { class: "home-fade" }, []));
      }
      wireRouteLinks(files);
      section.append(files);
    }
    wrap.append(section);
    if (readme) {
      const obj = await getContentObject(ctx, readme.sha);
      if (obj) wrap.append(renderMarkdown(stripFrontMatter(new TextDecoder().decode(obj.body)), { ctx, branch, dir: "", tip: head.sha }));
    }
    return [wrap];
  }

  // NAV_COUNT_NOUNS names each counted nav item in its count's title, singular then plural.
  const NAV_COUNT_NOUNS = {
    issues: ["issue", "issues"], milestones: ["milestone", "milestones"], sprints: ["sprint", "sprints"],
    prs: ["pull request", "pull requests"], releases: ["release", "releases"], memos: ["memo", "memos"],
    commits: ["commit", "commits"], branches: ["branch", "branches"], tags: ["tag", "tags"],
  };

  // navFeaturesOff names the PM nav items the framework lacks; no config means the minimal framework, which has neither.
  function navFeaturesOff(config) {
    return ["milestones", "sprints"].filter((key) => !(config && config[key]));
  }

  // applyNavFeatures hides the sidebar links of the PM features the framework lacks.
  async function applyNavFeatures(ctx) {
    if (typeof document === "undefined" || !document.querySelectorAll) return;
    let config = null;
    try { config = await loadSiteConfig(ctx); } catch (e) { config = null; }
    const off = navFeaturesOff(config);
    for (const a of Array.from(document.querySelectorAll("#nav a[data-nav]"))) a.classList.toggle("nav-off", off.includes(a.getAttribute("data-nav")));
  }

  // updateNavCounts writes each sidebar count beside its nav item, the exact number in its title; a failed read leaves the sidebar as it was.
  async function updateNavCounts(ctx) {
    if (typeof document === "undefined" || !document.querySelectorAll) return;
    let counts;
    try { counts = await loadNavCounts(ctx); } catch (e) { return; }
    for (const a of Array.from(document.querySelectorAll("#nav a[data-nav]"))) {
      const key = a.getAttribute("data-nav");
      const nouns = NAV_COUNT_NOUNS[key];
      const n = counts[key];
      const old = a.querySelector(".nav-count");
      if (old) old.remove();
      if (!nouns || n === undefined) continue;
      a.append(el("span", { class: "nav-count", title: n.toLocaleString("en") + " " + nouns[n === 1 ? 0 : 1] }, [compactCount(n)]));
    }
  }

  // codeSidebarTarget maps a code or file route to the sidebar tree's active path, else null.
  function codeSidebarTarget(r) {
    if (!r) return null;
    if (r.type === "code") return { path: "", branch: null };
    if (r.type === "file") return { path: r.path || "", branch: r.branch || null, commit: r.commit, sha: r.sha };
    return null;
  }

  // codeSidebarList builds the sidebar file tree of a code or file route, at its commit when it has one, or null when the route has none or a read fails.
  async function codeSidebarList(ctx, target) {
    try {
      const head = await headFor(ctx);
      const branch = target.branch || headBranchName(head);
      if (!branch) return null;
      const tip = target.commit ? target.sha : await refTip(ctx, "refs/heads/" + branch);
      if (!tip) return null;
      const rootNode = await resolvePath(ctx, tip, "");
      const [rootEntries] = await Promise.all([rootNode && getTree(ctx, rootNode.sha), loadFilePages(ctx)]);
      if (!rootEntries) return null;
      // Ancestors auto-expand so the active row is visible.
      const parts = target.path ? target.path.split("/") : [];
      for (let n = 1; n < parts.length; n++) ctx.treeExpanded.add(parts.slice(0, n).join("/"));
      if (parts.length) {
        const node = await resolvePath(ctx, tip, target.path);
        if (node && node.type === "tree") ctx.treeExpanded.add(target.path);
      }
      const listNode = el("div", { class: "tree-list nav-tree-list" }, []);
      mountTree(ctx, listNode, rootEntries, "", branch, { expanded: ctx.treeExpanded, activePath: target.path }, target.commit);
      return listNode;
    } catch (e) { return null; }
  }

  // markCodeTree turns the caret of the Code nav item while the sidebar tree is shown.
  function markCodeTree(open) {
    const link = typeof document !== "undefined" && document.getElementById ? document.getElementById("nav-code") : null;
    if (link) link.classList.toggle("tree-open", open);
  }

  // applyCodeTreeState hides or shows the filled slot by the context's flag and marks the Code item.
  function applyCodeTreeState(ctx, slot) {
    const filled = slot.childNodes.length > 0;
    slot.classList.toggle("nav-tree-hidden", filled && !!ctx.treeHidden);
    markCodeTree(filled && !ctx.treeHidden);
  }

  // toggleCodeTree hides or shows the sidebar file tree for the life of the context; a click on Code on the code route calls it.
  function toggleCodeTree(ctx) {
    ctx.treeHidden = !ctx.treeHidden;
    const slot = typeof document !== "undefined" && document.getElementById ? document.getElementById("nav-tree-slot") : null;
    if (slot) applyCodeTreeState(ctx, slot);
  }

  // updateCodeSidebar fills or clears the sidebar file tree for the route; any failure clears the slot.
  async function updateCodeSidebar(ctx, r) {
    const slot = typeof document !== "undefined" && document.getElementById ? document.getElementById("nav-tree-slot") : null;
    if (!slot) return;
    const target = codeSidebarTarget(r);
    const listNode = target ? await codeSidebarList(ctx, target) : null;
    slot.replaceChildren(...(listNode ? [listNode] : []));
    applyCodeTreeState(ctx, slot);
  }


  // ---- Browser notifications ----

  // NOTIFY_SENTENCES is the full title of each notification type that names no actor. Mirrors typeSentences in core/notifications/desktop_text.go.
  const NOTIFY_SENTENCES = {
    "issue-assigned": "An issue is assigned to you",
    "review-requested": "Your review is requested",
    "head-advanced": "The head branch of a pull request advanced",
    "base-advanced": "The base branch of a pull request advanced",
    "head-deleted": "The head branch of a pull request is not on its remote",
    "base-deleted": "The base branch of a pull request is not on its remote",
    "branch-diverged": "A branch diverged from its remote",
  };

  // NOTIFY_VERBS is the phrase that follows the actor for each other notification type. Mirrors typeVerbs in core/notifications/desktop_text.go.
  const NOTIFY_VERBS = {
    mention: "mentioned you", reference: "referenced your item", edit: "edited your item", comment: "commented",
    repost: "reposted your post", quote: "quoted your post", follow: "added your repository to a list",
    "issue-closed": "closed an issue of yours", "issue-reopened": "reopened an issue of yours",
    "fork-issue": "opened an issue on a fork", "fork-pr": "opened a pull request",
    feedback: "commented on a pull request", approved: "approved a pull request", "changes-requested": "requested changes",
    "pr-merged": "merged your pull request", "pr-closed": "closed your pull request", "pr-ready": "marked a pull request ready",
    "new-release": "published a release", "memo-comment": "commented on your memo", "inherited-policy": "added a critical memo",
    activity: "added an item",
  };

  // NOTIFY_ACTOR_LIMIT, NOTIFY_PHRASE_LIMIT, NOTIFY_LINE_LIMIT and NOTIFY_CONTEXT_LIMIT are the code points of the actor, of a phrase or a repository name, of line 1 and of the subject in the context line.
  const NOTIFY_ACTOR_LIMIT = 30, NOTIFY_PHRASE_LIMIT = 60, NOTIFY_LINE_LIMIT = 100, NOTIFY_CONTEXT_LIMIT = 40;

  // SAFE_LINE_END ends a line; SAFE_LINE_DROP is a control, bidi or zero-width character; SAFE_LINE_SPACE is a space separator; SAFE_LINE_JOIN is a joiner or a variation selector.
  const SAFE_LINE_END = /[\n\r\v\f\u0085\u2028\u2029]/;
  const SAFE_LINE_DROP = /[\u0000-\u001f\u007f-\u009f\u061c\u200b\u200e\u200f\u202a-\u202e\u2066-\u2069\ufeff]/g;
  const SAFE_LINE_SPACE = /[\u0020\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000]+/g;
  const SAFE_LINE_JOIN = /^(?:\u200d|[\ufe00-\ufe0f]|\udb40[\udd00-\uddef])$/;

  // safeLine returns the first line of s that is not empty, with no control, bidi or zero-width character and its spaces collapsed, cut to limit code points with "..." inside the limit; a limit of 0 does not cut. Mirrors text.SafeLine in Go.
  function safeLine(s, limit) {
    const whole = String(s || "").replace(/[\ud800-\udbff][\udc00-\udfff]|[\ud800-\udfff]/g, (m) => (m.length === 2 ? m : "\ufffd"));
    for (const raw of whole.split(SAFE_LINE_END)) {
      const line = raw.replace(/\t/g, " ").replace(SAFE_LINE_DROP, "").replace(SAFE_LINE_SPACE, " ").trim();
      if (!line) continue;
      const points = Array.from(line);
      if (!limit || points.length <= limit) return line;
      if (limit < 4) return limit < 3 ? points.slice(0, limit).join("") : "...";
      const kept = points.slice(0, limit - 3);
      while (kept.length && SAFE_LINE_JOIN.test(kept[kept.length - 1])) kept.pop();
      return kept.join("") + "...";
    }
    return "";
  }

  // notificationText returns the title and the body of a notification from its parts, each remote part as a safe line. Mirrors MessageText in Go; parity_fixtures.json pins the two.
  function notificationText(type, actor, repo, subject, excerpt, phrase, glyph) {
    const sentence = Object.prototype.hasOwnProperty.call(NOTIFY_SENTENCES, type);
    let title = safeLine(phrase, NOTIFY_PHRASE_LIMIT) || (sentence ? NOTIFY_SENTENCES[type] : Object.prototype.hasOwnProperty.call(NOTIFY_VERBS, type) ? NOTIFY_VERBS[type] : type);
    const who = sentence ? "" : safeLine(actor, NOTIFY_ACTOR_LIMIT);
    if (who) title = who + " " + title;
    if (glyph) title = glyph + " " + title;
    if (type === "follow") return { title, body: "" };
    const place = safeLine(repo, NOTIFY_PHRASE_LIMIT), line = safeLine(excerpt, NOTIFY_LINE_LIMIT);
    const join = (sep, parts) => parts.filter(Boolean).join(sep);
    if (!line) return { title, body: join("\n", [safeLine(subject, NOTIFY_LINE_LIMIT), place]) };
    return { title, body: join("\n", [line, join(" · ", [safeLine(subject, NOTIFY_CONTEXT_LIMIT), place])]) };
  }

  // NOTIFY_CAP is the most new items that get one notification each; more get one summary, as on the desktop.
  const NOTIFY_CAP = 3;

  // NOTIFY_SEEN_KEY prefixes the localStorage key of the seen mark of one site base.
  const NOTIFY_SEEN_KEY = "gs-notify-seen:";

  // NOTIFY_SEEN_MAX bounds the seen mark: the hashes of the newest window of the lanes, then the hashes of the mark before it.
  const NOTIFY_SEEN_MAX = 500;

  // notifyRun loads the items, shows those whose hash the seen mark of base does not hold, then writes the mark; with no mark it writes the baseline and shows nothing, and a failed load or storage leaves the mark as it was.
  async function notifyRun(store, base, load, show) {
    if (!store) return [];
    const key = NOTIFY_SEEN_KEY + base;
    let raw;
    try { raw = store.getItem(key); } catch (e) { return []; }
    let seen = null;
    try { seen = JSON.parse(raw || "null"); } catch (e) { seen = null; }
    const known = Array.isArray(seen) ? new Set(seen) : null;
    const items = await load();
    const fresh = known ? items.filter((it) => !known.has(it.commit.short)) : [];
    if (fresh.length) await show(fresh, items);
    const shorts = Array.from(new Set(items.map((it) => it.commit.short)));
    const held = new Set(shorts);
    const next = shorts.concat((known ? Array.from(known) : []).filter((h) => !held.has(h))).slice(0, NOTIFY_SEEN_MAX);
    try { store.setItem(key, JSON.stringify(next)); } catch (e) { /* the next run shows these items again */ }
    return fresh;
  }

  // notifyType returns the notification type that ties an item to the email, or ""; byShort finds the post that a comment answers.
  function notifyType(item, email, byShort) {
    const h = item.header || {};
    const listed = (field) => GSR.hasPerson(String(h[field] || "").split(","), email);
    for (const m of String(item.content || "").matchAll(MENTION_RE)) if (GSR.samePerson(m[2], email)) return "mention";
    if (item._ext === "pm" && listed("assignees")) return "issue-assigned";
    if (item._ext === "review" && listed("reviewers")) return "review-requested";
    if (facetType(item, item._ext) === "comment") {
      const original = byShort.get(GSR.refTarget(h.original || "", ""));
      if (original && GSR.samePerson(effectiveAuthorEmail(original.commit, original.header), email)) return "comment";
    }
    return "";
  }

  // notifyActor returns who did the act of a new item through GSR.actor: the person who adopted a copy, the origin author of an import, else the git author.
  function notifyActor(item) {
    return GSR.actor(resolveEntry(item.commit, item.header));
  }

  // pickNotifyItems keeps the new items for the reader as { item, type, original }: with an email, those that mention it, assign it, request its review or answer its post, and never one whose actor is the reader; without one, every new item with no type. original is the item that a comment answers, when the window has it.
  function pickNotifyItems(fresh, all, email) {
    const want = String(email || "").trim();
    const byShort = new Map(all.map((it) => [it.commit.short, it]));
    const pick = (item, type) => ({ item, type, original: byShort.get(GSR.refTarget((item.header || {}).original || "", "")) });
    if (!want) return fresh.map((item) => pick(item, ""));
    const out = [];
    for (const item of fresh) {
      if (GSR.samePerson(notifyActor(item).email, want)) continue;
      const type = notifyType(item, want, byShort);
      if (type) out.push(pick(item, type));
    }
    return out;
  }

  // NEW_ITEM_PHRASES is the phrase after the actor of a new item, by its kind. Mirrors newItemPhrases in core/notifications/desktop_text.go.
  const NEW_ITEM_PHRASES = { post: "posted", comment: "commented", repost: "reposted", quote: "quoted", issue: "opened an issue", "pull-request": "opened a pull request", feedback: "commented on a pull request", milestone: "added a milestone", sprint: "added a sprint", release: "published a release", memo: "added a memo", commit: "committed" };

  // newItemPhrase returns the phrase of a new item of a kind, or the verb of an activity.
  function newItemPhrase(kind) {
    return Object.prototype.hasOwnProperty.call(NEW_ITEM_PHRASES, kind) ? NEW_ITEM_PHRASES[kind] : NOTIFY_VERBS.activity;
  }

  // notifyItemText returns the title and the body of a picked item: the commit subject is line 1 of a mention and of a comment, whose original is the subject, and the subject of each other item; a code commit has no glyph.
  function notifyItemText({ item, type, original }, repo) {
    const kind = facetType(item, item._ext);
    const glyph = item._ext === "code" ? "" : typeGlyph(item, item._ext);
    const line = itemSubject(item), answered = original ? itemSubject(original) : "";
    const actor = notifyActor(item), who = authorLabel(actor.name, actor.email);
    if (type === "mention") return notificationText(type, who, repo, "", line, "", glyph);
    if (type === "comment" || (!type && kind === "comment")) return notificationText(type || "activity", who, repo, answered, line, type ? "" : newItemPhrase(kind), glyph);
    if (type) return notificationText(type, who, repo, line, "", "", glyph);
    return notificationText("activity", who, repo, line, "", newItemPhrase(kind), glyph);
  }

  // NOTIFY_SUMMARY_TAG is the tag of the summary, so a new summary replaces the one before it.
  const NOTIFY_SUMMARY_TAG = "summary";

  // notifyMessages returns one message per picked item, or one summary over the cap that lists the first titles; repo is the context line, the site title or the repository. A message has a title, a body, the route a click opens and a tag.
  function notifyMessages(picked, repo) {
    const texts = picked.map((p) => notifyItemText(p, repo));
    if (picked.length > NOTIFY_CAP) {
      const lines = texts.slice(0, NOTIFY_CAP).map((t) => t.title).concat("and " + (picked.length - NOTIFY_CAP) + " more");
      return [{ title: picked.length + " new notifications", body: lines.join("\n"), route: "#/timeline", tag: NOTIFY_SUMMARY_TAG }];
    }
    return picked.map(({ item }, i) => ({ title: texts[i].title, body: texts[i].body, route: "#commit:" + item.commit.short, tag: item.commit.short }));
  }

  // pageNotification shows one message through the page; a click focuses the tab and opens the route of the message in it.
  function pageNotification(m, opts) {
    let n;
    try { n = new window.Notification(m.title, opts); } catch (e) { return; }
    n.onclick = () => {
      try { window.focus(); } catch (e) { /* the route still opens */ }
      location.hash = m.route;
      if (typeof n.close === "function") n.close();
    };
  }

  // showNotifications shows each message through the registration of the site worker, which keeps it after the tab closes, else or on a refusal through the page; page is the URL of the tab without its hash.
  function showNotifications(messages, iconHref, registration, page) {
    const shown = [];
    for (const m of messages) {
      const opts = { body: m.body };
      if (iconHref) opts.icon = iconHref;
      if (m.tag) opts.tag = m.tag;
      if (!registration) { pageNotification(m, opts); continue; }
      const withData = Object.assign({}, opts, { data: { page, route: m.route } });
      shown.push(Promise.resolve().then(() => registration.showNotification(m.title, withData)).catch(() => pageNotification(m, opts)));
    }
    return Promise.all(shown);
  }

  // NOTIFY_EMAIL_KEY is the localStorage key of the reader's email, one per origin.
  const NOTIFY_EMAIL_KEY = "gs-notify-email";

  // NOTIFY_PROBE_KEY is the key a storage probe writes and removes.
  const NOTIFY_PROBE_KEY = "gs-notify-probe";

  // storageProbe is the storage the probe tested and whether it took a write, so a page writes the probe key once.
  let storageProbe = null;

  // notifyStorage returns localStorage when it accepts a write, else null.
  function notifyStorage() {
    try {
      const store = typeof localStorage !== "undefined" ? localStorage : null;
      if (!store) return null;
      if (!storageProbe || storageProbe.store !== store) {
        let ok = true;
        try { store.setItem(NOTIFY_PROBE_KEY, "1"); store.removeItem(NOTIFY_PROBE_KEY); } catch (e) { ok = false; }
        storageProbe = { store, ok };
      }
      return storageProbe.ok ? store : null;
    } catch (e) { return null; }
  }

  // readNotifyEmail returns the reader's email, or "" when none is kept.
  function readNotifyEmail() {
    try { return (notifyStorage() && localStorage.getItem(NOTIFY_EMAIL_KEY)) || ""; } catch (e) { return ""; }
  }

  // writeNotifyEmail keeps the reader's email, and removes it when the value is empty.
  function writeNotifyEmail(value) {
    const email = String(value || "").trim();
    try {
      if (email) localStorage.setItem(NOTIFY_EMAIL_KEY, email);
      else localStorage.removeItem(NOTIFY_EMAIL_KEY);
    } catch (e) { /* the panel already says the browser keeps no settings */ }
  }

  // notifyState returns the state of browser notifications on this page: unsupported, insecure, nostore, default, granted or denied.
  function notifyState() {
    const api = typeof window !== "undefined" ? window.Notification : undefined;
    if (!api) return "unsupported";
    if (window.isSecureContext === false) return "insecure";
    if (!notifyStorage()) return "nostore";
    return api.permission === "granted" || api.permission === "denied" ? api.permission : "default";
  }

  // NOTIFY_STATE_TEXT is the line the panel shows for each state.
  const NOTIFY_STATE_TEXT = {
    unsupported: "This browser cannot show notifications.",
    insecure: "Notifications need a page on https.",
    nostore: "This browser cannot keep notification settings for this site.",
    default: "Notifications are off.",
    granted: "Notifications are on while this tab is open.",
    denied: "The browser blocks notifications for this site. Allow them in the browser settings.",
  };

  // requestNotifyPermission asks the browser for permission and calls done once with the result; only a click on the panel button calls it.
  function requestNotifyPermission(done) {
    let called = false;
    const once = (perm) => { if (called) return; called = true; done(perm); };
    let pending = null;
    try { pending = window.Notification.requestPermission(once); } catch (e) { once(notifyState()); return; }
    if (pending && typeof pending.then === "function") pending.then(once, () => once(notifyState()));
  }

  // notifyPanel builds the notification panel: the state line, the button that asks for permission, and the email filter; onGranted runs after the browser grants permission.
  function notifyPanel(onGranted) {
    const state = notifyState();
    const line = el("div", { class: "notify-state" }, [NOTIFY_STATE_TEXT[state]]);
    const panel = el("div", { id: "notify-panel", class: "notify-panel" }, [line]);
    if (state === "default") {
      const btn = el("button", { class: "pref-btn", type: "button" }, ["Turn on notifications"]);
      btn.addEventListener("click", () => requestNotifyPermission((perm) => {
        const now = notifyState();
        line.textContent = NOTIFY_STATE_TEXT[now];
        if (now !== "default") btn.remove();
        if (perm === "granted" && onGranted) onGranted();
      }));
      panel.append(btn);
    }
    if (state === "default" || state === "granted" || state === "denied") {
      const input = el("input", { class: "search-input notify-email", type: "email", autocomplete: "email", placeholder: "empty for all new items", value: readNotifyEmail() });
      input.addEventListener("change", () => writeNotifyEmail(input.value));
      panel.append(el("label", { class: "notify-label" }, ["Notify me about items for", input]));
    }
    return panel;
  }


  Object.assign(NS, { shareURL, LIST_HEADINGS, LIST_EMPTY, routeTitle, headingRow, DIFF_FILE_CAP, PR_DIFF_NOTICE, isGeneratedFile, REF_LINK_RE, MENTION_RE, notificationText, safeLine, newItemPhrase, notifyPanel, notifyState, notifyStorage, readNotifyEmail, notifyRun, pickNotifyItems, notifyMessages, showNotifications, RELEASE_DETAIL_SKIP, trailerRows, FORK_DIFF_NOTICE, forkDiffSection, diffSection, diffStatusLabel, hunkHeadText, prDiffNotice, listHeading, analyticsView, mdSlug, authorEl, embeddedQuotes, missingParentQuote, authorAvatar, setAvatarKeys, avatarInitials, avatarHue, AVATAR_HUES, countHead, autoScrollListView, boardView, boardBody, branchLogView, branchesView, commitsView, compareView, enrichDetail, ensureGrammar, ensurePrism, feedbackCard, feedbackFileRef, highlightsSettled, setGrammarBase, setRefContext, chipEl, highlightTo, langForPath, langForFence, graphView, headTagLink, codeSidebarTarget, codeView, commitCard, commitDetail, configView, el, filteredListView, focusSearchInput, focusTreeSearch, highlightNav, homeView, icon, iconEl, issuesBody, milestonesBody, sprintsBody, MILESTONE_STATES, SPRINT_STATES, itemDetail, listDetailView, listMemberRow, listsView, memoCard, metaRow, mountTree, openFullscreen, pagedListView, prCard, PR_STATES, releaseCard, renderInline, renderList, renderMarkdown, renderCommitBody, revokeObjectUrls, sanitizeInert, searchIconEl, searchResultCard, searchView, setView, spinner, subjectBody, tagsView, tagDetail, timelineCard, cardsHeading, toggleCodeTree, resolveFileRoute, treeOrBlob, updateCodeSidebar, updateNavCounts, applyNavFeatures, navFeaturesOff, listLink, applyIssuesView, readPlaces, writePlace, placeOf, placeY, beginPlace, placeRows, showPlace, keepPlace, wirePlace });
  if (typeof module !== "undefined" && module.exports) module.exports = NS;
})();
