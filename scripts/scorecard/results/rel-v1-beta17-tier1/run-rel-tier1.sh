#!/usr/bin/env bash
# #667: the relationship band and the inventory question at Tier 1 on the
# released beta.17 image. The #663 relationship leg (SUMMARY-beta17-regrade.md,
# "How it ran") with graph.semantic_search on and the compose semembed pin, in
# its own project (semrel17t1) beside the live dogfood stack, which no command
# names. Asked at the harness's gate, then settled after the doc-link reconcile.
#   run-rel-tier1.sh <corpus-rel.sh tree>      (bash, from the repository root)
#
# Exit status: the first failure wins. A failed measuring step exits with its
# own status; then 4 when the semembed counters could not be read (the seed's
# provider cost is reported "unavailable", never computed from a missing
# sample); then 5 when cleanup (final status, log, sampler or stop) failed.
# The project is stopped on every path, including a failed first startup.
# test-run-rel-tier1.sh exercises these paths with stubs.
set -uo pipefail
corpus=$(cd "${1:?usage: run-rel-tier1.sh <corpus-dir>}" && pwd) || exit 2
O=scripts/scorecard/results/rel-v1-beta17-tier1
E=$O/evidence
mkdir -p "$E" || exit 2
P=semrel17t1
C=$(mktemp -d) && cp "$O/rel-tier1.json" "$C/" || exit 2
QR=scripts/scorecard/questions-rel.json
dc() { SEMREL_CONFIGS=$C SEMREL_CORPUS=$corpus SEMSOURCE_CONFIG=rel-tier1.json docker compose -p $P \
	-f docker-compose.yml -f "$O/compose.rel17t1.yml" --profile semantic "$@"; }
ts() { while IFS= read -r l; do printf '%s %s\n' "$(date -u +%H:%M:%S)" "$l"; done; }
note() { echo "$(date -u +%H:%M:%S) $*" | tee -a "$E/timeline.txt"; }
# metric <name>: prints the counter's value; fails when the scrape fails or the
# value is missing or not a whole number, so no empty operand reaches $((...)).
metric() {
	local v
	v=$(curl -sf --max-time 5 127.0.0.1:48081/metrics | awk -v m="$1" '$1 == m {print $2}') || return 1
	[[ $v =~ ^[0-9]+$ ]] || return 1
	printf '%s\n' "$v"
}
# counters: "<requests> <tokens>", or fails when either is unreadable.
counters() { local r k; r=$(metric semembed_requests_total) && k=$(metric semembed_tokens_processed_total) && echo "$r $k"; }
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
# Status sampler: one JSON line every 30 s until cleanup kills it.
sample() {
	while :; do
		curl -s --max-time 5 127.0.0.1:48080/source-manifest/status \
			| jq -c --arg t "$(date -u +%H:%M:%S)" '{t:$t, phase, total_entities, index:{ready:.index.ready, rev:.index.indexed_revision}, embedding:{ready:.embedding.ready, state:.embedding.state, rev:.embedding.indexed_revision, target:.embedding.target_revision}}' \
			>>"$E/status-samples.jsonl" 2>/dev/null
		sleep 30
	done
}

sampler="" counters_ok=true
measure() {
	local c0 c1
	: >"$E/timeline.txt" || return 1
	dc up -d --wait semembed || return
	c0=$(counters) || { counters_ok=false; echo "semembed counters unreadable before the seed" >&2; }
	note "up nats semsource"
	dc up -d nats semsource || return
	sample &
	sampler=$!
	ask rel-v1-beta17-tier1-B 2>&1 | ts >"$E/run-gate-timestamped.txt" || return
	c1=$(counters) || { counters_ok=false; echo "semembed counters unreadable after the gate band" >&2; }
	if $counters_ok; then
		read -r r0 k0 <<<"$c0"
		read -r r1 k1 <<<"$c1"
		note "gate band done; seed provider requests=$((r1 - r0)) tokens=$((k1 - k0))"
	else
		note "gate band done; seed provider requests=unavailable tokens=unavailable"
	fi
	inv rel-v1-beta17-tier1-inventory || return
	note "gate inventory done"
	linked || return
	note "doc links reconciled"
	ask rel-v1-beta17-tier1-B-linked 2>&1 | ts >"$E/run-settled-timestamped.txt" || return
	inv rel-v1-beta17-tier1-inventory-linked || return
	note "settled band + inventory done"
}
# cleanup: always runs; reports each failure and returns non-zero if any step failed.
cleanup() {
	local bad=0
	if [ -n "$sampler" ]; then
		kill "$sampler" 2>/dev/null
		wait "$sampler" 2>/dev/null
		kill -0 "$sampler" 2>/dev/null && { echo "status sampler did not stop" >&2; bad=1; }
	fi
	curl -sf --max-time 5 127.0.0.1:48080/source-manifest/status >"$E/status-final.json" \
		|| { echo "final status not captured" >&2; bad=1; }
	docker logs $P-semsource-1 >"$E/semsource.log" 2>&1 || { echo "semsource log not captured" >&2; bad=1; }
	dc stop || { echo "project $P did not stop" >&2; bad=1; }
	rm -rf "$C"
	return $bad
}

measure
rc=$?
cleanup
crc=$?
[ $rc -ne 0 ] || $counters_ok || rc=4
[ $rc -ne 0 ] || [ $crc -eq 0 ] || rc=5
[ $rc -eq 0 ] || echo "relationship Tier 1 leg failed (exit $rc); see $E" >&2
exit $rc
