// unit_notify_filter.js - the site filters new items to the reader's email when one is set, else keeps all, fills the text of each from what it holds, and caps the notifications at three
require("./shim.js");
const GS = require("../assets/gs-render.js");
let pass = 0, fail = 0;
function eq(a, b, msg) { if (JSON.stringify(a) === JSON.stringify(b)) { pass++; } else { fail++; console.log("FAIL", msg, "got", JSON.stringify(a), "want", JSON.stringify(b)); } }

const ME = "me@example.com";

// item builds an item of an extension with its author, header and body.
function item(short, ext, email, header, content) {
  const name = email === ME ? "Me" : "Alice";
  return { commit: { short, hash: (short + "0".repeat(40)).slice(0, 40), authorTime: 100, authorName: name, authorEmail: email }, header: header || {}, content: content || "", author: name, _ext: ext };
}

const myPost = item("a00000000001", "social", ME, {}, "My post");
const mention = item("a00000000002", "social", "alice@example.com", {}, "Hello @ME@Example.com, look");
const assigned = item("a00000000003", "pm", "alice@example.com", { type: "issue", assignees: "bob@example.com, me@example.com" }, "Fix it");
const review = item("a00000000004", "review", "alice@example.com", { type: "pull-request", reviewers: "me@example.com" }, "Add it");
const reply = item("a00000000005", "social", "alice@example.com", { type: "comment", original: "#commit:a00000000001@gitmsg/social" }, "Nice");
const other = item("a00000000006", "social", "alice@example.com", {}, "Mentions @bob@example.com");
const otherReply = item("a00000000007", "social", "alice@example.com", { type: "comment", original: "#commit:a00000000006@gitmsg/social" }, "Agreed");
const own = item("a00000000008", "pm", ME, { type: "issue", assignees: ME }, "Note to @me@example.com");
const fresh = [mention, assigned, review, reply, other, otherReply, own];
const all = fresh.concat([myPost]);

const picked = (email) => GS.pickNotifyItems(fresh, all, email).map((p) => p.item.commit.short + " " + p.type);
eq(picked(ME), ["a00000000002 mention", "a00000000003 issue-assigned", "a00000000004 review-requested", "a00000000005 comment"],
  "with an email the mention, assignee, reviewer and reply to the reader's post pass, the others drop");
eq(picked(" ME@example.com "), picked(ME), "the email matches without case or spaces");
const emile = item("a00000000009", "pm", "alice@example.com", { type: "issue", assignees: "\u00e9mile@example.com" }, "Fix that");
eq(GS.pickNotifyItems([emile], all, "\u00e9mile@Example.COM").length, 1, "an assignee matches by the key of the person");
eq(GS.pickNotifyItems([emile], all, "\u00c9mile@example.com").length, 0, "a non-ASCII letter in another case is another person");
eq(picked(ME).some((p) => p.startsWith("a00000000008")), false, "the reader's own item drops");
eq(picked(""), fresh.map((it) => it.commit.short + " "), "without an email every new item passes");

const elsewhere = item("a0000000000a", "social", "alice@example.com", { type: "comment", original: "https://forge.example/other/repo#commit:a00000000001@gitmsg/social" }, "Elsewhere");
const branch = item("a0000000000b", "social", "alice@example.com", { type: "comment", original: "#branch:a00000000001" }, "On a branch");
eq(GS.pickNotifyItems([elsewhere, branch], all, ME).length, 0, "a comment on another repository or on a branch with a hex name answers no post of the reader (GSR.refTarget)");

const three = GS.notifyMessages(GS.pickNotifyItems(fresh.slice(0, 3), all, ME), "owner/repo");
eq(three.map((m) => [m.title, m.body, m.route]), [
  ["• Alice mentioned you", "Hello @ME@Example.com, look\nowner/repo", "#commit:a00000000002"],
  ["☐ An issue is assigned to you", "Fix it\nowner/repo", "#commit:a00000000003"],
  ["△ Your review is requested", "Add it\nowner/repo", "#commit:a00000000004"],
], "three items give one notification each: the glyph and the title, then line 1 and the context, and the item route");
const four = GS.notifyMessages(GS.pickNotifyItems(fresh, all, ME), "owner/repo");
eq(four.map((m) => [m.title, m.body, m.route, m.tag]), [["4 new notifications", "• Alice mentioned you\n☐ An issue is assigned to you\n△ Your review is requested\nand 1 more", "#/timeline", "summary"]],
  "more than three give one summary with the first three titles, the count of the rest and a fixed tag, that opens the timeline");
eq(GS.notifyMessages(GS.pickNotifyItems([reply], all, ME), "owner/repo").map((m) => [m.title, m.body]), [["↩ Alice commented", "Nice\nMy post · owner/repo"]],
  "a comment has its subject as line 1 and the post it answers in the context line");
eq(GS.notifyMessages(GS.pickNotifyItems([reply], fresh, ""), "owner/repo").map((m) => [m.title, m.body]), [["↩ Alice commented", "Nice\nowner/repo"]],
  "a new comment whose post is not in the window has no subject in the context line");
