// serve.js - zero-dep static file server for a served bucket root.
// Serves <root> at the given (or ephemeral) port; each repo lives at /<name>/.
// A trailing-slash directory request is answered with its index.html, matching
// how the S3 read surface is browsed. Prints "listening <port>" once bound.
const http = require("http");
const fs = require("fs");
const path = require("path");
const crypto = require("crypto");

// probeSource is injected into an HTML response carrying ?probe=1, so
// verify_styles.js can read computed styles out of a real browser.
let probeSource = "";
try { probeSource = fs.readFileSync(path.join(__dirname, "probe.js"), "utf8"); } catch (_) { /* probe optional */ }

// cacheControlFor mirrors the upload-time classification (objstore/cache_control.go and site/site_cache_control.go):
// content-addressed loose objects (objects/<xx>/<38-hex>), packfiles and their
// indexes (objects/pack/pack-<hash>.{pack,idx}), sealed shards of either corpus
// (.gitsocial/site/{bodies,items}/<ext>/shard-<hash>.json, content-hashed and
// written once), sealed HTML list pages (<type>/<n>.html), sealed sitemap parts
// (sitemap-<n>.xml), and release artifact objects (artifacts/<version>/<file>;
// the sibling artifacts/latest.txt stays mutable) are immutable, every other
// served key revalidates. Derived from the URL so the served bucket behaves
// like a real one at 127.0.0.1.
function cacheControlFor(rel) {
  const loose = /(?:^|\/)objects\/[0-9a-fA-F]{2}\/[0-9a-fA-F]{38}$/.test(rel)
    || /(?:^|\/)objects\/pack\/pack-[0-9a-f]+\.(?:pack|idx)$/.test(rel);
  const shard = /\.gitsocial\/site\/(?:bodies|items)\/[^/]+\/shard-[0-9a-f]+\.json$/.test(rel);
  const sealedList = /(?:^|\/)(?:issues|prs|posts|releases|memos)\/\d+\.html$/.test(rel);
  const sealedSitemap = /(?:^|\/)sitemap-\d+\.xml$/.test(rel);
  const artifact = /(?:^|\/)artifacts\/[^/]+\/.+$/.test(rel) && !/(?:^|\/)refs\//.test(rel);
  return (loose || shard || sealedList || sealedSitemap || artifact) ? "public, max-age=31536000, immutable" : "no-cache";
}

// SCRIPT_TAG matches one script element, inline or external, for the nojs strip.
const SCRIPT_TAG = new RegExp("<script\\b[^>]*>[\\s\\S]*?</" + "script>", "gi");

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".json": "application/json",
  ".css": "text/css; charset=utf-8",
  ".xml": "application/xml",
  ".txt": "text/plain; charset=utf-8",
  ".md": "text/markdown; charset=utf-8",
  ".png": "image/png",
  ".gif": "image/gif",
  ".jpg": "image/jpeg",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};

// createServer builds a static server rooted at an absolute directory.
function createServer(root) {
  return http.createServer((req, res) => {
    let rel = decodeURIComponent(req.url.split("?")[0]);
    if (rel.endsWith("/")) rel += "index.html";
    const file = path.join(root, rel);
    if (!file.startsWith(root)) { res.writeHead(403); res.end(); return; }
    fs.readFile(file, (err, data) => {
      if (err) { res.writeHead(404); res.end("not found"); return; }
      // The probe is injected before the hash, and its response never
      // revalidates: a 304 would carry no script and the run would measure an
      // unprobed page.
      if (probeSource && /probe=1/.test(req.url) && path.extname(file) === ".html") {
        const page = /[?&]nojs=1/.test(req.url) ? data.toString().replace(SCRIPT_TAG, "") : data.toString();
        const probed = page.replace("</head>", "<script>" + probeSource + "</scr" + "ipt></head>");
        res.writeHead(200, { "Content-Type": TYPES[".html"], "Cache-Control": "no-store" });
        res.end(probed);
        return;
      }
      // Screenshot controls read by shots.js: ?now=<unix> pins Date.now() before
      // any app script runs, so the relative times of a screenshot hold, and &nojs=1 drops
      // every script, serving the document a reader without JS gets.
      const frozen = /[?&]now=(\d+)/.exec(req.url);
      const bare = /[?&]nojs=1/.test(req.url);
      if ((frozen || bare) && path.extname(file) === ".html") {
        let html = data.toString();
        if (frozen) html = html.replace("<head>", "<head><script>Date.now=function(){return " + frozen[1] + "000;};</scr" + "ipt>");
        if (bare) html = html.replace(SCRIPT_TAG, "");
        res.writeHead(200, { "Content-Type": TYPES[".html"], "Cache-Control": "no-store" });
        res.end(html);
        return;
      }
      const etag = '"' + crypto.createHash("md5").update(data).digest("hex") + '"';
      const headers = {
        "Content-Type": TYPES[path.extname(file)] || "application/octet-stream",
        "Cache-Control": cacheControlFor(rel.replace(/^\//, "")),
        "ETag": etag,
      };
      // locals3 records a stored object's Content-Encoding in a "<file>.gsenc"
      // sidecar; replay it so brotli artifacts decode transparently in the client.
      let enc = "";
      try { enc = fs.readFileSync(file + ".gsenc", "utf8").trim(); } catch (_) { /* none */ }
      if (enc) headers["Content-Encoding"] = enc;
      // Conditional GET: an unchanged object revalidates to 304, matching a real
      // bucket and exercising the reader's no-cache revalidation path.
      if (req.headers["if-none-match"] === etag) { res.writeHead(304, headers); res.end(); return; }
      // Range GET: the reader pulls a packed object as one byte range of a
      // packfile, so this must answer 206 with Content-Range like a real bucket.
      const m = /^bytes=(\d+)-(\d*)$/.exec(req.headers["range"] || "");
      if (m) {
        const start = Number(m[1]);
        const end = m[2] === "" ? data.length : Math.min(Number(m[2]) + 1, data.length);
        if (start < data.length && end > start) {
          headers["Content-Range"] = "bytes " + start + "-" + (end - 1) + "/" + data.length;
          res.writeHead(206, headers);
          res.end(data.subarray(start, end));
          return;
        }
      }
      res.writeHead(200, headers);
      res.end(data);
    });
  });
}

// Run directly: node serve.js <root> [port]; port 0 (default) picks an ephemeral one.
if (require.main === module) {
  const root = path.resolve(process.argv[2] || ".");
  const port = Number(process.argv[3] || 0);
  const server = createServer(root);
  server.listen(port, "127.0.0.1", () => console.log("listening " + server.address().port));
  // A piped stdin ends when the spawning runner goes, however it goes, and the server goes with it.
  if (!process.stdin.isTTY) process.stdin.on("end", () => process.exit(0)).resume();
}

module.exports = { createServer };
