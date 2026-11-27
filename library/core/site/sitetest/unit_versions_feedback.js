// unit_versions_feedback.js - DOM-free core units across two areas:
//  - versions: the content of each version through resolveItems and hydration
//  - review feedback: prFeedback split, reviewSummary verdict tally,
//    anchorFeedback line anchoring + offscreen, suggestion-body extraction
const GS = require("../assets/gs-core.js");
let pass=0, fail=0;
function eq(a,b,msg){ if(JSON.stringify(a)===JSON.stringify(b)){pass++;} else {fail++; console.log("FAIL",msg,"got",JSON.stringify(a),"want",JSON.stringify(b));} }
function ok(c,msg){ if(c){pass++;} else {fail++; console.log("FAIL",msg);} }
const H = (s)=> (s.repeat(12)).slice(0,12); // 12-hex short
function commit(short, time, gitmsg, content){
  return { hash: (short+"0".repeat(40)).slice(0,40), short, authorName:"", authorEmail:"", authorTime:time, content, rawMessage: content+"\nGitMsg: ...", gitmsg, refs:[] };
}
console.log("=== reviewSummary + anchoring ===");
function fb(short,time,hdr,content){ return { commit: commit(short,time,hdr,content||""), header:hdr, content:content||"", effectiveTime:time }; }
const PR=H("f");
const bobApprove = fb(H("1"),10,{ext:"review",type:"feedback","pull-request":"#commit:"+PR+"@gitmsg/review","review-state":"approved"});
bobApprove.commit.authorEmail="bob@example.com";
const bobChange = fb(H("2"),20,{ext:"review",type:"feedback","pull-request":"#commit:"+PR+"@gitmsg/review","review-state":"changes-requested"});
bobChange.commit.authorEmail="bob@example.com";
const carolInline = fb(H("3"),15,{ext:"review",type:"feedback","pull-request":"#commit:"+PR+"@gitmsg/review",file:"notes.txt","new-line":"2"},"nit here");
carolInline.commit.authorEmail="carol@example.com";
const items = [bobApprove, bobChange, carolInline];
const pf = GS.prFeedback(items,PR);
eq(pf.all.length,3,"prFeedback all");
eq(pf.file.length,1,"prFeedback file");
const sum = GS.reviewSummary(pf.all,"bob@example.com,carol@example.com,dave@example.com");
eq(sum.approved,0,"latest bob change-req");
eq(sum.changesRequested,1,"bob change-req counted");
eq(sum.pending,2,"carol+dave pending (no verdict)");
ok(sum.isBlocked,"blocked");
ok(!sum.isApproved,"not approved");
const bobChip = sum.reviewers.find(r=>r.email==="bob@example.com");
const carolChip = sum.reviewers.find(r=>r.email==="carol@example.com");
eq(bobChip.state,"changes-requested","bob chip latest");
eq(carolChip.state,"commented","carol commented chip");

const hunks=[{lines:[{op:"eq",oldN:1,newN:1,line:"a"},{op:"add",oldN:null,newN:2,line:"b"},{op:"del",oldN:2,newN:null,line:"c"}]}];
const anc = GS.anchorFeedback(pf.file, hunks);
eq([...anc.byKey.keys()],["n2"],"anchor on n2");
eq(anc.offscreen.length,0,"none offscreen");
const offFb = fb(H("4"),16,{ext:"review",type:"feedback",file:"notes.txt","new-line":"99"},"way out");
const anc2 = GS.anchorFeedback([offFb],hunks);
eq(anc2.offscreen.length,1,"offscreen when line not visible");
eq(GS.feedbackAnchorKey({"new-line":"1","new-line-end":"2"}),"n1","range anchors at start new-line");
eq(GS.feedbackAnchorKey({"old-line":"2"}),"o2","old-line key");
eq(GS.suggestionBody("do this\n```suggestion\nnew line\n```\n"),"new line","suggestion body extract");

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
