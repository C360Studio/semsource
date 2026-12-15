#!/usr/bin/env bash
# Join scorecard result files into the per-band × per-arm comparison table.
#
#   scripts/scorecard/compare.sh [--accept-latency '<row>=<reason>']... \
#     results/<baseline>.json results/<b>.json [...]
#
# The first file is the baseline: a later file fails when a question's median
# latency is at least 1.5 times the baseline's AND at least 500 ms slower
# (README: Latency). --accept-latency accepts one slow question by its id
# (<id>/<way> for an inventory) and prints the reason in the report.
#
# Exit codes: 0 = compared; 1 = refused or a bad argument; 3 = compared, and a
# question is materially slower and not accepted.
#
# Refuses to compare files whose questions_version differs — a score is only
# meaningful against another score taken with the same questions.json, and
# cost figures inherit the same rule (README: Comparability). Files predating
# the version field count as version 0 and only compare with each other.
#
# Recall is correct/total; ctx is total context bytes per band (tokens ~
# bytes/4, an estimate). Schema overhead prints separately per arm — it is
# session-fixed cost, deliberately never folded into per-band figures.
set -euo pipefail
export LC_ALL=C

usage() { echo "usage: compare.sh [--accept-latency '<row>=<reason>']... <baseline.json> [<results.json> ...]" >&2; exit 1; }
command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }

accepted="{}"
files=()
while [ $# -gt 0 ]; do
	case "$1" in
	--accept-latency)
		[ $# -ge 2 ] || usage
		row="${2%%=*}"; reason="${2#*=}"
		case "$2" in *=*) ;; *) reason="" ;; esac
		[ -n "${row//[[:space:]]/}" ] && [ -n "${reason//[[:space:]]/}" ] \
			|| { echo "refusing: --accept-latency needs '<row>=<reason>', neither blank, got '$2'" >&2; exit 1; }
		jq -e --arg r "$row" 'has($r) | not' <<<"$accepted" >/dev/null \
			|| { echo "refusing: $row is accepted twice" >&2; exit 1; }
		accepted=$(jq -c --arg r "$row" --arg why "$reason" '. + {($r): $why}' <<<"$accepted")
		shift 2 ;;
	-*) usage ;;
	*) files+=("$1"); shift ;;
	esac
done
[ "${#files[@]}" -ge 1 ] || usage
set -- "${files[@]}"

ver=""
for f in "$@"; do
	[ -f "$f" ] || { echo "no such file: $f" >&2; exit 1; }
	v=$(jq -r '.questions_version // 0' "$f")
	if [ -z "$ver" ]; then ver="$v"
	elif [ "$v" != "$ver" ]; then
		echo "refusing: questions_version mismatch ($ver vs $v in $f) — re-run both sides on one set" >&2
		exit 1
	fi
done

