#!/usr/bin/env bash
# The five points of semengine#932 on SemEngine's own repository, through the
# shipped image and docker-compose.yml, in an isolated compose project.
#
#   TIER=0|1 WORKLOAD=/abs/semengine-checkout OUT=/abs/evidence-dir \
#     docs/testing/semengine-beta1/compose-workload.sh
#
# WORKLOAD is a writable checkout: the script edits, deletes and restores
# service/max_delivery_observer.go in it and leaves it as it found it. Every
# wait is a bounded poll of a public surface; a check that times out fails the
# run. Results go to $OUT/results.jsonl, one object per check.
set -euo pipefail

: "${TIER:?TIER=0 or 1}" "${WORKLOAD:?WORKLOAD=/abs/semengine-checkout}" "${OUT:?OUT=/abs/evidence-dir}"
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)
project="beta1q-t$TIER"
mkdir -p "$OUT/config"
: >"$OUT/results.jsonl"

export SEMSOURCE_HTTP_PORT=18080 NATS_HOST_PORT=14222 NATS_MONITOR_HOST_PORT=18222
export SEMSOURCE_TARGET="$WORKLOAD" SEMSOURCE_CONFIG=semsource.json
# The project's own broker, whatever the shell or an .env says: the broker
# restart below restarts this one.
export NATS_URL=nats://nats:4222
base="http://127.0.0.1:$SEMSOURCE_HTTP_PORT"
target_file="service/max_delivery_observer.go"
doc_file="docs/upgrade-to-beta.1.md"

semantic='' registry=''
if [ "$TIER" = 1 ]; then
	semantic='"semantic_search": true,'
	registry=',"model_registry": {"endpoints": {"semembed": {"provider": "openai", "url": "http://semembed:8081/v1",
	  "model": "Snowflake/snowflake-arctic-embed-s", "dimensions": 384}},
	  "capabilities": {"embedding": {"preferred": ["semembed"]}}}'
fi
cat >"$OUT/config/semsource.json" <<EOF
{
  "namespace": "beta1q",
  "sources": [
    {"type": "ast", "path": "/workspace", "languages": ["go"], "watch": true},
    {"type": "docs", "paths": ["/workspace"], "watch": true},
    {"type": "config", "paths": ["/workspace"], "watch": true}
  ],
  "source_roots": ["/workspace"],
  "graph": {$semantic "index_workers": 4, "coalesce_ms": 200}$registry
}
EOF
cat >"$OUT/compose.override.yml" <<EOF
services:
  semsource:
    image: semsource:beta1q
    volumes:
      - $OUT/config:/etc/semsource:ro
EOF

dc() { docker compose -p "$project" -f "$repo/docker-compose.yml" -f "$OUT/compose.override.yml" "$@"; }
profile=""
[ "$TIER" = 1 ] && profile="--profile semantic"

cp "$WORKLOAD/$target_file" "$OUT/original-target.go"
restore() {
	cp "$OUT/original-target.go" "$WORKLOAD/$target_file"
	dc $profile logs --no-color >"$OUT/compose.log" 2>&1 || true
	if [ "${KEEP:-0}" != 1 ]; then dc $profile down -v >/dev/null 2>&1 || true; fi
}
trap restore EXIT

failed=0
# record NAME PASSED DETAIL_JSON
record() {
	jq -cn --arg name "$1" --argjson passed "$2" --argjson detail "$3" --arg at "$(date -u +%FT%TZ)" \
		'{name: $name, passed: $passed, at: $at, detail: $detail}' >>"$OUT/results.jsonl"
	if [ "$2" = true ]; then echo "PASS $1"; else echo "FAIL $1"; failed=1; fi
}
# check NAME DEADLINE_SECONDS FUNCTION: runs FUNCTION until it returns 0 or the
# deadline passes. FUNCTION prints its detail JSON on stdout.
check() {
	local name=$1 deadline=$(($(date +%s) + $2)) fn=$3 detail start
	start=$(date +%s)
	while :; do
		if detail=$($fn 2>/dev/null) && [ -n "$detail" ]; then
			record "$name" true "$(jq -c --argjson s $(($(date +%s) - start)) '. + {waited_s: $s}' <<<"$detail")"
			return 0
		fi
		if [ "$(date +%s)" -ge "$deadline" ]; then
			record "$name" false "$(jq -cn --arg d "${detail:-}" --argjson s $(($(date +%s) - start)) '{last: $d, waited_s: $s}')"
			return 1
		fi
		sleep 3
	done
}

