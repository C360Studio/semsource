#!/usr/bin/env bash
# The trial's inventory question, answered both ways on the relationship
# corpus (#610):
#
#   "What in semsource and semteams depends on semsource's manifest payload,
#    and which ADRs and specs govern it?"
#
#   scripts/scorecard/inventory.sh <corpus-dir> <label>
#
# <corpus-dir> is a corpus-rel.sh tree; the stack must be serving that same
# tree (README: The relationship corpus). Writes results/<label>.json.
#
# Way 1 is a FIXED list of grep and gopls commands — what an agent with a
# checkout and a language server runs, written down so it is the same every
# time. Way 2 is a FIXED list of SemSource MCP calls. Neither list may consult
# the answer key: results/rel-v1/inventory-key.json is read only after both
# ways have run, to grade them.
#
# Cost is the bytes each way puts in front of its caller: every command's
# output, every call's decoded result. Tokens are bytes/4, an estimate, and
# labelled as one (the same rule as the arms; README: The arms). Way 1 is a
# floor, like arm A: it charges grep lines, not the files an agent would then
# open to judge them.
#
# Knobs: SEMSOURCE_HOST, SEMSOURCE_HTTP_PORT (default 38080, compose.rel.yml),
# GOPLS (a gopls binary; default: go install the pinned version into a temp dir),
# SCORECARD_CALL_TIMEOUT.
set -euo pipefail

GOPLS_VERSION="v0.20.0"

here="$(cd "$(dirname "$0")" && pwd)"
corpus="$(cd "${1:?usage: inventory.sh <corpus-dir> <label>}" && pwd)"
label="${2:?usage: inventory.sh <corpus-dir> <label>}"
key="$here/results/rel-v1/inventory-key.json"
out="$here/results/$label.json"
mcp_url="http://${SEMSOURCE_HOST:-127.0.0.1}:${SEMSOURCE_HTTP_PORT:-38080}/mcp-gateway/mcp"

for r in github-com-c360studio-semsource github-com-c360studio-semengine github-com-c360studio-semteams; do
	[ -d "$corpus/$r/.git" ] || { echo "not a corpus-rel.sh tree: $corpus/$r has no .git" >&2; exit 1; }
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
. "$here/timing.sh"

# The clone directories, named by URL slug (corpus-rel.sh).
ss=github-com-c360studio-semsource se=github-com-c360studio-semengine st=github-com-c360studio-semteams

gopls="${GOPLS:-}"
if [ -z "$gopls" ]; then
	GOBIN="$work/bin" go install "golang.org/x/tools/gopls@$GOPLS_VERSION"
	gopls="$work/bin/gopls"
fi
gopls_version=$("$gopls" version | head -1)
# The workspace file lives outside the corpus so the corpus stays exactly the
# tree the stack ingested.
(cd "$work" && go work init "$corpus/$ss" "$corpus/$se" "$corpus/$st" 2>/dev/null)
export GOWORK="$work/go.work"

steps="[]"
# record <way> <command-as-text> <output-file> <ms>
record() {
	steps=$(jq -c --arg way "$1" --arg cmd "$2" --rawfile output "$3" --argjson ms "$4" \
		'. + [{way:$way, command:$cmd, bytes:($output|utf8bytelength), latency_ms:$ms, output:$output}]' <<<"$steps")
}

# --- way 1: grep + gopls ----------------------------------------------------
# Paths in commands and outputs are relative to the corpus root.
way1() {
	local cmd="$1" f="$work/out" t0 t1
	t0=$(now_ms)
	(cd "$corpus" && bash -c "$cmd") >"$f" 2>&1 || true
	t1=$(now_ms)
	# The recorded command names no local path: results are committed.
	local shown="${cmd//"$gopls"/gopls}"
	record grep-gopls "${shown//"$corpus"/<corpus>}" "$f" $((t1 - t0))
}

# The payload type and its wire-type value, by language server (semsource only:
# gopls follows imports, and nothing imports these from another repository).
way1 '(cd '"$ss"' && "'"$gopls"'" references processor/source-manifest/payloads.go:15:6) | sed "s|^'"$corpus"'/||"'
way1 '(cd '"$ss"' && "'"$gopls"'" references processor/source-manifest/payloads.go:11:5) | sed "s|^'"$corpus"'/||"'
# Copies and uses of the type by name in the other repositories, which gopls
# cannot connect to semsource's.
way1 "grep -rnw --include='*.go' ManifestPayload $se $st"
# The governing docs: every Markdown line naming a manifest in each
# repository's ADRs, specs and agent/readme files.
way1 "grep -rniE --include='*.md' 'manifest' $ss/docs/adr $ss/openspec/specs $ss/AGENTS.md $ss/README.md $se/docs/adr $se/openspec/specs $st/docs/adr $st/openspec/specs 2>/dev/null"

