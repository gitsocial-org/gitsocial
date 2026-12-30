#!/usr/bin/env bash
# site-shots.sh - compare the screenshots of the repository shapes at a revision with those of the work tree.
#
# The repository holds no screenshot. This script makes the two sets: it checks
# the revision out into a worktree of its own, takes its screenshots with its own
# fixture builder and binary, takes the screenshots of the work tree, and writes a
# red difference image for each pair that changed. A person looks at each change
# before a release.
#
# Usage:
#   scripts/site-shots.sh              # against the last release tag
#   scripts/site-shots.sh <revision>   # against a tag, a branch or a commit
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
base="${1:-$(git -C "$root" describe --tags --abbrev=0 --match 'v[0-9]*')}"
out="$root/.test-artifacts/site-shots"
source="$out/source"

git -C "$root" worktree remove --force "$source" >/dev/null 2>&1 || true
rm -rf "$out"
mkdir -p "$out"
git -C "$root" worktree add --detach "$source" "$base" >/dev/null
trap 'git -C "$root" worktree remove --force "$source" >/dev/null 2>&1 || true' EXIT

echo "==> screenshots of $base"
node "$source/library/core/site/sitetest/shots.js" "$out/before" >"$out/before.log" 2>&1 \
  || { echo "the screenshots of $base failed: see $out/before.log" >&2; exit 1; }
echo "==> screenshots of the work tree"
node "$root/library/core/site/sitetest/shots.js" "$out/after" >"$out/after.log" 2>&1 \
  || { echo "the screenshots of the work tree failed: see $out/after.log" >&2; grep '^FAIL' "$out/after.log" >&2 || true; exit 1; }
echo "==> differences"
node "$root/library/core/site/sitetest/shotdiff.js" "$out"
