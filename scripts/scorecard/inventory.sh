#!/usr/bin/env bash
# The inventory questions, each answered both ways on the relationship corpus
# (#610, #668). The questions come from a set file (default inventory-rel.json,
# whose I01 is the trial's question: "What in semsource and semteams depends on
# semsource's manifest payload, and which ADRs and specs govern it?").
#
#   scripts/scorecard/inventory.sh <corpus-dir> <label> [set-file]
#
# <corpus-dir> is a corpus-rel.sh tree; the stack must be serving that same
# tree (README: The relationship corpus). Writes results/<label>.json: a
# headline (per way, entries found and wrong assertions over the whole set),
# one result per question, and the total.
#
# Way 1 is each question's FIXED list of grep and gopls commands — what an agent
# with a checkout and a language server runs, written down so it is the same
# every time. Way 2 is its FIXED list of SemSource MCP calls. Neither list may
# consult the answer key: a question's key is read only after both ways have
# run, to grade them.
#
# Grading is inventory-grade.jq: an entry is credited only by evidence in its own
# repository and file (README: The relationship corpus). Before measuring, the
# set must be well formed with every key at the same pins, and the corpus
# checkouts and the serving stack must be at those pins and ready (else exit 2).
# A failed measurement makes its question, and so the total, unscorable: the
# result is still written, with the other questions graded (exit 3).
#
# Cost is the bytes each way puts in front of its caller: every command's
# output, every call's decoded result. Tokens are bytes/4, an estimate, and
# labelled as one (the same rule as the arms; README: The arms). Each question
# runs three times; only the first run is graded and charged, and each way's
# latency_samples keeps all three timings for compare.sh (README: Latency). Way 1 is a
# floor, like arm A: it charges grep lines, not the files an agent would then
# open to judge them.
#
# Knobs: SEMSOURCE_HOST, SEMSOURCE_HTTP_PORT (default 38080, compose.rel.yml),
# GOPLS (a gopls binary; default: go install the pinned version into a temp dir),
# JDTLS_ANSWERS (a jdtls-query.py answers file, needed by a set whose steps run
# "$JDTLS": the Java server's answers are recorded beforehand and replayed, so
# their latency here is not the server's),
# SCORECARD_CALL_TIMEOUT.
set -euo pipefail

GOPLS_VERSION="v0.20.0"

here="$(cd "$(dirname "$0")" && pwd)"
usage="usage: inventory.sh <corpus-dir> <label> [set-file]"
corpus_arg="${1:?$usage}"
label="${2:?$usage}"
set_file="${3:-$here/inventory-rel.json}"
out="$here/results/$label.json"
base="http://${SEMSOURCE_HOST:-127.0.0.1}:${SEMSOURCE_HTTP_PORT:-38080}"
mcp_url="$base/mcp-gateway/mcp"

# Exit codes: 2 = refused before measuring (wrong corpus or stack);
# 3 = a measurement failed, the result is written as unscorable.
refuse() { echo "refusing: $*" >&2; exit 2; }

. "$here/inventory-lib.sh"

# --- the set is measurable: well formed, every key at one set of pins ---------
[ -f "$set_file" ] || refuse "no set file $set_file"
pins=$(validate_set "$set_file" "$here") || refuse "set $set_file: $pins"
corpus="$(cd "$corpus_arg" 2>/dev/null && pwd)" || refuse "no corpus directory $corpus_arg"

# A set runs a language server only where a step names it.
uses() { jq -e --arg v "\$$1" 'any(.questions[].grep_gopls[].cmd; contains($v))' "$set_file" >/dev/null; }
jdtls_answers=""
if uses JDTLS; then
	jdtls_answers="${JDTLS_ANSWERS:-}"
	[ -f "$jdtls_answers" ] || refuse "the set asks a Java language server: set JDTLS_ANSWERS to a jdtls-query.py answers file"
	jdtls_answers="$(cd "$(dirname "$jdtls_answers")" && pwd)/$(basename "$jdtls_answers")"
	[ "$(jq -cS .pins "$jdtls_answers")" = "$(jq -cS . <<<"$pins")" ] \
		|| refuse "$jdtls_answers was recorded at $(jq -c .pins "$jdtls_answers"), the keys are written against $pins"
fi

# --- the corpus and the stack are the ones the keys are written against -------
# The keys' pins are checked against what is actually measured, and the result
# records the measured heads, never the keys'.
local_heads="{}"
for r in $(jq -r 'keys[]' <<<"$pins"); do
	pin=$(jq -r --arg r "$r" '.[$r]' <<<"$pins")
	[ -d "$corpus/$r/.git" ] || refuse "$corpus/$r is not a git checkout (build the corpus with corpus-rel.sh)"
	head=$(git -C "$corpus/$r" rev-parse HEAD 2>/dev/null) || refuse "$corpus/$r has no HEAD"
	[ "$head" = "$pin" ] || refuse "$r is at $head locally, the keys are written against $pin"
	local_heads=$(jq -c --arg r "$r" --arg h "$head" '. + {($r): $h}' <<<"$local_heads")
