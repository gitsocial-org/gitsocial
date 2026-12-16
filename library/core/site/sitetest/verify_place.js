// verify_place.js - the place in a list in a real browser: Back, a reload of the item page and the list link put the row back at its distance with two windows loaded, and the sidebar opens the list at its top. Skips without Chrome.
const chrome = require("./chrome.js");
const cdp = require("./cdp.js");

const ORIGIN = process.env.GS_SITE_ORIGIN || "http://localhost:8000";
const BASE = ORIGIN + "/place-demo/";
const SIZES = [[1280, 900], [390, 844]];
// DISTANCE puts the row a little above the top of the window, so it is the first row in view; ROW is its index, in the second window.
const DISTANCE = -12, ROW = 52;

let pass = 0, fail = 0;
const ok = (n, c, e) => { (c ? pass++ : fail++); console.log((c ? "PASS " : "FAIL ") + n + (!c && e ? " :: " + e : "")); };
const wait = (ms) => new Promise((done) => setTimeout(done, ms));

// until polls an expression in the page until it is true; a navigation in progress counts as false.
async function until(b, page, expr, ms) {
  const end = Date.now() + (ms || 15000);
  while (Date.now() < end) {
    try { if (await cdp.evaluate(b, page, expr)) return true; } catch (e) { /* the page is loading */ }
    await wait(100);
  }
  return false;
}

// at gives the distance of a row from the top of the window, the scroll offset and the rows of the list.
const at = (key) => `(function () { var r = document.querySelector('#view [data-row="${key}"]'); return { top: r ? Math.round(r.getBoundingClientRect().top) : null, y: Math.round(window.scrollY), rows: document.querySelectorAll("#view [data-row]").length }; })()`;
const rowShown = (key) => `!!document.querySelector('#view [data-row="${key}"]')`;
const detail = `!!document.querySelector("#view .detail")`;

// wheel sends one turn of the mouse wheel, the input that ends a restore.
const wheel = (b, page) => cdp.send(b, "Input.dispatchMouseEvent", { type: "mouseWheel", x: 200, y: 300, deltaX: 0, deltaY: 40 }, page.sessionId);

// openItem clicks the card of a row and waits for its item.
async function openItem(b, page, key) {
  await cdp.evaluate(b, page, `document.querySelector('#view [data-row="${key}"]').click()`);
  return until(b, page, detail);
}

// checkPlace waits for the row after the redraws of its list and asserts its distance.
async function checkPlace(b, page, key, name) {
  const shown = await until(b, page, rowShown(key));
  await wait(2000);
  const got = shown ? await cdp.evaluate(b, page, at(key)) : null;
  ok(name, !!got && got.top !== null && Math.abs(got.top - DISTANCE) <= 2 && got.rows > ROW, JSON.stringify(got));
}

