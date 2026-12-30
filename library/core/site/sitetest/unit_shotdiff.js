// unit_shotdiff.js - the two thresholds of the screenshot comparer, over synthetic pixels.
const { comparePixels, CHANNEL_TOLERANCE, CHANGED_FRACTION } = require("./shotdiff.js");

let pass = 0, fail = 0;
const eq = (got, want, name) => { const ok = JSON.stringify(got) === JSON.stringify(want); (ok ? pass++ : fail++); console.log((ok ? "PASS " : "FAIL ") + name + (ok ? "" : " got " + JSON.stringify(got) + " want " + JSON.stringify(want))); };

// gray builds the RGBA pixels of a 100 by 100 image in one color.
const gray = (r, a) => { const p = new Uint8ClampedArray(100 * 100 * 4); for (let i = 0; i < p.length; i += 4) { p[i] = r; p[i + 1] = 100; p[i + 2] = 100; p[i + 3] = a; } return p; };

console.log("=== the comparer of the screenshots ===");
const base = gray(100, 255);
eq(comparePixels(base, base, CHANNEL_TOLERANCE).differing, 0, "equal images differ on no pixel");
eq(comparePixels(base, gray(100 + CHANNEL_TOLERANCE, 255), CHANNEL_TOLERANCE).differing, 0, "a shift of the tolerance on one channel is equal");
eq(comparePixels(base, gray(101 + CHANNEL_TOLERANCE, 255), CHANNEL_TOLERANCE).differing, 10000, "a shift of one more than the tolerance differs on each pixel");
const row = gray(100, 255);
for (let x = 0; x < 100; x++) { row[x * 4] = 255; row[x * 4 + 1] = 0; row[x * 4 + 2] = 0; }
const changed = comparePixels(base, row, CHANNEL_TOLERANCE);
eq([changed.differing, changed.total, changed.differing / changed.total > CHANGED_FRACTION], [100, 10000, true], "one changed row differs on its 100 pixels, over the share of a changed screenshot");
eq([changed.diff[0], changed.diff[1], changed.diff[3], changed.diff[100 * 4], changed.diff[100 * 4 + 3]], [255, 0, 255, 25, 255], "a differing pixel is red and an equal one a dim copy");
eq(comparePixels(base, gray(100, 0), CHANNEL_TOLERANCE).differing, 10000, "a pixel outside one image, which is transparent, differs");

console.log(pass + " passed, " + fail + " failed");
process.exit(fail ? 1 : 0);
