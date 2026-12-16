#!/usr/bin/env bash
# fixture.sh - build the self-contained showcase static-site fixture.
#
# Reconstructs a thread-demo-equivalent bucket plus a tiny upstream (other-demo)
# entirely from bin/gitsocial + git + the disk-backed locals3 server, so the
# default site-test battery has a reproducible served surface with no scratchpad
# dependence. All state is isolated under <out> (its own XDG_CONFIG_HOME, and its
# --cache-dir and GITSOCIAL_CACHE_DIR, which the remote helper of a plain git push
# reads); the real user config and cache are never touched. Idempotent: a
# second run is a no-op while the served manifest is present.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
out="${1:-$here/.fixture}"
mkdir -p "$out"
out=$(cd "$out" && pwd)
served="$out/served"
marker="$served/thread-demo/.gitsocial/refs.json"
stampfile="$out/.stamp"
. "$here/fixture-lib.sh"

# A stale stamp would let the suites validate HTML a previous binary wrote, so a
# negative assertion would pass against content nothing under test produced.
stamp=$(fixture_stamp "$here/fixture.sh")

if [ -f "$marker" ] && [ "$(cat "$stampfile" 2>/dev/null)" = "$stamp" ] && [ -d "$served/interrupted-demo" ] && [ -d "$served/extended-demo" ] && [ -d "$served/sparse-demo" ] && [ -d "$served/merged-demo" ] && [ -d "$served/packed-demo/objects/pack" ] && [ -d "$served/refdelta-demo/objects/pack" ] && [ -d "$served/place-demo" ]; then
	echo "fixture present: $served"
	exit 0
