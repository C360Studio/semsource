#!/usr/bin/env bash
# LEG_HOOK for the sem* legs (#922): after a leg is scored, where do the missed
# evidence and its rivals rank? Asks each inventory doc_context step and the
# band's graph_search questions again, doc_context at its maximum of 50 passages,
# and keeps rank, path and name only. Diagnostic: nothing here is scored.
set -euo pipefail
out=${1:?usage: probe.sh <evidence-dir>}/probe.jsonl
url=http://127.0.0.1:48080/mcp-gateway/mcp
H=(-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H 'MCP-Protocol-Version: 2025-06-18')
post() { curl -sS --max-time 60 -X POST "${H[@]}" "$@" "$url"; }
sid=$(post -o /dev/null -D - -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}' \
	| sed -n 's/^[Mm]cp-[Ss]ession-[Ii]d:[[:space:]]*//p' | tr -d '\r')
H+=(-H "Mcp-Session-Id: $sid")
post -o /dev/null -d '{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}'
: >"$out"
{
	jq -c '.questions[] | .id as $q | .semsource[] | select(.tool == "doc_context") | [$q, .tool, (.args + {limit: 50})]' scripts/scorecard/inventory-rel.json
	jq -c '.questions[] | select(.tool == "graph_search") | [.id, .tool, .args]' scripts/scorecard/questions-rel.json
	# Are the passages #847 names in the store at all, asked for by their own words?
	jq -nc '["I01-D2", "doc_context", {query: "ADR-0001 Consequences", limit: 50}],
		["I08-D1", "doc_context", {query: "ADR-029 addendum approval-pending run marker decision", limit: 50}]'
} | while IFS= read -r row; do
	post -d "$(jq -c '{jsonrpc:"2.0",id:2,method:"tools/call",params:{name:.[1],arguments:.[2]}}' <<<"$row")" </dev/null \
		| sed -n 's/^data: //p' | jq -c --argjson row "$row" '
			(.result.content[0].text) as $t | ($t | try fromjson catch {error: $t}) as $a
			| {question: $row[0], tool: $row[1], args: $row[2], error: ($a.error // null),
			   ranked: [($a.nodes // $a.matches // []) | to_entries[] | [(.key + 1), (.value.repository // ""), (.value.path // .value.id), (.value.name // .value.label)]]}' >>"$out"
done
wc -l "$out"
