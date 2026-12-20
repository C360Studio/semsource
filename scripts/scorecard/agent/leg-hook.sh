#!/usr/bin/env bash
# LEG_HOOK for run-legs.sh (#818): asks the agent on the leg's stack before it is removed.
# AGENT_RUNS (the runs directory) and AGENT_CAP are required; AGENT_QUESTIONS limits the ids.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
leg=$(basename "${1:?usage: leg-hook.sh <evidence-dir>}")
tier=${leg#*-t}
case "$leg" in rel-*) corpus=sem ;; osh-*) corpus=osh ;; *) echo "no agent questions for leg $leg" >&2; exit 2 ;; esac
exec python3 "$here/run.py" --corpus "$corpus" --arm "t${tier%%-*}" --runs-dir "${AGENT_RUNS:?}" --cap "${AGENT_CAP:?}" \
	--url "http://$SEMSOURCE_HOST:$SEMSOURCE_HTTP_PORT" --config "$TVT_CONFIGS/leg.json" ${AGENT_QUESTIONS:+--questions "$AGENT_QUESTIONS"}