status() { curl -sf --max-time 10 "$base/source-manifest/status"; }
fuse() { # LENS QUERY MAX_NODES
	curl -sf --max-time 30 -X POST -H 'Content-Type: application/json' "$base/$1-context/context" \
		-d "$(jq -cn --arg q "$2" --argjson n "$3" '{query: $q, want: ["body", "relations"], budget: {max_nodes: $n}}')"
}
entity() { # ID -> GraphQL entity triples
	curl -sf --max-time 10 -X POST -H 'Content-Type: application/json' "$base/graph-gateway/graphql" \
		-d "$(jq -cn --arg id "$1" '{query: "query($id: String!) { entity(id: $id) { entity { id triples { predicate object } } } }", variables: {id: $id}}')"
}
# The exact declaration slice the AST parser stores: from the func line to its
# closing brace, without the leading comment.
func_slice() {
	awk -v f="$2" '$0 ~ "^func "f"\\(" {p=1; print; if ($0 ~ /}$/) exit; next} p {print} p && /^}$/ {exit}' "$WORKLOAD/$1"
}

# Ready: every source seeded with nothing lost, the structural index caught
# up, and the search index too. `embedding` is the word index (graph-lexical)
# at tier 0 and the merged word and embedding index at tier 1. The summary is
# printed either way, so a timed-out wait records the last state it saw.
ready() {
	local s
	s=$(status) || return 1
	jq -c '{phase, total_entities, index, embedding,
		sources: [.sources[] | {instance_name, phase, entity_count, delivered_total, lost_total, error_count}]}' <<<"$s"
	jq -e '.phase == "ready" and ([.sources[].lost_total] | add) == 0
		and .index.ready == true and .embedding.ready == true' <<<"$s" >/dev/null
}

known_function() { # the function's body is byte-exact; provenance is its path
	local r node
	r=$(fuse code NewMaxDeliveryObserverService 1) || return 1
	node=$(jq -c '[.nodes[] | select(.name == "NewMaxDeliveryObserverService")] | first // empty' <<<"$r")
	[ -n "$node" ] || return 1
	jq -e --arg body "$(func_slice "$target_file" NewMaxDeliveryObserverService)" --arg path "$target_file" \
		'.body == $body and .path == $path' <<<"$node" >/dev/null || return 1
	jq -c '{handle, path, body_bytes: (.body | length), callee: [.relations.callee[]?.name]}' <<<"$node"
}
provenance() {
	local id e
	id=$(fuse code NewMaxDeliveryObserverService 1 | jq -r '[.nodes[] | select(.name == "NewMaxDeliveryObserverService")][0].handle') || return 1
	e=$(entity "$id") || return 1
	jq -e --arg path "$target_file" '[.data.entity.entity.triples[] | select(.predicate == "code.artifact.path") | .object] == [$path]' <<<"$e" >/dev/null || return 1
	jq -c '{id: .data.entity.entity.id, triples: [.data.entity.entity.triples[]
		| select(.predicate | test("^code\\.artifact\\.(path|project|version|language)$|^entity\\.lifecycle"))]}' <<<"$e"
}
absence() {
	local r
	r=$(fuse code AbsentBeta1QualificationSymbol 1) || return 1
	jq -e '([.nodes[]? | select(.name == "AbsentBeta1QualificationSymbol")] | length) == 0 and (.misses | length) > 0' <<<"$r" >/dev/null || return 1
	jq -c '{misses, nodes: (.nodes | length)}' <<<"$r"
}
doc_passage() { # a passage of the upgrade guide, its bytes verbatim in the file
	local r body
	r=$(fuse doc "Order of the rollout Stop every copy of the old program" 5) || return 1
	body=$(jq -r '[.nodes[] | select(.path == "'"$doc_file"'" and (.body | contains("Stop every copy of the old program")))][0].body // empty' <<<"$r")
	[ -n "$body" ] || return 1
	python3 -I -c 'import sys; sys.exit(0 if open(sys.argv[1], encoding="utf-8").read().find(sys.argv[2]) >= 0 else 1)' "$WORKLOAD/$doc_file" "$body" || return 1
	jq -cn --arg b "$body" --arg p "$doc_file" '{path: $p, body_bytes: ($b | length), provenance: "verbatim substring"}'
}
semantic_search() { # tier 1: a paraphrase answered with the embedding merge honoured
	local r
	r=$(curl -sf --max-time 30 -X POST -H 'Content-Type: application/json' "$base/doc-context/context" \
		-d '{"query": "what must I shut down before fixing stored rules during an upgrade", "want": ["body"], "budget": {"max_nodes": 5}, "include_scores": true}') || return 1
	jq -e '.provenance == "embedding" or .provenance == "merged"' <<<"$r" >/dev/null || return 1
	jq -c '{provenance, top: [.nodes[:3][] | {path, name}]}' <<<"$r"
}
probe_calls() { # PROBE TARGET: the probe's only current callee is TARGET, body exact
	local r node
	r=$(fuse code "$1" 1) || return 1
	node=$(jq -c --arg n "$1" '[.nodes[] | select(.name == $n)] | first // empty' <<<"$r")
	[ -n "$node" ] || return 1
	jq -e --arg t "$2" --arg body "$(func_slice "$target_file" "$1")" \
		'[.relations.callee[]?.name] == [$t] and .body == $body' <<<"$node" >/dev/null || return 1
	jq -c '{handle, callee: [.relations.callee[]?.name], body}' <<<"$node"
}
probe_a() { probe_calls Beta1QualProbe beta1QualTargetA; }
probe_b() { probe_calls Beta1QualProbe beta1QualTargetB; }
stale_marked() { # deletion retains the entity, marked stale
	local e
	e=$(entity "$function_id") || return 1
	jq -e '[.data.entity.entity.triples[] | select(.predicate == "entity.lifecycle.stale")] | length > 0' <<<"$e" >/dev/null || return 1
	jq -c '{id: .data.entity.entity.id, lifecycle: [.data.entity.entity.triples[] | select(.predicate | startswith("entity.lifecycle"))]}' <<<"$e"
}
recreated() { # same identity, no stale marker, one current node, exact body
	local e d
	e=$(entity "$function_id") || return 1
	jq -e '[.data.entity.entity.triples[] | select(.predicate == "entity.lifecycle.stale")] | length == 0' <<<"$e" >/dev/null || return 1
	d=$(known_function) || return 1
	jq -e --arg id "$function_id" '.handle == $id' <<<"$d" >/dev/null || return 1
	jq -c --argjson e "$e" '. + {lifecycle: [$e.data.entity.entity.triples[] | select(.predicate | startswith("entity.lifecycle"))]}' <<<"$d"
}
answers() { # PREFIX PROBE_FN: every query answer after a restart
	check "$1_ready" 600 ready || true
	check "$1_known_function" 120 known_function || true
	check "$1_provenance" 60 provenance || true
	check "$1_absence" 60 absence || true
	check "$1_doc_passage" 60 doc_passage || true
	check "$1_probe" 60 "$2" || true
	[ "$TIER" = 0 ] || check "$1_semantic_search" 120 semantic_search || true
}

