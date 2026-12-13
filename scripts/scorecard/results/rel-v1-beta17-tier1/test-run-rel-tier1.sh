#!/usr/bin/env bash
# Failure-path tests for run-rel-tier1.sh (PR #688 review round 1). Docker,
# curl, run.sh and inventory.sh are stubs; the runner is copied into a scratch
# repository root so nothing touches a real stack or the committed evidence.
#   scripts/scorecard/results/rel-v1-beta17-tier1/test-run-rel-tier1.sh
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
fails=0

# setup: a fresh scratch root with the runner, its config and overlay, and stubs.
setup() {
	T=$(mktemp -d)
	export STUB=$T/stub
	mkdir -p "$STUB" "$T/bin" "$T/corpus" "$T/scripts/scorecard/results/rel-v1-beta17-tier1"
	cp "$here/run-rel-tier1.sh" "$here/rel-tier1.json" "$here/compose.rel17t1.yml" \
		"$T/scripts/scorecard/results/rel-v1-beta17-tier1/"
	: >"$T/docker-compose.yml"
	cat >"$T/bin/docker" <<'EOF'
#!/usr/bin/env bash
echo "docker $*" >>"$STUB/calls"
case "$1" in
compose)
	case " $* " in
	*" up -d --wait semembed "*) exit "${UP_SEMEMBED_RC:-0}" ;;
	*" stop "*) exit "${STOP_RC:-0}" ;;
	esac
	exit 0 ;;
logs) echo '{"msg":"doc links reconciled","passages_relinked":1674,"error":null}' ;;
esac
EOF
	cat >"$T/bin/curl" <<'EOF'
#!/usr/bin/env bash
case "$*" in
*48081/metrics*) [ "${METRICS_RC:-0}" = 0 ] || exit 7; cat "$STUB/metrics" ;;
*48080/source-manifest/status*) echo '{"phase":"ready","total_entities":42918}' ;;
*) exit 7 ;;
esac
EOF
	# run.sh: records its label and endpoint; the gate band moves the counters.
	cat >"$T/scripts/scorecard/run.sh" <<'EOF'
#!/usr/bin/env bash
echo "run $1 $SEMSOURCE_HOST:$SEMSOURCE_HTTP_PORT" >>"$STUB/calls"
[ "$1" = rel-v1-beta17-tier1-B ] && cp "$STUB/metrics.after" "$STUB/metrics"
# BLOCK_GATE: the gate band blocks until killed, as a slow seed would.
[ "$1" = rel-v1-beta17-tier1-B ] && [ -n "${BLOCK_GATE:-}" ] && { touch "$STUB/gate-blocked"; sleep 299; }
exit "${RUN_RC:-0}"
EOF
	cat >"$T/scripts/scorecard/inventory.sh" <<'EOF'
#!/usr/bin/env bash
echo "inventory $2 $SEMSOURCE_HOST:$SEMSOURCE_HTTP_PORT" >>"$STUB/calls"
EOF
	chmod +x "$T/bin/docker" "$T/bin/curl" "$T/scripts/scorecard/run.sh" "$T/scripts/scorecard/inventory.sh"
	printf 'semembed_requests_total 100\nsemembed_tokens_processed_total 1000\n' >"$STUB/metrics"
	printf 'semembed_requests_total 150\nsemembed_tokens_processed_total 1600\n' >"$STUB/metrics.after"
	: >"$STUB/calls"
}
run() { (cd "$T" && PATH="$T/bin:$PATH" scripts/scorecard/results/rel-v1-beta17-tier1/run-rel-tier1.sh "$T/corpus" >"$T/out" 2>&1); got=$?; }
timeline() { cat "$T/scripts/scorecard/results/rel-v1-beta17-tier1/evidence/timeline.txt"; }
check() { # check <name> <condition...>
	local name=$1; shift
	if "$@"; then echo "ok   $name"; else echo "FAIL $name"; sed 's/^/     /' "$T/out" "$STUB/calls"; fails=$((fails + 1)); fi
}
stopped_project() { grep -qx 'docker compose -p semrel17t1 .* --profile semantic stop' "$STUB/calls"; }
stops() { grep -c ' stop$' "$STUB/calls"; }

# 1. Success: exit 0, the exact deltas (150-100, 1600-1000), pinned endpoints, one project-scoped stop.
setup; run
check "success exits 0" [ "$got" -eq 0 ]
check "success reports exact deltas" grep -q 'gate band done; seed provider requests=50 tokens=600$' <(timeline)
check "success pins every harness call" [ "$(grep -cE '^(run|inventory) ' "$STUB/calls")" -eq 4 -a "$(grep -cE '^(run|inventory) .* 127\.0\.0\.1:48080$' "$STUB/calls")" -eq 4 ]
check "success stops the project once" [ "$(stops)" -eq 1 ]
check "success stop names the project" stopped_project
check "success keeps final status" grep -q '"phase":"ready"' "$T/scripts/scorecard/results/rel-v1-beta17-tier1/evidence/status-final.json"

