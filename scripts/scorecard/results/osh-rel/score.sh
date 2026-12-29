#!/usr/bin/env bash
# LEG_HOOK for run-legs.sh (#680): scores the OSH relationship and inventory sets
# on the leg's stack before it is removed. Run from the repository root.
set -euo pipefail
name=$(basename "${1:?usage: score.sh <evidence-dir>}")
export JDTLS_ANSWERS=scripts/scorecard/results/osh-rel/jdtls-answers.json
for set in relationship inventory; do
	scripts/scorecard/inventory.sh "$TVT_CORPUS" "${LEG_PREFIX:-beta19}-$name-$set" "scripts/scorecard/$set-osh.json" | grep -v ' files outside'
done
