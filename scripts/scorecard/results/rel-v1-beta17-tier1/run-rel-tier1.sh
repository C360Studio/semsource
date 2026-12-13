#!/usr/bin/env bash
# #667: the relationship band and the inventory question at Tier 1 on the
# released beta.17 image. The #663 relationship leg (SUMMARY-beta17-regrade.md,
# "How it ran") with graph.semantic_search on and the compose semembed pin, in
# its own project (semrel17t1) beside the live dogfood stack, which no command
# names. Asked at the harness's gate, then settled after the doc-link reconcile.
#   run-rel-tier1.sh <corpus-rel.sh tree>      (bash, from the repository root)
set -uo pipefail
corpus=$(cd "${1:?usage: run-rel-tier1.sh <corpus-dir>}" && pwd)
O=scripts/scorecard/results/rel-v1-beta17-tier1
E=$O/evidence; mkdir -p "$E"
P=semrel17t1
C=$(mktemp -d); cp "$O/rel-tier1.json" "$C/"
QR=scripts/scorecard/questions-rel.json
dc() { SEMREL_CONFIGS=$C SEMREL_CORPUS=$corpus SEMSOURCE_CONFIG=rel-tier1.json docker compose -p $P \
	-f docker-compose.yml -f "$O/compose.rel17t1.yml" --profile semantic "$@"; }
ts() { while IFS= read -r l; do printf '%s %s\n' "$(date -u +%H:%M:%S)" "$l"; done; }
metric() { curl -s 127.0.0.1:48081/metrics | awk -v m="$1" '$1 == m {print $2}'; }
# Every harness call pins its host and port (#667 DoD).
ask() { SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=48080 SCORECARD_READY_TIMEOUT=7200 SCORECARD_QUESTIONS=$QR \
	scripts/scorecard/run.sh "$1"; }
inv() { SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=48080 scripts/scorecard/inventory.sh "$corpus" "$1"; }
# linked: wait for a doc-link reconcile with error null; fail on the terminal stop or after 40 min.
linked() {
	local end=$(($(date +%s) + 2400)) log
	while :; do
		log=$(docker logs $P-semsource-1 2>&1) || return 1
		grep 'doc links reconciled' <<<"$log" | grep -q '"error":null' && return 0
		grep -q 'doc links stay unwritten' <<<"$log" && { echo "links-only retrying stopped" >&2; return 1; }
		[ "$(date +%s)" -lt "$end" ] || { echo "no successful doc-link reconcile in 40 min" >&2; return 1; }
		sleep 15
	done
}
# Status sampler: one JSON line every 30 s until the project stops.
sample() {
	while [ "$(docker inspect -f "{{.State.Running}}" $P-semsource-1 2>/dev/null)" = true ]; do
		curl -s --max-time 5 127.0.0.1:48080/source-manifest/status \
			| jq -c --arg t "$(date -u +%H:%M:%S)" '{t:$t, phase, total_entities, index:{ready:.index.ready, rev:.index.indexed_revision}, embedding:{ready:.embedding.ready, state:.embedding.state, rev:.embedding.indexed_revision, target:.embedding.target_revision}}' \
			>>"$E/status-samples.jsonl" 2>/dev/null
		sleep 30
	done
}

rc=0
dc up -d --wait semembed || exit 1
r0=$(metric semembed_requests_total) k0=$(metric semembed_tokens_processed_total)
echo "$(date -u +%H:%M:%S) up nats semsource" | tee "$E/timeline.txt"
dc up -d nats semsource || rc=$?
sample &
[ $rc -ne 0 ] || {
	ask rel-v1-beta17-tier1-B 2>&1 | ts >"$E/run-gate-timestamped.txt" \
		&& { r1=$(metric semembed_requests_total) k1=$(metric semembed_tokens_processed_total)
			echo "$(date -u +%H:%M:%S) gate band done; seed provider requests=$((r1 - r0)) tokens=$((k1 - k0))" | tee -a "$E/timeline.txt"; } \
		&& inv rel-v1-beta17-tier1-inventory \
		&& echo "$(date -u +%H:%M:%S) gate inventory done" | tee -a "$E/timeline.txt" \
		&& linked \
		&& echo "$(date -u +%H:%M:%S) doc links reconciled" | tee -a "$E/timeline.txt" \
		&& ask rel-v1-beta17-tier1-B-linked 2>&1 | ts >"$E/run-settled-timestamped.txt" \
		&& inv rel-v1-beta17-tier1-inventory-linked \
		&& echo "$(date -u +%H:%M:%S) settled band + inventory done" | tee -a "$E/timeline.txt" || rc=$?
}
curl -s 127.0.0.1:48080/source-manifest/status >"$E/status-final.json"
docker logs $P-semsource-1 >"$E/semsource.log" 2>&1
dc stop
wait
[ $rc -eq 0 ] || echo "relationship Tier 1 leg failed (exit $rc); see $E" >&2
exit $rc