# 2a. The first counter sample is lost: no delta is computed; exit 4; still stopped.
setup; : >"$STUB/metrics"; run
check "lost first sample exits 4" [ "$got" -eq 4 ]
check "lost first sample reports unavailable" grep -q 'seed provider requests=unavailable tokens=unavailable$' <(timeline)
check "lost first sample computes no delta" bash -c '! grep -q "requests=[0-9]" "$1"' _ "$T/scripts/scorecard/results/rel-v1-beta17-tier1/evidence/timeline.txt"
check "lost first sample still stops the project" stopped_project

# 2b. Both counter reads fail (curl exits 7): unavailable, exit 4, stopped.
setup; export METRICS_RC=7; run; unset METRICS_RC
check "unreadable counters exit 4" [ "$got" -eq 4 ]
check "unreadable counters report unavailable" grep -q 'seed provider requests=unavailable tokens=unavailable$' <(timeline)
check "unreadable counters still stop the project" stopped_project

# 3. The first startup fails: its status is kept, nothing is asked, the project is still stopped.
setup; export UP_SEMEMBED_RC=1; run; unset UP_SEMEMBED_RC
check "failed startup exits 1" [ "$got" -eq 1 ]
check "failed startup asks nothing" bash -c '! grep -qE "^(run|inventory) " "$1"' _ "$STUB/calls"
check "failed startup still stops the project" stopped_project

# 4a. Only the stop fails: exit 5.
setup; export STOP_RC=1; run; unset STOP_RC
check "failed stop exits 5" [ "$got" -eq 5 ]
check "failed stop is reported" grep -q 'project semrel17t1 did not stop' "$T/out"

# 4b. A measuring step fails and the stop fails too: the earlier status (3) wins.
setup; export RUN_RC=3 STOP_RC=1; run; unset RUN_RC STOP_RC
check "earlier failure is not masked" [ "$got" -eq 3 ]
check "failed band still stops the project" stopped_project
check "failed band asks nothing more" [ "$(grep -cE '^(run|inventory) ' "$STUB/calls")" -eq 1 ]

# 4c. A counter read fails, then a band fails: the earlier failure (4) wins.
setup; export METRICS_RC=7 RUN_RC=3; run; unset METRICS_RC RUN_RC
check "first failure wins over a later one" [ "$got" -eq 4 ]
check "failed band after lost counters still stops" stopped_project

# 5. A timeline write fails (tee exits 1 on the cost line only): nonzero, nothing after it, one stop.
setup
cat >"$T/bin/tee" <<'EOF'
#!/usr/bin/env bash
l=$(cat)
case $l in *requests=*) exit 1 ;; esac
printf '%s\n' "$l" | /usr/bin/tee "$@"
EOF
chmod +x "$T/bin/tee"; run
check "failed timeline write exits nonzero" [ "$got" -ne 0 ]
check "failed timeline write runs no inventory" bash -c '! grep -q "^inventory " "$1"' _ "$STUB/calls"
check "failed timeline write stops the project once" [ "$(stops)" -eq 1 ]
check "failed timeline write stop names the project" stopped_project

# 6. TERM while the gate band is blocked: exit 143, one scoped stop, nothing of the run survives.
setup
(cd "$T" && BLOCK_GATE=1 PATH="$T/bin:$PATH" exec scripts/scorecard/results/rel-v1-beta17-tier1/run-rel-tier1.sh "$T/corpus") >"$T/out" 2>&1 &
pid=$!
n=0; until [ -e "$STUB/gate-blocked" ] || [ $n -ge 100 ]; do sleep 0.1; n=$((n + 1)); done
check "gate band reached the block" [ -e "$STUB/gate-blocked" ]
kill -TERM "$pid"; wait "$pid"; got=$?
check "TERM exits 143" [ "$got" -eq 143 ]
check "TERM stops the project once" [ "$(stops)" -eq 1 ]
check "TERM stop names the project" stopped_project
check "TERM leaves no runner, sampler or step process" bash -c '! pgrep -f "$1" >/dev/null && ! pgrep -fx "sleep 299" >/dev/null' _ "$T/corpus"
pkill -f "$T/corpus"; pkill -fx "sleep 299" # reap anything a failing runner leaked (only this test's processes)

[ "$fails" -eq 0 ] && echo "run-rel-tier1.sh tests passed" || { echo "$fails failed"; exit 1; }
