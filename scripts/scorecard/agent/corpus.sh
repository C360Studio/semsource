#!/usr/bin/env bash
# Corpora for the agent measurement (#818): the trees corpus-rel.sh and
# corpus-osh-rel.sh build, with the pinned commits' history and nothing later.
#
#   scripts/scorecard/agent/corpus.sh <sem|osh> <target-dir>
#
# corpus-rel.sh clones whole repositories, and semsource's later commits hold the
# answer keys. An agent with git would read them there, so each repository here is
# fetched at its pin alone: one commit, its ancestors, no other ref. The same tree
# serves the stack and the baseline container.
set -euo pipefail
usage="usage: corpus.sh <sem|osh> <target-dir>"
which="${1:?$usage}"
target="${2:?$usage}"
here="$(cd "$(dirname "$0")/.." && pwd)"
case "$which" in
sem) repos=$(sed -n 's/^\t"\(github-com-[^ ]* https:[^ ]* [0-9a-f]\{40\}\)"$/\1/p' "$here/corpus-rel.sh") ;;
osh) repos="github-com-opensensorhub-osh-core $(sed -n 's/^OSH_REPO="\(.*\)"$/\1/p' "$here/corpus-osh.sh") $(sed -n 's/^OSH_PIN="\(.*\)"$/\1/p' "$here/corpus-osh.sh")" ;;
*) echo "$usage" >&2; exit 2 ;;
esac
[ -n "$repos" ] || { echo "no repository found in the corpus scripts" >&2; exit 1; }
if [ -e "$target" ] && [ -n "$(ls -A "$target" 2>/dev/null)" ]; then
	echo "refusing: $target exists and is not empty — a mixed corpus measures nothing" >&2
	exit 1
fi
mkdir -p "$target"
while read -r name url pin; do
	dir="$target/$name"
	git init -q "$dir"
	git -C "$dir" remote add origin "$url"
	git -C "$dir" fetch -q --no-tags origin "$pin"
	git -C "$dir" checkout -q --detach "$pin"
	rm -f "$dir/.git/FETCH_HEAD"
	rm -rf "$dir/scripts/scorecard"
	[ "$(git -C "$dir" rev-parse HEAD)" = "$pin" ] || { echo "refusing: $name is not at $pin" >&2; exit 1; }
	if git -C "$dir" log --all --format= --name-only | grep -qE '(inventory-key|osh-rel/key-|relationship-osh|inventory-rel)'; then
		echo "refusing: $name's history holds an answer key" >&2
		exit 1
	fi
	echo "  $name $pin $(git -C "$dir" rev-list --all --count HEAD) commits"
done <<<"$repos"
