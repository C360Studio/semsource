#!/usr/bin/env bash
# semengine#1098 and #750: a restart over a large store with embeddings still
# pending. Takes over the store the tier 0 compose run left (KEEP=1), turns
# semantic search on with a higher config_revision, restarts SemSource once
# MIN_GENERATED embeddings exist, and compares the stored entities and
# embeddings before and after.
#
#   OUT=/abs/evidence-dir (of the kept tier 0 run) STORECHECK=/abs/binary \
#     docs/testing/semengine-beta2/pending-restart.sh
#
# Exits non-zero, with the reason, unless every condition in judge holds; the
# verdict and the times are in $OUT/pending-verdict.json. JUDGE_ONLY=1 judges
# the files a finished run left in OUT and starts nothing. Its failures are
# exercised by pending-restart-test.sh.
#
# The new config also takes the push path at boot, so the post-start prune lists
# the components. The stack is left running; remove it with compose down -v.
set -euo pipefail

: "${OUT:?}"
min_generated=${MIN_GENERATED:-2000}

# judge: every condition on what the run saved. A missing file fails its
# condition: absence is never taken for success.
judge() {
	local failures=()
	bad() { failures+=("$1"); echo "FAIL $1"; }
	sum() { jq -e "$2" "$OUT/pending-$1-summary.json" >/dev/null 2>&1; }

	jq -e '.ready == true' "$OUT/pending-timing.json" >/dev/null 2>&1 || bad "not recorded as ready within the bound"
	sum midway ".embeddings_by_status.generated >= $min_generated and .embeddings_by_status.pending > 0" ||
		bad "no pending embeddings, or too few generated, at the restart"

	# Full IDs: before and after are the same store.
	for label in before after; do
		jq -r '.entity_ids[]' "$OUT/pending-$label.json" 2>/dev/null | LC_ALL=C sort >"$OUT/pending-$label.ids" || true
	done
	jq -r '.embedding_ids.generated[]?' "$OUT/pending-after.json" 2>/dev/null | LC_ALL=C sort >"$OUT/pending-generated.ids" || true
	[ -s "$OUT/pending-before.ids" ] && cmp -s "$OUT/pending-before.ids" "$OUT/pending-after.ids" ||
		bad "entity IDs changed across the restart"
	[ -s "$OUT/pending-after.ids" ] && cmp -s "$OUT/pending-after.ids" "$OUT/pending-generated.ids" ||
		bad "entities without a generated embedding, or embeddings without an entity"
	sum after '.embeddings == .entities and .embeddings_by_status == {generated: .entities} and .generated_not_384 == 0 and .embeddings_without_entity == 0' ||
		bad "embeddings missing, pending, failed, orphaned or not 384 wide"

	# The log must be this run's application log before a missing line counts.
	grep -q 'semsource running' "$OUT/pending-restart.log" 2>/dev/null || bad "no application log"
	! grep -qi 'slow consumer' "$OUT/pending-restart.log" 2>/dev/null || bad "slow-consumer line in the log"

	local timing=null
	[ ! -s "$OUT/pending-timing.json" ] || timing=$(cat "$OUT/pending-timing.json")
	jq -n --argjson t "$timing" '{passed: ($ARGS.positional | length == 0), failures: $ARGS.positional, timing: $t}' \
		--args ${failures[@]+"${failures[@]}"} >"$OUT/pending-verdict.json"
	[ "${#failures[@]}" -eq 0 ] && echo "PASS pending restart"
}
if [ "${JUDGE_ONLY:-0}" = 1 ]; then
	judge
	exit
fi

: "${STORECHECK:?}" "${WORKLOAD:?}"
rm -f "$OUT"/pending-*
repo=$(cd "$(dirname "$0")/../../.." && pwd)
project=beta1q-t0
export SEMSOURCE_HTTP_PORT=18080 NATS_HOST_PORT=14222 NATS_MONITOR_HOST_PORT=18222
export SEMSOURCE_TARGET="$WORKLOAD" SEMSOURCE_CONFIG=semsource.json SEMEMBED_CPUS=6
export NATS_URL=nats://nats:4222
status_url="http://127.0.0.1:$SEMSOURCE_HTTP_PORT/source-manifest/status"
dc() { docker compose -p "$project" -f "$repo/docker-compose.yml" -f "$OUT/compose.override.yml" --profile semantic "$@"; }
count() { NATS_URL=nats://127.0.0.1:$NATS_HOST_PORT "$STORECHECK" count "$OUT/pending-$1.json" | tee "$OUT/pending-$1-summary.json"; }
ready() { curl -sf --max-time 10 "$status_url" | jq -e '.phase == "ready" and ([.sources[].lost_total] | add) == 0 and .index.ready == true and .embedding.ready == true' >/dev/null; }

count before
jq '.config_revision = 1 | .graph.semantic_search = true
  | .model_registry = {endpoints: {semembed: {provider: "openai", url: "http://semembed:8081/v1",
      model: "Snowflake/snowflake-arctic-embed-s", dimensions: 384}}, capabilities: {embedding: {preferred: ["semembed"]}}}' \
	"$OUT/config/semsource.json" >"$OUT/config/next.json"
mv "$OUT/config/next.json" "$OUT/config/semsource.json"
since=$(date -u +%FT%TZ)
started=$(date +%s)
dc up -d >"$OUT/pending-up.log" 2>&1
dc restart semsource >/dev/null 2>&1

deadline=$(($(date +%s) + 1200))
until count midway >/dev/null 2>&1 && [ "$(jq '.embeddings_by_status.generated // 0' "$OUT/pending-midway-summary.json")" -ge "$min_generated" ]; do
	[ "$(date +%s)" -lt "$deadline" ] || { echo "no embeddings after 1200 s"; exit 1; }
	sleep 5
done
echo "== restart with embeddings pending"
cat "$OUT/pending-midway-summary.json"
restarted=$(date +%s)
dc restart semsource >/dev/null 2>&1

deadline=$(($(date +%s) + 3600))
is_ready=true
until ready; do
	if [ "$(date +%s)" -ge "$deadline" ]; then
		is_ready=false
		curl -s --max-time 10 "$status_url" || true
		break
	fi
	sleep 5
done
now=$(date +%s)
jq -n --argjson ready "$is_ready" --argjson r $((now - restarted)) --argjson s $((now - started)) \
	'{ready: $ready, seconds_after_restart: $r, seconds_after_semantic_search_on: $s}' | tee "$OUT/pending-timing.json"
count after
dc logs --no-color --since "$since" >"$OUT/pending-restart.log" 2>&1
judge
