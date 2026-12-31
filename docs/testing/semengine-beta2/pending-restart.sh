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
# The new config also takes the push path at boot, so the post-start prune lists
# the components. The stack is left running; remove it with compose down -v.
set -euo pipefail

: "${OUT:?}" "${STORECHECK:?}"
repo=$(cd "$(dirname "$0")/../../.." && pwd)
project=beta1q-t0
min_generated=${MIN_GENERATED:-2000}
export SEMSOURCE_HTTP_PORT=18080 NATS_HOST_PORT=14222 NATS_MONITOR_HOST_PORT=18222
export SEMSOURCE_TARGET="${WORKLOAD:?}" SEMSOURCE_CONFIG=semsource.json SEMEMBED_CPUS=6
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
until ready; do
	[ "$(date +%s)" -lt "$deadline" ] || { echo "not ready 3600 s after the restart"; curl -s "$status_url"; break; }
	sleep 5
done
echo "ready $(($(date +%s) - restarted)) s after the restart, $(($(date +%s) - started)) s after semantic search was turned on"
count after
dc logs --no-color --since "$since" >"$OUT/pending-restart.log" 2>&1
echo "slow consumer lines: $(grep -ci 'slow consumer' "$OUT/pending-restart.log" || true)"
for label in before after; do jq -r '.entity_ids[]' "$OUT/pending-$label.json" | LC_ALL=C sort >"$OUT/pending-$label.ids"; done
echo "entities lost: $(LC_ALL=C comm -23 "$OUT/pending-before.ids" "$OUT/pending-after.ids" | wc -l), added: $(LC_ALL=C comm -13 "$OUT/pending-before.ids" "$OUT/pending-after.ids" | wc -l)"
