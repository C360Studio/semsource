#!/usr/bin/env bash
# Runs pending-restart.sh against stubs of docker, curl, date, sleep and
# storecheck: a healthy case must exit 0 and each fault, alone, must exit
# non-zero for its own reason. Needs no broker.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
stub() { cat >"$tmp/bin/$1" && chmod +x "$tmp/bin/$1"; }

# The clock moves only when the script sleeps.
stub sleep <<'S'
#!/bin/bash
echo $(($(cat "$CLOCK") + 60)) >"$CLOCK"
S
stub date <<'S'
#!/bin/bash
[ "$1" = +%s ] && exec cat "$CLOCK"
echo 2026-01-01T00:00:00Z
S
stub docker <<'S'
#!/bin/bash
case " $* " in
*" logs "*)
	[ "$FAULT" = empty_log ] && exit 0
	echo 'semsource-1 | {"msg":"semsource running"}'
	[ "$FAULT" = slow_consumer ] && echo 'semsource-1 | nats: slow consumer, messages dropped' ;;
esac
exit 0
S
stub curl <<'S'
#!/bin/bash
phase=ready
[ "$FAULT" = never_ready ] && phase=seeding
echo '{"phase":"'$phase'","sources":[{"lost_total":0}],"index":{"ready":true},"embedding":{"ready":true}}'
S
stub storecheck <<'S'
#!/bin/bash
# count OUT: three entities; the fault changes one thing in one sample.
label=$(basename "$2" .json); label=${label#pending-}
ids='["a.b.c.d.e.1","a.b.c.d.e.2","a.b.c.d.e.3"]' generated="$ids" pending='[]' failed='[]' width=0
case $label in
before) generated='[]' ;;
midway) generated='["a.b.c.d.e.1"]' pending='["a.b.c.d.e.2","a.b.c.d.e.3"]'
	[ "$FAULT" = never_generates ] && generated='[]' pending="$ids"
	[ "$FAULT" = nothing_pending ] && generated="$ids" pending='[]' ;;
after) case $FAULT in
	entity_lost) ids='["a.b.c.d.e.1","a.b.c.d.e.2"]' generated="$ids" ;;
	entity_replaced) ids='["a.b.c.d.e.1","a.b.c.d.e.2","a.b.c.d.e.4"]' generated="$ids" ;;
	embedding_missing) generated='["a.b.c.d.e.1","a.b.c.d.e.2"]' ;;
	embedding_pending) generated='["a.b.c.d.e.1","a.b.c.d.e.2"]' pending='["a.b.c.d.e.3"]' ;;
	embedding_failed) generated='["a.b.c.d.e.1","a.b.c.d.e.2"]' failed='["a.b.c.d.e.3"]' ;;
	embedding_orphan) generated='["a.b.c.d.e.1","a.b.c.d.e.2","a.b.c.d.e.9"]' ;;
	wrong_width) width=1 ;;
	esac ;;
esac
jq -cn --argjson i "$ids" --argjson g "$generated" --argjson p "$pending" --argjson f "$failed" --argjson w $width --arg out "$2" '
	({generated: $g, pending: $p, failed: $f} | with_entries(select(.value | length > 0))) as $e |
	{entity_ids: $i, embedding_ids: $e, summary: {entities: ($i | length), embeddings: ([$e[] | length] | add // 0),
	 embeddings_by_status: ($e | map_values(length)), embeddings_without_entity: ([$e[][]] - $i | length), generated_not_384: $w}}' >"$2"
jq -c .summary "$2"
S

failed=0
# run FAULT REASON: REASON empty means the run must pass.
run() {
	local out="$tmp/out-$1" status=0
	mkdir -p "$out/config" && echo '{"graph":{}}' >"$out/config/semsource.json"
	echo 1000 >"$tmp/clock"
	PATH="$tmp/bin:$PATH" CLOCK="$tmp/clock" FAULT=$1 OUT="$out" WORKLOAD=/none STORECHECK=storecheck MIN_GENERATED=1 \
		"$here/pending-restart.sh" >"$out/console.txt" 2>&1 || status=$?
	if { [ -z "$2" ] && [ "$status" = 0 ] && jq -e .passed "$out/pending-verdict.json" >/dev/null; } ||
		{ [ -n "$2" ] && [ "$status" != 0 ] && grep -q "$2" "$out/console.txt"; }; then
		echo "ok   $1: exit $status${2:+, \"$2\"}"
	else
		echo "FAIL $1: exit $status"
		cat "$out/console.txt"
		failed=1
	fi
}
run healthy ''
run never_ready 'not recorded as ready within the bound'
run never_generates 'no embeddings after 1200 s'
run nothing_pending 'no pending embeddings'
run entity_lost 'entity IDs changed'
run entity_replaced 'entity IDs changed'
run embedding_missing 'entities without a generated embedding'
run embedding_pending 'embeddings missing, pending'
run embedding_failed 'embeddings missing, pending'
run embedding_orphan 'embeddings without an entity'
run wrong_width 'not 384 wide'
run slow_consumer 'slow-consumer line'
run empty_log 'no application log'
exit "$failed"
