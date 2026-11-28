// unit_versions_feedback.js - DOM-free core units of the versions: the content of each version through resolveItems and hydration
const GS = require("../assets/gs-core.js");
let pass=0, fail=0;
function eq(a,b,msg){ if(JSON.stringify(a)===JSON.stringify(b)){pass++;} else {fail++; console.log("FAIL",msg,"got",JSON.stringify(a),"want",JSON.stringify(b));} }
const H = (s)=> (s.repeat(12)).slice(0,12); // 12-hex short
function commit(short, time, gitmsg, content){
  return { hash: (short+"0".repeat(40)).slice(0,40), short, authorName:"", authorEmail:"", authorTime:time, content, rawMessage: content+"\nGitMsg: ...", gitmsg, refs:[] };
}
console.log("=== the content has no fallback ===");
{
  const I = H("e");
  const canon = commit(I, 100, { ext: "pm", v: "0.1.0", type: "issue", state: "open" }, "Crash on start\n\nbody");
  const empty = commit(H("0"), 110, { ext: "pm", v: "0.1.0", edits: "#commit:" + I + "@gitmsg/pm", state: "closed" }, "");
  const item = GS.resolveItems([empty, canon])[0];
  eq([item.content, item.versions[1].content], ["", ""], "an edit with no content resolves to no content");
  eq(GS.itemSubject(item), "", "the subject is the latest version's, not the first version's");
  GS.hydrateItem({}, item).then(() => {
    eq([item.content, item.versions[0].content, item.versions[1].content], ["", "Crash on start\n\nbody", ""], "hydration keeps each version on its own content");
    console.log(`\n${pass} passed, ${fail} failed`);
    process.exit(fail?1:0);
  });
}
