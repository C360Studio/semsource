#!/usr/bin/env bash
# #678: Tier 0 against Tier 1 on the released beta.19 image, one corpus and one
# tier per leg, each from a clean seed and one after another.
#
#   run-legs.sh <workdir> <leg>...      (from the repository root)
#
# A leg is <corpus>-t0 or <corpus>-t1, corpus one of dogfood, rel, osh; a suffix
# (dogfood-t1-rep) names a repeat on another fresh seed. <workdir>
# holds the corpora as dogfood/, rel/ and osh/ (SUMMARY-tier0-vs-tier1-beta19.md,
# "How it ran"). Results go to results/beta19-<leg>-*.json and the cost record to
# tier0-vs-tier1-beta19/evidence/<leg>/. The full service log stays in <workdir>.
# LEG_HOOK, when set, names a script run with the evidence directory once the leg
# is measured and before its stack is removed; LEG_CONFIG replaces the leg's
# config file (#679). LEG_OUT, LEG_OVERLAY, LEG_PROJECT, LEG_PREFIX and
# LEG_FLOOR_KB replace the evidence directory, Compose overlay, project, result-file
# prefix and disk floor, so a later release runs the same steps (#922).
set -uo pipefail
W=$(cd "${1:?usage: run-legs.sh <workdir> <leg>...}" && pwd); shift
R=scripts/scorecard/results
O=${LEG_OUT:-$R/tier0-vs-tier1-beta19}
OVERLAY=${LEG_OVERLAY:-$R/tier0-vs-tier1-beta19/compose.tvt19.yml}
P=${LEG_PROJECT:-tvt19}
export LEG_PREFIX=${LEG_PREFIX:-beta19}
FLOOR_KB=${LEG_FLOOR_KB:-$((11 * 1024 * 1024))}   # stop a leg before free disk reaches 10 GiB
export SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=48080 SCORECARD_READY_TIMEOUT=10800
status() { curl -s --max-time 5 127.0.0.1:48080/source-manifest/status; }
metric() { curl -sf 127.0.0.1:48081/metrics | awk -v m="$1" '$1 == m {print $2}'; }
now() { date -u +%H:%M:%S; }
ts() { while IFS= read -r l; do printf '%s %s\n' "$(now)" "$l"; done; }

# cost <event>: one line per container with CPU seconds used since it started, its
# cgroup's current and peak memory (page cache included), and the anonymous part.
cost() {
	local c
	for c in $(dc ps --services); do
		docker exec "$P-$c-1" sh -c 'cd /sys/fs/cgroup; echo "$(awk "/^usage_usec/{print \$2}" cpu.stat) $(cat memory.current) $(cat memory.peak) $(awk "/^anon /{print \$2}" memory.stat)"' \
			| jq -Rc --arg t "$(now)" --arg e "$1" --arg c "$c" 'split(" ") | map(tonumber) | {t:$t, event:$e, service:$c, cpu_s:(.[0]/1e6|floor), mem:.[1], mem_peak:.[2], anon:.[3]}' >>"$E/cost.jsonl"
	done
}

# sample: every 15 s, readiness, CPU seconds and anonymous memory per container, and
# free disk. The last sample before the gate gives what the seed alone cost.
sample() {
	local free
	while [ "$(docker inspect -f '{{.State.Running}}' $P-semsource-1 2>/dev/null)" = true ]; do
		free=$(df -Pk . | awk 'NR==2{print $4}')
		status | jq -c --arg t "$(now)" --argjson free "$free" --argjson mem "$(for c in $(dc ps --services); do
			docker exec "$P-$c-1" awk -v c="$c" '/^usage_usec/{u=$2} /^anon /{print c, $2, int(u/1e6)}' /sys/fs/cgroup/cpu.stat /sys/fs/cgroup/memory.stat; done \
			| jq -Rn '[inputs | split(" ") | {(.[0]): {anon:(.[1]|tonumber), cpu_s:(.[2]|tonumber)}}] | add // {}')" \
			'{t:$t, phase, entities:.total_entities, index:.index.ready, index_rev:.index.indexed_revision, emb:(.embedding.ready == true or .embedding.state == "disabled"), emb_state:.embedding.state, emb_rev:.embedding.indexed_revision, emb_target:.embedding.target_revision, links:.doc_links.state, cost:$mem, free_kb:$free}' \
			>>"$E/samples.jsonl" 2>/dev/null
		[ "$free" -gt "$FLOOR_KB" ] || { echo "$(now) free disk $free KB: stopping" | tee -a "$E/timeline.txt"; dc stop; return; }
		sleep 15
	done
}

