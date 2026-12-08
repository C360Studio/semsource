#!/usr/bin/env bash
# Build the relationship scorecard corpus — three sem* repositories at pinned
# commits, so a question can cross a repository boundary (#610).
#
#   scripts/scorecard/corpus-rel.sh <target-dir>
#
# semsource calls into semengine (the library) and defines the manifest
# payload that semteams copies (the contract consumer), so the three trees
# hold answers no single repository does. questions-rel.json (label rel-v1,
# version 2001) is authored against exactly these pins and is its own
# comparability domain (README: The relationship corpus).
#
# Unlike corpus-osh.sh this keeps git history: commits are one of the kinds of
# thing the band asks about, and the stack ingests each tree as a `repo`
# source by local path. Each clone is checked out DETACHED at its pin, so a
# moving `main` cannot change the corpus; bumping a pin means re-verifying the
# question set by hand and bumping its version.
set -euo pipefail

# dir url pin — the heads of each `main` on 2026-12-08. Each directory is
# named by the URL's slug (workspace.URLToSlug), as a remote `repo` source's
# clone is: the code, doc and config handlers mint their system from the
# directory name and the git handler from the URL, so this is what makes every
# entity carry the live dogfood instance's repository slug.
REPOS=(
	"github-com-c360studio-semsource https://github.com/C360Studio/semsource.git 6698e9a071a91b4b95452cf492c02488b18a1e70"
	"github-com-c360studio-semengine https://github.com/C360Studio/semengine.git 08a477cdd89179ad062a78f034299edac041e153"
	"github-com-c360studio-semteams https://github.com/C360Studio/semteams.git 508a215872c5f17881b9339e10c1ff07a3175b19"
)

target="${1:?usage: corpus-rel.sh <target-dir>}"

if [ -e "$target" ] && [ -n "$(ls -A "$target" 2>/dev/null)" ]; then
	echo "refusing: $target exists and is not empty — a mixed corpus measures nothing" >&2
	exit 1
fi
mkdir -p "$target"
target="$(cd "$target" && pwd)"

for entry in "${REPOS[@]}"; do
	read -r name url pin <<<"$entry"
	dir="$target/$name"
	git clone -q --no-checkout "$url" "$dir"
	git -C "$dir" checkout -q --detach "$pin"
	# The harness must never be able to read its own answer key. The deletion
	# leaves the working tree dirty against HEAD; the git handler reads only
	# history, and the file handlers read only the tree.
	rm -rf "$dir/scripts/scorecard"
	got=$(git -C "$dir" rev-parse HEAD)
	if [ "$got" != "$pin" ]; then
		echo "refusing: $name is at $got, not its pin $pin" >&2
		exit 1
	fi
	printf '  %-32s %s  %s commits  %s\n' "$name" "$pin" \
		"$(git -C "$dir" rev-list --count HEAD)" "$(du -sh "$dir" | awk '{print $1}')"
done

echo "relationship corpus built: $target"
