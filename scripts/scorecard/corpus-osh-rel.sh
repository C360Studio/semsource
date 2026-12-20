#!/usr/bin/env bash
# Build the OSH relationship corpus: osh-core with its history, at the pin
# corpus-osh.sh archives (#680).
#
#   scripts/scorecard/corpus-osh-rel.sh <target-dir>
#
# corpus-osh.sh has no .git, so no question over it can ask about a commit. This
# clones the repository, as corpus-rel.sh does for sem*, into a directory named
# by the URL's slug, detached at the pin. relationship-osh.json and
# inventory-osh.json are written against exactly this commit.
set -euo pipefail

target="${1:?usage: corpus-osh-rel.sh <target-dir>}"
here="$(cd "$(dirname "$0")" && pwd)"
url=$(sed -n 's/^OSH_REPO="\(.*\)"$/\1/p' "$here/corpus-osh.sh")
pin=$(sed -n 's/^OSH_PIN="\(.*\)"$/\1/p' "$here/corpus-osh.sh")
[ -n "$url" ] && [ -n "$pin" ] || { echo "no repository or pin in corpus-osh.sh" >&2; exit 1; }

if [ -e "$target" ] && [ -n "$(ls -A "$target" 2>/dev/null)" ]; then
	echo "refusing: $target exists and is not empty — a mixed corpus measures nothing" >&2
	exit 1
fi
dir="$target/github-com-opensensorhub-osh-core"
mkdir -p "$target"
git clone -q --no-checkout "$url" "$dir"
git -C "$dir" checkout -q --detach "$pin"
echo "OSH relationship corpus built: $dir at $(git -C "$dir" rev-parse HEAD), $(git -C "$dir" rev-list --count HEAD) commits"
