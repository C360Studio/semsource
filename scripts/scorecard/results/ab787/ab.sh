#!/bin/zsh
# #787 Tier 1 A/B, one side per call: ab.sh <label> [commit-to-build]
set -eu
label=$1 commit=${2:-}
S=/private/tmp/claude-501/s/327029931543/scratchpad
WT=/Users/coby/Dev/semsource/.worktrees/claude-doc-model-window
if [ -n "$commit" ]; then
  src=$S/build-$label; rm -rf $src; mkdir -p $src
  git -C $WT archive $commit | tar -x -C $src
  docker build -q -t ab787-semsource:$label $src
  rm -rf $src
fi
cd $WT
export AB_LABEL=$label SEMSOURCE_CONFIG=tier1.json
dc() { docker compose -p ab787 -f docker-compose.yml -f $S/compose.ab787.yml --profile semantic "$@"; }
dc down -v >/dev/null 2>&1 || true
dc up -d --no-build
echo "up: $label"
