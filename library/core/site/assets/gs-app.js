// gs-app.js - boot layer: router dispatch, nav wiring (highlight, sidebar tree
// slot, memos reveal), init/hashchange, and object-URL lifecycle. Extends the
// shared GS namespace defined by gs-core.js and gs-render.js.

if (typeof module !== "undefined" && module.exports) { require("./gs-resolve.js"); require("./gs-core.js"); require("./gs-render.js"); }
(function () {
  const root = (typeof globalThis !== "undefined") ? globalThis : (typeof window !== "undefined" ? window : this);
  const NS = root.GS || (root.GS = {});
  const { COMMIT_VIEW, LIST_EMPTY, deriveBase, findForkPull, findRefItem, repoTitle, loadExtItemsAll, loadExtItemsWindow, laneType, newestFirst, hydrateItems, loadForkPulls, loadInteractionCounts, loadFilePages, countsFor, manifestFor, loadSiteCustomization, siteFaviconHref, loadTimelineWindow, completeTimeline, mdSlug, newContext, objectStore, parseRoute, readRefMode, routeTitle, PR_STATES, analyticsView, autoScrollListView, boardView, branchLogView, branchesView, commitsView, compareView, highlightsSettled, loadAvatarManifest, setAvatarKeys, loadMarkChecks, setSiteChecks, setGrammarBase, setRefContext, graphView, codeView, commitDetail, configView, el, filteredListView, focusSearchInput, focusTreeSearch, highlightNav, homeView, issuesBody, milestonesBody, sprintsBody, itemDetail, listDetailView, listsView, memoCard, pagedListView, prCard, releaseCard, renderList, revokeObjectUrls, searchIconEl, searchView, spinner, tagsView, tagDetail, timelineCard, cardsHeading, toggleCodeTree, treeOrBlob, updateCodeSidebar, updateNavCounts, applyNavFeatures, applyIssuesView, beginPlace, placeRows, showPlace, keepPlace, wirePlace, notifyPanel, notifyState, notifyStorage, readNotifyEmail, loadNotifyItems, notifyRun, pickNotifyItems, notifyMessages, showNotifications } = NS;

  // pendingTreeFocus defers focusing the file-tree search until after a Code
  // route renders (when the magnifier is clicked from a non-code view).
  let pendingTreeFocus = false;

  // routeGen is a monotonic token bumped on every route() entry. A route captures
  // its own gen and paints the shared #view only while it is still the current
  // one, so a slower earlier navigation can never clobber a newer view that has
  // already painted (rapid nav timeline→detail, or two overlapping route drivers).
  let routeGen = 0;

  // lastRoute is the hash and the page entry of the route that started last, which a late verified.json renders one more time.
  let lastRoute = null;

  // WATCHDOG_MS bounds how long a route may sit on the loading placeholder
  // before the boot watchdog surfaces a visible error (a large real repo can
  // take several seconds to hydrate its first window, so this is generous: it
  // only trips on a real stall, never a slow-but-progressing load).
  const WATCHDOG_MS = 30000;

  // CUSTOMIZATION_WAIT_MS bounds how long the first route waits for the site customization; a stalled customization never holds the first paint.
  const CUSTOMIZATION_WAIT_MS = 2000;

  // firstViewSignalled guards the page-entry boot handshake: gs-upgrade.js holds
  // the content slot on a loading treatment and installs window.__gsOnFirstView,
  // called once after the first route settles, including any ctx.viewSettled an
  // above-the-fold section publishes. Call it on every route exit, painted or
  // errored, so a failed route reveals its own error surface.
  let firstViewSignalled = false;

  // signalFirstView performs that handshake; a no-op in the plain shell, which
  // installs no callback (its chrome is the served document).
  async function signalFirstView(ctx) {
    if (firstViewSignalled) return;
    firstViewSignalled = true;
    try { await (ctx && ctx.viewSettled); } catch (e) { /* a failed section never holds the reveal */ }
    // prism.js is no longer part of the boot, so a first view WITH code in it
    // starts a highlight upgrade of its own. Wait for that too: the reveal's
    // whole promise is that the app is finished at the instant it appears, and
    // revealing plain code that highlights a beat later is the second transition
    // this handshake exists to avoid. Only prism-driven upgrades are waited on
    // (highlightsSettled), never the lazy grammars, which were always progressive,
    // and that wait is deadline-bounded: an optional tokenizer that stalls must
    // never be what strands the reveal (and with it a rendered app) behind a
    // give-up watchdog.
    try { await highlightsSettled(); } catch (e) { /* a failed load never holds the reveal */ }
    const reveal = (typeof window !== "undefined") ? window.__gsOnFirstView : null;
    if (typeof reveal !== "function") return;
    window.__gsOnFirstView = null;
    try { reveal(); } catch (e) { /* the app rendered either way */ }
  }

  // scrollToAnchor scrolls to a rendered markdown heading (md- slugged id),
  // retrying briefly because markdown panes can fill in after the view mounts.
  function scrollToAnchor(slug, tries) {
    const t = document.getElementById("md-" + mdSlug(slug));
    if (t && t.scrollIntoView) { t.scrollIntoView(); return; }
    if (tries > 0 && typeof setTimeout === "function") setTimeout(() => scrollToAnchor(slug, tries - 1), 200);
  }

  // scrollToId scrolls to a rendered element by its literal id — the commits
  // list's `c-<sha12>` rows, which carry the id the generated page gives them so
  // a citable row URL still lands on the row once the app has taken the page
  // over. Unlike scrollToAnchor it does no slugging: the id IS the anchor.
  function scrollToId(id) {
    const t = document.getElementById(id);
    if (t && t.scrollIntoView) t.scrollIntoView();
  }

  // CLICK_ROUTE_MS is how long after a click a route counts as the result of that click.
  const CLICK_ROUTE_MS = 1000;

  // navClick is the address, the time and the kind of the last click: the list link of an item, or another click.
  let navClick = null;

  // traversed tells if the last navigation that the browser reported is a Back or Forward, null when it has no Navigation API.
  let traversed = null;

  // noteClick keeps the last click, so the next route can tell the list link from the sidebar and the other links.
  function noteClick(ev) {
    const a = ev && ev.target && ev.target.closest ? ev.target.closest("a") : null;
    navClick = { list: !!(a && a.classList.contains("back")), href: a ? a.getAttribute("href") : null, at: Date.now() };
  }

  // watchTraversal follows the navigations of the Navigation API, where the browser has one, to see a Back or Forward.
  function watchTraversal() {
    const nav = typeof navigation !== "undefined" ? navigation : null;
    if (!nav || typeof nav.addEventListener !== "function") return;
    traversed = false;
    nav.addEventListener("navigate", (e) => { if (e.navigationType !== "replace") traversed = e.navigationType === "traverse"; });
  }

  // pageNavigation gives the type of the load of the page: navigate, reload or back_forward, "" when the browser does not say.
  function pageNavigation() {
    try { const e = performance.getEntriesByType("navigation")[0]; return (e && e.type) || ""; } catch (e) { return ""; }
  }

  // restoresPlace tells if a list route puts back its place: after a traversal of the history it does, after a click only for the list link, as a first route after a reload or Back, and as a later route when the browser does not report a traversal.
  function restoresPlace(click, first, kind) {
    if (kind === "traverse") return true;
    if (click) return click.list;
    if (first) return kind === "reload" || kind === "back_forward";
    return kind === "";
  }

  // route renders the hash route into #view; entry is the page entry gs-upgrade.js describes, given only to the first route; again renders the last route one more time at its place.
  async function route(ctx, entryHash, entry, again) {
    // Claim the current route generation. Every paint below goes through the
    // guarded `setView`, which drops writes once a newer route() has started —
    // so a slow earlier route (its async view resolving late) cannot overwrite a
    // newer route's already-painted view. `setView` here shadows the module one.
    const myGen = ++routeGen;
    const setView = (nodes) => { if (myGen === routeGen) NS.setView(nodes); };
    // A navigation aborts the transfers of the route before it; the object reads of this route carry its signal.
    if (ctx.abort) ctx.abort.abort();
    ctx.abort = typeof AbortController !== "undefined" ? new AbortController() : null;
    ctx.signal = ctx.abort ? ctx.abort.signal : undefined;
    // Point the grammar loader at this session's bucket base (idempotent), so a
    // caller that drives route() directly (headless tests) still lazy-loads
    // grammars from the right place without going through init().
    if (ctx && ctx.base) setGrammarBase(ctx.base + (window.GS_SHELL || ""));
    setRefContext(ctx);
    // Capture the hash NOW: on an upgraded page, gs-upgrade's syncURL rewrites
    // the URL to a clean (hashless) page URL right after this handler's
    // synchronous prefix, so location.hash is unreliable after the first await.
    const hashAtEntry = entryHash === undefined ? location.hash : entryHash;
    const r = parseRoute(hashAtEntry);
    lastRoute = { hash: hashAtEntry, entry };
    // Remember the last in-app hash so a detail page's "back" returns to where the
    // user came from (a board/milestone/sprint/search list), not a fixed default.
    // Updated AFTER a detail render reads it (see recordRoute at the end).
    let activeTab = "";
    if (r.type === "index") activeTab = r.tab;
    else if (r.type === "commit" && COMMIT_VIEW[r.branch]) activeTab = COMMIT_VIEW[r.branch].tab;
    else if (r.type === "home") activeTab = "home";
    else if (r.type === "code" || r.type === "file") activeTab = "code";
    else if (r.type === "commits") activeTab = "commits";
    else if (r.type === "branches" || r.type === "branch" || r.type === "compare") activeTab = "branches";
    else if (r.type === "graph") activeTab = "graph";
    else if (r.type === "tags" || r.type === "tag") activeTab = "tags";
    else if (r.type === "analytics") activeTab = "analytics";
    else if (r.type === "board") activeTab = "issues";
    else if (r.type === "search") activeTab = "search";
    else if (r.type === "lists" || r.type === "list") activeTab = "lists";
    else if (r.type === "config") activeTab = "config";
    highlightNav(activeTab);
    revokeObjectUrls();
    const click = navClick && Date.now() - navClick.at < CLICK_ROUTE_MS && (navClick.href === null || navClick.href === hashAtEntry) ? navClick : null;
    const kind = myGen === 1 ? pageNavigation() : traversed === null ? "" : traversed ? "traverse" : "push";
    navClick = null;
    if (traversed) traversed = false;
    // The place of the list before stops before the spinner moves the page.
    beginPlace(ctx.base, r.type === "index" ? r.tab : "", again || restoresPlace(click, myGen === 1, kind), myGen === 1);
    const placeShown = () => { if (myGen === routeGen) showPlace(); };
    let subject = "";
    // An adopted served page stays as the view until the route's data replaces it.
    const adopted = !!(entry && entry.adopted);
    if (!adopted && !again) setView([el("div", { class: "loading" }, [spinner()])]);
    // Boot watchdog: a route whose async work never settles would otherwise sit on
    // the spinner with no console error. If the view is still the loading placeholder
    // after WATCHDOG_MS, surface a visible error and log it. `settled` is flipped by
    // every real setView below (routeSettled), so a slow load that painted is spared.
    let settled = false;
    const watchdog = (typeof setTimeout === "function") ? setTimeout(() => {
      if (settled || adopted) return;
      try { if (typeof console !== "undefined" && console.error) console.error("gitsocial: route " + location.hash + " did not render within " + (WATCHDOG_MS / 1000) + "s (possible stalled load)"); } catch (e) { /* no console */ }
      setView([el("div", { class: "err" }, [
        "This view has stalled. Reload the page.",
      ])]);
    }, WATCHDOG_MS) : null;
    // routeSettled marks the route resolved and clears the watchdog — called on
    // every render exit (success, handled error, or the catch below).
    const routeSettled = () => { settled = true; if (watchdog && typeof clearTimeout === "function") clearTimeout(watchdog); };
    // hydrateList fills the bodies of a list's drawn cards for their excerpts; a fork pull request has no body in the bucket.
    const hydrateList = (items) => hydrateItems(ctx, items.filter((it) => !it.fork));
    try {
      if (ctx.refMode === undefined) {
        // Virtually every route consults the refs manifest right after this
        // (refTip's fast path), and the two are independent no-cache GETs — so
        // start the manifest fetch alongside the ref-mode read instead of after
        // it. manifestFor memoizes the in-flight promise, so this only moves
        // the request earlier; ref-mode authority order is unchanged. The no-op
        // catch keeps a failing prefetch (e.g. a 403 bucket) from surfacing as
        // an unhandled rejection — real consumers await the same memo and get
        // the real error through the route's own handling.
        manifestFor(ctx).catch(() => {});
        ctx.refMode = await readRefMode(ctx.base);
      }
      if (ctx.refMode && ctx.refMode !== "etag") {
        if (!(await manifestFor(ctx))) {
          setView([el("div", { class: "err" }, [
            "This bucket's \"" + ctx.refMode + "\" refs need a refs manifest it has not published. " +
            "Run gitsocial push --site-only to publish one.",
          ])]);
          return;
        }
      }
      if (r.type === "index" && r.tab === "timeline") {
        // First paint must not wait on the interaction counts: on a mid-push or
        // index-stale bucket the count load can walk loose objects, so gating the
        // window behind it (an old Promise.all) left the page on the spinner behind
        // a long walk. Paint the window immediately with no counts, then load them
        // in the background and re-draw the visible cards once they arrive. `counts`
        // is a live reference the drawBody closure reads each render, so both the
        // initial slice and every autoscroll window pick up counts as soon as ready.
        // The bodies are the same bargain: one bucket read per item, so the window
        // paints from the metadata index alone and they redraw the same cards when
        // they land, with ctx.viewSettled holding a page entry's reveal until then.
        const first = await loadTimelineWindow(ctx, false, placeRows("timeline"));
        let counts = null;
        let lastRedraw = null, listBox = null, drawn = "";
        const redraw = () => { if (lastRedraw) lastRedraw(); };
        const rowsOf = (items) => items.map((it) => it.commit.hash + (it.versions || []).length).join();
        const drawBody = (items, box) => { listBox = box; drawn = rowsOf(items); lastRedraw = () => box.replaceChildren(...renderList(items, (it) => timelineCard(it, countsFor(counts, (it._target || it).commit.short)), LIST_EMPTY.timeline)); lastRedraw(); };
        const list = autoScrollListView(first, drawBody,
          async () => { const next = await loadTimelineWindow(ctx, true); next.hydrated.then(redraw); return next; });
        setView([cardsHeading("timeline", list[0]), ...list]);
        placeShown();
        ctx.viewSettled = first.hydrated.then(redraw);
        loadInteractionCounts(ctx).then((c) => { counts = c; redraw(); }).catch(() => {});
        // The first window comes from the newest shards; the window after the full index has the actions whose first version is older.
        completeTimeline(ctx).then((win) => { if (!win || myGen !== routeGen || rowsOf(win.items) === drawn) return; keepPlace(() => drawBody(win.items, listBox)); win.hydrated.then(redraw); }).catch(() => {});
      } else if (r.type === "index" && r.tab === "memos") {
        // The counts load behind the first paint, as on the timeline, and redraw the cards when they land.
        const first = await loadExtItemsWindow(ctx, "memo", false, placeRows("memos"));
        let counts = null, redraw = null;
        const list = pagedListView(first,
          (items, box) => { redraw = () => box.replaceChildren(...renderList(items.filter((i) => laneType(i, "memo") === "memo"), (it) => memoCard(it, countsFor(counts, it.commit.short)), LIST_EMPTY.memos)); redraw(); },
          () => loadExtItemsWindow(ctx, "memo", true));
        setView([cardsHeading("memos", list[0]), ...list]);
        placeShown();
        loadInteractionCounts(ctx).then((c) => { counts = c; if (redraw) redraw(); }).catch(() => {});
      } else if (r.type === "index" && r.tab === "issues") {
        // Full pm set (metadata-only, cheap and refreshed on every push) so the
        // state-filter counts are exact on first paint; the list paginates client-side.
        const [pm, counts] = await Promise.all([loadExtItemsAll(ctx, "pm"), loadInteractionCounts(ctx)]);
        const view = issuesBody(pm, counts, hydrateList);
        ctx.viewSettled = view[0].__hydrated;
        setView(view);
        placeShown();
      } else if (r.type === "index" && (r.tab === "milestones" || r.tab === "sprints")) {
        // The excerpts fill after the paint, as on the issues list; the counts redraw the cards when they land.
        const body = r.tab === "milestones" ? milestonesBody : sprintsBody;
        const pm = await loadExtItemsAll(ctx, "pm");
        const view = body(pm, null, hydrateList);
        ctx.viewSettled = view[0].__hydrated;
        setView(view);
        placeShown();
        // The second build draws as many rows as the first, and keeps the row at the top of the window.
        loadInteractionCounts(ctx).then((c) => { if (myGen === routeGen) keepPlace(() => setView(body(pm, c, hydrateList))); }).catch(() => {});
      } else if (r.type === "index" && r.tab === "prs") {
        // The fork area's pull requests join the repository's own, newest first.
        const [all, forks, counts] = await Promise.all([loadExtItemsAll(ctx, "review"), loadForkPulls(ctx), loadInteractionCounts(ctx)]);
        const pulls = all.filter((i) => laneType(i, "review") === "pull-request").concat(forks).sort(newestFirst);
        const view = filteredListView(pulls, (it) => prCard(it, countsFor(counts, it.commit.short)), "prs", PR_STATES, LIST_EMPTY.prs, hydrateList);
        ctx.viewSettled = view[0].__hydrated;
        setView(view);
        placeShown();
      } else if (r.type === "index" && r.tab === "releases") {
        const relsOf = (items) => items.filter((i) => laneType(i, "release") === "release");
        const first = await loadExtItemsWindow(ctx, "release", false, placeRows("releases"));
        let counts = null, redraw = null;
        // The total-count line (the branches/tags treatment) fills in once the
        // full metadata index is resident; the windowed list never waits on it,
        // and the drained shards are the same ones "Load more" would fetch.
        const count = el("div", { class: "view-count" }, []);
        loadExtItemsAll(ctx, "release").then((all) => {
          const n = relsOf(all).length;
          if (n) count.textContent = n + (n === 1 ? " release" : " releases");
        }).catch(() => {});
        const list = pagedListView(first,
          (items, box) => { redraw = () => box.replaceChildren(...renderList(relsOf(items), (it) => releaseCard(it, countsFor(counts, it.commit.short)), LIST_EMPTY.releases)); redraw(); },
          () => loadExtItemsWindow(ctx, "release", true));
        setView([cardsHeading("releases", list[0], count), ...list]);
        placeShown();
        loadInteractionCounts(ctx).then((c) => { counts = c; if (redraw) redraw(); }).catch(() => {});
      } else if (r.type === "commit") {
        // A branchless route resolves by hash through the item indexes and the fork area first, so an item opens as an item and a code commit as its page.
        const found = r.branch ? null : (await findRefItem(ctx, r.hash, "")) || (await findForkPull(ctx, r.hash) ? { branch: "gitmsg/review" } : null);
        const branch = found ? found.branch : r.branch;
        const view = COMMIT_VIEW[branch] ? await itemDetail(ctx, r.hash, branch, adopted ? () => {} : setView, (tab) => { if (myGen === routeGen) highlightNav(tab); }) : await commitDetail(ctx, r.hash, r.branch);
        subject = (view[0] && view[0].__subject) || "";
        setView(view);
        // An item with no generated page gets back the hash URL of its route.
        const hasPage = view[0] && view[0].__hasPage;
        if (typeof hasPage === "boolean" && myGen === routeGen && typeof window !== "undefined" && typeof window.__gsOnItemPage === "function") window.__gsOnItemPage(hashAtEntry.replace(/^#/, ""), hasPage);
      } else if (r.type === "home") {
        setView(await homeView(ctx));
        if (r.anchor) scrollToAnchor(r.anchor, 10);
      } else if (r.type === "analytics") {
        setView(await analyticsView(ctx));
      } else if (r.type === "board") {
        setView(await boardView(ctx));
      } else if (r.type === "search") {
        setView(searchView(ctx, r.q));
      } else if (r.type === "lists") {
        setView(await listsView(ctx));
      } else if (r.type === "list") {
        setView(await listDetailView(ctx, r.id));
      } else if (r.type === "config") {
        setView(await configView(ctx));
      } else if (r.type === "commits") {
        setView(await commitsView(ctx, r.page));
        if (r.anchor) scrollToId(r.anchor);
      } else if (r.type === "branches") {
        setView(await branchesView(ctx));
      } else if (r.type === "branch") {
        setView(await branchLogView(ctx, r.name));
      } else if (r.type === "compare") {
        setView(await compareView(ctx, r.base, r.head));
      } else if (r.type === "graph") {
        setView(await graphView(ctx));
      } else if (r.type === "tags") {
        setView(await tagsView(ctx));
      } else if (r.type === "tag") {
        setView(await tagDetail(ctx, r.name));
      } else if (r.type === "code") {
        setView(await codeView(ctx));
      } else if (r.type === "file") {
        setView(await treeOrBlob(ctx, r.path, r.branch, r.line, r.lineEnd));
        if (r.anchor) scrollToAnchor(r.anchor, 10);
      } else {
        setView([el("div", { class: "empty" }, ["Not found."])]);
      }
    } catch (err) {
      if (err && err.forbidden) {
        // A 401/403 anywhere in the boot probes (HEAD, ref-mode, manifest) or a
        // walk means the bucket's public read is denied — surface it as one clear
        // page rather than an empty/"not found" view (a missing object is 404 and
        // stays quiet).
        setView([el("div", { class: "err" }, [
          "This bucket returned 403 Forbidden, so its public access is disabled. " +
          "Enable anonymous reads on the bucket or its website endpoint.",
        ])]);
        return;
      }
      setView([el("div", { class: "err" }, ["Error: " + err.message])]);
    } finally {
      // Any exit from the render block (a real view, a handled error, an early
      // return, or a thrown+caught error) means the route resolved: clear the
      // watchdog so it can never fire over a page that already painted, and let
      // a page-entry boot reveal the app it has been holding behind the static page.
      routeSettled();
      // The first route of a page's own entry keeps the served <title>.
      if (myGen === routeGen && !(entry && entry.ownPage)) titleRoute(r, subject);
      signalFirstView(ctx);
    }
    // Record this hash as the "came from" for the NEXT navigation's back link.
    // Detail routes are excluded so back never bounces detail→detail.
    // Content is rendered (cache warmed); reflect the code-context sidebar tree.
    await updateCodeSidebar(ctx, r);
    // Honor a deferred magnifier focus once the Code tree (and its search) exist.
    if (pendingTreeFocus && r.type === "code") { pendingTreeFocus = false; focusTreeSearch(); }
  }

  // activateNavSearch reveals/focuses the file-tree search from the Code nav
  // magnifier. In a code/dir context the tree (and its input) is already mounted,
  // so focus it directly; elsewhere navigate to Code first and focus on render.
  function activateNavSearch(ev) {
    if (ev) { if (ev.preventDefault) ev.preventDefault(); if (ev.stopPropagation) ev.stopPropagation(); }
    const r = parseRoute(location.hash);
    if (r.type === "code" || r.type === "file") { focusTreeSearch(); return; }
    pendingTreeFocus = true;
    location.hash = "#/code";
  }

  // wireNavSearch fills the Code nav item's magnifier (trusted SVG) and wires its
  // click/keyboard to activateNavSearch. It focuses the existing tree search
  // input rather than adding a second search box.
  function wireNavSearch() {
    const btn = typeof document !== "undefined" && document.getElementById ? document.getElementById("nav-code-search") : null;
    if (!btn) return;
    const icon = searchIconEl && searchIconEl();
    if (icon) btn.replaceChildren(icon); else btn.textContent = "⌕";
    btn.addEventListener("click", activateNavSearch);
    btn.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") activateNavSearch(ev); });
  }

  // wireCodeToggle makes a click on Code, on the code route it already shows, hide or show the sidebar tree instead of a navigation.
  function wireCodeToggle(ctx) {
    const link = typeof document !== "undefined" && document.getElementById ? document.getElementById("nav-code") : null;
    if (!link || !link.addEventListener) return;
    link.addEventListener("click", (ev) => {
      if (parseRoute(location.hash).type !== "code") return;
      ev.preventDefault();
      toggleCodeTree(ctx);
    });
  }

  // isTypingTarget reports whether an event target is a text-entry control, so
  // the `/` shortcut does not steal a slash the user is typing into a field.
  function isTypingTarget(t) {
    if (!t || !t.tagName) return false;
    const tag = String(t.tagName).toLowerCase();
    return tag === "input" || tag === "textarea" || tag === "select" || t.isContentEditable === true;
  }

  // onGlobalKey handles the `/` shortcut: focus the item search from anywhere
  // (navigating to #/search first when elsewhere), unless the user is typing in a
  // field. The TUI also opens Search on `/`.
  function onGlobalKey(ev) {
    if (ev.key !== "/" || ev.metaKey || ev.ctrlKey || ev.altKey) return;
    if (isTypingTarget(ev.target)) return;
    if (ev.preventDefault) ev.preventDefault();
    if (parseRoute(location.hash).type === "search") { if (focusSearchInput) focusSearchInput(); return; }
    location.hash = "#/search";
  }

  // HEX_RE mirrors the writer's strict accent validation (site_customization.go):
  // an accent must be #rgb/#rrggbb. A favicon is checked by siteFaviconHref
  // (gs-core.js); an invalid value is ignored so a bad config never breaks the page.
  const HEX_RE = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/;

  // siteName is the site title the header shows and each route title ends with.
  let siteName = "";

  // customTitle is the site title of the site customization, "" when it has none.
  let customTitle = "";

  // titled is the route and subject the tab title names on a page entry, so a later site name titles it again.
  let titled = null;

  // pageEntry returns the entry gs-upgrade.js describes on a generated page, null in the plain shell.
  function pageEntry() { return (typeof window !== "undefined" && window.__gsPageEntry) || null; }

  // setDocTitle applies the site name to the header, textContent only; the plain shell titles the tab with it, a page entry by its route.
  function setDocTitle(name) {
    if (typeof document === "undefined" || !name) return;
    siteName = name;
    if (!pageEntry()) document.title = name;
    else if (titled) document.title = routeTitle(titled.r, name, titled.subject);
    const title = document.getElementById("repo-title");
    if (title) title.textContent = name;
    const mobileTitle = document.getElementById("mobile-title");
    if (mobileTitle) mobileTitle.textContent = name;
  }

  // titleRoute titles the tab of a page entry after a route, in the form its generated page has.
  function titleRoute(r, subject) {
    if (typeof document === "undefined" || !pageEntry()) return;
    titled = { r, subject };
    if (siteName) document.title = routeTitle(r, siteName, subject);
  }

  // applyAccent overrides the --link accent token. The theme toggle sets a
  // body.{light,dark}-mode class whose --link wins over an inline :root style, so
  // a validated hex is injected via a scoped <style> (literals only, never
  // interpolated user text) that overrides :root, both theme classes, and the
  // dark media query. accentDark, when valid, tints the dark theme separately.
  function applyAccent(accent, accentDark) {
    if (typeof document === "undefined") return;
    const light = HEX_RE.test(accent || "") ? accent : "";
    const dark = HEX_RE.test(accentDark || "") ? accentDark : (light || "");
    if (!light && !dark) return;
    let style = document.getElementById("gs-site-accent");
    if (!style) { style = document.createElement("style"); style.setAttribute("id", "gs-site-accent"); document.head.appendChild(style); }
    const rules = [];
    if (light) { rules.push(":root{--link:" + light + "}"); rules.push("body.light-mode{--link:" + light + "}"); }
    if (dark) { rules.push("body.dark-mode{--link:" + dark + "}"); rules.push("@media (prefers-color-scheme: dark){:root{--link:" + dark + "}}"); }
    style.textContent = rules.join("\n");
  }

  // applyFavicon points the <link rel=icon> at the resolved favicon href and
  // shows the same icon beside the sidebar title; an unset or invalid favicon
  // leaves the link untouched and drops any repo-icon already shown.
  function applyFavicon(base, favicon) {
    if (typeof document === "undefined") return;
    // The app's header is the one holding #repo-title; a hidden generated page still has its own .nav-header before it.
    const title = document.getElementById("repo-title");
    const header = title && title.parentNode;
    const href = siteFaviconHref(base, favicon);
    if (!href) {
      const stale = header && header.querySelector(".repo-icon");
      if (stale) stale.remove();
      return;
    }
    let link = document.querySelector("link[rel=icon]");
    if (!link) { link = document.createElement("link"); link.setAttribute("rel", "icon"); document.head.appendChild(link); }
    link.setAttribute("href", href);
    if (header) {
      let icon = header.querySelector(".repo-icon");
      if (!icon) { icon = document.createElement("img"); icon.className = "repo-icon"; icon.alt = ""; header.insertBefore(icon, header.firstChild); }
      icon.src = href;
    }
  }

  // applySiteCustomization applies the validated overrides of site-config.json and loads the files that it names; a failure leaves the default.
  async function applySiteCustomization(ctx, fallbackName) {
    let cfg = null;
    try { cfg = await loadSiteCustomization(ctx); } catch { cfg = null; }
    customTitle = cfg && typeof cfg.title === "string" ? cfg.title.trim() : "";
    if (customTitle) setDocTitle(customTitle);
    else setDocTitle(fallbackName);
    if (cfg) { applyAccent(cfg.accent, cfg.accentDark); applyFavicon(ctx.base, cfg.favicon); }
    if (cfg && typeof cfg.verified === "string" && cfg.verified) {
      // The routes do not wait for the marks: a file that arrives after a route started renders the last route one more time.
      loadMarkChecks(ctx).then((checks) => { setSiteChecks(checks); if (checks.size && lastRoute) route(ctx, lastRoute.hash, lastRoute.entry, true); }).catch(() => {});
    }
    if (cfg && typeof cfg.avatarManifest === "string" && cfg.avatarManifest) {
      try { setAvatarKeys(await loadAvatarManifest(ctx), ctx.base); } catch { /* the initials stay */ }
    }
  }

  // NOTIFY_POLL_MS is the period of the refs read while browser notifications are on.
  const NOTIFY_POLL_MS = 60000;

  // NOTIFY_WORKER_KEY is the key of the site worker under the base; the key is the same for each shell, so a site has one registration.
  const NOTIFY_WORKER_KEY = ".gitsocial/site/gs-sw.js";

  // NOTIFY_WORKER_WAIT_MS is how long a new worker can take to activate before the tab shows through the page.
  const NOTIFY_WORKER_WAIT_MS = 5000;

  // activeRegistration resolves a registration when its worker is active, or null when the worker fails or is slower than the wait.
  function activeRegistration(reg) {
    if (reg.active) return reg;
    const worker = reg.installing || reg.waiting;
    if (!worker) return null;
    return new Promise((resolve) => {
      setTimeout(() => resolve(reg.active ? reg : null), NOTIFY_WORKER_WAIT_MS);
      worker.addEventListener("statechange", () => { if (worker.state === "activated") resolve(reg); else if (worker.state === "redundant") resolve(null); });
    });
  }

  // siteWorkers returns the service worker container of the browser, or null.
  function siteWorkers() {
    const sw = typeof navigator !== "undefined" ? navigator.serviceWorker : null;
    return sw && typeof sw.register === "function" ? sw : null;
  }

  // notifyWorker registers the site worker and resolves its active registration, or null when the browser has none or the register fails.
  function notifyWorker(base) {
    const sw = siteWorkers();
    if (!sw) return Promise.resolve(null);
    return Promise.resolve().then(() => sw.register(base + NOTIFY_WORKER_KEY, { updateViaCache: "none" })).then(activeRegistration).catch(() => null);
  }

  // listenWorkerRoutes opens in the tab each route that the site worker sends, so a click finds every tab of the site, also one that did not show the notification.
  function listenWorkerRoutes() {
    const sw = siteWorkers();
    if (!sw) return;
    sw.addEventListener("message", (e) => {
      const route = e.data && e.data.route;
      if (typeof route === "string" && route.startsWith("#")) location.hash = route;
    });
  }

  // startNotifier runs the browser notifications of the tab on one context; a change during a run asks for one more run after it, and load replaces the item lanes in a test.
  function startNotifier(ctx, load) {
    const nctx = newContext(ctx.base);
    const loadItems = load || (() => loadNotifyItems(nctx));
    let busy = false, pending = false, worker = null;
    const on = () => notifyState() === "granted";
    // A null registration is not kept, so a slow first install or a failed register tries again on the next run.
    const registration = () => worker || (worker = notifyWorker(ctx.base).then((reg) => { if (!reg) worker = null; return reg; }));
    listenWorkerRoutes();
    const show = async (fresh, all) => {
      const email = readNotifyEmail();
      if (email) await hydrateItems(nctx, fresh);
      const icon = typeof document !== "undefined" && document.querySelector ? document.querySelector("link[rel=icon]") : null;
      const href = icon ? icon.getAttribute("href") : "";
      let iconHref = "";
      try { iconHref = href ? new URL(href, location.href).href : ""; } catch (e) { /* no icon */ }
      await showNotifications(notifyMessages(pickNotifyItems(fresh, all, email), customTitle || repoTitle(ctx.base)), iconHref, await registration(), String(location.href).split("#")[0]);
    };
    const run = async () => {
      if (!on()) return;
      if (busy) { pending = true; return; }
      busy = true;
      registration();
      try {
        do {
          pending = false;
          try { await notifyRun(notifyStorage(), ctx.base, loadItems, show); } catch (e) { /* the mark stays, and the next change tries again */ }
        } while (pending && on());
      } finally { busy = false; }
    };
    return { on, run };
  }

  // startFreshnessWatch re-reads refs.json on focus, on visibility and, with notifications on, each minute; a change raises the reload pill and runs the notifier.
  function startFreshnessWatch(ctx, notifier) {
    let baseline = null, last = null, lastCheck = 0, pill = null, timer = null;
    const showPill = () => {
      if (pill) return;
      pill = el("button", { class: "update-pill", type: "button" }, ["New updates · Refresh"]);
      pill.addEventListener("click", () => location.reload());
      document.body.append(pill);
    };
    const check = async () => {
      if (pill && !notifier.on()) return;
      if (baseline === null && typeof ctx.manifestText === "string") { baseline = last = ctx.manifestText; notifier.run(); return; }
      const now = Date.now();
      if (now - lastCheck < 30000) return;
      lastCheck = now;
      let cur = null;
      try { cur = await NS.fetchText(ctx.base, ".gitsocial/refs.json"); } catch { return; }
      if (cur === null) return;
      if (baseline === null) { baseline = last = cur; notifier.run(); return; }
      if (cur !== baseline) showPill();
      if (cur !== last) { last = cur; notifier.run(); }
    };
    // poll starts the timer once notifications are on; a background tab reads too.
    const poll = () => {
      if (timer || !notifier.on()) return;
      timer = setInterval(() => { if (notifier.on()) check(); }, NOTIFY_POLL_MS);
    };
    setTimeout(check, 3000);
    window.addEventListener("focus", check);
    document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") check(); });
    poll();
    return poll;
  }

  // wireNotifyBell opens and closes the notification panel under the sidebar header; onGranted runs after the panel gets permission.
  function wireNotifyBell(onGranted) {
    const bell = typeof document !== "undefined" && document.getElementById ? document.getElementById("notify-bell") : null;
    if (!bell || !bell.addEventListener) return;
    let panel = null;
    bell.addEventListener("click", () => {
      if (panel) { panel.remove(); panel = null; } else {
        panel = notifyPanel(onGranted);
        const header = bell.parentNode;
        if (header && header.parentNode) header.parentNode.insertBefore(panel, header.nextSibling);
        else document.body.append(panel);
      }
      bell.setAttribute("aria-expanded", panel ? "true" : "false");
    });
  }

  // publishFilePages hands the page entry the file pages of the default branch, path to key, and asks it to reflect the URL again.
  async function publishFilePages(ctx) {
    const pages = await loadFilePages(ctx);
    if (!pages) return;
    window.__gsFilePages = pages;
    if (typeof window.__gsOnFilePages === "function") window.__gsOnFilePages();
  }

  async function init() {
    // The page upgrade cleans the URL after this script loads, so the first route takes the hash it seeded now.
    const entryHash = location.hash;
    const ctx = newContext(deriveBase(location));
    // Grammar files are fetched relative to the bucket base, so tell the render
    // layer where the site is served from before any code block is highlighted.
    setGrammarBase(ctx.base + (window.GS_SHELL || ""));
    const name = repoTitle(ctx.base);
    // The header names the browsed project by its served directory; a pushed site customization overrides it.
    setDocTitle(name);
    const applying = applySiteCustomization(ctx, name);
    // The store opens beside the customization read, so the first route's object reads find it open.
    objectStore(ctx);
    // Not awaited: the counts fill in beside the nav and never hold the first route.
    updateNavCounts(ctx);
    applyNavFeatures(ctx);
    applyIssuesView();
    publishFilePages(ctx).catch(() => {});
    wireNavSearch();
    wireCodeToggle(ctx);
    const notifier = startNotifier(ctx);
    const poll = startFreshnessWatch(ctx, notifier);
    // A grant shows the items after the seen mark; a browser with no mark only sets it.
    wireNotifyBell(() => { notifier.run(); poll(); });
    const run = () => route(ctx);
    wirePlace();
    watchTraversal();
    if (typeof document !== "undefined" && document.addEventListener) document.addEventListener("click", noteClick, true);
    window.addEventListener("hashchange", run);
    if (typeof document !== "undefined" && document.addEventListener) document.addEventListener("keydown", onGlobalKey);
    // The first route waits for the customization; a route that started meanwhile already painted the hash.
    Promise.race([applying, new Promise((resolve) => setTimeout(resolve, CUSTOMIZATION_WAIT_MS))]).then(() => { if (routeGen === 0) route(ctx, entryHash, pageEntry()); });
  }

  Object.assign(NS, { route, init, restoresPlace, applySiteCustomization, applyAccent, applyFavicon, startNotifier, startFreshnessWatch, wireNotifyBell, notifyWorker });
  if (typeof module !== "undefined" && module.exports) module.exports = NS;
})();
if (typeof document !== "undefined") (typeof globalThis !== "undefined" ? globalThis : this).GS.init();
