#!/usr/bin/env bash
# Runs check.sh against stubs: no Docker, NATS or SemSource. Each case checks the
# exit status, its reason, and that only the container check.sh created is removed.
#   check-test.sh [repo root]
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd); repo=${1:-$(git -C "$here" rev-parse --show-toplevel)}
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
stub(){ printf '#!/usr/bin/env bash\n%s\n' "$2" >"$1"; chmod +x "$1"; }
stub "$tmp/bin/docker" 'echo "$*" >>"$TRACE"
case "$1" in
  ps) [ "$CASE" != ps ] || exit 1;;
  create) [ "$CASE" != create ] || exit 125; echo cid-own;;
  start) [ "$CASE" != start ] || exit 125;;
  rm) [ "$CASE" != rm ] || exit 1;;
esac'
stub "$tmp/bin/nc" '[ "$3" = 24222 ] && [ "$CASE" != nats ]'
stub "$tmp/bin/sleep" '/bin/sleep 0.01'
stub "$tmp/bin/curl" 'case "$*" in
  *status*) [ -e "$UP" ] || exit 7; [ "$CASE" = words ] && w=false || w=true; [ "$CASE" = ready ] && echo "{\"phase\":\"seeding\"}" || echo "{\"phase\":\"ready\",\"index\":{\"ready\":true},\"embedding\":{\"ready\":$w}}";;
  *code-context*) case "$CASE" in code-empty) echo "{\"nodes\":[]}"; exit;; code-nobody) exit;; code-blank) echo "{\"nodes\":[{\"handle\":\"h\"}]}"; exit;; esac; n=$(cat "$COUNT" 2>/dev/null || echo 0); echo $((n+1)) >"$COUNT"; [ "$CASE" = "cmp$n" ] && b=other || b=same; echo "{\"nodes\":[{\"handle\":\"h\",\"body\":\"$b\"}]}";;
  *doc-context*) case "$CASE" in rows-null) echo "{\"nodes\":null}"; exit;; rows-empty) echo "{\"nodes\":[]}"; exit;; rows-nobody) exit;; esac; echo "{\"nodes\":[{\"handle\":\"o.p.watched.a\"}]}";;
esac'
pids=()
case_(){ run "$@" & pids+=($!); } # the cases share nothing, so they run together
run(){ # CASE WANT_EXIT WANT_REMOVED WANT_OUTPUT
  local d="$tmp/$1" code=0 limit=60 removed
  case $1 in ready|words) limit=1;; esac
  mkdir -p "$d/run"; echo keep >"$d/run/sentinel"; cp "$here/check.sh" "$d/"
  for b in beta20 main; do stub "$d/semsource-$b" 'trap "rm -f \"$UP\"; exit 0" TERM; touch "$UP"; while :; do /bin/sleep 0.02; done'; done
  stub "$d/passages" '[ "$CASE" != passages ] || exit 1; [ "$CASE" = stale ] && s=1 || s=2
echo "{\"entities\":3,\"docs\":{\"watched\":{\"Past\":2,\"PastStale\":$s}},\"types\":{},\"past_ids\":[\"o.p.watched.a\"]}"'
  PATH="$tmp/bin:$PATH" CASE=$1 TRACE="$d/trace" COUNT="$d/count" UP="$d/up" READY_LIMIT=$limit "$d/check.sh" "$repo" >"$d/out" 2>&1 || code=$?
  removed=$(grep -E '^(rm|volume|container|system)' "$d/trace" || true)
  if [ "$code" = "$2" ] && [ "$removed" = "$3" ] && [ "$(cat "$d/run/sentinel")" = keep ] && grep -q -- "$4" "$d/out"; then echo "ok   $1: exit $code, removed '${removed}'"
  else echo "FAIL $1: exit $code (want $2), removed '$removed' (want '$3', '$4')"; tail -5 "$d/out"; return 1; fi
}
own='rm -f -v cid-own'
case_ normal 0 "$own" 'same code answer and handle'
case_ ps 3 '' 'docker ps failed'
case_ create 125 '' 'files:'
case_ start 125 "$own" 'files:'
case_ nats 1 "$own" 'NATS did not answer'
case_ ready 1 "$own" 'beta20 not ready'
case_ words 1 "$own" 'beta20 not ready'
for c in code-empty code-nobody code-blank; do case_ $c 1 "$own" 'beta20: no code answer'; done # no rows, an empty HTTP body, no body text
for c in rows-null rows-empty rows-nobody; do case_ $c 1 "$own" 'beta20: no document rows'; done
case_ passages 1 "$own" 'beta20 ready after'
case_ stale 1 "$own" 'main1: the watched source'
case_ cmp1 1 "$own" 'beta20.code.*differ'
case_ cmp2 1 "$own" 'main1.code.*differ'
case_ rm 1 "$own" 'cid-own was not removed'
fails=0; for p in "${pids[@]}"; do wait "$p" || fails=1; done; exit $fails