fi
# Everything under <out> is regenerated below, so it all goes: a per-workspace
# list drifts as buckets are added (a leftover workspace re-inits, its commit
# finds nothing to commit, and the build dies half-built).
rm -rf "${out:?}"/* "$stampfile" "$out/.tick"
mkdir -p "$served" "$out/xdg"

fixture_build_bins
fixture_start_locals3
# Lower the sealed-shard size so this small fixture produces a MULTI-shard items
# and bodies index (immutable sealed shards + head + manifest), exercising the
# reader's eager-set (newest shard + head) plus on-demand older-shard loading.
# Unset in production, where the shard size stays 4000.
export GITSOCIAL_SITE_SHARD_COUNT="${GITSOCIAL_SITE_SHARD_COUNT:-4}"

# FIXTURE_EPOCH bases the fixture's own clock ten minutes back. Every commit
# takes its own second from it, so a newest-first list never falls back to the
# sha tiebreak between two items a wall clock wrote in the same second.
FIXTURE_EPOCH=$(( $(date +%s) - 900 ))
tickfile="$out/.tick"
# stamp_clock advances the fixture clock one second and exports it to git. The
# counter lives in a file, since half the builder's calls run in a subshell that
# reads an id back and would drop a shell variable's increment.
stamp_clock() {
	local tick=$(( $(cat "$tickfile" 2>/dev/null || echo 0) + 1 ))
	printf '%s\n' "$tick" >"$tickfile"
	export GIT_AUTHOR_DATE="$((FIXTURE_EPOCH + tick)) +0000"
	export GIT_COMMITTER_DATE="$GIT_AUTHOR_DATE"
}
# gg runs the binary against the current workspace $W on the next clock tick.
gg() { stamp_clock; "$bin" --cache-dir "$cache" -C "$W" "$@"; }
# gcommit stages the workspace and commits it on the next clock tick.
gcommit() { stamp_clock; git -C "$W" add -A; git -C "$W" commit -qm "$1"; }
# idof extracts the first 12-hex commit short hash from a command's output.
idof() { grep -oE '#commit:[0-9a-f]{12}' | head -1 | cut -d: -f2; }

# ---- upstream workspace: other-demo (Grace Hopper) ----
W="$out/other-demo"
mkdir -p "$W"
git init -q -b main "$W"
ident "Grace Hopper" "grace@example.com"
printf 'other-demo\n' >"$W/README.md"
gcommit "Initial commit"
gg social init >/dev/null
UP=$(gg --json social post "Original upstream idea: loose-object readers over dumb HTTP." | idof)
gg remote add "s3://$HOST/other-demo" >/dev/null
# The site is guard-gated (default off): a site pass reads publish from the config
# ref of the bucket, so the config ref is pushed with no maintenance and the site is
# built by `push --site-only`. Pages stay off, so
# other-demo doubles as the guards-off page fixture (zero page keys).
gg config site set publish true >/dev/null
git -C "$W" push -q origin main
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
GITSOCIAL_S3_DEFER_MAINTENANCE=1 git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null

# ---- main workspace: thread-demo (Ada Lovelace) ----
W="$out/thread-demo"
mkdir -p "$W"
git init -q -b main "$W"
ident "Ada Lovelace" "ada@example.com"
# The README carries the shape a real one has — a hero div, a badge image, a
# heading, a list, an in-page anchor, a link to a file page — because the front page PRE-RENDERS it
# (site_markdown.go) and verify_upgrade_boot.js asserts the served structure
# against what the app's home view renders from the same blob.
printf '<div align="center">\n  <img src="https://img.example.com/badge.svg" alt="build badge">\n  <h1>thread-demo</h1>\n</div>\n\nShowcase fixture.\n\n## About\n\n- rendered on the served page\n- and again in the app\n\n[About](#about)\n\n[Notes](notes.txt)\n' >"$W/README.md"
gcommit "Initial commit: README"
printf 'one\ntwo\n' >"$W/notes.txt"
gcommit "Add notes"
printf 'one\ntwo\nthree\n' >"$W/notes.txt"
# A commit with a body, so the timeline shows its excerpt from bodies/code (verify_pages.js).
gcommit $'Extend notes\n\nA third line, so the notes count to three.'
# Source files in non-base languages, so the reader lazy-loads their grammars
# (grammars/prism-python.js, prism-rust.js) when a visitor opens them; the shell
# ships every grammar file (E1 coverage: verify_grammars.js / verify_site_features.js).
printf 'def main():\n    print("hello")\n' >"$W/hello.py"
printf 'fn main() {\n    println!("hi");\n}\n' >"$W/main.rs"
gcommit "Add python and rust sources"

gg social init >/dev/null
gg pm init >/dev/null
gg review init >/dev/null
gg memo project init >/dev/null

# social: three posts, a comment thread with a reply and reply-to-reply.
P1=$(gg --json social post "Shipping the S3 static site reader this week." | idof)
gg social post "Anyone tried the new thread view yet?" >/dev/null
gg social post "Docs update landed for the ref grammar." >/dev/null
C1=$(gg --json social comment "$P1" "Congrats, this is huge!" | idof)
gg social comment "$P1" "What about generation-mode buckets?" >/dev/null
gg social comment "$P1" "Looking forward to trying it." >/dev/null
R1=$(gg --json social comment "$C1" "Thanks, appreciate it!" | idof)
gg social comment "$R1" "Seconded, well earned." >/dev/null
# A comment on a code commit, a parent that the site cannot open, so the item page shows the quote the comment carries.
gg social comment "#commit:$(git -C "$W" rev-parse --short=12 main)@main" "A reply to a code commit." >/dev/null

# social: markdown + multi-line posts (richer render coverage).
gg social post "# Release notes

**Highlights** this week:

- loose-object reader
- thread view

\`\`\`go
fmt.Println(\"ship it\")
\`\`\`" >/dev/null
gg social post "$(printf 'first line\nsecond line\nthird line')" >/dev/null

# pm: fixture issue with two cross-extension social comments.
ISSUE=$(gg --json pm issue create "Static site: thread view needs live fixture" -l "kind/task" | idof)
gg social comment "$ISSUE" "I can build the fixture this week." >/dev/null
gg social comment "$ISSUE" "Great, assign it to me." >/dev/null

# pm: an issue with a three-version edit chain (create, retitle+body, close).
ONB=$(gg --json pm issue create "Improve onboarding docs" | idof)
gg pm issue edit "$ONB" --subject "Improve onboarding and setup docs" --body "Expand the README with a quickstart and troubleshooting section." >/dev/null
gg pm issue close "$ONB" >/dev/null

# pm: milestone + sprint + linked issues + statuses.
MS=$(gg --json pm milestone create "v1.0 Launch" --due 2026-09-01 | idof)
SP=$(gg --json pm sprint create "Sprint 1: Foundations" --start 2026-07-01 --end 2026-07-14 | idof)
I1=$(gg --json pm issue create "Design the storage layout" -m "$MS" -s "$SP" -l "kind/task,status/review" | idof)
gg pm issue create "Implement the fetch loop" -m "$MS" -s "$SP" -l "kind/feature,status/in-progress" >/dev/null
gg pm issue create "Write the onboarding guide" -m "$MS" -l "kind/task" >/dev/null
gg pm issue create "Ship v1.0" -m "$MS" -l "kind/feature,status/in-progress" >/dev/null
gg pm issue close "$I1" >/dev/null
# An eighth open issue, so the Open column of the board passes its cap of seven cards.
gg pm issue create "Fill the open column of the board" >/dev/null

# pm: an epic with two sub-issues and a grandchild; one sub closed.
EPIC=$(gg --json pm issue create "Epic: Reader UX" -l "kind/story,status/in-progress" | idof)
KBD=$(gg --json pm issue create "Sub: keyboard navigation" --parent "$EPIC" -l "kind/task" | idof)
DARK=$(gg --json pm issue create "Sub: dark mode polish" --parent "$EPIC" -l "kind/task,status/review" | idof)
gg pm issue create "Sub-sub: focus ring tokens" --parent "$DARK" -l "kind/task" >/dev/null
gg pm issue close "$KBD" >/dev/null

# review: a PR with inline feedback from two reviewers, an approval and a
# change request; feedback is authored under distinct reviewer identities.
git -C "$W" switch -q -c feature/notes-expand
printf 'one\ntwo\nthree\nline four (added, documented)\nfive\n' >"$W/notes.txt"
gcommit "Expand and edit notes"
git -C "$W" switch -q main
HEADTIP=$(git -C "$W" rev-parse feature/notes-expand | cut -c1-12)
PR=$(gg --json review pr create "Expand notes with more lines" --base '#branch:main' --head '#branch:feature/notes-expand' --reviewers bob@example.com,carol@example.com --allow-unpublished-head | idof)
ident "Bob Reviewer" "bob@example.com"
gg review feedback comment "This wording is clearer, nice." --pr "$PR" --commit "$HEADTIP" --file notes.txt --new-line 2 >/dev/null
ident "Carol Critic" "carol@example.com"
gg review feedback comment $'Consider a more descriptive line here.\n\n```suggestion\nline four (added, documented)\n```' --pr "$PR" --commit "$HEADTIP" --file notes.txt --new-line 4 --suggest >/dev/null
ident "Bob Reviewer" "bob@example.com"
gg review feedback comment "These two new lines could be a bulleted list." --pr "$PR" --commit "$HEADTIP" --file notes.txt --new-line 4 --new-line-end 5 >/dev/null
gg review feedback approve "$PR" -m "Looks good overall, thanks!" >/dev/null
ident "Carol Critic" "carol@example.com"
gg review feedback request-changes "$PR" -m "Please address the suggestion before merge." >/dev/null
ident "Ada Lovelace" "ada@example.com"

# memo: three project-tier memos with area/kind labels.
gg memo create "Cache invalidation policy" --scope project --labels "area/cache,kind/policy" >/dev/null
gg memo create "Why loose objects over dumb HTTP" --scope project --labels "area/objstore" >/dev/null
gg memo create "Effective author rule" --scope project --labels "area/protocol,kind/note" >/dev/null

# cross-repo quote of the upstream post.
gg remote add "s3://$HOST/thread-demo" >/dev/null
gg social fetch "s3://$HOST/other-demo" >/dev/null
QT=$(gg --json social quote "s3://$HOST/other-demo#commit:$UP@gitmsg/social" "Great point from upstream, quoting for the thread." | idof)
# A reply on the quote, so its item page has a quote box and a thread.
gg social comment "$QT" "Agreed, it holds here too." >/dev/null

# a lightweight and an annotated tag, so the site's Tags page has both shapes
# (the annotated tag must be peeled through its tag object to a commit), plus
# an earlier tag two commits back so the tag page's commits-since-previous-tag
# list and files-changed-since-previous-tag diff have a real span to render.
git -C "$W" tag v0.9 main~2
git -C "$W" tag v1.0-light main
git -C "$W" tag -a v1.0 -m "First public release" main

# publish content branches, tags, then a curated list, then the site shell.
# main + feature/notes-expand carry plain (non-gitmsg) code commits, so the site
# push below builds the single CODE items index (.gitsocial/site/items/code/,
# with its bodies at bodies/code/) that the reader's timeline sources code commits from
# without a per-commit loose-object walk (verify_site_features.js code-index
# assertions; the multi-branch attribution rides on main vs feature/notes-expand).
git -C "$W" push -q origin main
git -C "$W" push -q origin feature/notes-expand
git -C "$W" push -q origin 'refs/tags/*:refs/tags/*'
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
gg social list create curated -n "Curated Follows" >/dev/null
gg social list add curated https://github.com/acme/widgets -b main >/dev/null
gg social list add curated "s3://$HOST/other-demo" -b main >/dev/null
# forks: register more than the site's FORKS_CAP (10) so the config page's forks
# section exercises the "Show all N forks" expand control + filter (G5). Each
# fork ref's commit time drives the most-recently-updated ordering.
for i in $(seq 1 12); do
	gg fork add "s3://$HOST/fork-$i" >/dev/null 2>&1 || true
done
# removed state refs: a member, a list and a fork whose ref tip is a tombstone,
# which the site must not show (verify_pages.js, verify_site_features.js).
gg social list add curated https://github.com/acme/removed -b main >/dev/null
gg social list remove curated https://github.com/acme/removed >/dev/null
gg social list create dropped -n "Dropped List" >/dev/null
gg social list add dropped https://github.com/acme/dropped -b main >/dev/null
gg social list delete dropped >/dev/null
gg fork add "s3://$HOST/fork-removed" >/dev/null
gg fork remove "s3://$HOST/fork-removed" >/dev/null

# site customization: title, accent (light + dark), and a tiny 1x1 PNG favicon,
# so the reader applies the overrides (verify_site_features.js customization checks). The favicon
# is a bucket key: a minimal transparent PNG uploaded with remote put, then
# referenced by that key, exercising the same path a real favicon takes.
openssl base64 -d -A >"$out/favicon-src.png" <<'PNG'
iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+M8AAAMCAf8QO7uMAAAAAElFTkSuQmCC
PNG
gg config site set title "Thread Demo" >/dev/null
gg config site set accent "#0a7" >/dev/null
gg config site set accentDark "#0dd" >/dev/null
gg remote put favicon.png "$out/favicon-src.png" >/dev/null
gg config site set favicon "favicon.png" >/dev/null
# The publish/pages guards (both default off) + the site base URL enable the
# static site AND the crawlable HTML page layer (verify_html_pages.js). The url
# carries the build-time locals3 port; suites derive the base from
# site-config.json rather than hardcoding it.
gg config site set publish true >/dev/null
gg config site set pages true >/dev/null
# notes.txt is not a document by the selection rule (markdown or a convention
# name), so the file pages the suites expect come through the include override.
gg config site set filesInclude "*.txt" >/dev/null
# The Chrome captures run on virtual time, which waits for network fetches and not for Cache API work, so the store is off in the bucket they read.
gg config site set objectStore false >/dev/null
gg config site set url "http://127.0.0.1:$port/thread-demo/" >/dev/null
git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null

# ---- interrupted-push buckets (repair coverage) ----
# Both are built, then their items manifest is removed, simulating a push
# interrupted before the manifest write. interrupted-demo is served in that
# state (the reader must fall back to its bounded loose-object walk);
# healed-demo takes one more incremental push, whose repair state machine
# restores the manifest from the surviving artifacts.
for B in interrupted-demo healed-demo; do
	W="$out/$B"
	mkdir -p "$W"
	git init -q -b main "$W"
	ident "Ada Lovelace" "ada@example.com"
	printf '%s\n' "$B" >"$W/README.md"
	gcommit "Initial commit"
	gg social init >/dev/null
	gg social post "First post before the interruption." >/dev/null
	gg social post "Second post before the interruption." >/dev/null
	gg remote add "s3://$HOST/$B" >/dev/null
	# publish guard: locally for `push --site-only`, and pushed (refs/gitmsg/*) so
	# healed-demo's later plain heal push runs the helper's maintenance.
	gg config site set publish true >/dev/null
	git -C "$W" push -q origin main
	git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
	git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
	gg push --site-only >/dev/null
	rm -f "$served/$B/.gitsocial/site/items/social/manifest.json" \
		"$served/$B/.gitsocial/site/items/social/manifest.json.gsenc"
done
W="$out/healed-demo"
gg social post "Post after the interruption heals the artifacts." >/dev/null
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'

# ---- resumable-bootstrap buckets (cursor coverage) ----
# Both branches exceed a test-lowered per-push walk budget, so the first index
# push seals only the newest budget prefix and leaves a cursor (complete:false).
#   - partial-demo is served in that partial state: the timeline and recent
#     (light) search must work from the servable newest prefix, and the
#     "search older items" affordance must report the coverage is limited to the
#     bootstrapped prefix.
#   - extended-demo takes one more `push --site-only`, whose backfill prepends the next
#     older segment, so its manifest covers strictly more history than partial's.
# The budget override is scoped to this block so the other fixtures (all below
# the budget) keep single-push, complete indexes. Unset in production.
export GITSOCIAL_SITE_WALK_BUDGET="${GITSOCIAL_SITE_WALK_BUDGET:-6}"
for B in partial-demo extended-demo; do
	W="$out/$B"
	mkdir -p "$W"
	git init -q -b main "$W"
	ident "Ada Lovelace" "ada@example.com"
	printf '%s\n' "$B" >"$W/README.md"
	gcommit "Initial commit"
	gg social init >/dev/null
	# More posts than the budget, so one index push cannot reach the branch root.
	for i in $(seq 1 14); do
		gg social post "Post number $i in the resumable bootstrap chain." >/dev/null
	done
	gg remote add "s3://$HOST/$B" >/dev/null
	gg config site set publish true >/dev/null
	git -C "$W" push -q origin main
	git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
	# No maintenance for the config ref, so only `push --site-only` advances the bootstrap.
	GITSOCIAL_S3_DEFER_MAINTENANCE=1 git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
	gg push --site-only >/dev/null
done
# extended-demo gets one more push, advancing its bootstrap by one segment.
W="$out/extended-demo"
gg push --site-only >/dev/null
unset GITSOCIAL_SITE_WALK_BUDGET

# ---- sparse-demo: a repo with PM issues but NO social/review/release/memo corpus
# (only the pm extension initialized). The merged timeline and interaction-count
# load must degrade gracefully over the absent branches — no eternal "Loading…"
# (G9 regression guard: a missing per-extension corpus must not wedge the feed).
W="$out/sparse-demo"
mkdir -p "$W"
git init -q -b main "$W"
ident "Ada Lovelace" "ada@example.com"
printf 'sparse-demo\n' >"$W/README.md"
gcommit "Initial commit"
gg pm init >/dev/null
gg pm issue create "Only-issue repo: no social corpus at all" -l "kind/task" >/dev/null
gg pm issue create "Second issue so the board has cards" -l "kind/feature" >/dev/null
gg remote add "s3://$HOST/sparse-demo" >/dev/null
gg config site set publish true >/dev/null
git -C "$W" push -q origin main
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null

# ---- merged-demo: a MERGED PR whose head branch is deleted and never published,
# so its head tip survives only as the merge commit's SECOND parent on main. The
# site can't resolve base-tip/head-tip here (the head branch ref is absent), so
# this is the shape only prDiffSection's merge-base..merge-head path can render.
W="$out/merged-demo"
mkdir -p "$W"
git init -q -b main "$W"
ident "Ada Lovelace" "ada@example.com"
printf 'main\n' >"$W/README.md"
gcommit "Initial commit"
gg review init >/dev/null
gg remote add "s3://$HOST/merged-demo" >/dev/null
gg config site set publish true >/dev/null
# feature branch adds CHANGELOG.md; main then advances so the merge is a true
# merge commit (head tip = merge^2, reachable from no published branch ref).
git -C "$W" switch -q -c feature/changelog
printf '# Changelog\n\n- first entry\n- second entry\n' >"$W/CHANGELOG.md"
gcommit "Add CHANGELOG"
git -C "$W" switch -q main
printf 'main\nmore\n' >"$W/README.md"
gcommit "Touch README on main"
MPR=$(gg --json review pr create "Add a changelog" --base '#branch:main' --head '#branch:feature/changelog' --allow-unpublished-head | idof)
gg review pr merge "$MPR" >/dev/null
git -C "$W" branch -q -D feature/changelog
git -C "$W" push -q origin main
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null

# ---- packed-demo: a bucket whose git objects live in PACKFILES, not loose keys.
# The pack threshold is lowered to 1 so every push packs (production packs only
# from 1000 objects up), which is the shape the browser's pack reader has to
# serve: commit bodies from the pack map's byte ranges, trees and blobs through
# the pack index with delta resolution. State refs (refs/gitmsg/*) pack like
# everything else, so config/list/fork reads resolve out of the packs too.
#
# notes.txt is generated at a size that git actually deltifies. A two-line file
# is stored whole in every revision, which would leave the reader's OFS_DELTA /
# REF_DELTA resolution untested while looking covered. Size alone is not enough
# either: revisions that all differ from each other by the same amount get
# deltified against one common base, leaving every chain at depth 1 and the
# reader's chain walk untested. Each revision therefore rewrites a further
# seventh of the lines, so a revision's nearest base is the one before it and the
# pack builds a real chain. Both invariants are asserted below, not assumed, and
# verify_packfiles.js re-checks them bucket-side.
#
# The data/ directory exists to push the content pack's index past the reader's
# index-head request, so a tree or blob read there takes the fanout-bounded
# RANGE path rather than receiving the full index in the head. A fixture of a
# handful of objects would only ever exercise the small-index shortcut.
notes_seed() {
	awk 'BEGIN{for(i=1;i<=350;i++) printf "notes line %04d: packed content for the browser pack reader\n", i}'
}
notes_revise() {
	awk -v r="$1" 'NR % 7 == r % 7 { printf "notes line %04d: rewritten by revision %d\n", NR, r; next } { print }' "$2"
}
W="$out/packed-demo"
mkdir -p "$W/data"
git init -q -b main "$W"
# No background maintenance: its repack can run before the push, which then reuses chains of depth 1.
git -C "$W" config maintenance.auto false
ident "Ada Lovelace" "ada@example.com"
printf '# packed-demo\n\nEvery git object here lives in a packfile.\n' >"$W/README.md"
for i in $(seq 1 3000); do
	printf 'sample record %03d for the packed content corpus\n' "$i" >"$W/data/record-$i.txt"
done
gcommit "Initial commit: README"
notes_seed >"$W/notes.txt"
gcommit "Add notes"
notes_revise 2 "$W/notes.txt" >"$W/notes.next" && mv "$W/notes.next" "$W/notes.txt"
gcommit "Amend notes"
notes_revise 3 "$W/notes.txt" >"$W/notes.next" && mv "$W/notes.next" "$W/notes.txt"
gcommit "Revise notes"
notes_revise 4 "$W/notes.txt" >"$W/notes.next" && mv "$W/notes.next" "$W/notes.txt"
printf 'gamma tail appended by the final revision\n' >>"$W/notes.txt"
gcommit "Extend notes"
gg social init >/dev/null
gg pm init >/dev/null
gg social post "Commit bodies read straight out of a packfile." >/dev/null
gg social post "Trees and blobs resolve through the pack index." >/dev/null
gg pm issue create "Packed bucket: verify the browser reader" -l "kind/task" >/dev/null
gg remote add "s3://$HOST/packed-demo" >/dev/null
gg config site set publish true >/dev/null
export GITSOCIAL_S3_PACK_THRESHOLD=1
git -C "$W" push -q origin main
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null
unset GITSOCIAL_S3_PACK_THRESHOLD

# The delta-resolution tests are vacuous unless a pack really carries a delta,
# and whether git deltifies depends on content size. Fail the build here rather
# than let the suite pass green on packs of whole objects. Depth matters too: at
# depth 1 the reader never walks a chain, so the deepest chain is asserted as
# well. verify-pack -v prints "<sha> <type> <size> <packed> <offset> <depth>
# <base>" for a deltified entry.
deltas=0
depth=0
for idx in "$served"/packed-demo/objects/pack/*.idx; do
	[ -e "$idx" ] || continue
	n=$(git verify-pack -v "$idx" | awk 'NF>=7 && ($2=="blob" || $2=="tree")' | wc -l)
	d=$(git verify-pack -v "$idx" | awk 'NF>=7 {if ($6+0 > m) m = $6+0} END{print m+0}')
	deltas=$((deltas + n))
	[ "$d" -gt "$depth" ] && depth=$d
done
[ "$deltas" -gt 0 ] || { echo "packed-demo carries no deltified objects; the pack reader's delta path would go untested" >&2; exit 1; }
[ "$depth" -gt 1 ] || { echo "packed-demo's deepest delta chain is $depth; the reader's chain walk would go untested" >&2; exit 1; }
idxbytes=$(wc -c <"$(ls -S "$served"/packed-demo/objects/pack/*.idx | head -1)")
[ "$idxbytes" -gt 65536 ] || { echo "packed-demo's largest pack index is $idxbytes bytes; at 64 KiB or less the reader reads it whole, so its ranged index path would go untested" >&2; exit 1; }

# ---- refdelta-demo: the same objects in a REF_DELTA pack.
# gitsocial always packs with --delta-base-offset, so its own buckets only ever
# carry OFS_DELTA. A reader that got REF_DELTA wrong would still pass every test
# above, so one bucket is built by hand from `git pack-objects` with the
# delta-base-offset extension turned OFF, so bases are named by sha. The setting
# is passed EXPLICITLY rather than relied on being unset: pack.useDeltaBaseOffset
# defaults to true in git, and any of the config files in scope could set it, in
# which case this bucket would be a second OFS_DELTA fixture, unnoticed. Objects
# only — no refs and no site artifacts — since the suite addresses it by sha.
R="$served/refdelta-demo"
mkdir -p "$R/objects/pack" "$R/objects/info" "$out/refdelta"
git -C "$W" rev-list --objects --all | awk '{print $1}' |
	git -C "$W" -c pack.useDeltaBaseOffset=false pack-objects -q --depth=50 --window=50 "$out/refdelta/pack" >/dev/null
refname=$(basename "$(ls "$out/refdelta"/pack-*.pack)" .pack)
cp "$out/refdelta/$refname.pack" "$out/refdelta/$refname.idx" "$R/objects/pack/"
printf 'P %s.pack\n\n' "$refname" >"$R/objects/info/packs"
# Count the entries that are REF_DELTA (pack entry type 7), not merely
# deltified: `git verify-pack -v` prints the same columns for both encodings, so
# a pack of OFS_DELTAs would satisfy a delta count while testing nothing new.
# The type nibble is the high nibble of the first byte at the entry's offset.
refdeltas=0
otherdeltas=0
for off in $(git verify-pack -v "$R/objects/pack/$refname.idx" | awk 'NF>=7 {print $5}'); do
	byte=$(dd if="$R/objects/pack/$refname.pack" bs=1 skip="$off" count=1 2>/dev/null | od -An -tu1 | tr -d ' ')
	if [ $(((byte >> 4) & 7)) -eq 7 ]; then refdeltas=$((refdeltas + 1)); else otherdeltas=$((otherdeltas + 1)); fi
done
[ "$refdeltas" -gt 0 ] && [ "$otherdeltas" -eq 0 ] || { echo "refdelta-demo carries $refdeltas REF_DELTA and $otherdeltas other delta entries; the reader's REF_DELTA path would go untested" >&2; exit 1; }

# ---- place-demo: more posts than one timeline window, so a return to the timeline loads two windows (verify_place.js).
W="$out/place-demo"
mkdir -p "$W"
git init -q -b main "$W"
ident "Ada Lovelace" "ada@example.com"
printf 'place-demo\n' >"$W/README.md"
gcommit "Initial commit"
gg social init >/dev/null
for i in $(seq 1 70); do
	# Each tenth post is longer than the clamp, so the text button changes the height of its card.
	case $i in *0) text=$(printf 'Place post number %s.\n' "$i"; printf '\nA paragraph of a long post.\n%.0s' 1 2 3 4 5 6 7 8) ;; *) text="Place post number $i." ;; esac
	gg social post "$text" >/dev/null
done
gg remote add "s3://$HOST/place-demo" >/dev/null
gg config site set publish true >/dev/null
gg config site set pages true >/dev/null
gg config site set objectStore false >/dev/null
gg config site set url "http://127.0.0.1:$port/place-demo/" >/dev/null
git -C "$W" push -q origin main
git -C "$W" push -q origin 'refs/heads/gitmsg/*:refs/heads/gitmsg/*'
git -C "$W" push -q origin 'refs/gitmsg/*:refs/gitmsg/*'
gg push --site-only >/dev/null

# Written last, so only a fixture that built all the way through is reusable.
printf '%s\n' "$stamp" >"$stampfile"

echo "fixture built: $served"
echo "  buckets: thread-demo, other-demo, interrupted-demo, healed-demo, partial-demo, extended-demo, sparse-demo, merged-demo, packed-demo, refdelta-demo, place-demo"