done

status=$(curl -sS --max-time 10 "$base/source-manifest/status") || refuse "no status from $base"
[ "$(stack_ready "$status")" = true ] \
	|| refuse "stack not ready: $(jq -c '{phase, index: .index.ready, embedding: (.embedding.state // .embedding.ready)}' <<<"$status")"
served_heads=$(jq -c '[.sources[] | select(.source_type == "git")
	| {key: (.instance_name | ascii_downcase | ltrimstr("git-source-")), value: .head_commit}] | from_entries' <<<"$status")
for r in $(jq -r 'keys[]' <<<"$pins"); do
	pin=$(jq -r --arg r "$r" '.[$r]' <<<"$pins")
	served=$(jq -r --arg r "$r" '.[$r] // "none"' <<<"$served_heads")
	[ "$served" = "$pin" ] || refuse "the stack serves $r at $served, the keys are written against $pin"
done
entities=$(jq -r '.total_entities' <<<"$status")

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
. "$here/timing.sh"

jdtls_version="" gopls="${GOPLS:-}" gopls_version=""
if [ -n "$jdtls_answers" ]; then
	jdtls_version="$(jq -r .server "$jdtls_answers"), replayed"
	export JDTLS="$here/jdtls-replay.sh" JDTLS_ANSWERS="$jdtls_answers"
fi
if uses GOPLS; then
	if [ -z "$gopls" ]; then
		GOBIN="$work/bin" go install "golang.org/x/tools/gopls@$GOPLS_VERSION"
		gopls="$work/bin/gopls"
	fi
	gopls_version=$("$gopls" version | head -1)
	# The workspace file lives outside the corpus so the corpus stays exactly the
	# tree the stack ingested.
	# The clone directories are named by URL slug (corpus-rel.sh), the keys' pins.
	mods=()
	while IFS= read -r r; do mods+=("$corpus/$r"); done < <(jq -r 'keys[]' <<<"$pins")
	(cd "$work" && go work init "${mods[@]}")
	export GOWORK="$work/go.work"
fi

steps="[]"
# record <way> <command-as-text> <output-file> <ms> <ok> <error>
record() {
	steps=$(jq -c --arg way "$1" --arg cmd "$2" --rawfile output "$3" --argjson ms "$4" \
		--argjson ok "$5" --arg err "$6" \
		'. + [{way:$way, command:$cmd, bytes:($output|utf8bytelength), latency_ms:$ms, ok:$ok,
		       error:(if $ok then null else $err end), output:$output}]' <<<"$steps")
}

# --- way 1: grep + gopls ----------------------------------------------------
# Paths in commands and outputs are relative to the corpus root; a command reads
# CORPUS and GOPLS from its environment. A step fails when its exit status is
# not one it allows: gopls allows only 0; grep also allows 1, which means "no
# line matched" — a genuine empty answer that scores.
way1() {
	local allowed="$1" cmd="$2" f="$work/out" e="$work/err" t0 t1 rc=0
	t0=$(now_ms)
	(cd "$corpus" && CORPUS="$corpus" GOPLS="$gopls" bash -o pipefail -c "$cmd") </dev/null >"$f" 2>"$e" || rc=$?
	t1=$(now_ms)
	local ok=false
	case " $allowed " in *" $rc "*) ok=true ;; esac
	# The recorded command names no local path: results are committed.
	record grep-gopls "$(render_cmd "$cmd")" "$f" $((t1 - t0)) "$ok" \
		"exit $rc: $(head -c 400 "$e" | sed "s|$corpus/||g")"
}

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

# Whether a reply is a measurement is classify_reply's (inventory-lib.sh): a
# transport failure, anything but one parseable data frame, a refusal, or a
# deferred Fusion reply fails the step; a JSON answer with no nodes scores.
way2() {
	local tool="$1" args="$2" raw="$work/raw" f="$work/out" t0 t1 rc=0 why
	t0=$(now_ms)
	curl -sS --max-time "${SCORECARD_CALL_TIMEOUT:-30}" -o "$raw" -X POST \
		-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
		-H 'MCP-Protocol-Version: 2025-06-18' -H "Mcp-Session-Id: $session" \
		-d "{\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"tools/call\",\"params\":{\"name\":\"$tool\",\"arguments\":$args}}" \
		"$mcp_url" 2>/dev/null || rc=$?
	t1=$(now_ms)
	[ -f "$raw" ] || : >"$raw"
	why=$(classify_reply "$raw" "$rc" "$f")
	if [ "$why" = ok ]; then
		record semsource "$tool $args" "$f" $((t1 - t0)) true ""
	else
		record semsource "$tool $args" "$f" $((t1 - t0)) false "$why"
	fi
	rm -f "$raw"
}

