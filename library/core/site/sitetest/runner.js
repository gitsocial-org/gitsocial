// runner.js - build the fixture, serve it, run the site-test battery.
//
// One tier, self-contained: DOM-free unit suites plus suites that drive the
// showcase fixture this runner builds (fixture.sh) and serves (serve.js) on an
// ephemeral port. Exits nonzero on any suite failure. With --unit it runs only
// the unit suites, with no fixture and no server.
const { spawn, spawnSync } = require("child_process");
const path = require("path");

const here = __dirname;

// Default battery: order is unit-first (no server) then fixture-backed.
const DEFAULT = [
  "unit_resolve.js",
  "unit_resolve_pure.js",
  "unit_resolve_adapters.js",
  "unit_parse_linear.js",
  "unit_one_reader.js",
  "unit_versions_feedback.js",
  "unit_timeline_hydration.js",
  "unit_deep_index.js",
  "unit_timeline_merges.js",
  "unit_pm_search.js",
  "unit_graph_order.js",
  "unit_lists_config_analytics.cjs",
  "unit_state_tombstones.js",
  "unit_render_markdown.js",
  "unit_render_cards.js",
  "unit_render_code.js",
  "unit_grammar_base.js",
  "unit_render_detail.js",
  "unit_parity.js",
  "unit_object_store.js",
  "unit_pack_probe.js",
  "unit_fetch_abort.js",
  "unit_nav_counts.js",
  "unit_issues_view.js",
  "unit_place.js",
  "unit_marks.js",
  "unit_notify_permission.js",
  "unit_notify_filter.js",
  "unit_notify_seen.js",
  "unit_notify_poll.js",
  "unit_notify_sw.js",
  "unit_shotdiff.js",
  "verify_403.js",
  "verify_threads.js",
  "verify_memos.js",
  "verify_pages.js",
  "verify_html_pages.js",
  "verify_upgrade_boot.js",
  "verify_items_shards.js",
  "verify_interrupted_push.js",
  "verify_partial_bootstrap.js",
  "verify_stale_index_bounds.js",
  "verify_stale_index_detail.js",
  "verify_stale_index_routes.js",
  "verify_site_features.js",
  "verify_code_index.js",
  "verify_branch_log_index.js",
  "verify_grammars.js",
  "verify_sparse_repo.js",
  "verify_merged_diff.js",
  "verify_range_walk.js",
  "verify_route_supersede.js",
  "verify_packfiles.js",
  "verify_fork_pulls.js",
  "verify_absent_keys.js",
  "verify_prism_deadline.js",
  "verify_request_budget.js",
  "verify_object_store.js",
  "verify_styles.js",
  "verify_place.js",
];

// runSuite spawns one suite under node with the given origin and returns its
// tally parsed from the trailing "N passed, M failed" line.
function runSuite(file, origin) {
  const env = Object.assign({}, process.env, { GS_SITE_ORIGIN: origin });
  const res = spawnSync(process.execPath, [path.join(here, file)], { env, encoding: "utf8" });
  const out = (res.stdout || "") + (res.stderr || "");
  const m = out.match(/(\d+) passed, (\d+) failed/);
  const passed = m ? Number(m[1]) : 0;
  const failed = m ? Number(m[2]) : 0;
  const ok = res.status === 0 && failed === 0 && m != null;
  return { file, passed, failed, ok, out };
}

// startServer launches serve.js over root and resolves once it prints its port.
function startServer(root) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [path.join(here, "serve.js"), root, "0"], { stdio: ["pipe", "pipe", "inherit"] });
    let buf = "";
    child.stdout.on("data", (d) => {
      buf += d;
      const m = buf.match(/listening (\d+)/);
      if (m) resolve({ child, port: Number(m[1]) });
    });
    child.on("exit", (c) => reject(new Error("serve.js exited early: " + c)));
    setTimeout(() => reject(new Error("serve.js did not start")), 5000);
  });
}

// summarize prints a table and returns the number of failed suites.
function summarize(title, results) {
  console.log("\n" + title);
  console.log("  " + "suite".padEnd(32) + "pass  fail  result");
  let bad = 0;
  for (const r of results) {
    if (!r.ok) bad++;
    console.log("  " + r.file.padEnd(32) + String(r.passed).padStart(4) + "  " + String(r.failed).padStart(4) + "  " + (r.ok ? "ok" : "FAIL"));
  }
  return bad;
}

// unlistedSuites names each unit_ or verify_ suite of this directory that DEFAULT does not hold, so no suite runs in no tier.
function unlistedSuites() {
  return require("fs").readdirSync(here).filter((f) => /^(unit|verify)_.*\.c?js$/.test(f) && !DEFAULT.includes(f));
}

// runUnit runs the suites that need no fixture and no server; the gate calls it.
function runUnit() {
  const results = DEFAULT.filter((f) => f.startsWith("unit_")).map((f) => {
    const r = runSuite(f, "");
    if (!r.ok) process.stdout.write(r.out);
    return r;
  });
  const bad = summarize("Unit suites", results);
  console.log("\n" + (bad === 0 ? "ALL GREEN" : bad + " suite(s) FAILED"));
  process.exit(bad === 0 ? 0 : 1);
}

async function main() {
  const unlisted = unlistedSuites();
  if (unlisted.length) { console.log("FAIL the runner does not list " + unlisted.join(", ")); process.exit(1); }
  if (process.argv.includes("--unit")) runUnit();
  const fixtureHome = path.join(here, ".fixture");
  // Build (or reuse) the showcase fixture.
  const fx = spawnSync("bash", [path.join(here, "fixture.sh"), fixtureHome], { stdio: "inherit" });
  if (fx.status !== 0) { console.error("fixture build failed"); process.exit(1); }

  const served = path.join(fixtureHome, "served");
  const { child, port } = await startServer(served);
  const origin = "http://127.0.0.1:" + port;

  let failedSuites = 0;
  const defResults = DEFAULT.map((f) => {
    const r = runSuite(f, origin);
    if (!r.ok) process.stdout.write(r.out);
    return r;
  });
  failedSuites += summarize("Default tier (fixture: " + origin + ")", defResults);

  child.kill();
  console.log("\n" + (failedSuites === 0 ? "ALL GREEN" : failedSuites + " suite(s) FAILED"));
  process.exit(failedSuites === 0 ? 0 : 1);
}
main().catch((e) => { console.error(e); process.exit(1); });
