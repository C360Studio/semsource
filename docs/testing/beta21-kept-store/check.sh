#!/usr/bin/env bash
# A store written by beta.20 (Tier 0), started in place on this main, twice.
# Native binaries and one NATS container, which is removed by its own ID with its
# anonymous volume. Files go to a new run.XXXXXX folder beside this script.
# Any step that fails or runs out of time ends the script non-zero.
#   check.sh <repo root>
set -euo pipefail
repo=$1; here=$(cd "$(dirname "$0")" && pwd); cd "$here"
port=24222 http=18090 ready_limit=${READY_LIMIT:-240}
free=$(df -Pk "$here" | awk 'NR==2{print $4}')
[ "$free" -ge $((11*1024*1024)) ] || { echo "free $free KB is under 11 GiB"; exit 3; }
running=$(docker ps -q) || { echo "docker ps failed"; exit 3; }
[ -z "$running" ] || { echo "containers are running"; exit 3; }
! nc -z 127.0.0.1 $http 2>/dev/null || { echo "port $http is in use"; exit 3; }
R=$(mktemp -d "$here/run.XXXXXX"); echo "files: $R"
mkdir -p "$R"/w/{watched,frozen,code}
# Through a file: tar can close a pipe before git has written its padding, which pipefail reports.
git -C "$repo" archive -o "$R/docs.tar" v1.0.0-beta.20 ROADMAP.md docs/spec docs/integration docs/adr
for d in watched frozen; do tar -xf "$R/docs.tar" -C "$R/w/$d"; done
cp -R "$repo/test/setup03a/fixtures/v1/." "$R/w/code/"
printf "apply from: 'common.gradle'\n" >"$R/w/code/build.gradle"
printf "subprojects {\n  dependencies {\n    testImplementation 'xmlunit:xmlunit:1.6'\n  }\n}\n" >"$R/w/code/common.gradle"
cat >"$R/semsource.json" <<J
{"namespace":"up","http_port":$http,"websocket_bind":"127.0.0.1:17891","source_roots":["$R/w"],"sources":[
 {"type":"ast","path":"$R/w/code","languages":["go"],"watch":false},
 {"type":"config","paths":["$R/w/code"],"watch":false},
 {"type":"docs","paths":["$R/w/watched"],"project":"watched","watch":true},
 {"type":"docs","paths":["$R/w/frozen"],"project":"frozen","watch":false}]}
J
pid='' cid=''
cleanup(){
  local code=$?
  [ -z "$pid" ] || { kill "$pid" 2>/dev/null; wait "$pid"; } || true
  [ -z "$cid" ] || docker rm -f -v "$cid" >/dev/null || { echo "container $cid was not removed"; code=1; }
  exit $code
}
trap cleanup EXIT
# Created before it is started, so a failed start leaves an ID to remove.
cid=$(docker create -p 127.0.0.1:$port:4222 -v /data nats:2.15.4-alpine@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523 -js -sd /data)
docker start "$cid" >/dev/null
up=; for _ in $(seq 50); do nc -z 127.0.0.1 $port 2>/dev/null && { up=1; break; }; sleep .2; done
[ -n "$up" ] || { echo "NATS did not answer"; exit 1; }
export NATS_URL=nats://127.0.0.1:$port
ask(){ curl -sf --max-time 20 -XPOST -H 'Content-Type: application/json' 127.0.0.1:$http/$1/context -d "$2"; }
start(){ # LABEL BINARY WANT_STALE
  local t0=$SECONDS s settled=''
  "$2" run --config "$R/semsource.json" >"$R/$1.log" 2>&1 & pid=$!
  # embedding is the word index at Tier 0: doc_context has no rows before it is ready.
  until s=$(curl -sf --max-time 5 127.0.0.1:$http/source-manifest/status) && jq -e '.phase=="ready" and .index.ready==true and .embedding.ready==true' <<<"$s" >/dev/null; do
    [ "$(df -Pk "$here" | awk 'NR==2{print $4}')" -ge $((11*1024*1024)) ] || { echo "disk under 11 GiB"; exit 3; }
    kill -0 $pid 2>/dev/null || { echo "$1 exited"; tail -20 "$R/$1.log"; exit 1; }
    [ $((SECONDS-t0)) -lt "$ready_limit" ] || { echo "$1 not ready: $s"; exit 1; }
    sleep 1
  done
  echo "$1 ready after $((SECONDS-t0)) s"
  for _ in $(seq 20); do # bounded wait for the watched root's staleness pass
    ./passages >"$R/$1.json"
    [ "$3" = yes ] && ! jq -e '.docs.watched|.Past>0 and .Past==.PastStale' "$R/$1.json" >/dev/null || { settled=1; break; }
    sleep 3
  done
  [ -n "$settled" ] || { echo "$1: the watched source's leftovers were not all marked stale"; exit 1; }
  jq -c --arg l "$1" '{label:$l,entities,docs,config:(.types|with_entries(select(.key|test("config\\."))))}' "$R/$1.json"
  ask code-context '{"query":"Run","want":["body"],"budget":{"max_nodes":1}}' | tee "$R/$1.answer" |
    jq -ce '[.nodes[]|select(.handle and .body)|{handle,body}]|select(length>0)' | tee "$R/$1.code" || { echo "$1: no code answer"; exit 1; }
  ask doc-context '{"query":"how does a reset keep the sources in the config file","want":["body"],"budget":{"max_nodes":40}}' | tee "$R/$1.docs" |
    jq -re '.nodes[].handle' | sort >"$R/$1.hits" || { echo "$1: no document rows"; exit 1; }
  jq -r '.past_ids[]?' "$R/$1.json" | sort | comm -12 - "$R/$1.hits" >"$R/$1.leftover"
  echo "doc_context: $(wc -l <"$R/$1.hits") rows, $(wc -l <"$R/$1.leftover") leftover"
  cut -d. -f3 "$R/$1.leftover" | sort | uniq -c
  kill -TERM $pid; wait $pid || { echo "$1 exit $?"; pid=; exit 1; }
  pid=; echo "$1 clean exit"
}
start beta20 ./semsource-beta20 no
start main1 ./semsource-main yes
start main2 ./semsource-main yes
cmp "$R/beta20.code" "$R/main1.code"
cmp "$R/main1.code" "$R/main2.code"
echo "same code answer and handle"
{ grep -hE '"level":"(ERROR|WARN)"' "$R"/main*.log || true; } | jq -r .msg | sort | uniq -c