# An inventory result and a band result can carry one version number (both are
# 2001 on beta.17), so the kind is checked too. An inventory is also matched by
# the workload it recorded (set label, measured pins, questions, commands and
# calls), never by its set file's name: one set has been run under two names,
# and two external sets can share one.
workload() {
	jq -Sc 'if .kind != "inventory-both-ways" then "band" else
		{set_label, local_heads, questions: [(.questions // [{id: "I01", question, key, steps}])[]
			| {id, question, key, steps: [.steps[]? | {way, command}]}]} end' "$1"
}
first=$(workload "$1")
for f in "$@"; do
	[ "$(workload "$f")" = "$first" ] \
		|| { echo "refusing: $f is not of the same kind, or did not run the same inventory set at the same pins, as $1" >&2; exit 1; }
done

# Latency judgment: one entry per later file, each row with both medians. A row
# is a question (<id>), or a question's way in an inventory (<id>/<way>); the
# inventories before sets (#668) hold their one question, I01, at the top level.
# An unscorable question has no ways recorded: both are listed, untimed, so the
# report says they were not judged.
judgment=$(jq -sc '
	def median: sort | (length / 2 | floor) as $m
		| if length % 2 == 1 then .[$m] else (.[$m - 1] + .[$m]) / 2 end;
	def rows: [if .kind == "inventory-both-ways"
			then (.questions // [{id: "I01", ways}])[] | .id as $id
				| (.ways // [{way: "grep-gopls"}, {way: "semsource"}])[] | {row: "\($id)/\(.way)", latency_samples}
			else .results[] | {row: .id, tool, latency_samples} end
		| .samples = [.latency_samples[]? | numbers]];
	def machine: if .host.arch and .host.os then "\(.host.arch)/\(.host.os)" else null end;
	.[0] as $base | ($base | rows) as $old
	| [.[1:][] | . as $f | rows as $new
		| {label, why: (
			if ($base | machine) == null or machine == null then "a machine is not recorded"
			elif ($base | machine) != machine then "different machines (\($base | machine) and \(machine))"
			elif $base.arm != .arm then "different arms (\($base.arm) and \(.arm))"
			else null end)}
		| if .why then . + {judged: [], absent: [], short: []} else . + {
			absent: ([$old[].row] - [$new[].row] + ([$new[].row] - [$old[].row])),
			pairs: [$old[] as $o | $new[] | select(.row == $o.row) | {row, tool, o: $o.samples, n: .samples}]}
		| .short = [.pairs[] | select((.o | length) < 3 or (.n | length) < 3) | .row]
		| .judged = [.pairs[] | select((.o | length) >= 3 and (.n | length) >= 3)
			| {row, tool, was: (.o | median), now: (.n | median)}
			| .slow = (.now >= 1.5 * .was and .now - .was >= 500)]
		| del(.pairs) end]' "$@")
unused=$(jq -c --argjson acc "$accepted" '($acc | keys) - [.[].judged[] | select(.slow) | .row]' <<<"$judgment")
[ "$unused" = "[]" ] || { echo "refusing: --accept-latency names a question that is not materially slower: $unused" >&2; exit 1; }

# report_latency: prints the judgment; returns 3 when a slow question is not accepted.
report_latency() {
	[ "$(jq length <<<"$judgment")" -gt 0 ] || return 0
	echo
	echo "latency against $(jq -r .label "$1"): fails at 1.5 times the median and 500 ms slower, both together:"
	jq -r --argjson acc "$accepted" '.[]
		| "  \(.label): \(.judged | length) judged, \([.judged[] | select(.slow)] | length) materially slower",
		  (.judged[] | select(.slow)
			| "    \(if $acc[.row] then "accepted" else "SLOW" end) \(.row)\(if .tool then " " + .tool else "" end): \(.was) -> \(.now) ms\(if $acc[.row] then " — " + $acc[.row] else "" end)"),
		  (if .why then "    latency not judged: \(.why)" else empty end),
		  (if .absent != [] then "    latency not judged, in one file only: \(.absent | join(" "))" else empty end),
		  (if .short != [] then "    latency not judged, fewer than three samples: \(.short | join(" "))" else empty end)' <<<"$judgment"
	jq -e --argjson acc "$accepted" '[.[].judged[] | select(.slow and ($acc[.row] | not))] | length == 0' <<<"$judgment" >/dev/null || return 3
}

echo "questions_version: $ver"
echo

# An inventory has ways, not bands: its own table, then the same judgment.
if [ "$first" != '"band"' ]; then
	{
		row="way"
		for f in "$@"; do row="$row\t$(jq -r .label "$f")"; done
		printf '%b\n' "$row"
		for way in grep-gopls semsource; do
			row="$way"
			for f in "$@"; do
				row="$row\t$(jq -r --arg w "$way" '[(.total.ways // .ways // [])[] | select(.way == $w)] |
					if length == 0 then "unscorable" else .[0]
					| "\(.found)/\(.of)  \(.wrong_assertions | if type == "array" then length else . end) wrong  \(.bytes) B" end' "$f")"
			done
			printf '%b\n' "$row"
		done
	} | column -t -s "$(printf '\t')"
	rc=0
	report_latency "$1" || rc=$?
	exit "$rc"
fi

# One row per band plus TOTAL; one column pair (recall, ctx bytes) per file.
hdr="band"
for f in "$@"; do
	hdr="$hdr\t$(jq -r '"\(.label) (\(.arm // "?"))"' "$f")"
done
{
	printf '%b\n' "$hdr"
	for band in $(jq -r '.results[].band' "$1" | sort -u); do
		row="$band"
		for f in "$@"; do
			row="$row\t$(jq -r --arg b "$band" \
				'[.results[] | select(.band == $b)] |
				 if length == 0 then "-" else
				   "\([.[] | select(.verdict == "correct")] | length)/\(length)  \([.[].context_bytes // 0] | add) B"
				 end' "$f")"
		done
		printf '%b\n' "$row"
	done
	row="TOTAL"
	for f in "$@"; do
		row="$row\t$(jq -r \
			'"\(.score)/\(.total)  \([.results[].context_bytes // 0] | add) B (~\(([.results[].context_bytes // 0] | add) / 4 | floor) tok)"' "$f")"
	done
	printf '%b\n' "$row"
} | column -t -s "$(printf '\t')"

# Latency: median/p95 of latency_ms (the FIRST call per question — the one a
# real caller pays) per band per file. Rendered only when a file has samples,
# so pre-v4 results tables stay clean. Wall-clock only compares on one
# machine: the header's host is printed with the figures, and mixing machine
# classes gets a warning rather than silence (README: Comparability).
if jq -e '[.results[].latency_ms | select(. != null)] | length > 0' "$1" >/dev/null 2>&1; then
	echo
	echo "latency, median/p95 ms per band (first call per question; same-machine comparisons only):"
	{
		printf '%b\n' "$hdr"
		for band in $(jq -r '.results[].band' "$1" | sort -u); do
			row="$band"
			for f in "$@"; do
				row="$row\t$(jq -r --arg b "$band" \
					'[.results[] | select(.band == $b) | .latency_ms | select(. != null)] | sort |
					 if length == 0 then "-" else
					   "\(.[length/2|floor]) / \(.[(length*0.95|ceil)-1]) ms"
					 end' "$f")"
			done
			printf '%b\n' "$row"
		done
		row="ALL"
		for f in "$@"; do
			row="$row\t$(jq -r \
				'[.results[].latency_ms | select(. != null)] | sort |
				 if length == 0 then "-" else
				   "\(.[length/2|floor]) / \(.[(length*0.95|ceil)-1]) ms"
				 end' "$f")"
		done
		printf '%b\n' "$row"
	} | column -t -s "$(printf '\t')"
	for f in "$@"; do
		jq -r 'if .host then "  \(.label): measured on \(.host.arch)/\(.host.os)" else "  \(.label): host not recorded" end' "$f"
	done
	hosts=$(for f in "$@"; do jq -r '.host.arch // "unknown"' "$f"; done | sort -u | wc -l | tr -d ' ')
	[ "$hosts" -le 1 ] || echo "!!! latency measured on DIFFERENT machine classes — compare recall/cost, not wall-clock"
fi

# LLM cost: dormant until an arm that uses one exists (arm-D readiness).
# Rendered only when present so A/B/C tables carry no dead column.
for f in "$@"; do
	if jq -e '(.arm_uses_llm == true) or ([.results[].llm_calls | select(. != null)] | length > 0)' "$f" >/dev/null 2>&1; then
		echo
		echo "LLM cost ($(jq -r '.label' "$f")):"
		jq -r '.results[] | select(.llm_calls != null) |
		       "  \(.id): \(.llm_calls) call(s)\(if .llm_cost_note then " — " + .llm_cost_note else "" end)"' "$f"
	fi
done

echo
echo "session-fixed schema overhead (excluded from figures above):"
for f in "$@"; do
	jq -r 'if .schema_overhead then
	         "  \(.label): \(.schema_overhead.bytes) B (~\(.schema_overhead.bytes / 4 | floor) tok), \(.schema_overhead.tools) tools"
	       else
	         "  \(.label): none (no tool registration in this arm)"
	       end' "$f"
done

# Non-correct verdicts that outrank a plain miss get called out — folding the
# damaging failures into the innocuous one is exactly what the grader refuses
# to do, so the comparator must not bury them either.
flagged=0
for f in "$@"; do
	bad=$(jq -r '[.results[] | select(.verdict == "UNSTABLE" or .verdict == "MISLEADING" or .verdict == "FABRICATED")] |
	             map("  \(.id) \(.verdict): \(.reason)") | join("\n")' "$f")
	if [ -n "$bad" ]; then
		[ "$flagged" = 0 ] && { echo; echo "!!! flagged verdicts:"; flagged=1; }
		echo "$(jq -r '.label' "$f"):"
		echo "$bad"
	fi
done
rc=0
report_latency "$1" || rc=$?
exit "$rc"
