#!/usr/bin/env bash
# Runs the beta.2 and beta.3 upgrade-check.sh (or the scripts given as
# arguments) with docker stubbed: an existing OUT must be refused untouched and
# before docker, and a fresh OUT must be created and staged. Needs no broker.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
[ $# -gt 0 ] || set -- "$here/../semengine-beta2/upgrade-check.sh" "$here/upgrade-check.sh"
fixture="$here/../../../test/setup03a/fixtures/v1"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
# docker records its calls and never starts a container, so a run that reaches
# it stops right after staging.
cat >"$tmp/bin/docker" <<'S'
#!/bin/bash
echo "$*" >>"$DOCKER_CALLS"
exit 1
S
chmod +x "$tmp/bin/docker"

failed=0
verdict() { # NAME CONDITION-STATUS
	if [ "$2" = 0 ]; then echo "ok   $1"; else echo "FAIL $1"; failed=1; fi
}
run() { # SCRIPT OUT: sets status; docker calls land in $tmp/calls
	: >"$tmp/calls"
	status=0
	PATH="$tmp/bin:$PATH" DOCKER_CALLS="$tmp/calls" OLD_BINARY=/none NEW_BINARY=/none OUT="$2" \
		"$1" >"$tmp/console.txt" 2>&1 || status=$?
}

n=0
for script in "$@"; do
	n=$((n + 1))
	label=$(basename "$(dirname "$script")")

	project="$tmp/project-$n"
	mkdir -p "$project/src"
	echo 'package main' >"$project/src/main.go"
	echo '{"namespace":"mine"}' >"$project/semsource.json"
	cp -R "$project" "$project.before"
	run "$script" "$project"
	[ "$status" != 0 ] && grep -q 'already exists' "$tmp/console.txt" && [ ! -s "$tmp/calls" ] &&
		diff -r "$project.before" "$project" >/dev/null && ok=0 || ok=1
	verdict "$label: an existing project is refused untouched, before docker" "$ok"

	mkdir "$tmp/empty-$n"
	run "$script" "$tmp/empty-$n"
	[ "$status" != 0 ] && [ ! -s "$tmp/calls" ] && [ -z "$(ls -A "$tmp/empty-$n")" ] && ok=0 || ok=1
	verdict "$label: an existing empty directory is refused" "$ok"

	fresh="$tmp/new-parent-$n/run"
	run "$script" "$fresh"
	grep -q '^run ' "$tmp/calls" && diff -r "$fixture" "$fresh/src" >/dev/null &&
		jq -e --arg src "$fresh/src" '.namespace == "upgrade" and .source_roots == [$src]' "$fresh/semsource.json" >/dev/null && ok=0 || ok=1
	verdict "$label: a fresh path is created with its parent, staged, and reaches docker" "$ok"
done
exit "$failed"