leg() {
	local name=$1 corpus=${1%%-t*} tier cfg q rc=0 t0 t1 r0 k0
	tier=${name#"$corpus"-t}; tier=${tier%%-*}
	case "$corpus" in
	dogfood) q=$R/beta16-tier0/questions-v8-d10-86626c0.json ;;
	osh) q=scripts/scorecard/questions-osh.json ;;
	rel) q=scripts/scorecard/questions-rel.json ;;
	*) echo "unknown leg $name" >&2; return 2 ;;
	esac
	case "$corpus$tier" in
	rel0) cfg=$R/rel-v1/rel.json ;;
	rel1) cfg=$R/rel-v1-beta17-tier1/rel-tier1.json ;;
	*0) cfg=$R/beta15-tier0/tier0.json ;;
	*1) cfg=$R/beta15-tier1/tier1.json ;;
	*) echo "unknown leg $name" >&2; return 2 ;;
	esac
	cfg=${LEG_CONFIG:-$cfg}
	E=$O/evidence/$name
	# Stage the config before anything is removed or started: <workdir> still holds
	# the previous leg's, which must never be scored under this leg's name.
	mkdir -p "$W/configs" && cp "$cfg" "$W/configs/leg.json" || return 1
	rm -rf "$E" && mkdir -p "$E" || return 1
	export TVT_CONFIGS=$W/configs TVT_CORPUS=$W/$corpus SEMSOURCE_CONFIG=leg.json
	dc() { docker compose -p $P -f docker-compose.yml -f "$OVERLAY" --profile semantic "$@"; }
	dc down -v >/dev/null 2>&1
	if [ "$tier" = 1 ]; then
		dc up -d --wait semembed || return 1
		r0=$(metric semembed_requests_total) && k0=$(metric semembed_tokens_processed_total) || return 1
	fi
	t0=$(date +%s); echo "$(now) up" | tee "$E/timeline.txt"
	dc up -d nats semsource || return 1
	sample & local sampler=$!
	SCORECARD_QUESTIONS=$q scripts/scorecard/run.sh "$LEG_PREFIX-$name-B" 2>&1 | ts >"$W/$name-run.txt" || rc=1
	# The gate is the moment run.sh printed "ready": the last line before the questions.
	t1=$(awk '/ ready — total_entities=/{print $1}' "$W/$name-run.txt")
	echo "$t1 gate" >>"$E/timeline.txt"
	cost after-band
	[ "$tier" = 0 ] || echo "$(now) semembed requests=$(($(metric semembed_requests_total) - ${r0:-0})) tokens=$(($(metric semembed_tokens_processed_total) - ${k0:-0}))" >>"$E/timeline.txt"
	echo "$(now) band done rc=$rc" | tee -a "$E/timeline.txt"
	if [ $rc -eq 0 ] && [ "$corpus" = rel ]; then
		scripts/scorecard/inventory.sh "$W/rel" "$LEG_PREFIX-$name-inventory" 2>&1 | ts >"$W/$name-inventory.txt" || rc=1
		echo "$(now) inventory done rc=$rc" | tee -a "$E/timeline.txt"
	fi
	status >"$E/status-final.json"
	sleep 30; cost idle-start; sleep 120; cost idle-end   # what a settled stack uses with nobody asking
	docker exec $P-nats-1 du -sk /data | awk '{print "nats_data_kb", $1}' >"$E/disk.txt"
	docker ps -s --filter "name=$P-" --format '{{.Names}} {{.Size}}' >>"$E/disk.txt"
	grep -vE '^[0-9:]* *  \{| written: /' "$W/$name-run.txt" >"$E/run.txt"
	docker logs $P-semsource-1 >"$W/$name-semsource.log" 2>&1
	[ -z "${LEG_HOOK:-}" ] || "$LEG_HOOK" "$E" || { echo "LEG_HOOK failed" >&2; rc=1; }
	dc down -v
	wait $sampler
	echo "$(now) leg $name finished rc=$rc"
	return $rc
}

for l in "$@"; do leg "$l" || { echo "leg $l failed; see $W" >&2; exit 1; }; done
