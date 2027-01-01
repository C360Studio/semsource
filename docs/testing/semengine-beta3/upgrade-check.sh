#!/usr/bin/env bash
# In-place upgrade: a store written by the beta.2 build (main) is
# started by the beta.3 candidate build, twice (semengine
# docs/upgrade-to-beta.1.md, step 6: "start twice before you call the upgrade
# done"). The known answer and its identity must survive both starts.
#
#   OLD_BINARY=/abs/semsource-beta2 NEW_BINARY=/abs/semsource-beta3 OUT=/abs/dir \
#     docs/testing/semengine-beta3/upgrade-check.sh
#
# OUT must not exist yet: the script creates it and refuses an existing path.
set -euo pipefail

: "${OLD_BINARY:?}" "${NEW_BINARY:?}" "${OUT:?}"
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)
nats_image="nats:2.15.4-alpine@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523"
name=beta3q-upgrade-nats volume=beta3q-upgrade-data port=24222 http=18090
mkdir -p "$(dirname "$OUT")"
if [ -e "$OUT" ] || ! mkdir "$OUT"; then
	echo "OUT=$OUT already exists or cannot be created; name a new directory" >&2
	exit 2
fi
cp -R "$repo/test/setup03a/fixtures/v1" "$OUT/src"
: >"$OUT/results.jsonl"
cat >"$OUT/semsource.json" <<EOF
{
  "namespace": "upgrade",
  "http_port": $http,
  "websocket_bind": "127.0.0.1:17891",
  "sources": [
    {"type": "ast", "path": "$OUT/src", "languages": ["go"], "watch": false},
    {"type": "docs", "paths": ["$OUT/src/docs"], "watch": false}
  ],
  "source_roots": ["$OUT/src"]
}
EOF

pid=''
cleanup() {
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	docker logs "$name" >"$OUT/nats.log" 2>&1 || true
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT

failed=0
record() {
	jq -cn --arg name "$1" --argjson passed "$2" --argjson detail "$3" '{name: $name, passed: $passed, detail: $detail}' >>"$OUT/results.jsonl"
	if [ "$2" = true ]; then echo "PASS $1"; else echo "FAIL $1"; failed=1; fi
}
broker() { # IMAGE
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker run -d --name "$name" --label semsource.qualification=beta3 -p "127.0.0.1:$port:4222" \
		-v "$volume:/data" "$1" -js -sd /data >/dev/null
	for _ in $(seq 1 50); do nc -z 127.0.0.1 "$port" 2>/dev/null && return 0; sleep 0.2; done
	return 1
}
# start LABEL BINARY: runs until the status reports ready (bounded), then
# answers the known query and stops with SIGTERM.
start() {
	local label=$1 binary=$2 s r node deadline
	NATS_URL="nats://127.0.0.1:$port" "$binary" run --config "$OUT/semsource.json" >"$OUT/$label.log" 2>&1 &
	pid=$!
	deadline=$(($(date +%s) + 180))
	until s=$(curl -sf --max-time 5 "http://127.0.0.1:$http/source-manifest/status") &&
		jq -e '.phase == "ready" and .index.ready == true' <<<"$s" >/dev/null; do
		if ! kill -0 "$pid" 2>/dev/null; then
			record "${label}_ready" false "$(jq -cn --arg log "$(tail -20 "$OUT/$label.log")" '{exited: true, log: $log}')"
			pid=''
			return 1
		fi
		if [ "$(date +%s)" -ge "$deadline" ]; then record "${label}_ready" false '{"timeout": 180}'; return 1; fi
		sleep 1
	done
	record "${label}_ready" true "$(jq -c '{phase, total_entities}' <<<"$s")"
	r=$(curl -sf --max-time 10 -X POST -H 'Content-Type: application/json' "http://127.0.0.1:$http/code-context/context" \
		-d '{"query": "Run", "want": ["body", "relations"], "budget": {"max_nodes": 1}}')
	node=$(jq -c '[.nodes[] | select(.name == "Run")][0] | {handle, body, callee: [.relations.callee[]?.name]}' <<<"$r")
	if jq -e '.body == "func Run() string { return Greet() }" and .callee == ["Greet"]' <<<"$node" >/dev/null; then
		record "${label}_known_answer" true "$node"
	else
		record "${label}_known_answer" false "$(jq -cn --arg r "$r" '{reply: $r}')"
	fi
	echo "$node" >"$OUT/$label.answer.json"
	kill -TERM "$pid"
	wait "$pid" && record "${label}_clean_exit" true '{}' || record "${label}_clean_exit" false '{}'
	pid=''
}

docker volume rm "$volume" >/dev/null 2>&1 || true
broker "$nats_image"
start beta2 "$OLD_BINARY" || exit 1
broker "$nats_image"
start beta3_first "$NEW_BINARY" || true
start beta3_second "$NEW_BINARY" || true
for label in beta3_first beta3_second; do
	if [ -s "$OUT/$label.answer.json" ] && jq -e --slurpfile a "$OUT/beta2.answer.json" '.handle == $a[0].handle' "$OUT/$label.answer.json" >/dev/null; then
		record "${label}_same_identity" true "$(jq -c '{handle}' "$OUT/$label.answer.json")"
	else
		record "${label}_same_identity" false '{}'
	fi
done
grep -h -i -E '"level":"(ERROR|WARN)"' "$OUT"/beta3_*.log | jq -c '{msg, error}' 2>/dev/null | sort | uniq -c | sort -rn >"$OUT/beta3-warnings.txt" || true
exit "$failed"
