#!/usr/bin/env bash
# Replays one answer of the Java language server that jdtls-query.py recorded in
# $JDTLS_ANSWERS (#680): the server runs in a throwaway container before the
# stack, never beside it. A question the server was not asked fails.
set -euo pipefail
jq -er --arg k "$*" '.answers[$k] // error("not recorded: \($k)") | .lines[]?' "$JDTLS_ANSWERS" || {
	# jq -e exits 4 when a recorded answer has no locations: an empty answer, not a failure.
	[ $? -eq 4 ]
}