append_probe() { # TARGET
	cp "$OUT/original-target.go" "$WORKLOAD/$target_file"
	cat >>"$WORKLOAD/$target_file" <<EOF

// Beta1QualProbe is a semsource qualification probe (#917).
func Beta1QualProbe() string { return $1() }

func beta1QualTargetA() string { return "a" }

func beta1QualTargetB() string { return "b" }
EOF
}

echo "== build and start ($project)"
dc build semsource >"$OUT/build.log" 2>&1
docker image inspect semsource:beta1q --format '{{.Id}}' >"$OUT/image-id.txt"
dc $profile up -d >"$OUT/up.log" 2>&1
started=$(date +%s)

# 1. Ingestion: bounded completion.
check ingestion_ready 2700 ready || { echo "ingestion did not complete"; exit 1; }
record ingestion_seconds true "{\"seconds\": $(($(date +%s) - started))}"

# 2. Queries, provenance, content.
check initial_known_function 120 known_function || true
function_id=$(fuse code NewMaxDeliveryObserverService 1 | jq -r '[.nodes[] | select(.name == "NewMaxDeliveryObserverService")][0].handle')
check initial_provenance 60 provenance || true
check initial_absence 60 absence || true
check initial_doc_passage 60 doc_passage || true
[ "$TIER" = 0 ] || check initial_semantic_search 300 semantic_search || true

# 3. Editing a source replaces the relationship.
append_probe beta1QualTargetA
check edit_adds_probe 180 probe_a || true
append_probe beta1QualTargetB
check edit_replaces_callee 180 probe_b || true

# 4. Deletion retains history marked stale; recreation restores it.
rm "$WORKLOAD/$target_file"
check deleted_retains_stale_history 300 stale_marked || true
append_probe beta1QualTargetB
check recreated_same_identity_not_stale 300 recreated || true
check recreated_probe 180 probe_b || true

# 5a. Application restart.
dc restart semsource >/dev/null 2>&1
answers application_restart probe_b

# 5b. Broker restart with persistent storage, then a new edit lands.
dc restart nats >/dev/null 2>&1
answers broker_restart probe_b
append_probe beta1QualTargetA
check broker_restart_edit_lands 300 probe_a || true

docker compose version --short >"$OUT/compose-version.txt"
dc $profile images --format json >"$OUT/compose-images.json" 2>/dev/null || true
exit "$failed"
