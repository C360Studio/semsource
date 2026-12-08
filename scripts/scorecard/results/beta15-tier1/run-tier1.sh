#!/usr/bin/env bash
# #387: Tier 1 restart re-embed on the released beta.15 image, dogfood only
# (judge ruling on PR #597, Q2 B). A cold seed on fresh NATS storage, then a
# SemSource-only restart over the same store with the same config; records the
# semembed request/token deltas and the seconds to settle for each leg.
# Adapted from tier1-alpha7/run-tier1.sh: released image instead of --build, no
# scorecard leg (#387 asks for the count and the time only), loopback semembed.
#   run-tier1.sh <corpus-dir>
set -euo pipefail
tree=$1
O=scripts/scorecard/results/beta15-tier1
E="$O/evidence-dogfood"; mkdir -p "$E"; : > "$E/poll.log"
dc() { docker compose -p semb15t1 -f docker-compose.yml -f "$O/compose.tier1.yml" --profile semantic "$@"; }
export TIER1_CONFIGS="$PWD/$O" TIER1_CORPUS="$tree" SEMSOURCE_CONFIG=tier1.json
metric() { curl -s localhost:27081/metrics | awk -v m="$1" '$1 == m {print $2}'; }
status() { curl -s localhost:27080/source-manifest/status; }
settled() { status | jq -e '(.phase == "ready") and (.index.ready == true) and (.embedding.ready == true)' >/dev/null 2>&1; }
graph() { curl -s 'localhost:27822/jsz?streams=true' | jq -c '[.account_details[]?.stream_detail[]? | select(.name=="GRAPH") | {messages:.state.messages, bytes:.state.bytes}][0]'; }
# wait_settled <label> <t0>: poll concrete state every 30 s from t0; abort when
# nothing moves (entities, embedding revision, provider requests) for 10 minutes.
wait_settled() {
	local label=$1 t0=$2 last="" still=0
	until settled; do
		local s now; s=$(status | jq -c '{phase, total_entities, index:.index.indexed_revision, emb:.embedding.indexed_revision, emb_target:.embedding.target_revision, emb_state:.embedding.state}' 2>/dev/null || echo '{}')
		now="$s $(metric semembed_requests_total)"
		echo "$(date -u +%H:%M:%S) $label $now graph=$(graph)" | tee -a "$E/poll.log"
		if [ "$now" = "$last" ]; then still=$((still + 30)); else still=0; last=$now; fi
		[ "$still" -lt 600 ] || { echo "WEDGED: no progress for 10 minutes at $label" | tee -a "$E/poll.log"; exit 3; }
		sleep 30
	done
	echo "$label settled in $(( $(date +%s) - t0 )) s" | tee -a "$E/poll.log"
}
dc down -v
dc up -d --wait semembed
r0=$(metric semembed_requests_total); k0=$(metric semembed_tokens_processed_total)
t0=$(date +%s); dc up -d nats semsource
wait_settled seed "$t0"
r1=$(metric semembed_requests_total); k1=$(metric semembed_tokens_processed_total)
echo "seed provider requests=$((r1 - r0)) tokens=$((k1 - k0))" | tee -a "$E/poll.log"
status > "$E/status-seeded.json"; graph > "$E/graph-stream-seeded.json"
docker logs semb15t1-semsource-1 > "$E/semsource-seed.log" 2>&1 || true
# Same config, same storage: what does a restart embed again?
docker inspect semb15t1-semsource-1 --format '{{.Id}} {{.State.StartedAt}}' > "$E/before.txt"
r2=$(metric semembed_requests_total); k2=$(metric semembed_tokens_processed_total)
t2=$(date +%s); dc restart semsource
docker inspect semb15t1-semsource-1 --format '{{.Id}} {{.State.StartedAt}}' > "$E/after.txt"
[ "$(cut -d' ' -f2 "$E/before.txt")" != "$(cut -d' ' -f2 "$E/after.txt")" ] || { echo "semsource did not restart" >&2; exit 1; }
until curl -sf localhost:27080/source-manifest/status >/dev/null; do sleep 2; done
wait_settled restart "$t2"
r3=$(metric semembed_requests_total); k3=$(metric semembed_tokens_processed_total)
echo "restart provider requests=$((r3 - r2)) tokens=$((k3 - k2))" | tee -a "$E/poll.log"
status > "$E/status-restarted.json"
docker logs semb15t1-semsource-1 > "$E/semsource-restart.log" 2>&1 || true
dc down -v
