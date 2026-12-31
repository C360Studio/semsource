#!/usr/bin/env bash
# LEG_HOOK for the #935 legs: on an OSH leg score the OSH sets first, then pass
# every ID the leg's replies returned back. Run from the repository root.
set -euo pipefail
E=${1:?usage: follow.sh <evidence-dir>}
case "$(basename "$E")" in osh*) scripts/scorecard/results/osh-rel/score.sh "$E" ;; esac
exec python3 scripts/scorecard/results/issue-935/follow.py "$E" scripts/scorecard/results/"${LEG_PREFIX:?}-$(basename "$E")"-*.json
