#!/usr/bin/env bash
# Shared by inventory.sh and test-matcher.sh: when the stack may be measured,
# whether one MCP reply is a measurement at all (#610), and how a question set is
# checked, graded and totalled (#668). Sourced, not run.

# stack_ready <status-json>: prints true when the stack may be measured. The
# same condition as run.sh's wait loop: seeded, the name index caught up, and
# the semantic index caught up or disabled. doc_context reads the semantic
# index, so a catching-up embedding would score a partial answer as a miss.
# doc_links (doc-links-status) must be reconciled or none_requested, since
# doc_context carries the links of sources indexed once; an image without it
# is gated as before.
stack_ready() {
	jq -r '[(.phase == "ready"), (.index.ready == true), (.embedding.ready == true or .embedding.state == "disabled"), (.doc_links == null or .doc_links.state == "reconciled" or .doc_links.state == "none_requested")] | all' \
		<<<"$1" 2>/dev/null || echo false
}

# classify_reply <raw-response-file> <curl-exit> <decoded-out-file>
# Writes the tool's decoded answer (or an {isError, error} object) to the out
# file and prints "ok" or the reason the reply is not a measurement:
#   - the transport failed (curl's exit status is not 0);
#   - the stream did not carry exactly one data frame, or the frame does not
#     parse (a valid frame followed by a malformed one is a failure, not the
#     valid frame);
#   - JSON-RPC error, tool error (isError), or a text result that is not JSON;
#   - a Fusion v2 reply with deferred: true (the index was not ready). That is
#     not an empty answer and must not score as one.
# A decoded answer with no nodes, and not deferred, is a genuine empty answer:
# "ok".
classify_reply() {
	local raw="$1" rc="$2" out="$3" frames n
	if [ "$rc" -ne 0 ]; then
		jq -nc --arg e "transport failure: curl exit $rc" '{isError: true, error: $e}' >"$out"
		echo "transport failure: curl exit $rc"
		return
	fi
	frames=$(sed -n 's/^data: //p' "$raw")
	n=$(printf '%s' "$frames" | grep -c .)
	if [ "$n" -ne 1 ]; then
		jq -nc --arg e "expected one MCP data frame, got $n" '{isError: true, error: $e}' >"$out"
		echo "expected one MCP data frame, got $n"
		return
	fi
	if ! printf '%s\n' "$frames" | jq -c '
		if .result.isError == true then {isError: true, error: ("tool error: " + (.result.content[0].text // "isError"))}
		elif .error then {isError: true, error: ("json-rpc error: " + (.error.message // "unspecified"))}
		elif (.result.content[0].text | type) == "string" then
			(.result.content[0].text as $t | $t | try fromjson catch {isError: true, error: ("non-JSON result: " + $t[0:200])})
		else {isError: true, error: "no tool result"} end' >"$out" 2>/dev/null; then
		jq -nc '{isError: true, error: "malformed MCP data frame"}' >"$out"
		echo "malformed MCP data frame"
		return
	fi
	jq -r 'if type != "object" then "tool result is not a JSON object"
		elif .isError == true then .error
		elif .deferred == true then "deferred: \(.defer_reason // "unspecified")"
		else "ok" end' "$out"
}

# --- the question set (#668) -------------------------------------------------

# validate_set <set-file> <scorecard-dir>: prints the pins every key shares, or
# the reason the set cannot be measured and returns 1. It runs before any
# network call. Every question measures both ways: each lists at least one
# grep/gopls step with a non-blank command and at least one SemSource call with
# a tool name, so a way can never score a miss it did not measure. One run
# measures one corpus, so every key is one JSON document whose pins map at
# least one repository directory name to a full commit, all keys the same.
validate_set() {
	local set="$1" dir="$2" why k p pins=""
	why=$(jq -sr '
		def blank: type != "string" or test("^\\s*$");
		if length != 1 then "the set file is not one JSON document"
		else .[0] |
		if (.questions | type) != "array" or (.questions | length) == 0 then "the set has no questions"
		elif ([.questions[] | type == "object" and (.id | blank | not)] | all | not) then "a question has no id"
		elif (.questions | map(.id) | length) != (.questions | map(.id) | unique | length)
			then "duplicate question ids: \(.questions | group_by(.id) | map(select(length > 1) | .[0].id) | join(" "))"
		elif ([.questions[] | .key | blank | not] | all | not) then "a question names no key"
		elif ([.questions[] | (.grep_gopls | type) == "array" and (.grep_gopls | length) > 0] | all | not)
			then "a question has no grep_gopls step, so that way would score without measuring"
		elif ([.questions[] | (.semsource | type) == "array" and (.semsource | length) > 0] | all | not)
			then "a question has no semsource call, so that way would score without measuring"
		elif ([.questions[].grep_gopls[] | type == "object" and (.cmd | blank | not) and (.allow | type) == "array"
			and (.allow | length) > 0 and all(.allow[]; type == "number" and . == floor and . >= 0 and . <= 255)] | all | not)
			then "a grep_gopls step needs a non-blank cmd and a non-empty allow list of exit statuses"
		elif ([.questions[].semsource[] | type == "object" and (.tool | type) == "string" and (.tool | test("^[A-Za-z0-9_.-]+$"))
			and (.args | type) == "object"] | all | not)
			then "a semsource call needs a tool name (letters, digits, _ . -) and an args object"
		else "ok" end end' "$set" 2>/dev/null) || why="the set file is not JSON"
	[ "$why" = ok ] || { echo "$why"; return 1; }
	while IFS= read -r k; do
		[ -f "$dir/$k" ] || { echo "key $k does not exist"; return 1; }
		p=$(jq -sc '
			if length != 1 then error("not one JSON document")
			elif (.[0].pins | type) != "object" or (.[0].pins | length) == 0 then error("no pins object")
			elif (.[0].pins | to_entries | all(.key | test("^[A-Za-z0-9_-][A-Za-z0-9._-]*$"))) | not
				then error("a pinned repository is not a plain directory name")
			elif (.[0].pins | to_entries | all(.value | type == "string" and test("^([0-9a-f]{40}|[0-9a-f]{64})$"))) | not
				then error("a pin is not a full commit")
			else .[0].pins | to_entries | sort_by(.key) | from_entries end' "$dir/$k" 2>/dev/null) \
			|| { echo "key $k needs one JSON document whose pins map repository directory names to full commits"; return 1; }
		[ -z "$pins" ] || [ "$p" = "$pins" ] || { echo "key $k is written against other pins than the set's first key"; return 1; }
		pins=$p
	done < <(jq -r '.questions[].key' "$set")
	echo "$pins"
}

# render_cmd <cmd>: the command as a result records it, naming no local path.
render_cmd() { local c="${1//\$GOPLS/gopls}"; c="${c//\$JDTLS/jdtls}"; printf '%s' "${c//\$CORPUS/<corpus>}"; }

# grade_question <question-json> <steps-json> <key-file> <grade-jq>: prints one
# question's result. A question with a failed step is unscorable and ungraded.
grade_question() {
	local q="$1" steps="$2" key="$3" jqf="$4" failed graded status
	failed=$(jq -c '[.[] | select(.ok | not) | {way, command, error}]' <<<"$steps")
	if [ "$failed" = "[]" ]; then
		graded=$(jq -n --argjson steps "$steps" --slurpfile key "$key" -f "$jqf") || return 1
		status=scored
	else
		graded='{"ways": null}'
		status=unscorable
	fi
	jq -cn --argjson q "$q" --arg status "$status" --argjson failed "$failed" --argjson graded "$graded" \
		--argjson steps "$steps" \
		'{id: $q.id, question: $q.question, key: $q.key, status: $status, failures: $failed, ways: $graded.ways, steps: $steps}'
}

# pass_ms <steps-json>: one timed pass over a question, per way: the sum of its
# steps' milliseconds, or null when a step failed, since a failed step's time
# is not a measurement.
pass_ms() {
	jq -c 'group_by(.way) | map({key: .[0].way, value: (if all(.[]; .ok) then map(.latency_ms) | add else null end)}) | from_entries' <<<"$1"
}

# with_samples <question-result-json> <passes-json>: records each way's timings,
# first pass first, beside the grade. Nothing else changes: the grade, outputs,
# cost and latency_ms are the first pass's (#734).
with_samples() {
	jq -c --argjson passes "$2" 'if .ways == null then . else
		.ways |= map(.way as $w | . + {latency_samples: [$passes[][$w] | numbers]}) end' <<<"$1"
}

# total_of: reads question results, one JSON object each, on stdin; prints the
# total. Any unscorable question makes the total unscorable: a sum over part of
# a set would compare with a sum over all of it. wrong_assertions is a count
# here; each question keeps the details.
total_of() {
	jq -cs '
	if length == 0 then {status: "unscorable", unscorable: [], ways: null}
	elif any(.[]; .status != "scored") then {status: "unscorable", unscorable: [.[] | select(.status != "scored") | .id], ways: null}
	else {status: "scored", ways: ([.[].ways[]] | group_by(.way) | map({
		way: .[0].way, found: (map(.found) | add), of: (map(.of) | add),
		wrong_assertions: (map(.wrong_assertions | length) | add),
		calls: (map(.calls) | add), bytes: (map(.bytes) | add), tokens_estimate: ((map(.bytes) | add) / 4 | floor),
		latency_ms: (map(.latency_ms) | add)}))}
	end'
}

# headline_of <total-json>: the two numbers a result leads with, per way.
headline_of() { jq -c 'if .ways == null then null else [.ways[] | {way, found, of, wrong_assertions}] end' <<<"$1"; }
