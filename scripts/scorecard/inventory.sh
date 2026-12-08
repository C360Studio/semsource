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
# Grading is inventory-grade.jq: an entry is credited only by evidence in its own
# repository and file (README: The relationship corpus). Before measuring, the
# corpus checkouts and the serving stack must be at the key's pins and ready
# (else exit 2); a failed measurement writes an unscorable result (exit 3).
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
base="http://${SEMSOURCE_HOST:-127.0.0.1}:${SEMSOURCE_HTTP_PORT:-38080}"
mcp_url="$base/mcp-gateway/mcp"

# Exit codes: 2 = refused before measuring (wrong corpus or stack);
# 3 = a measurement failed, the result is written as unscorable.
refuse() { echo "refusing: $*" >&2; exit 2; }

# --- the corpus and the stack are the ones the key is written against ---------
# The key's pins are checked against what is actually measured, and the result
# records the measured heads, never the key's.
local_heads="{}"
for r in $(jq -r '.pins | keys[]' "$key"); do
	pin=$(jq -r --arg r "$r" '.pins[$r]' "$key")
	[ -d "$corpus/$r/.git" ] || refuse "$corpus/$r is not a git checkout (build the corpus with corpus-rel.sh)"
	head=$(git -C "$corpus/$r" rev-parse HEAD 2>/dev/null) || refuse "$corpus/$r has no HEAD"
	[ "$head" = "$pin" ] || refuse "$r is at $head locally, the key is written against $pin"
	local_heads=$(jq -c --arg r "$r" --arg h "$head" '. + {($r): $h}' <<<"$local_heads")
done

status=$(curl -sS --max-time 10 "$base/source-manifest/status") || refuse "no status from $base"
jq -e '.phase == "ready" and .index.ready == true' >/dev/null <<<"$status" \
	|| refuse "stack not ready: $(jq -c '{phase, index: .index.ready}' <<<"$status")"
served_heads=$(jq -c '[.sources[] | select(.source_type == "git")
	| {key: (.instance_name | ascii_downcase | ltrimstr("git-source-")), value: .head_commit}] | from_entries' <<<"$status")
for r in $(jq -r '.pins | keys[]' "$key"); do
	pin=$(jq -r --arg r "$r" '.pins[$r]' "$key")
	served=$(jq -r --arg r "$r" '.[$r] // "none"' <<<"$served_heads")
	[ "$served" = "$pin" ] || refuse "the stack serves $r at $served, the key is written against $pin"
done
entities=$(jq -r '.total_entities' <<<"$status")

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
(cd "$work" && go work init "$corpus/$ss" "$corpus/$se" "$corpus/$st")
export GOWORK="$work/go.work"

steps="[]"
# record <way> <command-as-text> <output-file> <ms> <ok> <error>
record() {
	steps=$(jq -c --arg way "$1" --arg cmd "$2" --rawfile output "$3" --argjson ms "$4" \
		--argjson ok "$5" --arg err "$6" \
		'. + [{way:$way, command:$cmd, bytes:($output|utf8bytelength), latency_ms:$ms, ok:$ok,
		       error:(if $ok then null else $err end), output:$output}]' <<<"$steps")
}

# --- way 1: grep + gopls ----------------------------------------------------
# Paths in commands and outputs are relative to the corpus root. A step fails
# when its exit status is not one it allows: gopls allows only 0; grep also
# allows 1, which means "no line matched" — a genuine empty answer that scores.
way1() {
	local allowed="$1" cmd="$2" f="$work/out" e="$work/err" t0 t1 rc=0
	t0=$(now_ms)
	(cd "$corpus" && bash -o pipefail -c "$cmd") >"$f" 2>"$e" || rc=$?
	t1=$(now_ms)
	local ok=false
	case " $allowed " in *" $rc "*) ok=true ;; esac
	# The recorded command names no local path: results are committed.
	local shown="${cmd//"$gopls"/gopls}"
	record grep-gopls "${shown//"$corpus"/<corpus>}" "$f" $((t1 - t0)) "$ok" \
		"exit $rc: $(head -c 400 "$e" | sed "s|$corpus/||g")"
}

# The payload type and its wire-type value, by language server (semsource only:
# gopls follows imports, and nothing imports these from another repository).
way1 "0" '(cd '"$ss"' && "'"$gopls"'" references processor/source-manifest/payloads.go:15:6) | sed "s|^'"$corpus"'/||"'
way1 "0" '(cd '"$ss"' && "'"$gopls"'" references processor/source-manifest/payloads.go:11:5) | sed "s|^'"$corpus"'/||"'
# Copies and uses of the type by name in the other repositories, which gopls
# cannot connect to semsource's.
way1 "0 1" "grep -rnw --include='*.go' ManifestPayload $se $st"
# The governing docs: every Markdown line naming a manifest in each
# repository's ADRs, specs and agent/readme files (the ones that exist).
way1 "0 1" "grep -rniE --include='*.md' 'manifest' $ss/docs/adr $ss/openspec/specs $ss/AGENTS.md $ss/README.md $se/docs/adr $se/openspec/specs $st/docs/adr $st/openspec/specs"