// checkSize runs each case at one size of the window.
async function checkSize(b, width, height) {
  const size = width + "x" + height;
  const page = await cdp.open(b, width, height, "light");
  try {
    await cdp.send(b, "Page.navigate", { url: BASE + "index.html#/timeline" }, page.sessionId);
    const first = await until(b, page, `document.querySelectorAll("#view [data-row]").length >= 50`);
    ok(size + ": the timeline draws its first window", first);
    await wait(1500);
    await wheel(b, page);
    await cdp.evaluate(b, page, "window.scrollTo(0, document.documentElement.scrollHeight)");
    ok(size + ": the timeline loads a second window", await until(b, page, `document.querySelectorAll("#view [data-row]").length > ${ROW}`));
    await wait(1500);
    await wheel(b, page);
    await wait(600);
    const key = await cdp.evaluate(b, page, `(function () { var r = document.querySelectorAll("#view [data-row]")[${ROW}]; window.scrollBy(0, r.getBoundingClientRect().top - ${DISTANCE}); return r.getAttribute("data-row"); })()`);
    await wait(500);
    const kept = await cdp.evaluate(b, page, `(function () { for (var i = 0; i < sessionStorage.length; i++) { var k = sessionStorage.key(i); if (k.indexOf("gs-place:") === 0) return JSON.parse(sessionStorage.getItem(k)).timeline || null; } return null; })()`);
    ok(size + ": the scroll keeps the row at the top in the session storage", !!kept && kept.row === key && Math.abs(kept.top - DISTANCE) <= 2, JSON.stringify(kept));
    ok(size + ": the list has the manual scroll restoration", (await cdp.evaluate(b, page, "history.scrollRestoration")) === "manual");

    ok(size + ": the item opens", await openItem(b, page, key));
    ok(size + ": the item has the scroll restoration of the browser", (await cdp.evaluate(b, page, "history.scrollRestoration")) === "auto");
    await cdp.evaluate(b, page, "history.back()");
    await checkPlace(b, page, key, size + ": Back puts the row at its distance with two windows loaded");

    ok(size + ": the item opens again", await openItem(b, page, key));
    await cdp.send(b, "Page.reload", {}, page.sessionId);
    ok(size + ": the item page reloads", await until(b, page, detail));
    await wait(1000);
    await cdp.evaluate(b, page, "history.back()");
    await checkPlace(b, page, key, size + ": Back after a reload of the item page puts the row at its distance");

    ok(size + ": the item opens for the list link", await openItem(b, page, key));
    await cdp.evaluate(b, page, `document.querySelector("#view a.back").click()`);
    await checkPlace(b, page, key, size + ": the list link puts the row at its distance");

    await cdp.evaluate(b, page, `document.querySelector("#view .cards-toggle").click()`);
    ok(size + ": the text button opens each cut text and shows no chevron under it", await cdp.evaluate(b, page, `(function () { var f = document.querySelectorAll("#view .body-clamp-toggle"); return f.length > 1 && !document.querySelector("#view .body-clamp") && [].every.call(f, function (x) { return x.classList.contains("open") && x.offsetHeight === 0; }); })()`));
    await wheel(b, page);
    await wait(600);
    await cdp.evaluate(b, page, `window.scrollBy(0, document.querySelector('#view [data-row="${key}"]').getBoundingClientRect().top - ${DISTANCE})`);
    await wait(500);
    ok(size + ": the item opens from the full text", await openItem(b, page, key));
    await cdp.evaluate(b, page, "history.back()");
    await checkPlace(b, page, key, size + ": Back puts the row at its distance in a list of full text");

    ok(size + ": the item opens for the sidebar", await openItem(b, page, key));
    await cdp.evaluate(b, page, `document.querySelector('#nav a[data-nav="timeline"]').click()`);
    await until(b, page, `document.querySelectorAll("#view [data-row]").length >= 50`);
    await wait(1500);
    const top = await cdp.evaluate(b, page, `({ y: Math.round(window.scrollY), rows: document.querySelectorAll("#view [data-row]").length })`);
    ok(size + ": a click on the sidebar opens the list at its top with one window", top.y < 2 && top.rows <= 50, JSON.stringify(top));

    // Each frame counts the texts that are cut with no chevron, while the next window loads and the list is drawn again.
    await cdp.evaluate(b, page, `(function () { window.__cut = 0; window.__frames = 0; (function look() { window.__frames++; var t = document.querySelectorAll("#view .body-clamp"); for (var i = 0; i < t.length; i++) if (t[i].scrollHeight > t[i].clientHeight + 1) { window.__cut++; break; } requestAnimationFrame(look); })(); })()`);
    await wheel(b, page);
    await cdp.evaluate(b, page, "window.scrollTo(0, document.documentElement.scrollHeight)");
    const more = await until(b, page, `document.querySelectorAll("#view [data-row]").length > ${ROW}`);
    await wait(1500);
    const frames = await cdp.evaluate(b, page, `({ cut: window.__cut, frames: window.__frames, full: !!document.querySelector("#view .cards-full"), folds: document.querySelectorAll("#view .body-clamp-toggle").length })`);
    ok(size + ": a list of full text cuts no text while it is drawn again", more && frames.full && frames.folds > 5 && frames.frames > 20 && frames.cut === 0, JSON.stringify(frames));

    for (const hash of ["#/board", "#/search", "#/commits", "#/code"]) {
      await cdp.evaluate(b, page, `location.hash = "${hash}"`);
      await wait(1500);
      ok(size + ": " + hash + " keeps the scroll restoration of the browser", (await cdp.evaluate(b, page, "history.scrollRestoration")) === "auto");
    }
  } finally {
    await cdp.close(b, page);
  }
}

async function main() {
  const bin = chrome.find();
  if (!bin) {
    console.log("SKIP: no Chrome found (set CHROME to override)");
    console.log("\n" + pass + " passed, " + fail + " failed");
    process.exit(0);
  }
  const b = cdp.launch(bin);
  try {
    for (const [width, height] of SIZES) await checkSize(b, width, height);
  } finally {
    await cdp.quit(b);
  }
  console.log("\n" + pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
}
main().catch((err) => { console.error(err); process.exit(1); });
