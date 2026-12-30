#!/usr/bin/env bash
# LEG_HOOK for the #638 legs: what does the dependency listing add, and what do
# ordinary dependency questions get? Diagnostic: nothing here is scored.
#
# Time: each pair asks the same question with and without the words that start
# the listing, ten times in turn on the settled stack, so the difference is the
# listing. Rows: the added rows of each question in the set's list below.
# On an OSH leg, osh-rel/score.sh runs first, as in the beta.20 gate.
set -euo pipefail
E=${1:?usage: probe.sh <evidence-dir>}
url=http://127.0.0.1:48080/mcp-gateway/mcp
H=(-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H 'MCP-Protocol-Version: 2025-06-18')
case "$(basename "$E")" in
osh*)
	scripts/scorecard/results/osh-rel/score.sh "$E"
	pair=("which version of the lucene library does each module require" "which release of the lucene library does each module need")
	asks=("which modules depend on lucene and at what version" "what version of gson is used" "which version of jetty does osh-core require" "what version of h2 do we depend on" "which version of the cloning library is required")
	;;
*)
	pair=("which version of the sem framework module does each repository's go.mod require" "which release of the sem framework module does each repository's go.mod need")
	asks=("which version of semengine does each repository use" "which repos still depend on semstreams" "what version of nats.go does semteams depend on"
		"what version of svelte does the ui use" "which repositories depend on testify and at what version" "is every repo on the same otel version"
		"what version of golang.org/x/sync does each repository require" "how does readiness gating work")
	;;
esac
post() { curl -sS --max-time 60 -X POST "${H[@]}" "$@" "$url"; }
sid=$(post -o /dev/null -D - -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}' \
	| sed -n 's/^[Mm]cp-[Ss]ession-[Ii]d:[[:space:]]*//p' | tr -d '\r')
H+=(-H "Mcp-Session-Id: $sid")
post -o /dev/null -d '{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}'
. scripts/scorecard/timing.sh
ask() { post -d "$(jq -nc --arg q "$1" '{jsonrpc:"2.0",id:2,method:"tools/call",params:{name:"graph_search",arguments:{query:$q}}}')" | sed -n 's/^data: //p' | jq -r '.result.content[0].text'; }
with='[]' without='[]'
for _ in 1 2 3 4 5 6 7 8 9 10; do
	a=$(now_ms); ask "${pair[0]}" >/dev/null; b=$(now_ms); ask "${pair[1]}" >/dev/null; c=$(now_ms)
	with=$(jq -c ". + [$((b - a))]" <<<"$with"); without=$(jq -c ". + [$((c - b))]" <<<"$without")
done
jq -nc --arg q "${pair[0]}" --arg p "${pair[1]}" --argjson w "$with" --argjson o "$without" \
	'def med: sort | (.[4] + .[5]) / 2; {with: $q, without: $p, with_ms: $w, without_ms: $o, median_with: ($w|med), median_without: ($o|med), added_ms: (($w|med) - ($o|med))}' >"$E/latency.json"
for q in "${pair[@]}" "${asks[@]}"; do
	ask "$q" | jq -c --arg q "$q" '{q: $q, bytes: (tojson|utf8bytelength), dependency_matches,
		added: [(.dependency_matches.shown // 0) as $n | if $n == 0 then empty else .matches[-$n:][] end | [.repository, .properties["source.config.dependency-name"], .properties["source.config.dependency-version"]] | join(" ")]}'
done >"$E/rows.jsonl"
cat "$E/latency.json"; wc -l "$E/rows.jsonl"