# --- way 2: SemSource MCP ---------------------------------------------------
# Session setup and decoding copied from run.sh (shortcut: duplicated rather
# than shared, so run.sh stays byte-identical for the existing series; extract a
# sourced mcp.sh when a third script needs it).
hdrs="$work/hdrs"
curl -sS --max-time 10 -o /dev/null -D "$hdrs" -X POST \
	-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' \
	-d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"scorecard","version":"1"}}}' \
	"$mcp_url" || { echo "measurement failed: MCP initialize at $mcp_url" >&2; exit 3; }
session=$(grep -i '^Mcp-Session-Id:' "$hdrs" | sed -n 's/^[^:]*:[[:space:]]*//p' | tr -d '\r' | head -1)
[ -n "$session" ] || { echo "measurement failed: no MCP session id from $mcp_url" >&2; exit 3; }
curl -sS --max-time 5 -o /dev/null -X POST \
	-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' -H "Mcp-Session-Id: $session" \
	-d '{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}' "$mcp_url"

# A call fails when the gateway or the tool refuses it, the transport drops it,
# or no JSON object comes back. A JSON answer with no nodes is a genuine empty
# answer and scores.
way2() {
	local tool="$1" args="$2" f="$work/out" t0 t1
	t0=$(now_ms)
	curl -sS --max-time "${SCORECARD_CALL_TIMEOUT:-30}" -X POST \
		-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
		-H 'MCP-Protocol-Version: 2025-06-18' -H "Mcp-Session-Id: $session" \
		-d "{\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"tools/call\",\"params\":{\"name\":\"$tool\",\"arguments\":$args}}" \
		"$mcp_url" 2>/dev/null | sed -n 's/^data: //p' \
		| jq -c '
			if .result.isError == true then {isError: true, error: (.result.content[0].text // "isError")}
			elif .error then {isError: true, error: (.error.message // "json-rpc error")}
			elif (.result.content[0].text | type) == "string" then
				(.result.content[0].text as $t | $t | try fromjson catch {isError: true, error: ("non-JSON result: " + $t[0:200])})
			else {isError: true, error: "no tool result"} end' >"$f" 2>/dev/null || true
	t1=$(now_ms)
	[ -s "$f" ] || echo '{"isError":true,"error":"transport failure: no MCP frame"}' >"$f"
	local ok err
	ok=$(jq -s 'length == 1 and (.[0] | type == "object") and (.[0].isError != true)' "$f" 2>/dev/null || echo false)
	err=$(jq -r '.error // "not one JSON object"' "$f" 2>/dev/null | head -c 400 || echo "not JSON")
	record semsource "$tool $args" "$f" $((t1 - t0)) "$ok" "$err"
}

way2 code_impact '{"query":"ManifestPayload"}'
way2 code_context '{"query":"ManifestPayload"}'
way2 doc_context '{"query":"which ADRs and specs govern the semsource manifest payload and its broadcast"}'

# --- grade against the key (read only now) -----------------------------------
failed=$(jq -c '[.[] | select(.ok | not) | {way, command, error}]' <<<"$steps")
if [ "$failed" = "[]" ]; then
	graded=$(jq -n --argjson steps "$steps" --slurpfile key "$key" -f "$here/inventory-grade.jq")
	verdict=scored
else
	graded='{"ways": null}'
	verdict=unscorable
fi
jq -n --arg label "$label" --arg gopls "$gopls_version" --argjson steps "$steps" \
	--argjson graded "$graded" --arg status "$verdict" --argjson failed "$failed" \
	--argjson local_heads "$local_heads" --argjson served_heads "$served_heads" \
	--argjson entities "$entities" --argjson host "$(host_json)" '
	{label: $label, kind: "inventory-both-ways", questions_version: 2001, status: $status,
	 key: "results/rel-v1/inventory-key.json", local_heads: $local_heads, served_heads: $served_heads,
	 total_entities: $entities, gopls: $gopls, host: $host,
	 tokens_note: "tokens_estimate is bytes/4, an estimate",
	 failures: $failed, ways: $graded.ways, steps: $steps}' >"$out"

if [ "$verdict" = unscorable ]; then
	jq -r '.failures[] | "FAILED \(.way): \(.command[0:80]) — \(.error)"' "$out" >&2
	echo "unscorable: a measurement failed, so no way is graded; wrote $out" >&2
	exit 3
fi
jq -r '.ways[] | "\(.way): \(.found)/\(.of) entries, \(.bytes) bytes (~\(.tokens_estimate) tokens est.), \(.calls) calls, \(.latency_ms) ms; missed: \(.missed | join(" ")); wrong assertions: \(.wrong_assertions | length); files outside the key: \(.files_outside_key)"' "$out"
echo "wrote $out"
