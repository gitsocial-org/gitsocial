#!/usr/bin/env bash
# spec-links.sh - fail when a section link in specs/*.md names a heading that does not exist.
# Usage: scripts/spec-links.sh
set -o pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root/specs" || exit 1

# slugs prints the anchor of each heading of a file, by the rule of siteMDSlug and mdSlug
slugs() {
	awk '/^```|^~~~/ { fence = !fence; next }
		!fence && /^#+ / { sub(/^#+ +/, ""); s = tolower($0); gsub(/[^a-z0-9_ -]/, "", s); gsub(/ +/, "-", s); print s }' "$1"
}

fail=0
for file in *.md; do
	while IFS=$'\t' read -r line target; do
		doc="${target%%#*}"
		[ -z "$doc" ] && doc="$file"
		if [ ! -f "$doc" ] || ! slugs "$doc" | grep -qxF -- "${target#*#}"; then
			echo "spec-links: specs/$file:$line: no heading for $target"
			fail=1
		fi
	done < <(grep -noE '\]\(([A-Za-z0-9_.-]+\.md)?#[^)]+\)' "$file" | sed -E 's/^([0-9]+):\]\((.*)\)$/\1\t\2/')
done
exit $fail
