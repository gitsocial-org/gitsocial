// shotdiff.js - compare two sets of screenshots pixel by pixel in headless Chrome and write a red difference image for each changed pair.
// Usage: node shotdiff.js <dir>, with <dir>/before and <dir>/after; it writes <dir>/diff. Exits 2 without Chrome.
const fs = require("fs");
const path = require("path");
const chrome = require("./chrome.js");
const cdp = require("./cdp.js");
const { createServer } = require("./serve.js");

// CHANNEL_TOLERANCE is the difference on one channel that two pixels can have and still be equal.
const CHANNEL_TOLERANCE = 8;

// CHANGED_FRACTION is the share of differing pixels over which a screenshot counts as changed.
const CHANGED_FRACTION = 0.001;

// comparePixels counts the pixels on which two RGBA arrays of one size differ past the tolerance, and paints them red over a dim copy of the second.
function comparePixels(before, after, tolerance) {
  const diff = new Uint8ClampedArray(after.length);
  let differing = 0;
  for (let i = 0; i < after.length; i += 4) {
    const beyond = [0, 1, 2, 3].some((c) => Math.abs(before[i + c] - after[i + c]) > tolerance);
    if (beyond) differing++;
    diff[i] = beyond ? 255 : after[i] >> 2;
    diff[i + 1] = beyond ? 0 : after[i + 1] >> 2;
    diff[i + 2] = beyond ? 0 : after[i + 2] >> 2;
    diff[i + 3] = 255;
  }
  return { differing, total: after.length / 4, diff };
}

// pageDiff runs in the page: it draws the two images at the larger size, compares them and returns the counts and the difference image as a data URL.
async function pageDiff(beforeUrl, afterUrl, tolerance) {
  const load = async (url) => createImageBitmap(await (await fetch(url)).blob());
  const [before, after] = await Promise.all([load(beforeUrl), load(afterUrl)]);
  const width = Math.max(before.width, after.width), height = Math.max(before.height, after.height);
  const pixels = (image) => {
    const ctx = new OffscreenCanvas(width, height).getContext("2d");
    ctx.drawImage(image, 0, 0);
    return ctx.getImageData(0, 0, width, height).data;
  };
  const res = comparePixels(pixels(before), pixels(after), tolerance);
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  canvas.getContext("2d").putImageData(new ImageData(res.diff, width, height), 0, 0);
  return { differing: res.differing, total: res.total, image: canvas.toDataURL("image/png") };
}

// shotNames lists the PNG files of one directory under root, sorted; a missing directory has none.
function shotNames(root, dir) {
  try { return fs.readdirSync(path.join(root, dir)).filter((f) => f.endsWith(".png")).sort(); } catch (e) { return []; }
}

// diffShots compares each screenshot that the two sets share and returns one row per name with its share of differing pixels.
async function diffShots(browser, origin, root, names) {
  const page = await cdp.open(browser, 800, 600, "light");
  const loaded = cdp.once(browser, "Page.loadEventFired", page.sessionId);
  await cdp.send(browser, "Page.navigate", { url: origin + "/after/" + names[0] }, page.sessionId);
  await loaded;
  const rows = [];
  for (const name of names) {
    const call = "pageDiff(" + JSON.stringify(origin + "/before/" + name) + ", " + JSON.stringify(origin + "/after/" + name) + ", " + CHANNEL_TOLERANCE + ")";
    const res = await cdp.send(browser, "Runtime.evaluate", { expression: "(function () { " + comparePixels + " " + pageDiff + " return " + call + "; })()", awaitPromise: true, returnByValue: true }, page.sessionId);
    if (res.exceptionDetails) throw new Error(name + ": " + res.exceptionDetails.text);
    const { differing, total, image } = res.result.value;
    const fraction = total ? differing / total : 0;
    if (fraction > CHANGED_FRACTION) fs.writeFileSync(path.join(root, "diff", name), Buffer.from(image.split(",")[1], "base64"));
    rows.push({ name, fraction });
  }
  await cdp.close(browser, page);
  return rows;
}

// report prints the changed screenshots, the largest change first, then the names that only one set has.
function report(root, rows, before, after) {
  const changed = rows.filter((r) => r.fraction > CHANGED_FRACTION).sort((a, b) => b.fraction - a.fraction);
  for (const r of changed) console.log("changed " + r.fraction.toFixed(4) + " " + r.name);
  for (const name of before.filter((n) => !after.includes(n))) console.log("only before " + name);
  for (const name of after.filter((n) => !before.includes(n))) console.log("only after " + name);
  console.log(changed.length + " of " + rows.length + " screenshots changed; the difference images are in " + path.join(root, "diff"));
}

async function main() {
  const root = path.resolve(process.argv[2] || "");
  const before = shotNames(root, "before"), after = shotNames(root, "after");
  const shared = after.filter((n) => before.includes(n));
  if (!shared.length) { console.error("usage: node shotdiff.js <dir>, with screenshots of the same names in <dir>/before and <dir>/after"); process.exit(1); }
  const bin = chrome.find();
  if (!bin) { console.log("no chrome"); process.exit(2); }
  fs.rmSync(path.join(root, "diff"), { recursive: true, force: true });
  fs.mkdirSync(path.join(root, "diff"), { recursive: true });
  const server = createServer(root);
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  const browser = cdp.launch(bin);
  try {
    report(root, await diffShots(browser, "http://127.0.0.1:" + server.address().port, root, shared), before, after);
  } finally {
    await cdp.quit(browser);
    server.close();
  }
}

if (require.main === module) main().catch((e) => { console.error(e.message); process.exit(1); });

module.exports = { comparePixels, CHANNEL_TOLERANCE, CHANGED_FRACTION };