# --- way 2: SemSource MCP ---------------------------------------------------
# Session setup and decoding copied from run.sh (shortcut: duplicated rather
# than shared, so run.sh stays byte-identical for the existing series; extract a
# sourced mcp.sh when a third script needs it).
hdrs="$work/hdrs"
curl -sS --max-time 10 -o /dev/null -D "$hdrs" -X POST \
	-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' \
	-d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"scorecard","version":"1"}}}' \
	"$mcp_url"
session=$(grep -i '^Mcp-Session-Id:' "$hdrs" | sed -n 's/^[^:]*:[[:space:]]*//p' | tr -d '\r' | head -1)
[ -n "$session" ] || { echo "no MCP session id from $mcp_url" >&2; exit 1; }
curl -sS --max-time 5 -o /dev/null -X POST \
	-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' -H "Mcp-Session-Id: $session" \
	-d '{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}' "$mcp_url"

way2() {
	local tool="$1" args="$2" f="$work/out" t0 t1
	t0=$(now_ms)
	curl -sS --max-time "${SCORECARD_CALL_TIMEOUT:-30}" -X POST \
		-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
		-H 'MCP-Protocol-Version: 2025-06-18' -H "Mcp-Session-Id: $session" \
		-d "{\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"tools/call\",\"params\":{\"name\":\"$tool\",\"arguments\":$args}}" \
		"$mcp_url" | sed -n 's/^data: //p' \
		| jq -c '
			if .result.isError == true then {isError: true, error: (.result.content[0].text // "isError")}
			elif .error then {isError: true, error: (.error.message // "json-rpc error")}
			elif (.result.content[0].text | type) == "string" then
				(.result.content[0].text as $t | $t | try fromjson catch {isError: true, error: ("non-JSON result: " + $t[0:200])})
			else {isError: true, error: "no tool result"} end' >"$f" 2>/dev/null \
		|| echo '{"isError":true,"error":"transport failure: no MCP frame"}' >"$f"
	t1=$(now_ms)
	record semsource "$tool $args" "$f" $((t1 - t0))
}

way2 code_impact '{"query":"ManifestPayload"}'
way2 code_context '{"query":"ManifestPayload"}'
way2 doc_context '{"query":"which ADRs and specs govern the semsource manifest payload and its broadcast"}'

# --- grade against the key (read only now) -----------------------------------
jq -n --arg label "$label" --arg gopls "$gopls_version" --argjson steps "$steps" \
	--slurpfile key "$key" --argjson host "$(host_json)" '
	($key[0]) as $k
	| def found($way): [$steps[] | select(.way == $way) | .output | ascii_downcase] | join("\n") as $text
		| [$k.entries[] | {id, kind, repo, found: any(.match[]; . as $m | $text | contains($m | ascii_downcase))}];
	def summary($way): ($steps | map(select(.way == $way))) as $s
		| (found($way)) as $f
		| {way: $way, calls: ($s | length), bytes: ($s | map(.bytes) | add),
		   tokens_estimate: (($s | map(.bytes) | add) / 4 | floor),
		   latency_ms: ($s | map(.latency_ms) | add),
		   found: ($f | map(select(.found)) | length), of: ($f | length),
		   missed: ($f | map(select(.found | not) | .id)), entries: $f};
	{label: $label, kind: "inventory-both-ways", questions_version: 2001,
	 key: "results/rel-v1/inventory-key.json", pins: $k.pins, gopls: $gopls, host: $host,
	 tokens_note: "tokens_estimate is bytes/4, an estimate",
	 ways: [summary("grep-gopls"), summary("semsource")], steps: $steps}' >"$out"

jq -r '.ways[] | "\(.way): \(.found)/\(.of) entries, \(.bytes) bytes (~\(.tokens_estimate) tokens est.), \(.calls) calls, \(.latency_ms) ms; missed: \(.missed | join(" "))"' "$out"
echo "wrote $out"
