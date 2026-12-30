// gs-core.js - DOM-free core: object reads, gitmsg parsing, history walks, diff, markdown, routing, on the shared GS namespace

if (typeof module !== "undefined" && module.exports) require("./gs-resolve.js");
(function () {
  const root = (typeof globalThis !== "undefined") ? globalThis : (typeof window !== "undefined" ? window : this);
  const NS = root.GS || (root.GS = {});
  const GSR = root.GSR;

  // Well-known extension data branches.
  const EXT_BRANCHES = {
    social: "refs/heads/gitmsg/social",
    pm: "refs/heads/gitmsg/pm",
    review: "refs/heads/gitmsg/review",
    release: "refs/heads/gitmsg/release",
    memo: "refs/heads/gitmsg/memo",
  };
  const WALK_CAP = 200;
  // DETAIL_WALK_CAP bounds the deep single-target walks: item permalinks, thread sources, a PR's merge-base search.
  const DETAIL_WALK_CAP = 2000;
  const CONCURRENCY = 6;
  // HYDRATE_CONCURRENCY bounds the body-hydration fan-out; higher than CONCURRENCY, since hydration is a flat list of small reads.
  const HYDRATE_CONCURRENCY = 16;

  // deriveBase returns the directory the repo is served from: a ?base=/?repo= override of the origin of the page, else ownBase; resolveBase in gs-upgrade.js has the same rule.
  function deriveBase(loc) {
    const params = new URLSearchParams(loc.search || "");
    const override = params.get("base") || params.get("repo");
    const base = override && !override.endsWith("/") ? override + "/" : override;
    if (onPageOrigin(base, loc)) return base;
    return ownBase(loc);
  }

  // onPageOrigin reports whether a value resolves, against the address of the page, to the origin of the page.
  function onPageOrigin(value, loc) {
    try { return typeof value === "string" && !!value && new URL(value, (loc.origin || "") + (loc.pathname || "/")).origin === loc.origin; } catch { return false; }
  }

  // ownBase returns the base with no override: window.__gsBase when it has the origin of the page, else the page's own directory.
  function ownBase(loc) {
    if (onPageOrigin(root.__gsBase, loc)) return root.__gsBase;
    const path = loc.pathname || "/";
    const dir = path.slice(0, path.lastIndexOf("/") + 1);
    return (loc.origin || "") + dir;
  }

  // repoTitle names a site with no configured title: the base URL's last path segment, else its host. Mirrors sitePageDefaultTitle in site_pages.go.
  function repoTitle(base) {
    try {
      const u = new URL(base);
      const segs = u.pathname.split("/").filter(Boolean);
      return segs.length ? segs[segs.length - 1] : (u.hostname || "repository");
    } catch { return "repository"; }
  }

  // FETCH_TRIES bounds attempts per request; FETCH_HEADERS_MS bounds one attempt's wait for response headers, not its body.
  const FETCH_TRIES = 4;
  const FETCH_HEADERS_MS = 20000;

  // abortError is the error of a transfer its route aborted; the flag tells it from a header timeout, which also aborts.
  function abortError() {
    const err = new Error("aborted");
    err.name = "AbortError";
    err.aborted = true;
    return err;
  }

  // fetchHTTP retries 429, 5xx and header timeouts with jittered backoff; transport errors fail at once, and an abort of the caller's signal fails at once without a retry.
  async function fetchHTTP(url, opts) {
    const outer = opts && opts.signal;
    for (let attempt = 1; ; attempt++) {
      if (outer && outer.aborted) throw abortError();
      const ac = typeof AbortController !== "undefined" ? new AbortController() : null;
      const timer = ac ? setTimeout(() => ac.abort(), FETCH_HEADERS_MS) : null;
      const onAbort = ac && outer ? () => ac.abort() : null;
      if (onAbort) outer.addEventListener("abort", onAbort);
      let res = null, err = null;
      try {
        res = await fetch(url, ac ? Object.assign({}, opts, { signal: ac.signal }) : opts);
      } catch (e) { err = e; } finally {
        if (timer) clearTimeout(timer);
        if (onAbort) outer.removeEventListener("abort", onAbort);
      }
      if (outer && outer.aborted) throw abortError();
      if (res && res.status !== 429 && res.status < 500) return res;
      if (err && !(err.name === "AbortError")) throw err;
      if (attempt >= FETCH_TRIES) {
        if (err) throw err;
        return res;
      }
      await sleep(250 * Math.pow(2, attempt) * (1 + Math.random()), outer);
    }
  }

  // sleep waits ms, or rejects with the abort error when the signal fires first.
  function sleep(ms, signal) {
    return new Promise((resolve, reject) => {
      const onAbort = signal ? () => { clearTimeout(timer); reject(abortError()); } : null;
      const timer = setTimeout(() => { if (onAbort) signal.removeEventListener("abort", onAbort); resolve(); }, ms);
      if (onAbort) signal.addEventListener("abort", onAbort);
    });
  }

  // fetchBytes GETs a bucket key relative to base: null on 404, a forbidden-tagged throw on 401 and 403; an optional signal aborts the transfer.
  async function fetchBytes(base, key, signal) {
    try {
      // The default cache mode honors the server's Cache-Control: immutable objects come from disk, mutable keys revalidate.
      const res = await fetchHTTP(base + key, signal ? { signal } : undefined);
      if (res.status === 404) return null;
      if (res.status === 401 || res.status === 403) {
        const err = new Error("GET " + key + ": " + res.status + " forbidden");
        err.forbidden = true;
        throw err;
      }
      if (!res.ok) throw new Error("GET " + key + ": " + res.status);
      return new Uint8Array(await res.arrayBuffer());
    } catch (e) {
      // An abort that lands during the body read carries the flag too, so a route that shares the read starts it again.
      throw signal && signal.aborted ? abortError() : e;
    }
  }

  // keyExists answers whether a key is there without paying for its body; only a 404 counts as absent.
  async function keyExists(base, key) {
    const res = await fetchHTTP(base + key, { method: "HEAD" });
    return res.status !== 404;
  }

  // fetchText GETs a key and returns trimmed text; null on 404.
  async function fetchText(base, key) {
    const bytes = await fetchBytes(base, key);
    if (bytes === null) return null;
    return new TextDecoder().decode(bytes).trim();
  }

  // inflate zlib-decompresses git loose-object bytes.
  async function inflate(bytes) {
    const ds = new DecompressionStream("deflate");
    const writer = ds.writable.getWriter();
    writer.write(bytes);
    writer.close();
    return new Uint8Array(await new Response(ds.readable).arrayBuffer());
  }

  // parseLooseObject splits a decompressed object into its type header and its raw body bytes.
  function parseLooseObject(raw) {
    let nul = -1;
    for (let i = 0; i < raw.length; i++) {
      if (raw[i] === 0) { nul = i; break; }
    }
    if (nul < 0) throw new Error("loose object: missing header");
    const head = new TextDecoder().decode(raw.subarray(0, nul));
    const space = head.indexOf(" ");
    return { type: head.slice(0, space), body: raw.subarray(nul + 1) };
  }

  // objectKey maps a 40-hex sha to its bucket key.
  function objectKey(sha) {
    return "objects/" + sha.slice(0, 2) + "/" + sha.slice(2);
  }

  // getObject returns one git object: the session cache, then the persistent store, then the bucket; an object from the bucket goes into both.
  async function getObject(ctx, sha) {
    const signal = ctx.signal;
    for (;;) {
      const pending = ctx.objects.has(sha) ? ctx.objects.get(sha) : startObjectRead(ctx, sha);
      try { return await pending; } catch (e) {
        // A read that the route before this one started and aborted is started again for a caller whose route is live.
        if (!e || !e.aborted || (signal && signal.aborted)) throw e;
        if (ctx.objects.get(sha) === pending) ctx.objects.delete(sha);
      }
    }
  }

  // startObjectRead begins one shared read of a sha and caches its promise, so concurrent readers of one sha share a single fetch.
  function startObjectRead(ctx, sha) {
    const pending = (async () => {
      objectStore(ctx);
      // A read that arrives before the store is open goes to the bucket; the store serves from the next read.
      const stored = ctx.store && !ctx.store.off ? await readStoredObject(ctx, ctx.store, sha).catch(() => null) : null;
      if (stored) return stored;
      const obj = await readBucketObject(ctx, sha);
      if (obj && ctx.store && !ctx.store.off) storeObject(ctx, ctx.store, sha, obj);
      return obj;
    })();
    ctx.objects.set(sha, pending);
    // A rejection is not cached, so a transient failure recovers on the next call.
    pending.catch(() => { if (ctx.objects.get(sha) === pending) ctx.objects.delete(sha); });
    return pending;
  }

  // readBucketObject fetches and inflates one object from the bucket; the pack listing orders the loose and packed lookups, and each falls back to the other.
  async function readBucketObject(ctx, sha) {
    if (await bucketIsPacked(ctx)) {
      const mapped = await getMappedObject(ctx, sha);
      if (mapped !== null) return mapped;
      // An object the pack map misses is most likely loose from a small push, so its one loose read comes before the probe of every pack index.
      const loose = await getLooseObject(ctx, sha);
      return loose !== null ? loose : probePacks(ctx, sha);
    }
    const loose = await getLooseObject(ctx, sha);
    return loose !== null ? loose : getPackedObject(ctx, sha);
  }

  // STORE_BYTE_BUDGET and STORE_COUNT_BUDGET bound the persistent object store of one bucket; STORE_OBJECT_MAX is the largest object it keeps.
  const STORE_BYTE_BUDGET = 64 * 1048576;
  const STORE_COUNT_BUDGET = 20000;
  const STORE_OBJECT_MAX = 1048576;
  // STORE_META_KEY is the store's one metadata entry, the entry count and the running byte total; no object key has this shape.
  const STORE_META_KEY = "objects/gs-store-meta";
  // STORE_DELETE_BATCH is how many entries one trim step deletes at once.
  const STORE_DELETE_BATCH = 100;

  // storeName names the Cache API cache of one bucket base.
  function storeName(base) { return "gs-objects:" + base; }

  // storeURL resolves a key under the base to the absolute URL the store keys it by, so a relative base override keys the same entries.
  function storeURL(base, key) {
    const raw = base + key;
    try { return new URL(raw, typeof location !== "undefined" && typeof location.href === "string" ? location.href : undefined).href; } catch (_) { return raw; }
  }

  // objectStore starts the open of the bucket's persistent store once per context and returns its promise; ctx.store holds the open store, null when there is none.
  function objectStore(ctx) {
    if (ctx.storeOpen === undefined) {
      ctx.store = null;
      ctx.storeOpen = openObjectStore(ctx).catch(() => null).then((store) => { ctx.store = store; return store; });
    }
    return ctx.storeOpen;
  }

  // openObjectStore opens the cache and reads its entry count and byte total from the meta entry; a full store is trimmed before it takes a write.
  async function openObjectStore(ctx) {
    if (typeof caches === "undefined" || typeof Response === "undefined") return null;
    const cfg = await loadSiteCustomization(ctx).catch(() => null);
    if (cfg && (cfg.objectStore === false || cfg.objectStore === "false")) return null;
    const cache = await caches.open(storeName(ctx.base));
    const metaURL = storeURL(ctx.base, STORE_META_KEY);
    const meta = await cache.match(metaURL);
    let count = -1, bytes = 0;
    if (meta) { try { const doc = await meta.json(); count = Number(doc.count); bytes = Number(doc.bytes) || 0; } catch (_) { count = -1; } }
    // A store without a meta entry counts its keys once.
    if (!Number.isInteger(count) || count < 0) count = (await cache.keys()).filter((req) => req.url !== metaURL).length;
    const store = { cache, metaURL, count, bytes, off: false, metaBusy: false, metaDirty: false, ready: Promise.resolve() };
    // The budgets hold at every moment: a session stops writing at the budget, and the next boot trims the store to three quarters.
    if (store.count >= STORE_COUNT_BUDGET || store.bytes >= STORE_BYTE_BUDGET) store.ready = trimObjectStore(store).catch((e) => storeFailed(store, e));
    return store;
  }

  // trimObjectStore removes the oldest entries, in insertion order, until the store is at three quarters of both budgets; a write during the trim waits behind it.
  async function trimObjectStore(store) {
    const keys = (await store.cache.keys()).filter((req) => req.url !== store.metaURL);
    store.count = keys.length;
    let n = Math.max(0, store.count - Math.floor(STORE_COUNT_BUDGET * 3 / 4));
    // The count trim reads no sizes and scales the total by what it removes; the byte trim reads the size of each entry it removes.
    if (n) store.bytes = Math.round(store.bytes * (store.count - n) / store.count);
    while (n < keys.length && store.bytes > STORE_BYTE_BUDGET * 3 / 4) {
      store.bytes = Math.max(0, store.bytes - storedSize(await store.cache.match(keys[n++])));
    }
    for (let i = 0; i < n; i += STORE_DELETE_BATCH) await Promise.all(keys.slice(i, Math.min(n, i + STORE_DELETE_BATCH)).map((req) => store.cache.delete(req)));
    store.count -= n;
    await syncStoreMeta(store);
  }

  // storedSize reads the byte length a stored entry declares, 0 when it declares none.
  function storedSize(res) {
    return res ? Number(res.headers.get("X-GS-Size")) || 0 : 0;
  }

  // readStoredObject returns the stored object of a sha, or null; a corrupt entry is deleted, so the bucket path runs.
  async function readStoredObject(ctx, store, sha) {
    const url = storeURL(ctx.base, objectKey(sha));
    const res = await store.cache.match(url);
    if (!res) return null;
    const type = res.headers.get("X-GS-Type");
    const body = new Uint8Array(await res.arrayBuffer());
    if (type && body.length === storedSize(res)) return { type, body };
    store.count--;
    store.bytes = Math.max(0, store.bytes - storedSize(res));
    store.cache.delete(url).catch(() => {});
    return null;
  }

  // storeObject writes a bucket-resolved object into the store without awaiting it; an object over the cap or past a budget is not written.
  function storeObject(ctx, store, sha, obj) {
    const size = obj.body.length;
    if (size > STORE_OBJECT_MAX) return;
    const headers = { "X-GS-Type": obj.type, "X-GS-Size": String(size) };
    store.ready.then(() => {
      // The budget check runs after a trim the write waited behind.
      if (store.off || store.count + 1 > STORE_COUNT_BUDGET || store.bytes + size > STORE_BYTE_BUDGET) return undefined;
      store.count++;
      store.bytes += size;
      return store.cache.put(storeURL(ctx.base, objectKey(sha)), new Response(obj.body, { headers })).then(() => syncStoreMeta(store));
    }).catch((e) => storeFailed(store, e));
  }

  // syncStoreMeta writes the entry count and the running byte total after a put; the writes are chained, so the last one carries the final figures.
  async function syncStoreMeta(store) {
    if (store.metaBusy) { store.metaDirty = true; return; }
    store.metaBusy = true;
    try {
      do {
        store.metaDirty = false;
        await store.cache.put(store.metaURL, new Response(JSON.stringify({ count: store.count, bytes: store.bytes }), { headers: { "Content-Type": "application/json" } }));
      } while (store.metaDirty);
    } finally { store.metaBusy = false; }
  }

  // storeFailed turns the store off for the session after a failed write, a quota error in practice, and logs it once.
  function storeFailed(store, err) {
    if (store.off) return;
    store.off = true;
    try { console.warn("gitsocial: object store off for this session: " + ((err && err.message) || err)); } catch (_) { /* no console */ }
  }

  // getContentObject fetches a sha known to be a tree or a blob.
  function getContentObject(ctx, sha) {
    return getObject(ctx, sha);
  }

  // getStateObject fetches a sha a state ref points at (config, lists, forks).
  function getStateObject(ctx, sha) {
    return getObject(ctx, sha);
  }

  // getLooseObject fetches and inflates one loose object, or null when the bucket carries no loose key for it.
  async function getLooseObject(ctx, sha) {
    const compressed = await fetchBytes(ctx.base, objectKey(sha), ctx.signal);
    return compressed === null ? null : parseLooseObject(await inflate(compressed));
  }

  // ---- Packfile reader (see documentation/STATIC-SITE.md) ----

  // fetchRange GETs a byte range of a bucket key and returns the bytes with the object's total size; end is exclusive, null runs to the end, and an optional signal aborts the transfer.
  async function fetchRange(base, key, start, end, signal) {
    const spec = "bytes=" + start + "-" + (end === null ? "" : end - 1);
    try {
      const res = await fetchHTTP(base + key, { headers: { Range: spec }, signal });
      if (res.status === 404) return null;
      if (!res.ok) throw new Error("GET " + key + " " + spec + ": " + res.status);
      const body = new Uint8Array(await res.arrayBuffer());
      const range = res.headers.get("Content-Range") || "";
      const total = Number(range.slice(range.indexOf("/") + 1)) || 0;
      if (res.status === 206) return { bytes: body, total };
      return { bytes: body.subarray(start, end === null ? body.length : end), total: body.length };
    } catch (e) {
      throw signal && signal.aborted ? abortError() : e;
    }
  }

  // packKey returns a pack file's key: under the prefix its name is registered with, else the bucket's objects/pack.
  function packKey(ctx, name, ext) {
    return (ctx.packs.bases.get(name) || "objects/pack/") + name + ext;
  }

  // FORK_PACK_DIR is the key prefix of the fork area's packs.
  const FORK_PACK_DIR = ".gitsocial/forks/pack/";

  // registerForkPack adds a fork pack to the context's probe list under the fork area, first in the hit order.
  async function registerForkPack(ctx, name) {
    const names = await packNames(ctx);
    if (!names.includes(name)) names.push(name);
    ctx.packs.bases.set(name, FORK_PACK_DIR);
    notePackHit(ctx, name);
  }

  // packNames lists the bucket's packs from objects/info/packs, cached per context.
  async function packNames(ctx) {
    if (ctx.packs.names) return ctx.packs.names;
    const text = await fetchText(ctx.base, "objects/info/packs");
    const names = [];
    for (const line of (text || "").split("\n")) {
      const m = /^P (pack-[0-9a-f]+)\.pack$/.exec(line.trim());
      if (m) names.push(m[1]);
    }
    ctx.packs.names = names;
    return names;
  }

  // bucketIsPacked resolves once per context from the pack listing, held as a promise so concurrent readers share it.
  function bucketIsPacked(ctx) {
    if (!ctx.packs.packed) {
      const pending = packNames(ctx).then((names) => names.length > 0);
      pending.catch(() => { if (ctx.packs.packed === pending) ctx.packs.packed = null; });
      ctx.packs.packed = pending;
    }
    return ctx.packs.packed;
  }

  // packMapShard loads the pack map shard covering a sha, cached per context; null when absent or written by another schema version.
  async function packMapShard(ctx, sha) {
    const name = sha.slice(0, 2);
    if (ctx.packs.maps.has(name)) return ctx.packs.maps.get(name);
    const promise = (async () => {
      const bytes = await fetchBytes(ctx.base, ".gitsocial/packmap/" + name + ".json", ctx.signal);
      if (bytes === null) return null;
      try {
        const doc = JSON.parse(new TextDecoder().decode(bytes));
        return doc && doc.version === 1 && doc.offsets ? doc : null;
      } catch (_) { return null; }
    })();
    ctx.packs.maps.set(name, promise);
    promise.catch(() => { if (ctx.packs.maps.get(name) === promise) ctx.packs.maps.delete(name); });
    return promise;
  }

  // IDX_HEAD_BYTES is the leading slice a pack index is opened with, sized so a small index arrives whole in that one request.
  const IDX_HEAD_BYTES = 4096;
  // IDX_WHOLE_BYTES is the largest index read whole after its head, since a few slice reads of it cost more requests than its bytes.
  const IDX_WHOLE_BYTES = 65536;
  // IDX_SHA_START is where a v2 index's sorted sha table begins.
  const IDX_SHA_START = 8 + 256 * 4;

  // parsePackIdxHead reads a v2 index's fanout, which bounds a sha to one slice of the sorted sha table.
  function parsePackIdxHead(bytes, total) {
    if (bytes.length < IDX_SHA_START) throw new Error("pack index: truncated head");
    const dv = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    if (dv.getUint32(0) !== 0xff744f63 || dv.getUint32(4) !== 2) throw new Error("pack index: not a v2 index");
    const fanout = new Uint32Array(256);
    for (let i = 0; i < 256; i++) fanout[i] = dv.getUint32(8 + i * 4);
    const count = fanout[255];
    return { count, fanout, total, ofsStart: IDX_SHA_START + count * 24, shas: null, offsets: null, sorted: null, slices: new Map(), ofsSlices: new Map() };
  }

  // setPackIdxOffsets decodes the offset table and its large-offset overflow, keeping the offsets sorted ascending.
  function setPackIdxOffsets(idx, tail) {
    const dv = new DataView(tail.buffer, tail.byteOffset, tail.byteLength);
    const bigStart = idx.count * 4;
    const offsets = new Array(idx.count);
    for (let i = 0; i < idx.count; i++) {
      const raw = dv.getUint32(i * 4);
      offsets[i] = (raw & 0x80000000) ? Number(dv.getBigUint64(bigStart + (raw & 0x7fffffff) * 8)) : raw;
    }
    idx.offsets = offsets;
    idx.sorted = offsets.slice().sort((a, b) => a - b);
  }

  // packIdxOpen reads a pack index's head, cached per context; an index up to IDX_WHOLE_BYTES is adopted whole.
  async function packIdxOpen(ctx, name) {
    if (ctx.packs.idx.has(name)) return ctx.packs.idx.get(name);
    const promise = (async () => {
      const got = await fetchRange(ctx.base, packKey(ctx, name, ".idx"), 0, IDX_HEAD_BYTES, ctx.signal);
      if (got === null) return null;
      const idx = parsePackIdxHead(got.bytes, got.total || got.bytes.length);
      let bytes = got.bytes;
      if (bytes.length < idx.total && idx.total <= IDX_WHOLE_BYTES) {
        // A failed rest read leaves the index to slice reads, as a head-only open does.
        const rest = await fetchRange(ctx.base, packKey(ctx, name, ".idx"), bytes.length, idx.total, ctx.signal).catch((e) => { if (e && e.aborted) throw e; return null; });
        if (rest !== null) {
          bytes = new Uint8Array(got.bytes.length + rest.bytes.length);
          bytes.set(got.bytes);
          bytes.set(rest.bytes, got.bytes.length);
        }
      }
      if (bytes.length >= idx.total && idx.total >= idx.ofsStart + idx.count * 4) {
        idx.shas = bytes.subarray(IDX_SHA_START, IDX_SHA_START + idx.count * 20);
        setPackIdxOffsets(idx, bytes.subarray(idx.ofsStart));
      }
      return idx;
    })();
    ctx.packs.idx.set(name, promise);
    promise.catch(() => { if (ctx.packs.idx.get(name) === promise) ctx.packs.idx.delete(name); });
    return promise;
  }

  // packIdxOfsSlice returns the offset-table slice for one first sha byte, a small Range GET cached per byte.
  function packIdxOfsSlice(ctx, idx, name, first, lo, hi) {
    if (idx.ofsSlices.has(first)) return idx.ofsSlices.get(first);
    const promise = (async () => {
      const got = await fetchRange(ctx.base, packKey(ctx, name, ".idx"), idx.ofsStart + lo * 4, idx.ofsStart + hi * 4, ctx.signal);
      return got === null ? null : got.bytes;
    })();
    idx.ofsSlices.set(first, promise);
    promise.catch(() => { if (idx.ofsSlices.get(first) === promise) idx.ofsSlices.delete(first); });
    return promise;
  }

  // packIdxOfsAt decodes one offset-table entry, following the large-offset overflow with its own range read.
  async function packIdxOfsAt(ctx, idx, name, ofsBytes, at) {
    const dv = new DataView(ofsBytes.buffer, ofsBytes.byteOffset, ofsBytes.byteLength);
    const raw = dv.getUint32(at * 4);
    if (!(raw & 0x80000000)) return raw;
    const bigAt = idx.ofsStart + idx.count * 4 + (raw & 0x7fffffff) * 8;
    const got = await fetchRange(ctx.base, packKey(ctx, name, ".idx"), bigAt, bigAt + 8, ctx.signal);
    if (got === null || got.bytes.length < 8) return null;
    const bdv = new DataView(got.bytes.buffer, got.bytes.byteOffset, got.bytes.byteLength);
    return Number(bdv.getBigUint64(0));
  }

  // packIdxSlice returns the sorted-sha-table slice for one first sha byte, a small Range GET cached per byte.
  async function packIdxSlice(ctx, idx, name, first, lo, hi) {
    if (idx.shas) return idx.shas.subarray(lo * 20, hi * 20);
    if (idx.slices.has(first)) return idx.slices.get(first);
    const promise = (async () => {
      const got = await fetchRange(ctx.base, packKey(ctx, name, ".idx"), IDX_SHA_START + lo * 20, IDX_SHA_START + hi * 20, ctx.signal);
      return got === null ? null : got.bytes;
    })();
    idx.slices.set(first, promise);
    promise.catch(() => { if (idx.slices.get(first) === promise) idx.slices.delete(first); });
    return promise;
  }

  // packIdxFind binary-searches a 20-byte-per-entry sha table slice and returns the position within it, or -1.
  function packIdxFind(shas, count, sha) {
    const want = new Uint8Array(20);
    for (let i = 0; i < 20; i++) want[i] = parseInt(sha.slice(i * 2, i * 2 + 2), 16);
    let lo = 0, hi = count - 1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      let cmp = 0;
      for (let i = 0; i < 20 && cmp === 0; i++) cmp = shas[mid * 20 + i] - want[i];
      if (cmp === 0) return mid;
      if (cmp < 0) lo = mid + 1; else hi = mid - 1;
    }
    return -1;
  }

  // packIdxLookup locates a sha in one pack and returns its byte range; end is undefined when a per-slice read cannot name it, and readPackEntry bounds the read instead.
  async function packIdxLookup(ctx, name, sha) {
    const opened = await packIdxOpen(ctx, name);
    if (!opened) return null;
    const first = parseInt(sha.slice(0, 2), 16);
    const lo = first === 0 ? 0 : opened.fanout[first - 1];
    const hi = opened.fanout[first];
    if (lo >= hi) return null;
    const ofsPending = opened.offsets ? null : packIdxOfsSlice(ctx, opened, name, first, lo, hi);
    if (ofsPending) ofsPending.catch(() => {});
    const shas = await packIdxSlice(ctx, opened, name, first, lo, hi);
    if (shas === null) return null;
    const at = packIdxFind(shas, hi - lo, sha);
    if (at < 0) return null;
    if (opened.offsets) {
      const offset = opened.offsets[lo + at];
      return { offset, end: packEntryEnd(opened, offset) };
    }
    const ofsBytes = await ofsPending.catch(() => null);
    if (ofsBytes === null || ofsBytes.length < (hi - lo) * 4) return null;
    const offset = await packIdxOfsAt(ctx, opened, name, ofsBytes, at);
    return offset === null ? null : { offset, end: undefined };
  }

  // packEntryEnd returns an entry's exclusive end, the next entry's start; null for the last entry, and answerable only with the full offset table resident.
  function packEntryEnd(idx, offset) {
    const s = idx.sorted;
    let lo = 0, hi = s.length - 1, at = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (s[mid] === offset) { at = mid; break; }
      if (s[mid] < offset) lo = mid + 1; else hi = mid - 1;
    }
    if (at < 0 || at + 1 >= s.length) return null;
    return s[at + 1];
  }

  // PACK_TYPES maps a pack entry's 3-bit type code to a git object type; 6 and 7 are deltas.
  const PACK_TYPES = { 1: "commit", 2: "tree", 3: "blob", 4: "tag" };

  // PACK_WINDOW_BYTES is the aligned granule pack data is range-read in, so clustered reads share window GETs; a span over PACK_SPAN_MAX reads one exact range.
  const PACK_WINDOW_BYTES = 16384;
  const PACK_SPAN_MAX = PACK_WINDOW_BYTES * 4;

  // packWindow fetches one aligned window of a packfile, cached as an in-flight promise; null past the end of the pack.
  function packWindow(ctx, name, winStart) {
    let wins = ctx.packs.windows.get(name);
    if (!wins) { wins = new Map(); ctx.packs.windows.set(name, wins); }
    if (wins.has(winStart)) return wins.get(winStart);
    const promise = (async () => {
      const known = ctx.packs.size.get(name) || 0;
      if (known && winStart >= known) return null;
      const got = await fetchRange(ctx.base, packKey(ctx, name, ".pack"), winStart, winStart + PACK_WINDOW_BYTES, ctx.signal);
      if (got && got.total) ctx.packs.size.set(name, got.total);
      return got;
    })();
    wins.set(winStart, promise);
    promise.catch(() => { if (wins.get(winStart) === promise) wins.delete(winStart); });
    return promise;
  }

  // packRange reads [start, end) through the window cache and returns { bytes, total }; null when the pack is absent.
  async function packRange(ctx, name, start, end) {
    if (end - start > PACK_SPAN_MAX) return fetchRange(ctx.base, packKey(ctx, name, ".pack"), start, end, ctx.signal);
    const first = Math.floor(start / PACK_WINDOW_BYTES) * PACK_WINDOW_BYTES;
    const starts = [];
    for (let ws = first; ws < end; ws += PACK_WINDOW_BYTES) starts.push(ws);
    const wins = await Promise.all(starts.map((ws) => packWindow(ctx, name, ws)));
    if (wins[0] === null) return null;
    if (starts.length === 1) {
      const got = wins[0];
      const to = Math.max(start - first, Math.min(end - first, got.bytes.length));
      return { bytes: got.bytes.subarray(start - first, to), total: got.total || 0 };
    }
    let total = 0;
    let covered = first;
    const parts = [];
    for (let k = 0; k < wins.length; k++) {
      const got = wins[k];
      if (got === null) break;
      if (got.total) total = got.total;
      parts.push(got.bytes);
      covered = starts[k] + got.bytes.length;
      if (got.bytes.length < PACK_WINDOW_BYTES) break;
    }
    const upto = Math.min(end, covered);
    if (upto <= start) return { bytes: new Uint8Array(0), total };
    const out = new Uint8Array(upto - start);
    let at = 0;
    for (let k = 0; k < parts.length && at < out.length; k++) {
      const ws = starts[k];
      const from = Math.max(start, ws) - ws;
      const to = Math.min(upto, ws + parts[k].length) - ws;
      if (to <= from) continue;
      out.set(parts[k].subarray(from, to), at);
      at += to - from;
    }
    return { bytes: out, total };
  }

  // tryInflate inflates until expectedSize bytes are produced: the output, "small" when the stream needed more input, or "big" when trailing bytes errored it.
  async function tryInflate(bytes, expectedSize) {
    const ds = new DecompressionStream("deflate");
    const writer = ds.writable.getWriter();
    let wErr = false;
    const wp = writer.write(bytes).catch(() => { wErr = true; });
    const cp = writer.close().catch(() => {});
    const reader = ds.readable.getReader();
    const chunks = [];
    let got = 0;
    try {
      while (got < expectedSize) {
        const { done, value } = await reader.read();
        if (done) break;
        chunks.push(value);
        got += value.length;
      }
    } catch (_) { /* errored stream: junk after the end, or a truncated tail */ }
    reader.cancel().catch(() => {});
    await wp; await cp;
    if (got < expectedSize) return wErr ? "big" : "small";
    const out = new Uint8Array(got);
    let at = 0;
    for (const c of chunks) { out.set(c, at); at += c.length; }
    return out.subarray(0, expectedSize);
  }

  // inflateBounded inflates a zlib stream whose end is unknown, binary-searching the stream end when the engine rejects the trailing bytes.
  async function inflateBounded(bytes, expectedSize) {
    const whole = await tryInflate(bytes, expectedSize);
    if (whole !== "big") return whole;
    let lo = 0, hi = bytes.length;
    while (lo + 1 < hi) {
      const mid = (lo + hi) >> 1;
      const r = await tryInflate(bytes.subarray(0, mid), expectedSize);
      if (r === "small") lo = mid;
      else if (r === "big") hi = mid;
      else return r;
    }
    throw new Error("pack entry: could not locate stream end");
  }

  // parsePackEntryHead decodes a pack entry's type and size varint header plus a delta's base reference; size is the inflated length.
  function parsePackEntryHead(raw) {
    let i = 0;
    let b = raw[i++];
    const type = (b >> 4) & 7;
    let size = b & 15, shift = 4;
    while (b & 0x80) { b = raw[i++]; size += (b & 0x7f) * Math.pow(2, shift); shift += 7; }
    let back = 0, baseSha = "";
    if (type === 6) { // OFS_DELTA: base is at a negative offset from this entry
      b = raw[i++];
      back = b & 0x7f;
      while (b & 0x80) { b = raw[i++]; back = ((back + 1) << 7) | (b & 0x7f); }
    } else if (type === 7) { // REF_DELTA: base named by sha
      for (let b2 = 0; b2 < 20; b2++) baseSha += raw[i + b2].toString(16).padStart(2, "0");
      i += 20;
    }
    return { type, size, dataStart: i, back, baseSha };
  }

  // finishPackEntry resolves a parsed entry whose data is inflated, applying a delta against its base.
  async function finishPackEntry(ctx, name, offset, head, body) {
    if (head.type === 6) {
      const baseOffset = offset - head.back;
      const opened = await packIdxOpen(ctx, name);
      const baseEnd = opened && opened.offsets ? packEntryEnd(opened, baseOffset) : undefined;
      const base = await readPackEntry(ctx, name, baseOffset, baseEnd);
      if (!base) return null;
      return { type: base.type, body: applyDelta(base.body, body) };
    }
    if (head.type === 7) {
      const base = await getObject(ctx, head.baseSha);
      if (!base) return null;
      return { type: base.type, body: applyDelta(base.body, body) };
    }
    if (!PACK_TYPES[head.type]) throw new Error("pack entry: unknown type " + head.type);
    return { type: PACK_TYPES[head.type], body };
  }

  // readPackEntry reads one pack entry and resolves its delta chain; end is the exclusive end, null for the last entry, undefined when unknown.
  async function readPackEntry(ctx, name, offset, end) {
    if (end === undefined) return readPackEntryScan(ctx, name, offset);
    const known = ctx.packs.size.get(name) || 0;
    if (end === null && known) end = known - 20;
    const got = end === null
      ? await fetchRange(ctx.base, packKey(ctx, name, ".pack"), offset, null, ctx.signal)
      : await packRange(ctx, name, offset, end);
    if (got === null) return null;
    if (got.total) ctx.packs.size.set(name, got.total);
    let raw = got.bytes;
    if (end === null) raw = raw.subarray(0, raw.length - 20); // trailing pack checksum
    const head = parsePackEntryHead(raw);
    return finishPackEntry(ctx, name, offset, head, await inflate(raw.subarray(head.dataStart)));
  }

  // readPackEntryScan reads an entry of unknown end, bounding the read from the header's inflated size.
  async function readPackEntryScan(ctx, name, offset) {
    const got = await packRange(ctx, name, offset, offset + PACK_WINDOW_BYTES);
    if (got === null || !got.bytes.length) return null;
    if (got.total) ctx.packs.size.set(name, got.total);
    let raw = got.bytes;
    const head = parsePackEntryHead(raw);
    const total = ctx.packs.size.get(name) || 0;
    const cap = total ? total - offset : Infinity;
    let want = Math.min(head.dataStart + head.size + (head.size >> 9) + 64, cap);
    for (;;) {
      while (raw.length < want) {
        const more = await packRange(ctx, name, offset + raw.length, offset + want);
        if (more === null || !more.bytes.length) break;
        const joined = new Uint8Array(raw.length + more.bytes.length);
        joined.set(raw);
        joined.set(more.bytes, raw.length);
        raw = joined;
      }
      const body = await inflateBounded(raw.subarray(head.dataStart), head.size);
      if (body !== "small") return finishPackEntry(ctx, name, offset, head, body);
      // A short read means the pack ended before the bound, so the entry is truncated.
      if (raw.length < want || raw.length >= cap) throw new Error("pack entry: truncated stream at " + offset);
      want = Math.min(Math.max(want * 2, raw.length + PACK_WINDOW_BYTES), cap);
    }
  }

  // applyDelta reconstructs an object from a base and git's delta encoding: copy-from-base and insert-literal instructions.
  function applyDelta(base, delta) {
    let i = 0;
    const varint = () => {
      let value = 0, shift = 0, b;
      do { b = delta[i++]; value |= (b & 0x7f) << shift; shift += 7; } while (b & 0x80);
      return value;
    };
    varint(); // base size, implied by the base we already hold
    const out = new Uint8Array(varint());
    let at = 0;
    while (i < delta.length) {
      const cmd = delta[i++];
      if (cmd & 0x80) {
        let offset = 0, size = 0;
        for (let bit = 0; bit < 4; bit++) if (cmd & (1 << bit)) offset |= delta[i++] << (bit * 8);
        for (let bit = 0; bit < 3; bit++) if (cmd & (1 << (4 + bit))) size |= delta[i++] << (bit * 8);
        if (size === 0) size = 0x10000;
        out.set(base.subarray(offset, offset + size), at);
        at += size;
      } else if (cmd) {
        out.set(delta.subarray(i, i + cmd), at);
        at += cmd;
        i += cmd;
      } else {
        throw new Error("pack delta: reserved instruction 0");
      }
    }
    // The reconstructed length ties back to the delta's own target-size varint.
    if (at !== out.length) throw new Error("pack delta: reconstructed " + at + " of " + out.length + " bytes");
    return out;
  }

  // getPackedObject resolves one object out of the packfiles: its pack map shard first, then each pack's index.
  async function getPackedObject(ctx, sha) {
    const mapped = await getMappedObject(ctx, sha);
    return mapped !== null ? mapped : probePacks(ctx, sha);
  }

  // getMappedObject reads an object at the range its pack map shard records, or null when the shard has no entry.
  async function getMappedObject(ctx, sha) {
    const map = await packMapShard(ctx, sha);
    const at = map && map.offsets[sha];
    const name = at && map.packs[at[0]];
    return name ? readPackEntry(ctx, name, at[1], at[1] + at[2]) : null;
  }

  // orderedPacks lists the bucket's packs, the most recently hit first, since a diff reads from the packs of both of its sides.
  async function orderedPacks(ctx) {
    const names = await packNames(ctx);
    const hits = ctx.packs.hits;
    return hits.concat(names.filter((n) => !hits.includes(n)));
  }

  // notePackHit moves a pack to the front of the hit order.
  function notePackHit(ctx, name) {
    if (ctx.packs.hits[0] !== name) ctx.packs.hits = [name].concat(ctx.packs.hits.filter((n) => n !== name));
  }

  // probePacks finds an object through the packs' indexes, CONCURRENCY of them in flight at a time in hit order, so a bucket of many packs costs a few round trips and not one per pack.
  async function probePacks(ctx, sha) {
    const names = await orderedPacks(ctx);
    for (let i = 0; i < names.length; i += CONCURRENCY) {
      const wave = names.slice(i, i + CONCURRENCY);
      const found = await Promise.all(wave.map((name) => packIdxLookup(ctx, name, sha)));
      for (let j = 0; j < wave.length; j++) {
        if (found[j] === null) continue;
        notePackHit(ctx, wave[j]);
        return readPackEntry(ctx, wave[j], found[j].offset, found[j].end);
      }
    }
    return null;
  }

  // packIdxShaAt returns the hex sha at one position of a sha table slice.
  function packIdxShaAt(shas, at) {
    let hex = "";
    for (let i = 0; i < 20; i++) hex += shas[at * 20 + i].toString(16).padStart(2, "0");
    return hex;
  }

  // packIdxPrefix returns the shas of one pack that start with a short, at most two, from the fanout slice of the short's first byte.
  async function packIdxPrefix(ctx, name, short) {
    const opened = await packIdxOpen(ctx, name);
    if (!opened) return [];
    const first = parseInt(short.slice(0, 2), 16);
    const lo = first === 0 ? 0 : opened.fanout[first - 1];
    const hi = opened.fanout[first];
    if (lo >= hi) return [];
    const shas = await packIdxSlice(ctx, opened, name, first, lo, hi);
    if (shas === null) return [];
    let a = 0, b = hi - lo;
    while (a < b) {
      const mid = (a + b) >> 1;
      if (packIdxShaAt(shas, mid) < short) a = mid + 1; else b = mid;
    }
    const out = [];
    for (let i = a; i < hi - lo && out.length < 2; i++) {
      const hex = packIdxShaAt(shas, i);
      if (!hex.startsWith(short)) break;
      out.push(hex);
    }
    return out;
  }

  // resolveShortSha expands a short sha through the code index, then the pack indexes, then the caller's walk; a short that names two objects resolves to null.
  async function resolveShortSha(ctx, short, walk) {
    if (!/^[0-9a-f]{7,40}$/.test(short || "")) return null;
    if (short.length === 40) return short;
    const indexed = await resolveShortShaFromIndex(ctx, short);
    if (indexed) return indexed;
    const found = new Set();
    for (const name of await orderedPacks(ctx)) {
      const hits = await packIdxPrefix(ctx, name, short);
      if (hits.length) notePackHit(ctx, name);
      for (const h of hits) found.add(h);
      if (found.size > 1) return null;
    }
    if (found.size === 1) return [...found][0];
    if (!walk) return null;
    return ((await walk()).find((c) => c.hash.startsWith(short)) || {}).hash || null;
  }

  // parseCommit turns a commit object into structured fields plus its clean content and parsed gitmsg header.
  function parseCommit(sha, body) {
    const text = new TextDecoder().decode(body);
    const split = text.indexOf("\n\n");
    const headerBlock = split < 0 ? text : text.slice(0, split);
    const message = split < 0 ? "" : text.slice(split + 2);
    const parents = [];
    let tree = "", authorName = "", authorEmail = "", authorTime = 0, committerTime = 0;
    for (const line of headerBlock.split("\n")) {
      if (line.startsWith("tree ")) tree = line.slice(5).trim();
      else if (line.startsWith("parent ")) parents.push(line.slice(7).trim());
      else if (line.startsWith("author ")) ({ name: authorName, email: authorEmail, time: authorTime } = parseAuthorIdent(line.slice(7)));
      else if (line.startsWith("committer ")) {
        const m = / (\d+) [+-]\d{4}$/.exec(line);
        if (m) committerTime = parseInt(m[1], 10);
      }
    }
    return {
      hash: sha, short: sha.slice(0, 12), tree, parents,
      authorName, authorEmail, authorTime, committerTime: committerTime || authorTime,
      content: cleanContent(message),
      rawMessage: message.replace(/\r/g, ""),
      gitmsg: parseGitmsg(message),
      refs: parseRefs(message),
    };
  }

  // parseAuthorIdent splits the text of an author line as git log reads it: the name before the first "<" with no trailing space, the email to the next ">", the time after the last ">"; no address gives three empty values (parseAuthorIdent in site_items.go).
  function parseAuthorIdent(ident) {
    const open = ident.indexOf("<"), end = open < 0 ? -1 : ident.indexOf(">", open + 1);
    if (end < 0) return { name: "", email: "", time: 0 };
    let nameEnd = open;
    while (nameEnd > 0 && " \t\n\r".includes(ident[nameEnd - 1])) nameEnd--;
    const time = /^[ \t\n\r]*(\d+)[ \t\n\r]*[+-]\d/.exec(ident.slice(ident.lastIndexOf(">") + 1));
    return { name: ident.slice(0, nameEnd), email: ident.slice(open + 1, end), time: time ? parseInt(time[1], 10) : 0 };
  }

  // cleanContent returns the user text of a message through GSR.extractCleanContent.
  function cleanContent(message) {
    return GSR.extractCleanContent(message);
  }

  // parseGitmsg returns the header of a message through GSR.messageHeader as one flat map with ext and v, or null when the message has no valid header.
  function parseGitmsg(message) {
    const h = GSR.messageHeader(message);
    return h && Object.fromEntries([["ext", h.Ext], ...Object.entries(h.Fields), ["v", h.V]]);
  }

  // parseRefs returns the GitMsg-Ref sections of a message with no carriage return through GSR.parseMessage, each as one flat map of its fields with its quoted text as quoted, the only view a reader has of a cross-repo original.
  function parseRefs(message) {
    const msg = GSR.parseMessage(String(message || "").replace(/\r/g, ""));
    return msg ? msg.References.map((r) => Object.fromEntries([["ext", r.Ext], ["author", r.Author], ["email", r.Email], ["time", r.Time], ...Object.entries(r.Fields), ["ref", r.Ref], ["v", r.V], ["quoted", GSR.unquoteContent(r.Metadata)]])) : [];
  }

  // refRepoUrl returns the repo-url prefix of a "[url]#type:value" ref, or "" for a workspace-relative one.
  function refRepoUrl(ref) {
    const s = ref || "";
    const h = s.indexOf("#");
    return h > 0 ? s.slice(0, h) : "";
  }

  // resolveRef reads a plain etag-mode ref key (content is "<40-hex>\n").
  async function resolveRef(base, refName) {
    const text = await fetchText(base, refName);
    if (!text) return null;
    return /^[0-9a-f]{40}$/.test(text) ? text : null;
  }

  // resolveHead reads the HEAD symref and returns { branch, sha } for the default branch it points at.
  async function resolveHead(base) {
    const text = await fetchText(base, "HEAD");
    if (!text) return null;
    if (text.startsWith("ref:")) {
      const branch = text.slice(4).trim();
      return { branch, sha: await resolveRef(base, branch) };
    }
    return /^[0-9a-f]{40}$/.test(text) ? { branch: null, sha: text } : null;
  }

  // headFor memoizes resolveHead per context, holding the in-flight promise so concurrent callers share one resolution.
  function headFor(ctx) {
    if (ctx.head === undefined) ctx.head = resolveHead(ctx.base);
    return ctx.head;
  }

  // startWalk seeds a resumable history walk at a tip; an empty frontier means the history is fully walked.
  function startWalk(tipSha) {
    return { visited: new Set(), frontier: [tipSha], commits: [] };
  }

  // walkStep advances a walk by up to windowCap commits, breadth-first over parents with bounded concurrency.
  async function walkStep(ctx, state, windowCap) {
    windowCap = windowCap || WALK_CAP;
    const start = state.commits.length;
    while (state.frontier.length && state.commits.length - start < windowCap) {
      const batch = [];
      while (state.frontier.length && batch.length < CONCURRENCY) {
        const h = state.frontier.shift();
        if (h && !state.visited.has(h)) { state.visited.add(h); batch.push(h); }
      }
      let objs;
      // A failed batch returns to the frontier, so the next step reads it again.
      try { objs = await Promise.all(batch.map((h) => getObject(ctx, h))); } catch (e) {
        for (const h of batch) state.visited.delete(h);
        state.frontier = batch.concat(state.frontier);
        throw e;
      }
      const nextParents = [];
      for (let i = 0; i < batch.length; i++) {
        const obj = objs[i];
        if (!obj || obj.type !== "commit") continue;
        const commit = parseCommit(batch[i], obj.body);
        state.commits.push(commit);
        for (const p of commit.parents) if (!state.visited.has(p)) nextParents.push(p);
      }
      state.frontier = nextParents.concat(state.frontier);
    }
    return state;
  }

  // walkedCommits returns the accumulated commits of a walk state in a new array, newest first.
  function walkedCommits(state) {
    return state.commits.slice().sort((a, b) => b.authorTime - a.authorTime);
  }

  // walkHistory walks parent pointers from a tip in one capped window, newest-first by author time.
  async function walkHistory(ctx, tipSha, cap = WALK_CAP) {
    const state = startWalk(tipSha);
    await walkStep(ctx, state, cap);
    return walkedCommits(state).slice(0, cap);
  }

  // prSide splits one side of a pull request through GSR.branchTarget into its repository identity, "" for this repository, and its branch: a pull request of the fork area reads the field in the fork, and its base is this repository, because the fork area holds only pull requests for it.
  function prSide(field, fork, base) {
    const t = GSR.branchTarget(field, fork || "");
    return { url: fork && base ? "" : t.repo, name: t.branch };
  }

  // resolveEntry builds the GSR entry of a commit read through a header: its extension, its fields with no ext and v, and the original of an adopted copy.
  function resolveEntry(commit, header) {
    const h = header || {};
    const fields = {};
    for (const k of Object.keys(h)) if (k !== "ext" && k !== "v") fields[k] = h[k];
    const adopted = adoptedOf(commit, h);
    return {
      hash: (commit && commit.hash) || "", author: (commit && commit.authorName) || "", email: (commit && commit.authorEmail) || "", time: (commit && commit.authorTime) || 0, ext: h.ext || "", fields,
      adoptedAuthor: (adopted && adopted.name) || "", adoptedEmail: (adopted && adopted.email) || "", adoptedTime: (adopted && adopted.time) || "",
    };
  }

  // effectiveTime returns an item's display timestamp through GSR.displayTime.
  function effectiveTime(commit, header) {
    return GSR.displayTime(resolveEntry(commit, header));
  }

  // effectiveAuthor returns the label of an item's display author through GSR.displayAuthor.
  function effectiveAuthor(commit, header) {
    const shown = GSR.displayAuthor(resolveEntry(commit, header));
    return authorLabel(shown.name, shown.email);
  }

  // adoptedOf returns an adopted copy's original author and time, from the index entry or through GSR.adopted; null for any other item.
  function adoptedOf(commit, header) {
    if (!commit || !(header && header.adopts)) return null;
    if (commit.adoptedAuthor || commit.adoptedEmail) return { name: commit.adoptedAuthor || "", email: commit.adoptedEmail || "", time: commit.adoptedTime || "" };
    const ref = GSR.adopted(header, commit.refs);
    return ref ? { name: ref.author, email: ref.email, time: ref.time } : null;
  }

  // authorLabel picks a meta row's author label: the display name, else the email, else "unknown", each with no verified glyph (sitePageAuthorLabel).
  function authorLabel(name, email) {
    return withoutBadge(name) || withoutBadge(email) || "unknown";
  }

  // withoutBadge removes each verified glyph from a text of a user, so only a mark shows it (text.WithoutBadge).
  function withoutBadge(text) {
    return String(text || "").replace(/\u26bf/g, "");
  }

  // effectiveAuthorEmail returns the email of an item's display author through GSR.displayAuthor.
  function effectiveAuthorEmail(commit, header) {
    return GSR.displayAuthor(resolveEntry(commit, header)).email;
  }


  // withExtV puts the ext and v of a version's own header back on resolved fields, the header shape the views read.
  function withExtV(fields, own) {
    const h = {};
    if (own && own.ext !== undefined) h.ext = own.ext;
    if (own && own.v !== undefined) h.v = own.v;
    return Object.assign(h, fields);
  }

  // resolveItems adapts GSR.items to the item shape of the views, newest first by display time, then by hash; the app drops a retracted item unless withRetracted keeps it with its flag. checks gives the check of a full hash, the records of verified.json when it is absent.
  function resolveItems(commits, withRetracted, checks) {
    const checkOf = checks || siteCheck;
    const ordered = commits.slice().reverse();
    const entries = ordered.map((c) => resolveEntry(c, c.gitmsg));
    const items = [];
    for (const r of GSR.items(entries, "")) {
      if (r.retracted && !withRetracted) continue;
      const first = r.versions[0], last = r.versions[r.versions.length - 1];
      const c = ordered[first], latest = ordered[last];
      const author = effectiveAuthor(c, c.gitmsg);
      const canonEmail = GSR.displayAuthor(entries[first]).email;
      const versions = r.versions.map((v, i) => {
        const shown = i > 0 && GSR.editor(entries[first], entries[v]);
        const own = ordered[v];
        return { commit: own, header: withExtV(GSR.fields(entries[first].fields, entries[v].fields), own.gitmsg), content: own.content, rawMessage: own.rawMessage,
          author, authorEmail: canonEmail, editorName: shown ? authorLabel(shown.name, shown.email) : "", editorEmail: shown ? shown.email : "", edited: i > 0, effectiveTime: GSR.displayTime(entries[v]), action: r.actions[i],
          marks: versionMarks(entries[first], entries[v], checkOf) };
      });
      const shown = r.edited && GSR.editor(entries[first], entries[last]);
      // The raw view shows the commit whose content is displayed, the edit when one overrides the canonical.
      items.push({ commit: c, header: withExtV(r.fields, latest.gitmsg), content: latest.content, rawMessage: latest.rawMessage, edited: r.edited,
        editorName: shown ? authorLabel(shown.name, shown.email) : "", editorEmail: shown ? shown.email : "", editedTime: r.edited ? GSR.displayTime(entries[last]) : 0, author, effectiveTime: GSR.displayTime(entries[first]), versions, retracted: r.retracted,
        marks: versions[versions.length - 1].marks });
    }
    items.sort(newestFirst);
    return items;
  }

  // versionMarks gives the checks of the marks of a version by GSR.marks: the author and the adopter take the check of the first version, the editor and own, the mark of the version alone (rule 5), the check of the version; null for no mark.
  function versionMarks(first, shown, checkOf) {
    const attested = (hash) => { const check = checkOf(hash); return check ? check.email : ""; };
    const m = GSR.marks(first, shown, attested);
    const own = GSR.marks(shown, shown, attested).author;
    return { author: m.author ? checkOf(first.hash) : null, editor: m.editor ? checkOf(shown.hash) : null, adopter: m.adopter ? checkOf(first.hash) : null, own: own ? checkOf(shown.hash) : null };
  }

  // commitCheck gives the check of a commit that shows its git author and whose record names that person, the mark of rule 5; null for none.
  function commitCheck(commit) {
    const e = resolveEntry(commit, commit && commit.gitmsg);
    return versionMarks(e, e, siteCheck).own;
  }

  // FORGE_SIGNED is the source of a record of a commit that the key of a forge signed: the forge host and no email.
  const FORGE_SIGNED = "forge_signed";

  // forgeCheck gives the check of a commit that a forge signed, the gray mark of a commit, when the record names its forge host; null for none.
  function forgeCheck(commit) {
    const check = commit ? siteCheck(commit.hash) : null;
    return check && check.source === FORGE_SIGNED && check.email === "" && check.host !== "" ? check : null;
  }

  // MARK_AHEAD_DAYS bounds the day of a record that gives a mark: at most this many days after the UTC day of the browser.
  const MARK_AHEAD_DAYS = 1;

  // siteChecks maps the full hash of a commit to the check of its record in verified.json; setSiteChecks sets it after the load.
  let siteChecks = new Map();

  // setSiteChecks sets the checks of verified.json.
  function setSiteChecks(checks) { siteChecks = checks instanceof Map ? checks : new Map(); }

  // siteCheck gives the check of verified.json for a full hash, null for none.
  function siteCheck(hash) { return siteChecks.get(hash) || null; }

  // utcDay gives the UTC day YYYY-MM-DD of a time in milliseconds.
  function utcDay(ms) { return new Date(ms).toISOString().slice(0, 10); }

  // dayNumber gives the days from 1970-01-01 of a UTC day YYYY-MM-DD, null when it does not parse.
  function dayNumber(day) {
    const unix = GSR.parseTime(String(day) + "T00:00:00Z");
    return /^\d{4}-\d{2}-\d{2}$/.test(String(day)) && unix !== null ? unix / 86400 : null;
  }

  // validCheck gives a check of the strings of a record when its day parses and is at most MARK_AHEAD_DAYS after today, else null; a record of the forge names no person, so one with an email is none.
  function validCheck(check, today) {
    if (!check || typeof check !== "object" || ["by", "on", "source", "host", "email"].some((k) => typeof check[k] !== "string")) return null;
    if (check.source === FORGE_SIGNED && check.email !== "") return null;
    const on = dayNumber(check.on), now = dayNumber(today);
    if (on === null || now === null || on - now > MARK_AHEAD_DAYS) return null;
    return { by: check.by, on: check.on, source: check.source, host: check.host, email: check.email };
  }

  // markChecks reads a verified.json document into a map of full hash to check, with each record that validCheck gives for today; another version or a document that does not parse gives none.
  function markChecks(doc, today) {
    const out = new Map();
    if (!doc || doc.v !== 1 || !Array.isArray(doc.checks) || !doc.commits || typeof doc.commits !== "object") return out;
    for (const [hash, index] of Object.entries(doc.commits)) {
      const check = /^[0-9a-f]{40}$/.test(hash) && Number.isInteger(index) ? validCheck(doc.checks[index], today) : null;
      if (check) out.set(hash, check);
    }
    return out;
  }

  // loadMarkChecks fetches verified.json and gives its checks for the UTC day of the browser; an absent, forbidden or unreadable file gives none.
  async function loadMarkChecks(ctx, today) {
    try {
      const text = await fetchText(ctx.base, ".gitsocial/site/verified.json");
      return markChecks(text ? JSON.parse(text) : null, today || utcDay(Date.now()));
    } catch { return new Map(); }
  }

  // newestFirst orders two list rows as the cache does: the display time descending, then the 12-character hash of the commit of the row descending.
  function newestFirst(a, b) {
    return (b.effectiveTime - a.effectiveTime) || GSR.compareStrings(b.commit.hash.slice(0, 12), a.commit.hash.slice(0, 12));
  }

  // readRefMode reads the bucket's ref-mode marker.
  async function readRefMode(base) {
    return await fetchText(base, ".gitsocial/ref-mode");
  }

  // MANIFEST_KEY is the push-maintained refs manifest.
  const MANIFEST_KEY = ".gitsocial/refs.json";

  // manifestFor memoizes the refs manifest per context, keeping the raw body beside the parsed map; null when absent or unparseable.
  function manifestFor(ctx) {
    if (ctx.manifest === undefined) {
      ctx.manifest = (async () => {
        ctx.manifestText = await fetchText(ctx.base, MANIFEST_KEY);
        if (!ctx.manifestText) return null;
        try { return JSON.parse(ctx.manifestText); } catch { return null; }
      })();
    }
    return ctx.manifest;
  }

  // refTip resolves a ref tip. The manifest is a fast path, not proof of absence: a refname it omits is probed live once per session.
  async function refTip(ctx, refName) {
    const manifest = await manifestFor(ctx);
    const listed = manifest ? manifest[refName] : null;
    if (manifest && !listed) {
      if (ctx.refMisses.has(refName)) return null;
      // Existence first, and by HEAD: a 404 from an object store carries a full error document.
      if (!(await keyExists(ctx.base, refName))) {
        ctx.refMisses.add(refName);
        return null;
      }
    }
    const live = await resolveRef(ctx.base, refName);
    if (live) return live;
    if (manifest && !listed) ctx.refMisses.add(refName);
    return listed && /^[0-9a-f]{40}$/.test(listed) ? listed : null;
  }

  // walkStateFor returns the resumable walk cached on ctx under key, seeded at tip; a changed tip discards the stale walk.
  function walkStateFor(ctx, key, tip) {
    const prev = ctx.walks[key];
    if (prev && prev.tip === tip) return prev;
    const fresh = { tip, state: startWalk(tip) };
    ctx.walks[key] = fresh;
    return fresh;
  }

  // loadItemsIndex fetches an extension's metadata index once per context, the eager set only; null when the bucket carries none.
  async function loadItemsIndex(ctx, ext) {
    if (!ctx.itemsIndex) ctx.itemsIndex = {};
    if (ctx.itemsIndex[ext] !== undefined) return ctx.itemsIndex[ext];
    let idx = null;
    try {
      idx = await loadItemsIndexSharded(ctx, ext);
    } catch (e) { if (e && e.forbidden) throw e; }
    ctx.itemsIndex[ext] = idx;
    return idx;
  }

  // loadItemsIndexSharded reads the manifest and fetches the eager set, the newest sealed shard plus the head, newest-first; null on an unknown version.
  async function loadItemsIndexSharded(ctx, ext) {
    const dir = ".gitsocial/site/items/" + ext + "/";
    const mtext = await fetchText(ctx.base, dir + "manifest.json");
    if (!mtext) return null;
    let m;
    try { m = JSON.parse(mtext); } catch { return null; }
    // A manifest written before the empty list was pinned carries null for no sealed shard; the head alone is a complete index.
    const shards = m && m.shards == null ? [] : m && m.shards;
    if (!m || (m.version !== 4 && m.version !== 5 && m.version !== 6) || !/^[0-9a-f]{40}$/.test(m.tip || "") || !Array.isArray(shards)) return null;
    const newest = shards.length ? shards[shards.length - 1] : null;
    // Assemble oldest-first (shard, then head) before reversing to the newest-first order resolveItems expects.
    const eagerKeys = [];
    if (newest) eagerKeys.push(dir + newest.key);
    eagerKeys.push(dir + "head.json");
    const texts = await Promise.all(eagerKeys.map((k) => fetchText(ctx.base, k)));
    const items = [];
    for (const t of texts) {
      if (!t) continue;
      let doc;
      try { doc = JSON.parse(t); } catch { continue; }
      if (doc && Array.isArray(doc.items)) for (const it of doc.items) items.push(it);
    }
    items.reverse();
    const residentShas = new Set(items.map((e) => e.sha));
    const olderShards = shards.slice(0, Math.max(0, shards.length - 1)).map((s) => dir + s.key).reverse();
    return {
      version: m.version, tip: m.tip, complete: m.complete !== false, bodiesBytes: m.bodiesBytes || 0,
      items, residentShas, olderShards, dir, allResident: olderShards.length === 0,
      olderBytes: shards.slice(0, Math.max(0, shards.length - 1)).reduce((n, s) => n + (s.bytes || 0), 0),
    };
  }

  // loadOlderItemShards merges every not-yet-resident older shard into the loaded index; idempotent.
  async function loadOlderItemShards(ctx, ext) {
    const idx = await loadItemsIndex(ctx, ext);
    if (!idx || idx.allResident || !idx.olderShards.length) return idx;
    const keys = idx.olderShards.slice().reverse(); // oldest→newest
    const texts = await Promise.all(keys.map((k) => fetchText(ctx.base, k)));
    const older = [];
    for (const t of texts) {
      if (!t) continue;
      let doc;
      try { doc = JSON.parse(t); } catch { continue; }
      if (doc && Array.isArray(doc.items)) for (const it of doc.items) older.push(it);
    }
    older.reverse(); // newest-first
    for (const e of older) { if (!idx.residentShas.has(e.sha)) { idx.items.push(e); idx.residentShas.add(e.sha); } }
    idx.olderShards = [];
    idx.allResident = true;
    idx.olderBytes = 0;
    return idx;
  }

  // metaCommit converts one metadata-index entry into a body-less commit record, marked hollow until hydrateItem fills it; a card shows its excerpt until then.
  function metaCommit(e) {
    const header = String(e.header || "");
    return {
      hash: e.sha, short: e.sha.slice(0, 12), tree: "", parents: [],
      authorName: e.author || "", authorEmail: e.email || "", authorTime: e.ts || 0,
      content: String(e.text || ""), rawMessage: header, subject: String(e.subject || ""), excerpt: String(e.excerpt || ""),
      gitmsg: parseGitmsg(header), refs: [], hollow: true,
      adoptedAuthor: e.adoptedAuthor || "", adoptedEmail: e.adoptedEmail || "", adoptedTime: e.adoptedTime || "",
    };
  }

  // indexCommit converts one full-message entry of the bodies corpus into a commit record.
  function indexCommit(e) {
    const msg = String(e.message || "");
    return {
      hash: e.sha, short: e.sha.slice(0, 12), tree: "", parents: [],
      authorName: e.author || "", authorEmail: e.email || "", authorTime: e.ts || 0,
      content: cleanContent(msg),
      rawMessage: msg.replace(/\r/g, ""),
      gitmsg: parseGitmsg(msg),
      refs: parseRefs(msg),
    };
  }

  // hydrateCommit fills a hollow commit record from its loose object; a missing object clears hollow without a refetch.
  async function hydrateCommit(ctx, commit) {
    if (!commit || !commit.hollow) return;
    const obj = await getObject(ctx, commit.hash);
    if (!obj || obj.type !== "commit") { commit.hollow = false; return; }
    const full = parseCommit(commit.hash, obj.body);
    commit.content = full.content;
    commit.rawMessage = full.rawMessage;
    commit.refs = full.refs;
    commit.tree = full.tree;
    commit.parents = full.parents;
    if (full.gitmsg) commit.gitmsg = full.gitmsg;
    if (full.authorName) commit.authorName = full.authorName;
    if (full.authorEmail) commit.authorEmail = full.authorEmail;
    if (full.authorTime) commit.authorTime = full.authorTime;
    commit.hollow = false;
  }

  // itemCommits lists an item's distinct version commits plus its own.
  function itemCommits(item) {
    const commits = [];
    for (const v of (item.versions || [])) if (v.commit && commits.indexOf(v.commit) === -1) commits.push(v.commit);
    if (item.commit && commits.indexOf(item.commit) === -1) commits.push(item.commit);
    return commits;
  }

  // bodyDocText fetches one bodies-corpus document, memoized per context so hydration and search share each read; a rejection is not kept.
  function bodyDocText(ctx, key) {
    const cache = ctx.bodyDocTexts || (ctx.bodyDocTexts = new Map());
    if (!cache.has(key)) {
      const p = fetchText(ctx.base, key);
      p.catch(() => { if (cache.get(key) === p) cache.delete(key); });
      cache.set(key, p);
    }
    return cache.get(key);
  }

  // loadBodyState opens an ext's bodies corpus once per context: a sha to message map fed from the newest shard and head, plus the older shard keys newest-first.
  function loadBodyState(ctx, ext) {
    if (!ctx.bodyMaps) ctx.bodyMaps = {};
    if (ctx.bodyMaps[ext] !== undefined) return ctx.bodyMaps[ext];
    const promise = (async () => {
      const dir = ".gitsocial/site/bodies/" + ext + "/";
      const mtext = await bodyDocText(ctx, dir + "manifest.json");
      if (!mtext) return null;
      let m;
      try { m = JSON.parse(mtext); } catch { return null; }
      if (!m || m.version !== 4 || !Array.isArray(m.shards)) return null;
      const st = { map: new Map(), pending: new Map(), older: m.shards.slice(0, Math.max(0, m.shards.length - 1)).map((s) => dir + s.key).reverse() };
      const eager = m.shards.slice(-1).map((s) => dir + s.key).concat([dir + "head.json"]);
      await Promise.all(eager.map((k) => loadBodyShard(ctx, st, k)));
      return st;
    })().catch(() => null); // a failed open resolves null for the session: the corpus is a fast path, and the object read covers every miss
    ctx.bodyMaps[ext] = promise;
    return promise;
  }

  // loadBodyShard merges one bodies document into the corpus map, memoized so concurrent batches share a single read.
  function loadBodyShard(ctx, st, key) {
    if (!st.pending.has(key)) {
      st.pending.set(key, (async () => {
        const text = await bodyDocText(ctx, key);
        if (!text) return;
        let doc;
        try { doc = JSON.parse(text); } catch { return; }
        if (doc && Array.isArray(doc.items)) for (const e of doc.items) if (e && e.sha) st.map.set(e.sha, String(e.message || ""));
      })().catch(() => {}));
    }
    return st.pending.get(key);
  }

  // fillBodyCommit fills a hollow commit record from a bodies-corpus message; tree and parents stay empty, and a route that needs them reads the object.
  function fillBodyCommit(commit, msg) {
    commit.content = cleanContent(msg);
    commit.rawMessage = msg.replace(/\r/g, "");
    commit.refs = parseRefs(msg);
    const g = parseGitmsg(msg);
    if (g) commit.gitmsg = g;
    commit.hollow = false;
  }

  // hydrateFromBodies fills a batch's hollow commits from each ext's bodies corpus, a few shard reads in place of one object read per item; a gitmsg commit the corpus misses keeps its object read, and a code commit keeps its subject.
  async function hydrateFromBodies(ctx, items) {
    const byExt = new Map();
    for (const it of items) {
      for (const c of itemCommits(it)) {
        if (!c.hollow) continue;
        const ext = !c.gitmsg && typeof c._branch === "string" ? "code" : c.gitmsg && c.gitmsg.ext;
        if (!ext || (ext !== "code" && !EXT_BRANCHES[ext])) continue;
        if (!byExt.has(ext)) byExt.set(ext, []);
        byExt.get(ext).push(c);
      }
    }
    if (!byExt.size) return;
    await Promise.all(Array.from(byExt, async ([ext, commits]) => {
      const st = await loadBodyState(ctx, ext);
      if (!st) return;
      // fill resolves what the map holds and returns the rest, so older shards load only while a miss remains.
      const fill = (cs) => cs.filter((c) => {
        if (!c.hollow) return false;
        const msg = st.map.get(c.hash);
        if (msg === undefined) return true;
        fillBodyCommit(c, msg);
        return false;
      });
      let miss = fill(commits);
      for (const key of st.older) {
        if (!miss.length) break;
        await loadBodyShard(ctx, st, key);
        miss = fill(miss);
      }
    }));
    // A code commit reads no object for its body: one the corpus missed stays on its subject.
    for (const c of byExt.get("code") || []) c.hollow = false;
  }

  // hydrateItem fetches an item's version commit bodies and recomputes its displayed content; idempotent.
  async function hydrateItem(ctx, item) {
    if (!item) return;
    const versions = item.versions || [];
    const commits = itemCommits(item);
    for (const c of commits) await hydrateCommit(ctx, c);
    for (const v of versions) {
      v.content = (v.commit && v.commit.content) || "";
      if (v.commit) v.rawMessage = v.commit.rawMessage;
    }
    if (versions.length) {
      const last = versions[versions.length - 1];
      item.content = last.content; item.rawMessage = last.rawMessage;
    } else if (item.commit) {
      item.content = item.commit.content; item.rawMessage = item.commit.rawMessage;
    }
  }

  // hydrateItems hydrates a set of items' bodies: the bodies corpus first, then one object read per commit still hollow, with bounded concurrency.
  async function hydrateItems(ctx, items) {
    const list = (items || []).filter(Boolean);
    await hydrateFromBodies(ctx, list);
    let i = 0;
    const worker = async () => { while (i < list.length) { const it = list[i++]; await hydrateItem(ctx, it); } };
    await Promise.all(Array.from({ length: Math.min(HYDRATE_CONCURRENCY, list.length) }, worker));
  }

  // bridgeToIndex returns the commits between a live tip and an index's tip; null when that tip is not met within WALK_CAP.
  async function bridgeToIndex(ctx, tip, idx, known) {
    const visited = new Set();
    let frontier = [tip];
    const out = [];
    let metTip = false;
    while (frontier.length && out.length < WALK_CAP) {
      const h = frontier.shift();
      if (!h || visited.has(h)) continue;
      visited.add(h);
      if (h === idx.tip || known.has(h)) { if (h === idx.tip) metTip = true; continue; }
      const obj = await getObject(ctx, h);
      if (!obj || obj.type !== "commit") continue;
      const commit = parseCommit(h, obj.body);
      out.push(commit);
      frontier = commit.parents.concat(frontier);
    }
    return metTip && !frontier.length ? out : null;
  }

  // seedWalkFromIndex primes a fresh ext walk from the index's eager set, bridging a live tip that has moved ahead of it.
  async function seedWalkFromIndex(ctx, ext, w) {
    const idx = await loadItemsIndex(ctx, ext);
    if (!idx || w.state.commits.length) return;
    const known = new Set(idx.residentShas);
    let gap = [];
    if (w.tip !== idx.tip) {
      gap = await bridgeToIndex(ctx, w.tip, idx, known);
      if (!gap) return;
    }
    const state = w.state;
    for (const c of gap) { state.visited.add(c.hash); state.commits.push(c); }
    for (const e of idx.items) {
      if (state.visited.has(e.sha)) continue;
      state.visited.add(e.sha);
      state.commits.push(metaCommit(e));
    }
    w.older = idx.olderShards.slice();
    w.ext = ext;
    // metaCommits carry no parents, so the frontier stays empty and stepExtWalk drains older shards before a loose walk.
    state.frontier = [];
    w.indexBacked = true;
  }

  // loadNextItemShard pulls the next-older pending shard onto an index-seeded walk, consumed newest to oldest.
  async function loadNextItemShard(ctx, w) {
    if (!w.older || !w.older.length) return false;
    const text = await fetchText(ctx.base, w.older[0]);
    w.older.shift();
    if (!text) return true;
    let doc;
    try { doc = JSON.parse(text); } catch { return true; }
    // Shard docs store their members oldest-first; push newest-first so state.commits stays uniformly newest-first.
    const entries = (doc && Array.isArray(doc.items)) ? doc.items.slice().reverse() : [];
    for (const e of entries) {
      if (w.state.visited.has(e.sha)) continue;
      w.state.visited.add(e.sha);
      w.state.commits.push(metaCommit(e));
    }
    return true;
  }

  // stepExtWalk advances an ext walk by one window, draining an older shard before it would touch the loose walk.
  async function stepExtWalk(ctx, w, cap) {
    if (w.older && w.older.length) { await loadNextItemShard(ctx, w); return; }
    if (w.state.frontier.length) await walkStep(ctx, w.state, cap);
  }

  // extWalkExhausted reports whether an ext walk has no pending shards and an empty frontier.
  function extWalkExhausted(w) {
    return !(w.older && w.older.length) && !w.state.frontier.length;
  }

  // extSetComplete reports whether an ext's loaded walk covers its whole history; it reads the cached walk and drives no fetches.
  async function extSetComplete(ctx, ext) {
    const w = await extWalkState(ctx, ext);
    if (!w) return true;
    return !!w.indexBacked || extWalkExhausted(w);
  }

  // extWalkState returns an extension branch's resumable walk, seeded from the items index once per tip; null when the branch is absent.
  async function extWalkState(ctx, ext) {
    const tip = await refTip(ctx, EXT_BRANCHES[ext]);
    if (!tip) return null;
    const w = walkStateFor(ctx, "ext:" + ext, tip);
    // Memoize the in-flight seed, so a second caller awaits it instead of proceeding over a half-seeded state; a failed seed is not kept.
    if (!w.seedPromise) {
      const seed = seedWalkFromIndex(ctx, ext, w);
      seed.catch(() => { if (w.seedPromise === seed) w.seedPromise = null; });
      w.seedPromise = seed;
    }
    await w.seedPromise;
    return w;
  }

  // withWalkLock serializes the async operations that mutate one shared walk state.
  function withWalkLock(w, fn) {
    const prev = w.lock || Promise.resolve();
    let release;
    w.lock = new Promise((r) => { release = r; });
    return prev.then(fn).finally(release);
  }

  // loadExtItemsWindow returns a bounded, body-hydrated render window of an ext's resolved items, growing a cursor by WALK_CAP per call; a first window takes at least rows.
  async function loadExtItemsWindow(ctx, ext, extend, rows) {
    const w = await extWalkState(ctx, ext);
    if (!w) return { items: [], truncated: false };
    return withWalkLock(w, async () => {
      if (w.shown === undefined) w.shown = 0;
      if (extend) { w.shown += WALK_CAP; if (!extWalkExhausted(w)) await stepExtWalk(ctx, w, WALK_CAP); }
      else { if (w.state.commits.length === 0) await stepExtWalk(ctx, w, WALK_CAP); w.shown = Math.max(w.shown, Math.max(1, Math.ceil((rows || 0) / WALK_CAP)) * WALK_CAP); }
      while (!extWalkExhausted(w) && w.state.commits.length < w.shown) await stepExtWalk(ctx, w, WALK_CAP);
      const items = resolveItems(walkedCommits(w.state));
      const shown = items.slice(0, w.shown);
      await hydrateItems(ctx, shown);
      return { items: shown, truncated: !extWalkExhausted(w) || items.length > w.shown };
    });
  }

  // loadExtItems returns an extension branch's resolved items, at least one window; empty when the branch is absent.
  async function loadExtItems(ctx, ext) {
    return (await loadExtItemsWindow(ctx, ext, false)).items;
  }

  // findItemDeep resolves one item by hash, deepening the walk a window at a time; DETAIL_WALK_CAP bounds the loose walk only, so each shard of an index is read until the item is found; onProgress fires before each extra window.
  async function findItemDeep(ctx, ext, hash, onProgress) {
    const w = await extWalkState(ctx, ext);
    if (!w) return { item: null, items: [] };
    return withWalkLock(w, async () => {
      const match = (items) => items.find((i) => i.commit.hash === hash || i.commit.short === hash || i.commit.hash.startsWith(hash)) || null;
      let direct = null;
      if (/^[0-9a-f]{40}$/.test(hash) && !w.state.visited.has(hash)) {
        const obj = await getObject(ctx, hash);
        if (obj && obj.type === "commit") direct = parseCommit(hash, obj.body);
      }
      const resolved = () => {
        const commits = walkedCommits(w.state);
        if (direct && !w.state.visited.has(direct.hash)) {
          commits.push(direct);
          commits.sort((a, b) => b.authorTime - a.authorTime);
        }
        return resolveItems(commits);
      };
      if (w.state.commits.length === 0) await stepExtWalk(ctx, w, WALK_CAP);
      let items = resolved();
      let found = match(items);
      while (!found && !extWalkExhausted(w) && ((w.older && w.older.length) || w.state.visited.size < DETAIL_WALK_CAP)) {
        if (onProgress) onProgress(w.state.visited.size);
        await stepExtWalk(ctx, w, WALK_CAP);
        items = resolved();
        found = match(items);
      }
      if (found) await hydrateItem(ctx, found);
      return { item: found, items };
    });
  }

  // loadBranchLogWindow pages a branch log; the default branch is served from the code items index when the bucket carries one.
  async function loadBranchLogWindow(ctx, name, extend) {
    const indexed = await loadBranchLogIndexed(ctx, name, extend);
    if (indexed) return indexed;
    const tip = await refTip(ctx, "refs/heads/" + name);
    if (!tip) return { tip: null, items: [], truncated: false };
    const w = walkStateFor(ctx, "branch:" + name, tip);
    if (extend || w.state.commits.length === 0) await walkStep(ctx, w.state, WALK_CAP);
    return { tip, items: walkedCommits(w.state), truncated: w.state.frontier.length > 0 };
  }

  // loadBranchLogIndexed serves the default branch's log from the code items index, or null so the caller falls back to the loose walk.
  async function loadBranchLogIndexed(ctx, name, extend) {
    const { defaultBranch } = await listBranches(ctx);
    if (!defaultBranch || name !== defaultBranch) return null;
    const w = await codeIndexWalkState(ctx);
    if (!w) return null;
    const tip = await refTip(ctx, "refs/heads/" + name);
    const key = "branchLog:" + name;
    const b = ctx.walks[key] || (ctx.walks[key] = { shown: 0 });
    return withWalkLock(w, async () => {
      b.shown = extend ? b.shown + WALK_CAP : Math.max(b.shown, WALK_CAP);
      const filtered = () => w.items.filter((c) => (c._branch || "") === defaultBranch);
      // Drain older shards until the slice fills the cursor or no pending shard remains, guarded against a shard that adds nothing.
      let guard = (w.older || []).length, stall = 0;
      while ((w.older && w.older.length) && filtered().length < b.shown) {
        await loadNextCodeShard(ctx, w);
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      const items = filtered();
      const shown = items.slice(0, b.shown);
      const truncated = items.length > b.shown || (w.older && w.older.length > 0) || !w.complete;
      return { tip, items: shown, truncated };
    });
  }

  // RANGE_HEAD and RANGE_BASE mark the tips that reach a commit in a range walk; RANGE_BOTH is a common ancestor.
  const RANGE_HEAD = 1, RANGE_BASE = 2, RANGE_BOTH = 3;
  // RANGE_SLOP is the number of batches a range walk runs on after no head-only commit is queued, git's guard against clock skew.
  const RANGE_SLOP = 5;

  // rangeWalkState returns the base..head walk for a pair, cached on ctx and shared by the compare list and the merge base; a failed walk starts again.
  function rangeWalkState(ctx, headSha, baseSha) {
    const key = "range:" + baseSha + ".." + headSha;
    if (!ctx.walks[key] || ctx.walks[key].state.failed) {
      const w = { state: { flags: new Map(), commits: new Map(), queue: [], queued: new Set(), popped: [], inRange: new Set(), mergeBase: null, slop: RANGE_SLOP, reads: 0, done: false, failed: false } };
      w.ready = rangeMark(ctx, w.state, [[headSha, RANGE_HEAD], [baseSha, RANGE_BASE]].filter((m) => m[0]));
      w.ready.catch(() => { /* the failed flag makes the next call start again */ });
      ctx.walks[key] = w;
    }
    return ctx.walks[key];
  }

  // rangeMark adds tip marks to commits, reading the new ones and queueing each commit whose marks grew, newest committer time first.
  async function rangeMark(ctx, state, marks) {
    const load = [];
    for (const [sha, f] of marks) {
      const had = state.flags.get(sha) || 0;
      if ((had | f) === had) continue;
      state.flags.set(sha, had | f);
      if (state.commits.has(sha)) { if (!state.queued.has(sha)) { state.queued.add(sha); state.queue.push(sha); } }
      else if (!had) load.push(sha);
    }
    state.reads += load.length;
    let objs;
    // A failed read leaves marks without their commits, so the whole walk is dropped.
    try { objs = await Promise.all(load.map((h) => getObject(ctx, h))); } catch (e) { state.failed = true; throw e; }
    for (let i = 0; i < load.length; i++) {
      const obj = objs[i];
      if (!obj || obj.type !== "commit") continue;
      state.commits.set(load[i], parseCommit(load[i], obj.body));
      state.queued.add(load[i]);
      state.queue.push(load[i]);
    }
    state.queue.sort((a, b) => state.commits.get(b).committerTime - state.commits.get(a).committerTime);
  }

  // rangeStep runs the git rev-list base..head walk until done, until(state) holds, or budget more reads; a batch is the newest commits that share one mark, so reads keep time order.
  async function rangeStep(ctx, state, until, budget) {
    const stop = state.reads + budget;
    while (!state.done && !until(state) && state.reads < stop) {
      if (!state.queue.length) { state.done = true; break; }
      if (state.queue.every((sha) => state.flags.get(sha) !== RANGE_HEAD)) {
        if (state.slop-- <= 0) { state.done = true; break; }
      } else state.slop = RANGE_SLOP;
      const batch = [state.queue.shift()];
      const lead = state.flags.get(batch[0]);
      while (state.queue.length && batch.length < CONCURRENCY && state.flags.get(state.queue[0]) === lead) batch.push(state.queue.shift());
      const marks = [];
      for (const sha of batch) {
        state.queued.delete(sha);
        const f = state.flags.get(sha);
        if (f === RANGE_BOTH && !state.mergeBase) state.mergeBase = sha;
        if (f === RANGE_HEAD && !state.inRange.has(sha)) { state.inRange.add(sha); state.popped.push(sha); }
        for (const p of state.commits.get(sha).parents) marks.push([p, f]);
      }
      await rangeMark(ctx, state, marks);
    }
    if (state.done && !state.mergeBase) state.mergeBase = state.queue.find((sha) => state.flags.get(sha) === RANGE_BOTH) || null;
    return state;
  }

  // withRangeWalk runs fn on the pair's walk under its lock, and moves to a new walk when a failed read broke the one it waited on.
  async function withRangeWalk(ctx, headSha, baseSha, fn) {
    for (;;) {
      const w = rangeWalkState(ctx, headSha, baseSha);
      await w.ready;
      const out = await withWalkLock(w, async () => (w.state.failed ? null : { value: await fn(w.state) }));
      if (out) return out.value;
    }
  }

  // rangeCommits returns the walked commits only head reaches, newest first by author time.
  function rangeCommits(state) {
    return state.popped.filter((sha) => state.flags.get(sha) === RANGE_HEAD).map((sha) => state.commits.get(sha)).sort((a, b) => b.authorTime - a.authorTime);
  }

  // loadCompareCommitsWindow pages a compare's head-side commits, from the ancestry index when it covers both endpoints, else from the range walk; cached on ctx per pair.
  async function loadCompareCommitsWindow(ctx, baseSha, headSha, extend) {
    const key = "compare:" + baseSha + ".." + headSha;
    let entry = ctx.walks[key];
    if (!entry) {
      const all = await indexCompareCommits(ctx, baseSha, headSha);
      entry = ctx.walks[key] = { all, shown: 0 };
    }
    entry.shown = extend ? entry.shown + WALK_CAP : Math.max(entry.shown, WALK_CAP);
    if (entry.all) return { items: entry.all.slice(0, entry.shown), truncated: entry.all.length > entry.shown };
    return withRangeWalk(ctx, headSha, baseSha, async (state) => {
      await rangeStep(ctx, state, (s) => s.popped.length > entry.shown && rangeCommits(s).length > entry.shown, DETAIL_WALK_CAP);
      const items = rangeCommits(state);
      return { items: items.slice(0, entry.shown), truncated: items.length > entry.shown || !state.done };
    });
  }

  // GRAPH_WINDOW is the number of commits the repository graph loads per window.
  const GRAPH_WINDOW = 150;

  // loadGraphDecorations gathers the graph's ref decorations once per context: branch tips, tags and merged-PR labels, from data the route already holds.
  async function loadGraphDecorations(ctx) {
    const key = "graphDecor";
    if (ctx.walks[key]) return ctx.walks[key];
    const load = (async () => {
      const { branches, defaultBranch } = await listBranches(ctx);
      // Branch tips, the tag map and the review index are independent reads, so they go out in one batch.
      const code = branches.filter((b) => !b.name.startsWith("gitmsg/"));
      const [tipShas, tagMap, idx] = await Promise.all([
        Promise.all(code.map((b) => refTip(ctx, b.ref))),
        tagsByCommit(ctx).catch((e) => { if (e && e.forbidden) throw e; return new Map(); }),
        loadItemsIndex(ctx, "review").catch((e) => { if (e && e.forbidden) throw e; return null; }),
      ]);
      const tips = {};
      for (let i = 0; i < code.length; i++) {
        const sha = tipShas[i];
        if (sha) (tips[sha] = tips[sha] || []).push(code[i].name);
      }
      // Keyed by the peeled commit, so an annotated tag decorates the commit it points at.
      const tags = {};
      for (const [sha, names] of tagMap) tags[sha] = names.slice();
      return { tips, tags, defaultBranch, merged: mergedHeads(idx ? idx.items : []) };
    })();
    ctx.walks[key] = load;
    return load;
  }

  // orderGraphWindow emits resident code-index commits in the loose walk's order: topological, yet interleaved by time, which is what assignGraphLanes needs.
  function orderGraphWindow(items, cap) {
    const byHash = new Map();
    for (const c of items) if (!byHash.has(c.hash)) byHash.set(c.hash, c);
    const isParent = new Set();
    for (const c of byHash.values()) for (const p of c.parents || []) isParent.add(p);
    const frontier = [];
    for (const c of byHash.values()) if (!isParent.has(c.hash)) frontier.push(c.hash);
    const visited = new Set();
    const commits = [];
    while (frontier.length && commits.length < cap) {
      let best = 0, bestT = -Infinity;
      for (let i = 0; i < frontier.length; i++) {
        const c = byHash.get(frontier[i]);
        const t = (c && c.authorTime) || 0;
        if (t > bestT) { bestT = t; best = i; }
      }
      const h = frontier.splice(best, 1)[0];
      if (visited.has(h)) continue;
      visited.add(h);
      const c = byHash.get(h);
      if (!c) continue;
      commits.push(c);
      for (const p of c.parents || []) if (byHash.has(p) && !visited.has(p)) frontier.push(p);
    }
    return { commits, more: frontier.some((h) => !visited.has(h)) };
  }

  // loadGraphWindowIndexed serves the graph from a v5 code items index, or null so loadGraphWindow falls back to the loose walk.
  async function loadGraphWindowIndexed(ctx, extend) {
    const w = await codeIndexWalkState(ctx);
    if (!w || !w.hasParents) return null;
    const key = "graphIndexed";
    const g = ctx.walks[key] || (ctx.walks[key] = { shown: 0 });
    const decor = await loadGraphDecorations(ctx);
    return withWalkLock(w, async () => {
      g.shown = extend ? g.shown + GRAPH_WINDOW : Math.max(g.shown, GRAPH_WINDOW);
      // Drain older shards until the window fills or no pending shard remains, guarded like loadBranchLogIndexed.
      let guard = (w.older || []).length, stall = 0;
      while ((w.older && w.older.length) && w.items.length < g.shown) {
        await loadNextCodeShard(ctx, w);
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      const ordered = orderGraphWindow(w.items, g.shown);
      const truncated = ordered.more || (w.older && w.older.length > 0) || !w.complete;
      return { commits: ordered.commits, truncated, decor };
    });
  }

  // loadGraphWindow walks the commit DAG across all branch heads, newest-first, GRAPH_WINDOW per window; returns { commits, truncated, decor }.
  async function loadGraphWindow(ctx, extend) {
    const indexed = await loadGraphWindowIndexed(ctx, extend);
    if (indexed) return indexed;
    const key = "graph";
    let entry = ctx.walks[key];
    if (!entry) {
      const { branches } = await listBranches(ctx);
      const seeds = [];
      for (const b of branches) {
        const sha = await refTip(ctx, b.ref);
        if (sha) seeds.push(sha);
      }
      entry = ctx.walks[key] = { state: { visited: new Set(), frontier: seeds.slice(), commits: [] } };
    }
    const decor = await loadGraphDecorations(ctx);
    if (extend || entry.state.commits.length === 0) await graphWalkStep(ctx, entry.state, GRAPH_WINDOW);
    return { commits: entry.state.commits.slice(), truncated: entry.state.frontier.length > 0, decor };
  }

  // graphWalkStep advances a graph walk, always expanding the newest frontier commit, so the sequence interleaves branches in time order.
  async function graphWalkStep(ctx, state, windowCap) {
    const start = state.commits.length;
    // Author times for the frontier are cached on the walk, so a re-scan across steps costs no fetch.
    state.times = state.times || new Map();
    const timeOf = async (h) => {
      if (state.times.has(h)) return state.times.get(h);
      const obj = await getObject(ctx, h);
      const t = obj && obj.type === "commit" ? parseCommit(h, obj.body).authorTime : 0;
      state.times.set(h, t);
      return t;
    };
    while (state.frontier.length && state.commits.length - start < windowCap) {
      // Drop already-visited frontier entries.
      state.frontier = state.frontier.filter((h) => h && !state.visited.has(h));
      if (!state.frontier.length) break;
      // Pick the newest frontier commit by author time.
      let best = 0, bestT = -1;
      for (let i = 0; i < state.frontier.length; i++) {
        const t = await timeOf(state.frontier[i]);
        if (t > bestT) { bestT = t; best = i; }
      }
      const h = state.frontier.splice(best, 1)[0];
      if (state.visited.has(h)) continue;
      state.visited.add(h);
      let obj;
      // A failed read returns its commit to the frontier, so the next step reads it again.
      try { obj = await getObject(ctx, h); } catch (e) { state.visited.delete(h); state.frontier.unshift(h); throw e; }
      if (!obj || obj.type !== "commit") continue;
      const c = parseCommit(h, obj.body);
      state.commits.push(c);
      // Branch attribution for the code timeline: a parent inherits the branch it was first reached from, and the default branch wins.
      if (state.reachedVia) {
        const tb = state.tipBranch && state.tipBranch[h];
        // A branch tip is attributed to that branch; the default branch wins over a feature attribution.
        const via = (tb === state.defaultBranch ? tb : (state.reachedVia[h] || tb)) || "";
        if (via) state.reachedVia[h] = via;
        const isDefault = via && via === state.defaultBranch;
        for (const p of c.parents) if (!(p in state.reachedVia) || isDefault) state.reachedVia[p] = via;
      }
      for (const p of c.parents) if (!state.visited.has(p)) state.frontier.push(p);
    }
    return state;
  }

  // assignGraphLanes assigns each commit a lane and its parent edges for the SVG DAG; a parent outside the window claims no lane.
  function assignGraphLanes(commits) {
    const index = new Map();
    commits.forEach((c, i) => index.set(c.hash, i));
    // lanes[i] = sha this lane is currently waiting to place, or null (free).
    const lanes = [];
    let laneCount = 0;
    const claim = (sha) => {
      for (let i = 0; i < lanes.length; i++) if (lanes[i] === sha) return i;
      for (let i = 0; i < lanes.length; i++) if (lanes[i] === null) { lanes[i] = sha; return i; }
      lanes.push(sha); return lanes.length - 1;
    };
    const rows = [];
    for (const c of commits) {
      // The commit's lane: a lane already waiting for it, else a fresh lane.
      let lane = -1;
      for (let i = 0; i < lanes.length; i++) if (lanes[i] === c.hash) { lane = i; break; }
      if (lane < 0) lane = claim(c.hash);
      // Free the commit's lane first, so the first parent can inherit it.
      lanes[lane] = null;
      const parents = [];
      c.parents.forEach((p, pi) => {
        // A parent is drawable only when it is emitted below this row; the rest record present=false and hold no lane.
        const present = index.has(p) && index.get(p) > rows.length;
        let pl;
        if (!present) pl = lane;
        else if (pi === 0) {
          // Merge into a lane already waiting for this parent rather than double-booking a second one.
          let waiting = -1;
          for (let i = 0; i < lanes.length; i++) if (lanes[i] === p) { waiting = i; break; }
          if (waiting >= 0) pl = waiting;
          else { lanes[lane] = p; pl = lane; }
        } else pl = claim(p);
        parents.push({ sha: p, lane: pl, present });
      });
      rows.push({ commit: c, lane, parents });
      for (let i = lanes.length; i > 0; i--) if (lanes[i - 1] !== null) { laneCount = Math.max(laneCount, i); break; }
      laneCount = Math.max(laneCount, lane + 1);
      for (const pr of parents) laneCount = Math.max(laneCount, pr.lane + 1);
    }
    return { rows, laneCount };
  }

  function newContext(base) {
    // newContext builds the per-session read context: the object cache, ref misses, tree expansion, walk states and the packfile reader state; the persistent store opens on the first object read.
    return { base, objects: new Map(), refMisses: new Set(), treeExpanded: new Set(), walks: {}, packs: { names: null, packed: null, bases: new Map(), maps: new Map(), idx: new Map(), size: new Map(), windows: new Map(), hits: [] } };
  }

  // ---- Trees, paths, branches (DOM-free, testable) ----

  // parseTree parses a git tree object body; the entry type comes from its mode.
  function parseTree(body) {
    const entries = [];
    const dec = new TextDecoder();
    let i = 0;
    while (i < body.length) {
      let sp = i;
      while (sp < body.length && body[sp] !== 0x20) sp++;
      if (sp >= body.length) break;
      const mode = dec.decode(body.subarray(i, sp));
      let nul = sp + 1;
      while (nul < body.length && body[nul] !== 0) nul++;
      const name = dec.decode(body.subarray(sp + 1, nul));
      const shaBytes = body.subarray(nul + 1, nul + 21);
      if (shaBytes.length < 20) break;
      let sha = "";
      for (let b = 0; b < 20; b++) sha += shaBytes[b].toString(16).padStart(2, "0");
      const type = mode === "40000" ? "tree" : (mode === "160000" ? "commit" : "blob");
      entries.push({ mode, name, sha, type });
      i = nul + 21;
    }
    return entries;
  }

  // getTree fetches a tree object and returns its parsed entries, or null.
  async function getTree(ctx, sha) {
    const obj = await getContentObject(ctx, sha);
    if (!obj || obj.type !== "tree") return null;
    return parseTree(obj.body);
  }

  // resolvePath walks tree entries down a "/"-separated path from a commit's root tree; null when a segment is missing.
  async function resolvePath(ctx, commitSha, path) {
    const obj = await getObject(ctx, commitSha);
    if (!obj || obj.type !== "commit") return null;
    const commit = parseCommit(commitSha, obj.body);
    let cur = { type: "tree", sha: commit.tree, mode: "40000" };
    const parts = (path || "").split("/").filter(Boolean);
    for (const part of parts) {
      if (cur.type !== "tree") return null;
      const entries = await getTree(ctx, cur.sha);
      if (!entries) return null;
      const match = entries.find((e) => e.name === part);
      if (!match) return null;
      cur = { type: match.type, sha: match.sha, mode: match.mode };
    }
    return cur;
  }

  // headBranchName strips refs/heads/ from the HEAD symref target.
  function headBranchName(head) {
    return head && head.branch ? head.branch.replace(/^refs\/heads\//, "") : null;
  }

  // listBranches enumerates branches from the manifest, else the well-known extension branches plus HEAD's branch.
  async function listBranches(ctx) {
    const head = await headFor(ctx);
    const defaultBranch = headBranchName(head);
    const manifest = await manifestFor(ctx);
    const names = new Set();
    if (manifest) {
      for (const ref of Object.keys(manifest)) {
        if (ref.startsWith("refs/heads/")) names.add(ref.slice(11));
      }
    } else {
      for (const ref of Object.values(EXT_BRANCHES)) names.add(ref.slice(11));
    }
    if (defaultBranch) names.add(defaultBranch);
    const branches = Array.from(names).sort().map((n) => ({
      name: n, ref: "refs/heads/" + n, isDefault: n === defaultBranch,
    }));
    return { defaultBranch, branches };
  }

  // peelTag resolves a ref sha to its commit, following annotated tag objects; tagger and message come from the tag object.
  async function peelTag(ctx, sha) {
    let cur = sha, tagger = "", message = "", signed = false, guard = 0;
    while (cur && guard++ < 8) {
      const obj = await getObject(ctx, cur);
      if (!obj) return { sha, commit: null, tagger, message, signed };
      if (obj.type === "commit") return { sha, commit: cur, tagger, message, signed };
      if (obj.type !== "tag") return { sha, commit: null, tagger, message, signed };
      const text = new TextDecoder().decode(obj.body);
      const split = text.indexOf("\n\n");
      const header = split < 0 ? text : text.slice(0, split);
      if (split >= 0 && !message) {
        const raw = text.slice(split + 2).replace(/\r/g, "");
        const stripped = stripSignatureBlock(raw);
        signed = stripped.signed;
        message = stripped.text.trim();
      }
      let next = "";
      for (const line of header.split("\n")) {
        if (line.startsWith("object ")) next = line.slice(7).trim();
        else if (line.startsWith("tagger ") && !tagger) tagger = line.slice(7).trim();
      }
      cur = next;
    }
    return { sha, commit: null, tagger, message, signed };
  }

  // stripSignatureBlock removes a trailing PGP or SSH signature block and reports whether one was there.
  function stripSignatureBlock(body) {
    const re = /-----BEGIN (?:PGP|SSH) SIGNATURE-----[\s\S]*?-----END (?:PGP|SSH) SIGNATURE-----\s*/g;
    const signed = re.test(body);
    return { text: signed ? body.replace(re, "").replace(/\s+$/, "") : body, signed };
  }

  // listTags enumerates the bucket's tags from the refs manifest, each with its raw ref sha, unpeeled.
  async function listTags(ctx) {
    const manifest = await manifestFor(ctx);
    const tags = [];
    if (manifest) {
      for (const ref of Object.keys(manifest)) {
        if (!ref.startsWith("refs/tags/")) continue;
        const sha = manifest[ref];
        if (!/^[0-9a-f]{40}$/.test(sha || "")) continue;
        tags.push({ name: ref.slice(10), ref, sha });
      }
    }
    tags.sort((a, b) => GSR.compareTags(a.name, b.name));
    return tags;
  }

  // parseTagger splits a tag object's tagger line into name, email and time; null when absent.
  function parseTagger(tagger) {
    const m = /^(.*) <([^>]*)> (\d+) /.exec(tagger || "");
    return m ? { name: m[1], email: m[2], time: parseInt(m[3], 10) } : null;
  }

  // tagAuthorship returns a tag's author and date: the tagger of an annotated tag, else the author of its commit; empty when unreadable.
  async function tagAuthorship(ctx, sha) {
    const peeled = await peelTag(ctx, sha);
    const tagger = parseTagger(peeled.tagger);
    if (tagger) return tagger;
    const obj = peeled.commit ? await getObject(ctx, peeled.commit) : null;
    const c = obj && obj.type === "commit" ? parseCommit(peeled.commit, obj.body) : null;
    return c ? { name: c.authorName, email: c.authorEmail, time: c.authorTime } : { name: "", email: "", time: 0 };
  }

  // tagTime returns a tag's date: the tagger time of an annotated tag, else the author time of its commit; 0 when unreadable.
  async function tagTime(ctx, sha) {
    return (await tagAuthorship(ctx, sha)).time;
  }

  // orderTags puts tags in the display order of GSR.tagOrder; it reads the date of a tag only when another tag has its GSR.tagBase, and a fresh artifact entry spares the peel.
  async function orderTags(ctx, tags, fresh) {
    const bases = tags.map((t) => GSR.tagBase(t.name));
    const times = await Promise.all(tags.map(async (t, i) => bases.indexOf(bases[i]) === bases.lastIndexOf(bases[i]) ? 0
      : fresh && fresh.has(t.name) ? fresh.get(t.name).time : tagTime(ctx, t.sha)));
    return GSR.tagOrder(tags.map((t) => t.name), times).map((i) => tags[i]);
  }

  // loadSiteTags fetches the push-written tags artifact once per context; null when the bucket carries none or another version.
  async function loadSiteTags(ctx) {
    if (ctx.siteTags !== undefined) return ctx.siteTags;
    let doc = null;
    const text = await fetchText(ctx.base, ".gitsocial/site/tags.json");
    if (text) { try { const p = JSON.parse(text); if (p && p.version === 1 && Array.isArray(p.tags)) doc = p; } catch { doc = null; } }
    ctx.siteTags = doc;
    return doc;
  }

  // freshTagEntries maps each tag name to its artifact entry, only where the entry's sha is the tag's sha now.
  async function freshTagEntries(ctx, tags) {
    const doc = await loadSiteTags(ctx);
    const want = new Map(tags.map((t) => [t.name, t.sha]));
    return new Map(((doc && doc.tags) || []).filter((e) => e && want.get(e.name) === e.sha).map((e) => [e.name, e]));
  }

  // loadTagRange fetches the push-written range document of a tag entry when it flags one for this previous commit; null sends the page to its walk.
  async function loadTagRange(ctx, entry, prevCommit) {
    if (!entry || entry.range !== 1 || !prevCommit || entry.prevCommit !== prevCommit) return null;
    const key = ".gitsocial/site/ranges/v1/" + prevCommit + ".." + entry.commit + ".json";
    if (ctx.walks[key] === undefined) {
      ctx.walks[key] = fetchText(ctx.base, key).then((text) => {
        const doc = text ? JSON.parse(text) : null;
        return doc && Array.isArray(doc.files) ? doc : null;
      }).catch((e) => { if (e && e.forbidden) throw e; return null; });
    }
    return ctx.walks[key];
  }

  // tagRangeWindow pages a range document's commits as loadCompareCommitsWindow pages a walk; null when the document left them out.
  function tagRangeWindow(doc) {
    if (!doc || !Array.isArray(doc.commits)) return null;
    const all = doc.commits.map(([hash, authorTime, line]) => ({ hash, short: hash.slice(0, 12), authorTime, content: line }));
    let shown = 0;
    return (extend) => {
      shown = extend ? shown + WALK_CAP : Math.max(shown, WALK_CAP);
      return { items: all.slice(0, shown), truncated: all.length > shown };
    };
  }

  // tagRangeFiles turns a range document's files into diffTrees records.
  function tagRangeFiles(doc) {
    const out = doc.files.map((f) => ({ path: f.path, status: f.status, shaA: f.shaA || null, shaB: f.shaB || null, modeA: f.modeA || null, modeB: f.modeB || null }));
    if (doc.truncated) out.truncated = true;
    return out;
  }

  // orderedTags lists the tags in display order, each with its fresh artifact entry or null; complete means the artifact covers every tag and each entry's prev is the next row, so its order and counts hold.
  async function orderedTags(ctx) {
    const tags = await listTags(ctx);
    const fresh = await freshTagEntries(ctx, tags);
    if (tags.length && fresh.size === tags.length) {
      const entries = ctx.siteTags.tags.filter((e) => fresh.get(e.name) === e);
      const chained = entries.every((e, i) => (e.prev || "") === (i + 1 < entries.length ? entries[i + 1].name : ""));
      if (chained) return { tags: entries.map((e) => ({ name: e.name, ref: "refs/tags/" + e.name, sha: e.sha, entry: e })), complete: true };
    }
    const ordered = await orderTags(ctx, tags, fresh);
    return { tags: ordered.map((t) => Object.assign({}, t, { entry: fresh.get(t.name) || null })), complete: false };
  }

  // tagsByCommit maps each tag's commit sha to its tag names in display order, peeling annotated tags; cached per context.
  function tagsByCommit(ctx) {
    if (ctx.tagCommits) return ctx.tagCommits;
    const load = (async () => {
      const { tags } = await orderedTags(ctx);
      const commits = new Array(tags.length);
      let i = 0;
      // The artifact entry names the commit; only a tag without one pays for a peel.
      const worker = async () => {
        while (i < tags.length) {
          const at = i++;
          const t = tags[at];
          commits[at] = t.entry ? t.entry.commit : (await peelTag(ctx, t.sha).catch(() => ({ commit: null }))).commit;
        }
      };
      await Promise.all(Array.from({ length: Math.min(CONCURRENCY, tags.length) }, worker));
      const map = new Map();
      tags.forEach((t, at) => { const c = commits[at]; if (c) map.set(c, (map.get(c) || []).concat(t.name)); });
      return map;
    })();
    ctx.tagCommits = load;
    // A rejection is not kept, so a transient failure recovers on the next call.
    load.catch(() => { if (ctx.tagCommits === load) delete ctx.tagCommits; });
    return load;
  }

  // resolveCompareRef resolves a compare side to a commit sha, branch first unless the manifest lists only the tag.
  async function resolveCompareRef(ctx, name) {
    if (!name) return null;
    const manifest = await manifestFor(ctx);
    const tagFirst = !!(manifest && !manifest["refs/heads/" + name] && manifest["refs/tags/" + name]);
    const tryBranch = async () => {
      const tip = await refTip(ctx, "refs/heads/" + name);
      return tip ? { sha: tip, kind: "branch", name } : null;
    };
    if (!tagFirst) {
      const branch = await tryBranch();
      if (branch) return branch;
    }
    const tagSha = await refTip(ctx, "refs/tags/" + name);
    if (tagSha) {
      const peeled = await peelTag(ctx, tagSha);
      if (peeled.commit) return { sha: peeled.commit, kind: "tag", name };
    }
    return tagFirst ? tryBranch() : null;
  }

  // ---- Markdown (GFM subset; parse step is DOM-free and testable) ----

  // VOID_HTML are the self-closing tags, treated as standalone elements rather than wrappers.
  const VOID_HTML = new Set(["br", "hr", "img", "source", "col", "input", "wbr", "area"]);

  // INLINE_HTML are the tags a line may lead with and still continue the current paragraph.
  const INLINE_HTML = new Set(["a", "b", "i", "em", "strong", "code", "kbd", "sup", "sub", "span", "img", "br", "del", "s", "strike", "mark", "small", "picture", "input"]);

  // matchDelim returns the index of the delimiter closing the one at start, counting nesting, or -1.
  function matchDelim(text, start, open, close) {
    let depth = 0;
    for (let i = start; i < text.length; i++) {
      if (text[i] === open) depth++;
      else if (text[i] === close) { depth--; if (depth === 0) return i; }
    }
    return -1;
  }

  // LINK_REF_DEF_RE matches a CommonMark link reference definition line, which renders as nothing when its label is unreferenced.
  const LINK_REF_DEF_RE = /^ {0,3}\[([^\]]{1,128})\]:\s*(\S+)(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*$/;

  // collectLinkRefDefs returns the label to destination map and the line indices the block parser must skip.
  function collectLinkRefDefs(lines) {
    const defs = {}, skip = new Set();
    let fenced = false, atBlockStart = true;
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      if (/^\s*```/.test(line)) { fenced = !fenced; atBlockStart = false; continue; }
      if (fenced) continue;
      if (line.trim() === "") { atBlockStart = true; continue; }
      const m = atBlockStart ? LINK_REF_DEF_RE.exec(line) : null;
      if (!m) { atBlockStart = false; continue; }
      const label = m[1].trim().toLowerCase();
      if (label && !(label in defs)) defs[label] = m[2].replace(/^<|>$/g, "");
      skip.add(i);
    }
    return { defs, skip };
  }

  // stripLinkRefDefs removes link reference definitions and HTML comments from raw content, mirroring site_items.go siteStripLinkRefDefs.
  function stripLinkRefDefs(content) {
    const lines = (content || "").replace(/\r/g, "").replace(HTML_COMMENT_RE, "").split("\n");
    const { skip } = collectLinkRefDefs(lines);
    const kept = skip.size ? lines.filter((_, i) => !skip.has(i)) : lines;
    return kept.join("\n").replace(/^\n+/, "");
  }

  // HTML_COMMENT_RE matches an HTML comment, the other thing that renders as nothing upstream.
  const HTML_COMMENT_RE = /<!--[\s\S]*?-->/g;

  // SUBJECT_UNWRAP reduces a subject to its text; every rule stays RE2-compatible, so site_items.go siteSubjectText mirrors it.
  const SUBJECT_UNWRAP = [
    [/^\s{0,3}(?:#{1,6}\s+|>\s?)/, ""],   // a leading heading or blockquote marker
    [/\*\*([^*]+)\*\*/g, "$1"],           // bold
    [/\*([^\s*][^*]*)\*/g, "$1"],          // italic
    // Underscore emphasis is word-bounded per CommonMark; the boundary is captured and re-emitted, which RE2 allows.
    [/(^|[\s(])__([^\s_][^_]*)__($|[\s).,;:!?])/g, "$1$2$3"],
    [/(^|[\s(])_([^\s_][^_]*)_($|[\s).,;:!?])/g, "$1$2$3"],
    [/`([^`]+)`/g, "$1"],                  // code span
    // The inline HTML a comment body may carry: the renderer shows these, a title cannot.
    [/<\/?(?:br|hr|p|div|span|b|i|em|strong|code|kbd|sup|sub|img|a|details|summary)(?:\s[^<>]*)?\/?>/gi, " "],
  ];

  // SUBJECT_LINK unwraps a link or image to its words; run repeatedly, so a nested badge reduces from the inside out.
  const SUBJECT_LINK = /!?\[([^\]]*)\]\([^)]*\)/g;

  // subjectText projects a raw first line to the text a title shows, mirroring site_items.go siteSubjectText.
  function subjectText(line) {
    let out = line || "";
    for (let pass = 0; pass < 3 && SUBJECT_LINK.test(out); pass++) { SUBJECT_LINK.lastIndex = 0; out = out.replace(SUBJECT_LINK, "$1"); }
    SUBJECT_LINK.lastIndex = 0;
    // Twice: a boundary character consumed by one match is the one the next match needs.
    for (let pass = 0; pass < 2; pass++) for (const [re, to] of SUBJECT_UNWRAP) out = out.replace(re, to);
    return out.replace(/\s+/g, " ").trim();
  }

  // linkRefTarget resolves a reference link or image against the collected definitions; null leaves the brackets as literal text.
  function linkRefTarget(text, close, label, defs) {
    if (!defs) return null;
    let end = close + 1, key = label;
    if (text[end] === "[") {
      const lclose = matchDelim(text, end, "[", "]");
      if (lclose < 0) return null;
      const explicit = text.slice(end + 1, lclose).trim();
      if (explicit) key = explicit;
      end = lclose + 1;
    }
    const href = defs[key.trim().toLowerCase()];
    return href ? { href, next: end } : null;
  }

  // emphasisEnd returns the index of the mark that closes an emphasis, or -1; an underscore inside a word neither opens nor closes one.
  function emphasisEnd(text, open, ch) {
    const word = (i) => /[\p{L}\p{N}]/u.test(text[i] || "");
    if (ch === "_" && word(open - 1)) return -1;
    let end = text.indexOf(ch, open + 1);
    while (ch === "_" && end >= 0 && word(end + 1)) end = text.indexOf(ch, end + 1);
    return end;
  }

  // parseInline tokenizes a line into inline spans; markdown-native spans render through safe DOM builders, and only rawhtml spans reach the sanitizer.
  function parseInline(text, defs) {
    const spans = [];
    let buf = "";
    const flush = () => { if (buf) { spans.push({ type: "text", value: buf }); buf = ""; } };
    for (let i = 0; i < text.length;) {
      const ch = text[i];
      if (ch === "\\" && /[!-/:-@[-`{-~]/.test(text[i + 1] || "")) { buf += text[i + 1]; i += 2; continue; }
      if (ch === "`") {
        const end = text.indexOf("`", i + 1);
        if (end > i) { flush(); spans.push({ type: "code", value: text.slice(i + 1, end) }); i = end + 1; continue; }
      }
      if (ch === "!" && text[i + 1] === "[") {
        const close = matchDelim(text, i + 1, "[", "]");
        if (close > i && text[close + 1] === "(") {
          const paren = matchDelim(text, close + 1, "(", ")");
          if (paren > close) { flush(); spans.push({ type: "image", alt: text.slice(i + 2, close), src: text.slice(close + 2, paren).trim() }); i = paren + 1; continue; }
        }
        const ref = close > i ? linkRefTarget(text, close, text.slice(i + 2, close), defs) : null;
        if (ref) { flush(); spans.push({ type: "image", alt: text.slice(i + 2, close), src: ref.href }); i = ref.next; continue; }
      }
      if (ch === "[") {
        const close = matchDelim(text, i, "[", "]");
        if (close > i && text[close + 1] === "(") {
          const paren = matchDelim(text, close + 1, "(", ")");
          if (paren > close) {
            flush();
            spans.push({ type: "link", spans: parseInline(text.slice(i + 1, close), defs), href: text.slice(close + 2, paren).trim() });
            i = paren + 1; continue;
          }
        }
        const ref = close > i ? linkRefTarget(text, close, text.slice(i + 1, close), defs) : null;
        if (ref) {
          flush();
          spans.push({ type: "link", spans: parseInline(text.slice(i + 1, close), defs), href: ref.href });
          i = ref.next; continue;
        }
      }
      if (ch === "<") {
        if (text.startsWith("<!--", i)) {
          flush();
          const end = text.indexOf("-->", i + 4);
          i = end >= 0 ? end + 3 : text.length;
          continue;
        }
        const auto = /^<((?:https?:\/\/|mailto:)[^>\s]+)>/.exec(text.slice(i));
        if (auto) { flush(); const u = auto[1]; spans.push({ type: "link", spans: [{ type: "text", value: u }], href: u }); i += auto[0].length; continue; }
        const tagM = /^<(\/?)([a-zA-Z][a-zA-Z0-9]*)((?:\s[^<>]*)?)(\/?)>/.exec(text.slice(i));
        if (tagM) {
          const tag = tagM[2].toLowerCase(), whole = tagM[0];
          if (tagM[1] === "/" || tagM[4] === "/" || VOID_HTML.has(tag)) { flush(); spans.push({ type: "rawhtml", value: whole }); i += whole.length; continue; }
          const close = "</" + tag + ">";
          const end = text.indexOf(close, i + whole.length);
          if (end >= 0) { flush(); spans.push({ type: "rawhtml", value: text.slice(i, end + close.length) }); i = end + close.length; continue; }
          flush(); spans.push({ type: "rawhtml", value: whole }); i += whole.length; continue;
        }
      }
      if (ch === "*" && text[i + 1] === "*") {
        const end = text.indexOf("**", i + 2);
        if (end > i) { flush(); spans.push({ type: "strong", spans: parseInline(text.slice(i + 2, end), defs) }); i = end + 2; continue; }
      }
      if (ch === "~" && text[i + 1] === "~") {
        const end = text.indexOf("~~", i + 2);
        if (end > i) { flush(); spans.push({ type: "strike", spans: parseInline(text.slice(i + 2, end), defs) }); i = end + 2; continue; }
      }
      if ((ch === "*" || ch === "_") && text[i + 1] !== ch && text[i + 1] !== undefined && text[i + 1] !== " ") {
        const end = emphasisEnd(text, i, ch);
        if (end > i) { flush(); spans.push({ type: "em", spans: parseInline(text.slice(i + 1, end), defs) }); i = end + 1; continue; }
      }
      if (ch === "h" && /^https?:\/\//.test(text.slice(i))) {
        const m = /^https?:\/\/[^\s<>)]+/.exec(text.slice(i));
        if (m) { const url = m[0].replace(/[.,;:!?]+$/, ""); flush(); spans.push({ type: "link", spans: [{ type: "text", value: url }], href: url }); i += url.length; continue; }
      }
      buf += ch; i++;
    }
    flush();
    return spans;
  }

  // spanHasText reports whether an inline span carries anything a reader can see.
  function spanHasText(span) {
    if (!span) return false;
    if (span.type === "text") return /\S/.test(span.value || "");
    if (span.spans) return span.spans.some(spanHasText);
    return true;
  }

  // indentWidth counts a line's leading whitespace, a tab as two, to decide list nesting.
  function indentWidth(line) {
    let n = 0;
    for (const c of line) { if (c === " ") n++; else if (c === "\t") n += 2; else break; }
    return n;
  }

  // splitTableRow splits a Markdown table row into trimmed cells, dropping the optional outer pipes.
  function splitTableRow(line) {
    let s = line.trim();
    if (s.startsWith("|")) s = s.slice(1);
    if (s.endsWith("|")) s = s.slice(0, -1);
    return s.split("|").map((c) => c.trim());
  }

  // isTableSeparator recognizes a GFM table delimiter row (---, :--, :-:, --:).
  function isTableSeparator(line) {
    if (!/\|/.test(line) && !/-/.test(line)) return false;
    const cells = splitTableRow(line);
    return cells.length > 0 && cells.every((c) => /^:?-+:?$/.test(c));
  }

  // cellAlign maps a delimiter cell to its column alignment.
  function cellAlign(cell) {
    const l = cell.startsWith(":"), r = cell.endsWith(":");
    return l && r ? "center" : r ? "right" : l ? "left" : "";
  }

  // BULLET_RE matches the line of a list item.
  const BULLET_RE = /^\s*(?:[-*+]|\d+[.)])\s+/;

  // OPEN_TAG_RE matches a line that holds one open tag alone.
  const OPEN_TAG_RE = /^<([a-zA-Z][\w-]*)((?:\s[^<>]*)?)>$/;

  // continuesText reports whether a line stays in the text above it, a paragraph or a list item; the caller checks for a rule line.
  function continuesText(line) {
    const t = line.trim();
    return t !== "" && !/^\s*```/.test(line) && !/^#{1,6}\s+/.test(line) && !BULLET_RE.test(line) && !/^\s*>/.test(line) && !breaksParagraph(t) && !ADMON_RE.test(t);
  }

  // startsTable reports whether the line at i heads a table.
  function startsTable(lines, i) { return lines[i].includes("|") && i + 1 < lines.length && isTableSeparator(lines[i + 1]); }

  // parseList consumes an indentation-delimited list and returns { block, next }; a line that continues the text joins the last item, and a blank line ends the list.
  function parseList(lines, start, defs) {
    const base = indentWidth(lines[start]);
    const ordered = /^\s*\d+[.)]\s+/.test(lines[start]);
    const items = [];
    let i = start;
    while (i < lines.length) {
      const line = lines[i];
      if (line.trim() === "") break;
      const m = /^(\s*)(?:[-*+]|\d+[.)])\s+([^]*)$/.exec(line);
      if (!m) {
        if (!continuesText(line) || isThematicBreak(line) || startsTable(lines, i) || OPEN_TAG_RE.test(line.trim())) break;
        items[items.length - 1].text += "\n" + line.trim();
        i++;
        continue;
      }
      const ind = indentWidth(line);
      if (ind < base) break;
      if (ind > base) {
        const sub = parseList(lines, i, defs);
        if (items.length) items[items.length - 1].children.push(sub.block);
        i = sub.next;
        continue;
      }
      let content = m[2], task = null;
      const tm = /^\[([ xX])\]\s+([^]*)$/.exec(content);
      if (tm) { task = tm[1].toLowerCase() === "x"; content = tm[2]; }
      items.push({ text: content, task, children: [] });
      i++;
    }
    return { block: { type: "list", ordered, items: items.map((it) => ({ spans: parseInline(it.text, defs), task: it.task, children: it.children })) }, next: i };
  }

  // isThematicBreak recognizes a rule line; parseMarkdown checks for a setext h2 first.
  function isThematicBreak(line) {
    return /^ {0,3}([-*_])( *\1){2,} *$/.test(line);
  }

  // breaksParagraph reports whether a trimmed <-leading line ends the current paragraph.
  function breaksParagraph(t) {
    const m = /^<(\/?)([a-zA-Z][\w-]*)/.exec(t);
    if (!m) return false;
    return m[1] === "/" || !INLINE_HTML.has(m[2].toLowerCase());
  }

  // MARKDOWN_PATH_RE matches the extensions both renderers render as prose. Mirrors siteFileDocExts in site_pages_files.go.
  const MARKDOWN_PATH_RE = /\.(md|markdown|mdown|mdx)$/i;

  // isMarkdownPath reports whether a path renders as prose rather than as source.
  function isMarkdownPath(path) { return MARKDOWN_PATH_RE.test(path || ""); }

  // isMDXPath reports whether a path carries MDX, whose imports and standalone JSX are stripped before parsing.
  function isMDXPath(path) { return /\.mdx$/i.test(path || ""); }

  // stripFrontMatter drops a document's leading YAML front matter, which no markdown grammar reads and both renderers would otherwise show raw. Mirrors siteStripFrontMatter in site_pages_files.go.
  function stripFrontMatter(source) {
    const lines = (source || "").split("\n");
    if (!lines.length || lines[0].replace(/[ \t\r]+$/, "") !== "---") return source || "";
    for (let i = 1; i < lines.length; i++) {
      const t = lines[i].replace(/[ \t\r]+$/, "");
      if (t === "---" || t === "...") return lines.slice(i + 1).join("\n");
    }
    // An unclosed opener is a thematic break, not front matter.
    return source || "";
  }

  // jsxOpen reports whether a trimmed line opens a standalone JSX element, which is a component tag or any closing tag.
  function jsxOpen(t) {
    if (t.length < 2 || t[0] !== "<") return false;
    const r = t[1];
    return r === "/" || (r >= "A" && r <= "Z");
  }

  // bracketDelta returns a line's net bracket depth, which is how a multi-line import or export statement is followed to its end.
  function bracketDelta(line) {
    let delta = 0;
    for (const r of line) {
      if (r === "(" || r === "[" || r === "{") delta++;
      else if (r === ")" || r === "]" || r === "}") delta--;
    }
    return delta;
  }

  // stripMDX drops the import, export and standalone JSX blocks the markdown grammar has no rule for, on one line or spanning several; a fenced block keeps every line. Mirrors siteFileStripMDX in site_pages_files.go.
  function stripMDX(source) {
    const kept = [];
    let fenced = false, depth = 0, inTag = false;
    for (const line of (source || "").split("\n")) {
      const t = line.trim();
      if ((t.startsWith("```") || t.startsWith("~~~")) && depth === 0 && !inTag) {
        fenced = !fenced;
        kept.push(line);
        continue;
      }
      if (fenced) { kept.push(line); continue; }
      // A blank line closes an unterminated block, so a stray opener cannot eat the document.
      if (depth > 0 || inTag) {
        if (!t) { depth = 0; inTag = false; kept.push(line); continue; }
        if (inTag && t.endsWith(">")) inTag = false;
        else if (depth > 0) depth += bracketDelta(line);
        continue;
      }
      if (t.startsWith("import ") || t.startsWith("export ")) {
        const d = bracketDelta(line);
        if (d > 0) depth = d;
        continue;
      }
      if (jsxOpen(t)) { inTag = !t.endsWith(">"); continue; }
      kept.push(line);
    }
    return kept.join("\n");
  }

  // ADMON_RE matches a Docusaurus admonition opener, with an optional custom title after the type.
  const ADMON_RE = /^:::(note|tip|info|warning|danger|caution)(?:\s+(.*))?$/;

  // parseMarkdown parses text into a block list; markdown-native blocks are plain data, and html blocks carry verbatim source for the sanitizer.
  function parseMarkdown(text) {
    const lines = (text || "").replace(/\r/g, "").split("\n");
    // Definitions are collected in a pass of their own: a document may reference a label before defining it.
    const { defs, skip } = collectLinkRefDefs(lines);
    // admonCloserAfter returns the first bare ::: line past an opener, outside any fence, from one lazily built index, so a run of degraded openers stays linear.
    let admonClosers = null;
    const admonCloserAfter = (from) => {
      if (admonClosers === null) {
        admonClosers = [];
        let fenced = false;
        for (let j = 0; j < lines.length; j++) {
          if (/^\s*```/.test(lines[j])) { fenced = !fenced; continue; }
          if (!fenced && lines[j].trim() === ":::") admonClosers.push(j);
        }
      }
      let lo = 0, hi = admonClosers.length;
      while (lo < hi) { const mid = (lo + hi) >> 1; if (admonClosers[mid] <= from) lo = mid + 1; else hi = mid; }
      return lo < admonClosers.length ? admonClosers[lo] : -1;
    };
    const blocks = [];
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (/^\s*```/.test(line)) {
        const lang = line.trim().slice(3).trim();
        const body = [];
        i++;
        while (i < lines.length && !/^\s*```/.test(lines[i])) { body.push(lines[i]); i++; }
        i++;
        blocks.push({ type: "code", lang, text: body.join("\n") });
        continue;
      }
      // A collected definition renders nothing; only block-start lines are in skip, so a definition-shaped line inside a paragraph stays text.
      if (skip.has(i)) { i++; continue; }
      const t = line.trim();
      const adm = ADMON_RE.exec(t);
      if (adm) {
        const end = admonCloserAfter(i);
        // Without a closing marker the opener falls through and stays visible paragraph text.
        if (end >= 0) {
          blocks.push({ type: "admonition", kind: adm[1], title: (adm[2] || "").trim(), blocks: parseMarkdown(lines.slice(i + 1, end).join("\n")) });
          i = end + 1;
          continue;
        }
      }
      const closeM = /^<\/([a-zA-Z][\w-]*)\s*>$/.exec(t);
      if (closeM) { blocks.push({ type: "htmlclose", tag: closeM[1].toLowerCase() }); i++; continue; }
      const openM = OPEN_TAG_RE.exec(t);
      if (openM && !/\/$/.test(openM[2]) && !VOID_HTML.has(openM[1].toLowerCase())) {
        blocks.push({ type: "htmlopen", tag: openM[1].toLowerCase(), open: t }); i++; continue;
      }
      if (/^<[a-zA-Z][\w-]*(\s[^<>]*)?\/?>/.test(t)) { blocks.push({ type: "html", raw: t }); i++; continue; }
      const h = /^(#{1,6})\s+(.*)$/.exec(line);
      if (h) { blocks.push({ type: "heading", level: h[1].length, spans: parseInline(h[2].replace(/\s+#+\s*$/, "").trim(), defs) }); i++; continue; }
      if (/^\s*>/.test(line)) {
        const buf = [];
        while (i < lines.length && /^\s*>/.test(lines[i])) { buf.push(lines[i].replace(/^\s*>\s?/, "")); i++; }
        blocks.push({ type: "blockquote", blocks: parseMarkdown(buf.join("\n")) });
        continue;
      }
      if (startsTable(lines, i)) {
        const headers = splitTableRow(line).map((c) => parseInline(c, defs));
        const aligns = splitTableRow(lines[i + 1]).map(cellAlign);
        i += 2;
        const rows = [];
        while (i < lines.length && lines[i].trim() !== "" && lines[i].includes("|")) { rows.push(splitTableRow(lines[i]).map((c) => parseInline(c, defs))); i++; }
        blocks.push({ type: "table", headers, aligns, rows });
        continue;
      }
      if (isThematicBreak(line)) { blocks.push({ type: "thematic" }); i++; continue; }
      if (BULLET_RE.test(line)) {
        const lst = parseList(lines, i, defs);
        blocks.push(lst.block); i = lst.next;
        continue;
      }
      if (line.trim() === "") { i++; continue; }
      const para = [];
      let setext = 0;
      while (i < lines.length && (continuesText(lines[i]) || (!para.length && ADMON_RE.test(lines[i].trim())))) {
        const su = para.length ? /^ {0,3}(=+|-+) *$/.exec(lines[i]) : null;
        if (su) { setext = su[1][0] === "=" ? 1 : 2; i++; break; }
        if (isThematicBreak(lines[i])) break;
        para.push(lines[i]); i++;
      }
      // A line that breaks a paragraph but matched no block rule is consumed as text, so the loop makes progress. Mirrors parseSiteMarkdown in site_markdown.go.
      if (!para.length) { para.push(lines[i]); i++; }
      const spans = parseInline(para.join("\n"), defs);
      if (setext) blocks.push({ type: "heading", level: setext, spans });
      // A paragraph whose spans carry no visible text is what an HTML comment leaves behind, so it is dropped.
      else if (spans.some(spanHasText)) blocks.push({ type: "paragraph", spans });
    }
    return blocks;
  }

  // ---- Diff engine (DOM-free, testable) ----

  const MAX_DIFF_LINES = 20000;
  const DIFF_BLOB_CAP = 1048576;
  // DIFF_TREE_SCAN_CAP bounds diffTrees' recursion, with enough margin over the display cap to report that more files changed.
  const DIFF_TREE_SCAN_CAP = 120;

  // splitLines splits text into lines, dropping the empty element a final newline produces.
  function splitLines(text) {
    if (text === "") return [];
    const lines = text.split("\n");
    if (lines.length && lines[lines.length - 1] === "") lines.pop();
    return lines;
  }

  // diffLines runs a Myers O(ND) diff and returns an edit script; null past MAX_DIFF_LINES unless force is set.
  function diffLines(aText, bText, force) {
    const a = splitLines(aText);
    const b = splitLines(bText);
    if (!force && a.length + b.length > MAX_DIFF_LINES) return null;
    const N = a.length, M = b.length;
    const max = N + M;
    const offset = max;
    const v = new Array(2 * max + 1).fill(0);
    const trace = [];
    let done = false;
    for (let d = 0; d <= max && !done; d++) {
      trace.push(v.slice());
      for (let k = -d; k <= d; k += 2) {
        let x;
        if (k === -d || (k !== d && v[offset + k - 1] < v[offset + k + 1])) x = v[offset + k + 1];
        else x = v[offset + k - 1] + 1;
        let y = x - k;
        while (x < N && y < M && a[x] === b[y]) { x++; y++; }
        v[offset + k] = x;
        if (x >= N && y >= M) { done = true; break; }
      }
    }
    const ops = [];
    let x = N, y = M;
    for (let d = trace.length - 1; d >= 0; d--) {
      const vv = trace[d];
      const k = x - y;
      let prevK;
      if (k === -d || (k !== d && vv[offset + k - 1] < vv[offset + k + 1])) prevK = k + 1;
      else prevK = k - 1;
      const prevX = vv[offset + prevK];
      const prevY = prevX - prevK;
      while (x > prevX && y > prevY) { ops.push({ op: "eq", line: a[x - 1] }); x--; y--; }
      if (d > 0) {
        if (x === prevX) { ops.push({ op: "add", line: b[y - 1] }); y--; }
        else { ops.push({ op: "del", line: a[x - 1] }); x--; }
      }
    }
    ops.reverse();
    return ops;
  }

  // buildHunks groups an edit script into unified-diff hunks with context lines around each change region.
  function buildHunks(ops, context) {
    context = context == null ? 3 : context;
    let oldN = 0, newN = 0;
    const ann = [];
    for (const o of ops) {
      if (o.op === "eq") { oldN++; newN++; ann.push({ op: "eq", line: o.line, oldN, newN }); }
      else if (o.op === "del") { oldN++; ann.push({ op: "del", line: o.line, oldN, newN: null }); }
      else { newN++; ann.push({ op: "add", line: o.line, oldN: null, newN }); }
    }
    const n = ann.length;
    const isCh = (idx) => ann[idx].op !== "eq";
    const hunks = [];
    let i = 0, prevStop = -1;
    while (i < n) {
      if (!isCh(i)) { i++; continue; }
      let regionEnd = i;
      let j = i + 1;
      while (j < n) {
        if (isCh(j)) { regionEnd = j; j++; continue; }
        let k = j;
        while (k < n && !isCh(k)) k++;
        if (k < n && (k - j) <= 2 * context) { j = k; continue; }
        break;
      }
      const start = Math.max(0, i - context);
      const stop = Math.min(n - 1, regionEnd + context);
      const lines = ann.slice(start, stop + 1);
      let oldStart = 0, oldCount = 0, newStart = 0, newCount = 0;
      for (const l of lines) {
        if (l.op !== "add") { oldCount++; if (!oldStart) oldStart = l.oldN; }
        if (l.op !== "del") { newCount++; if (!newStart) newStart = l.newN; }
      }
      const skipped = ann.slice(prevStop + 1, start);
      hunks.push({ oldStart: oldCount ? oldStart : 0, oldCount, newStart: newCount ? newStart : 0, newCount, lines, skipped });
      prevStop = stop;
      i = stop + 1;
    }
    return hunks;
  }

  // intraLine returns the shared prefix and suffix and each side's differing middle; null for identical or over-long lines.
  function intraLine(delLine, addLine) {
    const a = delLine == null ? "" : String(delLine);
    const b = addLine == null ? "" : String(addLine);
    if (a === b) return null;
    if (a.length > 500 || b.length > 500) return null;
    const max = Math.min(a.length, b.length);
    let p = 0;
    while (p < max && a[p] === b[p]) p++;
    let s = 0;
    while (s < max - p && a[a.length - 1 - s] === b[b.length - 1 - s]) s++;
    return {
      prefix: a.slice(0, p),
      delMid: a.slice(p, a.length - s),
      addMid: b.slice(p, b.length - s),
      suffix: a.slice(a.length - s),
    };
  }

  // diffTrees compares two git trees and returns the changed paths sorted by path; there is no rename detection.
  async function diffTrees(ctx, shaA, shaB, prefix) {
    const out = [];
    const state = { truncated: false };
    await diffCollect(ctx, shaA, shaB, prefix || "", out, state);
    out.sort((x, y) => (x.path < y.path ? -1 : x.path > y.path ? 1 : 0));
    out.truncated = state.truncated;
    return out;
  }

  // DIFF_TREE_CONCURRENCY bounds diffCollect's parallel tree fetches.
  const DIFF_TREE_CONCURRENCY = 8;

  // diffCollect is diffTrees' bounded worker; a concurrent batch can overshoot DIFF_TREE_SCAN_CAP by a few records.
  async function diffCollect(ctx, shaA, shaB, prefix, out, state) {
    const push = (rec) => { if (state.truncated) return; out.push(rec); if (out.length >= DIFF_TREE_SCAN_CAP) state.truncated = true; };
    const queue = [{ shaA, shaB, prefix }];
    const visit = async (job) => {
      if (state.truncated) return;
      const [entriesA, entriesB] = await Promise.all([
        job.shaA ? getTree(ctx, job.shaA).then((e) => e || []) : [],
        job.shaB ? getTree(ctx, job.shaB).then((e) => e || []) : [],
      ]);
      const mapA = new Map(entriesA.map((e) => [e.name, e]));
      const mapB = new Map(entriesB.map((e) => [e.name, e]));
      const names = new Set();
      for (const k of mapA.keys()) names.add(k);
      for (const k of mapB.keys()) names.add(k);
      for (const name of names) {
        if (state.truncated) return;
        const a = mapA.get(name), b = mapB.get(name);
        const path = job.prefix ? job.prefix + "/" + name : name;
        const aTree = a && a.type === "tree", bTree = b && b.type === "tree";
        if (a && b) {
          if (a.sha === b.sha && a.mode === b.mode) continue;
          if (aTree && bTree) queue.push({ shaA: a.sha, shaB: b.sha, prefix: path });
          else if (aTree) {
            queue.push({ shaA: a.sha, shaB: null, prefix: path });
            push({ path, status: "added", shaA: null, shaB: b.sha, modeA: null, modeB: b.mode });
          } else if (bTree) {
            push({ path, status: "deleted", shaA: a.sha, shaB: null, modeA: a.mode, modeB: null });
            queue.push({ shaA: null, shaB: b.sha, prefix: path });
          } else push({ path, status: "modified", shaA: a.sha, shaB: b.sha, modeA: a.mode, modeB: b.mode });
        } else if (a) {
          if (aTree) queue.push({ shaA: a.sha, shaB: null, prefix: path });
          else push({ path, status: "deleted", shaA: a.sha, shaB: null, modeA: a.mode, modeB: null });
        } else {
          if (bTree) queue.push({ shaA: null, shaB: b.sha, prefix: path });
          else push({ path, status: "added", shaA: null, shaB: b.sha, modeA: null, modeB: b.mode });
        }
      }
    };
    while (queue.length && !state.truncated) {
      await Promise.all(queue.splice(0, DIFF_TREE_CONCURRENCY).map(visit));
    }
  }

  // commitTree returns a commit's root tree sha, or null.
  async function commitTree(ctx, sha) {
    const obj = await getObject(ctx, sha);
    if (!obj || obj.type !== "commit") return null;
    return parseCommit(sha, obj.body).tree;
  }

  // mergeBase returns the first common ancestor of the range walk, within cap commit reads; null when none is found.
  async function mergeBase(ctx, headSha, baseSha, cap) {
    return withRangeWalk(ctx, headSha, baseSha, async (state) => {
      await rangeStep(ctx, state, (s) => !!s.mergeBase, cap || WALK_CAP);
      return state.mergeBase;
    });
  }

  // fileDiff fetches one changed entry's blob pair and produces its diff model; force bypasses both size caps.
  async function fileDiff(ctx, entry, force) {
    const aObj = entry.shaA ? await getContentObject(ctx, entry.shaA) : null;
    const bObj = entry.shaB ? await getContentObject(ctx, entry.shaB) : null;
    const aBytes = aObj ? aObj.body : new Uint8Array(0);
    const bBytes = bObj ? bObj.body : new Uint8Array(0);
    if (isBinary(aBytes) || isBinary(bBytes)) return { binary: true };
    if (!force && (aBytes.length > DIFF_BLOB_CAP || bBytes.length > DIFF_BLOB_CAP)) return { tooLarge: true };
    const ops = diffLines(new TextDecoder().decode(aBytes), new TextDecoder().decode(bBytes), force);
    if (ops === null) return { tooLarge: true };
    let adds = 0, dels = 0;
    for (const o of ops) { if (o.op === "add") adds++; else if (o.op === "del") dels++; }
    return { hunks: buildHunks(ops, 3), adds, dels };
  }

  // ---- Routing (DOM-free, testable) ----

  // An item permalink is a workspace-relative gitmsg ref, so these maps translate between a branch, its extension and its index tab.
  const COMMIT_VIEW = {
    "gitmsg/social": { ext: "social", tab: "timeline", label: "Post" },
    "gitmsg/pm": { ext: "pm", tab: "issues", label: "Issue" },
    "gitmsg/review": { ext: "review", tab: "prs", label: "Pull request" },
    "gitmsg/release": { ext: "release", tab: "releases", label: "Release" },
    "gitmsg/memo": { ext: "memo", tab: "memos", label: "Memo" },
  };
  const INDEX_TABS = { timeline: 1, issues: 1, prs: 1, releases: 1, memos: 1, milestones: 1, sprints: 1 };

  // commitRef builds a workspace-relative gitmsg commit ref fragment.
  function commitRef(hash, branch) {
    return "#commit:" + hash + "@" + (branch || "");
  }

  // compareRef builds a compare route fragment with each side URL-encoded.
  function compareRef(base, head) {
    return "#/compare:" + encodeURIComponent(base || "") + "..." + encodeURIComponent(head || "");
  }

  // fileRef builds a workspace-relative gitmsg file ref fragment, its path URL-encoded except "/", with the commit as given before the lines. Mirrors siteFileRoute in site_pages_html.go.
  function fileRef(path, branch, line, lineEnd, commit) {
    let s = "#file:" + encodeURIComponent(path || "").replace(/%2F/g, "/") + "@" + (branch || "") + (commit ? ":" + commit : "");
    if (line) s += ":L" + line + (lineEnd ? "-" + lineEnd : "");
    return s;
  }

  // decodePart decodes a URL-encoded part, or returns it as it is when an escape is malformed.
  function decodePart(s) { try { return decodeURIComponent(s); } catch { return s; } }

  // parseRoute maps a location.hash fragment to a route descriptor; the ":" "@" "/" of the grammar are unencoded, so parsing is positional.
  function parseRoute(rawHash) {
    const frag = (rawHash || "").replace(/^#/, "");
    if (frag === "" || frag === "/") return { type: "home" };
    if (frag[0] === "/") {
      // The commits route carries a row anchor as a first-class suffix, so both are parsed off the full fragment before the "/"-split grammar.
      if (frag === "/commits" || frag.startsWith("/commits/") || frag.startsWith("/commits:")) {
        const cm = /^\/commits(?:\/(\d+))?(?::([A-Za-z0-9][\w.-]*))?$/.exec(frag);
        if (!cm) return { type: "notfound" };
        const route = { type: "commits", page: cm[1] ? parseInt(cm[1], 10) : 0 };
        if (cm[2]) route.anchor = cm[2];
        return route;
      }
      if (frag.startsWith("/compare:")) {
        const value = frag.slice("/compare:".length);
        const dots = value.indexOf("...");
        const rawBase = dots < 0 ? value : value.slice(0, dots);
        const rawHead = dots < 0 ? "" : value.slice(dots + 3);
        return { type: "compare", base: decodePart(rawBase), head: decodePart(rawHead) };
      }
      const parts = frag.slice(1).split("/");
      const head = parts[0];
      const rest = parts.slice(1).join("/");
      if (head === "" || head === "home") return { type: "home" };
      if (INDEX_TABS[head]) return { type: "index", tab: head };
      if (head === "tree" || head === "code") return { type: "code" };
      if (head === "branches") return { type: "branches" };
      if (head === "graph") return { type: "graph" };
      if (head === "tags") return { type: "tags" };
      if (head === "analytics") return { type: "analytics" };
      if (head === "board") return { type: "board" };
      if (head === "search") return { type: "search", q: rest ? decodeURIComponent(rest) : "" };
      if (head === "lists") return { type: "lists" };
      if (head === "config") return { type: "config" };
      return { type: "notfound" };
    }
    // A plain fragment is an in-page anchor into the home README.
    if (/^[A-Za-z0-9][\w.-]*$/.test(frag)) return { type: "home", anchor: frag };
    const colon = frag.indexOf(":");
    if (colon <= 0) return { type: "notfound" };
    const reftype = frag.slice(0, colon);
    const value = frag.slice(colon + 1);
    if (reftype === "commit") {
      const at = value.indexOf("@");
      const hash = (at < 0 ? value : value.slice(0, at)).toLowerCase();
      const branch = at < 0 ? "" : value.slice(at + 1);
      if (!/^[0-9a-f]{7,40}$/.test(hash)) return { type: "notfound" };
      return { type: "commit", hash, branch };
    }
    if (reftype === "compare") {
      // Each compare side is URL-encoded; a missing side stays blank, so the page opens with its pickers.
      const dots = value.indexOf("...");
      const rawBase = dots < 0 ? value : value.slice(0, dots);
      const rawHead = dots < 0 ? "" : value.slice(dots + 3);
      return { type: "compare", base: decodePart(rawBase), head: decodePart(rawHead) };
    }
    if (reftype === "branch") return { type: "branch", name: value };
    if (reftype === "tag") return { type: "tag", name: value };
    if (reftype === "list") return { type: "list", id: value };
    if (reftype === "file") {
      const at = value.indexOf("@");
      const path = decodePart(at < 0 ? value : value.slice(0, at));
      let branch = at < 0 ? "" : value.slice(at + 1);
      // Branch names cannot contain ":", so a suffix after it is a commit, then a line anchor or a heading anchor.
      let line = null, lineEnd = null, anchor = "", commit = "";
      const lc = branch.indexOf(":");
      if (lc >= 0) {
        const after = branch.slice(lc + 1);
        const cm = /^[0-9a-f]{7,40}(?=:|$)/.exec(after);
        if (cm) commit = cm[0];
        const suffix = cm ? after.slice(commit.length + 1) : after;
        const lm = /^L(\d+)(?:-(\d+))?$/.exec(suffix);
        if (lm) { line = parseInt(lm[1], 10); if (lm[2]) lineEnd = parseInt(lm[2], 10); }
        else if (/^[A-Za-z0-9][\w.-]*$/.test(suffix)) anchor = suffix;
        branch = branch.slice(0, lc);
      }
      const route = { type: "file", path, branch, line, lineEnd };
      if (commit) route.commit = commit;
      if (anchor) route.anchor = anchor;
      return route;
    }
    return { type: "notfound" };
  }

  // ---- PM aggregation (DOM-free, testable) ----

  // releaseAssets turns a release header's asset fields into entries, with external hrefs when artifact-url is set.
  function releaseAssets(header) {
    header = header || {};
    // Only a fetchable target of GSR.assetURL becomes a link; anything else leaves the name as plain text.
    const href = (name) => GSR.assetURL(header["artifact-url"], name) || null;
    const artifacts = (header.artifacts || "").split(",").map((s) => s.trim()).filter(Boolean).map((name) => ({ name, href: href(name) }));
    const checksums = header.checksums ? { name: header.checksums, href: href(header.checksums) } : null;
    const sbom = header.sbom ? { name: header.sbom, href: href(header.sbom) } : null;
    return { artifacts, checksums, sbom, signedBy: header["signed-by"] || "" };
  }

  // RELEASE_NOTE_RE matches a release-note line: a commit hash, then the message beside it.
  const RELEASE_NOTE_RE = /^([0-9a-f]{7,40})[ \t]+(\S.*)$/;

  // itemBodyBlocks splits an item body into the blocks a detail renders; notes turns a block whose every line reads "<hash> <message>" into a release's commit rows. Mirrors sitePageBodyBlocks in site_pages_html.go.
  function itemBodyBlocks(text, notes) {
    const blocks = [];
    const src = (text || "").replace(/\r/g, "").trim();
    if (!src) return blocks;
    for (const para of src.split("\n\n")) {
      const block = para.replace(/^\n+/, "").replace(/\n+$/, "");
      if (!block) continue;
      const rows = releaseNoteRows(block.split("\n"), notes);
      blocks.push(rows ? { notes: rows } : { lines: block.split("\n") });
    }
    return blocks;
  }

  // releaseNoteRows reads one block as commit rows, null when notes are off or any line is prose.
  function releaseNoteRows(lines, notes) {
    if (!notes || !lines.length) return null;
    const rows = [];
    for (const line of lines) {
      const m = RELEASE_NOTE_RE.exec(line.trim());
      if (!m) return null;
      rows.push({ hash: m[1], text: m[2].trim() });
    }
    return rows;
  }

  // releaseAssetLabel words a release row's asset count, "" when it names none. Mirrors siteReleaseAssetLabel in site_pages_html.go.
  function releaseAssetLabel(artifacts) {
    const n = (artifacts || "").split(",").map((s) => s.trim()).filter(Boolean).length;
    if (!n) return "";
    return n === 1 ? "1 asset" : n + " assets";
  }

  // headSubject titles a card or detail head: a release leads with its tag, every other type with its first line. Mirrors siteHeadSubject in site_pages_html.go.
  function headSubject(header, ext, subject) {
    const h = header || {};
    if (laneType({ header: h }, ext) !== "release") return subjectText(subject) || "(untitled)";
    if (h.tag) return h.tag;
    return GSR.versionLabel(GSR.versionOf("", h.version)) || subjectText(subject) || "(release)";
  }

  // releaseVersionChip labels a release head's version chip with GSR.versionLabel, "" when the head already names the version. Mirrors siteReleaseVersionChip in site_pages_html.go.
  function releaseVersionChip(version, head) {
    const bare = GSR.versionOf("", version), label = GSR.versionLabel(bare);
    if (!bare || head === version || head === bare || head === label) return "";
    return label;
  }

  // CHIP_STATE_CLASSES are the workflow states with a solid-fill chip class of their own.
  const CHIP_STATE_CLASSES = { open: 1, closed: 1, merged: 1, completed: 1, active: 1, planned: 1 };

  // chipStateClass maps a workflow state to its solid-fill chip class. Mirrors sitePageChipStateClass in site_pages_html.go.
  function chipStateClass(state) {
    if (GSR.isCanceled(state)) return "canceled";
    return CHIP_STATE_CLASSES[state] ? state : "unknown";
  }

  // HEAD_STATE_TYPES are the item types whose head carries a state pill.
  const HEAD_STATE_TYPES = { issue: 1, milestone: 1, sprint: 1, "pull-request": 1 };

  // headChips lists a head's chip slot: the item's state pill, then a release's version. Mirrors siteHeadChips in site_pages_html.go.
  function headChips(header, ext, head, retracted) {
    const h = header || {};
    if (retracted || h.retracted === "true") return [{ class: "chip-retracted", label: "retracted" }];
    const type = facetType({ header: h }, ext);
    if (type === "release") {
      const chips = h.prerelease === "true" ? [{ class: "pre state", label: "prerelease" }] : [];
      const version = releaseVersionChip(h.version, head);
      return version ? chips.concat([{ class: "", label: version }]) : chips;
    }
    if (!HEAD_STATE_TYPES[type]) return [];
    if (type === "pull-request" && GSR.isDraft(h.state, h.draft)) return [{ class: "", label: "draft" }];
    const state = GSR.itemState(h.state);
    return [{ class: "state " + chipStateClass(state), label: state }];
  }

  // pageHeadChips splits a page's head chips by slot: the pills that end the meta line, open included, and the version that leads the chip row. Mirrors sitePageHeadChips in site_pages_html.go.
  function pageHeadChips(header, ext, head, retracted) {
    const chips = headChips(header, ext, head, retracted);
    const version = releaseVersionChip((header || {}).version, head);
    return { pills: chips.filter((c) => c.label !== version), identity: chips.filter((c) => c.label === version) };
  }

  // rowChips lists a row's head chips: the head's own chips, less an open or planned pill, the resting state of an item or a sprint. Mirrors siteRowChips in site_pages_html.go.
  function rowChips(header, ext, head, retracted) {
    const chips = headChips(header, ext, head, retracted);
    return chips.length && (chips[0].class === "state open" || chips[0].class === "state planned") ? chips.slice(1) : chips;
  }

  // rowHeadChips splits a row's head chips by slot: the pill leading the subject, then the release version trailing it. Mirrors siteRowHeadChips in site_pages_html.go.
  function rowHeadChips(header, ext, head, retracted) {
    const chips = rowChips(header, ext, head, retracted);
    const lead = chips.length && chips[0].label !== releaseVersionChip((header || {}).version, head) ? chips[0] : null;
    return { lead, tail: chips.slice(lead ? 1 : 0) };
  }

  // searchHref builds a #/search link with one facet prefilled, the token encoded as the route decodes it.
  function searchHref(facet, value) {
    return "#/search/" + encodeURIComponent(facet + ":" + value);
  }

  // assigneeLabel shortens an assignee email to its local part.
  function assigneeLabel(a) {
    const at = a.indexOf("@");
    return at > 0 ? a.slice(0, at) : a;
  }

  // branchPart describes one side of a pull request's branch pair, read through prSide: a branch of this repository linked to its log, else the label of GSR.branchLabel, linked for a branch of an https repository to the field as written with no user information, or to the fork for a relative field of a fork pull request. Mirrors siteBranchPart in site_pages_html.go.
  function branchPart(field, fork, base) {
    const { url, name } = prSide(field, fork, base);
    if (!url && name) return { label: name, href: "#branch:" + name };
    const ref = GSR.branchTarget(field, "").repo ? GSR.withoutUserInformation(field) : url + "#branch:" + name;
    const label = GSR.branchLabel(url ? url + "#branch:" + name : field, "");
    if (name && /^https:\/\//.test(ref)) return { label, href: ref, rel: "noopener", title: ref };
    return { label: label || "?" };
  }

  // BOT_LOGINS and BOT_DOMAINS match an automation in either half of the origin author email.
  const BOT_LOGINS = /^(app\/.+|.+\[bot\]|dependabot|dependabot-preview|vercel|netlify|claassistant|cla-bot|github-actions|codecov|codecov-commenter|renovate|renovate-bot|sonarcloud|sonarqubecloud|greptileai|coderabbitai|copilot|copilot-pull-request-reviewer|semantic-release-bot|allcontributors|imgbot|snyk-bot|mergify)$/i;
  const BOT_DOMAINS = /(^|\.)(coderabbit\.ai|dependabot\.com|renovateapp\.com|greptile\.com|codecov\.io|mergify\.com)$/i;

  // isBotAuthor reports whether an origin author is an automation; the login drops GitHub's numeric id prefix.
  function isBotAuthor(h) {
    const email = (h["origin-author-email"] || "").trim().toLowerCase();
    const at = email.indexOf("@");
    const login = (at > 0 ? email.slice(0, at) : email).replace(/^\d+\+/, "");
    const domain = at > 0 ? email.slice(at + 1) : "";
    const name = (h["origin-author-name"] || "").trim().toLowerCase();
    return !!((login && BOT_LOGINS.test(login)) || (domain && BOT_DOMAINS.test(domain)) || name.endsWith("[bot]"));
  }

  // CHIP_KIND_CLASS maps a chip kind to its class; a value class such as chip-label rides beside it. Mirrors siteChipKindClass in site_pages_html.go.
  const CHIP_KIND_CLASS = { state: "state", count: "count chip-count", reference: "chip-ref", facet: "chip-facet", date: "chip-date", provenance: "chip-prov" };

  // chipClass lists a chip descriptor's classes: chip, the class of its kind, then its value class. Mirrors sitePageChipClass in site_pages_html.go.
  function chipClass(chip) {
    return ["chip", CHIP_KIND_CLASS[chip.kind], chip.class].filter(Boolean).join(" ");
  }

  // chipLead words what comes before a chip's label: the relation word, then the glyph. Mirrors sitePageChipLead in site_pages_html.go.
  function chipLead(chip) {
    return [chip.word, chip.icon].filter(Boolean).join(" ");
  }

  // chipText words a chip as the reader sees it: the relation word, the glyph, then the label.
  function chipText(chip) {
    return [chipLead(chip), chip.label].filter(Boolean).join(" ");
  }

  // HEADER_REF_RE matches one header ref, of this repository or qualified by one.
  const HEADER_REF_RE = /^[^#\s]*#(?:commit|branch|tag|file|list):\S+$/;

  // ITEM_REFS are the relation fields a chip names, in row order: the key, the word before the glyph, the glyph of the target, "" for the glyph of the type its branch holds, and whether a card caps it. Mirrors siteItemRefs in site_pages_html.go.
  const ITEM_REFS = [
    ["original", "", ""], ["reply-to", "", "↩"], ["pull-request", "", "△"], ["milestone", "", "◇"], ["sprint", "", "◷"], ["parent", "", "☐"],
    ["closes", "closes", "☐", true], ["refs", "refs", "☐", true],
    ["blocks", "blocks", "☐", true], ["blocked-by", "blocked by", "☐", true], ["related", "related", "☐", true],
  ];

  // REF_CHIP_CAP is the chips a card shows per capped relation before its "+n" chip.
  const REF_CHIP_CAP = 3;

  // refExt names the extension of the branch of refBranch, pm when it names no gitmsg branch.
  function refExt(ref) {
    const branch = refBranch(ref);
    return branch.startsWith("gitmsg/") ? branch.slice(7) : "pm";
  }

  // refGlyph names the glyph of a ref's target type, else of the type its branch holds, an issue for a pm ref. Mirrors siteRefGlyph in site_pages_html.go.
  function refGlyph(ref, type) {
    const t = type || extDefaultType(refExt(ref));
    return t === "issue" ? "☐" : TYPE_GLYPH[t] || "";
  }

  // relationChips lists the reference chips of one relation field: a ref of this repository links its route and names its target's subject, else its short hash; a browsable cross-repository ref links its URL; a value that is not refs alone is one chip as written. more caps a card's list and links its "+n" chip. Mirrors siteRelationChips in site_pages_html.go.
  function relationChips(rel, val, subject, more, type) {
    const [, word, icon, capped] = rel;
    const refs = String(val).split(",").map((s) => s.trim()).filter(Boolean);
    if (!refs.length) return [];
    if (!refs.every((r) => HEADER_REF_RE.test(r))) return [{ kind: "reference", word, icon, label: String(val) }];
    const shown = more && capped ? refs.slice(0, REF_CHIP_CAP) : refs;
    const chips = shown.map((ref) => {
      const repo = refRepoUrl(ref), key = GSR.refKey(ref, ""), hash = key ? key.hash : "";
      const chip = { kind: "reference", word, icon: icon || refGlyph(ref, !repo && hash && type ? type(refExt(ref), hash) : ""), label: ref, title: ref };
      if (!repo) chip.href = ref;
      else if (/^https:\/\//.test(repo)) Object.assign(chip, { href: ref, rel: "noopener" });
      if (hash) chip.label = (!repo && subject && subject(refExt(ref), hash)) || hash;
      return chip;
    });
    if (shown.length < refs.length) chips.push({ kind: "reference", label: "+" + (refs.length - shown.length), href: more });
    return chips;
  }

  // utcToday returns the UTC date of today in the form YYYY-MM-DD.
  function utcToday() { return new Date().toISOString().slice(0, 10); }

  // dueOverdue reports through GSR.overdue that an item is overdue today, the UTC date.
  function dueOverdue(h) {
    return GSR.overdue(h.state, String(h.due || ""), utcToday());
  }

  // tipPart describes one side of a pull request's tip pair: a hash by its short, linked to its commit on the branch of this repository it points into, read through prSide, else the value as written, "?" when absent. Mirrors siteTipPart in site_pages_html.go.
  function tipPart(tip, field, fork, base) {
    const val = String(tip || "");
    if (!/^[0-9a-f]{7,40}$/.test(val)) return { label: val || "?" };
    const side = prSide(field, fork, base);
    return { label: val.slice(0, 12), href: commitRef(val, side.url ? "" : side.name) };
  }

  // itemChips lists an item's chip row as {kind, class, word, icon, label, href, rel, title, parts} descriptors, in kind order: the sprint dates first; the issue and asset counts; the branch pair, the tip pair head first as the branch pair, stacked and the relations; the due date and the expired mark of a memo; priority, assignees, reviewers and labels; origin, bot and the fork mark. opts.subject names a reference target and opts.type its type, opts.more is the page a card's "+n" chip opens, opts.issues the member issues of a milestone or sprint card, none at zero, and opts.fork the repository of a fork pull request. Mirrors siteItemChips in site_pages_html.go.
  function itemChips(header, ext, opts) {
    const h = header || {};
    const o = opts || {};
    const type = facetType({ header: h }, ext);
    const chips = [];
    if (type === "sprint" && (h.start || h.end)) chips.push({ kind: "date", label: (h.start || "?") + " → " + (h.end || "?") });
    if (o.issues) chips.push({ kind: "count", icon: "☐", label: o.issues + (o.issues === 1 ? " issue" : " issues") });
    const assets = type === "release" ? releaseAssetLabel(h.artifacts) : "";
    if (assets) chips.push({ kind: "count", icon: TYPE_GLYPH.release, label: assets });
    if (type === "pull-request" && (h.head || h.base)) {
      const parts = [branchPart(h.head, o.fork, false), branchPart(h.base, o.fork, true)];
      chips.push({ kind: "reference", icon: "⎇", label: parts[0].label + " → " + parts[1].label, parts });
    }
    if (type === "pull-request" && (h["base-tip"] || h["head-tip"])) {
      const parts = [tipPart(h["head-tip"], h.head, o.fork, false), tipPart(h["base-tip"], h.base, o.fork, true)];
      chips.push({ kind: "reference", icon: TYPE_GLYPH.commit, label: parts[0].label + " → " + parts[1].label, parts });
    }
    if (h["depends-on"]) {
      const under = GSR.refTarget(h["depends-on"].split(",")[0].trim(), "");
      chips.push(Object.assign({ kind: "reference", icon: TYPE_GLYPH["pull-request"], label: "stacked" }, under ? { href: commitRef(under, "gitmsg/review") } : {}));
    }
    for (const rel of ITEM_REFS) if (h[rel[0]]) chips.push(...relationChips(rel, h[rel[0]], o.subject, o.more, o.type));
    if (h.due) chips.push({ kind: "date", class: "chip-due" + (dueOverdue(h) ? " overdue" : ""), label: "due " + h.due });
    if (type === "memo" && GSR.expired(GSR.labels(h.labels), utcToday())) chips.push({ kind: "date", class: "chip-due overdue", label: "expired" });
    const labels = itemLabels(h);
    const labelName = (l) => (l.scope ? l.scope + "/" + l.value : l.value);
    const emails = (key) => (h[key] || "").split(",").map((s) => s.trim()).filter(Boolean);
    for (const l of labels) if (l.scope === "priority") chips.push({ kind: "facet", class: "chip-priority prio-" + l.value, label: l.value, href: searchHref("label", labelName(l)) });
    for (const a of emails("assignees")) chips.push({ kind: "facet", class: "chip-assignee", icon: "☛", label: assigneeLabel(a), href: searchHref("assignee", a) });
    for (const r of emails("reviewers")) chips.push({ kind: "facet", icon: "✎", label: assigneeLabel(r), href: searchHref("reviewer", r) });
    for (const l of labels) {
      if (l.scope === "priority" || l.scope === "status") continue;
      chips.push({ kind: "facet", class: "chip-label", label: labelName(l), href: searchHref("label", labelName(l)) });
    }
    if (h["origin-platform"] || h["origin-url"] || h["origin-author-name"]) {
      const platform = h["origin-platform"] || "imported", url = h["origin-url"] || "";
      chips.push(Object.assign({ kind: "provenance", class: "chip-origin", icon: "↗", label: platform, title: url || platform }, /^https?:/i.test(url) ? { href: url, rel: "noopener" } : {}));
    }
    if (isBotAuthor(h)) chips.push({ kind: "provenance", class: "chip-bot", icon: "⚙", label: "bot", title: h["origin-author-email"] || "automated author" });
    if (o.fork) chips.push(Object.assign({ kind: "provenance", icon: "⑂", label: "fork", title: o.fork }, /^https:\/\//.test(o.fork) ? { href: o.fork } : {}));
    return chips;
  }

  // mergedHeads lists the merge head and the head tip of each pull request of a review items index whose latest version of windowItems is merged, each on its head branch with the hash of the pull request, "" when its original is not in the window.
  function mergedHeads(idxItems) {
    const merged = [];
    const seen = new Set();
    for (const it of windowItems(idxItems)) {
      const f = it.fields;
      if (it.retracted || GSR.itemType("review", f.type) !== "pull-request" || f.state !== "merged") continue;
      const name = GSR.branchTarget(f.head, "").branch;
      if (!name || name.startsWith("gitmsg/")) continue;
      const first = idxItems[it.versions[0]];
      const prSha = String(first.sha || "").startsWith(it.key) ? first.sha : "";
      for (const short of [f["merge-head"], f["head-tip"]]) {
        if (!short || !/^[0-9a-f]{6,40}$/.test(short) || seen.has(short + " " + name)) continue;
        seen.add(short + " " + name);
        merged.push({ short, name, prSha });
      }
    }
    return merged;
  }

  // windowItems returns the items of GSR.items over the entries of a loaded items index, each with its key; the edits of an original that is not in the window are one item whose oldest edit stands in for the original, so a window that holds only an edit still names its item.
  function windowItems(idxItems) {
    const entries = idxItems.map((e) => resolveEntry({ hash: String(e.sha || ""), authorTime: e.ts || 0 }, parseGitmsg(String(e.header || ""))));
    const out = GSR.items(entries, "").map((it) => Object.assign({ key: entries[it.versions[0]].hash.slice(0, 12) }, it));
    const known = new Set(out.map((it) => it.key));
    const orphans = new Map();
    entries.forEach((e, i) => {
      const target = e.fields && e.fields.edits ? GSR.refTarget(e.fields.edits, "") : "";
      if (target && !known.has(target)) orphans.set(target, (orphans.get(target) || []).concat(i));
    });
    for (const [key, edits] of orphans) {
      const order = edits.slice().sort((a, b) => (GSR.laterVersion(entries[a].time, entries[a].hash, entries[b].time, entries[b].hash) ? 1 : -1));
      const stand = order.map((i, n) => (n ? entries[i] : Object.assign({}, entries[i], { hash: key, fields: Object.assign({}, entries[i].fields, { edits: "" }) })));
      for (const it of GSR.items(stand, "")) out.push(Object.assign({}, it, { key, versions: it.versions.map((v) => order[v]) }));
    }
    return out;
  }

  // indexEntry finds an item's subject and type in the loaded items index of its extension, null when the index is not loaded or holds no entry: the subject of the latest version of windowItems, "" for a retracted item, and the type of its resolved fields.
  function indexEntry(ctx, ext, hash) {
    const idx = ctx && ctx.itemsIndex && ctx.itemsIndex[ext];
    if (!idx || !Array.isArray(idx.items) || !hash) return null;
    if (!idx.subjects || idx.subjects.size !== idx.items.length) {
      const map = new Map();
      for (const it of windowItems(idx.items)) {
        const latest = idx.items[it.versions[it.versions.length - 1]];
        map.set(it.key, { subject: it.retracted ? "" : subjectText(latest.subject || ""), type: it.fields.type || "" });
      }
      idx.subjects = { size: idx.items.length, map };
    }
    return idx.subjects.map.get(hash.slice(0, 12)) || null;
  }

  // indexSubject names an item from the loaded items index of its extension, "" when none names it.
  function indexSubject(ctx, ext, hash) { return (indexEntry(ctx, ext, hash) || {}).subject || ""; }

  // indexType names an item's type from the loaded items index of its extension, "" when none holds it. Mirrors siteRefTypes in site_pages_html.go.
  function indexType(ctx, ext, hash) { return (indexEntry(ctx, ext, hash) || {}).type || ""; }

  // stateCounts tallies items by header state and returns the total with a per-state map.
  function stateCounts(items) {
    const byState = {};
    for (const it of items) { const s = GSR.itemState(it.header && it.header.state); byState[s] = (byState[s] || 0) + 1; }
    return { total: items.length, byState };
  }

  // threadTime returns a comment's chronological sort key, origin time over git author time.
  function threadTime(item) { return item.effectiveTime || (item.commit && item.commit.authorTime) || 0; }

  // groupThread builds the comment tree that the page of an item shows through GSR.threads and GSR.orderThread, from comments with their retracted ones: the live comments whose original names it, each under the comment its reply-to names, siblings oldest first. For a comment it also holds the live comments below it in the thread of its root, with the depth from it; a reply under a retracted reply is at the first level.
  function groupThread(item, comments) {
    const short = item.commit.short, original = isComment(item) ? item.header.original : "";
    // An original of another repository is in no lane, so a placeholder hash stands for it.
    const far = original && !GSR.refTarget(original, "") ? "0".repeat(12) : "";
    const root = far || GSR.refTarget(original, "") || short;
    const others = comments.filter((c) => c.commit.hash.slice(0, 12) !== root);
    if (root !== short && !others.some((c) => c.commit.short === short)) others.push(item);
    // The root is the first entry, so an original that names it finds it.
    const entries = [{ hash: root }].concat(others.map((c) => ({ hash: c.commit.hash, ext: (c.header || {}).ext || "" })));
    const fieldsOf = (c) => (far && (c.header || {}).original === original ? Object.assign({}, c.header, { original: "#commit:" + far }) : c.header || {});
    const all = GSR.threads(entries, [{ versions: [0], fields: {} }].concat(others.map((c, i) => ({ versions: [i + 1], fields: fieldsOf(c) }))), "");
    const page = root === short ? 0 : 1 + others.findIndex((c) => c.commit.short === short);
    const below = (i) => { for (let p = all[i].parent, n = 0; p >= 0 && n < all.length; p = all[p].parent, n++) if (p === page) return true; return false; };
    const mine = all.map((m, i) => i).filter((i) => i > 0 && !others[i - 1].retracted && (all[i].root === page || (page > 0 && all[i].root === 0 && below(i))));
    const at = new Map(mine.map((i, k) => [i, k]));
    const nodes = mine.map((i) => ({ hash: entries[i].hash, time: threadTime(others[i - 1]), parent: at.has(all[i].parent) ? at.get(all[i].parent) : -1 }));
    const tree = mine.map((i) => ({ comment: others[i - 1], depth: 0, replies: [] }));
    const roots = [];
    for (const p of GSR.orderThread(nodes)) {
      tree[p.node].depth = p.depth;
      if (nodes[p.node].parent >= 0) tree[nodes[p.node].parent].replies.push(tree[p.node]);
      else roots.push(tree[p.node]);
    }
    return roots;
  }

  // flattenThread walks a thread node tree depth-first into a flat [{ comment, depth }] list.
  function flattenThread(nodes, out) {
    out = out || [];
    for (const n of nodes) { out.push({ comment: n.comment, depth: n.depth }); flattenThread(n.replies, out); }
    return out;
  }

  // TIMELINE_SPECS lists the data branches the merged timeline walks, with the item-type filter each carries; memo is excluded.
  const TIMELINE_SPECS = [
    { ext: "social", branch: "gitmsg/social", type: null },
    { ext: "pm", branch: "gitmsg/pm", type: null },
    { ext: "review", branch: "gitmsg/review", type: "pull-request" },
    { ext: "release", branch: "gitmsg/release", type: "release" },
  ];

  // TIMELINE_WINDOW caps how many merged items the timeline renders and hydrates per autoscroll step.
  const TIMELINE_WINDOW = 50;

  // timelineTyped applies a spec's optional item-type filter to resolved items.
  function timelineTyped(spec, items) {
    if (!spec.type) return items;
    return items.filter((it) => laneType(it, spec.ext) === spec.type);
  }

  // actionEntry builds the timeline entry of one version of an item that has an action; a review targets its pull request, which pullRequestOf gives from feedbackPullRequests of its lane.
  function actionEntry(pullRequestOf, it, v, ext, branch) {
    const own = Object.assign({}, v.commit.gitmsg || {});
    const review = laneType(it, "review") === "feedback";
    const target = review ? (pullRequestOf(it) || it) : it;
    return {
      commit: v.commit, header: own, content: v.content, rawMessage: v.commit.rawMessage, edited: false, editorName: "",
      author: effectiveAuthor(v.commit, v.commit.gitmsg), effectiveTime: v.effectiveTime, versions: [],
      _ext: ext, _branch: branch, _action: v.action, _target: target, marks: { author: v.marks ? v.marks.own : null },
      _subject: review ? itemSubject(target) : (v.commit.subject || itemSubject(it)),
    };
  }

  // timelineFeed returns the entries of the merged timeline through GSR.timeline over the resolved items of each lane: an item of the type of its lane at its first version, and on the pm and review lanes an action entry for each version with an action.
  function timelineFeed(lanes) {
    const entries = [], items = [], owners = [];
    for (const { spec, items: laneItems } of lanes) {
      let prs = null;
      const pullRequestOf = (it) => (prs = prs || feedbackPullRequests(laneItems)).get(it);
      for (const it of laneItems) {
        const versions = it.versions && it.versions.length ? it.versions : [{ commit: it.commit, action: "" }];
        items.push({ versions: versions.map((_, k) => entries.length + k), actions: versions.map((v) => v.action || ""), fields: it.header || {} });
        for (const v of versions) entries.push(resolveEntry(v.commit, v.commit.gitmsg));
        owners.push({ spec, it, pullRequestOf });
      }
    }
    const out = [];
    for (const e of GSR.timeline(entries, items, "")) {
      const { spec, it, pullRequestOf } = owners[e.item];
      if (e.version === 0 && !e.action) {
        if (timelineTyped(spec, [it]).length) { it._ext = spec.ext; it._branch = spec.branch; out.push(it); }
      } else if (spec.ext === "pm" || spec.ext === "review") {
        out.push(actionEntry(pullRequestOf, it, it.versions[e.version], spec.ext, spec.branch));
      }
    }
    return out;
  }

  // loadTimelineItems builds the merged timeline feed and hydrates every item; the interactive route uses loadTimelineWindow.
  async function loadTimelineItems(ctx) {
    const out = [];
    const [lanes, code] = await Promise.all([
      Promise.all(TIMELINE_SPECS.map(async (spec) => ({ spec, items: await loadExtItems(ctx, spec.ext) }))),
      resolveCodeItems(ctx, WALK_CAP),
    ]);
    out.push(...timelineFeed(lanes));
    for (const it of code.items) { it._ext = "code"; out.push(it); }
    return out.sort(newestFirst);
  }

  // loadNotifyItems returns the newest items of each timeline lane by commit time, up to the timeline window, un-hydrated, with no action entry or code commit; it drops the memos of the mutable keys first, so each call reads the current bucket.
  async function loadNotifyItems(ctx) {
    Object.assign(ctx, { manifest: undefined, manifestText: undefined, itemsIndex: {}, bodyMaps: {}, bodyDocTexts: new Map(), refMisses: new Set(), walks: {} });
    const lanes = await Promise.all(TIMELINE_SPECS.map(async (spec) => {
      // The window is the newest commits, so an item with an older origin date that was just pushed is in it.
      const items = timelineTyped(spec, (await resolveExtItems(ctx, spec.ext, TIMELINE_WINDOW)).items)
        .sort((a, b) => (b.commit.authorTime || 0) - (a.commit.authorTime || 0)).slice(0, TIMELINE_WINDOW);
      for (const it of items) { it._ext = spec.ext; it._branch = spec.branch; }
      return items;
    }));
    return [].concat(...lanes);
  }

  // resolveExtItems returns an ext's resolved items un-hydrated, walking far enough to surface need items or exhaust the branch.
  async function resolveExtItems(ctx, ext, need) {
    const w = await extWalkState(ctx, ext);
    if (!w) return { items: [], more: false };
    return withWalkLock(w, async () => {
      if (w.state.commits.length === 0) await stepExtWalk(ctx, w, WALK_CAP);
      // Progress guard: a step that adds no commits and drains no shard breaks the loop rather than spinning.
      let guardN = w.state.commits.length, guardShards = (w.older || []).length, stall = 0;
      while (!extWalkExhausted(w) && w.state.commits.length < need) {
        await stepExtWalk(ctx, w, WALK_CAP);
        const n = w.state.commits.length, s = (w.older || []).length;
        if (n === guardN && s === guardShards) { if (++stall >= 2) break; } else stall = 0;
        guardN = n; guardShards = s;
      }
      return { items: resolveItems(walkedCommits(w.state)), more: !extWalkExhausted(w) };
    });
  }

  // codeCommitItem wraps a plain commit as a timeline item in the shape resolveItems produces.
  function codeCommitItem(commit, branch) {
    return {
      commit, header: {}, content: commit.content, rawMessage: commit.rawMessage,
      edited: false, editorName: "", author: effectiveAuthor(commit, null),
      effectiveTime: commit.authorTime || 0, versions: [], _code: true, _branch: branch || "",
    };
  }

  // codeMetaCommit converts one code index entry into a body-less commit record carrying its subject, excerpt, branch and parents, hollow until bodies/code fills it.
  function codeMetaCommit(e) {
    return {
      hash: e.sha, short: String(e.sha || "").slice(0, 12), tree: "",
      parents: Array.isArray(e.parents) ? e.parents : [],
      authorName: e.author || "", authorEmail: e.email || "", authorTime: e.ts || 0,
      content: String(e.subject || ""), rawMessage: String(e.subject || ""), excerpt: String(e.excerpt || ""),
      subject: String(e.subject || ""), gitmsg: null, refs: [], _branch: e.branch || "", hollow: true,
    };
  }

  // codeWalkState returns the single resumable walk over every pushed code branch, seeded at all their tips; null on a data-only bucket.
  async function codeWalkState(ctx) {
    const key = "codeTimeline";
    let w = ctx.walks[key];
    if (w) return w;
    const { branches, defaultBranch } = await listBranches(ctx);
    const code = branches.filter((b) => !b.name.startsWith("gitmsg/"));
    const seeds = [];
    const tipBranch = {};
    for (const b of code) {
      const sha = await refTip(ctx, b.ref);
      if (!sha) continue;
      if (!(sha in tipBranch)) tipBranch[sha] = b.name;
      seeds.push(sha);
    }
    if (!seeds.length) return null;
    w = ctx.walks[key] = { state: { visited: new Set(), frontier: seeds.slice(), commits: [], tipBranch, reachedVia: {}, defaultBranch } };
    return w;
  }

  // resolveCodeItems returns plain commits across the code branches as timeline items, from the code index when the bucket carries one.
  async function resolveCodeItems(ctx, need) {
    const indexed = await resolveCodeItemsIndexed(ctx, need);
    if (indexed) return indexed;
    const w = await codeWalkState(ctx);
    if (!w) return { items: [], more: false };
    return withWalkLock(w, async () => {
      if (w.state.commits.length === 0) await graphWalkStep(ctx, w.state, WALK_CAP);
      while (w.state.frontier.length && w.state.commits.length < need) await graphWalkStep(ctx, w.state, WALK_CAP);
      const items = w.state.commits.filter((c) => !c.gitmsg).map((c) => codeCommitItem(c, w.state.reachedVia[c.hash] || w.state.tipBranch[c.hash] || ""));
      return { items, more: w.state.frontier.length > 0 };
    });
  }

  // resolveCodeItemsIndexed sources the timeline's code commits from the code index, or null when the bucket carries none.
  async function resolveCodeItemsIndexed(ctx, need) {
    const w = await codeIndexWalkState(ctx);
    if (!w) return null;
    return withWalkLock(w, async () => {
      let guard = (w.older || []).length, stall = 0;
      while ((w.older && w.older.length) && w.items.length < need) {
        await loadNextCodeShard(ctx, w);
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      const items = w.items.map((c) => codeCommitItem(c, c._branch || ""));
      const more = (w.older && w.older.length > 0) || !w.complete;
      return { items, more };
    });
  }

  // codeIndexWalkState returns the resumable index-backed code walk; hasParents marks a v5 corpus, whose entries carry parent shas.
  async function codeIndexWalkState(ctx) {
    const key = "codeIndex";
    if (ctx.walks[key] !== undefined) return ctx.walks[key];
    let idx = null;
    try { idx = await loadItemsIndex(ctx, "code"); } catch (e) { if (e && e.forbidden) throw e; }
    if (!idx) { ctx.walks[key] = null; return null; }
    const seen = new Set();
    const items = [];
    for (const e of idx.items) { if (!seen.has(e.sha)) { seen.add(e.sha); items.push(codeMetaCommit(e)); } }
    const w = { items, seen, older: idx.olderShards.slice(), complete: idx.complete, hasParents: idx.version >= 5 };
    ctx.walks[key] = w;
    return w;
  }

  // loadNextCodeShard pulls the next-older pending shard onto the index-backed code walk.
  async function loadNextCodeShard(ctx, w) {
    if (!w.older || !w.older.length) return false;
    const keyName = w.older.shift();
    const text = await fetchText(ctx.base, keyName);
    if (!text) return true;
    let doc;
    try { doc = JSON.parse(text); } catch { return true; }
    const entries = (doc && Array.isArray(doc.items)) ? doc.items.slice().reverse() : [];
    for (const e of entries) {
      if (w.seen.has(e.sha)) continue;
      w.seen.add(e.sha);
      w.items.push(codeMetaCommit(e));
    }
    return true;
  }

  // drainCodeIndex loads every pending shard onto the index-backed code walk and returns its commits, one per sha; null without a code index.
  async function drainCodeIndex(ctx) {
    const w = await codeIndexWalkState(ctx);
    if (!w) return null;
    return withWalkLock(w, async () => {
      let guard = (w.older || []).length, stall = 0;
      while (w.older && w.older.length) {
        await loadNextCodeShard(ctx, w);
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      return w.items;
    });
  }

  // codeAncestry drains the code index into a hash to commit Map for ancestry questions; null without a v5 corpus.
  function codeAncestry(ctx) {
    const key = "codeAncestry";
    if (ctx.walks[key] !== undefined) return ctx.walks[key];
    const load = (async () => {
      const w = await codeIndexWalkState(ctx);
      if (!w || !w.hasParents) return null;
      const map = new Map();
      for (const c of await drainCodeIndex(ctx)) map.set(c.hash, c);
      return map;
    })();
    ctx.walks[key] = load;
    return load;
  }

  // indexAncestors collects every ancestor of sha present in an ancestry map; descent stops at parents outside it, so the set is a subset of the truth.
  function indexAncestors(map, sha) {
    const seen = new Set();
    const frontier = sha && map.has(sha) ? [sha] : [];
    while (frontier.length) {
      const h = frontier.pop();
      if (seen.has(h)) continue;
      seen.add(h);
      const c = map.get(h);
      if (c) for (const p of c.parents || []) if (map.has(p) && !seen.has(p)) frontier.push(p);
    }
    return seen;
  }

  // resolveMergeBase returns the merge base from the ancestry index when it covers both endpoints, else from the range walk.
  async function resolveMergeBase(ctx, headSha, baseSha, cap) {
    const map = await codeAncestry(ctx);
    if (map && map.has(headSha) && map.has(baseSha)) {
      const headAnc = indexAncestors(map, headSha);
      const seen = new Set();
      const frontier = [baseSha];
      while (frontier.length) {
        const h = frontier.shift();
        if (!h || seen.has(h)) continue;
        seen.add(h);
        if (headAnc.has(h)) return h;
        const c = map.get(h);
        if (c) for (const p of c.parents || []) frontier.push(p);
      }
      // Fall through: an incomplete corpus can hide the common ancestor even with both endpoints indexed.
    }
    return mergeBase(ctx, headSha, baseSha, cap);
  }

  // indexCompareCommits returns a compare's head-side commits from the ancestry index; null when the index cannot answer.
  async function indexCompareCommits(ctx, baseSha, headSha) {
    const map = await codeAncestry(ctx);
    if (!map || !map.has(headSha) || (baseSha && !map.has(baseSha))) return null;
    const excluded = baseSha ? indexAncestors(map, baseSha) : new Set();
    const out = [];
    const seen = new Set();
    const frontier = [headSha];
    while (frontier.length) {
      const h = frontier.pop();
      if (seen.has(h) || excluded.has(h)) continue;
      seen.add(h);
      const c = map.get(h);
      if (!c) continue;
      out.push(c);
      for (const p of c.parents || []) if (!seen.has(p) && !excluded.has(p)) frontier.push(p);
    }
    out.sort((a, b) => b.authorTime - a.authorTime);
    return out;
  }

  // resolveShortShaFromIndex resolves a short sha to its full sha from the code index; the first newest-first prefix match wins.
  async function resolveShortShaFromIndex(ctx, short) {
    if (!short) return null;
    const w = await codeIndexWalkState(ctx);
    if (!w) return null;
    return withWalkLock(w, async () => {
      const hit = () => (w.items.find((c) => c.hash.startsWith(short)) || {}).hash || null;
      let found = hit();
      let guard = (w.older || []).length, stall = 0;
      while (!found && w.older && w.older.length) {
        await loadNextCodeShard(ctx, w);
        found = hit();
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      return found;
    });
  }

  // COMMITS_PAGE_SIZE is one commits list page's row count and must match the page layer's sitePagesListSize.
  const COMMITS_PAGE_SIZE = 100;

  // SITE_PAGES_KEY is the HTML page layer's manifest, which publishes the commits list's pagination and the file pages.
  const SITE_PAGES_KEY = ".gitsocial/site/pages.json";

  // loadPagesDoc reads the page layer's manifest once per context; null when the layer is off or the read fails.
  function loadPagesDoc(ctx) {
    if (!ctx.pagesDoc) {
      ctx.pagesDoc = fetchText(ctx.base, SITE_PAGES_KEY).then((text) => (text ? JSON.parse(text) : null)).catch(() => null);
    }
    return ctx.pagesDoc;
  }

  // loadFilePages sets ctx.filePages to the file pages of the default branch, {branch, keys} with keys path to page key, once per context; null when pages.json has none for that branch.
  function loadFilePages(ctx) {
    if (!ctx.filePagesLoad) {
      ctx.filePagesLoad = Promise.all([loadPagesDoc(ctx), listBranches(ctx)]).then(([doc, { defaultBranch }]) => {
        const files = doc && doc.files;
        const ok = files && files.files && files.branch === defaultBranch;
        ctx.filePages = ok ? { branch: defaultBranch, keys: Object.fromEntries(Object.entries(files.files).filter(([, rec]) => rec && rec.key).map(([path, rec]) => [path, rec.key])) } : null;
        return ctx.filePages;
      }).catch(() => (ctx.filePages = null));
    }
    return ctx.filePagesLoad;
  }

  // filePageHref returns the URL of the page of a path on a branch, or null at a commit and when ctx.filePages has no page for it.
  function filePageHref(ctx, path, branch, commit) {
    const pages = ctx && ctx.filePages;
    if (commit || !pages || branch !== pages.branch || !Object.prototype.hasOwnProperty.call(pages.keys, path)) return null;
    return ctx.base + pages.keys[path];
  }

  // loadCommitsLayout reads the commits list's published partition from the page manifest; a fast path, with loadCommitsPage deriving it when absent.
  async function loadCommitsLayout(ctx) {
    if (ctx.commitsLayout !== undefined) return ctx.commitsLayout;
    const doc = await loadPagesDoc(ctx);
    const c = doc && doc.commits;
    ctx.commitsLayout = c ? { sealed: Math.max(0, c.sealed | 0), frontier: String(c.frontier || ""), total: Math.max(0, c.total | 0) } : null;
    return ctx.commitsLayout;
  }

  // loadCommitsPage returns one page of the default branch's commit list, page 0 being the mutable head, drained only as deep as that page needs.
  async function loadCommitsPage(ctx, page) {
    const { defaultBranch } = await listBranches(ctx);
    const size = COMMITS_PAGE_SIZE;
    const w = await codeIndexWalkState(ctx);
    if (!w) {
      // Pre-index bucket: the bounded loose walk, which is the head and nothing else.
      const r = await resolveCodeItems(ctx, size);
      const rows = r.items.filter((it) => (it._branch || "") === defaultBranch).map((it) => it.commit).slice(0, size);
      return { branch: defaultBranch, rows, page: 0, sealed: 0, total: rows.length };
    }
    const drain = (enough) => withWalkLock(w, async () => {
      const pick = () => w.items.filter((c) => (c._branch || "") === defaultBranch);
      let rows = pick();
      let guard = (w.older || []).length, stall = 0;
      while (!enough(rows) && w.older && w.older.length) {
        await loadNextCodeShard(ctx, w);
        rows = pick();
        const n = (w.older || []).length;
        if (n === guard) { if (++stall >= 2) break; } else stall = 0;
        guard = n;
      }
      return rows;
    });
    const layout = await loadCommitsLayout(ctx);
    let sealed = layout ? layout.sealed : 0;
    let total = layout ? layout.total : 0;
    const frontier = layout && /^[0-9a-f]{12}$/.test(layout.frontier) ? layout.frontier : "";
    let rows = [], head = -1;
    if (sealed > 0 && frontier) {
      rows = await drain((rs) => rs.some((c) => c.short === frontier));
      head = rows.findIndex((c) => c.short === frontier);
      if (head >= 0 && page > 0) {
        const want = head + (sealed - page + 1) * size;
        rows = await drain((rs) => rs.length >= want);
        head = rows.findIndex((c) => c.short === frontier);
      }
    }
    if (head < 0) {
      rows = await drain(() => false);
      total = rows.length;
      sealed = total > 0 ? Math.floor((total - 1) / size) : 0;
      head = total - sealed * size;
    }
    if (!layout || page > sealed) total = Math.max(total, rows.length);
    if (page > sealed) return { branch: defaultBranch, rows: [], page, sealed, total, missing: page > 0 };
    const from = page > 0 ? head + (sealed - page) * size : 0;
    const to = page > 0 ? from + size : head;
    return { branch: defaultBranch, rows: rows.slice(from, to), page, sealed, total };
  }

  // loadTimelineWindow is the autoscroll-paged merged timeline: merge every branch's metadata, take the newest shown, and hydrate that slice alone in the background; a first window takes rows, rounded up to whole windows.
  // The bodies come from each lane's bodies corpus, with one object read per item the corpus misses; the window is returned the moment the metadata merges and `hydrated` tells the caller when to redraw it.
  async function loadTimelineWindow(ctx, extend, rows) {
    const tl = ctx.timeline || (ctx.timeline = { shown: 0 });
    tl.shown = extend ? tl.shown + TIMELINE_WINDOW : Math.max(1, Math.ceil((rows || 0) / TIMELINE_WINDOW)) * TIMELINE_WINDOW;
    const need = tl.shown;
    let merged = [];
    let more = false;
    // Every lane in parallel: each is an independent chain, and the plain-code lane joins the same batch.
    const [lanes, code] = await Promise.all([
      Promise.all(TIMELINE_SPECS.map(async (spec) => ({ spec, r: await resolveExtItems(ctx, spec.ext, need) }))),
      resolveCodeItems(ctx, need),
    ]);
    more = tl.partial = lanes.some(({ r }) => r.more);
    merged.push(...timelineFeed(lanes.map(({ spec, r }) => ({ spec, items: r.items }))));
    if (code.more) more = true;
    for (const it of code.items) { it._ext = "code"; merged.push(it); }
    merged = merged.sort(newestFirst);
    const windowItems = merged.slice(0, need);
    const hydrated = hydrateItems(ctx, windowItems).catch(() => { /* a body that fails to read leaves its card on the index subject */ });
    return { items: windowItems, truncated: more || merged.length > need, hydrated };
  }

  // completeTimeline loads the rest of the pm index one time for a context, after the interaction counts loaded the social and review indexes, and gives the window of the shown rows again; null when the shown window already has each index in full.
  async function completeTimeline(ctx) {
    if (ctx.timeline && !ctx.timeline.partial) return null;
    ctx.timelineComplete = ctx.timelineComplete || loadInteractionCounts(ctx).then(() => loadExtItemsAll(ctx, "pm"));
    try { await ctx.timelineComplete; } catch (e) { ctx.timelineComplete = null; throw e; }
    return loadTimelineWindow(ctx, false, ctx.timeline ? ctx.timeline.shown : 0);
  }

  // NAV_COUNT_FORMAT shortens a sidebar count past a thousand to one decimal (12.3K), in one locale on every viewer.
  const NAV_COUNT_FORMAT = typeof Intl !== "undefined" ? new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 }) : null;

  // compactCount formats a sidebar count: exact under a thousand, compact above.
  function compactCount(n) {
    return n < 1000 || !NAV_COUNT_FORMAT ? String(n) : NAV_COUNT_FORMAT.format(n);
  }

  // SITE_COUNTS_KEY is the counts document of the push: the open items of each list and the commits of the default branch.
  const SITE_COUNTS_KEY = ".gitsocial/site/counts.json";

  // loadNavCounts returns the sidebar counts by nav key, each from a source the route already pays for or one read of counts.json; a key without a source is absent.
  async function loadNavCounts(ctx) {
    const counted = fetchText(ctx.base, SITE_COUNTS_KEY).then((text) => (text ? JSON.parse(text) : null)).catch(() => null);
    const [{ branches }, tags, read, forks] = await Promise.all([listBranches(ctx), listTags(ctx), counted, loadForkPulls(ctx)]);
    const doc = read && read.v === 1 ? read : null;
    const counts = { branches: branches.length, tags: tags.length };
    if (doc && doc.commits !== undefined) counts.commits = Math.max(0, doc.commits | 0);
    for (const [key, n] of Object.entries((doc && doc.items) || {})) counts[key] = Math.max(0, n | 0);
    if (counts.prs !== undefined) counts.prs += forks.filter((it) => GSR.itemState(it.header && it.header.state) === "open").length;
    return counts;
  }

  // HOME_ROWS is how many root entries the home section shows before its chevron, mirroring the page layer's sitePagesHomeRows.
  const HOME_ROWS = 2;

  // embeddedRefs returns the cross-repo context an item embeds for its own original and reply-to references, each with its section of GSR.refSection.
  function embeddedRefs(commit, header) {
    const out = [];
    const refs = (commit && commit.refs) || [];
    for (const key of ["original", "reply-to"]) {
      const val = header[key];
      if (!val) continue;
      const url = refRepoUrl(val);
      if (!url) continue;
      const match = GSR.refSection(val, refs, "");
      out.push({ key, url, ref: val, author: (match && match.author) || "", email: (match && match.email) || "", time: (match && match.time) || "", type: (match && match.type) || "", quoted: (match && match.quoted) || "" });
    }
    return out;
  }

  // parentQuote returns the excerpt a reply carries of the thing it answers, from its own GitMsg-Ref trailer of GSR.refSection (GITMSG 1.3).
  function parentQuote(item) {
    const h = (item && item.header) || {};
    const refs = (item && item.commit && item.commit.refs) || [];
    for (const key of ["reply-to", "original"]) {
      const val = h[key];
      if (!val) continue;
      const match = GSR.refSection(val, refs, "");
      if (match && match.quoted) {
        return { key, ref: val, quoted: match.quoted, author: match.author || "", email: match.email || "", time: match.time || "", type: match.type || "" };
      }
    }
    return null;
  }

  // ANCESTOR_CAP bounds the same-repo parent chain a commit permalink resolves and renders, as getParentChain of the TUI does.
  const ANCESTOR_CAP = 50;

  // refBranch gives the hint of the GSR.refKey of a commit reference, the branch after its hash, or "" when it carries none or names no commit.
  function refBranch(ref) {
    const key = GSR.refKey(ref, "");
    return key ? key.hint : "";
  }

  // parentRef returns the same-repo ref an item names as its parent, reply-to over original (GITSOCIAL 1.3); null for a cross-repo ref.
  function parentRef(header) {
    for (const key of ["reply-to", "original"]) {
      const val = header && header[key];
      if (val && !refRepoUrl(val)) return val;
    }
    return null;
  }

  // quotedRefFor returns the GitMsg-Ref of a commit that one reference value names, through GSR.refSection.
  function quotedRefFor(commit, ref) { return GSR.refSection(ref, (commit && commit.refs) || [], ""); }

  // findRefItem resolves a commit hash of this repository, or a prefix of it, to its item and data branch; the hint names the branch read first, so resolution is hash-driven.
  async function findRefItem(ctx, hash, hint) {
    const want = String(hash || "").slice(0, 12);
    if (!want) return null;
    const order = COMMIT_VIEW[hint] ? [hint] : [];
    for (const br of Object.keys(COMMIT_VIEW)) if (br !== order[0]) order.push(br);
    for (const br of order) {
      const { item } = await findItemDeep(ctx, COMMIT_VIEW[br].ext, want);
      if (item) return { item, branch: br };
    }
    return null;
  }

  // resolveAncestors resolves an item's same-repo parent chain root-first up to ANCESTOR_CAP parents, reporting the first unresolvable ref; a parent that cannot be found is a { missing, carrier } step, and the chain goes on at the original of the carrier.
  async function resolveAncestors(ctx, item, branch) {
    const chain = [];
    let missing = null, found = 0, carrier = item;
    const seen = new Set([item.commit.short]);
    let ref = parentRef(item.header);
    while (ref && found < ANCESTOR_CAP) {
      const hit = await findRefItem(ctx, GSR.refTarget(ref, ""), refBranch(ref) || branch);
      if (!hit) {
        missing = missing || ref;
        chain.push({ missing: ref, carrier });
        const original = carrier.header && carrier.header.original;
        ref = original && original !== ref && !refRepoUrl(original) ? original : null;
        continue;
      }
      if (seen.has(hit.item.commit.short)) break;
      seen.add(hit.item.commit.short);
      chain.push(hit);
      found++;
      carrier = hit.item;
      ref = parentRef(hit.item.header);
    }
    chain.reverse();
    return { chain, missing };
  }

  // pmSet adapts resolved pm items to the entries and items of GSR: each item one version with its resolved fields and its retracted flag.
  function pmSet(items) {
    return { entries: items.map((it) => ({ hash: (it.commit && it.commit.hash) || "", ext: "pm" })), items: items.map((it, i) => ({ versions: [i], fields: it.header || {}, retracted: !!it.retracted })) };
  }

  // groupPM splits pm items by type and buckets the member issues of each milestone and sprint of GSR.members under its short hash.
  function groupPM(items) {
    const milestones = [], sprints = [], issues = [];
    for (const it of items) {
      const t = laneType(it, "pm");
      if (t === "milestone") milestones.push(it);
      else if (t === "sprint") sprints.push(it);
      else issues.push(it);
    }
    const set = pmSet(items);
    const places = GSR.members(set.entries, set.items, "");
    const bucket = (key) => {
      const map = new Map();
      places.forEach((m, i) => {
        if (m[key] < 0) return;
        const h = items[m[key]].commit.short;
        if (!map.has(h)) map.set(h, []);
        map.get(h).push(items[i]);
      });
      return map;
    };
    return { milestones, sprints, issues, byMilestone: bucket("milestone"), bySprint: bucket("sprint") };
  }

  // pmLinkHeaders maps each resolved pm item to its header with the inverse links of GSR.links, through GSR.linkFields.
  function pmLinkHeaders(items) {
    const set = pmSet(items);
    const out = new Map();
    GSR.links(set.entries, set.items, "").forEach((l, i) => out.set(items[i], GSR.linkFields(items[i].header, l)));
    return out;
  }

  // itemLabels parses an item's labels header into { scope, value } entries, per GITPM 1.2.
  function itemLabels(header) {
    return ((header && header.labels) || "").split(",").map((s) => s.trim()).filter(Boolean).map((l) => {
      const i = l.indexOf("/");
      return i > 0 ? { scope: l.slice(0, i), value: l.slice(i + 1) } : { scope: "", value: l };
    });
  }

  // boardColumnsFrom normalizes a resolved-board config into the column shape buildBoard groups against, else the minimal default.
  function boardColumnsFrom(config) {
    const swimlane = (config && config.defaultSwimlane) || "";
    const fallback = GSR.resolveBoard("", [], "").columns.map((c) => ({ name: c.name, filter: c.filter, wip: 0 }));
    const cols = config && Array.isArray(config.columns) ? config.columns : null;
    if (!cols || !cols.length) return { columns: fallback, defaultSwimlane: swimlane };
    const columns = cols
      .filter((c) => c && c.name && c.filter)
      .map((c) => ({ name: c.name, filter: c.filter, wip: (typeof c.wip === "number" && c.wip > 0) ? c.wip : 0 }));
    return { columns: columns.length ? columns : fallback, defaultSwimlane: swimlane };
  }

  // buildBoard groups resolved issues into the board columns of GSR.boardColumn.
  function buildBoard(issues, config) {
    const board = boardColumnsFrom(config);
    const columns = board.columns.map((c) => ({ name: c.name, filter: c.filter, wip: c.wip || 0, issues: [] }));
    const filters = board.columns.map((c) => c.filter);
    for (const it of issues) {
      let idx = GSR.boardColumn(it.header || {}, filters);
      if (idx < 0 || idx >= columns.length) idx = 0;
      columns[idx].issues.push(it);
    }
    return { columns, defaultSwimlane: board.defaultSwimlane || "" };
  }

  // loadSiteConfig fetches the resolved PM board config once per context; null when the bucket carries none.
  async function loadSiteConfig(ctx) {
    if (ctx.siteConfig !== undefined) return ctx.siteConfig;
    let cfg = null;
    const text = await fetchText(ctx.base, ".gitsocial/site/pm-config.json");
    if (text) { try { cfg = JSON.parse(text); } catch { cfg = null; } }
    ctx.siteConfig = cfg;
    return cfg;
  }

  // loadSiteCustomization fetches the site customization once per context; null when the bucket carries none.
  async function loadSiteCustomization(ctx) {
    if (ctx.siteCustomization !== undefined) return ctx.siteCustomization;
    let cfg = null;
    const text = await fetchText(ctx.base, ".gitsocial/site/site-config.json");
    if (text) { try { const p = JSON.parse(text); if (p && typeof p === "object") cfg = p; } catch { cfg = null; } }
    ctx.siteCustomization = cfg;
    return cfg;
  }

  // HEX_RE mirrors the strict accent validation of the writer (siteHexRe in site_customization.go): #rgb or #rrggbb.
  const HEX_RE = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/;

  // SITE_FAVICON_KEY_RE mirrors validSiteBucketKey (site_customization.go): plain segments, no scheme, no leading slash, no "." or ".." segment.
  const SITE_FAVICON_KEY_RE = /^[A-Za-z0-9._-]+(?:\/[A-Za-z0-9._-]+)*$/;

  // siteFaviconHref resolves site.favicon against base (an absolute URL passes
  // through, a relative key joins onto base, "" when unset or invalid): the
  // browser mirror of NormalizeSiteImage, since site-config.json can be edited directly in the bucket.
  function siteFaviconHref(base, favicon) {
    if (typeof favicon !== "string") return "";
    favicon = favicon.trim();
    if (!favicon || favicon.length > 500) return "";
    if (favicon.includes("://")) {
      try {
        const u = new URL(favicon);
        if (u.protocol === "https:") return favicon;
        if (u.protocol === "http:" && (u.hostname === "localhost" || u.hostname === "127.0.0.1")) return favicon;
      } catch { /* falls through to "" */ }
      return "";
    }
    if (!SITE_FAVICON_KEY_RE.test(favicon) || favicon.split("/").some((s) => s === "." || s === "..")) return "";
    return base + favicon;
  }

  // AVATARS_DIR is the bucket directory of the author pictures, one object per avatar key (AvatarsDir).
  const AVATARS_DIR = ".gitsocial/site/avatars/";

  // avatarKey returns FNV-1a 64 of the UTF-8 bytes of the key of the person of an email (GSR.personKey) as 16 hex digits. Mirrors AvatarKey in site_avatars.go.
  function avatarKey(email) {
    let hash = 0xcbf29ce484222325n;
    for (const b of new TextEncoder().encode(GSR.personKey(email))) hash = ((hash ^ BigInt(b)) * 0x100000001b3n) & 0xffffffffffffffffn;
    return hash.toString(16).padStart(16, "0");
  }

  // loadAvatarManifest fetches the avatar manifest once per context into a set of keys; empty when absent, malformed or at another version.
  async function loadAvatarManifest(ctx) {
    if (ctx.avatarKeys !== undefined) return ctx.avatarKeys;
    let keys = new Set();
    const text = await fetchText(ctx.base, ".gitsocial/site/avatars.json");
    if (text) { try { const m = JSON.parse(text); if (m && m.v === 1 && Array.isArray(m.keys)) keys = new Set(m.keys.filter((k) => typeof k === "string")); } catch { keys = new Set(); } }
    ctx.avatarKeys = keys;
    return keys;
  }

  // SWIMLANE_LABELS names each field for the group-by control (none for "").
  const SWIMLANE_LABELS = { "": "none", priority: "priority", kind: "kind", assignees: "assignees", author: "author" };

  // swimlaneValue returns an issue's lane for a group-by field through GSR.laneValue, its author the label of the display author of its first version.
  function swimlaneValue(item, field) {
    return GSR.laneValue(item.header || {}, { name: item.author || (item.commit && (item.commit.authorName || item.commit.authorEmail)) || "", email: "" }, field);
  }

  // swimlaneOrder returns the lanes of a field over an issue set through GSR.laneOrder.
  function swimlaneOrder(issues, field) {
    return GSR.laneOrder(issues.map((it) => swimlaneValue(it, field)), field);
  }

  // groupBySwimlane buckets a column's issues by lane value, empty lanes included so every column aligns.
  function groupBySwimlane(issues, field, lanes) {
    const map = new Map();
    for (const lane of lanes) map.set(lane, []);
    for (const it of issues) {
      const v = swimlaneValue(it, field);
      if (!map.has(v)) map.set(v, []);
      map.get(v).push(it);
    }
    return map;
  }

  // swimlaneLabel names a lane for display: the ungrouped lane reads "(none)", an assignee lane the first assignee as it is written of its first issue, each other lane its value.
  function swimlaneLabel(value, issues, field) {
    if (value === "") return "(none)";
    const first = field === "assignees" ? (issues || []).find((it) => swimlaneValue(it, field) === value) : null;
    return (first && GSR.labels((first.header || {}).assignees)[0]) || value;
  }

  // buildIssueHierarchy indexes the children of each issue of a resolved issue set through GSR.hierarchy, oldest first.
  function buildIssueHierarchy(issues) {
    const byShort = new Map();
    for (const it of issues) byShort.set(it.commit.short, it);
    const childrenOf = new Map();
    const set = pmSet(issues);
    GSR.hierarchy(set.entries, set.items, "").forEach((n, i) => {
      if (n.parent < 0 || issues[i].retracted) return;
      const key = issues[n.parent].commit.short;
      if (!childrenOf.has(key)) childrenOf.set(key, []);
      childrenOf.get(key).push(issues[i]);
    });
    for (const arr of childrenOf.values()) arr.sort((a, b) => a.effectiveTime - b.effectiveTime);
    return { byShort, childrenOf };
  }

  // pmProgress counts closed against total over an item set.
  function pmProgress(items) {
    let closed = 0;
    for (const it of items) if (GSR.itemState(it.header && it.header.state) === "closed") closed++;
    return { closed, total: items.length };
  }

  // loadInteractionCounts builds the cross-branch comment, repost, quote and review tallies keyed by a target's short hash; cached on ctx.
  async function loadInteractionCounts(ctx) {
    if (ctx.interactionCounts) return ctx.interactionCounts;
    ctx.interactionCounts = await countsFromLanes((ext, withRetracted) => loadExtItemsForCounts(ctx, ext, withRetracted).catch(countsMiss), loadForkPulls(ctx).then(reviewTrusted));
    return ctx.interactionCounts;
  }

  // countsFromLanes loads the social lane with its retracted items, for a reply-to chain that passes through one, and the review lane without, and tallies them with the trusted repositories of reviewTrusted, a value or a promise.
  async function countsFromLanes(load, trusted) {
    const [social, review, set] = await Promise.all([load("social", true), load("review", false), trusted]);
    return interactionTallies(social, review, set);
  }

  // interactionTallies keys the tallies of the resolved social items, a retracted one included with its flag, and of the live review items by the short hash of each target; a verdict counts when GSR.canReview admits it for the trusted repositories.
  function interactionTallies(social, review, trusted) {
    const counts = new Map();
    const bump = (short, key, n) => {
      if (!short || !n) return;
      let r = counts.get(short);
      if (!r) { r = { comments: 0, reposts: 0, quotes: 0, approved: 0, changesRequested: 0 }; counts.set(short, r); }
      r[key] += n;
    };
    // The comments, reposts and quotes are those of GSR.interactionCounts; a target on another branch has no item in the social lane, so an entry of its hash stands in for it.
    const entries = social.map((it) => ({ hash: it.commit.hash, ext: (it.header || {}).ext || "" }));
    const items = social.map((it, i) => ({ versions: [i], fields: it.header || {}, retracted: !!it.retracted }));
    const keys = new Set(entries.map((e) => e.hash.slice(0, 12)));
    for (const it of social) {
      const target = GSR.refTarget((it.header || {}).original, "");
      if (target && !keys.has(target)) { keys.add(target); items.push({ versions: [entries.length], fields: {} }); entries.push({ hash: target }); }
    }
    GSR.interactionCounts(entries, items, "").forEach((c, i) => { for (const key of ["comments", "reposts", "quotes"]) bump(entries[i].hash.slice(0, 12), key, c[key]); });
    // The feedback of each PR through GSR.feedback, so the latest verdict of a reviewer counts once; a feedback that names a pull request of another repository by its URL counts under its hash only when the review lane holds no item of that hash, a fork pull request.
    const feedbackOf = new Map();
    const set = reviewSet(review);
    const prOf = GSR.feedback(set.entries, set.items, "");
    const laneKeys = new Set(set.entries.map((e) => e.hash.slice(0, 12)));
    review.forEach((it, i) => {
      const h = it.header || {};
      if (laneType(it, "review") !== "feedback") return;
      const ref = GSR.pullRequestRef(h["pull-request"]);
      const cut = ref.indexOf("#");
      const named = cut > 0 ? GSR.refTarget(ref, ref.slice(0, cut)) : "";
      const pr = prOf[i] >= 0 ? set.entries[prOf[i]].hash.slice(0, 12) : named && !laneKeys.has(named) ? named : "";
      if (!pr) return;
      bump(pr, "comments", 1);
      // The repository of a pull request of another repository is the trusted identity that its reference names, else the URL as written.
      const repo = prOf[i] >= 0 ? "" : (trusted || []).find((r) => r && GSR.refTarget(ref, r) === named) || ref.slice(0, cut);
      if (!feedbackOf.has(pr)) feedbackOf.set(pr, []);
      feedbackOf.get(pr).push(reviewVerdict(it, repo, trusted));
    });
    for (const [pr, verdicts] of feedbackOf) {
      const r = counts.get(pr);
      for (const v of GSR.latestVerdicts(verdicts, (rv) => rv).values()) { if (v.state === "approved") r.approved++; else r.changesRequested++; }
    }
    return counts;
  }

  // countsMiss reads a failed lane as empty, and lets an abort through so an aborted walk fills no memo.
  function countsMiss(e) {
    if (e && e.aborted) throw e;
    return [];
  }

  // countsFor returns one item's counts from a loaded map, or null.
  function countsFor(counts, short) {
    return (counts && counts.get(short)) || null;
  }

  // ---- In-bucket item search (tier i: over already-walked items) ----

  // SEARCH_GROUPS orders and labels the search groups; the code group searches plain commits at subject level.
  const SEARCH_GROUPS = [
    { ext: "pm", label: "Issues", branch: "gitmsg/pm", type: null },
    { ext: "review", label: "Pull Requests", branch: "gitmsg/review", type: "pull-request" },
    { ext: "social", label: "Posts", branch: "gitmsg/social", type: null },
    { ext: "release", label: "Releases", branch: "gitmsg/release", type: "release" },
    { ext: "memo", label: "Memos", branch: "gitmsg/memo", type: "memo" },
    { ext: "code", label: "Commits", branch: "", type: null },
  ];
  // SEARCH_EXTS is every gitmsg extension branch the search walks; the code lane is fed from the code items index.
  const SEARCH_EXTS = ["social", "pm", "review", "release", "memo"];
  // SEARCH_HEADER_KEYS are the header fields a query is matched against, beyond subject, content and author.
  const SEARCH_HEADER_KEYS = ["labels", "tag", "version", "type", "state", "assignees"];

  // itemSubject returns an item's display subject even before hydration, falling back to the metadata-index subject of the latest version.
  function itemSubject(item) {
    const content = stripLinkRefDefs(item.content || "").trim();
    if (content) { const nl = content.indexOf("\n"); return subjectText(nl < 0 ? content : content.slice(0, nl)); }
    const versions = item.versions || [];
    const latest = versions.length ? versions[versions.length - 1].commit : item.commit;
    return (latest && latest.subject) || "";
  }

  // searchableText returns the two columns that the free words of a query match by GSR.matchWords: the content with the header fields, and the author text.
  function searchableText(item) {
    const parts = [item.content || itemSubject(item)];
    const h = item.header || {};
    for (const k of SEARCH_HEADER_KEYS) if (h[k]) parts.push(h[k]);
    return [parts.join("\n"), authorText(item)];
  }

  // FACET_FIELDS are the pivots the in-bucket search exposes.
  const FACET_FIELDS = ["type", "state", "author", "label"];
  // extDefaultType names the type of an item whose header carries no type: GSR.defaultType for an extension, a commit for the code index.
  function extDefaultType(ext) { return ext === "code" ? "commit" : GSR.defaultType(ext); }
  // TYPE_ALIASES normalizes a typed type: token to the chip vocabulary.
  const TYPE_ALIASES = { pr: "pull-request", prs: "pull-request" };

  // laneType returns the type of an item of an extension lane by GSR.itemType: its header type, else the default type of the extension.
  function laneType(item, ext) { return GSR.itemType(ext, item.header && item.header.type); }

  // facetType returns an item's Type-facet token: the type of laneType, else the default of the code lane, else the extension.
  function facetType(item, ext) { return laneType(item, ext) || extDefaultType(ext) || ext; }

  // BODY_ONLY_TYPES render whole, with no first line promoted to a heading: the replies, and the generated content of a repost.
  const BODY_ONLY_TYPES = { comment: 1, feedback: 1, repost: 1, quote: 1 };

  // isBodyOnly reports whether an item renders whole rather than as subject plus body, mirroring site_pages_html.go sitePageBodyOnly.
  function isBodyOnly(item, ext) { return !!BODY_ONLY_TYPES[facetType(item, ext)]; }
  // isComment tells if an item is a social comment.
  function isComment(item) { return (item.header || {}).ext === "social" && laneType(item, "social") === "comment"; }
  // hasItemPage reports whether the push writes a page for an item of the extension, a root of buildSitePageThreads: a social comment that names what it answers, a feedback, a release or memo message of another type and a fork pull request have none.
  function hasItemPage(item, ext) {
    if (item.fork) return false;
    const h = item.header || {}, type = laneType(item, ext);
    if (ext === "social" && type === "comment") return !h.original && !h["reply-to"];
    if (ext === "review" && type === "feedback") return false;
    return (ext !== "release" && ext !== "memo") || type === ext;
  }
  // facetState returns an item's State-facet value, or "" for a stateless extension.
  function facetState(item, ext) { return (ext === "pm" || ext === "review") ? GSR.itemState(item.header && item.header.state) : ""; }
  // itemLabelStrings returns an item's raw label strings (Label-facet values).
  function itemLabelStrings(item) { return GSR.labels(item.header && item.header.labels); }
  // authorText is the text that author: and @ match, the author column of the cache index: the shown name, a space and the shown email.
  function authorText(item) {
    const shown = GSR.displayAuthor(resolveEntry(item.commit, item.header));
    return shown.name + " " + shown.email;
  }

  // TYPE_GLYPH maps a gitmsg item type to the TUI's compact leading glyph; issues vary by state and resolve in typeGlyph.
  const TYPE_GLYPH = { post: "•", comment: "↩", repost: "↻", quote: "↻", milestone: "◇", sprint: "◷", "pull-request": "△", feedback: "↩", release: "⏏", memo: "☞", commit: "•" };

  // STATE_GLYPH gives a merged pull request and a done milestone their filled shape, and a sprint one shape per state: the quadrant turns as the sprint runs. Mirrors sitePageGlyph in site_pages_html.go.
  const STATE_GLYPH = { "pull-request": { merged: "▲", closed: "▽" }, milestone: { closed: "◆", canceled: "◆" }, sprint: { active: "◶", completed: "◵", canceled: "⊘" } };

  // typeGlyph returns an item's leading type glyph, or "" when the type is unknown; an issue, a milestone and a sprint vary by state.
  function typeGlyph(item, ext) {
    const h = item.header || {};
    const t = facetType(item, h.ext || ext);
    const state = GSR.isCanceled(h.state) ? "canceled" : h.state;
    if (t === "issue") return state === "canceled" ? "☒" : (state === "closed" || state === "completed") ? "☑" : "☐";
    const byState = STATE_GLYPH[t];
    return (byState && byState[state]) || TYPE_GLYPH[t] || "";
  }

  // COMMIT_HASH_RE recognizes a bare commit-hash token, which the app searches as a hash prefix.
  const COMMIT_HASH_RE = /^[0-9a-fA-F]{7,40}$/;

  // dayStart returns the unix seconds of the start of the UTC day of a date of GSR.parseSearch, null for none.
  function dayStart(date) {
    return date ? GSR.parseTime(date + "T00:00:00Z") : null;
  }

  // EMAIL_FACETS are the typed filters that match a part of an email in a header field, without case, as core/search does.
  const EMAIL_FACETS = { assignee: "assignees", reviewer: "reviewers" };

  // matchesEmailFacets reports whether an item carries a typed assignee or reviewer as a part of its field; an empty selection matches all.
  function matchesEmailFacets(item, typed) {
    const h = item.header || {};
    return Object.keys(EMAIL_FACETS).every((facet) => !typed[facet].length || typed[facet].some((v) => (h[EMAIL_FACETS[facet]] || "").toLowerCase().indexOf(v) !== -1));
  }

  // SEARCH_APP_KEYS are the filter keys of GSR.parseSearch that the app applies; repo and list are text, as the app does not read them.
  const SEARCH_APP_KEYS = { type: 1, state: 1, author: 1, label: 1, assignee: 1, reviewer: 1, hash: 1, after: 1, before: 1, "@": 1 };

  // searchFilters reads a raw query through GSR.parseSearch into free text, typed facet selections, hash prefixes and the date bounds, each the start of its UTC day: a bare 7 to 40 hex token is a hash prefix.
  function searchFilters(query) {
    const q = GSR.parseSearch(query);
    const typed = { type: [], state: [], author: [], label: [], assignee: [], reviewer: [] };
    const hashes = [], text = [];
    for (const t of q.tokens) {
      const v = t.value.toLowerCase();
      if (!SEARCH_APP_KEYS[t.key]) text.push(t.text);
      else if (t.key === "type") typed.type.push(TYPE_ALIASES[v] || v);
      else if (t.key === "hash") hashes.push(v);
      else if (t.key === "@") typed.author.push(v);
      else if (typed[t.key]) typed[t.key].push(v);
    }
    const terms = text.filter((tok) => {
      if (COMMIT_HASH_RE.test(tok)) { hashes.push(tok.toLowerCase()); return false; }
      return true;
    }).join(" ");
    return { terms: terms.toLowerCase(), typed, hashes, dateFrom: dayStart(q.after), dateTo: dayStart(q.before) };
  }

  // itemMatchesHash reports whether an item's commit hash matches any of the query's prefixes.
  function itemMatchesHash(item, hashes) {
    const full = ((item.commit && item.commit.hash) || "").toLowerCase();
    const short = ((item.commit && item.commit.short) || "").toLowerCase();
    return hashes.some((h) => full.startsWith(h) || short.startsWith(h));
  }

  // itemFacetValues returns an item's value or values for one facet field.
  function itemFacetValues(item, ext, field) {
    if (field === "label") return itemLabelStrings(item);
    if (field === "author") return [item.author || ""];
    return [field === "type" ? facetType(item, ext) : facetState(item, ext)];
  }

  // matchesFacet reports whether an item satisfies one field's selection; an empty selection matches all.
  function matchesFacet(item, ext, field, chip, typed) {
    if (!chip.size && !typed.length) return true;
    if (field === "author") {
      if (chip.has(item.author)) return true;
      const text = [authorText(item)];
      return typed.some((a) => GSR.matchWords(a, text));
    }
    // A typed state matches each spelling of the canceled state (GSR.isCanceled).
    const key = (v) => (field === "state" && GSR.isCanceled(v) ? "canceled" : String(v).toLowerCase());
    return itemFacetValues(item, ext, field).some((v) => chip.has(v) || typed.some((t) => key(t) === key(v)));
  }

  // facetSelected marks a chip active when its value is in the clicked set or is picked out by a typed token.
  function facetSelected(field, value, chip, typed) {
    if (chip.has(value)) return true;
    if (field === "author") return typed.some((a) => GSR.matchWords(a, [value]));
    return typed.indexOf(String(value).toLowerCase()) !== -1;
  }

  // searchRelevance ranks a matched item: a hash-prefix hit first, then a subject that the words match (GSR.matchWords), then a body-only match.
  function searchRelevance(item, terms, hashes) {
    if (hashes.length && itemMatchesHash(item, hashes)) return 2;
    if (terms && GSR.matchWords(terms, [itemSubject(item)])) return 1;
    return 0;
  }

  // searchItemsFaceted runs the in-bucket search with faceting: grouped hits, a flat recency lane, and per-field facet counts.
  function searchItemsFaceted(query, perExt, filters) {
    const f = filters || {};
    const chip = { type: f.type || new Set(), state: f.state || new Set(), author: f.author || new Set(), label: f.label || new Set() };
    const { terms, typed, hashes, dateFrom, dateTo } = searchFilters(query);
    const active = !!terms || hashes.length > 0 || dateFrom !== null || dateTo !== null || FACET_FIELDS.some((k) => typed[k].length || chip[k].size) || Object.keys(EMAIL_FACETS).some((k) => typed[k].length);
    if (!active) return { query: "", terms: "", total: 0, groups: [], facets: {} };
    // Flatten the corpus once, pre-filtered by the terms, hash prefixes, date bounds, email facets and the group's own type guard.
    const pool = [];
    for (const spec of SEARCH_GROUPS) {
      for (const it of (perExt[spec.ext] || [])) {
        if (spec.type && laneType(it, spec.ext) !== spec.type) continue;
        if (terms && !GSR.matchWords(terms, searchableText(it))) continue;
        if (hashes.length && !itemMatchesHash(it, hashes)) continue;
        if (!matchesEmailFacets(it, typed)) continue;
        if (dateFrom !== null || dateTo !== null) {
          const t = it.effectiveTime || (it.commit && it.commit.authorTime) || 0;
          if (dateFrom !== null && t < dateFrom) continue;
          if (dateTo !== null && t > dateTo) continue;
        }
        pool.push({ it, ext: spec.ext, spec });
      }
    }
    const passes = (row, skip) => FACET_FIELDS.every((fld) => fld === skip || matchesFacet(row.it, row.ext, fld, chip[fld], typed[fld]));
    const byExt = new Map();
    const flat = [];
    let total = 0;
    for (const row of pool) {
      if (!passes(row, null)) continue;
      let g = byExt.get(row.spec.ext);
      if (!g) { g = { ext: row.spec.ext, label: row.spec.label, branch: row.spec.branch, count: 0, items: [] }; byExt.set(row.spec.ext, g); }
      g.items.push(row.it); g.count++; total++;
      flat.push({ item: row.it, group: g });
    }
    // The flat lane is the default presentation: relevance rank first, then recency across all groups.
    const rank = new Map(flat.map((f) => [f.item, searchRelevance(f.item, terms, hashes)]));
    flat.sort((a, b) => (rank.get(b.item) - rank.get(a.item)) || newestFirst(a.item, b.item));
    const groups = [];
    // Within a group, rank by relevance, then recency.
    for (const spec of SEARCH_GROUPS) {
      const g = byExt.get(spec.ext);
      if (!g) continue;
      g.items.sort((a, b) => (rank.get(b) - rank.get(a)) || newestFirst(a, b));
      groups.push(g);
    }
    // Per-field counts over items passing terms + every OTHER active field.
    const facets = {};
    for (const fld of FACET_FIELDS) {
      const counts = new Map();
      for (const row of pool) {
        if (!passes(row, fld)) continue;
        for (const v of itemFacetValues(row.it, row.ext, fld)) { if (v) counts.set(v, (counts.get(v) || 0) + 1); }
      }
      facets[fld] = Array.from(counts, ([value, count]) => ({ value, count, selected: facetSelected(fld, value, chip[fld], typed[fld]) }))
        .sort((a, b) => b.count - a.count || (a.value < b.value ? -1 : 1));
    }
    return { query: (query || "").trim().toLowerCase(), terms, total, groups, flat, facets };
  }

  // searchItems is the facet-free entry point the DOM-free unit tests use.
  function searchItems(query, perExt) {
    const r = searchItemsFaceted(query, perExt, null);
    return { query: r.query, total: r.total, groups: r.groups };
  }

  // loadBodyIndex fetches an extension's bodies corpus once per context; the one artifact carrying message bodies, so it loads on request.
  async function loadBodyIndex(ctx, ext) {
    if (!ctx.bodyIndex) ctx.bodyIndex = {};
    if (ctx.bodyIndex[ext] !== undefined) return ctx.bodyIndex[ext];
    let idx = null;
    try {
      idx = await loadBodyIndexSharded(ctx, ext);
    } catch (e) { if (e && e.forbidden) throw e; }
    ctx.bodyIndex[ext] = idx;
    return idx;
  }

  // loadBodyIndexSharded assembles the sharded corpus newest-first; null when the manifest is absent or an older version.
  async function loadBodyIndexSharded(ctx, ext) {
    const dir = ".gitsocial/site/bodies/" + ext + "/";
    const mtext = await bodyDocText(ctx, dir + "manifest.json");
    if (!mtext) return null;
    let m;
    try { m = JSON.parse(mtext); } catch { return null; }
    if (!m || m.version !== 4 || !/^[0-9a-f]{40}$/.test(m.tip || "") || !Array.isArray(m.shards)) return null;
    const keys = m.shards.map((s) => dir + s.key).concat([dir + "head.json"]);
    const texts = await Promise.all(keys.map((k) => bodyDocText(ctx, k)));
    const items = [];
    for (const t of texts) {
      if (!t) continue;
      let doc;
      try { doc = JSON.parse(t); } catch { continue; }
      if (doc && Array.isArray(doc.items)) for (const it of doc.items) items.push(it);
    }
    items.reverse();
    return { version: 4, tip: m.tip, items };
  }

  // buildSearchCorpus assembles the per-extension search sets: a light metadata tier by default, full message text on request.
  async function buildSearchCorpus(ctx, extend, full, searchOlder, onLane) {
    const perExt = {};
    let truncated = false, light = false, hasOlder = false, partial = false;
    // Fallback window cursor for an ext with neither bodies nor an index-backed walk.
    if (!ctx.searchNeed) ctx.searchNeed = WALK_CAP;
    else if (extend) ctx.searchNeed += WALK_CAP;
    const laneTotal = SEARCH_EXTS.length + 1;
    let laneDone = 0;
    // note reports one lane's completion; perExt grows in place, so the caller can render lanes as they resolve.
    const note = () => { laneDone++; if (onLane) { try { onLane(perExt, laneDone, laneTotal); } catch (_) { /* render-side */ } } };
    const walkLane = async (ext) => {
      if (full) {
        const bodies = await loadBodyIndex(ctx, ext);
        if (bodies) { perExt[ext] = resolveItems(bodies.items.map(indexCommit)); return; }
      }
      // Light search covers resident metadata; older shards stay a pending opt-in, and an incomplete manifest covers the bootstrapped prefix alone.
      const idx = await loadItemsIndex(ctx, ext);
      if (idx && searchOlder && !idx.allResident) await loadOlderItemShards(ctx, ext);
      const w = await extWalkState(ctx, ext);
      if (w && extWalkExhausted(w)) {
        perExt[ext] = resolveItems(walkedCommits(w.state));
        if (perExt[ext].some((it) => it.commit.hollow)) light = true;
        if (w.older && w.older.length) hasOlder = true;
        if (idx && idx.complete === false) partial = true;
        return;
      }
      // Metadata-only fallback: no body hydration here, since matching runs on the metadata tier either way.
      const r = await resolveExtItems(ctx, ext, ctx.searchNeed);
      perExt[ext] = r.items;
      if (r.items.some((it) => it.commit.hollow)) light = true;
      if (r.more) truncated = true;
    };
    // The review lane adds the fork pull requests as resident metadata, matched by subject alone.
    const extLane = async (ext) => {
      await walkLane(ext);
      if (ext === "review") perExt.review = (perExt.review || []).concat(await loadForkPulls(ctx));
    };
    // Plain code commits join at subject level from the code index; the code corpus carries no bodies, so the full tier leaves them as they are.
    const codeLane = async () => {
      const cw = await codeIndexWalkState(ctx);
      if (!cw) return;
      await withWalkLock(cw, async () => {
        if (searchOlder) {
          let guard = (cw.older || []).length, stall = 0;
          while (cw.older && cw.older.length) {
            await loadNextCodeShard(ctx, cw);
            const n = (cw.older || []).length;
            if (n === guard) { if (++stall >= 2) break; } else stall = 0;
            guard = n;
          }
        }
        perExt.code = cw.items.map((c) => codeCommitItem(c, c._branch || ""));
      });
      if (perExt.code.length && !full) light = true;
      if (cw.older && cw.older.length) hasOlder = true;
      if (!cw.complete) partial = true;
    };
    // Every lane in parallel: each is an independent per-ext chain.
    await Promise.all(SEARCH_EXTS.map((ext) => extLane(ext).then(note)).concat([codeLane().then(note)]));
    ctx.searchCorpus = { perExt, truncated, light, hasOlder, partial, full: !!full, older: !!searchOlder };
    return ctx.searchCorpus;
  }

  // loadSearchWindow returns the in-bucket search corpus; fullness and older coverage are sticky, and onLane fires as each lane resolves.
  async function loadSearchWindow(ctx, extend, full, searchOlder, onLane) {
    const cached = ctx.searchCorpus;
    const wantFull = !!full || !!(cached && cached.full);
    const wantOlder = !!searchOlder || !!(cached && cached.older);
    if (cached && cached.full === wantFull && cached.older === wantOlder && !(extend && cached.truncated)) return cached;
    return buildSearchCorpus(ctx, extend, wantFull, wantOlder, onLane);
  }

  // fullSearchBytes sums the compressed size of every extension's bodies corpus, from the loaded index manifests.
  async function fullSearchBytes(ctx) {
    let total = 0;
    const idxes = await Promise.all(SEARCH_EXTS.map((ext) => loadItemsIndex(ctx, ext)));
    for (const idx of idxes) if (idx && idx.bodiesBytes) total += idx.bodiesBytes;
    return total;
  }

  // ---- Review feedback (DOM-free, testable) ----

  // feedbackAnchorKey returns the diff-line key a feedback anchors to through GSR.anchor, or null.
  function feedbackAnchorKey(header) {
    return GSR.anchor(header).key || null;
  }

  // feedbackVerdict returns a feedback's review verdict through GSR.isVerdict, "" for a plain comment.
  function feedbackVerdict(header) {
    const state = (header && header["review-state"]) || "";
    return GSR.isVerdict(state) ? state : "";
  }

  // feedbackAnchorLabel returns a feedback's "file:line" chip label through GSR.anchor, "" when it names no file.
  function feedbackAnchorLabel(header) {
    return GSR.anchor(header).label;
  }

  // hunkLineKeys returns the anchor keys a rendered diff line answers to through GSR.diffLineKeys; a context line answers to both.
  function hunkLineKeys(l) {
    return GSR.diffLineKeys(l.oldN || 0, l.newN || 0);
  }

  // anchorFeedback partitions a file's feedback into the keys of rendered hunk lines and an offscreen list.
  function anchorFeedback(fbList, hunks) {
    const present = new Set();
    for (const h of hunks || []) for (const l of h.lines) for (const k of hunkLineKeys(l)) present.add(k);
    const byKey = new Map();
    const offscreen = [];
    for (const fb of fbList) {
      const key = feedbackAnchorKey(fb.header);
      if (key && present.has(key)) {
        if (!byKey.has(key)) byKey.set(key, []);
        byKey.get(key).push(fb);
      } else offscreen.push(fb);
    }
    return { byKey, offscreen };
  }

  // reviewSet adapts resolved review items to the entries and the items of GSR.feedback, each item its own version.
  function reviewSet(reviewItems) {
    return {
      entries: reviewItems.map((it) => ({ hash: (it.commit && it.commit.hash) || "", ext: (it.header || {}).ext || "review", fields: it.header || {} })),
      items: reviewItems.map((it, i) => ({ versions: [i], fields: it.header || {}, retracted: !!it.retracted })),
    };
  }

  // prFeedback selects the feedback of a pull request through GSR.feedback, read in the repository of a fork pull request, splitting the file-anchored from the rest.
  function prFeedback(reviewItems, pr) {
    const at = reviewItems.findIndex((it) => it.commit && pr.commit && it.commit.hash === pr.commit.hash);
    const list = at >= 0 ? reviewItems : reviewItems.concat([pr]);
    const { entries, items } = reviewSet(list);
    const of = GSR.feedback(entries, items, (pr.fork && pr.fork.repo) || "");
    const index = at >= 0 ? at : list.length - 1;
    const all = list.filter((_, i) => of[i] === index);
    const file = all.filter((i) => i.header.file);
    const nonFile = all.filter((i) => !i.header.file);
    return { all, file, nonFile };
  }

  // feedbackPullRequests maps each review item to the pull request it is a feedback of through GSR.feedback, null for none.
  function feedbackPullRequests(reviewItems) {
    const { entries, items } = reviewSet(reviewItems);
    const of = GSR.feedback(entries, items, "");
    return new Map(reviewItems.map((it, i) => [it, of[i] >= 0 ? reviewItems[of[i]] : null]));
  }

  // feedbackPullRequest returns the pull request of a feedback among review items through GSR.feedback, or null.
  function feedbackPullRequest(reviewItems, fb) {
    return feedbackPullRequests(reviewItems.includes(fb) ? reviewItems : reviewItems.concat([fb])).get(fb);
  }

  // reviewTrusted returns the repositories that GSR.canReview trusts on the site: its own, "" as GSR.feedback names it, and the fork of each pull request of the fork area, which a push writes for the registered forks alone.
  function reviewTrusted(forkPulls) {
    return [""].concat((forkPulls || []).map((it) => it.fork.repo));
  }

  // reviewVerdict reads the reviewer email, review state, time and hash of a review item of the site for GSR.latestVerdicts; a review that GSR.canReview does not admit for a pull request of prRepo has no state.
  function reviewVerdict(it, prRepo, trusted) {
    const state = GSR.canReview("", prRepo || "", trusted) ? (it.header && it.header["review-state"]) || "" : "";
    return { email: effectiveAuthorEmail(it.commit, it.header), state, time: it.effectiveTime || (it.commit && it.commit.authorTime) || 0, hash: (it.commit && it.commit.hash) || "" };
  }

  // reviewSummary adapts the feedback of a pull request of prRepo to GSR.reviewSummary with the trusted repositories of reviewTrusted, and names each reviewer chip by the display author of its latest feedback.
  function reviewSummary(feedbackItems, reviewers, prRepo, trusted) {
    const declared = typeof reviewers === "string" ? reviewers.split(",") : (reviewers || []);
    const s = GSR.reviewSummary(feedbackItems.map((it) => reviewVerdict(it, prRepo, trusted)), declared);
    const names = new Map();
    for (const it of feedbackItems) names.set(GSR.personKey(effectiveAuthorEmail(it.commit, it.header)), effectiveAuthor(it.commit, it.header));
    return Object.assign({}, s, { reviewers: s.reviewers.map((r) => Object.assign({ name: names.get(r.email) || r.email }, r)) });
  }

  // isBinary detects binary content: a NUL byte within the first 8000 bytes.
  function isBinary(bytes) {
    const n = Math.min(bytes.length, 8000);
    for (let i = 0; i < n; i++) if (bytes[i] === 0) return true;
    return false;
  }

  // LFS_POINTER_PREFIX is a Git LFS pointer's first line; mirrors lfsPointerPrefix in core/git/lfs.go.
  const LFS_POINTER_PREFIX = "version https://git-lfs.github.com/spec/v1\n";

  // isLFSPointer reports whether a blob opens with the Git LFS pointer line. Mirrors IsLFSPointer in core/git/lfs.go.
  function isLFSPointer(bytes) {
    if (!bytes || bytes.length < LFS_POINTER_PREFIX.length) return false;
    for (let i = 0; i < LFS_POINTER_PREFIX.length; i++) if (bytes[i] !== LFS_POINTER_PREFIX.charCodeAt(i)) return false;
    return true;
  }

  // ---- Lists (per-element refs; discovery/parsing is DOM-free, testable) ----

  // enumerateLists groups the list refs of a manifest by GSR.stateRef into one descriptor for each list, by ext and then name in the order of the code points; a list has its descriptor whether or not it is live.
  function enumerateLists(manifest) {
    if (!manifest) return [];
    const byKey = new Map();
    for (const ref of Object.keys(manifest)) {
      const p = GSR.stateRef(ref);
      if (p.kind !== "list" && p.kind !== "member") continue;
      const key = p.ext + "\x00" + p.list;
      if (!byKey.has(key)) byKey.set(key, { ext: p.ext, name: p.list, id: p.ext + "/" + p.list, metaRef: "", itemRefs: [] });
      const rec = byKey.get(key);
      if (p.kind === "list") rec.metaRef = ref;
      else rec.itemRefs.push(ref);
    }
    return Array.from(byKey.values()).sort((a, b) => GSR.compareStrings(a.ext, b.ext) || GSR.compareStrings(a.name, b.name));
  }

  // stateTipMessage reads the message of the tip of a state ref; "" when the ref or its commit is absent, which GSR reads as a tombstone.
  async function stateTipMessage(ctx, ref, sha) {
    const tip = sha || await refTip(ctx, ref);
    if (!tip) return "";
    const obj = await getStateObject(ctx, tip);
    return obj && obj.type === "commit" ? parseCommit(tip, obj.body).content : "";
  }

  // loadList resolves a list descriptor through GSR.lists: its metadata and its live members, null when the list is not live; the members are read only for a live list.
  async function loadList(ctx, list) {
    if (!list.metaRef) return null;
    const meta = { ref: list.metaRef, message: await stateTipMessage(ctx, list.metaRef) };
    if (!GSR.lists([meta]).length) return null;
    const tips = [meta];
    let i = 0;
    const worker = async () => {
      while (i < list.itemRefs.length) {
        const ref = list.itemRefs[i++];
        tips.push({ ref, message: await stateTipMessage(ctx, ref) });
      }
    };
    await Promise.all(Array.from({ length: Math.min(HYDRATE_CONCURRENCY, list.itemRefs.length) }, worker));
    return GSR.lists(tips)[0] || null;
  }

  // listMemberRef classifies a member ref string as local to this bucket or foreign.
  function listMemberRef(memberRef) {
    const url = refRepoUrl(memberRef);
    return { repoUrl: url, ref: memberRef || "", local: !url };
  }

  // jsonCommitMessage JSON-parses a commit message that is pure JSON, returning the object or null.
  function jsonCommitMessage(msg) {
    try { const v = JSON.parse((msg || "").trim()); return (v && typeof v === "object") ? v : null; } catch { return null; }
  }

  // loadListsSummary returns every list in the bucket that is not deleted, with its metadata and live member count.
  async function loadListsSummary(ctx) {
    const lists = enumerateLists(await manifestFor(ctx));
    const out = [];
    for (const l of lists) {
      const live = await loadList(ctx, l);
      if (live) out.push({ ext: l.ext, name: l.name, id: l.id, meta: live.meta, count: live.members.length });
    }
    return out;
  }

  // loadListDetail resolves one list by id with its live members; null when no such list exists or it is deleted.
  async function loadListDetail(ctx, id) {
    const l = enumerateLists(await manifestFor(ctx)).find((x) => x.id === id);
    const live = l && await loadList(ctx, l);
    if (!live) return null;
    return { ext: l.ext, name: l.name, id: l.id, meta: live.meta, members: live.members };
  }

  // loadExtConfig resolves an extension's config ref into its JSON object; null when the ref is absent or unparseable.
  async function loadExtConfig(ctx, ext) {
    const sha = await refTip(ctx, "refs/gitmsg/" + ext + "/config");
    if (!sha) return null;
    const obj = await getStateObject(ctx, sha);
    if (!obj || obj.type !== "commit") return null;
    return jsonCommitMessage(parseCommit(sha, obj.body).content);
  }

  // ---- Forks (refs/gitmsg/core/forks/<urlHash>, per-element refs) ----

  // forkRefNames returns the fork ref names of GSR.stateRef in a manifest with a sha, in the order of the code points; the browser's only fork-ref discovery.
  function forkRefNames(manifest) {
    if (!manifest) return [];
    return Object.keys(manifest)
      .filter((r) => GSR.stateRef(r).kind === "fork" && /^[0-9a-f]{40}$/.test(manifest[r] || ""))
      .sort(GSR.compareStrings);
  }

  // loadForks reads the fork refs in name order until limit forks are live or failed; complete is true when every ref was read, a partial result carries a failed count, and a 403 rejects whole.
  async function loadForks(ctx, limit) {
    const manifest = await manifestFor(ctx);
    const refs = forkRefNames(manifest);
    const cap = limit == null ? Infinity : limit;
    const tips = [], times = new Map();
    let i = 0, live = 0, failed = 0, pending = 0;
    const worker = async () => {
      while (i < refs.length && live + pending + failed < cap) {
        const k = i++, ref = refs[k], sha = manifest[ref];
        pending++;
        let obj = null;
        try { obj = await getStateObject(ctx, sha); } catch (e) { if (e && e.forbidden) throw e; failed++; continue; } finally { pending--; }
        if (!obj || obj.type !== "commit") continue;
        const c = parseCommit(sha, obj.body);
        tips[k] = { ref, message: c.content };
        times.set(ref, c.authorTime || 0);
        if (GSR.forks([tips[k]]).length) live++;
      }
    };
    await Promise.all(Array.from({ length: Math.min(HYDRATE_CONCURRENCY, cap, refs.length) }, worker));
    // GSR.forks keeps the first address of an identity in the order of the refs; the view lists the forks newest first.
    const read = tips.filter(Boolean);
    const timeOf = new Map(read.map((t) => [GSR.forks([t])[0], times.get(t.ref)]));
    const out = GSR.forks(read).map((url) => ({ url, time: timeOf.get(url) || 0 }));
    out.sort((a, b) => (b.time - a.time) || GSR.compareStrings(a.url, b.url));
    out.failed = failed;
    out.complete = i >= refs.length;
    return out;
  }

  // ---- Fork pull requests (.gitsocial/forks/, the open pull requests of registered forks) ----

  // FORK_MANIFEST_KEY is the fork area's manifest: one entry per commit of each listed pull request.
  const FORK_MANIFEST_KEY = ".gitsocial/forks/manifest.json";

  // forkPullItems turns a version 1 fork manifest into resolved items, the fork fields of the canonical entry under fork, each entry with the check that it carries for its own commit on the UTC day today; another version gives none.
  function forkPullItems(doc, today) {
    if (!doc || doc.version !== 1 || !Array.isArray(doc.items)) return [];
    const entries = new Map(doc.items.filter((e) => e && /^[0-9a-f]{40}$/.test(e.sha || "")).map((e) => [e.sha, e]));
    const day = today || utcDay(Date.now());
    const checkOf = (hash) => (entries.has(hash) ? validCheck(entries.get(hash).check, day) : null);
    const items = resolveItems(Array.from(entries.values(), metaCommit).sort((a, b) => b.authorTime - a.authorTime), false, checkOf);
    for (const it of items) {
      const e = entries.get(it.commit.hash);
      it.fork = { repo: String(e.repo || ""), head: String(e.head || ""), pack: String(e.pack || ""), packBytes: e.packBytes || 0, pending: !!e.pending, tooLarge: !!e.tooLarge };
    }
    return items;
  }

  // loadForkPulls reads the fork manifest once per context; an absent, forbidden or unreadable manifest reads as no fork pull requests.
  function loadForkPulls(ctx) {
    const key = "forkPulls";
    if (ctx.walks[key] === undefined) {
      ctx.walks[key] = fetchText(ctx.base, FORK_MANIFEST_KEY).then((text) => forkPullItems(text ? JSON.parse(text) : null)).catch(() => []);
    }
    return ctx.walks[key];
  }

  // findForkPull returns the fork pull request whose canonical commit matches a route hash, or null.
  async function findForkPull(ctx, hash) {
    return (await loadForkPulls(ctx)).find((it) => it.commit.hash.startsWith(hash)) || null;
  }

  // hydrateForkPull reads a fork pull request's commits from its pack; a version the pack does not give keeps its manifest subject.
  async function hydrateForkPull(ctx, item) {
    if (item.fork.pack) {
      await registerForkPack(ctx, item.fork.pack);
      try { await hydrateItem(ctx, item); } catch (_) { /* the manifest subject stands in */ }
    }
    for (const v of item.versions) if (!v.content) v.content = v.commit.subject || "";
    if (!item.content) item.content = itemSubject(item);
  }

  // ---- Analytics aggregation (DOM-free, testable) ----

  // extensionStats reduces every extension's resolved items into the per-extension counts the analytics page shows.
  function extensionStats(perExt) {
    const pm = groupPM(perExt.pm || []);
    const issue = pmProgress(pm.issues);
    const prs = (perExt.review || []).filter((i) => laneType(i, "review") === "pull-request");
    const prState = { open: 0, merged: 0, closed: 0 };
    for (const p of prs) {
      const s = GSR.itemState(p.header && p.header.state);
      if (s === "merged") prState.merged++;
      else if (s === "closed") prState.closed++;
      else prState.open++;
    }
    const releases = (perExt.release || []).filter((i) => laneType(i, "release") === "release");
    return {
      issues: { open: issue.total - issue.closed, closed: issue.closed, total: issue.total },
      milestones: pm.milestones.length, sprints: pm.sprints.length,
      prs: { open: prState.open, merged: prState.merged, closed: prState.closed, total: prs.length },
      releases: releases.length,
      posts: (perExt.social || []).length,
      memos: (perExt.memo || []).filter((i) => laneType(i, "memo") === "memo").length,
    };
  }

  // latestReleaseLabel returns the label of the latest release of GSR.latestRelease over the version of each release (GSR.versionOf), the one artifacts/latest.txt names: its version label (GSR.versionLabel), else its tag; "" for none.
  function latestReleaseLabel(releaseItems) {
    const rels = (releaseItems || []).filter((i) => laneType(i, "release") === "release");
    const versionOfItem = (r) => GSR.versionOf((r.header && r.header.tag) || "", (r.header && r.header.version) || "");
    const top = rels[GSR.latestRelease(rels.map((r) => ({ version: versionOfItem(r), prerelease: (r.header && r.header.prerelease) === "true", retracted: false, time: r.effectiveTime || 0, hash: (r.commit && r.commit.hash) || "" })))];
    if (!top) return "";
    return GSR.versionLabel(versionOfItem(top)) || (top.header && top.header.tag) || "";
  }

  // ANALYTICS_SPECS maps each data branch to its analytics series and counted item type; ANALYTICS_KINDS is the ordered series list; ANALYTICS_EXTS loads each branch once.
  const ANALYTICS_SPECS = [
    { ext: "social", kind: "posts", type: "" },
    { ext: "pm", kind: "issues", type: "issue" },
    { ext: "pm", kind: "milestones", type: "milestone" },
    { ext: "pm", kind: "sprints", type: "sprint" },
    { ext: "review", kind: "prs", type: "pull-request" },
    { ext: "review", kind: "reviews", type: "feedback" },
    { ext: "release", kind: "releases", type: "release" },
    { ext: "memo", kind: "memos", type: "memo" },
  ];
  const ANALYTICS_KINDS = ANALYTICS_SPECS.map((s) => s.kind);
  const ANALYTICS_EXTS = [...new Set(ANALYTICS_SPECS.map((s) => s.ext))];

  // COUNTS_WALK_CAP bounds the loose-object walk one extension may do without a metadata index, so a view degrades to recent items instead of stalling.
  const COUNTS_WALK_CAP = WALK_CAP;

  // loadExtItemsAll returns an extension's resolved items un-hydrated, with the walk locked for one step at a time, so another reader waits for one step only; looseCap bounds the walk when no index backs it, and withRetracted keeps a retracted item with its flag.
  async function loadExtItemsAll(ctx, ext, looseCap, withRetracted) {
    const cap = looseCap || COUNTS_WALK_CAP;
    const w = await extWalkState(ctx, ext);
    if (!w) return [];
    // A step runs under the lock and tells if the walk goes on: the loose walk stops at its cap, and an index-backed state drains its shards.
    let guardN = -1, guardShards = -1, stall = 0;
    const step = async () => {
      const first = w.state.commits.length === 0 && guardN < 0;
      if (!first && (extWalkExhausted(w) || (!(w.older && w.older.length) && w.state.visited.size >= cap))) return false;
      await stepExtWalk(ctx, w, WALK_CAP);
      const n = w.state.commits.length, s = (w.older || []).length;
      stall = n === guardN && s === guardShards ? stall + 1 : 0;
      guardN = n; guardShards = s;
      return stall < 2;
    };
    while (await withWalkLock(w, step)) { /* the next step takes the lock again */ }
    return withWalkLock(w, async () => resolveItems(walkedCommits(w.state), withRetracted));
  }

  // loadExtItemsForCounts returns an extension's resolved items for the interaction tallies, at the default loose bound; withRetracted keeps a retracted item with its flag.
  async function loadExtItemsForCounts(ctx, ext, withRetracted) {
    return loadExtItemsAll(ctx, ext, undefined, withRetracted);
  }

  // loadSiteStats fetches the push-computed stats blob once per context; null when the bucket carries none.
  async function loadSiteStats(ctx) {
    if (ctx.siteStats !== undefined) return ctx.siteStats;
    let stats = null;
    const text = await fetchText(ctx.base, ".gitsocial/site/stats.json");
    if (text) { try { stats = JSON.parse(text); } catch { stats = null; } }
    ctx.siteStats = stats;
    return stats;
  }

  // loadAnalyticsData reduces every extension's item set to flat { kind, time, author, email } entries, with per-kind totals and a partial flag.
  async function loadAnalyticsData(ctx) {
    const entries = [];
    const perKind = {};
    let latestRelease = "";
    let partial = false;
    // Each extension once, the code index and the tags in parallel; the loops below keep spec order.
    const [lanes, code, tags] = await Promise.all([
      Promise.all(ANALYTICS_EXTS.map(async (ext) => ({ ext, items: await loadExtItemsAll(ctx, ext), complete: await extSetComplete(ctx, ext) }))),
      drainCodeIndex(ctx),
      analyticsTags(ctx),
    ]);
    // Every commit of every code branch counts once, with its author; a bucket with no code index leaves the commits to the stats times of the chart.
    for (const c of code || []) entries.push({ kind: "commits", time: c.authorTime || 0, author: c.authorName || c.authorEmail || "unknown", email: c.authorEmail || "" });
    if (code) perKind.commits = code.length;
    for (const t of tags) entries.push({ kind: "tags", time: t.time || 0, author: t.name || t.email || "unknown", email: t.email || "" });
    perKind.tags = tags.length;
    for (const { ext, items, complete } of lanes) {
      if (!complete) partial = true;
      if (ext === "release") latestRelease = latestReleaseLabel(items);
    }
    for (const spec of ANALYTICS_SPECS) {
      const { items } = lanes.find((l) => l.ext === spec.ext);
      let count = 0;
      for (const it of items) {
        if (spec.type && laneType(it, spec.ext) !== spec.type) continue;
        const c = it.commit;
        entries.push({
          kind: spec.kind,
          time: it.effectiveTime || (c && c.authorTime) || 0,
          author: it.author || (c && (c.authorName || c.authorEmail)) || "unknown",
          email: effectiveAuthorEmail(c, it.header) || "",
        });
        count++;
      }
      perKind[spec.kind] = count;
    }
    return { entries, perKind, kinds: (code ? ["commits"] : []).concat("tags", ANALYTICS_KINDS), total: entries.length, latestRelease, partial };
  }

  // analyticsTags returns the author and date of each tag, from the tags artifact where its entry is fresh, else from the tag object.
  async function analyticsTags(ctx) {
    const tags = await listTags(ctx);
    const fresh = await freshTagEntries(ctx, tags);
    return Promise.all(tags.map((t) => {
      const e = fresh.get(t.name);
      return e ? { name: e.author, email: e.email, time: e.time } : tagAuthorship(ctx, t.sha).catch(() => ({ name: "", email: "", time: 0 }));
    }));
  }

  // activityBuckets buckets analytics entries into contiguous periods, each with a per-kind count map and the peak total; weekly buckets start Monday.
  function activityBuckets(entries, gran, kinds) {
    const pad = (n) => String(n).padStart(2, "0");
    const step = gran === "weekly" ? 7 : 1;
    const idxOf = (time) => {
      if (gran === "weekly") { const day = Math.floor(time / 86400); return day - (((day % 7) + 3) % 7); }
      const d = new Date(time * 1000);
      if (gran === "yearly") return d.getUTCFullYear();
      return d.getUTCFullYear() * 12 + d.getUTCMonth();
    };
    const labelOf = (idx) => {
      if (gran === "weekly") { const d = new Date(idx * 86400000); return d.getUTCFullYear() + "-" + pad(d.getUTCMonth() + 1) + "-" + pad(d.getUTCDate()); }
      if (gran === "yearly") return String(idx);
      return Math.floor(idx / 12) + "-" + pad((idx % 12) + 1);
    };
    // shortOf is the compact under-bar axis label; weekly collapses the ISO date to "Mon D".
    const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    const shortOf = (idx) => {
      if (gran !== "weekly") return labelOf(idx);
      const d = new Date(idx * 86400000);
      return MONTHS[d.getUTCMonth()] + " " + d.getUTCDate();
    };
    const zero = () => { const z = {}; for (const k of kinds) z[k] = 0; return z; };
    const map = new Map();
    let lo = Infinity, hi = -Infinity;
    for (const e of entries) {
      if (!e.time) continue;
      const idx = idxOf(e.time);
      if (!map.has(idx)) map.set(idx, zero());
      const counts = map.get(idx);
      if (counts[e.kind] === undefined) counts[e.kind] = 0;
      counts[e.kind]++;
      if (idx < lo) lo = idx;
      if (idx > hi) hi = idx;
    }
    if (!isFinite(lo)) return { buckets: [], max: 0 };
    const buckets = [];
    let max = 0;
    for (let idx = lo; idx <= hi; idx += step) {
      const counts = map.get(idx) || zero();
      let total = 0;
      for (const k of kinds) total += counts[k] || 0;
      buckets.push({ label: labelOf(idx), short: shortOf(idx), counts, total });
      if (total > max) max = total;
    }
    return { buckets, max };
  }

  // topItemAuthors ranks analytics entries by item count, keyed by the key of the person of the email (GSR.personKey) so an author's items merge across name spellings.
  function topItemAuthors(entries, limit) {
    const map = new Map();
    for (const e of entries) {
      const key = e.email ? GSR.personKey(e.email) : (e.author || "unknown").toLowerCase();
      let r = map.get(key);
      if (!r) { r = { name: e.author || e.email || "unknown", email: e.email || "", count: 0 }; map.set(key, r); }
      r.count++;
      if (!r.email && e.email) r.email = e.email;
    }
    const authors = Array.from(map.values()).sort((a, b) => b.count - a.count || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return limit ? authors.slice(0, limit) : authors;
  }


  // ---- File-type icons (vendored @pierre/vscode-icons via icons.js) ----

  // Exact-filename → icon key overrides (checked before the extension map).
  const ICON_FILENAMES = {
    dockerfile: "docker", "docker-compose.yml": "docker", "docker-compose.yaml": "docker",
    makefile: "gear", gnumakefile: "gear",
    ".gitignore": "git", ".gitattributes": "git", ".gitmodules": "git", ".gitkeep": "git",
    "package.json": "npm", "package-lock.json": "npm", ".npmrc": "npm",
    "claude.md": "claude", license: "text", "license.md": "text",
    "go.mod": "go", "go.sum": "go",
  };
  // File-extension → icon key. Keys must exist in icons.js (window.GSIcons).
  const ICON_EXT = {
    go: "go", js: "js", mjs: "js", cjs: "js", jsx: "js",
    ts: "ts", mts: "ts", cts: "ts", tsx: "ts",
    json: "json", jsonc: "json", json5: "json",
    yaml: "yaml", yml: "yaml", toml: "gear", ini: "gear", cfg: "gear", conf: "gear", env: "gear",
    md: "md", markdown: "md", mdx: "md",
    html: "html", htm: "html", xhtml: "html",
    css: "css", scss: "css", sass: "css", less: "css",
    sh: "sh", bash: "sh", zsh: "sh", fish: "sh",
    py: "py", pyi: "py", pyw: "py",
    rs: "rust", rb: "ruby", erb: "ruby",
    c: "c", h: "c", cpp: "c", cc: "c", cxx: "c", hpp: "c", hh: "c",
    swift: "swift", kt: "code", kts: "code", java: "code", xml: "code",
    php: "code", cs: "code", lua: "code", proto: "code",
    sql: "sql", db: "sql", sqlite: "sql",
    svg: "svg",
    png: "image", jpg: "image", jpeg: "image", gif: "image", webp: "image", ico: "image", bmp: "image",
    zip: "zip", tar: "zip", gz: "zip", tgz: "zip", bz2: "zip", xz: "zip", "7z": "zip", rar: "zip", jar: "zip",
    txt: "text", log: "text", rst: "text",
    lock: "gear",
    ttf: "font", otf: "font", woff: "font", woff2: "font", eot: "font",
  };

  // iconName maps a filename, or a structural kind, to a GSIcons key, defaulting to "file".
  function iconName(name, kind) {
    if (kind === "tree") return "folder";
    if (kind === "tree-open") return "folder-open";
    if (kind === "commit") return "git";
    if (kind === "symlink") return "symlink";
    const base = (name || "").split("/").pop();
    const lower = base.toLowerCase();
    if (ICON_FILENAMES[lower]) return ICON_FILENAMES[lower];
    const dot = base.lastIndexOf(".");
    if (dot >= 0) {
      const ext = lower.slice(dot + 1);
      if (ICON_EXT[ext]) return ICON_EXT[ext];
    }
    return "file";
  }

  // ICON_COLOR maps an icon key to a hue class defined in index.html; a key with no entry inherits --muted.
  const ICON_COLOR = {
    go: "i-cyan", ts: "i-cyan",
    js: "i-yellow",
    html: "i-orange", swift: "i-orange", rust: "i-orange", claude: "i-orange",
    css: "i-indigo",
    sh: "i-green",
    py: "i-blue", c: "i-blue", docker: "i-blue",
    yaml: "i-red", ruby: "i-red", npm: "i-red",
    git: "i-vermilion",
  };

  // iconColorClass returns the hue class for a resolved icon key, or "".
  function iconColorClass(key) { return ICON_COLOR[key] || ""; }

  const core = { loadNotifyItems,
    deriveBase, ownBase, repoTitle, fetchBytes, fetchText, fetchRange, inflate, parseLooseObject, objectKey,
    getObject, getContentObject, getStateObject, getPackedObject, objectStore, STORE_BYTE_BUDGET, STORE_COUNT_BUDGET, STORE_OBJECT_MAX, packNames, bucketIsPacked, packMapShard, packKey, registerForkPack, packIdxOpen, packIdxLookup, packIdxFind, applyDelta, parseCommit, cleanContent, parseGitmsg, resolveRef, resolveHead,
    walkHistory, startWalk, walkStep, walkedCommits, walkStateFor, findRefItem, prSide, mergedHeads, resolveItems, newestFirst, resolveEntry, adoptedOf,
    commitCheck, forgeCheck, setSiteChecks, siteCheck, markChecks, loadMarkChecks, utcDay,
    effectiveTime, effectiveAuthor, effectiveAuthorEmail, authorLabel, withoutBadge,
    feedbackVerdict, feedbackAnchorLabel, hunkLineKeys, anchorFeedback, prFeedback, feedbackPullRequest,
    reviewSummary, reviewTrusted,
    loadExtItems, loadExtItemsWindow, findItemDeep, loadBranchLogWindow, loadBranchLogIndexed, loadCompareCommitsWindow, loadGraphWindow, orderGraphWindow, assignGraphLanes, GRAPH_WINDOW,
    loadItemsIndex, loadOlderItemShards, loadBodyIndex, extWalkState, indexCommit, metaCommit, hydrateItem, hydrateItems,
    loadTimelineItems, loadTimelineWindow, completeTimeline, timelineFeed, HOME_ROWS, compactCount, loadNavCounts, loadPagesDoc, loadFilePages, filePageHref, resolveCodeItems, resolveShortShaFromIndex, resolveShortSha, readRefMode, newContext,
    loadCommitsPage, loadCommitsLayout, COMMITS_PAGE_SIZE,
    manifestFor, refTip, parseRoute, commitRef, compareRef, fileRef, decodePart, resolveCompareRef, COMMIT_VIEW, EXT_BRANCHES, WALK_CAP, DETAIL_WALK_CAP,
    parseTree, getTree, resolvePath, listBranches, listTags, parseTagger, orderTags, orderedTags, tagsByCommit, loadSiteTags, loadTagRange, tagRangeWindow, tagRangeFiles, peelTag, stripSignatureBlock, headBranchName,
    parseInline, parseMarkdown, parseList, isTableSeparator, cellAlign, splitTableRow, isMarkdownPath, isMDXPath, stripMDX, stripFrontMatter,
    splitLines, diffLines, buildHunks, diffTrees, commitTree, mergeBase, resolveMergeBase, fileDiff,
    intraLine, MAX_DIFF_LINES, DIFF_TREE_SCAN_CAP,
    headFor, parseRefs, refRepoUrl, releaseAssets, releaseAssetLabel, itemBodyBlocks, headSubject, releaseVersionChip, headChips, pageHeadChips, rowChips, rowHeadChips, itemChips, refExt, relationChips, indexSubject, indexType, chipClass, chipLead, chipText, HEADER_REF_RE, searchHref, chipStateClass, stateCounts, isComment, groupThread, flattenThread,
    embeddedRefs, groupPM, iconName, iconColorClass,
    ANCESTOR_CAP, refBranch, parentRef, parentQuote, quotedRefFor, resolveAncestors,
    CONCURRENCY, isBinary, isLFSPointer,
    itemLabels, isBodyOnly, hasItemPage, facetType, laneType, stripLinkRefDefs, subjectText, buildBoard, boardColumnsFrom, loadSiteConfig, loadSiteCustomization, HEX_RE, siteFaviconHref, AVATARS_DIR, avatarKey, loadAvatarManifest, loadInteractionCounts, countsFromLanes, interactionTallies, loadExtItemsForCounts, COUNTS_WALK_CAP, countsFor, pmLinkHeaders,
    SWIMLANE_LABELS, swimlaneValue, swimlaneOrder, groupBySwimlane, swimlaneLabel,
    buildIssueHierarchy, pmProgress, searchItems, searchItemsFaceted, searchFilters, itemMatchesHash, searchableText, itemSubject, typeGlyph, loadSearchWindow, fullSearchBytes,
    SEARCH_GROUPS,
    enumerateLists, listMemberRef, jsonCommitMessage,
    loadListsSummary, loadListDetail, loadExtConfig,
    forkRefNames, loadForks, forkPullItems, loadForkPulls, findForkPull, hydrateForkPull,
    extensionStats, latestReleaseLabel,
    loadExtItemsAll, loadSiteStats, loadAnalyticsData, activityBuckets, topItemAuthors,
  };

  Object.assign(NS, core);
  if (typeof module !== "undefined" && module.exports) module.exports = NS;
})();
