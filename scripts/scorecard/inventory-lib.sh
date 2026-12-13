#!/usr/bin/env bash
# Shared by inventory.sh and test-matcher.sh: when the stack may be measured,
# and whether one MCP reply is a measurement at all (#610). Sourced, not run.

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