# run_pass <question-index>: runs the question's two ways once into $steps.
run_pass() {
	local i="$1" j m
	steps="[]"
	m=$(jq --argjson i "$i" '.questions[$i].grep_gopls | length' "$set_file")
	for ((j = 0; j < m; j++)); do
		way1 "$(jq -r --argjson i "$i" --argjson j "$j" '.questions[$i].grep_gopls[$j].allow | map(tostring) | join(" ")' "$set_file")" \
			"$(jq -r --argjson i "$i" --argjson j "$j" '.questions[$i].grep_gopls[$j].cmd' "$set_file")"
	done
	m=$(jq --argjson i "$i" '.questions[$i].semsource | length' "$set_file")
	for ((j = 0; j < m; j++)); do
		way2 "$(jq -r --argjson i "$i" --argjson j "$j" '.questions[$i].semsource[$j].tool' "$set_file")" \
			"$(jq -c --argjson i "$i" --argjson j "$j" '.questions[$i].semsource[$j].args' "$set_file")"
	done
}

# --- each question, both ways, graded against its own key (read only now) ---
# Three timed passes per question (#734). Only the first is graded and charged;
# the repeats add timings. A failed first pass is unscorable, so not repeated.
: >"$work/questions.jsonl"
n=$(jq '.questions | length' "$set_file")
for ((i = 0; i < n; i++)); do
	q=$(jq -c --argjson i "$i" '.questions[$i] | del(.grep_gopls, .semsource)' "$set_file")
	run_pass "$i"
	first="$steps"
	passes="[$(pass_ms "$first")]"
	if jq -e 'all(.[]; .ok)' <<<"$first" >/dev/null; then
		for pass in 2 3; do
			run_pass "$i"
			jq -r --arg p "$pass" --argjson q "$q" '.[] | select(.ok | not)
				| "\($q.id) \(.way): pass \($p) failed, so its latency will not be judged — \(.error)"' <<<"$steps" >&2
			passes=$(jq -c --argjson p "$(pass_ms "$steps")" '. + [$p]' <<<"$passes")
		done
	fi
	graded=$(grade_question "$q" "$first" "$here/$(jq -r .key <<<"$q")" "$here/inventory-grade.jq")
	with_samples "$graded" "$passes" >>"$work/questions.jsonl"
done

total=$(total_of <"$work/questions.jsonl")
# The result is committed: a set outside the scorecard directory is named by
# its file name alone.
case "$set_file" in "$here"/*) set_shown="${set_file#"$here"/}" ;; *) set_shown="$(basename "$set_file")" ;; esac
verdict=$(jq -r .status <<<"$total")
jq -n --argjson headline "$(headline_of "$total")" --arg label "$label" --arg status "$verdict" \
	--arg set "$set_shown" --slurpfile setdoc "$set_file" --arg gopls "$gopls_version" --arg jdtls "$jdtls_version" \
	--argjson local_heads "$local_heads" --argjson served_heads "$served_heads" \
	--argjson entities "$entities" --argjson host "$(host_json)" --argjson total "$total" \
	--slurpfile questions "$work/questions.jsonl" '
	{headline: $headline, status: $status, label: $label, kind: "inventory-both-ways",
	 set: $set, set_label: $setdoc[0].label, questions_version: $setdoc[0].version,
	 local_heads: $local_heads, served_heads: $served_heads,
	 total_entities: $entities, gopls: $gopls, jdtls: $jdtls, host: $host} | with_entries(select(.value != "")) + {
	 tokens_note: "tokens_estimate is bytes/4, an estimate",
	 total: $total, questions: $questions}' >"$out"

jq -r 'if .headline == null then "headline: none, the total is unscorable"
	else .headline[] | "\(.way): \(.found)/\(.of) entries found, \(.wrong_assertions) wrong assertions" end' "$out"
jq -r '.questions[] | if .status != "scored" then (.failures[] as $f | "\(.id) FAILED \($f.way): \($f.command[0:80]) — \($f.error)")
	else .ways[] as $w | "\(.id) \($w.way): \($w.found)/\($w.of) entries, \($w.wrong_assertions | length) wrong assertions, \($w.bytes) bytes (~\($w.tokens_estimate) tokens est.), \($w.calls) calls, \($w.latency_ms) ms; missed: \($w.missed | join(" ")); files outside the key: \($w.files_outside_key)" end' "$out"
if [ "$verdict" = unscorable ]; then
	echo "unscorable: a measurement failed, so the total is not graded; wrote $out" >&2
	exit 3
fi
echo "wrote $out"