eq(GS.notifyMessages(GS.pickNotifyItems([assigned, review], all, ""), "owner/repo").map((m) => [m.title, m.body]),
  [["☐ Alice opened an issue", "Fix it\nowner/repo"], ["△ Alice opened a pull request", "Add it\nowner/repo"]], "without an email the title names the kind of the item and line 1 is its subject");
const commit = { commit: { short: "a00000000009", hash: "a00000000009" + "0".repeat(28), authorTime: 100, authorName: "Alice", authorEmail: "alice@example.com", subject: "Fix the parser" }, header: {}, content: "", author: "Alice", _ext: "code" };
eq(GS.notifyMessages(GS.pickNotifyItems([commit], all, ""), "owner/repo").map((m) => [m.title, m.body]), [["Alice committed", "Fix the parser\nowner/repo"]],
  "a code commit has no glyph, and its commit subject is line 1 when the item is not hydrated");
eq(GS.notifyMessages(GS.pickNotifyItems([mention], all, ME), "My Site").map((m) => [m.title, m.body]), [["• Alice mentioned you", "Hello @ME@Example.com, look\nMy Site"]],
  "the site title is the context line, not the title");

const CAROL = "carol@example.com";
const origin = { "origin-author-name": "Carol", "origin-author-email": CAROL, "origin-time": "2024-01-01T00:00:00Z" };
const imported = Object.assign(item("a0000000000c", "pm", "bob@example.com", Object.assign({ type: "issue", assignees: ME + "," + CAROL }, origin), "Imported"), { author: "Carol" });
const copy = Object.assign(item("a0000000000d", "pm", ME, Object.assign({ type: "issue", assignees: ME + "," + CAROL, adopts: "#commit:b00000000001@gitmsg/pm" }, origin), "Copy"), { author: "Carol" });
const actorRows = (items, email) => GS.notifyMessages(GS.pickNotifyItems(items, all, email), "owner/repo").map((m) => m.route + " " + m.title);
eq(actorRows([copy], ME), [], "an adopted copy of an imported item that is assigned to the adopter gives the adopter no notification");
eq(actorRows([copy], CAROL), ["#commit:a0000000000d ☐ An issue is assigned to you"], "the origin author of an adopted copy did not do the act, so the copy is not her own item");
eq(actorRows([copy], ""), ["#commit:a0000000000d ☐ Me opened an issue"], "the text of an adopted copy names the person who adopted it");
eq(actorRows([imported], ME), ["#commit:a0000000000c ☐ An issue is assigned to you"], "an imported item assigned to the reader notifies the reader");
eq(actorRows([imported], CAROL), [], "an imported item is an act of its origin author, so it is her own item");
eq(actorRows([imported], ""), ["#commit:a0000000000c ☐ Carol opened an issue"], "the text of an imported item names its origin author");
eq(actorRows([assigned], ""), ["#commit:a00000000003 ☐ Alice opened an issue"], "the text of a plain item names its git author");

const notes = [];
global.window.Notification = function (title, opts) { this.close = () => { this.closed = true; }; notes.push({ title, opts, n: this }); };
global.window.focus = () => { global.__focused = true; };
GS.showNotifications(three, "icon.svg");
eq(notes.map((n) => [n.title, n.opts.body, n.opts.icon, n.opts.tag]), three.map((m) => [m.title, m.body, "icon.svg", m.route.slice("#commit:".length)]), "each message is one browser notification with the icon and the item as its tag");
global.location.hash = "#/";
notes[1].n.onclick();
eq([global.location.hash, !!global.__focused, !!notes[1].n.closed], ["#commit:a00000000003", true, true], "a click focuses the tab, opens the item route and closes the notification");
global.window.Notification = function () { throw new TypeError("Illegal constructor"); };
let threw = null;
try { GS.showNotifications(three, ""); } catch (e) { threw = e; }
eq(threw, null, "a browser that refuses the constructor shows nothing without a throw");

const viaWorker = [];
const registration = { showNotification: (title, opts) => { viaWorker.push({ title, opts }); return Promise.resolve(); } };
const PAGE = "https://site.example/a/";
global.window.Notification = function () { throw new Error("the page constructor ran with a registration"); };
GS.showNotifications(three, "https://site.example/icon.svg", registration, PAGE).then(() => {
  eq(viaWorker.map((n) => [n.title, n.opts.body, n.opts.icon, n.opts.tag, n.opts.data]), three.map((m) => [m.title, m.body, "https://site.example/icon.svg", m.route.slice("#commit:".length), { page: PAGE, route: m.route }]),
    "with a registration each message goes through the worker with its tag, the page and the route");
  notes.length = 0;
  global.window.Notification = function (title, opts) { notes.push({ title, opts }); };
  return GS.showNotifications(three, "", { showNotification: () => Promise.reject(new TypeError("no active worker")) }, PAGE);
}).then(() => {
  eq(notes.map((n) => n.opts.body), three.map((m) => m.body), "a refused worker notification shows through the page");
  console.log(pass + " passed, " + fail + " failed");
  process.exit(fail ? 1 : 0);
});
